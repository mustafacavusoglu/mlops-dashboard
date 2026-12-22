package relay_test

// The load harness: the app's real remote client and watchers against a fake
// API server of n namespaces, once through the relay (a separate process, an
// HTTP/1.1 front like the router's connection to it) and once directly, with
// pod events, bursts, bookmarks, a 410 now and then and a 410 on every watch
// at once. It is skipped unless RELAY_LOAD names the namespace counts:
//
//	RELAY_LOAD=50,200,500 go test ./internal/relay -run '^TestLoadHarness$' -v -timeout 90m
//
// RELAY_LOAD_STEADY (default 60s) is the quiet phase; RELAY_LOAD_DIRECT=0
// skips the direct runs. The figures are docs/relay.md, Yük.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/model"
	"monitor/internal/relay"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	podsPerNamespace = 5
	idleNamespaces   = 50 // namespaces with nothing the app reads: no pod watch
	bookmarkEvery    = 10 * time.Second
	burstEvery       = 30 * time.Second
	burstEvents      = 50
	goneEvery        = 20 * time.Second // one random watch gets 410
	listLatency      = 20 * time.Millisecond
)

var kinds = map[string]string{"cronworkflows": "CronWorkflow", "workflows": "Workflow", "inferenceservices": "InferenceService",
	"servingruntimes": "ServingRuntime", "llminferenceservices": "LLMInferenceService", "scaledobjects": "ScaledObject"}

// ---- the fake API server ----

type podState struct {
	ns, name string
	labels   map[string]any
	rv       int64
	restarts int
}

type apiWatch struct {
	path     string
	ch       chan []byte
	gone     chan struct{}
	goneOnce sync.Once
}

func (w *apiWatch) expire() { w.goneOnce.Do(func() { close(w.gone) }) }

type loadAPI struct {
	n  int
	rv atomic.Int64

	mu         sync.Mutex
	pods       map[string][]*podState      // by pods path
	items      map[string][]map[string]any // by cluster-wide collection path
	watchers   map[string]map[*apiWatch]bool
	open       int
	timeouts   []watchStart
	discovery  atomic.Int64
	lists      atomic.Int64
	watches    atomic.Int64
	listsNow   atomic.Int64
	listsPeak  atomic.Int64
	gone       atomic.Int64
	events     atomic.Int64
	dropped    atomic.Int64
	gzipLists  atomic.Int64
	listBytes  atomic.Int64
	eventBytes atomic.Int64
}

type watchStart struct {
	at      time.Time
	seconds int
}

func podsPath(ns string) string { return "/api/v1/namespaces/" + ns + "/pods" }

func newLoadAPI(n int) *loadAPI {
	a := &loadAPI{n: n, pods: map[string][]*podState{}, items: map[string][]map[string]any{}, watchers: map[string]map[*apiWatch]bool{}}
	a.rv.Store(1000)
	pad := strings.Repeat("x", 800)
	obj := func(apiVersion, kind, ns, name string, labels map[string]any) map[string]any {
		meta := map[string]any{"name": name, "uid": ns + "/" + kind + "/" + name, "resourceVersion": strconv.FormatInt(a.rv.Add(1), 10),
			"creationTimestamp": "2026-12-01T00:00:00Z", "labels": labels}
		if ns != "" {
			meta["namespace"] = ns
		}
		return map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": meta, "spec": map[string]any{"image": "registry.example/" + ns + "/app:1.0", "note": pad}}
	}
	for _, r := range relay.DefaultResources() {
		a.items["/apis/"+r.Group+"/"+r.Version+"/"+r.Resource] = nil
	}
	add := func(resource, ns, name string, labels map[string]any) {
		for _, r := range relay.DefaultResources() {
			if r.Resource == resource {
				path := "/apis/" + r.Group + "/" + r.Version + "/" + r.Resource
				a.items[path] = append(a.items[path], obj(r.Group+"/"+r.Version, kinds[resource], ns, name, labels))
			}
		}
	}
	for i := range n + idleNamespaces {
		ns := fmt.Sprintf("team-%03d", i)
		if i >= n {
			ns = fmt.Sprintf("idle-%03d", i-n)
		}
		a.items["/api/v1/namespaces"] = append(a.items["/api/v1/namespaces"], obj("v1", "Namespace", "", ns, map[string]any{"kubernetes.io/metadata.name": ns}))
		if i >= n {
			continue
		}
		add("cronworkflows", ns, "nightly", nil)
		for run := range 2 {
			add("workflows", ns, fmt.Sprintf("nightly-%d", run), map[string]any{"workflows.argoproj.io/cron-workflow": "nightly"})
		}
		add("inferenceservices", ns, "model", nil)
		add("servingruntimes", ns, "runtime", nil)
		add("scaledobjects", ns, "model", map[string]any{"serving.kserve.io/inferenceservice": "model"})
		if i%10 == 0 {
			add("llminferenceservices", ns, "llm", nil)
		}
		path := podsPath(ns)
		for p := range podsPerNamespace {
			labels := map[string]any{}
			name := fmt.Sprintf("other-%d", p)
			switch p {
			case 0, 1:
				labels = map[string]any{"serving.kserve.io/inferenceservice": "model", "component": "predictor"}
				name = fmt.Sprintf("model-predictor-%d", p)
			case 2:
				labels = map[string]any{"workflows.argoproj.io/workflow": "nightly-1"}
				name = "nightly-1-main"
			}
			a.pods[path] = append(a.pods[path], &podState{ns: ns, name: name, labels: labels, rv: a.rv.Add(1)})
		}
	}
	return a
}

