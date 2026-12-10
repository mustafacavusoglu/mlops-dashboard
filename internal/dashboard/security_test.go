package dashboard

// Regression tests for the security review of 2026-12 (F-02, F-07).

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/model"
	"monitor/internal/projects"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// F-02: a schedule that made the cron parser panic is shown as a schedule
// error on its own row; the dashboard keeps answering.
func TestBadScheduleDoesNotStopTheDashboard(t *testing.T) {
	bad := object("argoproj.io/v1alpha1", "CronWorkflow", "tenant", "bad", map[string]any{"schedule": "TZ=UTC"})
	good := object("argoproj.io/v1alpha1", "CronWorkflow", "tenant", "good", map[string]any{"schedule": "0 12 * * *"})
	api := NewHandler(Sources{
		Projects: func() projects.Snapshot { return projects.Snapshot{} },
		Cluster: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{resources.CronWorkflows: {bad, good}}}
		},
		Pods:   func() cluster.Snapshot { return cluster.Snapshot{} },
		Images: noImages{},
	}, config.Config{Resources: resources})

	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/dashboard", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"good"`) || !strings.Contains(rec.Body.String(), "invalid cron expression") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
}

// F-07: requests that arrive together share one computed snapshot.
func TestRequestsShareOneSnapshot(t *testing.T) {
	var built atomic.Int64
	api := NewHandler(Sources{
		Projects: func() projects.Snapshot { built.Add(1); return projects.Snapshot{} },
		Cluster:  func() cluster.Snapshot { return cluster.Snapshot{} },
		Pods:     func() cluster.Snapshot { return cluster.Snapshot{Health: model.SourceHealth{State: model.StateReady}} },
		Images:   noImages{},
	}, config.Config{Resources: resources})
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			api.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/dashboard", nil))
		}()
	}
	wg.Wait()
	if built.Load() != 1 {
		t.Fatalf("50 requests built %d snapshots, want 1", built.Load())
	}
}
