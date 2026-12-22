// Package relay is a temporary, read-only bridge to a cluster's API server
// for a caller that can reach the cluster's Routes (443) but not its API
// port (6443). It holds no credential: it passes the caller's bearer token
// on, unchanged, and the API server applies the caller's RBAC. In front of
// that it allows only GET, only the discovery paths and the list/watch
// collections the app reads, only client-go's list parameters, and only
// three request headers. Everything else is refused here, before anything
// is sent upstream.
package relay

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"monitor/internal/readonly"
)

// Defaults of Config's limits.
const (
	// DefaultMaxConcurrent covers a 500-namespace cluster (the app keeps
	// 7 + 1 watch per watched namespace open, docs/relay.md, Yük) with room.
	DefaultMaxConcurrent = 1024
	// DefaultMaxConcurrentLists caps lists (not watches, not discovery) in
	// flight upstream, so a relist of every informer at once reaches the API
	// server a few at a time; the rest wait up to DefaultListQueueWait.
	DefaultMaxConcurrentLists = 8
	DefaultListQueueWait      = 30 * time.Second
	// DefaultMaxResponseBytes caps one non-watch response. client-go lists
	// can be large (every pod of a namespace, every Workflow of the cluster),
	// so the cap is generous; it stops an endless body, not a big list.
	DefaultMaxResponseBytes = 256 << 20
	DefaultListTimeout      = 5 * time.Minute
	// DefaultWatchTimeout is longer than any watch client-go asks for (its
	// reflectors use timeoutSeconds of 5 to 10 minutes).
	DefaultWatchTimeout = 15 * time.Minute
)

// Config of a Handler. Upstream and Transport are required.
type Config struct {
	Upstream  *url.URL          // the API server, e.g. https://kubernetes.default.svc
	Transport http.RoundTripper // see UpstreamTransport
	Rules     Rules
	// MaxConcurrent requests are forwarded at once (a watch holds its slot
	// while it runs); one more is answered 429.
	MaxConcurrent int
	// MaxConcurrentLists lists are forwarded at once (within MaxConcurrent);
	// another waits up to ListQueueWait for one to end, then is answered 429.
	MaxConcurrentLists int
	ListQueueWait      time.Duration
	MaxResponseBytes   int64
	ListTimeout        time.Duration
	WatchTimeout       time.Duration
	// AllowedSources are the only client addresses served, read from the
	// last X-Forwarded-For value (the router's: the Route sets
	// set-forwarded-headers: replace, and the NetworkPolicy lets only the
	// router reach the pod). Empty: every request but /healthz is refused.
	AllowedSources []netip.Prefix
	// Log gets one line per request: method, path pattern, status, duration.
	Log *log.Logger
}

// UpstreamTransport reaches the API server trusting roots only (the cluster
// CA, not the system roots), TLS 1.2 or later, without a proxy, on the
// read-only transport. It neither asks for nor unpacks compression itself:
// the caller's Accept-Encoding is passed on and a gzip body passed back as
// is (less traffic, no decompression here; the cap counts the bytes sent).
// A transport follows no redirect; Handler refuses them too.
func UpstreamTransport(roots *x509.CertPool) http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	t.DisableCompression = true
	t.ResponseHeaderTimeout = time.Minute
	t.MaxResponseHeaderBytes = 1 << 20
	return readonly.Transport(t)
}

// Handler is the relay. Build it with New.
type Handler struct {
	cfg   Config
	slots chan struct{}
	lists chan struct{}
}

func New(cfg Config) *Handler {
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = DefaultMaxConcurrent
	}
	if cfg.MaxConcurrentLists <= 0 {
		cfg.MaxConcurrentLists = DefaultMaxConcurrentLists
	}
	if cfg.ListQueueWait <= 0 {
		cfg.ListQueueWait = DefaultListQueueWait
	}
	if cfg.MaxResponseBytes <= 0 {
		cfg.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if cfg.ListTimeout <= 0 {
		cfg.ListTimeout = DefaultListTimeout
	}
	if cfg.WatchTimeout <= 0 {
		cfg.WatchTimeout = DefaultWatchTimeout
	}
	if cfg.Log == nil {
		cfg.Log = log.Default()
	}
	return &Handler{cfg: cfg, slots: make(chan struct{}, cfg.MaxConcurrent), lists: make(chan struct{}, cfg.MaxConcurrentLists)}
}