// pod is a ~3 KiB pod as the API server sends it (managedFields and all).
func (p *podState) pod() map[string]any {
	env := make([]any, 0, 20)
	for i := range 20 {
		env = append(env, map[string]any{"name": fmt.Sprintf("SETTING_%02d", i), "value": strings.Repeat("v", 40)})
	}
	return map[string]any{"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"name": p.name, "namespace": p.ns, "uid": p.ns + "/" + p.name, "resourceVersion": strconv.FormatInt(p.rv, 10),
			"labels": p.labels, "creationTimestamp": "2026-12-01T00:00:00Z",
			"managedFields": []any{map[string]any{"manager": "kubelet", "operation": "Update", "fieldsV1": map[string]any{"f:status": strings.Repeat("f", 1200)}}}},
		"spec": map[string]any{"nodeName": "worker-1", "containers": []any{map[string]any{"name": "kserve-container", "image": "registry.example/model:1.0", "env": env}}},
		"status": map[string]any{"phase": "Running", "startTime": "2026-12-01T00:00:00Z", "containerStatuses": []any{
			map[string]any{"name": "kserve-container", "ready": true, "restartCount": p.restarts, "state": map[string]any{"running": map[string]any{"startedAt": "2026-12-01T00:00:00Z"}}}}}}
}

func raise(peak *atomic.Int64, v int64) {
	for old := peak.Load(); v > old && !peak.CompareAndSwap(old, v); old = peak.Load() {
	}
}

func (a *loadAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if body, ok := discoveryDoc(r.URL.Path); ok {
		a.discovery.Add(1)
		_, _ = w.Write(body)
		return
	}
	a.mu.Lock()
	_, isPods := a.pods[r.URL.Path]
	_, isItems := a.items[r.URL.Path]
	a.mu.Unlock()
	if !isPods && !isItems {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("watch") == "true" {
		a.watch(w, r)
		return
	}
	a.lists.Add(1)
	raise(&a.listsPeak, a.listsNow.Add(1))
	defer a.listsNow.Add(-1)
	time.Sleep(listLatency) // the API server's own work on a list
	a.mu.Lock()
	var items []any
	if isPods {
		for _, p := range a.pods[r.URL.Path] {
			items = append(items, p.pod())
		}
	} else {
		for _, item := range a.items[r.URL.Path] {
			items = append(items, item)
		}
	}
	body, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "List", "metadata": map[string]any{"resourceVersion": strconv.FormatInt(a.rv.Load(), 10)}, "items": items})
	a.mu.Unlock()
	// as kube-apiserver: gzip above 128 KiB when the client takes it
	if len(body) > 128<<10 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		var zipped bytes.Buffer
		zw := gzip.NewWriter(&zipped)
		_, _ = zw.Write(body)
		_ = zw.Close()
		body = zipped.Bytes()
		a.gzipLists.Add(1)
		w.Header().Set("Content-Encoding", "gzip")
	}
	a.listBytes.Add(int64(len(body)))
	_, _ = w.Write(body)
}

