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
	url  string
	http *http.Client
}

func New(baseURL string, timeout time.Duration) *Client {
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if pem, err := os.ReadFile(serviceCAFile); err == nil {
		roots.AppendCertsFromPEM(pem)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return &Client{url: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: timeout, Transport: readonly.Transport(transport),
		// the query API answers directly; the service account token is not sent anywhere a redirect points
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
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
	if token, err := os.ReadFile(tokenFile); err == nil {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// the transport error names the address and the whole query: log it, do not return it
		log.Printf("thanos %s: %v", path, err)
		return nil, fmt.Errorf("thanos %s: connection failed", path)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("thanos read: %w", err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("thanos response is larger than %d MiB", maxBody>>20)
	}
	if resp.StatusCode != http.StatusOK {
		log.Printf("thanos %s: HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
		return nil, fmt.Errorf("thanos %s: HTTP %d", path, resp.StatusCode)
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
		return nil, fmt.Errorf("thanos parse: %w", err)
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
