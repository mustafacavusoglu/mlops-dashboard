package registry

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

const template = "https://nexus.example.test/repository/docker-internal/v2/mlops/app-{namespace}/manifests/{imageId}"

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(original) })
	return &logs
}

func fakeRegistry(checker *Checker, requests *atomic.Int64) {
	checker.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		status := http.StatusNotFound
		if r.Method == http.MethodHead && strings.HasSuffix(r.URL.Path, "/manifests/exists") {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: r}, nil
	})
}

// waitForCache blocks until the background refresh of url has finished.
func waitForCache(t *testing.T, checker *Checker, url string) cacheEntry {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		checker.mu.Lock()
		entry, ok := checker.cache[url]
		checker.mu.Unlock()
		if ok {
			return entry
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no cached result for %s", url)
	return cacheEntry{}
}

func TestManifestURLFillsTemplate(t *testing.T) {
	checker := NewChecker(template, http.MethodHead, time.Hour, 1, time.Second)
	got := checker.ManifestURL("metin-analiz", "a1b2c3d")
	want := "https://nexus.example.test/repository/docker-internal/v2/mlops/app-metin-analiz/manifests/a1b2c3d"
	if got != want {
		t.Fatalf("ManifestURL = %q, want %q", got, want)
	}
}

func TestLookupChecksInBackgroundAndReusesCache(t *testing.T) {
	logs := captureLogs(t)
	checker := NewChecker(template, http.MethodHead, 24*time.Hour, 1, time.Second)
	var requests atomic.Int64
	fakeRegistry(checker, &requests)
	exists, absent := checker.ManifestURL("payments", "exists"), checker.ManifestURL("payments", "absent")

	first := checker.Lookup(context.Background(), []string{exists, absent, exists})
	if first[exists].Status != "checking" || first[absent].Status != "checking" {
		t.Fatalf("first lookup = %#v, want checking", first)
	}
	waitForCache(t, checker, exists)
	entry := waitForCache(t, checker, absent)
	if remaining := time.Until(entry.expiresAt); remaining < 23*time.Hour {
		t.Fatalf("cache TTL remaining = %s, want about 24h", remaining)
	}

	second := checker.Lookup(context.Background(), []string{exists, absent})
	if second[exists].Status != "exist" || second[absent].Status != "missing" || requests.Load() != 2 {
		t.Fatalf("cached = %#v, requests = %d; want exist/missing and 2 requests", second, requests.Load())
	}
	output := logs.String()
	for _, want := range []string{
		`msg="registry image check cycle" references=2 started=2`,
		`msg="registry image check request" method=HEAD url=` + absent,
		`msg="registry image check result" url=` + absent + ` status=404 state=missing`,
	} {
		if !strings.Contains(output, want) {
			t.Errorf("logs missing %q:\n%s", want, output)
		}
	}
	// a lookup served from the cache starts nothing and is not logged (one line per request otherwise)
	if strings.Contains(output, "started=0") {
		t.Errorf("a cache-only cycle was logged:\n%s", output)
	}
}

// Security review F-13: an expired result of an image nobody uses any more leaves the cache.
func TestCacheDropsExpiredUnusedImages(t *testing.T) {
	checker := NewChecker(template, http.MethodHead, time.Millisecond, 8, time.Second)
	var requests atomic.Int64
	fakeRegistry(checker, &requests)
	old := make([]string, 200)
	for i := range old {
		old[i] = checker.ManifestURL("tenant", "old-"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("y", i/26))
	}
	checker.Lookup(context.Background(), old)
	for _, url := range old {
		waitForCache(t, checker, url)
	}
	time.Sleep(5 * time.Millisecond) // past the TTL
	current := checker.ManifestURL("tenant", "exists")
	checker.Lookup(context.Background(), []string{current})
	waitForCache(t, checker, current)
	checker.mu.Lock()
	size := len(checker.cache)
	checker.mu.Unlock()
	if size != 1 {
		t.Fatalf("cache holds %d entries, want only the image still in use", size)
	}
}

// The registry is asked with HEAD: the manifest is not transferred. GET stays
// available for a registry that does not answer HEAD; nothing else can be sent.
func TestRegistryIsAskedWithTheConfiguredMethod(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if strings.HasSuffix(r.URL.Path, "/absent") {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		checker := NewChecker(server.URL+"/{namespace}/manifests/{imageId}", method, time.Hour, 1, time.Second)
		if got := checker.get(context.Background(), checker.ManifestURL("p", "v1")); got.Status != "exist" {
			t.Errorf("%s: %+v", method, got)
		}
		if got := checker.get(context.Background(), checker.ManifestURL("p", "absent")); got.Status != "missing" {
			t.Errorf("%s: %+v", method, got)
		}
	}
	if strings.Join(methods, " ") != "HEAD HEAD GET GET" {
		t.Fatalf("the registry saw %q", methods)
	}
	methods = nil
	if got := NewChecker(server.URL+"/{namespace}/{imageId}", http.MethodDelete, time.Hour, 1, time.Second).get(context.Background(), server.URL+"/p/v1"); got.Status != "error" || len(methods) != 0 {
		t.Fatalf("DELETE: %+v, the registry saw %q", got, methods)
	}
}

// A redirect is an answer, not a way to the image: a 3xx to a login page that
// answers 200 would otherwise show every image as present.
func TestARedirectIsAnErrorNotAnImage(t *testing.T) {
	var loginPage atomic.Int64
	login := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { loginPage.Add(1) }))
	defer login.Close()
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, login.URL+"/login", http.StatusFound)
	}))
	defer registry.Close()
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		checker := NewChecker(registry.URL+"/{namespace}/manifests/{imageId}", method, time.Hour, 1, time.Second)
		if got := checker.get(context.Background(), checker.ManifestURL("ornek-skor", "v1")); got.Status != "error" || !strings.Contains(got.Error, "302") {
			t.Errorf("%s: %+v", method, got)
		}
	}
	if loginPage.Load() != 0 {
		t.Fatalf("the redirect was followed %d times", loginPage.Load())
	}
}

// The client NewChecker builds sends nothing but GET and HEAD.
func TestTheCheckerClientRefusesAPost(t *testing.T) {
	var seen atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { seen.Add(1) }))
	defer server.Close()
	checker := NewChecker(server.URL+"/{namespace}/{imageId}", http.MethodHead, time.Hour, 1, time.Second)
	req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	if resp, err := checker.client.Do(req); err == nil || !strings.Contains(err.Error(), "the app only reads") {
		if resp != nil {
			resp.Body.Close()
		}
		t.Fatalf("POST: %v", err)
	}
	if seen.Load() != 0 {
		t.Fatalf("the server saw %d requests", seen.Load())
	}
}
