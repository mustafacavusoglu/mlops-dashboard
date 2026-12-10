package serving

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"monitor/internal/model"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func objects(t *testing.T, list string) []*unstructured.Unstructured {
	t.Helper()
	var items []map[string]any
	if err := json.Unmarshal([]byte(list), &items); err != nil {
		t.Fatal(err)
	}
	out := make([]*unstructured.Unstructured, len(items))
	for i, item := range items {
		out[i] = &unstructured.Unstructured{Object: item}
	}
	return out
}

func byName(models []model.Model) map[string]model.Model {
	out := make(map[string]model.Model, len(models))
	for _, m := range models {
		out[m.Name] = m
	}
	return out
}

const runtimeFixtures = `[
  {"kind":"ServingRuntime","metadata":{"name":"vllm-v2","namespace":"chat"},"spec":{"containers":[{"name":"kserve-container","image":"quay.io/modh/vllm:2"}]}},
  {"kind":"ServingRuntime","metadata":{"name":"triton","namespace":"chat"},"spec":{"containers":[{"name":"kserve-container","image":"nvcr.io/nvidia/tritonserver:24.08"}]}}
]`

// The ServingRuntime was renamed (vllm → vllm-v2) and the InferenceService
// still names the old one: the pod that keeps serving decides the type, and
// the model says what to fix.
func TestRenamedRuntimeKeepsTypeAndExplains(t *testing.T) {
	m := byName(BuildModels(objects(t, `[{"kind":"InferenceService","metadata":{"name":"llama","namespace":"chat"},
		"spec":{"predictor":{"model":{"runtime":"vllm"}}},
		"status":{"modelStatus":{"transitionStatus":"InvalidSpec","lastFailureInfo":{"reason":"RuntimeNotRecognized","message":"Waiting for runtime to become available"}}}}]`),
		objects(t, runtimeFixtures), nil,
		objects(t, `[{"kind":"Pod","metadata":{"name":"llama-predictor-1","namespace":"chat","labels":{"serving.kserve.io/inferenceservice":"llama","component":"predictor"}},
			"spec":{"nodeName":"gpu-1","containers":[
				{"name":"kserve-container","image":"quay.io/modh/vllm:1","resources":{"limits":{"nvidia.com/gpu":"1"}}},
				{"name":"istio-proxy","image":"registry/proxy:1"}]},
			"status":{"phase":"Running","containerStatuses":[{"name":"kserve-container","ready":true},{"name":"istio-proxy","ready":true}]}}]`),
		rules))["llama"]

	if m.Type != model.TypeLLM || !m.ImagesFromPods || !reflect.DeepEqual(m.Images, []string{"quay.io/modh/vllm:1"}) {
		t.Fatalf("type = %q images = %v (from pods %v), want an LLM by the running pod's model server image", m.Type, m.Images, m.ImagesFromPods)
	}
	if m.Runtime != "vllm" || !m.RuntimeMissing || !reflect.DeepEqual(m.RuntimesAvailable, []string{"triton", "vllm-v2"}) {
		t.Fatalf("runtime = %q missing = %v available = %v", m.Runtime, m.RuntimeMissing, m.RuntimesAvailable)
	}
	if m.Failure != "RuntimeNotRecognized: Waiting for runtime to become available" {
		t.Fatalf("failure = %q", m.Failure)
	}
	// no resources on the InferenceService and no runtime: the pod's own
	if m.GPU != 1 {
		t.Fatalf("GPU = %d, want 1 from the pod", m.GPU)
	}
}

