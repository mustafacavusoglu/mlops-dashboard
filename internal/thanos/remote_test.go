package thanos

import (
	"context"
	"crypto/x509"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Another environment's Thanos gets that environment's token, over TLS
// checked against the given roots, and a redirect elsewhere is not followed:
// the other host never sees the token.
func TestRemoteThanosTokenStaysOnItsHost(t *testing.T) {
	var mu sync.Mutex
	var seen, elsewhereSeen []string
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		elsewhereSeen = append(elsewhereSeen, r.Header.Get("Authorization"))
		mu.Unlock()
	}))
	defer elsewhere.Close()
	redirect := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		if redirect {
			http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1,"2"]}]}}`))
	}))
	defer server.Close()
	tokenFile := filepath.Join(t.TempDir(), "prod.token")
	if err := os.WriteFile(tokenFile, []byte("uzak-thanos-tokeni\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	roots.AddCert(elsewhere.Certificate())
	client := NewWith(server.URL, time.Second, tokenFile, roots)
	ctx := context.Background()
	if series, err := client.Query(ctx, "up", time.Unix(1, 0)); err != nil || len(series) != 1 {
		t.Fatalf("query: %v %v", series, err)
	}
	redirect = true
	if _, err := client.Query(ctx, "up", time.Unix(1, 0)); err == nil || strings.Contains(err.Error(), "uzak-thanos-tokeni") {
		t.Fatalf("redirected query: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(elsewhereSeen) != 0 {
		t.Fatalf("the other host saw %q", elsewhereSeen)
	}
	if len(seen) != 2 || seen[0] != "GET Bearer uzak-thanos-tokeni" || seen[1] != seen[0] {
		t.Fatalf("the environment's Thanos saw %q", seen)
	}
}

// Certificates are always checked: a server the roots do not trust gets no request.
func TestRemoteThanosChecksTheCertificate(t *testing.T) {
	var hits int
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer server.Close()
	client := NewWith(server.URL, time.Second, "/missing/token", x509.NewCertPool())
	if _, err := client.Query(context.Background(), "up", time.Unix(1, 0)); err == nil {
		t.Fatal("an untrusted server answered")
	}
	if hits != 0 {
		t.Fatalf("the untrusted server saw %d requests", hits)
	}
}

// A pod that reads several clusters says which one failed: a named client's
// log line and error begin with the environment, never with the token.
func TestNamedClientSaysWhichEnvironmentFailed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()
	tokenFile := filepath.Join(t.TempDir(), "prod.token")
	if err := os.WriteFile(tokenFile, []byte("uzak-thanos-tokeni"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	_, err := NewWith(server.URL, time.Second, tokenFile, nil).Named("prod").Query(context.Background(), "up", time.Unix(1, 0))
	if err == nil || err.Error() != "prod thanos /api/v1/query: HTTP 401" {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(logs.String(), "prod thanos /api/v1/query: HTTP 401") || strings.Contains(logs.String(), "uzak-thanos-tokeni") {
		t.Fatalf("log = %q", logs.String())
	}
}
