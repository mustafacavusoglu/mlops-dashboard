package serving

// Regression tests for the security review of 2026-12 (F-02, F-07, F-10, F-11).

import (
	"fmt"
	"testing"
	"time"

	"monitor/internal/model"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func scaledObject(spec map[string]any) *unstructured.Unstructured {
	spec["scaleTargetRef"] = map[string]any{"name": "m-predictor"}
	return &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"name": "so", "namespace": "ns"}, "spec": spec}}
}

func cronTrigger(start string, replicas string) map[string]any {
	return map[string]any{"type": "cron", "metadata": map[string]any{"timezone": "UTC", "start": start, "end": "0 19 * * *", "desiredReplicas": replicas}}
}

func attach(t *testing.T, spec map[string]any) *model.Scaling {
	t.Helper()
	models := []model.Model{{Namespace: "ns", Name: "m"}}
	AttachScaling(models, []*unstructured.Unstructured{scaledObject(spec)}, time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	if models[0].Scaling == nil {
		t.Fatal("no scaling attached")
	}
	return models[0].Scaling
}

// F-02: a cron start that makes robfig/cron panic is reported, not fatal.
func TestBadCronTriggerIsReportedNotFatal(t *testing.T) {
	s := attach(t, map[string]any{"triggers": []any{
		map[string]any{"type": "cron", "metadata": map[string]any{"start": "TZ=UTC", "end": "0 19 * * *", "desiredReplicas": "2"}},
	}})
	if s.Error == "" || len(s.Windows) != 0 {
		t.Fatalf("scaling = %+v, want the trigger reported as unreadable", s)
	}
}

// F-07 and F-11: trigger count and replica counts from a ScaledObject are bounded.
func TestScaledObjectIsBounded(t *testing.T) {
	triggers := make([]any, 500)
	for i := range triggers {
		triggers[i] = cronTrigger(fmt.Sprintf("%d 7 * * *", i%60), "2147483647")
	}
	s := attach(t, map[string]any{"minReplicaCount": int64(-5), "maxReplicaCount": int64(2147483647), "triggers": triggers})
	if len(s.Windows) != maxCronTriggers || s.Error == "" {
		t.Fatalf("windows = %d, error %q; want %d and a note", len(s.Windows), s.Error, maxCronTriggers)
	}
	if s.MinReplicas != 0 || s.MaxReplicas != maxReplicas || s.DesiredNow > maxReplicas {
		t.Fatalf("bounds = min %d max %d now %d", s.MinReplicas, s.MaxReplicas, s.DesiredNow)
	}
	for _, day := range s.Week {
		for _, n := range day {
			if n > maxReplicas {
				t.Fatalf("week holds %d", n)
			}
		}
	}
}

// F-10: credentials and signed queries in a storage URI are not shown.
func TestPublicURI(t *testing.T) {
	for raw, want := range map[string]string{
		"s3://models/llama-3-8b": "s3://models/llama-3-8b",
		"https://user:s3cr3t@minio.internal:9000/models/x?X-Amz-Signature=abc#frag": "https://minio.internal:9000/models/x",
		"pvc://claim/path":       "pvc://claim/path",
		"oci://registry/repo:v1": "oci://registry/repo:v1",
		"":                       "",
		"http://[bad":            "",
		"minio:pw@host/bucket":   "",
	} {
		if got := publicURI(raw); got != want {
			t.Errorf("publicURI(%q) = %q, want %q", raw, got, want)
		}
	}
}

// N-02: the week of a ScaledObject is computed once per object version and
// week, not in every snapshot.
func TestWeekIsComputedOncePerObjectVersion(t *testing.T) {
	so := scaledObject(map[string]any{"triggers": []any{cronTrigger("0 7 * * *", "3")}})
	so.SetResourceVersion("41")
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	view := func() *model.Scaling {
		models := []model.Model{{Namespace: "ns", Name: "m"}}
		AttachScaling(models, []*unstructured.Unstructured{so}, now)
		return models[0].Scaling
	}
	first, second := view(), view()
	if &first.Week[0][0] != &second.Week[0][0] || first.Week[2][8] != 3 {
		t.Fatalf("week was computed again for the same version (or is wrong: %v)", first.Week[2])
	}
	// a changed object is read again
	so.Object["spec"].(map[string]any)["triggers"] = []any{cronTrigger("0 7 * * *", "5")}
	so.SetResourceVersion("42")
	if changed := view(); changed.Week[2][8] != 5 {
		t.Fatalf("week after a change = %v", changed.Week[2])
	}
}
