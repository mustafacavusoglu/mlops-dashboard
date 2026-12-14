package webui

// Adversarial tests for the share routes (0.0.48): a path the login proxy
// lets through without login (deploy/openshift.yaml, --skip-auth-regex) must
// only ever reach the share handlers, whatever the server's own routing does
// with dots, slashes and percent-encoding; and the frameable headers must
// stay on the share routes alone.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// skipAuth are the regexes of deploy/openshift.yaml (deploy/install_test.go
// holds the template to them). openshift/oauth-proxy (release-4.4,
// oauthproxy.go IsWhitelistedPath) matches them against req.URL.Path: the
// decoded path, without the query, case-sensitive; the upstream then gets
// the raw RequestURI (setProxyDirector, req.URL.Opaque = req.RequestURI).
var skipAuth = []*regexp.Regexp{
	regexp.MustCompile(`^/share$`),
	regexp.MustCompile(`^/api/share/(meta|dashboard|insight|report)$`),
	regexp.MustCompile(`^/assets/[A-Za-z0-9_-][A-Za-z0-9._-]*$`),
}

func proxySkips(rawPath string) bool {
	u, err := url.Parse(rawPath)
	if err != nil {
		return false
	}
	for _, re := range skipAuth {
		if re.MatchString(u.Path) {
			return true
		}
	}
	return false
}

func TestASkippedPathNeverReachesAGuardedHandler(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"index.html": "<html>app</html>", "assets/app-1.js": "js", "assets/app-1.js.gz": "gz"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// the same two-level mux as cmd/dashboard/main.go: /api/share/ public, every other /api/ guarded
	var reached []string
	guarded := http.NewServeMux()
	guarded.Handle("/api/share/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = append(reached, "public "+r.URL.Path)
		WriteJSON(w, r, map[string]string{"view": "share"})
	}))
	guarded.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = append(reached, "guard "+r.URL.Path)
		WriteJSON(w, r, map[string]string{"secret": "yes"})
	}))
	handler := New(guarded, dir, true, []string{"https://app.powerbi.com"})
	tok := strings.Repeat("aZ0_-", 8) + "abc"

	paths := []string{
		// the honest ones
		"/share", "/share?theme=dark", "/api/share/meta", "/api/share/dashboard", "/api/share/insight", "/api/share/report", "/assets/app-1.js",
		// the old token-in-path forms: never skipped, never a share page
		"/share/" + tok, "/api/share/" + tok, "/api/share/" + tok + "/dashboard", "/api/share/" + tok + "/insight", "/api/share/" + tok + "/report",
		// dot segments, raw
		"/api/share/meta/../../dashboard", "/api/share/meta/../pages", "/api/share/dashboard/../../pages/shares", "/api/share/dashboard/../../../api/pages",
		"/api/share/meta/..", "/api/share/../pages", "/api/share/../../api/pages", "/api/share/./meta", "/api/share/meta/./dashboard",
		"/api/share/" + tok + "/../../dashboard", "/api/share/" + tok + "/../pages", "/api/share/" + tok + "/../share/" + tok + "/dashboard",
		"/share/../api/pages", "/share/" + tok + "/../../api/pages", "/share/./", "/share/..", "/api/../share", "/x/../share",
		"/assets/../api/pages", "/assets/app-1.js/../../api/pages", "/assets/x/../../api/pages", "/assets/..", "/assets/.",
		// dot segments, percent-encoded (decoded by the proxy for matching, by this server for routing)
		"/api/share/meta%2F..%2F..%2Fpages", "/api/share/dashboard%2F..%2Fpages%2Fshares", "/api/share/%2E%2E/pages", "/api/share/%2e%2e%2f%2e%2e%2fapi%2fpages",
		"/api/share/" + tok + "%2F..%2F..%2Fpages", "/api/share/" + tok + "%2Fdashboard", "/share%2F..%2Fapi%2Fpages", "/share%2F" + tok,
		"/assets/..%2F..%2Fapi%2Fpages", "/assets/app-1.js%2F..%2F..%2Fapi%2Fpages",
		"/api/share/meta%2f%2e%2e%2fpages", "/api/share/%252e%252e/pages", "/api/share/meta%252F..%252Fpages", "/api/share/%6deta", "/%73hare",
		// slashes, case, separators, query
		"/api/share//meta", "/api/share/meta//", "//api/share/meta/../pages", "//share", "/api/share", "/api/share/", "/API/share/meta", "/api/Share/meta", "/SHARE", "/Share",
		"/api/share/DASHBOARD", "/api/share/dashboard/", "/api/share/meta;x", "/api/share/meta?x=/api/pages", "/api/share/dashboard?../../pages", "/share?x=/api/pages",
		"/api/share/meta%00", "/api/share/dashboard%00/../pages", "/api/share/meta%20", "/api/share/dashboard%09", "/share%00", "/share%20", "/share;x",
		"/api/share/" + strings.Repeat("%41", 43), "/api/share/meta%2e", "/api/share/pages", "/api/share/meta/x", "/api/share/meta/" + tok,
		"/share/", "/share/x", "/share/" + tok + "/", "/share/" + tok + "x", "/share/" + tok[:42], "/share/" + tok + "?x=1", "/share/" + tok + "%2F", "/sharex",
		"/healthz", "/api/me", "/api/pages", "/api/pages/shares", "/api/dashboard", "/api/insight", "/api/report", "/api/litellm", "/api/history", "/",
	}
	for _, path := range paths {
		reached = nil
		req, err := http.NewRequest(http.MethodGet, "http://izleme.example"+path, nil)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		req.RequestURI = path
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if !proxySkips(path) {
			continue // needs login at the proxy: whatever it does here is behind the session
		}
		for _, r := range reached {
			if strings.HasPrefix(r, "guard ") {
				t.Errorf("%s passes the proxy without login and reaches a guarded handler: %s", path, r)
			}
		}
		if rec.Code != http.StatusOK && rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d; a skipped path is answered here, never redirected", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: a guarded answer: %s", path, rec.Body)
		}
	}
	// whatever the server redirects (its mux cleans dot segments) must point at a path the proxy guards
	for _, path := range paths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if loc := rec.Header().Get("Location"); loc != "" && proxySkips(loc) && !strings.HasPrefix(loc, "/api/share/") && loc != "/share" {
			t.Errorf("%s redirects to %s, which passes the proxy without login", path, loc)
		}
	}
}

