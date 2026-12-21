package environments

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/model"
)

// thanosOnly is a TLS stand-in for a metrics-only environment's route host:
// Thanos queries get an empty, valid answer; any other path (a Kubernetes
// API call) is recorded and refused.
type thanosOnly struct {
	*httptest.Server
	mu            sync.Mutex
	queries       int
	other         []string
	authorization map[string]bool
}

func newThanosOnly(t *testing.T) *thanosOnly {
	s := &thanosOnly{authorization: map[string]bool{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.authorization[r.Header.Get("Authorization")] = true
		if !strings.HasPrefix(r.URL.Path, "/api/v1/query") {
			s.other = append(s.other, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		s.queries++
		kind := "vector"
		if r.URL.Path == "/api/v1/query_range" {
			kind = "matrix"
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"` + kind + `","result":[]}}`))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *thanosOnly) seen() (int, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queries, append([]string(nil), s.other...)
}

// A metrics-only environment (0.0.55-console): no Kubernetes client at all,
// so nothing ever reaches an API host; its dashboard is empty and says the
// cluster is off; insight and the period report run from its Thanos; the
// scaling history is off (404); the list marks it; a mail's cluster
// sections have no data.
func TestMetricsOnlyEnvironment(t *testing.T) {
	logs := &syncBuffer{}
	log.SetOutput(logs)
	defer log.SetOutput(os.Stderr)
	thanos := newThanosOnly(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	set := startFrom(t, ctx, map[string]string{
		"environments.yaml": "environments:\n  - id: dr\n    name: DR\n    thanosURL: " + thanos.URL +
			"\n    consoleURL: https://console-openshift-console.apps.dr.sirket.example\n",
		"secrets/dr.token":  "dr-sa-token\n",
		"secrets/dr.ca.crt": certPEM(thanos.Server),
	})
	dr := set.find("dr")
	if dr == nil || !dr.MetricsOnly {
		t.Fatalf("dr: %+v", dr)
	}

	// the report reads Thanos at once and says so in its health; insight
	// waits 15 s for its first read (internal/insight covers it without workloads)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if report := dr.report.Window(time.Now(), 7); report.From != "" && reportReady(dr) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("report %+v", dr.report.Current().Sources.Thanos)
		}
	}
	if dr.insight == nil {
		t.Fatal("no insight source")
	}
	if rec := serve(set.Handler(Insight), "/api/insight?env=dr", true); rec.Code != http.StatusOK {
		t.Errorf("/api/insight answered %d", rec.Code)
	}
	if rec := serve(set.Handler(Report), "/api/report?env=dr", true); rec.Code != http.StatusOK {
		t.Errorf("/api/report answered %d", rec.Code)
	}
	if rec := serve(set.Handler(History), "/api/history?env=dr&namespace=a&deployment=b", true); rec.Code != http.StatusNotFound {
		t.Errorf("/api/history answered %d, want 404 (no ScaledObjects without the cluster)", rec.Code)
	}

	rec := serve(set.Handler(Dashboard), "/api/dashboard?env=dr", true)
	var answer map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("HTTP %d: %v", rec.Code, err)
	}
	sources, _ := answer["sources"].(map[string]any)
	for _, key := range []string{"cluster", "pods", "registry"} {
		if state := sources[key].(map[string]any)["state"]; state != model.StateOff {
			t.Errorf("sources.%s.state = %v, want off", key, state)
		}
	}
	if sources["history"] != nil || sources["values"] != nil {
		t.Errorf("history or values health in a metrics-only answer: %v", sources)
	}
	for _, key := range []string{"namespaces", "projects", "models", "cronWorkflows"} {
		if list, ok := answer[key].([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %v, want []", key, answer[key])
		}
	}
	viewer := dr.dashboard.Viewer(ctx)
	if viewer.Sources.Cluster.State != model.StateOff || viewer.Environment.ID != "dr" || viewer.Models == nil {
		t.Errorf("the viewer's answer: %+v", viewer)
	}

	rec = serve(set, "/api/environments", true)
	if !strings.Contains(rec.Body.String(), `{"id":"dr","name":"DR","default":false,"metricsOnly":true}`) || strings.Count(rec.Body.String(), "metricsOnly") != 1 {
		t.Errorf("/api/environments: %s", rec.Body.String())
	}

	mail := set.MailData("dr", 7, time.Now())
	if !mail.NoCluster || mail.Inventory != nil || mail.Batch.Jobs != 0 {
		t.Errorf("the mail of dr: %+v", mail)
	}
	if set.MailData("prod2", 7, time.Now()).NoCluster {
		t.Error("the local environment's mail says it has no cluster")
	}

	cancel()
	time.Sleep(50 * time.Millisecond)
	queries, other := thanos.seen()
	if queries == 0 || len(other) > 0 {
		t.Errorf("thanos got %d queries; non-Thanos paths %v", queries, other)
	}
	thanos.mu.Lock()
	for header := range thanos.authorization {
		if header != "Bearer dr-sa-token" {
			t.Errorf("thanos got %q", header)
		}
	}
	thanos.mu.Unlock()
	if out := logs.String(); !strings.Contains(out, "environment dr: kubernetes off (metrics only), thanos on, litellm off, values off, extra CA\n") ||
		strings.Contains(out, "dr-sa-token") || strings.Contains(out, "dr cluster watcher") || strings.Contains(out, "dr pods watcher") {
		t.Errorf("the log:\n%s", out)
	}
}

// remoteReach makes no Kubernetes client for a metrics-only environment.
func TestMetricsOnlyReachHasNoKubernetesClient(t *testing.T) {
	dir := secretDir(t, map[string]string{"dr.token": "t"})
	r, _, err := remoteReach(Spec{ID: "dr", Name: "DR", ThanosURL: "https://thanos.apps.dr.sirket.example", MetricsOnly: true}, dir, "")
	if err != nil || r.clients.Dynamic != nil || r.clients.Discovery != nil || r.thanos == nil {
		t.Fatalf("%+v %v", r.clients, err)
	}
}

func reportReady(e *Environment) bool {
	h := e.report.Response(time.Now()).Sources.Thanos
	return h != nil && h.State == model.StateReady
}

// With values.yaml on, a metrics-only environment still reads none.
func TestDescribeMetricsOnly(t *testing.T) {
	got := describe(Spec{ID: "dr", ThanosURL: "https://thanos.apps.dr.sirket.example", ValuesBranch: "DR", MetricsOnly: true}, false, true)
	if got != "environment dr: kubernetes off (metrics only), thanos on, litellm off, values off" {
		t.Errorf("%q", got)
	}
}
