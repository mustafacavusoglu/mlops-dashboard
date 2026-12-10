package insight

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/config"
	"monitor/internal/thanos"
)

var rules = config.ServingRules{GPUResourceName: "nvidia.com/gpu", MIGResourcePrefix: "nvidia.com/mig-"}

// fakeThanos answers by what the query contains; anything else has no data.
// DCGM answers with an error, as a metric a cluster does not have may.
func fakeThanos(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	vector := func(items ...string) string {
		return `{"status":"success","data":{"resultType":"vector","result":[` + strings.Join(items, ",") + `]}}`
	}
	item := func(labels, value string) string {
		return fmt.Sprintf(`{"metric":{%s},"value":[1765360000,"%s"]}`, labels, value)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		mu.Lock()
		queries = append(queries, r.Method+" "+r.URL.Path+" "+q)
		mu.Unlock()
		switch {
		case q == "custom_pending_pods":
			items := []string{item(`"namespace":"a"`, "1"), item(`"namespace":"b"`, "7")}
			for i := 0; i < 30; i++ {
				items = append(items, item(fmt.Sprintf(`"namespace":"n%d"`, i), "0"))
			}
			fmt.Fprint(w, vector(items...))
		case q == "custom_cache_hit" && r.URL.Path == "/api/v1/query_range":
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"job":"x"},"values":[[1765353600,"30"],[1765357200,"40"]]}]}}`)
		case q == "custom_cache_hit":
			fmt.Fprint(w, vector(item(`"job":"x","pod":"p"`, "37.5")))
		case strings.Contains(q, "DCGM"):
			http.Error(w, "boom", http.StatusBadGateway)
		case r.URL.Path == "/api/v1/query_range" && strings.HasPrefix(q, "sum(kube_node_status_allocatable"):
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1765353600,"16"],[1765357200,"16"]]}]}}`)
		case r.URL.Path == "/api/v1/query_range":
			fmt.Fprint(w, vector())
		case strings.HasPrefix(q, `sum(kube_node_status_allocatable{resource="nvidia_com_gpu"})`):
			fmt.Fprint(w, vector(item("", "16")))
		case strings.HasPrefix(q, "sum by (namespace) (kube_pod_container_resource_requests"):
			fmt.Fprint(w, vector(item(`"namespace":"chat"`, "4"), item(`"namespace":"rag"`, "6")))
		case strings.Contains(q, "kube_node_status_allocatable{resource=~"):
			fmt.Fprint(w, vector(item(`"resource":"nvidia_com_mig_1g_5gb"`, "8")))
		case strings.Contains(q, "vllm:request_success_total[24h]"):
			fmt.Fprint(w, vector(item(`"namespace":"chat","model_name":"llama"`, "1200.4"), item(`"namespace":"rag","model_name":"granite"`, "90")))
		case strings.Contains(q, "e2e_request_latency"):
			fmt.Fprint(w, vector(item(`"namespace":"chat","model_name":"llama"`, "2.5"), item(`"namespace":"rag","model_name":"granite"`, "NaN")))
		case strings.HasPrefix(q, "avg_over_time(clamp_max("):
			fmt.Fprint(w, vector(
				item(`"namespace":"chat","deployment":"llama-predictor"`, "0.995"),
				item(`"namespace":"rag","deployment":"llama-predictor"`, "0.1"), // regex cross-product, not a workload
			))
		default:
			fmt.Fprint(w, vector())
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(queries) }
}

