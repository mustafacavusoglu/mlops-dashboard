// Package serving classifies KServe deployments into LLM and ML models.
//
// An LLMInferenceService is always an LLM. An InferenceService is classified
// by the image it runs: a configured LLM keyword (e.g. vllm) makes it an LLM,
// a configured ML keyword (e.g. triton) an ML model, anything else a Custom
// Serve model. The image is read from a running replica pod when there is one
// (the truth, also when the InferenceService overrides the runtime image or
// names a runtime that is gone), else from the ServingRuntime.
package serving

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/display"
	"monitor/internal/model"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Labels KServe puts on the pods (and ScaledObjects) of a model.
const (
	inferenceServiceLabel = "serving.kserve.io/inferenceservice"
	componentLabel        = "component" // predictor, transformer, explainer
	partOfLabel           = "app.kubernetes.io/part-of"
	appNameLabel          = "app.kubernetes.io/name"
	appComponentLabel     = "app.kubernetes.io/component"
	llmPartOf             = "llminferenceservice"
	llmWorkload           = "llminferenceservice-workload"
	// mainContainer is the model server container of an InferenceService pod.
	mainContainer = "kserve-container"
)

// BuildModels joins every InferenceService and LLMInferenceService with its
// ServingRuntime and pods. A nil pods gives models with an empty pod list.
func BuildModels(inferenceServices, servingRuntimes, llmInferenceServices, pods []*unstructured.Unstructured, rules config.ServingRules) []model.Model {
	runtimes := make(map[string]*unstructured.Unstructured, len(servingRuntimes))
	runtimeNames := make(map[string][]string) // by namespace
	for _, runtime := range servingRuntimes {
		runtimes[cluster.Key(runtime.GetNamespace(), runtime.GetName())] = runtime
		runtimeNames[runtime.GetNamespace()] = append(runtimeNames[runtime.GetNamespace()], runtime.GetName())
	}
	isvcPods, llmPods := make(map[string][]*unstructured.Unstructured), make(map[string][]*unstructured.Unstructured)
	for _, pod := range pods {
		labels := pod.GetLabels()
		if owner := labels[inferenceServiceLabel]; owner != "" {
			key := cluster.Key(pod.GetNamespace(), owner)
			isvcPods[key] = append(isvcPods[key], pod)
		} else if owner := labels[appNameLabel]; owner != "" && labels[partOfLabel] == llmPartOf {
			key := cluster.Key(pod.GetNamespace(), owner)
			llmPods[key] = append(llmPods[key], pod)
		}
	}

	models := make([]model.Model, 0, len(inferenceServices)+len(llmInferenceServices))
	for _, isvc := range inferenceServices {
		names := runtimeNames[isvc.GetNamespace()]
		sort.Strings(names)
		models = append(models, inferenceServiceModel(isvc, runtimes, names, isvcPods[cluster.Key(isvc.GetNamespace(), isvc.GetName())], rules))
	}
	for _, llmisvc := range llmInferenceServices {
		models = append(models, llmInferenceServiceModel(llmisvc, llmPods[cluster.Key(llmisvc.GetNamespace(), llmisvc.GetName())], rules))
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].Namespace == models[j].Namespace {
			return models[i].Name < models[j].Name
		}
		return models[i].Namespace < models[j].Namespace
	})
	return models
}

// podComponent names what a model pod is when it is not a replica of the
// model: an InferenceService's transformer or explainer, an
// LLMInferenceService's worker, prefill or scheduler pod. A replica gives "".
func podComponent(labels map[string]string) string {
	if labels[partOfLabel] == llmPartOf {
		// ponytail: a multi-node replica is one leader plus its workers; only the
		// leader counts, so GPUs the workers hold are not in the model's total.
		switch component := labels[appComponentLabel]; component {
		case llmWorkload, llmWorkload + "-leader":
			return ""
		default:
			return strings.TrimPrefix(component, llmPartOf+"-")
		}
	}
	if component := labels[componentLabel]; component != "predictor" {
		return component
	}
	return ""
}

