package litellm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"monitor/internal/readonly"
)

// Client talks to the LiteLLM proxy with the master key. It only sends GET.
type Client struct {
	env  string // "" or "<env> ": the start of its log lines and errors (Named)
	base string
	key  string
	http *http.Client
}

// NewClient is the one LiteLLM client of the app: the /api/litellm pages and
// the period report both read through it. It is the local environment's,
// on the default transport.
func NewClient(baseURL, masterKey string, timeout time.Duration) *Client {
	return newClient(baseURL, masterKey, timeout, http.DefaultTransport)
}

// NewRemoteClient is another environment's LiteLLM client: it trusts roots
// (nil: the system's roots only), which are <id>.ca.crt's as well, and
// speaks TLS 1.2 or later.
func NewRemoteClient(baseURL, masterKey string, timeout time.Duration, roots *x509.CertPool) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return newClient(baseURL, masterKey, timeout, transport)
}

func newClient(baseURL, masterKey string, timeout time.Duration, next http.RoundTripper) *Client {
	base := strings.TrimRight(baseURL, "/")
	pin := pinned{next: next}
	// an address that does not parse pins nothing: every request is refused
	if target, err := url.Parse(base); err == nil && target.Host != "" {
		pin.scheme, pin.host = target.Scheme, target.Host
	}
	return &Client{base: base, key: masterKey, http: &http.Client{Timeout: timeout, Transport: readonly.Transport(pin),
		// the master key is not sent anywhere a redirect points
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// pinned sends requests to the scheme and host of the client's address only
// and refuses every other before it leaves: the master key goes nowhere else.
type pinned struct {
	next         http.RoundTripper
	scheme, host string
}

func (p pinned) RoundTrip(req *http.Request) (*http.Response, error) {
	if p.host == "" || !strings.EqualFold(req.URL.Scheme, p.scheme) || !strings.EqualFold(req.URL.Host, p.host) {
		return nil, fmt.Errorf("litellm: request to another host refused: the key is sent to its own LiteLLM only")
	}
	return p.next.RoundTrip(req)
}

// Named makes the client's log lines and errors begin with env, so a pod
// that reads several clusters says which one failed.
func (c *Client) Named(env string) *Client {
	c.env = env + " "
	return c
}

// Get sends one GET and returns the body, at most maxBody bytes. A non-2xx
// answer is an error that names the path and the status, never LiteLLM's text.
func (c *Client) Get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	res, err := c.http.Do(req)
	if err != nil {
		// the transport error names the internal address and the query: log it, do not return it
		log.Printf("%slitellm %s: %v", c.env, path, err)
		return nil, fmt.Errorf("%sLiteLLM %s: connection failed", c.env, path)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%sLiteLLM %s: read: %w", c.env, path, err)
	}
	if res.StatusCode >= 300 {
		return nil, &httpError{env: c.env, path: path, status: res.StatusCode}
	}
	return body, nil
}

// httpError says which list failed and how. LiteLLM's error text is left out:
// a 401 body quotes parts of the key that was sent.
type httpError struct {
	env    string
	path   string
	status int
}

func (e *httpError) Error() string {
	return fmt.Sprintf("%sLiteLLM %s: HTTP %d", e.env, e.path, e.status)
}

// IsNotFound reports whether LiteLLM answered 404: this version has no such endpoint.
func IsNotFound(err error) bool {
	var e *httpError
	return errors.As(err, &e) && e.status == http.StatusNotFound
}

// maxBody bounds one response of LiteLLM held in memory.
const maxBody = 16 << 20

// pageSize is LiteLLM's maximum page size for its paged lists.
const pageSize = 100

// maxPages guards against a broken total_pages: 200 pages × 100 rows.
const maxPages = 200

// items reads every item of a list. LiteLLM answers paged lists as
// {<itemsKey>: [...], total_pages: N}; unpaged ones as a bare array or {<itemsKey>: [...]}.
func (c *Client) items(ctx context.Context, l list) ([]json.RawMessage, error) {
	all := []json.RawMessage{}
	for page := 1; page <= maxPages; page++ {
		query := url.Values{}
		for k, v := range l.query {
			query[k] = v
		}
		if l.sizeParam != "" {
			query.Set("page", strconv.Itoa(page))
			query.Set(l.sizeParam, strconv.Itoa(pageSize))
		}
		body, err := c.Get(ctx, l.path, query)
		if err != nil {
			return nil, err
		}
		var items []json.RawMessage
		var totalPages int
		if l.itemsKey == "" {
			err = json.Unmarshal(body, &items)
		} else {
			var wrap map[string]json.RawMessage
			if err = json.Unmarshal(body, &wrap); err == nil {
				err = json.Unmarshal(wrap[l.itemsKey], &items)
				_ = json.Unmarshal(wrap["total_pages"], &totalPages)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%sLiteLLM %s: unexpected response", c.env, l.path)
		}
		all = append(all, items...)
		if l.sizeParam == "" || page >= totalPages || len(items) == 0 {
			break
		}
	}
	return all, nil
}
