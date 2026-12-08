package history

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetchFiltersPairs(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	t0 := now.Add(-2 * time.Minute).Unix()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		queries = append(queries, q)
		value := "4"
		if strings.Contains(q, "available") {
			value = "3"
		}
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"namespace":"chat","deployment":"llama.v1-predictor"},"values":[[%d,"%s"],[%d,"%s"]]},
			{"metric":{"namespace":"other","deployment":"llama.v1-predictor"},"values":[[%d,"1"]]}]}}`, t0, value, t0+60, value, t0)
	}))
	defer srv.Close()

	s := NewSource(srv.URL, time.Second, func() []Workload {
		return []Workload{{Namespace: "chat", Deployment: "llama.v1-predictor"}, {Namespace: "other", Deployment: "x"}}
	})
	s.refresh(context.Background(), now)

	if len(queries) != 2 {
		t.Fatalf("queries = %d, want one per metric for all new workloads: %v", len(queries), queries)
	}
	if !strings.Contains(queries[0], `deployment=~"llama\\.v1-predictor|x"`) || !strings.HasPrefix(queries[0], "max by (namespace, deployment) (kube_deployment_spec_replicas{") {
		t.Fatalf("query = %s", queries[0])
	}
	summary := s.Summary("chat", "llama.v1-predictor")
	if summary == nil || summary.MissingReplicaHours*60 < 1.9 || summary.MissingReplicaHours*60 > 2.1 {
		t.Fatalf("summary = %+v", summary)
	}
	if s.Summary("other", "llama.v1-predictor") != nil {
		t.Fatal("a pair matched only by the regex cross-product was kept")
	}
	if s.Health().State != "ready" {
		t.Fatalf("health = %+v", s.Health())
	}

	// next refresh asks only from the last fetch (minus overlap) for known workloads
	queries = nil
	s.refresh(context.Background(), now.Add(5*time.Minute))
	if len(queries) != 2 {
		t.Fatalf("second refresh queries = %d", len(queries))
	}
}
