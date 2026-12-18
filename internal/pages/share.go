package pages

// Share links (SHARE_LINKS=on): an editor makes a link that shows one to ten
// manager pages or published manager screens to whoever holds it, without
// login, e.g. in a Power BI dashboard. The link shows what a viewer sees on
// those pages and nothing more: the viewer answers of /api/dashboard,
// /api/insight (custom metrics only those the pages show) and /api/report.
//
// The token is 32 random bytes. A link is found by the SHA-256 of its token
// (pages.json, shares, for the default environment; envs/<id>/shares.json for
// another, env.go); the token is never written in clear or logged. A link
// shows the viewer data of its own environment only. With
// SHARE_LINK_KEY set (UseShareKey), each new link also keeps its token sealed
// with AES-256-GCM under that key, its hash bound in as additional data, so an
// editor can show the link again (GET /api/pages/shares/<id>/link). Without
// the key, or for a link sealed under another key, the token is shown once,
// when the link is made; the link works by its hash all the same. The link
// is /share#<token>: browsers never send the fragment, and the share page sends
// the token in the X-Share-Token header, so it is in no path or query any
// access log (router, login proxy, app) can record. A missing, malformed,
// unknown, expired or revoked token, or one whose pages are all gone, gets the same
// 404, so an answer tells nothing about which links exist.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"monitor/internal/screens"
	"monitor/internal/webui"
)

const (
	maxShares = 100
	// maxTargets is as many pages as one link shows.
	maxTargets = 10
	maxLabel   = 60
	maxUser    = 120
	// shareIDLength is how many hex digits of the hash name a link to editors
	// (list, revoke, audit log): enough to tell 100 links apart, useless to find the token.
	shareIDLength = 12
	// invalidLink is the one answer to a link that does not show anything.
	invalidLink = "Bu bağlantı geçersiz ya da süresi dolmuş."
)

// maxLife is the furthest expiry a link can have.
func maxLife(now time.Time) time.Time { return now.AddDate(2, 0, 0) }

var (
	shareKey = regexp.MustCompile(`^[0-9a-f]{64}$`)
	shareID  = regexp.MustCompile(`^[0-9a-f]{12}$`)
	// layouts are how a link draws its pages; the first is the default.
	layouts = []string{"tabs", "stacked"}
	// screenID is the id rule of a published screen (internal/screens).
	screenID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	// titles are the built-in manager pages' names (web/src/exec/screens.ts).
	titles = map[string]string{"exec": "Özet", "exec-usage": "Kullanım", "exec-capacity": "Kapasite", "exec-inventory": "Envanter", "exec-teams": "Takımlar"}
)