func (a *loadAPI) watch(w http.ResponseWriter, r *http.Request) {
	a.watches.Add(1)
	seconds, _ := strconv.Atoi(r.URL.Query().Get("timeoutSeconds"))
	ctx := r.Context()
	if seconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
		defer cancel()
	}
	watch := &apiWatch{path: r.URL.Path, ch: make(chan []byte, 512), gone: make(chan struct{})}
	a.mu.Lock()
	a.timeouts = append(a.timeouts, watchStart{time.Now(), seconds})
	if a.watchers[watch.path] == nil {
		a.watchers[watch.path] = map[*apiWatch]bool{}
	}
	a.watchers[watch.path][watch] = true
	a.open++
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.watchers[watch.path], watch)
		a.open--
		a.mu.Unlock()
	}()
	flusher := w.(http.Flusher)
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	for {
		select {
		case event := <-watch.ch:
			if _, err := w.Write(event); err != nil {
				return
			}
			flusher.Flush()
		case <-watch.gone:
			a.gone.Add(1)
			_, _ = io.WriteString(w, `{"type":"ERROR","object":{"kind":"Status","apiVersion":"v1","metadata":{},"status":"Failure","message":"too old resource version","reason":"Expired","code":410}}`+"\n")
			flusher.Flush()
			return
		case <-ctx.Done():
			return
		}
	}
}

// send must be called with a.mu held.
func (a *loadAPI) send(path string, event []byte) {
	for watch := range a.watchers[path] {
		select {
		case watch.ch <- event:
			a.events.Add(1)
			a.eventBytes.Add(int64(len(event)))
		default:
			a.dropped.Add(1)
		}
	}
}

func (a *loadAPI) podEvent() {
	a.mu.Lock()
	defer a.mu.Unlock()
	path := podsPath(fmt.Sprintf("team-%03d", rand.IntN(a.n)))
	p := a.pods[path][rand.IntN(podsPerNamespace)]
	p.rv, p.restarts = a.rv.Add(1), p.restarts+1
	event, _ := json.Marshal(map[string]any{"type": "MODIFIED", "object": p.pod()})
	a.send(path, append(event, '\n'))
}

func (a *loadAPI) workflowEvent() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for path, items := range a.items {
		if strings.HasSuffix(path, "/workflows") && len(items) > 0 {
			item := items[rand.IntN(len(items))]
			item["metadata"].(map[string]any)["resourceVersion"] = strconv.FormatInt(a.rv.Add(1), 10)
			event, _ := json.Marshal(map[string]any{"type": "MODIFIED", "object": item})
			a.send(path, append(event, '\n'))
		}
	}
}

func (a *loadAPI) bookmarks() {
	a.mu.Lock()
	defer a.mu.Unlock()
	event := []byte(`{"type":"BOOKMARK","object":{"kind":"Pod","apiVersion":"v1","metadata":{"resourceVersion":"` + strconv.FormatInt(a.rv.Load(), 10) + `"}}}` + "\n")
	for path := range a.watchers {
		a.send(path, event)
	}
}

// expire ends one watch (all: every watch) with 410 Expired.
func (a *loadAPI) expire(all bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, set := range a.watchers {
		for watch := range set {
			watch.expire()
			if !all {
				return
			}
		}
	}
}

func (a *loadAPI) openWatches() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.open
}

// run makes the cluster busy: n/10 pod events a second, a burst now and
// then, a Workflow event a second, bookmarks, and a 410 on a random watch.
func (a *loadAPI) run(ctx context.Context) {
	tick, bookmark, burst, gone := time.NewTicker(100*time.Millisecond), time.NewTicker(bookmarkEvery), time.NewTicker(burstEvery), time.NewTicker(goneEvery)
	defer tick.Stop()
	defer bookmark.Stop()
	defer burst.Stop()
	defer gone.Stop()
	due, ticks := 0.0, 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			for due += float64(a.n) / 100; due >= 1; due-- {
				a.podEvent()
			}
			if ticks++; ticks%10 == 0 {
				a.workflowEvent()
			}
		case <-burst.C:
			for range burstEvents {
				a.podEvent()
			}
		case <-bookmark.C:
			a.bookmarks()
		case <-gone.C:
			a.expire(false)
		}
	}
}