func TestSnapshotFromThanos(t *testing.T) {
	srv, queries := fakeThanos(t)
	customCalls := 0
	s := NewSource(thanos.New(srv.URL, time.Second), rules, func() []Workload {
		return []Workload{{"chat", "llama-predictor"}, {"rag", "granite.v2-kserve"}}
	}, func() []CustomMetric {
		customCalls++
		return []CustomMetric{
			{ID: "pending", Query: `custom_pending_pods`, Label: "namespace"},
			{ID: "cache", Query: `custom_cache_hit`, Trend: true},
			{ID: "broken", Query: `DCGM_broken(`},
		}
	})
	now := time.Date(2026, 12, 10, 10, 0, 30, 0, time.UTC)
	s.refreshInstant(context.Background(), now)
	s.refreshTrends(context.Background(), now)

	for _, q := range queries() {
		if !strings.HasPrefix(q, "GET ") {
			t.Fatalf("non-GET request to Thanos: %s", q)
		}
	}
	if q := availabilityQuery(s.workloads()); !strings.Contains(q, `deployment=~"llama-predictor|granite\\.v2-kserve"`) {
		t.Fatalf("deployment names are not regex-quoted: %s", q)
	}

	snap := s.Snapshot(now)
	if snap.Health.State != "ready" {
		t.Fatalf("health = %+v, want ready when only some queries fail", snap.Health)
	}
	g := snap.GPU
	if g.Capacity == nil || *g.Capacity != 16 || g.Requested == nil || *g.Requested != 10 || len(g.Namespaces) != 2 || g.Namespaces[0].Name != "rag" {
		t.Fatalf("gpu = %+v", g)
	}
	if g.Utilization != nil || g.Idle != nil || len(g.MIG) != 1 || *g.MIG[0].Capacity != 8 || g.MIG[0].Requested != nil {
		t.Fatalf("gpu optional parts = %+v", g)
	}
	for _, name := range []string{"gpuUtilization", "gpuDevices", "gpuIdle", "waiting", "gpuUtilizationTrend", "requestsTrend"} {
		if !slices.Contains(snap.Missing, name) {
			t.Fatalf("missing = %v, want %s", snap.Missing, name)
		}
	}
	if slices.Contains(snap.Missing, "gpuCapacity") || slices.Contains(snap.Missing, "availability") {
		t.Fatalf("missing = %v lists metrics that have data", snap.Missing)
	}
	if len(snap.Usage) != 2 || snap.Usage[0].Model != "llama" || *snap.Usage[0].Requests24h != 1200.4 || *snap.Usage[0].LatencyP95 != 2.5 {
		t.Fatalf("usage = %+v", snap.Usage)
	}
	if snap.Usage[1].LatencyP95 != nil || snap.Usage[1].Tokens24h != nil {
		t.Fatalf("a NaN quantile or an absent metric became a number: %+v", snap.Usage[1])
	}
	if len(snap.Availability) != 1 || snap.Availability[0].Deployment != "llama-predictor" || snap.Availability[0].Namespace != "chat" {
		t.Fatalf("availability = %+v, want only the wanted pair", snap.Availability)
	}
	// custom metrics: asked for on every refresh, bounded, sorted; a failing one reports only itself
	if customCalls != 2 {
		t.Fatalf("custom() calls = %d, want one per refresh (instant, trends)", customCalls)
	}
	pending := snap.Custom["pending"]
	if len(pending.Series) != maxCustomSeries || pending.Series[0] != (LabeledValue{"b", 7}) || pending.Series[1] != (LabeledValue{"a", 1}) || pending.Trend != nil {
		t.Fatalf("custom pending = %+v", pending)
	}
	cache := snap.Custom["cache"]
	if len(cache.Series) != 1 || cache.Series[0] != (LabeledValue{"x · p", 37.5}) || len(cache.Trend) != 2 || cache.Trend[1] != [2]float64{1765357200, 40} {
		t.Fatalf("custom cache = %+v", cache)
	}
	if broken := snap.Custom["broken"]; broken.Error == "" || broken.Series != nil || len(broken.Error) > maxErrorText+len("…") {
		t.Fatalf("custom broken = %+v", broken)
	}
	if len(snap.Trends["gpuCapacity"]) != 2 || snap.Trends["gpuCapacity"][1] != [2]float64{1765357200, 16} {
		t.Fatalf("trends = %v", snap.Trends)
	}
}

func TestHandlerIsReadOnlyAndNeverNull(t *testing.T) {
	// Thanos unreachable: every query fails, the payload is still complete.
	s := NewSource(thanos.New("http://127.0.0.1:1", 200*time.Millisecond), rules, func() []Workload { return nil }, nil)
	s.refreshInstant(context.Background(), time.Now())
	s.refreshTrends(context.Background(), time.Now())

	rec := httptest.NewRecorder()
	s.Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/insight", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405", rec.Code)
	}
	rec = httptest.NewRecorder()
	// a query string is ignored: nothing from the request reaches PromQL
	s.Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, `/api/insight?query=up&namespace=x"}`, nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET = %d %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	if strings.Contains(body, "null") {
		t.Fatalf("payload has null where the UI maps over a list: %s", body)
	}
	var snap Snapshot
	if err := json.Unmarshal([]byte(body), &snap); err != nil || snap.Health.State != "degraded" || len(snap.Missing) == 0 {
		t.Fatalf("snapshot = %+v, err %v", snap, err)
	}
}

