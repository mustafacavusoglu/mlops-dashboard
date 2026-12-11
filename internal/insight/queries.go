package insight

import (
	"fmt"
	"regexp"
	"strings"

	"monitor/internal/config"
)

// query is one fixed PromQL expression. Its name is the key the snapshot is
// built from and the name reported under "missing" when Thanos has no data.
type query struct{ name, expr string }

var notMetricChar = regexp.MustCompile(`[^a-zA-Z0-9_]`)

// ksmResource is a Kubernetes resource name as kube-state-metrics writes it in
// its "resource" label: nvidia.com/gpu becomes nvidia_com_gpu.
func ksmResource(name string) string { return notMetricChar.ReplaceAllString(name, "_") }

// Running pods only: a Pending or finished pod holds no GPU. The max makes the
// join safe when two kube-state-metrics report the same pod.
const runningPods = `* on (namespace, pod) group_left() max by (namespace, pod) (kube_pod_status_phase{phase="Running"} == 1)`

// workloadLabel adds a "workload" label to a vLLM series: the InferenceService
// (or LLMInferenceService) name, cut from the pod name KServe gives its pods
// ("<name>-predictor-<hash>-<hash>", "<name>-kserve-<hash>-<hash>"). A model is
// served under any name (--served-model-name), so model_name alone does not
// say which resource a series belongs to. A pod named otherwise gets no
// workload and is matched by model name in the UI.
func workloadLabel(expr string) string {
	return `label_replace(` + expr + `, "workload", "$1", "pod", "(.+)-(?:predictor|kserve)-[a-z0-9]+-[a-z0-9]+")`
}

// ByModel aggregates a vLLM expression per served model of each workload.
// The period report reads its LLM figures with it too, so its rows have the
// same names as here (see UsageKey).
func ByModel(aggregate, expr string) string {
	return aggregate + " by (namespace, workload, model_name) (" + workloadLabel(expr) + ")"
}

// p95 is the 95th percentile of a vLLM histogram over the last hour, per model.
func p95(histogram string) string {
	return "histogram_quantile(0.95, sum by (le, namespace, workload, model_name) (" + workloadLabel("rate("+histogram+"_bucket[1h])") + "))"
}

// instantQueries are read every minute. Only settings from the ConfigMap enter
// the text, as quoted label values.
func instantQueries(rules config.ServingRules) []query {
	gpu := fmt.Sprintf("{resource=%q}", ksmResource(rules.GPUResourceName))
	mig := fmt.Sprintf("{resource=~%q}", regexp.QuoteMeta(ksmResource(rules.MIGResourcePrefix))+".+")
	queries := []query{
		{"gpuCapacity", "sum(kube_node_status_allocatable" + gpu + ")"},
		{"gpuRequested", "sum by (namespace) (kube_pod_container_resource_requests" + gpu + runningPods + ")"},
		{"migCapacity", "sum by (resource) (kube_node_status_allocatable" + mig + ")"},
		{"migRequested", "sum by (resource) (kube_pod_container_resource_requests" + mig + runningPods + ")"},
		// the same by namespace too, for the per-profile list
		{"migRequestedNS", "sum by (namespace, resource) (kube_pod_container_resource_requests" + mig + runningPods + ")"},
		{"gpuUtilization", "avg(DCGM_FI_DEV_GPU_UTIL)"},
		{"gpuDevices", "count(DCGM_FI_DEV_GPU_UTIL)"},
		// "< bool" keeps a 0 when no GPU is idle, so "none idle" is not "no data"
		{"gpuIdle", "sum(avg_over_time(DCGM_FI_DEV_GPU_UTIL[1h]) < bool 5)"},
		// vLLM, per model (see ByModel): traffic, speed and how full the engine is
		{"requests24h", ByModel("sum", "increase(vllm:request_success_total[24h])")},
		{"requestRate", ByModel("sum", "rate(vllm:request_success_total[5m])")},
		{"tokens24h", ByModel("sum", "increase(vllm:generation_tokens_total[24h])") + " + " + ByModel("sum", "increase(vllm:prompt_tokens_total[24h])")},
		{"outputRate", ByModel("sum", "rate(vllm:generation_tokens_total[5m])")},
		{"running", ByModel("sum", "vllm:num_requests_running")},
		{"waiting", ByModel("sum", "vllm:num_requests_waiting")},
		{"latencyP95", p95("vllm:e2e_request_latency_seconds")},
		{"firstTokenP95", p95("vllm:time_to_first_token_seconds")},
		{"queueP95", p95("vllm:request_queue_time_seconds")},
		// the time between two output tokens; the metric was renamed in newer vLLM
		{"tokenGapP95", p95("vllm:inter_token_latency_seconds") + " or " + p95("vllm:time_per_output_token_seconds")},
		// share of the KV cache in use, 0-1; renamed from gpu_cache_usage_perc in newer vLLM
		{"kvCache", ByModel("max", "vllm:kv_cache_usage_perc") + " or " + ByModel("max", "vllm:gpu_cache_usage_perc")},
		{"prefixCacheHit", ByModel("sum", "rate(vllm:prefix_cache_hits_total[1h])") + " / " + ByModel("sum", "rate(vllm:prefix_cache_queries_total[1h])")},
		{"preemptions24h", ByModel("sum", "increase(vllm:num_preemptions_total[24h])")},
		// requests that ended in "abort" or "error" among all that ended
		{"failed24h", ByModel("sum", `increase(vllm:request_success_total{finished_reason=~"abort|error"}[24h])`)},
	}
	// batch jobs: the metric's model_name label holds the job's namespace
	selector := BatchSelector(rules.BatchMetricsNamespace)
	for _, f := range batchFields {
		queries = append(queries, query{f.name, f.aggregate + " by (model_name) (" + f.metric + selector + ")"})
	}
	return queries
}