// token is an RFC 6750 bearer token; anything else is not forwarded.
var token = regexp.MustCompile(`^Bearer [A-Za-z0-9\-._~+/]+=*$`)

const maxToken = 16 << 10

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start, rec := time.Now(), &recorder{ResponseWriter: w}
	pattern, mode := "-", ""
	defer func() {
		h.cfg.Log.Printf("relay %s %s%s %d %s", safeMethod(r.Method), pattern, mode, rec.code(), time.Since(start).Round(time.Millisecond))
	}()
	if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
		pattern = "/healthz"
		rec.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(rec, "ok\n")
		return
	}
	if !h.allowedSource(r.Header.Values("X-Forwarded-For")) {
		refuse(rec, http.StatusForbidden, "this source address is not allowed")
		return
	}
	if r.Method != http.MethodGet {
		rec.Header().Set("Allow", http.MethodGet)
		refuse(rec, http.StatusMethodNotAllowed, "only GET is relayed")
		return
	}
	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || len(auth[0]) > maxToken || !token.MatchString(auth[0]) {
		refuse(rec, http.StatusUnauthorized, "a bearer token is required")
		return
	}
	// the path exactly as sent: no escape, no absolute-form request target
	rawPath, rawQuery, _ := strings.Cut(r.RequestURI, "?")
	k, matched := h.cfg.Rules.match(rawPath)
	if k == refused || rawPath != r.URL.Path {
		refuse(rec, http.StatusForbidden, "this path is not relayed")
		return
	}
	pattern = matched
	query, watch, err := checkQuery(k, rawQuery)
	if err != nil {
		refuse(rec, http.StatusBadRequest, err.Error())
		return
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		refuse(rec, http.StatusBadRequest, "a GET request has no body")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		rec.Header().Set("Retry-After", "1")
		refuse(rec, http.StatusTooManyRequests, "too many requests in flight")
		return
	}
	timeout := h.cfg.ListTimeout
	if mode = " list"; watch {
		timeout, mode = h.cfg.WatchTimeout, " watch"
	} else if k == collection {
		if !h.listSlot(r.Context()) {
			rec.Header().Set("Retry-After", "1")
			refuse(rec, http.StatusTooManyRequests, "too many lists in flight")
			return
		}
		defer func() { <-h.lists }()
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	// a client that stops reading cannot hold its slot past the deadline
	_ = http.NewResponseController(rec).SetWriteDeadline(time.Now().Add(timeout))
	h.forward(ctx, rec, r, auth[0], rawPath, query, watch, pattern)
}

