package dashboard

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/model"
	"monitor/internal/projects"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var resources = config.Resources{
	CronWorkflows:        schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "cronworkflows"},
	Workflows:            schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "workflows"},
	InferenceServices:    schema.GroupVersionResource{Group: "serving.kserve.io", Version: "v1beta1", Resource: "inferenceservices"},
	ServingRuntimes:      schema.GroupVersionResource{Group: "serving.kserve.io", Version: "v1alpha1", Resource: "servingruntimes"},
	LLMInferenceServices: schema.GroupVersionResource{Group: "serving.kserve.io", Version: "v1alpha1", Resource: "llminferenceservices"},
	ScaledObjects:        schema.GroupVersionResource{Group: "keda.sh", Version: "v1alpha1", Resource: "scaledobjects"},
}

type fakeImages struct{ t *testing.T }

func (fakeImages) ManifestURL(namespace, imageID string) string {
	return "https://nexus.example.test/app-" + namespace + "/manifests/" + imageID
}

func (f fakeImages) Lookup(_ context.Context, urls []string) map[string]model.ImageResult {
	want := "https://nexus.example.test/app-payments/manifests/v1"
	if len(urls) != 1 || urls[0] != want {
		f.t.Fatalf("image URLs = %v, want [%s]", urls, want)
	}
	checkedAt := time.Date(2026, 9, 27, 12, 1, 0, 0, time.UTC)
	return map[string]model.ImageResult{want: {URL: want, Status: model.ImageExist, CheckedAt: &checkedAt}}
}

func object(apiVersion, kind, namespace, name string, spec map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": apiVersion, "kind": kind,
		"metadata": map[string]any{"name": name, "namespace": namespace},
		"spec":     spec,
	}}
}

func namespace(name string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"name": name}}}
}

func TestDashboardEndpointCombinesBatchAndModels(t *testing.T) {
	cron := object("argoproj.io/v1alpha1", "CronWorkflow", "payments", "daily-job", map[string]any{
		"schedule": "0 12 * * *",
		"workflowSpec": map[string]any{"templates": []any{
			map[string]any{"name": "run", "container": map[string]any{"image": "registry.example.test/mlops/app-payments:v1"}},
		}},
	})
	withImage := func(namespace, image string) *unstructured.Unstructured {
		copy := cron.DeepCopy()
		copy.SetNamespace(namespace)
		copy.Object["spec"].(map[string]any)["workflowSpec"] = map[string]any{"templates": []any{
			map[string]any{"name": "run", "container": map[string]any{"image": image}},
		}}
		return copy
	}
	otherTeam := withImage("other-team", "busybox:1.36")
	cmCron := withImage("cm-proje", "registry.example.test/cm/app:v2")
	runtime := object("serving.kserve.io/v1alpha1", "ServingRuntime", "chatbot", "vllm", map[string]any{
		"containers": []any{map[string]any{"image": "quay.io/vllm/vllm-openai:0.6"}},
	})
	isvc := object("serving.kserve.io/v1beta1", "InferenceService", "chatbot", "llama", map[string]any{
		"predictor": map[string]any{"model": map[string]any{"runtime": "vllm"}},
	})
	api := NewHandler(Sources{
		Projects: func() projects.Snapshot {
			return projects.Snapshot{Projects: []model.Project{
				{Key: "PAYMENTS", Namespace: "payments"},
				{Key: "GHOST", Namespace: "ghost"},
				{Key: "CM_PROJE", Namespace: "cm-proje"},
			}}
		},
		Cluster: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{
				resources.CronWorkflows:   {cron, otherTeam, cmCron},
				resources.ServingRuntimes: {runtime}, resources.InferenceServices: {isvc},
				cluster.Namespaces: {namespace("payments"), namespace("chatbot"), namespace("other-team"), namespace("cm-proje")},
			}, Health: model.SourceHealth{State: model.StateReady}}
		},
		Pods:   func() cluster.Snapshot { return cluster.Snapshot{Health: model.SourceHealth{State: model.StateReady}} },
		Images: fakeImages{t},
	}, config.Config{
		Resources:         resources,
		Serving:           config.ServingRules{LLMImageKeywords: []string{"vllm"}, MLImageKeywords: []string{"triton"}},
		UIRefreshInterval: 30 * time.Second,
		ConsoleURL:        "https://console.example.test",
		EnvironmentID:     "prod",
		EnvironmentName:   "Prod",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("HTTP %d encoding=%q: %s", recorder.Code, recorder.Header().Get("Content-Encoding"), recorder.Body.String())
	}
	body, err := gzip.NewReader(recorder.Body)
	if err != nil {
		t.Fatal(err)
	}
	var response model.DashboardResponse
	if err := json.NewDecoder(body).Decode(&response); err != nil {
		t.Fatal(err)
	}

	if got := response.Console.Refs["InferenceService"]; got != "serving.kserve.io~v1beta1~InferenceService" || response.Console.URL != "https://console.example.test" {
		t.Fatalf("console = %+v", response.Console)
	}
	// the answer names its environment, for viewers (and share links) too
	if want := (model.Environment{ID: "prod", Name: "Prod"}); response.Environment != want || api.Viewer(context.Background()).Environment != want {
		t.Fatalf("environment = %+v, viewer %+v", response.Environment, api.Viewer(context.Background()).Environment)
	}
	if response.RefreshIntervalSeconds != 30 {
		t.Fatalf("refresh interval = %d, want 30", response.RefreshIntervalSeconds)
	}
	// Every CronWorkflow in the cluster is shown; images with an app- segment are checked.
	var rows []string
	for _, row := range response.CronWorkflows {
		rows = append(rows, fmt.Sprintf("%s:%d", row.Namespace, len(row.Images)))
	}
	if want := []string{"cm-proje:0", "other-team:0", "payments:1"}; !reflect.DeepEqual(rows, want) {
		t.Fatalf("cron workflows (namespace:images) = %v, want %v", rows, want)
	}
	if response.CronWorkflows[2].Images[0].Status != model.ImageExist || response.Sources.Registry.State != model.StateReady {
		t.Fatalf("payments images = %#v, registry = %#v", response.CronWorkflows[2].Images, response.Sources.Registry)
	}
	if len(response.Models) != 1 || response.Models[0].Type != model.TypeLLM || response.Models[0].Name != "llama" {
		t.Fatalf("models = %#v", response.Models)
	}
	if want := []string{"chatbot", "cm-proje", "ghost", "other-team", "payments"}; !reflect.DeepEqual(response.Namespaces, want) {
		t.Fatalf("namespaces = %v, want %v", response.Namespaces, want)
	}
	// Coverage shows the project without a namespace instead of hiding it.
	want := []model.Project{
		{Key: "PAYMENTS", Namespace: "payments", NamespaceExists: true, CronWorkflows: 1},
		{Key: "GHOST", Namespace: "ghost"},
		{Key: "CM_PROJE", Namespace: "cm-proje", NamespaceExists: true, CronWorkflows: 1},
	}
	if !reflect.DeepEqual(response.Projects, want) {
		t.Fatalf("projects = %+v, want %+v", response.Projects, want)
	}
}

