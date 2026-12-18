package cluster

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// maxErrorBody bounds the body of a failed answer read into memory.
const maxErrorBody = 64 << 10

// quietErrors keeps the token a request carries out of the body of an answer
// that failed (not 2xx). client-go puts such a body into its error, and the
// watcher puts the error into the log and into the health editors see: a
// proxy or error page in front of an API server may quote the request
// headers there. A Kubernetes Status object (JSON) is kept, as client-go
// reads its reason (Expired, Forbidden, NotFound) and its message names the
// missing permission, with the token cut out; any other body becomes
// "HTTP <status>", and client-go then takes the reason from the status code
// (410 is still Gone, so an expired watch lists again).
type quietErrors struct{ next http.RoundTripper }

func (q quietErrors) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := q.next.RoundTrip(req)
	if err != nil || resp.StatusCode < 300 {
		return resp, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	resp.Body.Close()
	var status struct{ Kind string }
	token := strings.TrimSpace(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
	if resp.Header.Get("Content-Encoding") == "" && json.Unmarshal(body, &status) == nil && status.Kind == "Status" {
		if token != "" {
			body = bytes.ReplaceAll(body, []byte(token), []byte("[token]"))
		}
	} else {
		body = []byte("HTTP " + strconv.Itoa(resp.StatusCode))
		resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
		resp.Header.Del("Content-Encoding")
	}
	resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	resp.Header.Set("Content-Length", fmt.Sprint(len(body)))
	return resp, nil
}
