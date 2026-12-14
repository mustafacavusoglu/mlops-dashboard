package webui

// Regression tests for the security review of 2026-12 (F-02, F-12).

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryResponseCarriesSecurityHeaders(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/panic" {
			panic("bad object")
		}
		WriteJSON(w, r, map[string]string{"ok": "yes"})
	})
	handler := New(api, dir, false, nil)
	for _, path := range []string{"/", "/api/x", "/healthz", "/api/panic", "/../../etc/passwd"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		h := rec.Header()
		if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self'") ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers %v", path, h)
		}
		if strings.Contains(rec.Body.String(), "root:") {
			t.Errorf("%s left the web directory", path)
		}
		// a panic in a handler is a 500 for that request only, with no detail in the body
		if path == "/api/panic" && (rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "bad object")) {
			t.Errorf("panic: status %d body %q", rec.Code, rec.Body)
		}
	}
	post := httptest.NewRecorder()
	if GetOnly(post, httptest.NewRequest(http.MethodPost, "/api/x", nil)) || post.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST allowed: %d", post.Code)
	}
}

// Share links (0.0.48): only /share and /api/share/* may be framed, and only
// by the configured origins; everything else keeps DENY. Off: /share is 404.
func TestShareRoutesMayBeFramedByTheConfiguredOriginsOnly(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { WriteJSON(w, r, map[string]string{"ok": "yes"}) })
	token := strings.Repeat("a", 22) + strings.Repeat("_-", 10) + "Z"
	get := func(handler http.Handler, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	on := New(api, dir, true, []string{"https://app.powerbi.com", "https://bi.example.test"})
	for _, path := range []string{"/share", "/share?theme=dark", "/api/share/meta", "/api/share/dashboard"} {
		rec := get(on, path)
		h := rec.Header()
		if !strings.HasSuffix(h.Get("Content-Security-Policy"), "frame-ancestors https://app.powerbi.com https://bi.example.test") || h.Get("X-Frame-Options") != "" ||
			h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Robots-Tag") != "noindex" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", path, h)
		}
	}
	if rec := get(on, "/share"); rec.Code != http.StatusOK || rec.Body.String() != "<html>app</html>" {
		t.Errorf("share page: %d %q", rec.Code, rec.Body)
	}
	// no path takes a token: the old /share/<token> is a 404, whatever follows /share/
	for _, path := range []string{"/share/", "/share/" + token, "/share/" + token + "/", "/share/" + token + "x", "/share/kisa", "/share/index.html"} {
		if rec := get(on, path); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "app") {
			t.Errorf("%s: %d %q, want 404", path, rec.Code, rec.Body)
		}
	}
	// every other route keeps today's headers, /share/<token> included
	for _, path := range []string{"/", "/api/pages", "/sharex", "/api/sharex", "/healthz", "/exec", "/share/", "/share/" + token, "/SHARE"} {
		h := get(on, path).Header()
		if !strings.HasSuffix(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || h.Get("X-Frame-Options") != "DENY" || h.Get("X-Robots-Tag") != "" {
			t.Errorf("%s: headers %v", path, h)
		}
	}
	// no origins: share pages cannot be framed either
	if h := get(New(api, dir, true, nil), "/share").Header(); !strings.HasSuffix(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("no origins: %v", h)
	}
	// off: no share page, and the share routes keep DENY
	off := New(api, dir, false, []string{"https://app.powerbi.com"})
	if rec := get(off, "/share"); rec.Code != http.StatusNotFound || rec.Header().Get("X-Frame-Options") != "DENY" || strings.Contains(rec.Body.String(), "app") {
		t.Errorf("off: %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
	if h := get(off, "/api/share/meta").Header(); h.Get("X-Frame-Options") != "DENY" || strings.Contains(h.Get("Content-Security-Policy"), "powerbi") {
		t.Errorf("off, API: %v", h)
	}
}

// failingWriter is a client that went away: every body write fails.
type failingWriter struct{ *httptest.ResponseRecorder }

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// A share link's token never reaches the log: it travels in ShareHeader,
// and the log lines name the path only, not from a failed response write,
// not from a panic. A token-shaped segment a client puts in a path is
// redacted all the same.
func TestLogsNeverCarryAShareToken(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	token := strings.Repeat("Ab3_-", 8) + "xyz" // 43 characters
	for _, path := range []string{"/api/share/meta", "/api/share/dashboard", "/share", "/api/share/" + token + "/dashboard", "/share/" + token} {
		req := func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Header.Set(ShareHeader, token)
			return r
		}
		WriteJSON(failingWriter{httptest.NewRecorder()}, req(), map[string]int{"a": 1})
		panics := secure(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { panic("boom at " + r.URL.Path) }), true, "'none'")
		recorder := httptest.NewRecorder()
		panics.ServeHTTP(recorder, req())
		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("%s: status %d", path, recorder.Code)
		}
	}
	out := logs.String()
	if strings.Contains(out, token) || !strings.Contains(out, `panic serving GET "/api/share/meta"`) || !strings.Contains(out, "/api/share/<token>/dashboard") ||
		!strings.Contains(out, "panic serving GET \"/share/<token>\"") {
		t.Fatalf("logs:\n%s", out)
	}
	if got := Redact("x /share/" + token + " /api/share/" + token + "/report"); got != "x /share/<token> /api/share/<token>/report" {
		t.Fatalf("Redact = %q", got)
	}
}
