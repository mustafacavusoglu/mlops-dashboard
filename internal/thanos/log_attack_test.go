package thanos

import (
	"bytes"
	"context"
	"crypto/x509"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Adversarial: a Thanos (or whatever sits in front of it: a misconfigured
// oauth-proxy, a debugging echo, a load balancer error page) that quotes the
// request headers in its error body. client.get logs the first 200 bytes of
// every non-200 body, so a remote environment's long-lived ServiceAccount
// token lands in the pod log, which a namespace "view" role can read while
// the environments Secret it cannot. Rule 3 of the contract: never logged.
func TestThanosErrorBodyNeverLogsTheToken(t *testing.T) {
	const token = "uzak-thanos-tokeni-sir"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Unauthorized: bad credentials in " + r.Header.Get("Authorization")))
	}))
	defer server.Close()
	tokenFile := filepath.Join(t.TempDir(), "prod.token")
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())

	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	client := NewWith(server.URL, time.Second, tokenFile, roots)
	_, err := client.Query(context.Background(), "up", time.Unix(1, 0))
	if err == nil {
		t.Fatal("a 401 answered without an error")
	}
	if strings.Contains(err.Error(), token) {
		t.Errorf("the token is in the error returned to the caller: %q", err)
	}
	if strings.Contains(logged.String(), token) {
		t.Errorf("the token is in the log:\n%s", logged.String())
	}
}
