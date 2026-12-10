package litellm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
)

// client talks to the LiteLLM proxy with the master key. It only sends GET.
type client struct {
	base string
	key  string
	http *http.Client
}

func (c *client) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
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

// maxBody bounds one response of LiteLLM held in memory.
const maxBody = 16 << 20

// pageSize is LiteLLM's maximum page size for its paged lists.
const pageSize = 100

// maxPages guards against a broken total_pages: 200 pages × 100 rows.
const maxPages = 200

// items reads every item of a list. LiteLLM answers paged lists as
// {<itemsKey>: [...], total_pages: N}; unpaged ones as a bare array or {<itemsKey>: [...]}.
func (c *client) items(ctx context.Context, l list) ([]json.RawMessage, error) {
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
		body, err := c.get(ctx, l.path, query)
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
