package relay_test

import (
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/model"
	"monitor/internal/relay"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// fakeAPI answers what the app's watchers ask: discovery of every group
// version, one object per list, and watches that send a bookmark and stay
// open. Lists are gzipped when asked, as the API server does for big ones.
type fakeAPI struct {
	mu        sync.Mutex
	lists     map[string]int
	watches   map[string]int
	bookmarks bool // every watch asked for bookmarks
	gzipped   int
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	resources := map[string][]map[string]any{
		"/api/v1": {{"name": "pods", "namespaced": true, "kind": "Pod", "verbs": []string{"list", "watch"}},
			{"name": "namespaces", "namespaced": false, "kind": "Namespace", "verbs": []string{"list", "watch"}}},
	}
	for _, res := range relay.DefaultResources() {
		gv := "/apis/" + res.Group + "/" + res.Version
		resources[gv] = append(resources[gv], map[string]any{"name": res.Resource, "namespaced": true, "kind": res.Resource, "verbs": []string{"list", "watch"}})
	}
	w.Header().Set("Content-Type", "application/json")
	if list, ok := resources[r.URL.Path]; ok {
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "APIResourceList", "apiVersion": "v1", "groupVersion": strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/apis/"), "/api/"), "resources": list})
		return
	}
	apiVersion, kind := "v1", "Thing"
	if strings.HasPrefix(r.URL.Path, "/apis/") {
		parts := strings.Split(r.URL.Path, "/")
		apiVersion = parts[2] + "/" + parts[3]
	}
	f.mu.Lock()
	if r.URL.Query().Get("watch") == "true" {
		f.watches[r.URL.Path]++
		f.bookmarks = f.bookmarks && r.URL.Query().Get("allowWatchBookmarks") == "true"
		f.mu.Unlock()
		event := map[string]any{"type": "BOOKMARK", "object": map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{"resourceVersion": "11"}}}
		_ = json.NewEncoder(w).Encode(event)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return
	}
	f.lists[r.URL.Path]++
	f.mu.Unlock()
	item := map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{"name": "x", "namespace": "team-a", "resourceVersion": "10", "uid": "u1"}}
	body := map[string]any{"apiVersion": apiVersion, "kind": kind + "List", "metadata": map[string]any{"resourceVersion": "10"}, "items": []any{item}}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		f.mu.Lock()
		f.gzipped++
		f.mu.Unlock()
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_ = json.NewEncoder(zw).Encode(body)
		_ = zw.Close()
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}

// The app's own remote client, behind the relay, gets everything it gets
// from a reachable API server: discovery, then one list and one long-lived
// watch (with bookmarks) per informer, and no request is refused. Afterwards
// it is quiet: no polling.
func TestTheAppReadsEverythingThroughTheRelay(t *testing.T) {
	api := &fakeAPI{lists: map[string]int{}, watches: map[string]int{}, bookmarks: true}
	upstream := httptest.NewTLSServer(api)
	defer upstream.Close()
	target, _ := url.Parse(upstream.URL)
	roots := x509.NewCertPool()
	roots.AddCert(upstream.Certificate())
	var logs strings.Builder
	var logMu sync.Mutex
	handler := relay.New(relay.Config{Upstream: target, Transport: relay.UpstreamTransport(roots), Rules: relay.NewRules(relay.DefaultResources()),
		AllowedSources: loopback, Log: log.New(writerFunc(func(p []byte) (int, error) { logMu.Lock(); defer logMu.Unlock(); return logs.Write(p) }), "", 0)})
	front := httptest.NewTLSServer(router(handler))
	defer front.Close()

	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.crt")
	token := filepath.Join(dir, "prod.token")
	_ = os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: front.Certificate().Raw}), 0o600)
	_ = os.WriteFile(token, []byte("okuyucu-token\n"), 0o600)
	trusted, err := cluster.TrustedRoots(ca)
	if err != nil {
		t.Fatal(err)
	}
	clients, err := cluster.NewRemoteClients(front.URL, token, trusted)
	if err != nil {
		t.Fatal(err)
	}
	// as internal/environments starts them
	var crds []schema.GroupVersionResource
	for _, r := range relay.DefaultResources() {
		crds = append(crds, schema.GroupVersionResource{Group: r.Group, Version: r.Version, Resource: r.Resource})
	}
	clusterWatcher := cluster.NewWatcher("prod cluster", clients, append(crds, cluster.Namespaces), cluster.AllNamespaces)
	podWatcher := cluster.NewWatcher("prod pods", clients, []schema.GroupVersionResource{cluster.Pods}, func() []string {
		var namespaces []string
		for _, objects := range clusterWatcher.Snapshot().Objects {
			for _, object := range objects {
				if object.GetNamespace() != "" {
					namespaces = append(namespaces, object.GetNamespace())
				}
			}
		}
		return namespaces
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go clusterWatcher.Run(ctx)
	go podWatcher.Run(ctx)

	ready := func() bool {
		c, p := clusterWatcher.Snapshot(), podWatcher.Snapshot()
		return c.Health.State == model.StateReady && c.Health.Error == "" && len(c.Objects) == 7 &&
			p.Health.State == model.StateReady && p.Health.Error == "" && len(p.Objects[cluster.Pods]) == 1
	}
	deadline := time.Now().Add(20 * time.Second)
	for !ready() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !ready() {
		t.Fatalf("not synced through the relay: cluster %+v, pods %+v", clusterWatcher.Snapshot().Health, podWatcher.Snapshot().Health)
	}
	// wait for every watch to be open, then for a reconcile round or two
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		api.mu.Lock()
		n := len(api.watches)
		api.mu.Unlock()
		if n == 8 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	api.mu.Lock()
	lists, watches := maps.Clone(api.lists), maps.Clone(api.watches)
	api.mu.Unlock()
	time.Sleep(4500 * time.Millisecond)

	api.mu.Lock()
	defer api.mu.Unlock()
	want := []string{"/api/v1/namespaces", "/api/v1/namespaces/team-a/pods"}
	for _, r := range crds {
		want = append(want, "/apis/"+r.Group+"/"+r.Version+"/"+r.Resource)
	}
	for _, path := range want {
		if lists[path] != 1 || watches[path] != 1 {
			t.Errorf("%s: %d lists, %d watches; want one of each", path, lists[path], watches[path])
		}
	}
	if len(lists) != len(want) || len(watches) != len(want) {
		t.Errorf("lists %v, watches %v", lists, watches)
	}
	if !api.bookmarks || api.gzipped == 0 {
		t.Errorf("bookmarks asked on every watch: %v; gzipped lists: %d", api.bookmarks, api.gzipped)
	}
	if !maps.Equal(lists, api.lists) || !maps.Equal(watches, api.watches) {
		t.Errorf("requests after the sync (polling): lists %v -> %v, watches %v -> %v", lists, api.lists, watches, api.watches)
	}
	logMu.Lock()
	defer logMu.Unlock()
	if refusedLine := regexp.MustCompile(`(?m)^relay \S+ \S+( \w+)? (4\d\d|5\d\d) `).FindString(logs.String()); refusedLine != "" {
		t.Errorf("the relay refused or failed a request the app makes: %q\n%s", refusedLine, logs.String())
	}
}

// loopback is the tests' app address, as the relay's allowed source.
var loopback = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}

// router stands for the OpenShift router with set-forwarded-headers:
// replace: X-Forwarded-For is the connection's source address, nothing else.
func router(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		r.Header.Set("X-Forwarded-For", host)
		next.ServeHTTP(w, r)
	})
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
