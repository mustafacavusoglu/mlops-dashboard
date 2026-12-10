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
		if _, err := Trim(object); err != nil {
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

// A CronWorkflow is rebuilt from what is read: the schedule, the entrypoint,
// the templates' names, the images of their containers and the job env
// entries of JobEnvNames. A secret can sit anywhere else in a spec; none of
// it may reach the cache.
func TestTrimKeepsOnlyWhatIsReadOfACronWorkflow(t *testing.T) {
	secretEnv := func(extra ...any) []any {
		return append([]any{map[string]any{"name": "DB_PASSWORD", "value": "SECRET-env"}}, extra...)
	}
	cron := &unstructured.Unstructured{Object: map[string]any{
		"kind": "CronWorkflow",
		"metadata": map[string]any{"name": "gece-isi", "namespace": "ornek-skor", "annotations": map[string]any{
			"kubectl.kubernetes.io/last-applied-configuration": `{"spec":"SECRET-applied"}`, "ornek.example/not": "SECRET-annotation"}},
		"spec": map[string]any{"schedule": "0 2 * * *", "schedules": []any{"0 2 * * *"}, "suspend": false, "timezone": "Europe/Istanbul",
			"concurrencyPolicy": "SECRET-policy-is-not-read",
			"workflowSpec": map[string]any{
				"entrypoint":          "main",
				"workflowTemplateRef": map[string]any{"name": "SECRET-wftref"},
				"onExit":              "cikis",
				"hooks":               map[string]any{"exit": map[string]any{"template": "cikis", "expression": "SECRET-expression", "arguments": map[string]any{"parameters": []any{map[string]any{"value": "SECRET-hook"}}}}},
				"arguments":           map[string]any{"parameters": []any{map[string]any{"name": "p", "value": "SECRET-parameter"}}},
				"podSpecPatch":        `{"containers":[{"name":"main","env":[{"name":"INPUT_TABLE","value":"SECRET-patch"}]}]}`,
				"volumes":             []any{map[string]any{"name": "SECRET-volume"}},
				"templateDefaults": map[string]any{"container": map[string]any{
					"image": "registry.example/mlops/app-ornek-skor:v1", "command": []any{"run", "--token=SECRET-defaults"}, "env": secretEnv(),
				}},
				"templates": []any{
					map[string]any{"name": "main", "steps": []any{[]any{
						map[string]any{"name": "calistir", "template": "run", "arguments": map[string]any{"parameters": []any{map[string]any{"name": "x", "value": "SECRET-step"}}}},
						map[string]any{"name": "satir-ici", "inline": map[string]any{"script": map[string]any{"image": "python:3", "source": "print('SECRET-inline')", "env": secretEnv()}}},
						map[string]any{"name": "disari", "templateRef": map[string]any{"name": "SECRET-tref", "template": "SECRET-ttemplate"}},
					}}},
					// inherits its image from templateDefaults: no image of its own
					map[string]any{"name": "run", "podSpecPatch": "{{workflow.parameters.SECRET-template-patch}}", "container": map[string]any{
						"command": []any{"sh", "-c", "run --password=SECRET-command"}, "args": []any{"SECRET-args"},
						"envFrom": []any{map[string]any{"secretRef": map[string]any{"name": "SECRET-ref"}}},
						"env": secretEnv(
							map[string]any{"name": "INPUT_TABLE", "value": "ORNEK_GIRDI"},
							map[string]any{"name": "INPUT_SERVER", "value": "postgres://ornek:SECRET-dsn@db.ic.example/analiz"},
							map[string]any{"name": "LIMIT", "valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": "SECRET-store", "key": "k"}}},
						),
					},
						"initContainers": []any{map[string]any{"image": "busybox:1", "env": secretEnv(map[string]any{"name": "INPUT_TABLE", "value": "SECRET-init-table"})}},
						"sidecars":       []any{map[string]any{"image": "busybox:1", "command": []any{"SECRET-sidecar"}}},
					},
					map[string]any{"name": "s", "script": map[string]any{"image": "python:3", "source": "print('SECRET-source')"}},
					map[string]any{"name": "h", "http": map[string]any{"url": "https://ornek.example/SECRET-url", "headers": []any{map[string]any{"name": "Authorization", "value": "SECRET-header"}}}},
					map[string]any{"name": "r", "resource": map[string]any{"action": "create", "manifest": "kind: Secret\ndata: SECRET-manifest"}},
					map[string]any{"name": "d", "dag": map[string]any{"tasks": []any{map[string]any{"name": "t", "arguments": map[string]any{"parameters": []any{map[string]any{"value": "SECRET-task"}}}}}}},
				},
			}},
		"status": map[string]any{"lastScheduledTime": "2026-12-01T02:00:00Z", "active": []any{}, "conditions": []any{map[string]any{"message": "SECRET-status"}}},
	}}
	if _, err := Trim(cron); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(cron.Object)
	if strings.Contains(string(data), "SECRET") || strings.Contains(string(data), "DB_PASSWORD") {
		t.Errorf("the CronWorkflow keeps data nobody reads: %s", data)
	}
	want := `{"schedule":"0 2 * * *","schedules":["0 2 * * *"],"suspend":false,"timezone":"Europe/Istanbul","workflowSpec":{` +
		`"entrypoint":"main","hooks":{"exit":{"template":"cikis"}},"onExit":"cikis","podSpecPatchMayChangeJobEnv":true,"refersOutside":true,` +
		`"templateDefaults":{"container":{"env":[],"image":"registry.example/mlops/app-ornek-skor:v1"}},` +
		`"templates":[{"name":"main","steps":[[{"template":"run"},{"inline":{"script":{"env":[],"image":"python:3"}}},{"refersOutside":true}]]},` +
		`{"container":{"env":[{"name":"INPUT_TABLE","value":"ORNEK_GIRDI"},{"name":"INPUT_SERVER","value":""},{"name":"LIMIT","valueFrom":{}}]},"initContainers":[{"image":"busybox:1"}],"name":"run","podSpecPatchMayChangeJobEnv":true,"sidecars":[{"image":"busybox:1"}]},` +
		`{"name":"s","script":{"image":"python:3"}},{"name":"h"},{"name":"r"},{"name":"d"}]}}`
	if spec, _ := json.Marshal(cron.Object["spec"]); string(spec) != want {
		t.Fatalf("spec =\n%s\nwant\n%s", spec, want)
	}
	if last, _, _ := unstructured.NestedString(cron.Object, "status", "lastScheduledTime"); last == "" || cron.GetName() != "gece-isi" {
		t.Fatalf("lost what the views read: %v", cron.Object)
	}
	// a patch that touches no table leaves no marker
	harmless := &unstructured.Unstructured{Object: map[string]any{"kind": "CronWorkflow", "spec": map[string]any{"workflowSpec": map[string]any{"podSpecPatch": `{"priorityClassName": "low"}`}}}}
	_, _ = Trim(harmless)
	if spec, _ := json.Marshal(harmless.Object["spec"]); string(spec) != `{"workflowSpec":{}}` {
		t.Fatalf("harmless patch: %s", spec)
	}
}

