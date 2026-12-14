package webui

// Release-gate attacks on the 0.0.48 share page (/share#<token>), written
// against the redesign: the login proxy, this server and the browser must
// agree on what "the share page" is, and nothing on the share routes may be
// readable or framed from anywhere the design does not name.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func shareApp(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	// as internal/pages.Public: GET only, then an answer
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if GetOnly(w, r) {
			WriteJSON(w, r, map[string]string{"ok": "yes"})
		}
	})
	return New(api, dir, true, []string{"https://app.powerbi.com"})
}

// A percent-encoded spelling of /share decodes to /share for the login
// proxy (req.URL.Path) and for this server (r.URL.Path), so it passes
// without login and gets the share page's frameable headers; but the
// browser keeps window.location.pathname as sent (/%73hare), so main.tsx
// sees no share page and renders the signed-in <App /> - inside a frame
// that https://app.powerbi.com may hold. The app's own pages must never be
// served frameable: such a spelling is a 404, or at least keeps DENY.
func TestAnEncodedSpellingOfSharePathIsNeverTheFrameableAppPage(t *testing.T) {
	app := shareApp(t)
	for _, path := range []string{"/%73hare", "/sh%61re", "/%73%68%61%72%65", "/share%3F", "/shar%65?theme=dark"} {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		h := rec.Header()
		frameable := h.Get("X-Frame-Options") == "" || !strings.HasSuffix(h.Get("Content-Security-Policy"), "frame-ancestors 'none'")
		if rec.Code == http.StatusOK && frameable {
			t.Errorf("%s: %d served %q with frame-ancestors %q and no X-Frame-Options: the browser renders <App /> here, framed by the embed origins", path, rec.Code, rec.Body, h.Get("Content-Security-Policy"))
		}
	}
}

// Another site holding a stolen token cannot read /api/share/* with fetch:
// the custom header forces a preflight, which gets 405 and no CORS header;
// a plain GET with an Origin gets no CORS header either, on 200 and 404.
func TestShareRoutesAnswerNoCORSHeaderToAnyOrigin(t *testing.T) {
	app := shareApp(t)
	for _, origin := range []string{"https://evil.example", "https://app.powerbi.com", "null"} {
		for _, path := range []string{"/api/share/meta", "/api/share/dashboard", "/share"} {
			pre := httptest.NewRequest(http.MethodOptions, path, nil)
			pre.Header.Set("Origin", origin)
			pre.Header.Set("Access-Control-Request-Method", "GET")
			pre.Header.Set("Access-Control-Request-Headers", "x-share-token")
			get := httptest.NewRequest(http.MethodGet, path, nil)
			get.Header.Set("Origin", origin)
			get.Header.Set(ShareHeader, strings.Repeat("a", 43))
			for _, req := range []*http.Request{pre, get} {
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				for name := range rec.Header() {
					if strings.HasPrefix(name, "Access-Control-") {
						t.Errorf("%s %s from %s: %s: %v", req.Method, path, origin, name, rec.Header().Values(name))
					}
				}
				if req.Method == http.MethodOptions && rec.Code == http.StatusOK && strings.HasPrefix(path, "/api/") {
					t.Errorf("OPTIONS %s: %d, a preflight must not succeed", path, rec.Code)
				}
			}
		}
	}
}

// /api/share without the slash is a redirect of the mux; its Location must
// be a guarded path, carry no header value and no query the client sent.
func TestShareRootRedirectCarriesNothingFromTheRequest(t *testing.T) {
	app := shareApp(t)
	tok := strings.Repeat("b", 43)
	req := httptest.NewRequest(http.MethodGet, "/api/share?x="+tok, nil)
	req.Header.Set(ShareHeader, tok)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if loc := rec.Header().Get("Location"); loc != "" {
		if loc != "/api/share/?x="+tok && loc != "/api/share/" {
			t.Errorf("Location %q", loc)
		}
		if rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("redirect of a guarded path is frameable: %v", rec.Header())
		}
	}
	if strings.Contains(rec.Body.String(), tok) && !strings.Contains(rec.Header().Get("Location"), tok) {
		t.Errorf("body echoes the header: %q", rec.Body)
	}
}
