package serving

import (
	"testing"
	"time"

	"monitor/internal/model"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func replica(name, hash string, created time.Time, ready bool, waiting string) *unstructured.Unstructured {
	state := map[string]any{"running": map[string]any{}}
	if waiting != "" {
		state = map[string]any{"waiting": map[string]any{"reason": waiting}}
	}
	phase := "Running"
	if waiting != "" {
		phase = "Pending"
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": name, "namespace": "ns", "creationTimestamp": created.Format(time.RFC3339),
			"labels": map[string]any{inferenceServiceLabel: "skor", componentLabel: "predictor", revisionLabel: hash}},
		"status": map[string]any{"phase": phase, "containerStatuses": []any{map[string]any{"name": mainContainer, "ready": ready, "state": state}}},
	}}
}

func TestRawRolloutOldRevisionServes(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	old := replica("skor-predictor-a", "5f7c9d8b4", now.Add(-48*time.Hour), true, "")
	broken := replica("skor-predictor-b", "6b8d4f9c7", now.Add(-time.Hour), false, "ImagePullBackOff")
	got := rawRollout([]*unstructured.Unstructured{old, broken}, now)
	if got == nil || got.State != model.RolloutOldServing || got.ServingRevision != "5f7c9d8b4" || got.FailingRevision != "6b8d4f9c7" || got.Reason != "ImagePullBackOff" || !got.Since.Equal(now.Add(-time.Hour)) {
		t.Fatalf("rollout = %+v", got)
	}

	// a new pod still on its way up is a rollout in progress, not a stuck one
	if got := rawRollout([]*unstructured.Unstructured{old, replica("skor-predictor-c", "6b8d4f9c7", now.Add(-time.Minute), false, "ContainerCreating")}, now); got != nil {
		t.Fatalf("starting pod: rollout = %+v, want none", got)
	}
	// the new revision serves: done
	if got := rawRollout([]*unstructured.Unstructured{old, replica("skor-predictor-d", "6b8d4f9c7", now.Add(-time.Hour), true, "")}, now); got != nil {
		t.Fatalf("new revision ready: rollout = %+v, want none", got)
	}
	// nothing older serves: a plain failure, not this case
	if got := rawRollout([]*unstructured.Unstructured{broken}, now); got != nil {
		t.Fatalf("no old revision: rollout = %+v, want none", got)
	}
	// a label that is no hash is not read
	if got := rawRollout([]*unstructured.Unstructured{old, replica("skor-predictor-e", "Not A Hash!", now.Add(-time.Hour), false, "CrashLoopBackOff")}, now); got != nil {
		t.Fatalf("bad hash: rollout = %+v, want none", got)
	}
}

func TestServerlessRollout(t *testing.T) {
	isvc := &unstructured.Unstructured{Object: map[string]any{"status": map[string]any{"components": map[string]any{"predictor": map[string]any{
		"latestCreatedRevision": "skor-predictor-00003", "latestReadyRevision": "skor-predictor-00002"}}}}}
	got := serverlessRollout(isvc, model.Model{State: model.ModelNotReady, Reason: "RevisionFailed"})
	if got == nil || got.ServingRevision != "skor-predictor-00002" || got.FailingRevision != "skor-predictor-00003" || got.Reason != "RevisionFailed" {
		t.Fatalf("rollout = %+v", got)
	}
	if got := serverlessRollout(isvc, model.Model{State: model.ModelReady}); got != nil {
		t.Fatalf("ready model: rollout = %+v, want none (a rollout under way)", got)
	}
}
