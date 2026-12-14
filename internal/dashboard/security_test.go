package dashboard

// Regression tests for the security review of 2026-12 (F-02, F-07).

import (
	"context"
	"encoding/json"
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
		"conditions": []any{map[string]any{"type": "Ready", "status": "False", "reason": "RevisionFailed", "message": "CUDA out of memory on node gpu-node-7", "lastTransitionTime": "2026-12-01T10:00:00Z"}},
		"components": map[string]any{"predictor": map[string]any{"latestCreatedRevision": "llama-predictor-00002", "latestReadyRevision": "llama-predictor-00001"}},
	}
	pod := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "llama-predictor-abc", "namespace": "chat", "labels": map[string]any{"serving.kserve.io/inferenceservice": "llama", "pod-template-hash": "7d9f8b6c5"}},
		"spec":     map[string]any{"nodeName": "gpu-node-7", "containers": []any{map[string]any{"name": "kserve-container", "image": "ic-registry.example/vllm:1"}}},
		"status": map[string]any{"phase": "Running", "containerStatuses": []any{
			map[string]any{"name": "kserve-container", "ready": false, "restartCount": int64(3), "state": map[string]any{"waiting": map[string]any{"reason": "CrashLoopBackOff"}}}}},
	}}
	cron := object("argoproj.io/v1alpha1", "CronWorkflow", "chat", "gece-isi", map[string]any{"schedule": "0 2 * * *", "workflowSpec": map[string]any{
		"entrypoint": "run", "templates": []any{map[string]any{"name": "run", "container": map[string]any{"image": "ic-registry.example/mlops/app-chat:v1", "env": []any{
			map[string]any{"name": "INPUT_SERVER", "value": "sqlprod01.ic.example"}, map[string]any{"name": "INPUT_DATABASE", "value": "OrnekAnaliz"},
			map[string]any{"name": "INPUT_TABLE", "value": "MUSTERI_TABLOSU"}, map[string]any{"name": "OUTPUT_SERVER", "value": "sqldw02.ic.example"},
			map[string]any{"name": "EXPERIMENT_ID", "value": "deney-7x9"}, map[string]any{"name": "LIMIT", "value": "987654"},
		}}}}}})
	// two containers name tables: which one the job uses is unclear, and both roles are told so
	unclear := object("argoproj.io/v1alpha1", "CronWorkflow", "chat", "belirsiz", map[string]any{"schedule": "0 3 * * *", "workflowSpec": map[string]any{"entrypoint": "main", "templates": []any{
		map[string]any{"name": "main", "steps": []any{[]any{map[string]any{"template": "a"}, map[string]any{"template": "b"}}}},
		map[string]any{"name": "a", "container": map[string]any{"env": []any{map[string]any{"name": "INPUT_TABLE", "value": "BIR"}}}},
		map[string]any{"name": "b", "container": map[string]any{"env": []any{map[string]any{"name": "INPUT_TABLE", "value": "IKI"}}}},
	}}})
	api := NewHandler(Sources{
		Projects: func() projects.Snapshot {
			return projects.Snapshot{Stale: true, Error: "fetch from https://dev.azure.ic.example failed", Projects: []model.Project{{Key: "CHAT", Namespace: "chat"}}}
		},
		Cluster: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{
				resources.InferenceServices: {isvc}, resources.CronWorkflows: {cron, unclear}}, Health: model.SourceHealth{State: model.StateReady}}
		},
		Pods: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{cluster.Pods: {pod}}, SyncedNamespaces: map[string]bool{"chat": true}}
		},
		Images: checkedImages{},
		Values: projectValues{},
		Editor: func(r *http.Request) bool { return r.Header.Get("X-Test-Role") == "editor" },
	}, config.Config{Resources: resources, ConsoleURL: "https://console.ic.example", ManagerShowProblems: true, Serving: config.ServingRules{LLMImageKeywords: []string{"vllm"}, GPUResourceName: "nvidia.com/gpu", MIGResourcePrefix: "nvidia.com/mig-"}})

	get := func(role string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
		req.Header.Set("X-Test-Role", role)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	detail := []string{
		"gizli-kova", "gpu-node-7", "ic-registry.example", "CUDA out of memory", "console.ic.example", "dev.azure.ic.example", "CrashLoopBackOff", "manifests",
		// a job's database servers and run settings
		"sqlprod01.ic.example", "sqldw02.ic.example", `"experimentId"`, "deney-7x9", `"limit"`, "987654",
		// a project's description and its batchDeploys entries, with what the registry says of them
		"Gizli proje aciklamasi", `"deploys"`, "bildirilen-imaj-v9", "DEPLOY_TABLOSU", "DEPLOY_SUNUCUSU",
		// which revisions a rollout is between, and the pods' ReplicaSets
		"llama-predictor-00001", "llama-predictor-00002", `"revision":"7d9f8b6c5"`,
	}
	editor, viewer := get("editor"), get("viewer")
	// a share link (internal/pages) answers with Viewer: exactly the viewer's answer
	if share, err := json.Marshal(api.Viewer(context.Background())); err != nil || string(share)+"\n" != viewer {
		t.Errorf("Viewer differs from the viewer's answer (%v):\n%s\n%s", err, share, viewer)
	}
	for role, body := range map[string]string{"editor": editor, "viewer": viewer} {
		if !strings.Contains(body, `"name":"belirsiz"`) || !strings.Contains(body, `"tablesUnclear":true`) || strings.Contains(body, `"table":"BIR"`) {
			t.Errorf("%s: an unclear job is not marked as such: %s", role, body)
		}
	}
	// a job whose only output field is a server is shown with no output at all
	if strings.Contains(viewer, `"output"`) {
		t.Errorf("an empty output reached a viewer: %s", viewer)
	}
	if strings.Count(viewer, `"team":"Analitik"`) != 4 {
		t.Errorf("the team is not on the model, the two jobs and the project: %s", viewer)
	}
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
		`"phase":"Running"`, `"restarts":3`, `"node":"-"`, `"runtimeMissing":true`, `"name":"gece-isi"`, `"reference":"imaj 1","status":"exist"`, `"projects":{"state":"degraded","error":"ayrıntı editörlere gösterilir"}`,
		// the endpoint, the team and which tables a job uses (without the server)
		`"url":"https://llama-chat.apps.ic.example"`, `"team":"Analitik"`, `"input":{"database":"OrnekAnaliz","table":"MUSTERI_TABLOSU"}`,
		// a project's name and where it is deployed, counted
		`"key":"CHAT"`, `"name":"Sohbet Asistani"`, `"managerProblems":true`,
		// that an old revision serves, and since when
		`"rollout":{"state":"old-revision-serving","since":"2026-12-01T10:00:00Z"}`,
		`"environments":[{"name":"UAT","own":true,"state":"present","deployCount":1},{"name":"PROD","own":false,"state":"present","stale":true,"deployCount":2}]`,
	} {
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

// projectValues is what the values source says of the namespace "chat".
type projectValues struct{}

func (projectValues) Describe(project *model.Project) {
	deploy := model.BatchDeploy{ImageID: "bildirilen-imaj-v9", ExperimentID: "deney-7x9", Limit: "987654",
		Input: &model.TableRef{Server: "DEPLOY_SUNUCUSU", Table: "DEPLOY_TABLOSU"}}
	project.Team, project.Name, project.Description = "Analitik", "Sohbet Asistani", "Gizli proje aciklamasi"
	project.Environments = []model.ProjectEnvironment{
		{Name: "UAT", Own: true, State: model.EnvPresent, DeployCount: 1, Deploys: []model.BatchDeploy{deploy}},
		{Name: "PROD", State: model.EnvPresent, Stale: true, DeployCount: 2, Deploys: []model.BatchDeploy{deploy, deploy}},
	}
}

func (projectValues) Team(string) string { return "Analitik" }

func (projectValues) Health() model.SourceHealth { return model.SourceHealth{State: model.StateReady} }
