package cluster

import (
	"encoding/json"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// The cache keeps what the views read and nothing else (security review F-18, F-06b).
func TestTrimKeepsOnlyWhatIsRead(t *testing.T) {
	pod := &unstructured.Unstructured{Object: map[string]any{
		"kind":     "Pod",
		"metadata": map[string]any{"name": "p", "labels": map[string]any{"component": "predictor"}},
		"spec": map[string]any{
			"nodeName": "node-1",
			"volumes":  []any{map[string]any{"name": "secret-volume"}},
			"containers": []any{map[string]any{
				"name": "kserve-container", "image": "registry/vllm:1",
				"env":       []any{map[string]any{"name": "HF_TOKEN", "value": "hf_SECRET"}},
				"args":      []any{"--api-key=SECRET"},
				"resources": map[string]any{"limits": map[string]any{"nvidia.com/gpu": "1"}},
			}},
		},
		"status": map[string]any{"phase": "Running"},
	}}
	workflow := &unstructured.Unstructured{Object: map[string]any{
		"kind":     "Workflow",
		"metadata": map[string]any{"name": "w", "annotations": map[string]any{"workflows.argoproj.io/scheduled-time": "2026-12-01T00:00:00Z"}},
		"spec":     map[string]any{"arguments": map[string]any{"parameters": []any{map[string]any{"value": "SECRET"}}}},
		"status":   map[string]any{"phase": "Succeeded", "startedAt": "a", "finishedAt": "b", "nodes": map[string]any{"n": map[string]any{"message": "SECRET"}}},
	}}
	for _, object := range []*unstructured.Unstructured{pod, workflow} {
		if _, err := trim(object); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(object.Object)
		if strings.Contains(string(data), "SECRET") || strings.Contains(string(data), "secret-volume") {
			t.Errorf("%s keeps data nobody reads: %s", object.GetKind(), data)
		}
	}
	view := PodView(pod)
	image, _, _ := unstructured.NestedString(pod.Object["spec"].(map[string]any)["containers"].([]any)[0].(map[string]any), "image")
	if view.Node != "node-1" || view.Phase != "Running" || image != "registry/vllm:1" {
		t.Fatalf("pod lost a field the views read: %+v image %q", view, image)
	}
	if phase, _, _ := unstructured.NestedString(workflow.Object, "status", "phase"); phase != "Succeeded" || len(workflow.GetAnnotations()) != 1 {
		t.Fatalf("workflow lost a field the views read: %v", workflow.Object)
	}
}
