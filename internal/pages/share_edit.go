package pages

// The editors' work on share links behind the routes of Store.shares
// (pages.go, which holds their method and same-origin guards): list, make,
// revoke and show again. A link is made for the environment of the request's env
// parameter (the default one when absent) and stays pinned to it.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"monitor/internal/screens"
)

// newShare is the body of POST /api/pages/shares: targets, or the one
// target of a 0.0.48 client.
type newShare struct {
	Targets   []Target   `json:"targets"`
	Target    *Target    `json:"target"`
	Layout    string     `json:"layout"`
	Label     string     `json:"label"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// check applies the rules of a new link to body, as of now.
func (body *newShare) check(now time.Time) error {
	if body.Target != nil {
		if body.Targets != nil {
			return errors.New("give targets or target, not both")
		}
		body.Targets = []Target{*body.Target}
	}
	if err := checkTargets(body.Targets); err != nil {
		return err
	}
	if body.Layout == "" {
		body.Layout = layouts[0]
	}
	switch {
	case !slices.Contains(layouts, body.Layout):
		return errors.New(`layout must be "tabs" or "stacked"`)
	case !screens.Text(body.Label, 0, maxLabel):
		return fmt.Errorf("label must be at most %d characters, without control characters", maxLabel)
	case body.ExpiresAt != nil && (!body.ExpiresAt.After(now) || body.ExpiresAt.After(maxLife(now))):
		return errors.New("expiresAt must be in the future and at most two years away")
	}
	if body.ExpiresAt != nil {
		expires := body.ExpiresAt.UTC()
		body.ExpiresAt = &expires
	}
	return nil
}

// createShare answers POST /api/pages/shares[?env=<id>]: a new link of the
// environment, its token in the answer only. An unknown environment is the
// 404 of an unknown route; one for editors only gets no link, since a link
// shows its data to whoever holds it.
func (s *Store) createShare(w http.ResponseWriter, r *http.Request, user string) {
	env, ok := s.queryEnv(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !s.shareable(env) {
		fail(w, http.StatusBadRequest, "Bu ortam yalnızca editörlere açık; paylaşım bağlantısı oluşturulamaz.")
		return
	}
	data, ok := readBody(w, r)
	if !ok {
		return
	}
	var body newShare
	now := time.Now().UTC().Truncate(time.Second)
	err := screens.Strict(data, &body)
	if err == nil {
		err = body.check(now)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, "Bağlantı geçersiz: "+err.Error())
		return
	}
	sh := Share{Targets: body.Targets, Layout: body.Layout, Label: body.Label, CreatedBy: user, CreatedAt: now, ExpiresAt: body.ExpiresAt}
	token, key, err := s.addLink(env, sh, now)
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "Paylaşılacak sayfa yok ya da yönetici ekranı değil.")
		return
	}
	if err != nil {
		saved(w, "share", err)
		return
	}
	expiry := "never"
	if sh.ExpiresAt != nil {
		expiry = sh.ExpiresAt.Format(time.RFC3339)
	}
	// the audit line: who, which link, of what, where, until when; never the token
	log.Printf("pages: audit: user %q created share link %s (%s, expires %s), environment %q", user, key[:shareIDLength], describe(sh.Targets), expiry, env)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"id": key[:shareIDLength], "token": token, "url": "/share#" + token})
}

// addLink keeps sh as a new link of env: its targets must still be shareable,
// expired links make room, and its short id names no link of any environment.
func (s *Store) addLink(env string, sh Share, now time.Time) (token, key string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pages := s.snapshot()
	for _, t := range sh.Targets {
		if !shows(pages, t) {
			return "", "", errNotFound
		}
	}
	// the short id names one link only (a clash is about 1 in 2^41 here)
	taken := func(key string) bool {
		_, _, _, found := s.findLink(key[:shareIDLength])
		return found
	}
	for token == "" || taken(key) {
		token, key = newToken()
	}
	err = s.writeLinks(env, func(links map[string]Share) error {
		// expired links make room; they show nothing any more
		maps.DeleteFunc(links, func(_ string, old Share) bool { return old.expired(now) })
		if len(links) >= maxShares {
			return errShares
		}
		sealed := sh
		sealed.Sealed = s.seal(key, token)
		links[key] = sealed
		return nil
	})
	return token, key, err
}

// revoke answers DELETE /api/pages/shares/<id>: the link goes, whatever its environment.
func (s *Store) revoke(w http.ResponseWriter, user, id string) {
	if !shareID.MatchString(id) {
		fail(w, http.StatusNotFound, "Böyle bir paylaşım bağlantısı yok.")
		return
	}
	var gone Share
	var env string
	err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		var key string
		var found bool
		if env, key, gone, found = s.findLink(id); !found {
			return errNoShare
		}
		return s.writeLinks(env, func(links map[string]Share) error {
			delete(links, key)
			return nil
		})
	}()
	if saved(w, "share "+id, err) {
		log.Printf("pages: audit: user %q revoked share link %s (%s), environment %q", user, id, describe(gone.Targets), env)
	}
}

// reveal answers GET /api/pages/shares/<id>/link: the link again, when its
// token unseals. Unknown, expired, unsealed or sealed under another key: one 404.
func (s *Store) reveal(w http.ResponseWriter, user, id string) {
	token, found := "", false
	if shareID.MatchString(id) {
		if _, key, sh, ok := s.findLink(id); ok && !sh.expired(time.Now()) {
			token, found = s.unseal(key, sh)
		}
	}
	if !found {
		fail(w, http.StatusNotFound, "Bu bağlantı tekrar gösterilemez.")
		return
	}
	// the audit line: who, which link; never the token
	log.Printf("pages: audit: user %q showed share link %s again", user, id)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = json.NewEncoder(w).Encode(map[string]string{"url": "/share#" + token})
}

// shows reports whether target can be shared: a manager page, or a published
// manager screen.
func shows(f file, target Target) bool {
	if target.Kind == "page" {
		return true // checkTarget checked the id
	}
	screen, found := f.Screens[target.ID]
	return found && screen.Audience == "manager"
}

// listed is a link as GET /api/pages/shares shows it to editors.
type listed struct {
	ID string `json:"id"`
	Share
	// Environment is the id of the environment the link is pinned to.
	Environment string `json:"environment"`
	// Showable: the link can be shown again (its token unseals under the key).
	Showable bool `json:"showable"`
}

// listShares lists the links of every listed environment that still work at
// now; expired ones are dropped.
func (s *Store) listShares(now time.Time) []listed {
	out := []listed{} // [] not null in JSON
	s.allLinks(func(env, key string, sh Share) bool {
		if !sh.expired(now) {
			_, showable := s.unseal(key, sh)
			sh.Sealed = "" // never listed
			out = append(out, listed{ID: key[:shareIDLength], Environment: env, Share: sh, Showable: showable})
		}
		return true
	})
	// newest first; links of one second by id, so the list keeps its order between reads
	slices.SortFunc(out, func(a, b listed) int { return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(a.ID, b.ID)) })
	return out
}