type noImages struct{}

func (noImages) ManifestURL(string, string) string { return "" }
func (noImages) Lookup(context.Context, []string) map[string]model.ImageResult {
	return map[string]model.ImageResult{}
}

type fakeHistory map[string]*model.ScalingHistory

func (f fakeHistory) Summary(namespace, deployment string) (*model.ScalingHistory, bool) {
	summary, read := f[namespace+"/"+deployment]
	if summary == nil {
		return nil, read
	}
	out := *summary
	return &out, true
}

func (fakeHistory) Health() model.SourceHealth { return model.SourceHealth{State: model.StateReady} }

// Thanos is a refresh behind: it still reports the scale-up to 4 as short
// while four pods are ready. The live pods win; a model that is really short
// keeps its ongoing event, and pods of an unsynced namespace are unknown.
func TestHistoryOngoingIsCheckedAgainstLivePods(t *testing.T) {
	isvc := func(namespace, name string) *unstructured.Unstructured {
		return object("serving.kserve.io/v1beta1", "InferenceService", namespace, name, map[string]any{"predictor": map[string]any{"model": map[string]any{}}})
	}
	scaled := func(namespace, name, kind string) *unstructured.Unstructured {
		return object("keda.sh/v1alpha1", "ScaledObject", namespace, name, map[string]any{"scaleTargetRef": map[string]any{"name": name + "-predictor", "kind": kind}})
	}
	var pods []*unstructured.Unstructured
	for _, p := range []struct {
		namespace, owner string
		ready            int
	}{{"chat", "scaled-up", 4}, {"chat", "short", 2}, {"late", "unsynced", 4}} {
		for i := 0; i < p.ready; i++ {
			pods = append(pods, &unstructured.Unstructured{Object: map[string]any{
				"metadata": map[string]any{"name": fmt.Sprintf("%s-predictor-%d", p.owner, i), "namespace": p.namespace, "labels": map[string]any{"serving.kserve.io/inferenceservice": p.owner}},
				"status":   map[string]any{"phase": "Running", "containerStatuses": []any{map[string]any{"name": "kserve-container", "ready": true}}},
			}})
		}
	}
	ongoing := func() *model.ScalingHistory {
		return &model.ScalingHistory{ScaleUps: 1, Ongoing: &model.ScalingEvent{Kind: "up", From: 1, To: 4, MaxAvailable: 1}}
	}
	api := NewHandler(Sources{
		Projects: func() projects.Snapshot { return projects.Snapshot{} },
		Cluster: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{
				resources.InferenceServices: {isvc("chat", "scaled-up"), isvc("chat", "short"), isvc("chat", "no-metrics"), isvc("chat", "lws"), isvc("late", "unsynced")},
				resources.ScaledObjects:     {scaled("chat", "scaled-up", ""), scaled("chat", "short", "Deployment"), scaled("chat", "no-metrics", ""), scaled("chat", "lws", "LeaderWorkerSet"), scaled("late", "unsynced", "")},
			}}
		},
		Pods: func() cluster.Snapshot {
			return cluster.Snapshot{Objects: map[schema.GroupVersionResource][]*unstructured.Unstructured{cluster.Pods: pods}, SyncedNamespaces: map[string]bool{"chat": true, "late": false}}
		},
		Images: noImages{},
		History: fakeHistory{
			"chat/scaled-up-predictor": ongoing(), "chat/short-predictor": ongoing(), "late/unsynced-predictor": ongoing(),
			"chat/no-metrics-predictor": nil, "chat/lws-predictor": ongoing(),
		},
	}, config.Config{Resources: resources})

	got := map[string]model.Model{}
	for _, m := range api.snapshot(context.Background(), time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)).Models {
		got[m.Name] = m
	}
	if m := got["scaled-up"]; m.History == nil || m.History.Ongoing != nil || len(m.Pods) != 4 {
		t.Fatalf("scaled-up = history %+v, %d pods; want no ongoing event with 4 ready pods", m.History, len(m.Pods))
	}
	if m := got["short"]; m.History == nil || m.History.Ongoing == nil {
		t.Fatalf("short = %+v, want the ongoing scale-up kept with 2 of 4 ready", m.History)
	}
	if m := got["unsynced"]; m.Pods != nil || m.History == nil || m.History.Ongoing == nil {
		t.Fatalf("unsynced = pods %v history %+v, want unknown pods and Thanos left as it is", m.Pods, m.History)
	}
	if m := got["no-metrics"]; m.History != nil || !m.HistoryEmpty || m.Pods == nil || len(m.Pods) != 0 {
		t.Fatalf("no-metrics = %+v, want historyEmpty and a known, empty pod list", m)
	}
	if m := got["lws"]; m.History != nil || m.HistoryEmpty || m.Scaling.TargetKind != "LeaderWorkerSet" {
		t.Fatalf("lws = %+v, want no Deployment history for a LeaderWorkerSet target", m)
	}
	// known-empty pods are "pods":[] in the JSON, unknown pods are left out
	if empty, _ := json.Marshal(got["no-metrics"]); !bytes.Contains(empty, []byte(`"pods":[]`)) {
		t.Fatalf("no-metrics JSON = %s, want \"pods\":[]", empty)
	}
	if unknown, _ := json.Marshal(got["unsynced"]); bytes.Contains(unknown, []byte(`"pods"`)) {
		t.Fatalf("unsynced JSON = %s, want no pods key", unknown)
	}
}

