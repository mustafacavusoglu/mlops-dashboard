package webui

// Regression tests for the security review of 2026-12 (F-02, F-12).

import (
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
	handler := New(api, dir)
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
