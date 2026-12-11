package litellm

import (
	"context"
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
	base string
	key  string
	http *http.Client
}

// NewClient is the one LiteLLM client of the app: the /api/litellm pages and
// the period report both read through it.
func NewClient(baseURL, masterKey string, timeout time.Duration) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), key: masterKey, http: &http.Client{Timeout: timeout, Transport: readonly.Transport(nil),
		// the master key is not sent anywhere a redirect points
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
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
		log.Printf("litellm %s: %v", path, err)
		return nil, fmt.Errorf("LiteLLM %s: connection failed", path)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("LiteLLM %s: read: %w", path, err)
	}
	if res.StatusCode >= 300 {
		return nil, &httpError{path: path, status: res.StatusCode}
	}
	return body, nil
}

// httpError says which list failed and how. LiteLLM's error text is left out:
// a 401 body quotes parts of the key that was sent.
type httpError struct {
	path   string
	status int
}

func (e *httpError) Error() string {
	return fmt.Sprintf("LiteLLM %s: HTTP %d", e.path, e.status)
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
			return nil, fmt.Errorf("LiteLLM %s: unexpected response", l.path)
		}
		all = append(all, items...)
		if l.sizeParam == "" || page >= totalPages || len(items) == 0 {
			break
		}
	}
	return all, nil
}