// The vLLM engine figures are keyed by the serving resource (from the pod
// name), so a model served under another name still finds its InferenceService.
func TestEngineFiguresPerWorkload(t *testing.T) {
	answers := map[string]string{ // first matching substring wins, longest first below
		`finished_reason=~"abort|error"`:      "12",
		"vllm:request_success_total[24h]":     "1200",
		"vllm:num_requests_running":           "3",
		"vllm:kv_cache_usage_perc":            "0.42",
		"vllm:inter_token_latency_seconds":    "0.03",
		"vllm:request_queue_time_seconds":     "0.8",
		"vllm:num_preemptions_total":          "2",
		"rate(vllm:generation_tokens_total[5": "310.5",
	}
	order := []string{`finished_reason=~"abort|error"`, "vllm:request_success_total[24h]", "vllm:num_requests_running", "vllm:kv_cache_usage_perc",
		"vllm:inter_token_latency_seconds", "vllm:request_queue_time_seconds", "vllm:num_preemptions_total", "rate(vllm:generation_tokens_total[5"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		for _, part := range order {
			if strings.Contains(q, part) {
				// the query must ask for the workload label it is keyed by
				if !strings.Contains(q, `label_replace(`) || !strings.Contains(q, "workload, model_name") {
					t.Errorf("query without the workload label: %s", q)
				}
				fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"namespace":"chat","workload":"llama-3-chat","model_name":"asistan"},"value":[1765360000,"%s"]}]}}`, answers[part])
				return
			}
		}
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	defer srv.Close()
	s := NewSource(thanos.New(srv.URL, time.Second), rules, func() []Workload { return nil }, nil)
	now := time.Date(2026, 12, 10, 10, 0, 30, 0, time.UTC)
	s.refreshInstant(context.Background(), now)

	usage := s.Snapshot(now).Usage
	if len(usage) != 1 {
		t.Fatalf("usage = %+v", usage)
	}
	u := usage[0]
	near := func(p *float64, want float64) bool { return p != nil && *p > want-0.001 && *p < want+0.001 }
	if u.Namespace != "chat" || u.Workload != "llama-3-chat" || u.Model != "asistan" {
		t.Fatalf("key = %+v", u)
	}
	if !near(u.Running, 3) || !near(u.KVCache, 42) || !near(u.TokenGapP95, 0.03) || !near(u.QueueP95, 0.8) || !near(u.Preemptions24h, 2) || !near(u.OutputRate, 310.5) || !near(u.ErrorRate, 1) {
		t.Fatalf("figures = %s", mustJSON(u))
	}
	if u.Waiting != nil || u.PrefixCacheHit != nil {
		t.Fatalf("a figure Thanos has no data for must be absent: %s", mustJSON(u))
	}
}

func mustJSON(v any) string { data, _ := json.Marshal(v); return string(data) }

// Every fixed query is at least well-formed text: balanced brackets and quotes.
// (No PromQL parser is in the module; the queries were not run on a real engine.)
func TestQueriesAreBalanced(t *testing.T) {
	all := append(instantQueries(rules), trendQueries(rules)...)
	all = append(all, query{"availability", availabilityQuery([]Workload{{"chat", "llama-predictor"}})})
	for _, q := range all {
		depth, quotes := map[rune]int{}, 0
		for _, c := range q.expr {
			switch c {
			case '(', '[', '{':
				depth[c]++
			case ')':
				depth['(']--
			case ']':
				depth['[']--
			case '}':
				depth['{']--
			case '"':
				quotes++
			}
			if depth['('] < 0 || depth['['] < 0 || depth['{'] < 0 {
				t.Fatalf("%s closes a bracket it did not open: %s", q.name, q.expr)
			}
		}
		if depth['('] != 0 || depth['['] != 0 || depth['{'] != 0 || quotes%2 != 0 {
			t.Fatalf("%s is unbalanced: %s", q.name, q.expr)
		}
	}
}

// A viewer gets the custom metrics a manager screen shows, and no error text from Thanos.
func TestViewerGetsManagerMetricsOnly(t *testing.T) {
	srv, _ := fakeThanos(t)
	s := NewSource(thanos.New(srv.URL, time.Second), rules, func() []Workload { return nil }, func() []CustomMetric {
		return []CustomMetric{{ID: "pending", Query: `custom_pending_pods`, Label: "namespace"}, {ID: "cache", Query: `custom_cache_hit`}, {ID: "broken", Query: `DCGM_broken(`}}
	})
	now := time.Date(2026, 12, 10, 10, 0, 30, 0, time.UTC)
	s.refreshInstant(context.Background(), now)
	s.mu.Lock()
	s.health.Error = "thanos /api/v1/query: HTTP 502"
	s.mu.Unlock()

	get := func(editor bool) string {
		rec := httptest.NewRecorder()
		s.Handler(func(*http.Request) bool { return editor }, func() map[string]bool { return map[string]bool{"pending": true, "broken": true} }).
			ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/insight", nil))
		return rec.Body.String()
	}
	editor, viewer := get(true), get(false)
	if !strings.Contains(editor, `"cache"`) || !strings.Contains(editor, "HTTP 502") {
		t.Fatalf("the editor's answer is reduced: %s", editor)
	}
	if strings.Contains(viewer, `"cache"`) || strings.Contains(viewer, "HTTP") || !strings.Contains(viewer, `"pending"`) || !strings.Contains(viewer, `"broken":{"error":"okunamadı"}`) {
		t.Fatalf("viewer answer: %s", viewer)
	}
}