var discoveryDocs = func() map[string][]byte {
	resources := map[string][]map[string]any{
		"/api/v1": {{"name": "pods", "namespaced": true, "kind": "Pod", "verbs": []string{"list", "watch"}},
			{"name": "namespaces", "namespaced": false, "kind": "Namespace", "verbs": []string{"list", "watch"}}},
	}
	for _, r := range relay.DefaultResources() {
		gv := "/apis/" + r.Group + "/" + r.Version
		resources[gv] = append(resources[gv], map[string]any{"name": r.Resource, "namespaced": true, "kind": kinds[r.Resource], "verbs": []string{"list", "watch"}})
	}
	docs := map[string][]byte{}
	for path, list := range resources {
		docs[path], _ = json.Marshal(map[string]any{"kind": "APIResourceList", "apiVersion": "v1",
			"groupVersion": strings.TrimPrefix(strings.TrimPrefix(path, "/apis/"), "/api/"), "resources": list})
	}
	return docs
}()

func discoveryDoc(path string) ([]byte, bool) {
	body, ok := discoveryDocs[path]
	return body, ok
}

// ---- the relay process ----

type relayStats struct {
	Requests, Lists, Watches, Discovery, Refused429, RefusedOther       int64
	ConnsNow, ConnsPeak, InFlightNow, InFlightPeak, ListsNow, ListsPeak int64
	HeapStack                                                           uint64 // heap and stacks in use
	Goroutines                                                          int
	CPU                                                                 time.Duration
}

type relayCounters struct {
	requests, lists, watches, discovery, refused429, refusedOther       atomic.Int64
	connsNow, connsPeak, inFlightNow, inFlightPeak, listsNow, listsPeak atomic.Int64
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.code == 0 {
		s.code = code
	}
	s.ResponseWriter.WriteHeader(code)
}
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func isList(path string) bool {
	return path == "/api/v1/namespaces" || strings.HasSuffix(path, "/pods") || (strings.HasPrefix(path, "/apis/") && strings.Count(path, "/") == 4)
}

// TestLoadRelayProcess is the relay of TestLoadHarness, in its own process,
// with the relay's default limits. It does nothing in a normal run.
func TestLoadRelayProcess(t *testing.T) {
	upstreamURL := os.Getenv("LOAD_RELAY_UPSTREAM")
	if upstreamURL == "" {
		t.Skip("run by TestLoadHarness")
	}
	caPEM, _ := base64.StdEncoding.DecodeString(os.Getenv("LOAD_RELAY_CA"))
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(caPEM)
	target, _ := url.Parse(upstreamURL)
	// a log line per request, formatted and dropped (as written to stdout)
	h := router(relay.New(relay.Config{Upstream: target, Transport: relay.UpstreamTransport(roots), Rules: relay.NewRules(relay.DefaultResources()),
		AllowedSources: loopback, Log: log.New(writerFunc(func(p []byte) (int, error) { return len(p), nil }), "", log.LstdFlags)}))
	var c relayCounters
	front := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.requests.Add(1)
		raise(&c.inFlightPeak, c.inFlightNow.Add(1))
		defer c.inFlightNow.Add(-1)
		switch {
		case r.URL.Query().Get("watch") == "true":
			c.watches.Add(1)
		case isList(r.URL.Path):
			c.lists.Add(1)
			raise(&c.listsPeak, c.listsNow.Add(1))
			defer c.listsNow.Add(-1)
		default:
			c.discovery.Add(1)
		}
		sw := &statusWriter{ResponseWriter: w}
		h.ServeHTTP(sw, r)
		switch {
		case sw.code == http.StatusTooManyRequests:
			c.refused429.Add(1)
		case sw.code >= 400:
			c.refusedOther.Add(1)
		}
	}))
	front.Config.ReadHeaderTimeout, front.Config.IdleTimeout, front.Config.MaxHeaderBytes = 10*time.Second, 2*time.Minute, 64<<10
	front.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			raise(&c.connsPeak, c.connsNow.Add(1))
		case http.StateClosed, http.StateHijacked:
			c.connsNow.Add(-1)
		}
	}
	front.StartTLS() // HTTP/1.1, as the router speaks to the relay
	stats := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reset" {
			c.connsPeak.Store(c.connsNow.Load())
			c.inFlightPeak.Store(c.inFlightNow.Load())
			c.listsPeak.Store(c.listsNow.Load())
			return
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		var usage syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &usage)
		_ = json.NewEncoder(w).Encode(relayStats{Requests: c.requests.Load(), Lists: c.lists.Load(), Watches: c.watches.Load(), Discovery: c.discovery.Load(),
			Refused429: c.refused429.Load(), RefusedOther: c.refusedOther.Load(), ConnsNow: c.connsNow.Load(), ConnsPeak: c.connsPeak.Load(),
			InFlightNow: c.inFlightNow.Load(), InFlightPeak: c.inFlightPeak.Load(), ListsNow: c.listsNow.Load(), ListsPeak: c.listsPeak.Load(),
			HeapStack: m.HeapInuse + m.StackInuse, Goroutines: runtime.NumGoroutine(), CPU: time.Duration(usage.Utime.Nano() + usage.Stime.Nano())})
	}))
	fmt.Printf("LOADRELAY %s %s %s\n", front.URL, stats.URL, base64.StdEncoding.EncodeToString(front.Certificate().Raw))
	select {}
}

