package thanos

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The client thanos.New builds sends nothing but GET and HEAD.
func TestTheThanosClientRefusesAPost(t *testing.T) {
	var seen atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { seen.Add(1) }))
	defer server.Close()
	client := New(server.URL, time.Second).http
	req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	if resp, err := client.Do(req); err == nil || !strings.Contains(err.Error(), "the app only reads") {
		if resp != nil {
			resp.Body.Close()
		}
		t.Fatalf("POST: %v", err)
	}
	if seen.Load() != 0 {
		t.Fatalf("the server saw %d requests", seen.Load())
	}
}