func podViews(pods []*unstructured.Unstructured) []model.Pod {
	views := make([]model.Pod, 0, len(pods))
	for _, pod := range pods {
		view := cluster.PodView(pod)
		view.Component = podComponent(pod.GetLabels())
		view.Revision = podRevision(pod.GetLabels())
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Name < views[j].Name })
	return views
}

// ReadyReplicas counts the replica pods that run with every container ready.
func ReadyReplicas(pods []model.Pod) int64 {
	var n int64
	for _, pod := range pods {
		if pod.Component == "" && pod.Phase == "Running" && pod.Containers > 0 && pod.Ready == pod.Containers {
			n++
		}
	}
	return n
}

// servingPod picks the replica pod that shows what the model runs now: a
// Running one before any other, the newest of those.
func servingPod(pods []*unstructured.Unstructured) *unstructured.Unstructured {
	running := func(pod *unstructured.Unstructured) bool {
		phase, _, _ := unstructured.NestedString(pod.Object, "status", "phase")
		return phase == "Running"
	}
	var best *unstructured.Unstructured
	for _, pod := range pods {
		if podComponent(pod.GetLabels()) != "" || pod.GetDeletionTimestamp() != nil {
			continue
		}
		if best == nil || (running(pod) && !running(best)) ||
			(running(pod) == running(best) && pod.GetCreationTimestamp().After(best.GetCreationTimestamp().Time)) {
			best = pod
		}
	}
	return best
}

// podImages is the model server image of a pod, or every container image
// when no container has the KServe model server name.
func podImages(pod *unstructured.Unstructured) []string {
	if pod == nil {
		return nil
	}
	for _, container := range containers(pod.Object, "spec", "containers") {
		if name, _, _ := unstructured.NestedString(container, "name"); name == mainContainer {
			if image, _, _ := unstructured.NestedString(container, "image"); image != "" {
				return []string{image}
			}
		}
	}
	return containerImages(pod.Object, "spec", "containers")
}

// inferenceServiceModel joins an InferenceService with its ServingRuntime and
// pods. The runtime is the one the spec names, else the one KServe selected
// and recorded in the status.
func inferenceServiceModel(isvc *unstructured.Unstructured, runtimes map[string]*unstructured.Unstructured, runtimeNames []string, pods []*unstructured.Unstructured, rules config.ServingRules) model.Model {
	specRuntime, _, _ := unstructured.NestedString(isvc.Object, "spec", "predictor", "model", "runtime")
	clusterRuntime, _, _ := unstructured.NestedString(isvc.Object, "status", "clusterServingRuntimeName")
	name := specRuntime
	if name == "" {
		name, _, _ = unstructured.NestedString(isvc.Object, "status", "servingRuntimeName")
	}
	if name == "" {
		name = clusterRuntime
	}
	// A namespace ServingRuntime wins over a ClusterServingRuntime of the same name, as in KServe.
	runtime := runtimes[cluster.Key(isvc.GetNamespace(), name)]
	pod := servingPod(pods)

	images := podImages(pod)
	fromPods := len(images) > 0
	if !fromPods && runtime != nil {
		images = containerImages(runtime.Object, "spec", "containers")
	}
	m := baseModel(isvc, classify(images, rules))
	m.Pods = podViews(pods)
	m.Images, m.ImagesFromPods = images, fromPods
	m.Runtime = name
	m.RuntimeAuto = specRuntime == "" && name != ""
	m.RuntimeCluster = runtime == nil && name != "" && name == clusterRuntime
	if specRuntime != "" && runtime == nil && !m.RuntimeCluster {
		m.RuntimeMissing, m.RuntimesAvailable = true, runtimeNames
	}
	m.Failure = modelFailure(isvc.Object)
	if m.Rollout = serverlessRollout(isvc, m); m.Rollout == nil {
		m.Rollout = rawRollout(pods, time.Now())
	}
	m.ModelFormat, _, _ = unstructured.NestedString(isvc.Object, "spec", "predictor", "model", "modelFormat", "name")
	m.ModelFormat = shownOrEmpty(m.ModelFormat, maxModelFormat)
	storageURI, _, _ := unstructured.NestedString(isvc.Object, "spec", "predictor", "model", "storageUri")
	m.StorageURI = publicURI(storageURI)
	m.MinReplicas = cluster.NestedInt(isvc.Object, "spec", "predictor", "minReplicas")
	m.MaxReplicas = cluster.NestedInt(isvc.Object, "spec", "predictor", "maxReplicas")
	// GPU/MIG: the InferenceService's own resources, else the runtime's, else the running pod's.
	addAccelerators(&m, isvc.Object, rules, "spec", "predictor", "model", "resources")
	if runtime != nil {
		addContainerAccelerators(&m, runtime.Object, rules)
	}
	if pod != nil {
		addContainerAccelerators(&m, pod.Object, rules)
	}
	return m
}

