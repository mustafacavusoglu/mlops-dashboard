package litellm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Another environment's LiteLLM is reached with the roots it is given
// (<id>.ca.crt): without them its certificate is refused, and TLS below 1.2 is too.
func TestRemoteClientTrustsItsRoots(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) }))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())

	if _, err := NewRemoteClient(server.URL, "sk-ornek", time.Second, nil).Get(context.Background(), "/tag/list", nil); err == nil {
		t.Fatal("a certificate of a private CA was trusted without that CA")
	}
	if _, err := NewRemoteClient(server.URL, "sk-ornek", time.Second, roots).Get(context.Background(), "/tag/list", nil); err != nil {
		t.Fatalf("with its CA: %v", err)
	}

	old := httptest.NewUnstartedServer(server.Config.Handler)
	old.TLS = &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}
	old.StartTLS()
	defer old.Close()
	if _, err := NewRemoteClient(old.URL, "sk-ornek", time.Second, roots).Get(context.Background(), "/tag/list", nil); err == nil {
		t.Fatal("TLS 1.1 was accepted")
	}
}

// The key reaches its own LiteLLM only: a redirect is not followed and a
// request to another host is refused before it leaves, local and remote alike.
func TestTheKeyGoesToItsOwnHostOnly(t *testing.T) {
	for _, remote := range []bool{false, true} {
		var elsewhere atomic.Int64
		start := httptest.NewServer
		if remote {
			start = httptest.NewTLSServer
		}
		other := start(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
		own := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
		}))
		client := NewClient(own.URL, "sk-gizli", time.Second)
		if remote {
			roots := x509.NewCertPool()
			roots.AddCert(own.Certificate())
			client = NewRemoteClient(own.URL, "sk-gizli", time.Second, roots)
		}

		if _, err := client.Get(context.Background(), "/key/list", nil); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
			t.Errorf("remote %t: redirect: %v", remote, err)
		}
		req, _ := http.NewRequest(http.MethodGet, other.URL+"/key/list", nil)
		req.Header.Set("Authorization", "Bearer sk-gizli")
		if res, err := client.http.Do(req); err == nil || !strings.Contains(err.Error(), "another host refused") {
			if res != nil {
				res.Body.Close()
			}
			t.Errorf("remote %t: a request to another host: %v", remote, err)
		}
		if elsewhere.Load() != 0 {
			t.Errorf("remote %t: another host got %d requests", remote, elsewhere.Load())
		}
		own.Close()
		other.Close()
	}
}

// A remote environment without litellmURL names environments.yaml, not the
// local settings; the UI matches "ayarlı değil" in both.
func TestRemoteNotConfigured(t *testing.T) {
	rec := httptest.NewRecorder()
	NewRemoteHandler("", "", time.Second, nil).Named("prod").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(body, "Bu ortamda LiteLLM adresi ayarlı değil (environments.yaml: litellmURL).") || strings.Contains(body, "LITELLM_URL") {
		t.Fatalf("status %d: %s", rec.Code, body)
	}
}