func TestRuntimeFromStatusWhenSpecNamesNone(t *testing.T) {
	models := byName(BuildModels(objects(t, `[
		{"kind":"InferenceService","metadata":{"name":"auto","namespace":"chat"},
			"spec":{"predictor":{"model":{"modelFormat":{"name":"vLLM"}}}},"status":{"servingRuntimeName":"vllm-v2"}},
		{"kind":"InferenceService","metadata":{"name":"cluster-auto","namespace":"chat"},
			"spec":{"predictor":{"model":{}}},"status":{"clusterServingRuntimeName":"kserve-huggingfaceserver"}},
		{"kind":"InferenceService","metadata":{"name":"cluster-named","namespace":"chat"},
			"spec":{"predictor":{"model":{"runtime":"kserve-triton"}}},"status":{"clusterServingRuntimeName":"kserve-triton"}},
		{"kind":"InferenceService","metadata":{"name":"recovered","namespace":"chat"},
			"spec":{"predictor":{"model":{"runtime":"triton"}}},
			"status":{"modelStatus":{"transitionStatus":"UpToDate","lastFailureInfo":{"reason":"ModelLoadFailed","message":"old"}}}}
	]`), objects(t, runtimeFixtures), nil, nil, rules))

	if m := models["auto"]; m.Runtime != "vllm-v2" || !m.RuntimeAuto || m.RuntimeMissing || m.RuntimeCluster || m.Type != model.TypeLLM {
		t.Fatalf("auto-selected runtime = %+v, want vllm-v2 from the status and an LLM", m)
	}
	if m := models["cluster-auto"]; m.Runtime != "kserve-huggingfaceserver" || !m.RuntimeAuto || !m.RuntimeCluster || m.RuntimeMissing {
		t.Fatalf("auto-selected cluster runtime = %+v", m)
	}
	if m := models["cluster-named"]; m.Runtime != "kserve-triton" || m.RuntimeAuto || !m.RuntimeCluster || m.RuntimeMissing {
		t.Fatalf("named cluster runtime = %+v, want a ClusterServingRuntime, not a missing one", m)
	}
	if m := models["recovered"]; m.Failure != "" || m.Type != model.TypeML || m.ImagesFromPods {
		t.Fatalf("recovered = %+v, want no failure and the type from the ServingRuntime", m)
	}
}

// spec.predictor.model.image overrides the runtime image, so the pod decides;
// transformer pods are listed but are neither replicas nor the image source.
func TestPodsDecideImageAndReplicas(t *testing.T) {
	pod := func(name, component, image, phase string, ready bool, created string) string {
		readyJSON, _ := json.Marshal(ready)
		return `{"kind":"Pod","metadata":{"name":"` + name + `","namespace":"chat","creationTimestamp":"` + created + `","labels":{"serving.kserve.io/inferenceservice":"m","component":"` + component + `"}},
			"spec":{"containers":[{"name":"kserve-container","image":"` + image + `"}]},
			"status":{"phase":"` + phase + `","containerStatuses":[{"name":"kserve-container","ready":` + string(readyJSON) + `}]}}`
	}
	m := byName(BuildModels(
		objects(t, `[{"kind":"InferenceService","metadata":{"name":"m","namespace":"chat"},"spec":{"predictor":{"model":{"runtime":"triton","image":"registry/vllm-custom:9"}}}}]`),
		objects(t, runtimeFixtures), nil,
		objects(t, "["+
			pod("m-predictor-old", "predictor", "registry/vllm-custom:8", "Running", true, "2026-12-01T08:00:00Z")+","+
			pod("m-predictor-new", "predictor", "registry/vllm-custom:9", "Running", true, "2026-12-09T08:00:00Z")+","+
			pod("m-predictor-pending", "predictor", "registry/vllm-custom:10", "Pending", false, "2026-12-10T08:00:00Z")+","+
			pod("m-transformer-1", "transformer", "registry/transformer:1", "Running", true, "2026-12-10T09:00:00Z")+"]"),
		rules))["m"]

	if m.Type != model.TypeLLM || !reflect.DeepEqual(m.Images, []string{"registry/vllm-custom:9"}) || m.RuntimeMissing {
		t.Fatalf("type = %q images = %v, want the newest running predictor pod's image", m.Type, m.Images)
	}
	if len(m.Pods) != 4 || ReadyReplicas(m.Pods) != 2 {
		t.Fatalf("pods = %d ready replicas = %d, want 4 listed and 2 ready predictor replicas", len(m.Pods), ReadyReplicas(m.Pods))
	}
	for _, p := range m.Pods {
		if want := map[bool]string{true: "transformer"}[p.Name == "m-transformer-1"]; p.Component != want {
			t.Fatalf("pod %s component = %q, want %q", p.Name, p.Component, want)
		}
	}
}