// Target is what a link shows: a built-in manager page (kind "page") or a
// published screen (kind "screen", internal/pages) by id.
type Target struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Share is one link, kept under the hex SHA-256 of its token.
type Share struct {
	Targets []Target `json:"targets"`
	// Legacy is the one target of a 0.0.48 link, read from the file only:
	// decode moves it into Targets, so it is never written or listed.
	Legacy *Target `json:"target,omitempty"`
	// Layout is how a link with several pages draws them: "tabs" (a tab
	// row) or "stacked" (one under the other). 0.0.48 links have none: tabs.
	Layout    string     `json:"layout"`
	Label     string     `json:"label,omitempty"`
	CreatedBy string     `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Sealed is the token, sealed under SHARE_LINK_KEY (seal), base64; empty
	// for a link made without the key. It is never listed.
	Sealed string `json:"sealed,omitempty"`
}

func (sh Share) expired(now time.Time) bool { return sh.ExpiresAt != nil && !now.Before(*sh.ExpiresAt) }

func checkTarget(t Target) error {
	switch {
	case t.Kind == "page" && slices.Contains(ids, t.ID):
	case t.Kind == "screen" && screenID.MatchString(t.ID):
	default:
		return errors.New(`target must be {"kind":"page"} with a manager page id or {"kind":"screen"} with a screen id`)
	}
	return nil
}

// checkTargets: 1 to maxTargets valid targets, none twice.
func checkTargets(targets []Target) error {
	if len(targets) == 0 || len(targets) > maxTargets {
		return fmt.Errorf("targets must hold 1 to %d pages", maxTargets)
	}
	for i, t := range targets {
		if err := checkTarget(t); err != nil {
			return err
		}
		if slices.Contains(targets[:i], t) {
			return fmt.Errorf("target %s %s is given twice", t.Kind, t.ID)
		}
	}
	return nil
}

// describe names targets for the audit log: "page exec, screen ekran".
func describe(targets []Target) string {
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Kind + " " + t.ID
	}
	return strings.Join(names, ", ")
}

func checkShare(sh Share) error {
	if sh.Legacy != nil {
		return errors.New("target and targets are both set")
	}
	if err := checkTargets(sh.Targets); err != nil {
		return err
	}
	switch {
	case !slices.Contains(layouts, sh.Layout):
		return errors.New(`layout must be "tabs" or "stacked"`)
	case !screens.Text(sh.Label, 0, maxLabel):
		return fmt.Errorf("label must be at most %d characters", maxLabel)
	case !screens.Text(sh.CreatedBy, 0, maxUser):
		return errors.New("createdBy is not a user name")
	case sh.CreatedAt.IsZero():
		return errors.New("createdAt is missing")
	case sh.Sealed != "" && len(sh.Sealed) != sealedLength:
		return errors.New("sealed is not a sealed token")
	}
	if sh.Sealed != "" {
		if _, err := base64.StdEncoding.DecodeString(sh.Sealed); err != nil {
			return errors.New("sealed is not a sealed token")
		}
	}
	return nil
}

// sealedLength is the base64 length of nonce, 43-character token and tag.
var sealedLength = base64.StdEncoding.EncodedLen(12 + 43 + 16)

// UseShareKey turns on showing links again: secret is SHARE_LINK_KEY, whose
// SHA-256 is the AES-256-GCM key. "" leaves it off. Call it before serving.
func (s *Store) UseShareKey(secret string) {
	if secret == "" {
		s.aead = nil
		return
	}
	key := sha256.Sum256([]byte(secret))
	block, _ := aes.NewCipher(key[:]) // a 32-byte key never fails
	s.aead, _ = cipher.NewGCM(block)  // nor does the standard nonce size
}

// seal encrypts token for the link kept under id (its hex SHA-256), with a
// random 12-byte nonce and id as additional data: the result opens for that
// entry only. "" without a key.
func (s *Store) seal(id, token string) string {
	if s.aead == nil {
		return ""
	}
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce) // never fails (crypto/rand, Go 1.24+)
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(token), []byte(id)))
}

// unseal is the token of the link kept under id, or false: no key, nothing
// sealed, another key (a rotated Secret), another entry's ciphertext, or a
// token whose hash is not id. The error is never passed on: it would say nothing
// useful and must never carry key or token.
func (s *Store) unseal(id string, sh Share) (string, bool) {
	if s.aead == nil || sh.Sealed == "" {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(sh.Sealed)
	n := s.aead.NonceSize()
	if err != nil || len(raw) < n {
		return "", false
	}
	token, err := s.aead.Open(nil, raw[:n], raw[n:], []byte(id))
	if err != nil || hash(string(token)) != id {
		return "", false
	}
	return string(token), true
}

// newToken is 32 bytes from crypto/rand, base64url without padding (43
// characters, webui.ShareToken), and the hex SHA-256 it is kept under.
func newToken() (token, key string) {
	var b [32]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand, Go 1.24+)
	token = base64.RawURLEncoding.EncodeToString(b[:])
	return token, hash(token)
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// metricIDs are the custom metric ids the metric cards among widgets show.
func metricIDs(widgets []screens.Widget) []string {
	var out []string
	for _, w := range widgets {
		if id, ok := w.Options["metric"].(string); ok && w.Widget == "metric" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// page is one page a working link shows: its title and widgets (nil for a
// page that shows its built-in ones), and the custom metrics it may read.
// Target tells the UI which built-in page to draw when Widgets is nil.
type page struct {
	Target      Target           `json:"target"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	Widgets     []screens.Widget `json:"widgets"`
	// Namespaces are the screen's fixed namespaces: its cards show only these.
	Namespaces []string `json:"namespaces,omitempty"`
	// Metrics are the definitions (id, title, unit, view) of the custom
	// metrics the widgets show, from the shared screens file.
	Metrics []screens.Metric `json:"metrics"`
}

// meta is the answer of GET /api/share/meta.
type meta struct {
	Pages       []page    `json:"pages"`
	Layout      string    `json:"layout"`
	GeneratedAt time.Time `json:"generatedAt"`
	// Environment is the link's environment, when the app has more than one.
	Environment *envName `json:"environment,omitempty"`
}

