package relay

import (
	"bytes"
	"crypto/x509"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync"
	"testing"
)

const testToken = "Bearer eyJhbGciOiJSUzI1NiJ9.c2VjcmV0LXJlYWRlci10b2tlbg.c2ln"

// testSource is the app cluster's egress address the tests' relays allow;
// requests carry it in X-Forwarded-For as the router writes it.
const testSource = "203.0.113.10"

func testSources() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix(testSource + "/32")} }

// upstream is a fake API server over TLS that records what reached it.
type upstream struct {
	*httptest.Server
	mu   sync.Mutex
	seen []*http.Request
}

func newUpstream(t *testing.T, handle http.HandlerFunc) *upstream {
	t.Helper()
	u := &upstream{}
	u.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.seen = append(u.seen, r.Clone(r.Context()))
		u.mu.Unlock()
		if handle != nil {
			handle(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"List"}`))
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *upstream) requests() []*http.Request {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]*http.Request(nil), u.seen...)
}

// newRelay is a Handler in front of up, trusting up's certificate only,
// with its log in the returned buffer.
func newRelay(t *testing.T, up *upstream, change func(*Config)) (*Handler, *syncBuffer) {
	t.Helper()
	target, _ := url.Parse(up.URL)
	roots := x509.NewCertPool()
	roots.AddCert(up.Certificate())
	logs := &syncBuffer{}
	cfg := Config{Upstream: target, Transport: UpstreamTransport(roots), Rules: NewRules(DefaultResources()), AllowedSources: testSources(), Log: log.New(logs, "", 0)}
	if change != nil {
		change(&cfg)
	}
	return New(cfg), logs
}

// serve sends one request as the server would parse target (raw, as sent),
// from the allowed source unless header sets X-Forwarded-For.
func serve(h http.Handler, method, target string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	req.Header.Set("X-Forwarded-For", testSource)
	for key, values := range header {
		req.Header[key] = values
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func bearer() http.Header { return http.Header{"Authorization": {testToken}} }

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