func TestLLMInferenceServicePods(t *testing.T) {
	pod := func(name, owner, component string) string {
		return `{"kind":"Pod","metadata":{"name":"` + name + `","namespace":"rag","labels":{"app.kubernetes.io/part-of":"llminferenceservice","app.kubernetes.io/name":"` + owner + `","app.kubernetes.io/component":"` + component + `"}},
			"spec":{"containers":[{"name":"main","image":"registry/vllm-cuda:3","resources":{"limits":{"nvidia.com/gpu":2}}}]},
			"status":{"phase":"Running","containerStatuses":[{"name":"main","ready":true}]}}`
	}
	m := byName(BuildModels(nil, nil,
		objects(t, `[{"kind":"LLMInferenceService","metadata":{"name":"granite","namespace":"rag"},"spec":{"model":{"uri":"hf://x"}}}]`),
		objects(t, "["+pod("granite-kserve-1", "granite", "llminferenceservice-workload")+","+
			pod("granite-kserve-2", "granite", "llminferenceservice-workload")+","+
			pod("granite-kserve-worker-1", "granite", "llminferenceservice-workload-worker")+","+
			pod("granite-epp-1", "granite", "llminferenceservice-router-scheduler")+","+
			pod("other-kserve-1", "other", "llminferenceservice-workload")+"]"),
		rules))["granite"]

	if len(m.Pods) != 4 || ReadyReplicas(m.Pods) != 2 {
		t.Fatalf("pods = %+v, want the service's 4 pods with 2 replicas", m.Pods)
	}
	components := map[string]string{}
	for _, p := range m.Pods {
		components[p.Name] = p.Component
	}
	if components["granite-kserve-worker-1"] != "workload-worker" || components["granite-epp-1"] != "router-scheduler" || components["granite-kserve-1"] != "" {
		t.Fatalf("components = %v", components)
	}
	// no spec.template: image and GPU come from the pod
	if m.GPU != 2 || !m.ImagesFromPods || !reflect.DeepEqual(m.Images, []string{"registry/vllm-cuda:3"}) {
		t.Fatalf("GPU = %d images = %v, want them from the workload pod", m.GPU, m.Images)
	}
}

func TestScalingHealthAndTargetKind(t *testing.T) {
	models := []model.Model{{Namespace: "chat", Name: "ok"}, {Namespace: "chat", Name: "broken"}, {Namespace: "chat", Name: "held"}, {Namespace: "rag", Name: "granite"}}
	cron := `"triggers":[{"type":"cron","metadata":{"timezone":"UTC","start":"0 7 * * *","end":"0 19 * * *","desiredReplicas":"4"}}]`
	AttachScaling(models, objects(t, `[
		{"kind":"ScaledObject","metadata":{"name":"ok","namespace":"chat"},"spec":{"scaleTargetRef":{"kind":"Deployment","name":"ok-predictor"},`+cron+`},
			"status":{"conditions":[{"type":"Ready","status":"True"},{"type":"Active","status":"True"},{"type":"Fallback","status":"False"},{"type":"Paused","status":"False"}]}},
		{"kind":"ScaledObject","metadata":{"name":"broken","namespace":"chat"},"spec":{"scaleTargetRef":{"name":"broken-predictor"},`+cron+`},
			"status":{"conditions":[{"type":"Ready","status":"False","reason":"ScaledObjectCheckFailed","message":"target not found"},{"type":"Fallback","status":"True","reason":"FallbackExists"}]}},
		{"kind":"ScaledObject","metadata":{"name":"held","namespace":"chat","annotations":{"autoscaling.keda.sh/paused-replicas":"2"}},"spec":{"scaleTargetRef":{"name":"held-predictor"},`+cron+`}},
		{"kind":"ScaledObject","metadata":{"name":"granite-kserve-keda","namespace":"rag","labels":{"app.kubernetes.io/part-of":"llminferenceservice","app.kubernetes.io/name":"granite"}},
			"spec":{"scaleTargetRef":{"apiVersion":"leaderworkerset.x-k8s.io/v1","kind":"LeaderWorkerSet","name":"granite-kserve-mn"},"triggers":[]}}
	]`), time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))

	if s := models[0].Scaling; s == nil || s.Ready == nil || !*s.Ready || s.Active == nil || !*s.Active || s.Fallback || s.Paused || s.TargetKind != "" || s.DesiredNow != 4 {
		t.Fatalf("healthy ScaledObject = %+v", s)
	}
	if s := models[1].Scaling; s == nil || s.Ready == nil || *s.Ready || !s.Fallback || s.Message != "ScaledObjectCheckFailed: target not found" {
		t.Fatalf("broken ScaledObject = %+v", s)
	}
	if s := models[2].Scaling; s == nil || !s.Paused || s.PausedReplicas == nil || *s.PausedReplicas != 2 || s.DesiredNow != 2 {
		t.Fatalf("paused ScaledObject = %+v, want paused and held at 2", s)
	}
	if s := models[3].Scaling; s == nil || s.TargetKind != "LeaderWorkerSet" || s.Target != "granite-kserve-mn" {
		t.Fatalf("LLMInferenceService ScaledObject = %+v, want matched by its labels with a LeaderWorkerSet target", s)
	}
}
