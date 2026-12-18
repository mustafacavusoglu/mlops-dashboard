// Package thanos is a read-only client for the Prometheus HTTP API of a Thanos
// querier. Queries are written in this program; nothing a browser sends ever
// becomes PromQL here.
package thanos

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"monitor/internal/readonly"
)

// In-cluster service account files: the token Thanos authorizes
// (cluster-monitoring-view) and OpenShift's service CA that signs thanos-querier.
const (
	tokenFile     = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	serviceCAFile = "/var/run/secrets/kubernetes.io/serviceaccount/service-ca.crt"
	maxBody       = 32 << 20
)

type Client struct {
	name      string // of its log lines and errors: "thanos", or "<env> thanos" (Named)
	url       string
	tokenFile string // its token is read for every request; a missing file sends none
	http      *http.Client
}

// New is the local cluster's client: the pod's ServiceAccount token, and
// OpenShift's service CA trusted beside the system roots.
func New(baseURL string, timeout time.Duration) *Client {
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if pem, err := os.ReadFile(serviceCAFile); err == nil {
		roots.AppendCertsFromPEM(pem)
	}
	return NewWith(baseURL, timeout, tokenFile, roots)
}

// NewWith is a client that sends the token in tokenFile and trusts roots:
// another environment's Thanos (internal/environments). TLS 1.2 or later,
// certificates always checked.
func NewWith(baseURL string, timeout time.Duration, tokenFile string, roots *x509.CertPool) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return &Client{name: "thanos", url: strings.TrimRight(baseURL, "/"), tokenFile: tokenFile, http: &http.Client{Timeout: timeout, Transport: readonly.Transport(transport),
		// the query API answers directly; the service account token is not sent anywhere a redirect points
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Named makes the client's log lines and errors begin "<env> thanos", so a
// pod that reads several clusters says which one failed.
func (c *Client) Named(env string) *Client {
	c.name = env + " thanos"
	return c
}

// Point is one sample: unix seconds and a finite value.
type Point struct {
	T int64
	V float64
}

// Series is one result of a query: its labels and its points in time order.
// An instant query gives one point per series.
type Series struct {
	Labels map[string]string
	Points []Point
}

// QueryRange runs a PromQL range query.
func (c *Client) QueryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Series, error) {
	return c.get(ctx, "/api/v1/query_range", url.Values{
		"query": {query},
		"start": {strconv.FormatInt(start.Unix(), 10)},
		"end":   {strconv.FormatInt(end.Unix(), 10)},
		"step":  {strconv.Itoa(int(step.Seconds()))},
	})
}

// Query runs a PromQL instant query at the given time.
func (c *Client) Query(ctx context.Context, query string, at time.Time) ([]Series, error) {
	return c.get(ctx, "/api/v1/query", url.Values{"query": {query}, "time": {strconv.FormatInt(at.Unix(), 10)}})
}

// get sends one GET and reads a matrix or vector result. NaN and ±Inf samples
// are dropped: they mean "no value" and cannot be written as JSON.
func (c *Client) get(ctx context.Context, path string, params url.Values) ([]Series, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+path+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if token, err := os.ReadFile(c.tokenFile); err == nil {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// the transport error names the address and the whole query: log it, do not return it
		log.Printf("%s %s: %v", c.name, path, err)
		return nil, fmt.Errorf("%s %s: connection failed", c.name, path)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("%s read: %w", c.name, err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("%s response is larger than %d MiB", c.name, maxBody>>20)
	}
	if resp.StatusCode != http.StatusOK {
		// the status only: a proxy's error body may quote the request headers, the token among them
		log.Printf("%s %s: HTTP %d", c.name, path, resp.StatusCode)
		return nil, fmt.Errorf("%s %s: HTTP %d", c.name, path, resp.StatusCode)
	}
	var parsed struct {
		Data struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Values [][2]any          `json:"values"` // matrix
				Value  *[2]any           `json:"value"`  // vector
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("%s parse: %w", c.name, err)
	}
	out := make([]Series, 0, len(parsed.Data.Result))
	for _, r := range parsed.Data.Result {
		s := Series{Labels: r.Metric, Points: make([]Point, 0, len(r.Values)+1)}
		if r.Value != nil {
			r.Values = append(r.Values, *r.Value)
		}
		for _, v := range r.Values {
			ts, _ := v[0].(float64)
			text, _ := v[1].(string)
			if f, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				s.Points = append(s.Points, Point{T: int64(ts), V: f})
			}
		}
		out = append(out, s)
	}
	return out, nil
}
