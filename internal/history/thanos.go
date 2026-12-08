package history

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// In-cluster service account files: the token Thanos authorizes
// (cluster-monitoring-view) and OpenShift's service CA that signs thanos-querier.
const (
	tokenFile     = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	serviceCAFile = "/var/run/secrets/kubernetes.io/serviceaccount/service-ca.crt"
	maxBody       = 32 << 20
)

type thanos struct {
	url  string
	http *http.Client
}

func newThanos(baseURL string, timeout time.Duration) *thanos {
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if pem, err := os.ReadFile(serviceCAFile); err == nil {
		roots.AppendCertsFromPEM(pem)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return &thanos{url: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: timeout, Transport: transport}}
}

// series is one result of a range query: its labels and value at each timestamp (unix seconds).
type series struct {
	labels map[string]string
	values map[int64]int64
}

// queryRange runs a PromQL range query (GET only) and returns integer samples.
func (c *thanos) queryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]series, error) {
	params := url.Values{
		"query": {query},
		"start": {strconv.FormatInt(start.Unix(), 10)},
		"end":   {strconv.FormatInt(end.Unix(), 10)},
		"step":  {strconv.Itoa(int(step.Seconds()))},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"/api/v1/query_range?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if token, err := os.ReadFile(tokenFile); err == nil {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("thanos query: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("thanos read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("thanos query: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	var parsed struct {
		Data struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Values [][2]any          `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("thanos parse: %w", err)
	}
	out := make([]series, 0, len(parsed.Data.Result))
	for _, r := range parsed.Data.Result {
		s := series{labels: r.Metric, values: make(map[int64]int64, len(r.Values))}
		for _, v := range r.Values {
			ts, _ := v[0].(float64)
			text, _ := v[1].(string)
			if f, err := strconv.ParseFloat(text, 64); err == nil {
				s.values[int64(ts)] = int64(f + 0.5)
			}
		}
		out = append(out, s)
	}
	return out, nil
}