type relayProcess struct {
	url, statsURL string
	cert          []byte
	pid           int
	rssPeak       atomic.Int64 // KiB, sampled
}

func startLoadRelay(t *testing.T, ctx context.Context, up *httptest.Server) *relayProcess {
	cmd := exec.Command(os.Args[0], "-test.run=^TestLoadRelayProcess$")
	cmd.Env = append(os.Environ(), "LOAD_RELAY_UPSTREAM="+up.URL,
		"LOAD_RELAY_CA="+base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: up.Certificate().Raw})))
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	p := &relayProcess{pid: cmd.Process.Pid}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if fields := strings.Fields(scanner.Text()); len(fields) == 4 && fields[0] == "LOADRELAY" {
			p.url, p.statsURL = fields[1], fields[2]
			p.cert, _ = base64.StdEncoding.DecodeString(fields[3])
			break
		}
	}
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	if p.url == "" {
		t.Fatal("the relay process did not start")
	}
	go func() {
		for ctx.Err() == nil {
			raise(&p.rssPeak, p.rss())
			time.Sleep(250 * time.Millisecond)
		}
	}()
	return p
}

// rss is the process's resident memory in KiB (ps, on macOS and Linux).
func (p *relayProcess) rss() int64 {
	out, _ := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(p.pid)).Output()
	kib, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	return kib
}

