package cluster

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"monitor/internal/model"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const remoteToken = "uzak-kume-tokeni-sir"

// recorder is a TLS API server that answers an empty PodList and records
// the method and Authorization header of each request.
type recorder struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

func newRecorder(t *testing.T, handler http.HandlerFunc) *recorder {
	r := &recorder{}
	r.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.seen = append(r.seen, req.Method+" "+req.Header.Get("Authorization"))
		r.mu.Unlock()
		if handler != nil {
			handler(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"PodList","items":[]}`))
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *recorder) requests() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

// caFile writes the test server's certificate as a PEM bundle.
func caFile(t *testing.T, server *httptest.Server) string {
	path := filepath.Join(t.TempDir(), "ca.crt")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(path, block, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func tokenFile(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "prod.token")
	if err := os.WriteFile(path, []byte(remoteToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func remoteClients(t *testing.T, server *httptest.Server) Clients {
	roots, err := TrustedRoots(caFile(t, server))
	if err != nil {
		t.Fatal(err)
	}
	clients, err := NewRemoteClients(server.URL, tokenFile(t), roots)
	if err != nil {
		t.Fatal(err)
	}
	return clients
}

// A remote cluster's clients read and nothing else, with the token of the
// Secret and the CA bundle of the Secret.
func TestRemoteClientsOnlyRead(t *testing.T) {
	server := newRecorder(t, nil)
	pods := remoteClients(t, server.Server).Dynamic.Resource(Pods).Namespace("kredi-skor")
	ctx := context.Background()
	if _, err := pods.List(ctx, metav1.ListOptions{}); err != nil {
		t.Fatalf("list: %v", err)
	}
	pod := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Pod", "metadata": map[string]any{"name": "p"}}}
	if _, err := pods.Create(ctx, pod, metav1.CreateOptions{}); err == nil || !strings.Contains(err.Error(), "the app only reads") {
		t.Errorf("create: %v", err)
	}
	if err := pods.Delete(ctx, "p", metav1.DeleteOptions{}); err == nil || !strings.Contains(err.Error(), "the app only reads") {
		t.Errorf("delete: %v", err)
	}
	if got := server.requests(); len(got) != 1 || got[0] != "GET Bearer "+remoteToken {
		t.Fatalf("the API server saw %q", got)
	}
}

// The token goes to the environment's API server and nowhere else: a
// redirect to another host is refused before anything is sent there.
func TestRemoteTokenStaysOnItsHost(t *testing.T) {
	elsewhere := newRecorder(t, nil)
	server := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusFound)
	})
	pods := remoteClients(t, server.Server).Dynamic.Resource(Pods).Namespace("kredi-skor")
	if _, err := pods.List(context.Background(), metav1.ListOptions{}); err == nil {
		t.Fatal("a redirected list succeeded")
	}
	if got := elsewhere.requests(); len(got) != 0 {
		t.Fatalf("the other host saw %q", got)
	}
	if got := server.requests(); len(got) == 0 || got[0] != "GET Bearer "+remoteToken {
		t.Fatalf("the API server saw %q", got)
	}
}

// Without the environment's CA the server is not trusted: certificate
// checks stay on, and only https is accepted.
func TestRemoteClientsCheckTheCertificate(t *testing.T) {
	server := newRecorder(t, nil)
	roots, _ := TrustedRoots("")
	clients, err := NewRemoteClients(server.URL, tokenFile(t), roots)
	if err != nil {
		t.Fatal(err)
	}
	_, err = clients.Dynamic.Resource(Pods).Namespace("kredi-skor").List(context.Background(), metav1.ListOptions{})
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("list without the CA: %v", err)
	}
	if got := server.requests(); len(got) != 0 {
		t.Fatalf("the token reached an untrusted server: %q", got)
	}
	for _, bad := range []string{"http://api.prod.sirket.example:6443", "https://", "https://user@api.prod.sirket.example", "api.prod.sirket.example"} {
		if _, err := NewRemoteClients(bad, "/token", roots); err == nil {
			t.Errorf("NewRemoteClients(%q) accepted", bad)
		}
	}
}

func TestTrustedRootsNeedsACertificate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(path, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := TrustedRoots(path); err == nil || !strings.Contains(err.Error(), "no PEM certificate") {
		t.Errorf("garbage bundle: %v", err)
	}
	if _, err := TrustedRoots(path + ".missing"); err == nil {
		t.Error("a missing bundle was accepted")
	}
	server := newRecorder(t, nil)
	roots, err := TrustedRoots(caFile(t, server.Server))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.Certificate().Verify(x509.VerifyOptions{Roots: roots}); err != nil {
		t.Fatalf("the bundle's certificate is not trusted: %v", err)
	}
}

// A watcher asks the API server nothing until Run: an environment whose
// cluster does not answer never holds up the start, and reads as syncing.
func TestWatcherAsksNothingBeforeRun(t *testing.T) {
	server := newRecorder(t, nil)
	watcher := NewWatcher("prod cluster", remoteClients(t, server.Server), []schema.GroupVersionResource{Pods}, AllNamespaces)
	if got := watcher.Snapshot().Health; got.State != model.StateSyncing {
		t.Fatalf("health before Run = %+v", got)
	}
	if got := server.requests(); len(got) != 0 {
		t.Fatalf("NewWatcher asked %q", got)
	}
}