// allowedSource: the last X-Forwarded-For value (the one the router wrote;
// with "replace" the only one) is an address inside AllowedSources. A
// missing or garbled header is not.
func (h *Handler) allowedSource(header []string) bool {
	if len(header) == 0 {
		return false
	}
	values := strings.Split(header[len(header)-1], ",")
	addr, err := netip.ParseAddr(strings.TrimSpace(values[len(values)-1]))
	if err != nil || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range h.cfg.AllowedSources {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// listSlot waits up to ListQueueWait for a list slot; false: none came (or
// the client left). client-go retries a 429 with Retry-After by itself.
func (h *Handler) listSlot(ctx context.Context) bool {
	timer := time.NewTimer(h.cfg.ListQueueWait)
	defer timer.Stop()
	select {
	case h.lists <- struct{}{}:
		return true
	case <-timer.C:
		return false
	case <-ctx.Done():
		return false
	}
}

// forwardedHeaders are the only request headers sent upstream (besides
// Authorization). Impersonate-*, X-Remote-*, cookies, X-Forwarded-*,
// Upgrade and every other header stay here.
var forwardedHeaders = []string{"Accept", "Accept-Encoding", "User-Agent"}

// returnedHeaders are the only response headers passed back.
var returnedHeaders = []string{"Content-Type", "Content-Encoding", "Cache-Control", "Warning", "Retry-After", "Audit-Id"}

func (h *Handler) forward(ctx context.Context, w http.ResponseWriter, in *http.Request, auth, path, query string, watch bool, pattern string) {
	target := url.URL{Scheme: h.cfg.Upstream.Scheme, Host: h.cfg.Upstream.Host, Path: path, RawQuery: query}
	out, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		refuse(w, http.StatusBadGateway, "upstream request failed")
		return
	}
	out.Header.Set("Authorization", auth)
	for _, key := range forwardedHeaders {
		if value := in.Header.Get(key); value != "" {
			out.Header.Set(key, value)
		}
	}
	resp, err := h.cfg.Transport.RoundTrip(out)
	if err != nil {
		// the error names the URL, selectors included: not logged, not returned
		h.cfg.Log.Printf("relay %s: upstream unreachable (%s)", pattern, errorClass(err))
		refuse(w, http.StatusBadGateway, "upstream request failed")
		return
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusSwitchingProtocols || (resp.StatusCode >= 300 && resp.StatusCode < 400):
		refuse(w, http.StatusBadGateway, "upstream answered with a redirect or an upgrade; not relayed")
		return
	case !watch && resp.ContentLength > h.cfg.MaxResponseBytes:
		h.cfg.Log.Printf("relay %s: response larger than %d MiB refused", pattern, h.cfg.MaxResponseBytes>>20)
		refuse(w, http.StatusBadGateway, "upstream response too large")
		return
	}
	for _, key := range returnedHeaders {
		if values := resp.Header.Values(key); len(values) > 0 {
			w.Header()[key] = values
		}
	}
	if resp.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	w.WriteHeader(resp.StatusCode)
	if watch {
		// client-go waits for the headers before it reads a single event
		_ = http.NewResponseController(w).Flush()
	}
	h.copyBody(w, resp.Body, watch, pattern)
}

// copyBody streams body to w: a watch flushed after every read and without a
// size cap (its deadline bounds it), anything else up to MaxResponseBytes.
// A body that breaks or passes the cap aborts the response, so the client
// sees a failed request, never a short one that looks whole.
func (h *Handler) copyBody(w http.ResponseWriter, body io.Reader, watch bool, pattern string) {
	flush := http.NewResponseController(w)
	// a watch event is small and a watch lives long: a small buffer per watch
	buf := make([]byte, 32<<10)
	if watch {
		buf = make([]byte, 8<<10)
	}
	var sent int64
	for {
		n, err := body.Read(buf)
		if n > 0 {
			if sent += int64(n); !watch && sent > h.cfg.MaxResponseBytes {
				h.cfg.Log.Printf("relay %s: response passed %d MiB; aborted", pattern, h.cfg.MaxResponseBytes>>20)
				panic(http.ErrAbortHandler)
			}
			if _, werr := w.Write(buf[:n]); werr != nil {
				return // the client went away
			}
			if watch {
				_ = flush.Flush()
			}
		}
		switch {
		case err == io.EOF:
			return
		case err != nil && watch:
			return // the watch ends; client-go starts a new one
		case err != nil:
			panic(http.ErrAbortHandler)
		}
	}
}

func refuse(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, "relay: "+message+"\n")
}

// errorClass names a transport error without its text (which holds the URL).
func errorClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return "certificate not trusted"
	}
	return "connection error"
}

// safeMethod keeps an odd method name out of the log line.
func safeMethod(method string) string {
	if methodName.MatchString(method) {
		return method
	}
	return "OTHER"
}

var methodName = regexp.MustCompile(`^[A-Z]{1,10}$`)

// recorder remembers the status written, for the log line. Unwrap lets
// http.ResponseController reach the server's writer to flush a watch.
type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) code() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}
