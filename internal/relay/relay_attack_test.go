package relay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Adversarial review of the relay (docs/guvenlik-incelemesi.md, "Geçici API
// Köprüsü"). These tests fail until the findings they describe are fixed.

// Finding: the relay and the API server read `watch=` (an empty value)
// differently. apimachinery (runtime.Convert_Slice_string_To_bool) takes
// every value but "0" and "false" as true, "" included; checkQuery takes ""
// as "not a watch" and forwards the request in list mode: a 5 minute
// deadline instead of 15, the 256 MiB cap applied to a stream, events
// buffered instead of flushed, and a "list" log line for a watch. The
// request must either be refused (like watch=yes) or treated as a watch.
func TestEmptyWatchValueIsAWatchUpstream(t *testing.T) {
	for _, raw := range []string{"watch=", "watch=&limit=1", "limit=1&watch="} {
		query, watch, err := checkQuery(collection, raw)
		if err == nil && !watch {
			t.Errorf("%q: forwarded as %q in list mode; the API server runs it as a watch", raw, query)
		}
	}
	up := newUpstream(t, nil)
	h, logs := newRelay(t, up, nil)
	rec := serve(h, http.MethodGet, "/api/v1/namespaces?watch=", bearer())
	if rec.Code == http.StatusOK && strings.Contains(logs.String(), " list ") {
		t.Errorf("watch= relayed and logged as a list:\n%s", logs.String())
	}
}

// Finding: a client that stops reading holds its slot past the deadline.
// The deadline cancels the upstream request, but the handler is blocked in
// ResponseWriter.Write on the client's full socket, where no context and no
// write deadline reaches it (the server has no WriteTimeout, by design, so
// that watches live). The slot, the goroutine and the connection stay until
// the client goes away. In the cluster the router's client timeout closes
// such a connection after 30 s; the relay itself never does. A write
// deadline per request (http.ResponseController.SetWriteDeadline at the
// request's deadline) bounds it without touching live watches.
func TestSlowReaderFreesTheSlotAfterTheDeadline(t *testing.T) {
	chunk := []byte(strings.Repeat("x", 64<<10) + "\n")
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			default:
			}
		}
	})
	h, _ := newRelay(t, up, func(c *Config) { c.WatchTimeout = time.Second; c.MaxConcurrent = 1 })
	front := httptest.NewServer(h)
	defer front.Close()
	resp, err := get(t, front, "/api/v1/namespaces?watch=true")
	if err != nil {
		t.Fatal(err)
	}
	defer front.CloseClientConnections()
	defer resp.Body.Close()
	// read the first bytes, then stop reading: the socket fills and the relay blocks in Write
	if _, err := resp.Body.Read(make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second) // the 1 s watch deadline, with room
	for len(h.slots) != 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if len(h.slots) != 0 {
		t.Errorf("5 s after the watch deadline the slot is still held: a client that stops reading holds a slot for as long as it keeps the connection")
	}
}