// modelFailure is KServe's last failure while the model is not applied or
// loaded (status.modelStatus); a failure the model recovered from is left out.
func modelFailure(object map[string]any) string {
	transition, _, _ := unstructured.NestedString(object, "status", "modelStatus", "transitionStatus")
	if transition != "InvalidSpec" && transition != "BlockedByFailedLoad" {
		return ""
	}
	reason, _, _ := unstructured.NestedString(object, "status", "modelStatus", "lastFailureInfo", "reason")
	message, _, _ := unstructured.NestedString(object, "status", "modelStatus", "lastFailureInfo", "message")
	if reason != "" && message != "" {
		return reason + ": " + message
	}
	return reason + message
}

func llmInferenceServiceModel(llmisvc *unstructured.Unstructured, pods []*unstructured.Unstructured, rules config.ServingRules) model.Model {
	m := baseModel(llmisvc, model.TypeLLM)
	m.Pods = podViews(pods)
	m.Rollout = rawRollout(pods, time.Now())
	pod := servingPod(pods)
	if m.Images = podImages(pod); len(m.Images) > 0 {
		m.ImagesFromPods = true
	} else {
		m.Images = containerImages(llmisvc.Object, "spec", "template", "containers")
	}
	m.ModelFormat, _, _ = unstructured.NestedString(llmisvc.Object, "spec", "model", "name")
	m.ModelFormat = shownOrEmpty(m.ModelFormat, maxModelFormat)
	storageURI, _, _ := unstructured.NestedString(llmisvc.Object, "spec", "model", "uri")
	m.StorageURI = publicURI(storageURI)
	m.MinReplicas = cluster.NestedInt(llmisvc.Object, "spec", "replicas")
	m.MaxReplicas = m.MinReplicas
	addContainerAccelerators(&m, llmisvc.Object, rules, "spec", "template")
	if pod != nil {
		addContainerAccelerators(&m, pod.Object, rules)
	}
	return m
}

func baseModel(object *unstructured.Unstructured, modelType string) model.Model {
	m := model.Model{
		Namespace: object.GetNamespace(),
		Name:      object.GetName(),
		Kind:      object.GetKind(),
		Type:      modelType,
		CreatedAt: cluster.CreationTime(object),
		State:     model.ModelUnknown,
	}
	m.URL, _, _ = unstructured.NestedString(object.Object, "status", "url")
	conditions, _, _ := unstructured.NestedFieldNoCopy(object.Object, "status", "conditions")
	items, _ := conditions.([]any)
	for _, item := range items {
		condition, ok := item.(map[string]any)
		if !ok || condition["type"] != "Ready" {
			continue
		}
		switch condition["status"] {
		case "True":
			m.State = model.ModelReady
		case "False":
			m.State = model.ModelNotReady
		}
		m.Reason, _, _ = unstructured.NestedString(condition, "reason")
		m.Message, _, _ = unstructured.NestedString(condition, "message")
		m.StateSince = cluster.NestedTime(condition, "lastTransitionTime")
	}
	return m
}