// A metrics-only environment (0.0.55-console) has no Cluster or Pods source:
// the answer is valid and empty, its cluster, pods and registry "off", the
// project file's health kept; a viewer gets the same.
func TestMetricsOnlyAnswerIsEmptyAndSaysTheClusterIsOff(t *testing.T) {
	api := NewHandler(Sources{
		Projects: func() projects.Snapshot {
			return projects.Snapshot{Projects: []model.Project{{Key: "RISK", Namespace: "risk"}}, Stale: true, Error: "proje dosyası okunamadı"}
		},
		Images: fakeImages{t},
		Editor: func(r *http.Request) bool { return r.Header.Get("X-Editor") != "" },
	}, config.Config{Resources: resources, EnvironmentID: "dr", EnvironmentName: "DR", ManagerShowProblems: true})
	for _, editor := range []bool{true, false} {
		req := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
		if editor {
			req.Header.Set("X-Editor", "1")
		}
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %v", rec.Code, err)
		}
		sources := got["sources"].(map[string]any)
		for _, key := range []string{"cluster", "pods", "registry"} {
			if sources[key].(map[string]any)["state"] != "off" {
				t.Errorf("editor %v: %s = %v", editor, key, sources[key])
			}
		}
		if sources["projects"].(map[string]any)["state"] != "degraded" {
			t.Errorf("editor %v: the project file's health is lost: %v", editor, sources["projects"])
		}
		for _, key := range []string{"namespaces", "projects", "models", "cronWorkflows"} {
			if list, ok := got[key].([]any); !ok || len(list) != 0 {
				t.Errorf("editor %v: %s = %v, want []", editor, key, got[key])
			}
		}
		if env := got["environment"].(map[string]any); env["id"] != "dr" || got["managerProblems"] != true {
			t.Errorf("editor %v: %v", editor, got)
		}
	}
}