// BatchSelector is the label selector of the batch metrics: with
// BATCH_METRICS_NAMESPACE set, only the series the platform's exporter
// publishes; anyone else could name another job.
func BatchSelector(namespace string) string {
	if namespace == "" {
		return ""
	}
	return fmt.Sprintf("{namespace=%q}", namespace)
}

// batchFields maps each batch metric to its field in BatchMetrics.
var batchFields = []struct {
	name, aggregate, metric string
	field                   func(*BatchMetrics) **float64
}{
	{"batchInputMaxId", "max", "mlops_batch_input_max_id", func(b *BatchMetrics) **float64 { return &b.InputMaxID }},
	{"batchCurrentOffset", "max", "mlops_batch_current_offset", func(b *BatchMetrics) **float64 { return &b.CurrentOffset }},
	{"batchCurrentProcessed", "max", "mlops_batch_current_processed", func(b *BatchMetrics) **float64 { return &b.CurrentProcessed }},
	{"batchTotalPredictedRows", "max", "mlops_batch_total_predicted_rows", func(b *BatchMetrics) **float64 { return &b.TotalPredictedRows }},
	{"batchCumulativePredictedRows", "max", "mlops_batch_cumulative_predicted_rows_total", func(b *BatchMetrics) **float64 { return &b.CumulativePredictedRows }},
	// 0 failed, 1 success. min: a second series saying "success" cannot hide a failure.
	{"batchStatus", "min", "mlops_batch_job_status", func(b *BatchMetrics) **float64 { return &b.Status }},
}

// trendQueries are read every five minutes over the last week at a one-hour
// step; each gives one series.
func trendQueries(rules config.ServingRules) []query {
	allocatable, requested := GPUTotals(rules.GPUResourceName)
	return []query{
		{"gpuCapacity", allocatable},
		{"gpuRequested", requested},
		{"gpuUtilization", "avg(avg_over_time(DCGM_FI_DEV_GPU_UTIL[1h]))"},
		{"requests", "sum(increase(vllm:request_success_total[1h]))"},
		{"tokens", "sum(increase(vllm:generation_tokens_total[1h])) + sum(increase(vllm:prompt_tokens_total[1h]))"},
	}
}

// GPUTotals are the cluster's whole GPUs (resourceName, e.g. nvidia.com/gpu):
// allocatable on the nodes, and requested by running pods. MIG slices are
// other resources and not counted. The period report reads them too.
func GPUTotals(resourceName string) (allocatable, requested string) {
	gpu := fmt.Sprintf("{resource=%q}", ksmResource(resourceName))
	return "sum(kube_node_status_allocatable" + gpu + ")", "sum(kube_pod_container_resource_requests" + gpu + runningPods + ")"
}

// availabilityQuery gives, per model Deployment, the share of the last week
// with at least one available replica; time with zero replicas asked for
// (scaled to zero on purpose) counts as available. Names come from cluster
// objects and are regex-quoted; the regexes may match extra pairs, which the
// caller drops.
func availabilityQuery(workloads []Workload) string {
	namespaces, deployments := make([]string, 0, len(workloads)), make([]string, 0, len(workloads))
	seenNS, seenDeploy := map[string]bool{}, map[string]bool{}
	for _, w := range workloads {
		if !seenNS[w.Namespace] {
			seenNS[w.Namespace] = true
			namespaces = append(namespaces, regexp.QuoteMeta(w.Namespace))
		}
		if !seenDeploy[w.Deployment] {
			seenDeploy[w.Deployment] = true
			deployments = append(deployments, regexp.QuoteMeta(w.Deployment))
		}
	}
	selector := fmt.Sprintf("{namespace=~%q,deployment=~%q}", strings.Join(namespaces, "|"), strings.Join(deployments, "|"))
	return "avg_over_time(clamp_max(" +
		"(max by (namespace, deployment) (kube_deployment_status_replicas_available" + selector + ") > bool 0) + " +
		"(max by (namespace, deployment) (kube_deployment_spec_replicas" + selector + ") == bool 0), 1)[7d:5m])"
}
