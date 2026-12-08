package cluster

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestPodViewReportsUnschedulable(t *testing.T) {
	pod := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "llama-predictor-x"},
		"status": map[string]any{
			"phase": "Pending",
			"conditions": []any{map[string]any{"type": "PodScheduled", "status": "False", "reason": "Unschedulable",
				"message": "0/6 nodes are available: 3 Insufficient nvidia.com/gpu."}},
		},
	}}
	if got := PodView(pod).Unschedulable; got != "0/6 nodes are available: 3 Insufficient nvidia.com/gpu." {
		t.Fatalf("unschedulable = %q", got)
	}
}
