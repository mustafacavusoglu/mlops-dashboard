package relay

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func get(t *testing.T, front *httptest.Server, path string) (*http.Response, error) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, front.URL+path, nil)
	req.Header.Set("Authorization", testToken)
	req.Header.Set("X-Forwarded-For", testSource)
	return front.Client().Do(req)
}

// A watch streams: the first event arrives while the API server still holds
// the response open.
func TestWatchStreamsEndToEnd(t *testing.T) {
	release := make(chan struct{})
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"type":"ADDED","object":{"kind":"Namespace"}}`+"\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, `{"type":"BOOKMARK","object":{"kind":"Namespace"}}`+"\n")
	})
	h, _ := newRelay(t, up, nil)
	front := httptest.NewServer(h)
	defer front.Close()
	resp, err := get(t, front, "/api/v1/namespaces?watch=true&allowWatchBookmarks=true")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewReader(resp.Body)
	first := make(chan string, 1)
	go func() { line, _ := lines.ReadString('\n'); first <- line }()
	select {
	case line := <-first:
		if !strings.Contains(line, `"ADDED"`) {
			t.Errorf("first event %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first watch event did not arrive while the watch was open: not streamed")
	}
	close(release)
	if line, _ := lines.ReadString('\n'); !strings.Contains(line, `"BOOKMARK"`) {
		t.Errorf("second event %q", line)
	}
}

// A non-watch body larger than the cap never arrives whole.
func TestResponseCap(t *testing.T) {
	big := strings.Repeat("x", 4096)
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") == "1" { // a known length
			w.Header().Set("Content-Length", "4096")
		}
		_, _ = io.WriteString(w, big[:2048])
		w.(http.Flusher).Flush() // unknown length: chunked
		_, _ = io.WriteString(w, big[2048:])
	})
	h, _ := newRelay(t, up, func(c *Config) { c.MaxResponseBytes = 1024 })
	front := httptest.NewServer(h)
	defer front.Close()

	resp, err := get(t, front, "/api/v1/namespaces?limit=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("known length over the cap: %d, want 502", resp.StatusCode)
	}

	resp, err = get(t, front, "/api/v1/namespaces")
	if err == nil {
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr == nil {
			t.Errorf("chunked body over the cap arrived whole (%d bytes, status %d)", len(body), resp.StatusCode)
		}
	}

	// a watch is bounded by its deadline, not by the cap
	resp, err = get(t, front, "/api/v1/namespaces?watch=true")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || len(body) != 4096 {
		t.Errorf("watch: %d bytes, %v", len(body), err)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	entered, release := make(chan struct{}, 4), make(chan struct{})
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		w.(http.Flusher).Flush()
		<-release
	})
	h, _ := newRelay(t, up, func(c *Config) { c.MaxConcurrent = 2 })
	front := httptest.NewServer(h)
	defer front.Close()
	var open []*http.Response
	for range 2 {
		resp, err := get(t, front, "/api/v1/namespaces?watch=true")
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, resp)
		<-entered
	}
	resp, err := get(t, front, "/api/v1/namespaces?watch=true")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || len(up.requests()) != 2 {
		t.Errorf("third request: %d, upstream saw %d; want 429 and 2", resp.StatusCode, len(up.requests()))
	}
	close(release)
	for _, resp := range open {
		resp.Body.Close()
	}
	// slots come back
	deadline := time.Now().Add(5 * time.Second)
	for len(h.slots) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if resp, err := get(t, front, "/api/v1/namespaces"); err != nil || resp.StatusCode != http.StatusOK {
		t.Errorf("after the watches ended: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
}

// The API server's redirect is neither followed nor passed back.
func TestUpstreamRedirectIsNotFollowed(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal", http.StatusFound)
	})
	h, _ := newRelay(t, up, nil)
	rec := serve(h, http.MethodGet, "/api/v1/namespaces", bearer())
	if rec.Code != http.StatusBadGateway || rec.Header().Get("Location") != "" || elsewhere.Load() != 0 {
		t.Errorf("redirect: %d, Location %q, other host hit %d times", rec.Code, rec.Header().Get("Location"), elsewhere.Load())
	}
}

// Response headers: Set-Cookie dropped, Warning and the status kept.
func TestResponseHeaders(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "session=x")
		w.Header().Set("Warning", `299 - "deprecated"`)
		w.Header().Set("X-Internal", "x")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"kind":"Status","code":403}`)
	})
	h, _ := newRelay(t, up, nil)
	rec := serve(h, http.MethodGet, "/api/v1/namespaces/a/pods", bearer())
	if rec.Code != http.StatusForbidden || rec.Body.String() != `{"kind":"Status","code":403}` {
		t.Errorf("status %d body %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("X-Internal") != "" || rec.Header().Get("Warning") == "" {
		t.Errorf("response headers %v", rec.Header())
	}
}

// The log has method, pattern, status and duration: no token, no
// namespace, no selector, no raw path of a refused request.
func TestNoTokenOrQueryInLogs(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream says "+r.Header.Get("Authorization"), http.StatusInternalServerError)
	})
	h, logs := newRelay(t, up, nil)
	serve(h, http.MethodGet, "/api/v1/namespaces/secret-team/pods?labelSelector=owner%3Dalice&watch=true", bearer())
	serve(h, http.MethodGet, "/api/v1/namespaces/secret-team/secrets?x=1", bearer())
	// an unreachable upstream: the transport error names the URL
	down, _ := newRelay(t, up, func(c *Config) { c.Upstream.Host = "127.0.0.1:1" })
	down.cfg.Log = h.cfg.Log
	serve(down, http.MethodGet, "/api/v1/namespaces/secret-team/pods?fieldSelector=spec.nodeName%3Dnode-7", bearer())

	text := logs.String()
	for _, leak := range []string{"eyJ", "c2VjcmV0", "Bearer", "secret-team", "alice", "owner", "node-7", "/fake", "127.0.0.1"} {
		if strings.Contains(text, leak) {
			t.Errorf("the log holds %q:\n%s", leak, text)
		}
	}
	if !strings.Contains(text, "relay GET /api/v1/namespaces/{namespace}/pods watch 500") {
		t.Errorf("the log lacks the request line:\n%s", text)
	}
}