// The share headers (frameable by the configured sites, no-store, noindex)
// are on /share and /api/share/... and on nothing else: not on the assets
// the share page loads, not on an editor's route, not on the root, not on
// the old /share/<token> form, which is a 404 like any path that takes a token.
func TestFrameableHeadersStayOnTheShareRoutes(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<html>app</html>", "assets/app-1.js": "js"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { WriteJSON(w, r, map[string]string{"ok": "yes"}) })
	handler := New(api, dir, true, []string{"https://app.powerbi.com"})
	tok := strings.Repeat("aZ0_-", 8) + "abc"
	get := func(method, path string) http.Header {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec.Header()
	}
	for _, path := range []string{"/share", "/share?theme=dark", "/api/share/meta", "/api/share/report", "/api/share/" + tok, "/api/share/kisa"} {
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost} {
			h := get(method, path)
			csp := h.Get("Content-Security-Policy")
			if csp != "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors https://app.powerbi.com" ||
				h.Get("X-Frame-Options") != "" || h.Get("Cache-Control") != "no-store" || h.Get("X-Robots-Tag") != "noindex" || h.Get("Referrer-Policy") != "no-referrer" ||
				h.Get("Cross-Origin-Resource-Policy") != "same-origin" || h.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("%s %s: %v", method, path, h)
			}
		}
	}
	for _, path := range []string{"/", "/index.html", "/assets/app-1.js", "/api/pages", "/api/pages/shares", "/api/dashboard", "/healthz", "/share/", "/share/" + tok, "/share/kisa",
		"/sharex", "/sharex/" + tok, "/api/sharex/" + tok, "/SHARE", "/SHARE/" + tok, "/x/share", "/x/share/" + tok} {
		h := get(http.MethodGet, path)
		if !strings.HasSuffix(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || h.Get("X-Frame-Options") != "DENY" || h.Get("X-Robots-Tag") != "" || strings.Contains(h.Get("Content-Security-Policy"), "powerbi") {
			t.Errorf("%s: %v", path, h)
		}
	}
	// the share page is the app's index.html, never a file named by the path, with no caching
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/share", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "<html>app</html>" || rec.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("share page: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	// a token-shaped path is a 404 with the app's usual headers, never the share page
	for _, path := range []string{"/share/" + tok, "/share/" + tok + "/"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "app") || rec.Header().Get("Cache-Control") == "no-store" {
			t.Errorf("%s: %d %v %s", path, rec.Code, rec.Header(), rec.Body)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, "/share", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s share page: %d", method, rec.Code)
		}
	}
}
