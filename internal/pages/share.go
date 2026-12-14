package pages

// Share links (SHARE_LINKS=on): an editor makes a link that shows one manager
// page or one published manager screen to whoever holds it, without login,
// e.g. in a Power BI dashboard. The link shows what a viewer sees on that
// page and nothing more: the viewer answers of /api/dashboard, /api/insight
// (custom metrics only those the page shows) and /api/report.
//
// The token is 32 random bytes, shown once to the editor who made it. Only its
// SHA-256 is kept (pages.json, shares); it is never written or logged. The link
// is /share#<token>: browsers never send the fragment, and the share page sends
// the token in the X-Share-Token header, so it is in no path or query any
// access log (router, login proxy, app) can record. A missing, malformed,
// unknown, expired or revoked token, or one whose page is gone, gets the same
// 404, so an answer tells nothing about which links exist.

import (
	"context"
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
	maxLabel  = 60
	maxUser   = 120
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
	Target    Target     `json:"target"`
	Label     string     `json:"label,omitempty"`
	CreatedBy string     `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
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

func checkShare(sh Share) error {
	if err := checkTarget(sh.Target); err != nil {
		return err
	}
	switch {
	case !screens.Text(sh.Label, 0, maxLabel):
		return fmt.Errorf("label must be at most %d characters", maxLabel)
	case !screens.Text(sh.CreatedBy, 0, maxUser):
		return errors.New("createdBy is not a user name")
	case sh.CreatedAt.IsZero():
		return errors.New("createdAt is missing")
	}
	return nil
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

// view is what a working link shows: the page's title and widgets (nil for a
// page that shows its built-in ones), and the custom metrics it may read.
// Target tells the UI which built-in page to draw when Widgets is nil.
type view struct {
	Target      Target           `json:"target"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	Widgets     []screens.Widget `json:"widgets"`
	// Namespaces are the screen's fixed namespaces: its cards show only these.
	Namespaces []string `json:"namespaces,omitempty"`
	// Metrics are the definitions (id, title, unit, view) of the custom
	// metrics the widgets show, from the shared screens file.
	Metrics     []screens.Metric `json:"metrics"`
	GeneratedAt time.Time        `json:"generatedAt"`
}

// lookup finds what token shows at now; false for a token that shows nothing:
// links off, not a token, unknown, expired, or a target that is gone or is no
// longer a manager screen. A manager page shows what a viewer would see on
// it: the page as editors saved it, else the shared file's manager screen for
// everyone that replaces it, else the built-in page.
func (s *Store) lookup(token string, now time.Time, shared screens.Snapshot) (view, bool) {
	if !s.ShareLinks || !webui.ShareToken.MatchString(token) {
		return view{}, false
	}
	data := s.snapshot()
	sh, found := data.Shares[hash(token)]
	if !found || sh.expired(now) {
		return view{}, false
	}
	v := view{Target: sh.Target, GeneratedAt: now.UTC()}
	switch sh.Target.Kind {
	case "page":
		v.Title, v.Widgets = titles[sh.Target.ID], data.Pages[sh.Target.ID].Widgets
		if v.Widgets == nil {
			for _, screen := range shared.Screens {
				if screen.Replaces == sh.Target.ID && screen.Audience == "manager" && len(screen.Groups) == 0 {
					v.Title, v.Description, v.Widgets, v.Namespaces = screen.Title, screen.Description, screen.Widgets, screen.Namespaces
					break
				}
			}
		}
	case "screen":
		screen, found := data.Screens[sh.Target.ID]
		if !found || screen.Audience != "manager" {
			return view{}, false
		}
		v.Title, v.Description, v.Widgets, v.Namespaces = screen.Title, screen.Description, screen.Widgets, screen.Namespaces
	}
	return v, v.Title != ""
}

// listed is a link as GET /api/pages/shares shows it to editors.
type listed struct {
	ID string `json:"id"`
	Share
}

// listShares lists the links that still work at now; expired ones are dropped.
func (s *Store) listShares(now time.Time) []listed {
	out := []listed{} // [] not null in JSON
	for key, sh := range s.snapshot().Shares {
		if !sh.expired(now) {
			out = append(out, listed{ID: key[:shareIDLength], Share: sh})
		}
	}
	slices.SortFunc(out, func(a, b listed) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

// Views are the viewer answers a link reads. A nil one is a route that is
// off (no THANOS_URL, no report): it answers 404 like the app's own route.
type Views struct {
	Dashboard func(ctx context.Context) any
	// Insight gets the custom metrics the shared page shows; it sends no other.
	Insight func(metrics map[string]bool) any
	Report  func() any
}

// Public answers the links' routes, which the login proxy lets through
// without login and roles.Guard does not wrap: GET /api/share/meta (the page)
// and /api/share/dashboard, /insight and /report (its data), each with the
// token in exactly one X-Share-Token header (webui.ShareHeader), never in the
// path. shared gives the shared screens file, for the metric definitions.
func (s *Store) Public(shared func() screens.Snapshot, views Views) http.Handler {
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
		v, found := s.lookup(token, time.Now(), file)
		if !found {
			fail(w, http.StatusNotFound, invalidLink)
			return
		}
		metrics := map[string]bool{}
		for _, id := range metricIDs(v.Widgets) {
			metrics[id] = true
		}
		switch {
		case part == "meta":
			v.Metrics = []screens.Metric{}
			for _, m := range file.Metrics {
				if metrics[m.ID] {
					v.Metrics = append(v.Metrics, m)
				}
			}
			webui.WriteJSON(w, r, v)
		case part == "dashboard" && views.Dashboard != nil:
			webui.WriteJSON(w, r, views.Dashboard(r.Context()))
		case part == "insight" && views.Insight != nil:
			webui.WriteJSON(w, r, views.Insight(metrics))
		case part == "report" && views.Report != nil:
			webui.WriteJSON(w, r, views.Report())
		default:
			fail(w, http.StatusNotFound, invalidLink)
		}
	})
}
