package relay

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// At most MaxConcurrentLists lists reach the API server at once; another
// waits for one to end, or is answered 429 with Retry-After after
// ListQueueWait. Watches and discovery are not held up by lists.
func TestListConcurrencyLimit(t *testing.T) {
	entered, release := make(chan struct{}, 8), make(chan struct{})
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		if r.URL.Path == "/api/v1/namespaces" && r.URL.Query().Get("watch") == "" {
			<-release // a slow list
		}
		_, _ = w.Write([]byte(`{"kind":"List"}`))
	})
	h, _ := newRelay(t, up, func(c *Config) { c.MaxConcurrentLists = 2; c.ListQueueWait = 300 * time.Millisecond })
	front := httptest.NewServer(h)
	defer front.Close()
	// status is the answer to a GET of path, sent on a channel when it comes
	status := func(path string) <-chan int {
		done := make(chan int, 1)
		go func() {
			req, _ := http.NewRequest(http.MethodGet, front.URL+path, nil)
			req.Header.Set("Authorization", testToken)
			req.Header.Set("X-Forwarded-For", testSource)
			resp, err := front.Client().Do(req)
			if err != nil {
				done <- 0
				return
			}
			resp.Body.Close()
			done <- resp.StatusCode
		}()
		return done
	}

	slow := []<-chan int{status("/api/v1/namespaces?limit=500"), status("/api/v1/namespaces?limit=500")}
	<-entered
	<-entered
	// a third list waits, then gets 429; nothing more reached upstream
	start := time.Now()
	if code := <-status("/api/v1/namespaces/team-a/pods"); code != http.StatusTooManyRequests || time.Since(start) < 250*time.Millisecond || len(up.requests()) != 2 {
		t.Errorf("third list: %d after %s, upstream saw %d; want 429 after the wait, and 2", code, time.Since(start), len(up.requests()))
	}
	resp, err := get(t, front, "/api/v1/namespaces/team-a/pods")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Retry-After") != "1" {
		t.Errorf("429 without Retry-After: %v", resp.Header)
	}
	// watches and discovery still pass while the list slots are full
	for _, path := range []string{"/api/v1/namespaces?watch=true", "/api/v1/namespaces/team-a/pods?watch=true", "/api/v1"} {
		if code := <-status(path); code != http.StatusOK {
			t.Errorf("%s while the lists are full: %d", path, code)
		}
		<-entered
	}
	// a waiting list goes through as soon as a slot is free
	queued := status("/api/v1/namespaces/team-a/pods")
	time.Sleep(100 * time.Millisecond)
	release <- struct{}{}
	if code := <-queued; code != http.StatusOK {
		t.Errorf("queued list: %d, want 200", code)
	}
	close(release)
	for _, done := range slow {
		if code := <-done; code != http.StatusOK {
			t.Errorf("slow list: %d", code)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for (len(h.lists) != 0 || len(h.slots) != 0) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.lists) != 0 || len(h.slots) != 0 {
		t.Errorf("slots not given back: %d lists, %d requests", len(h.lists), len(h.slots))
	}
}
