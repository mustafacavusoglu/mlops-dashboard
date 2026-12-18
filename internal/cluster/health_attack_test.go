package cluster

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"monitor/internal/model"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Adversarial: an API server front (an ingress error page, a WAF, a
// misconfigured reverse proxy) answers 5xx with a text body that quotes the
// request headers. client-go puts a text 5xx body into its error ("an error
// on the server (...) has prevented the request from succeeding"), and the
// watcher copies err.Error() into the log and into health.Error, which
// /api/dashboard shows to every editor. A remote environment's long-lived
// token must survive neither path. Rule 3 of the contract: never logged,
// never sent to the browser.
func TestUpstreamErrorBodyNeverCarriesTheTokenToLogOrHealth(t *testing.T) {
	server := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream error for request with " + r.Header.Get("Authorization")))
	})
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	watcher := NewWatcher("prod cluster", remoteClients(t, server.Server), []schema.GroupVersionResource{Pods}, AllNamespaces)
	go watcher.Run(ctx)

	var health model.SourceHealth
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if health = watcher.Snapshot().Health; health.State == model.StateDegraded {
			break
		}
	}
	cancel()
	if health.State != model.StateDegraded {
		t.Fatalf("the watcher never reported the failing list: %+v", health)
	}
	if strings.Contains(health.Error, remoteToken) {
		t.Errorf("the token is in the health message editors see: %q", health.Error)
	}
	if strings.Contains(logged.String(), remoteToken) {
		t.Errorf("the token is in the log:\n%s", logged.String())
	}
}