// classify checks LLM keywords first so a runtime image matching both is an
// LLM; a runtime matching neither (or not found) is Custom Serve.
func classify(images []string, rules config.ServingRules) string {
	switch {
	case matchesAny(images, rules.LLMImageKeywords):
		return model.TypeLLM
	case matchesAny(images, rules.MLImageKeywords):
		return model.TypeML
	default:
		return model.TypeCustomServe
	}
}

func matchesAny(images, keywords []string) bool {
	for _, image := range images {
		image = strings.ToLower(image)
		for _, keyword := range keywords {
			if strings.Contains(image, strings.ToLower(keyword)) {
				return true
			}
		}
	}
	return false
}

// containers reads the container list at path as maps.
func containers(object map[string]any, path ...string) []map[string]any {
	raw, _, _ := unstructured.NestedFieldNoCopy(object, path...)
	items, _ := raw.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if container, ok := item.(map[string]any); ok {
			out = append(out, container)
		}
	}
	return out
}

func containerImages(object map[string]any, path ...string) []string {
	items := containers(object, path...)
	images := make([]string, 0, len(items))
	for _, container := range items {
		if image, _, _ := unstructured.NestedString(container, "image"); image != "" {
			images = append(images, image)
		}
	}
	return images
}

// addContainerAccelerators adds the GPU/MIG of the containers under
// <path>.containers (path defaults to "spec") to a model that has none yet.
func addContainerAccelerators(m *model.Model, object map[string]any, rules config.ServingRules, path ...string) {
	if m.GPU != 0 || len(m.MIG) != 0 {
		return
	}
	if len(path) == 0 {
		path = []string{"spec"}
	}
	for _, container := range containers(object, append(append([]string{}, path...), "containers")...) {
		addAccelerators(m, container, rules, "resources")
	}
}

// maxModelFormat bounds the model format shown (the namespace owner's text).
const maxModelFormat = 64

// shownOrEmpty passes on text an owner wrote only when it can be shown as it
// is (display.Showable); anything else becomes "".
func shownOrEmpty(value string, max int) string {
	if !display.Showable(value, max) {
		return ""
	}
	return value
}

// addAccelerators adds the full-GPU and MIG-slice counts of a resources block
// to m. MIG resources (e.g. nvidia.com/mig-1g.5gb) are keyed by profile.
func addAccelerators(m *model.Model, object map[string]any, rules config.ServingRules, resourcesPath ...string) {
	for name, count := range resourceCounts(object, resourcesPath) {
		switch {
		case name == rules.GPUResourceName:
			m.GPU += count
		// a resource name is the namespace owner's text: only a MIG profile name is a key
		case strings.HasPrefix(name, rules.MIGResourcePrefix) && config.ValidMIGProfile(strings.TrimPrefix(name, rules.MIGResourcePrefix)):
			if m.MIG == nil {
				m.MIG = make(map[string]int64)
			}
			m.MIG[strings.TrimPrefix(name, rules.MIGResourcePrefix)] += count
		}
	}
}

// resourceCounts reads every resource quantity of a resources block; a limit
// overrides the request of the same resource.
func resourceCounts(object map[string]any, resourcesPath []string) map[string]int64 {
	counts := make(map[string]int64)
	for _, kind := range []string{"requests", "limits"} {
		raw, _, _ := unstructured.NestedFieldNoCopy(object, append(append([]string{}, resourcesPath...), kind)...)
		quantities, _ := raw.(map[string]any)
		for name, value := range quantities {
			if quantity, err := resource.ParseQuantity(fmt.Sprint(value)); err == nil {
				counts[name] = quantity.Value()
			}
		}
	}
	return counts
}

// publicURI is a storage URI without its user:password, query and fragment:
// those can carry credentials or a signed URL, and only the location is shown.
func publicURI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.Host == "" && strings.Contains(raw, "@") {
		return "" // "name:password@host/path" parses as scheme and opaque text: not a storage URI
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}