// envName is an environment as the share page names it.
type envName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// lookup finds the pages token shows at now and the environment its link is
// pinned to; false for a token that shows nothing: links off, not a token,
// unknown, expired, of an environment no longer listed or now for editors
// only, or every target gone or no longer a manager screen (such a target is skipped).
func (s *Store) lookup(token string, now time.Time, shared screens.Snapshot) (pages []page, layout, env string, ok bool) {
	if !s.ShareLinks || !webui.ShareToken.MatchString(token) {
		return nil, "", "", false
	}
	env, sh, found := s.linkByKey(hash(token))
	if !found || sh.expired(now) || !s.shareable(env) {
		return nil, "", "", false
	}
	data := s.snapshot()
	for _, t := range sh.Targets {
		if p, ok := resolve(data, t, shared); ok {
			pages = append(pages, p)
		}
	}
	return pages, sh.Layout, env, len(pages) > 0
}

// resolve is what a target shows. A manager page shows what a viewer would
// see on it: the page as editors saved it, else the shared file's manager
// screen for everyone that replaces it, else the built-in page.
func resolve(data file, t Target, shared screens.Snapshot) (page, bool) {
	p := page{Target: t}
	switch t.Kind {
	case "page":
		p.Title, p.Widgets = titles[t.ID], data.Pages[t.ID].Widgets
		if p.Widgets == nil {
			for _, screen := range shared.Screens {
				if screen.Replaces == t.ID && screen.Audience == "manager" && len(screen.Groups) == 0 {
					p.Title, p.Description, p.Widgets, p.Namespaces = screen.Title, screen.Description, screen.Widgets, screen.Namespaces
					break
				}
			}
		}
	case "screen":
		screen, found := data.Screens[t.ID]
		if !found || screen.Audience != "manager" {
			return page{}, false
		}
		p.Title, p.Description, p.Widgets, p.Namespaces = screen.Title, screen.Description, screen.Widgets, screen.Namespaces
	}
	return p, p.Title != ""
}

// Views are the viewer answers a link reads. A nil one is a route that is
// off (no THANOS_URL, no report): it answers 404 like the app's own route.
type Views struct {
	Dashboard func(ctx context.Context) any
	// Insight gets the custom metrics the shared pages show; it sends no other.
	Insight func(metrics map[string]bool) any
	Report  func() any
}

// Public answers the links' routes, which the login proxy lets through
// without login and roles.Guard does not wrap: GET /api/share/meta (the pages)
// and /api/share/dashboard, /insight and /report (its data), each with the
// token in exactly one X-Share-Token header (webui.ShareHeader), never in the
// path. shared gives the shared screens file, for the metric definitions;
// views gives the viewer answers of an environment, false when it has none.
// The environment is the one the link is pinned to, never one a request names.
func (s *Store) Public(shared func() screens.Snapshot, views func(env string) (Views, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", webui.ShareHeader) // the answer depends on the token
		if !webui.GetOnly(w, r) {
			return
		}
		part := strings.TrimPrefix(r.URL.Path, "/api/share/")
		token := ""
		if values := r.Header.Values(webui.ShareHeader); len(values) == 1 {
			token = values[0] // lookup checks its shape before hashing it
		}
		file := shared()
		now := time.Now()
		pages, layout, env, found := s.lookup(token, now, file)
		var v Views
		if found {
			v, found = views(env)
		}
		if !found {
			fail(w, http.StatusNotFound, invalidLink)
			return
		}
		metrics := map[string]bool{} // the union over the link's pages
		for i, p := range pages {
			ids := metricIDs(p.Widgets)
			pages[i].Metrics = []screens.Metric{}
			for _, m := range file.Metrics {
				if slices.Contains(ids, m.ID) {
					pages[i].Metrics = append(pages[i].Metrics, m)
				}
			}
			for _, id := range ids {
				metrics[id] = true
			}
		}
		switch {
		case part == "meta":
			answer := meta{Pages: pages, Layout: layout, GeneratedAt: now.UTC()}
			if e, _ := s.env(env); len(s.envs) > 1 { // one environment is not named, as before 0.0.53
				answer.Environment = &envName{ID: e.ID, Name: e.Name}
			}
			webui.WriteJSON(w, r, answer)
		case part == "dashboard" && v.Dashboard != nil:
			webui.WriteJSON(w, r, v.Dashboard(r.Context()))
		case part == "insight" && v.Insight != nil:
			webui.WriteJSON(w, r, v.Insight(metrics))
		case part == "report" && v.Report != nil:
			webui.WriteJSON(w, r, v.Report())
		default:
			fail(w, http.StatusNotFound, invalidLink)
		}
	})
}