func (p *relayProcess) stats(t *testing.T) relayStats {
	var s relayStats
	if p == nil {
		return s
	}
	resp, err := http.Get(p.statsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_ = json.NewDecoder(resp.Body).Decode(&s)
	return s
}

func (p *relayProcess) resetPeaks(t *testing.T) {
	if p == nil {
		return
	}
	resp, err := http.Get(p.statsURL + "/reset")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	p.rssPeak.Store(p.rss())
}

// ---- the run ----

type apiCount struct{ discovery, lists, watches, gone, events int64 }

func (a *loadAPI) count() apiCount {
	return apiCount{a.discovery.Load(), a.lists.Load(), a.watches.Load(), a.gone.Load(), a.events.Load()}
}

func (c apiCount) minus(d apiCount) apiCount {
	return apiCount{c.discovery - d.discovery, c.lists - d.lists, c.watches - d.watches, c.gone - d.gone, c.events - d.events}
}

type loadRow struct {
	mode                                 string
	n, want                              int
	sync, recover                        time.Duration
	syncAPI, steadyAPI, stormAPI         apiCount
	steady                               time.Duration
	stormPeakListsAPI, syncPeakListsAPI  int64
	syncRelay, steadyRelay, stormRelay   relayStats // deltas of the counters, peaks of the phase
	relayEnd                             relayStats
	rssSync, rssSteady, rssStorm         int64 // KiB, peak of the phase
	cpuSync, cpuSteady, cpuStorm         time.Duration
	timeoutMin, timeoutMax, renewalsPeak int
	renewalsMean                         float64
	dropped                              int64
	apiTotal                             int64
}

func waitUntil(t *testing.T, limit time.Duration, what string, ok func() bool) {
	deadline := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("not %s in %s", what, limit)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func runLoad(t *testing.T, n int, viaRelay bool, steady time.Duration) loadRow {
	row := loadRow{mode: "direct", n: n, want: 7 + n, steady: steady}
	api := newLoadAPI(n)
	upstream := httptest.NewUnstartedServer(api)
	upstream.EnableHTTP2 = true // as kube-apiserver
	upstream.StartTLS()
	defer upstream.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go api.run(ctx)

	target, cert := upstream.URL, upstream.Certificate().Raw
	var rp *relayProcess
	if viaRelay {
		row.mode = "relay"
		rp = startLoadRelay(t, ctx, upstream)
		target, cert = rp.url, rp.cert
	}
	dir := t.TempDir()
	caFile, tokenFile := filepath.Join(dir, "ca.crt"), filepath.Join(dir, "token")
	_ = os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), 0o600)
	_ = os.WriteFile(tokenFile, []byte("okuyucu-token\n"), 0o600)
	roots, err := cluster.TrustedRoots(caFile)
	if err != nil {
		t.Fatal(err)
	}
	clients, err := cluster.NewRemoteClients(target, tokenFile, roots)
	if err != nil {
		t.Fatal(err)
	}
	// as internal/environments (build.go) starts them
	var watched []schema.GroupVersionResource
	podSources := map[string]bool{"cronworkflows": true, "inferenceservices": true, "llminferenceservices": true}
	for _, r := range relay.DefaultResources() {
		watched = append(watched, schema.GroupVersionResource{Group: r.Group, Version: r.Version, Resource: r.Resource})
	}
	clusterWatcher := cluster.NewWatcher("load cluster", clients, append(watched, cluster.Namespaces), cluster.AllNamespaces)
	podWatcher := cluster.NewWatcher("load pods", clients, []schema.GroupVersionResource{cluster.Pods}, func() []string {
		var namespaces []string
		for gvr, objects := range clusterWatcher.Snapshot().Objects {
			if podSources[gvr.Resource] {
				for _, object := range objects {
					namespaces = append(namespaces, object.GetNamespace())
				}
			}
		}
		return namespaces
	})
	appCtx, stopApp := context.WithCancel(ctx)
	defer stopApp()
	healthy := func() bool {
		c, p := clusterWatcher.Snapshot(), podWatcher.Snapshot()
		return c.Health.State == model.StateReady && c.Health.Error == "" && p.Health.State == model.StateReady && p.Health.Error == "" &&
			len(p.Objects[cluster.Pods]) == n*podsPerNamespace && len(p.SyncedNamespaces) == n
	}
	settled := func() bool { return api.openWatches() == row.want && api.listsNow.Load() == 0 && healthy() }

	// 1. start and sync
	start, cpu0 := time.Now(), rp.stats(t).CPU
	go clusterWatcher.Run(appCtx)
	go podWatcher.Run(appCtx)
	waitUntil(t, 20*time.Minute, "synced", settled)
	row.sync, row.syncAPI, row.syncPeakListsAPI = time.Since(start), api.count(), api.listsPeak.Load()
	row.syncRelay = rp.stats(t)
	row.cpuSync, row.rssSync = row.syncRelay.CPU-cpu0, rp.rssPeakOrZero()
	api.mu.Lock()
	row.timeoutMin, row.timeoutMax, row.renewalsPeak, row.renewalsMean = renewals(api.timeouts)
	api.mu.Unlock()
	t.Logf("%s n=%d: synced in %s, %d watches open", row.mode, n, row.sync.Round(time.Second), api.openWatches())

	// 2. steady
	rp.resetPeaks(t)
	before, relayBefore := api.count(), rp.stats(t)
	time.Sleep(steady)
	row.steadyAPI = api.count().minus(before)
	relayAfter := rp.stats(t)
	row.steadyRelay = relayAfter
	row.cpuSteady, row.rssSteady = relayAfter.CPU-relayBefore.CPU, rp.rssPeakOrZero()
	waitUntil(t, 5*time.Minute, "settled after the quiet phase", settled)

	// 3. every watch gets 410 at once
	rp.resetPeaks(t)
	api.listsPeak.Store(0)
	before, relayBefore = api.count(), rp.stats(t)
	start = time.Now()
	api.expire(true)
	waitUntil(t, 20*time.Minute, "recovered from the 410 storm", func() bool {
		return api.lists.Load()-before.lists >= int64(row.want) && settled()
	})
	row.recover, row.stormAPI, row.stormPeakListsAPI = time.Since(start), api.count().minus(before), api.listsPeak.Load()
	row.stormRelay = rp.stats(t)
	row.cpuStorm, row.rssStorm = row.stormRelay.CPU-relayBefore.CPU, rp.rssPeakOrZero()
	t.Logf("%s n=%d: recovered from a 410 on every watch in %s", row.mode, n, row.recover.Round(time.Second))

	// every request the relay forwarded is one the API server got, no more
	stopApp()
	time.Sleep(time.Second)
	row.relayEnd, row.dropped = rp.stats(t), api.dropped.Load()
	end := api.count()
	row.apiTotal = end.discovery + end.lists + end.watches
	if viaRelay {
		forwarded := row.relayEnd.Requests - row.relayEnd.Refused429 - row.relayEnd.RefusedOther
		if forwarded != row.apiTotal || row.relayEnd.RefusedOther != 0 {
			t.Errorf("relay forwarded %d, API server got %d; %d refused", forwarded, row.apiTotal, row.relayEnd.RefusedOther)
		}
	}
	return row
}

