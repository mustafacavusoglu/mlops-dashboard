package history

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"monitor/internal/thanos"
)

func TestFetchFiltersPairs(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	t0 := now.Add(-2 * time.Minute).Unix()
	var queries, starts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		queries, starts = append(queries, q), append(starts, r.URL.Query().Get("start"))
		value := "4"
		if strings.Contains(q, "available") {
			value = "3"
		}
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"namespace":"chat","deployment":"llama.v1-predictor"},"values":[[%d,"%s"],[%d,"%s"]]},
			{"metric":{"namespace":"other","deployment":"llama.v1-predictor"},"values":[[%d,"1"]]}]}}`, t0, value, t0+60, value, t0)
	}))
	defer srv.Close()

	s := NewSource(thanos.New(srv.URL, QueryTimeout), func() []Workload {
		return []Workload{{Namespace: "chat", Deployment: "llama.v1-predictor"}, {Namespace: "other", Deployment: "x"}}
	})
	s.refresh(context.Background(), now)

	// the week of new workloads: a day per query, one query per metric for all of them
	if len(queries) != 14 {
		t.Fatalf("queries = %d, want 7 day chunks x 2 metrics: %v", len(queries), queries)
	}
	if !strings.Contains(queries[0], `deployment=~"llama\\.v1-predictor|x"`) || !strings.HasPrefix(queries[0], "max by (namespace, deployment) (kube_deployment_spec_replicas{") {
		t.Fatalf("query = %s", queries[0])
	}
	if want := strconv.FormatInt(now.Add(-chunk).Unix(), 10); starts[0] != want {
		t.Fatalf("first query starts at %s, want the newest day %s", starts[0], want)
	}
	summary, read := s.Summary("chat", "llama.v1-predictor")
	if summary == nil || !read || summary.MissingReplicaHours*60 < 1.9 || summary.MissingReplicaHours*60 > 2.1 {
		t.Fatalf("summary = %+v read = %v", summary, read)
	}
	if summary, _ := s.Summary("other", "llama.v1-predictor"); summary != nil {
		t.Fatal("a pair matched only by the regex cross-product was kept")
	}
	// Thanos has no series for other/x: read, but empty
	if summary, read := s.Summary("other", "x"); summary != nil || !read {
		t.Fatalf("workload without series: summary = %+v read = %v, want nil and read", summary, read)
	}
	if _, read := s.Summary("other", "never-asked"); read {
		t.Fatal("a workload never asked for counts as read")
	}
	if s.Health().State != "ready" {
		t.Fatalf("health = %+v", s.Health())
	}

	// the next refresh asks only from the last read (minus overlap)
	queries, starts = nil, nil
	s.refresh(context.Background(), now.Add(time.Minute))
	if want := strconv.FormatInt(now.Add(-overlap).Unix(), 10); len(queries) != 2 || starts[0] != want {
		t.Fatalf("second refresh: %d queries from %v, want 2 from %s", len(queries), starts, want)
	}

	// after a long outage the head is one chunk again, not the whole gap in one query
	queries, starts = nil, nil
	later := now.Add(3 * 24 * time.Hour)
	s.refresh(context.Background(), later)
	if want := strconv.FormatInt(later.Add(-chunk).Unix(), 10); starts[0] != want {
		t.Fatalf("refresh after an outage starts at %s, want %s", starts[0], want)
	}
	for _, start := range starts {
		if n, _ := strconv.ParseInt(start, 10, 64); n < later.Add(-Window).Unix() {
			t.Fatalf("query starts before the window: %s", start)
		}
	}
}

// A day Thanos cannot answer must not cost the days it did answer, and is
// asked for again (once per refresh) without re-reading those.
func TestBackfillKeepsChunksBeforeAFailure(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	failBefore := now.Add(-3 * chunk).Unix() // ranges ending at or before this fail
	queries := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries++
		start, _ := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
		end, _ := strconv.ParseInt(r.URL.Query().Get("end"), 10, 64)
		if end <= failBefore {
			http.Error(w, "query timed out", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"data":{"result":[{"metric":{"namespace":"chat","deployment":"llama-predictor"},"values":[[%d,"2"]]}]}}`, start)
	}))
	defer srv.Close()
	s := NewSource(thanos.New(srv.URL, QueryTimeout), func() []Workload { return []Workload{{Namespace: "chat", Deployment: "llama-predictor"}} })

	s.refresh(context.Background(), now)
	// 3 days x 2 metrics, then the first query of the failing day
	if queries != 7 {
		t.Fatalf("first refresh sent %d queries, want 7", queries)
	}
	if e := s.entries["chat/llama-predictor"]; e == nil || len(e.sorted) != 3 || e.from != failBefore || e.to != now.Unix() {
		t.Fatalf("entry after a failed chunk = %+v, want the 3 days that were read", e)
	}
	if summary, _ := s.Summary("chat", "llama-predictor"); summary == nil || s.Health().State != "degraded" {
		t.Fatalf("summary = %+v health = %+v, want the read days served and a degraded source", summary, s.Health())
	}

	// still failing: the new minutes plus one attempt at the failed day
	queries = 0
	s.refresh(context.Background(), now.Add(time.Minute))
	if queries != 3 {
		t.Fatalf("second refresh sent %d queries, want 2 (head) + 1 (failed day)", queries)
	}

	// Thanos answers again: only the missing days are read
	failBefore, queries = 0, 0
	s.refresh(context.Background(), now.Add(2*time.Minute))
	if e := s.entries["chat/llama-predictor"]; queries != 10 || e.from > now.Add(2*time.Minute-Window).Unix() || s.Health().State != "ready" {
		t.Fatalf("recovery: %d queries, from = %d, health = %+v; want 2 (head) + 4 days x 2 and the whole week read", queries, e.from, s.Health())
	}
	queries = 0
	s.refresh(context.Background(), now.Add(3*time.Minute))
	if queries != 2 {
		t.Fatalf("steady state sent %d queries, want 2", queries)
	}
}
