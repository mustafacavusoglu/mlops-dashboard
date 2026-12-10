package dashboard

// Regression tests for the security review of 2026-12 (F-02, F-07).

import (
	"context"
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

// A viewer is sent what the manager view is made of and none of the detail
// that only the MLOps view shows; an editor is sent everything.
func TestViewerGetsTheManagerShareOnly(t *testing.T) {
	isvc := object("serving.kserve.io/v1beta1", "InferenceService", "chat", "llama", map[string]any{"predictor": map[string]any{"model": map[string]any{
		"runtime": "vllm-yok", "storageUri": "s3://gizli-kova/llama", "resources": map[string]any{"limits": map[string]any{"nvidia.com/gpu": "2"}}}}})
	isvc.Object["status"] = map[string]any{
		"url":        "https://llama-chat.apps.ic.example",
		"conditions": []any{map[string]any{"type": "Ready", "status": "False", "reason": "RevisionFailed", "message": "CUDA out of memory on node gpu-node-7"}},
	}
	pod := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "llama-predictor-abc", "namespace": "chat", "labels": map[string]any{"serving.kserve.io/inferenceservice": "llama"}},
		"spec":     map[string]any{"nodeName": "gpu-node-7", "containers": []any{map[string]any{"name": "kserve-container", "image": "ic-registry.example/vllm:1"}}},
		"status": map[string]any{"phase": "Running", "containerStatuses": []any{
			map[string]any{"name": "kserve-container", "ready": false, "restartCount": int64(3), "state": map[string]any{"waiting": map[string]any{"reason": "CrashLoopBackOff"}}}}},
	}}
	cron := object("argoproj.io/v1alpha1", "CronWorkflow", "chat", "gece-isi", map[string]any{"schedule": "0 2 * * *", "workflowSpec": map[string]any{
		"templates": []any{map[string]any{"container": map[string]any{"image": "ic-registry.example/mlops/app-chat:v1"}}}}})
	api := NewHandler(Sources{
		Projects: func() projects.Snapshot {
			return projects.Snapshot{Stale: true, Error: "fetch from https://dev.azure.ic.example failed"}
		},
		Cluster: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{
				resources.InferenceServices: {isvc}, resources.CronWorkflows: {cron}}, Health: model.SourceHealth{State: model.StateReady}}
		},
		Pods: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{cluster.Pods: {pod}}, SyncedNamespaces: map[string]bool{"chat": true}}
		},
		Images: checkedImages{},
		Values: tables{},
		Editor: func(r *http.Request) bool { return r.Header.Get("X-Test-Role") == "editor" },
	}, config.Config{Resources: resources, ConsoleURL: "https://console.ic.example", Serving: config.ServingRules{LLMImageKeywords: []string{"vllm"}, GPUResourceName: "nvidia.com/gpu", MIGResourcePrefix: "nvidia.com/mig-"}})

	get := func(role string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
		req.Header.Set("X-Test-Role", role)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	detail := []string{"sqlprod01.ic.example", "MUSTERI_TABLOSU", "gizli-kova", "llama-chat.apps", "gpu-node-7", "ic-registry.example", "CUDA out of memory", "console.ic.example", "dev.azure.ic.example", "CrashLoopBackOff", "manifests", "bildirilen-imaj-v9"}
	editor, viewer := get("editor"), get("viewer")
	for _, text := range detail {
		if !strings.Contains(editor, text) {
			t.Errorf("the editor's answer lacks %q: the test no longer checks what it means to", text)
		}
		if strings.Contains(viewer, text) {
			t.Errorf("%q reached a viewer: %s", text, viewer)
		}
	}
	// what the manager view counts with is still there
	for _, text := range []string{`"name":"llama"`, `"namespace":"chat"`, `"state":"NotReady"`, `"reason":"RevisionFailed"`, `"type":"llm"`, `"gpu":2`,
		`"phase":"Running"`, `"restarts":3`, `"node":"-"`, `"runtimeMissing":true`, `"name":"gece-isi"`, `"reference":"imaj 1","status":"exist"`, `"projects":{"state":"degraded","error":"ayrıntı editörlere gösterilir"}`} {
		if !strings.Contains(viewer, text) {
			t.Errorf("the viewer's answer lacks %s: %s", text, viewer)
		}
	}
}

// checkedImages reports every image as present in the registry.
type checkedImages struct{}

func (checkedImages) ManifestURL(namespace, imageID string) string {
	return "https://nexus.ic.example/app-" + namespace + "/manifests/" + imageID
}

func (checkedImages) Lookup(_ context.Context, urls []string) map[string]model.ImageResult {
	out := make(map[string]model.ImageResult, len(urls))
	for _, url := range urls {
		out[url] = model.ImageResult{Reference: url, URL: url, Status: model.ImageExist}
	}
	return out
}

// tables gives every CronWorkflow an input table, as the values source would.
type tables struct{}

func (tables) Attach(views []model.CronWorkflow) {
	for i := range views {
		views[i].Data = []model.BatchData{{ImageID: "bildirilen-imaj-v9", Match: model.MatchSchedule, Input: &model.TableRef{Server: "sqlprod01.ic.example", Database: "Analitik", Schema: "dbo", Table: "MUSTERI_TABLOSU"}}}
	}
}

func (tables) Health() model.SourceHealth { return model.SourceHealth{State: model.StateReady} }