func (p *relayProcess) rssPeakOrZero() int64 {
	if p == nil {
		return 0
	}
	return p.rssPeak.Load()
}

// renewals: the watch timeouts client-go asked for and, from the start
// times, the most watches due to renew in any one second and the mean rate.
func renewals(starts []watchStart) (int, int, int, float64) {
	perSecond := map[int64]int{}
	lo, hi, sum := 1<<30, 0, 0
	for _, s := range starts {
		lo, hi, sum = min(lo, s.seconds), max(hi, s.seconds), sum+s.seconds
		perSecond[s.at.Add(time.Duration(s.seconds)*time.Second).Unix()]++
	}
	peak := 0
	for _, c := range perSecond {
		peak = max(peak, c)
	}
	if len(starts) == 0 {
		return 0, 0, 0, 0
	}
	return lo, hi, peak, float64(len(starts)) / (float64(sum) / float64(len(starts)))
}

func TestLoadHarness(t *testing.T) {
	spec := os.Getenv("RELAY_LOAD")
	if spec == "" {
		t.Skip("the load harness runs with RELAY_LOAD=50,200,500 (see the top of this file)")
	}
	steady := time.Minute
	if v := os.Getenv("RELAY_LOAD_STEADY"); v != "" {
		var err error
		if steady, err = time.ParseDuration(v); err != nil {
			t.Fatal(err)
		}
	}
	log.SetOutput(io.Discard) // the watchers' lines
	defer log.SetOutput(os.Stderr)
	var rows []loadRow
	for _, field := range strings.Split(spec, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || n < 1 {
			t.Fatalf("RELAY_LOAD: %q", field)
		}
		rows = append(rows, runLoad(t, n, true, steady))
		if os.Getenv("RELAY_LOAD_DIRECT") != "0" {
			rows = append(rows, runLoad(t, n, false, steady))
		}
	}
	slices.SortStableFunc(rows, func(a, b loadRow) int { return a.n - b.n })
	var out strings.Builder
	perMin := func(v int64) float64 { return float64(v) * float64(time.Minute) / float64(steady) }
	fmt.Fprintf(&out, "\nmode n watches | sync: time lists watches discovery peakLists(api) | relay sync: peakConns peakInFlight peakLists CPU RSSpeak | "+
		"steady/min: lists watches 410s events | relay steady: CPU%% RSS heap+stack goroutines conns | storm: recover lists peakLists(api) peakLists(relay) 429s CPU RSSpeak | timeouts s [min max] renew peak/s mean/s | dropped\n")
	for _, r := range rows {
		fmt.Fprintf(&out, "%s %d %d | %s %d %d %d %d | %d %d %d %s %dMiB | %.1f %.1f %.1f %.0f | %.2f%% %dMiB %dMiB %d %d | %s %d %d %d %d %s %dMiB | [%d %d] %d %.2f | %d\n",
			r.mode, r.n, r.want,
			r.sync.Round(time.Second), r.syncAPI.lists, r.syncAPI.watches, r.syncAPI.discovery, r.syncPeakListsAPI,
			r.syncRelay.ConnsPeak, r.syncRelay.InFlightPeak, r.syncRelay.ListsPeak, r.cpuSync.Round(time.Millisecond), r.rssSync>>10,
			perMin(r.steadyAPI.lists), perMin(r.steadyAPI.watches), perMin(r.steadyAPI.gone), perMin(r.steadyAPI.events),
			100*float64(r.cpuSteady)/float64(r.steady), r.rssSteady>>10, r.steadyRelay.HeapStack>>20, r.steadyRelay.Goroutines, r.steadyRelay.ConnsNow,
			r.recover.Round(time.Second), r.stormAPI.lists, r.stormPeakListsAPI, r.stormRelay.ListsPeak, r.relayEnd.Refused429, r.cpuStorm.Round(time.Millisecond), r.rssStorm>>10,
			r.timeoutMin, r.timeoutMax, r.renewalsPeak, r.renewalsMean, r.dropped)
	}
	t.Log(out.String())
}