// Of the annotations only those the views read are cached, for every kind:
// the last applied configuration and any other annotation can hold anything.
func TestTrimKeepsOnlyTheAnnotationsThatAreRead(t *testing.T) {
	for kind, keep := range map[string]string{"Workflow": "workflows.argoproj.io/scheduled-time", "ScaledObject": "autoscaling.keda.sh/paused-replicas", "InferenceService": "", "Pod": ""} {
		annotations := map[string]any{"kubectl.kubernetes.io/last-applied-configuration": "SECRET-applied", "ornek.example/not": "SECRET-note"}
		if keep != "" {
			annotations[keep] = "2"
		}
		object := &unstructured.Unstructured{Object: map[string]any{"kind": kind, "metadata": map[string]any{"name": "x", "annotations": annotations}}}
		if _, err := Trim(object); err != nil {
			t.Fatal(err)
		}
		got := object.GetAnnotations()
		if data, _ := json.Marshal(object.Object); strings.Contains(string(data), "SECRET") || (keep != "" && got[keep] != "2") {
			t.Errorf("%s: %s", kind, data)
		}
	}
}

// A container whose env has a name made at run time keeps a marker in the
// cache: the name may become INPUT_TABLE and override a literal one.
func TestTrimMarksEnvNamesMadeAtRunTime(t *testing.T) {
	for name, env := range map[string]any{
		"templated name": []any{map[string]any{"name": "INPUT_TABLE", "value": "YEM"}, map[string]any{"name": "{{item}}", "value": "SECRET-x"}},
		"not a name":     []any{map[string]any{"name": "A-B", "value": "SECRET-x"}},
		"not a list":     "SECRET-x",
		"not entries":    []any{"SECRET-x"},
	} {
		cron := &unstructured.Unstructured{Object: map[string]any{"kind": "CronWorkflow", "spec": map[string]any{"workflowSpec": map[string]any{
			"templates": []any{map[string]any{"name": "run", "container": map[string]any{"env": env}}}}}}}
		_, _ = Trim(cron)
		data, _ := json.Marshal(cron.Object)
		if !strings.Contains(string(data), `"envNamesUnclear":true`) || strings.Contains(string(data), "SECRET") {
			t.Errorf("%s: %s", name, data)
		}
	}
	plain := &unstructured.Unstructured{Object: map[string]any{"kind": "CronWorkflow", "spec": map[string]any{"workflowSpec": map[string]any{
		"templates": []any{map[string]any{"name": "run", "container": map[string]any{"env": []any{map[string]any{"name": "DB_PASSWORD", "value": "SECRET-x"}}}}}}}}}
	_, _ = Trim(plain)
	if data, _ := json.Marshal(plain.Object); strings.Contains(string(data), "envNamesUnclear") || strings.Contains(string(data), "SECRET") {
		t.Errorf("plain names: %s", data)
	}
}
