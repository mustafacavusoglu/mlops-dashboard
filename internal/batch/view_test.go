package batch

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/model"
	"monitor/internal/testutil"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestBuildViewsMapsLatestWorkflowPodsAndSchedule(t *testing.T) {
	now := time.Date(2026, 9, 27, 11, 15, 0, 0, time.UTC)

	views := BuildViews(
		testutil.LoadObjects(t, "testdata/cronworkflows.json"),
		testutil.LoadObjects(t, "testdata/workflows.json"),
		testutil.LoadObjects(t, "testdata/pods.json"),
		now,
	)
	if len(views) != 1 {
		t.Fatalf("workflow rows = %d, want 1", len(views))
	}
	view := views[0]
	if view.Namespace != "payments-batch" || view.Name != "payout-batch" || !view.Active {
		t.Fatalf("cron workflow identity/state = %s/%s active=%v", view.Namespace, view.Name, view.Active)
	}
	if view.LastRun == nil || view.LastRun.Name != "payout-latest" || view.LastRun.Phase != "Running" {
		t.Fatalf("last run = %#v, want payout-latest Running", view.LastRun)
	}
	if len(view.History) != 2 || view.History[0].Name != "payout-latest" || view.History[1].Phase != "Failed" {
		t.Fatalf("history = %#v, want newest-first latest then failed older run", view.History)
	}
	if view.LastRun.ScheduledAt == nil || !view.LastRun.ScheduledAt.Equal(time.Date(2026, 9, 27, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("scheduled time = %v", view.LastRun.ScheduledAt)
	}
	if len(view.LastRun.Pods) != 1 || view.LastRun.Pods[0].Name != "payout-step" || view.LastRun.Pods[0].Phase != "Running" {
		t.Fatalf("related pods = %#v, want only running payout-step", view.LastRun.Pods)
	}
	if view.NextScheduledAt == nil || !view.NextScheduledAt.Equal(time.Date(2026, 9, 27, 11, 30, 0, 0, time.UTC)) {
		t.Fatalf("next run = %v, want 2026-09-27T11:30:00Z", view.NextScheduledAt)
	}
	images := make([]string, 0, len(view.Images))
	for _, image := range view.Images {
		images = append(images, image.Reference)
		if image.ImageID != "v3" || image.Status != "unknown" {
			t.Fatalf("unresolved fixture image = %#v, want image ID v3 with unknown status", image)
		}
	}
	// every image field: the job's container, an init container, an inline step
	wantImages := []string{"registry.example.test/payments-batch/cleanup:v3", "registry.example.test/payments-batch/init:v3", "registry.example.test/payments-batch/payout:v3"}
	if !reflect.DeepEqual(images, wantImages) {
		t.Fatalf("images = %v, want %v", images, wantImages)
	}
	if view.Input == nil || view.Input.Table != "ORNEK_GIRDI" || view.Output.Table != "ORNEK_CIKTI" || view.Limit != "50000" || view.TablesUnclear {
		t.Fatalf("tables = %+v %+v limit %q", view.Input, view.Output, view.Limit)
	}
}

func TestProjectImagesReadsEveryImageFieldWithTheNamespace(t *testing.T) {
	spec := map[string]any{"workflowSpec": map[string]any{
		"arguments": map[string]any{"parameters": []any{
			map[string]any{"name": "image", "value": "nexus.example.com:5000/mlops/app-metin-analiz:not-an-image-field"},
		}},
		"templates": []any{
			map[string]any{"name": "run", "container": map[string]any{"image": "nexus.example.com:5000/mlops/app-metin-analiz:a1b2c3d"}},
			map[string]any{"name": "set", "containerSet": map[string]any{"containers": []any{
				map[string]any{"name": "a", "image": "nexus.example.com/mlops/app-metin-analiz@sha256:" + strings.Repeat("ab", 32)},
			}}},
			map[string]any{"name": "untagged", "script": map[string]any{"image": "nexus.example.com:5000/mlops/app-metin-analiz"}},
			map[string]any{"name": "tool", "container": map[string]any{"image": "busybox:1.36"}},
		},
	}}
	var got []string
	for _, image := range projectImages(spec, "metin-analiz") {
		got = append(got, image.ImageID)
	}
	// Parameter values are not image fields; an untagged image has no ID; busybox lacks the namespace.
	if want := []string{"sha256:" + strings.Repeat("ab", 32), "a1b2c3d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("image IDs = %v, want %v", got, want)
	}
}

// Security review F-14: only a tag or digest becomes part of a registry URL.
func TestProjectImagesIgnoresIDsThatAreNotTagsOrDigests(t *testing.T) {
	spec := map[string]any{"templates": []any{
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje:.."}},
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje:a b"}},
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje:v1.2-rc_3"}},
		map[string]any{"container": map[string]any{"image": "registry/mlops/app-proje@sha256:" + strings.Repeat("a", 64)}},
	}}
	images := projectImages(spec, "proje")
	if len(images) != 2 || images[0].ImageID != "v1.2-rc_3" || !strings.HasPrefix(images[1].ImageID, "sha256:") {
		t.Fatalf("images = %+v", images)
	}
}

// The image id a project's values.yaml declares is checked in the registry as well.
// registryStub knows one image id, "v1"; every other id is missing, and "bozuk" fails.
type registryStub struct{ asked []string }

func (r *registryStub) ManifestURL(namespace, imageID string) string {
	return "https://nexus.example/" + namespace + "/" + imageID
}

func (r *registryStub) Lookup(_ context.Context, urls []string) map[string]model.ImageResult {
	r.asked = urls
	results := map[string]model.ImageResult{}
	for _, url := range urls {
		switch {
		case strings.HasSuffix(url, "/v1"):
			results[url] = model.ImageResult{Status: model.ImageExist}
		case strings.HasSuffix(url, "/bozuk"):
			results[url] = model.ImageResult{Status: model.ImageError, Error: "HTTP 400"}
		default:
			results[url] = model.ImageResult{Status: model.ImageMissing}
		}
	}
	return results
}

func TestDeclaredImageIsCheckedApartFromTheJobsOwn(t *testing.T) {
	hostile := []string{"..", "", "a:b", "a/b", "a?b", "x%2F..%2F..", "sha256:kisa", strings.Repeat("x", 129)}
	deploys := []model.BatchDeploy{{ImageID: "v1"}, {ImageID: "v2"}, {ImageID: "bozuk"}, {ImageID: "sha256:" + strings.Repeat("ab", 32)}}
	for _, id := range hostile {
		deploys = append(deploys, model.BatchDeploy{ImageID: id})
	}
	views := []model.CronWorkflow{{
		Namespace: "proje", Name: "is",
		Images: []model.ImageResult{{Reference: "registry/mlops/app-proje:v1", ImageID: "v1", Status: model.ImageUnknown}},
	}}
	projects := []model.Project{{Namespace: "proje", Environments: []model.ProjectEnvironment{
		{Name: "UAT", Own: true, Deploys: deploys},
		{Name: "PROD", Deploys: []model.BatchDeploy{{ImageID: "baska-ortam"}}},
	}}}
	registry := &registryStub{}
	health := ResolveImages(context.Background(), views, projects, registry)

	// what the file declares never becomes one of the job's images, whatever the registry says of it
	if images := views[0].Images; len(images) != 1 || images[0].Status != model.ImageExist {
		t.Fatalf("images = %+v", images)
	}
	got := projects[0].Environments[0].Deploys
	if got[0].Image.Status != model.ImageExist || got[1].Image.Status != model.ImageMissing || got[2].Image.Status != model.ImageError || got[3].Image == nil {
		t.Fatalf("declared = %+v %+v %+v %+v", got[0].Image, got[1].Image, got[2].Image, got[3].Image)
	}
	// a declared id the registry cannot answer for does not mark the registry as failing for everyone
	if health.State != model.StateReady || health.Error != "" {
		t.Fatalf("health = %+v", health)
	}
	// an id that is not a tag or a digest is never asked about, nor one of another environment
	for i, id := range hostile {
		if got[4+i].Image != nil {
			t.Errorf("%q was checked: %+v", id, got[4+i].Image)
		}
	}
	if projects[0].Environments[1].Deploys[0].Image != nil || len(registry.asked) != 5 {
		t.Fatalf("asked = %q", registry.asked)
	}
}

// The tables of a job are the literal env values of the container that runs
// it; nothing else of the spec is read as one, and a value that cannot be
// shown as it is, is not shown.
func TestJobTablesComeFromTheContainerEnv(t *testing.T) {
	env := func(pairs ...string) []any {
		var list []any
		for i := 0; i+1 < len(pairs); i += 2 {
			list = append(list, map[string]any{"name": pairs[i], "value": pairs[i+1]})
		}
		return list
	}
	spec := map[string]any{"workflowSpec": map[string]any{"entrypoint": "main", "templates": []any{
		map[string]any{"name": "main", "steps": []any{[]any{map[string]any{"template": "prep"}}, []any{map[string]any{"template": "run"}}}},
		map[string]any{"name": "prep", "initContainers": []any{map[string]any{"env": env("INPUT_TABLE", "INIT_TABLOSU")}},
			"container": map[string]any{"env": env("OTHER", "x")}},
		map[string]any{"name": "run", "container": map[string]any{"env": append(env(
			"INPUT_SERVER", "sqlprod01.ic.example", "INPUT_DATABASE", "OrnekAnaliz", "INPUT_SCHEMA", "dbo", "INPUT_TABLE", "ORNEK_GIRDI",
			"OUTPUT_SERVER", "sqldw02.ic.example", "OUTPUT_TABLE", "{{inputs.parameters.tablo}}",
			"OUTPUT_DATABASE", "bir\nsatir", "OUTPUT_SCHEMA", "gizli\u202eadi",
			"EXPERIMENT_ID", "12ab", "LIMIT", "50000", "DB_PASSWORD", "parola"),
			map[string]any{"name": "OUTPUT_DATABASE", "value": "ornek_skor_stg"},
			map[string]any{"name": "LIMIT", "valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": "s", "key": "k"}}},
		)}},
	}}}
	var view model.CronWorkflow
	jobEnv(spec, &view)
	if view.Input == nil || *view.Input != (model.TableRef{Server: "sqlprod01.ic.example", Database: "OrnekAnaliz", Schema: "dbo", Table: "ORNEK_GIRDI"}) {
		t.Fatalf("input = %+v", view.Input)
	}
	// an Argo expression and a value with a hidden character are left out; of a name written twice the last counts
	if view.Output == nil || *view.Output != (model.TableRef{Server: "sqldw02.ic.example", Database: "ornek_skor_stg"}) {
		t.Fatalf("output = %+v", view.Output)
	}
	// a valueFrom is no value, and it overrides the literal before it
	if view.ExperimentID != "12ab" || view.Limit != "" {
		t.Fatalf("experiment %q limit %q", view.ExperimentID, view.Limit)
	}

	// containerSet containers count; a spec without such env shows nothing
	set := map[string]any{"workflowSpec": map[string]any{"entrypoint": "set", "templates": []any{map[string]any{"name": "set", "containerSet": map[string]any{"containers": []any{
		map[string]any{"env": env("OUTPUT_TABLE", "SET_CIKTI")}}}}}}}
	view = model.CronWorkflow{}
	jobEnv(set, &view)
	if view.Output == nil || view.Output.Table != "SET_CIKTI" || view.Input != nil {
		t.Fatalf("containerSet: %+v %+v", view.Input, view.Output)
	}
	view = model.CronWorkflow{}
	jobEnv(map[string]any{"workflowSpec": "not a mapping"}, &view)
	if view.Input != nil || view.Output != nil || view.TablesUnclear {
		t.Fatalf("no env: %+v", view)
	}
}

// Tables are shown only where the spec leaves no doubt which ones the job
// gets: the spec is followed from its entrypoint, and only what it reaches is
// read. Where there is doubt, nothing is shown and the job says so.
func TestTablesAreShownOnlyWhenTheSpecIsUnambiguous(t *testing.T) {
	withEnv := func(name, value string) map[string]any {
		return map[string]any{"env": []any{map[string]any{"name": name, "value": value}}}
	}
	job := map[string]any{"name": "run", "container": map[string]any{
		"image": "registry.example/mlops/app-ornek-skor:v1",
		"env":   []any{map[string]any{"name": "INPUT_TABLE", "value": "GERCEK"}, map[string]any{"name": "EXPERIMENT_ID", "value": "deney-1"}},
	}}
	decoy := map[string]any{"name": "yem", "script": withEnv("INPUT_TABLE", "SAHTE")}
	steps := func(names ...string) map[string]any {
		var group []any
		for _, name := range names {
			group = append(group, map[string]any{"template": name})
		}
		return map[string]any{"name": "main", "steps": []any{group}}
	}
	run := func(spec map[string]any, templates ...any) model.CronWorkflow {
		workflowSpec := map[string]any{"entrypoint": "main", "templates": templates}
		for key, value := range spec {
			workflowSpec[key] = value
		}
		var view model.CronWorkflow
		jobEnv(map[string]any{"workflowSpec": workflowSpec}, &view)
		return view
	}
	for name, view := range map[string]model.CronWorkflow{
		"steps calling the job":                      run(nil, steps("run"), job),
		"a leftover template beside the reached one": run(nil, steps("run"), job, decoy),
		"a dag chain": run(nil, map[string]any{"name": "main", "dag": map[string]any{"tasks": []any{map[string]any{"name": "a", "template": "ara"}}}},
			map[string]any{"name": "ara", "steps": []any{[]any{map[string]any{"template": "run"}}}}, job, decoy),
		"a cycle":                 run(nil, steps("run", "main"), job),
		"a harmless podSpecPatch": run(map[string]any{"podSpecPatch": `{"priorityClassName": "low"}`}, steps("run"), job),
		"a mail exit handler without job env": run(map[string]any{"onExit": "posta", "hooks": map[string]any{"exit": map[string]any{"template": "posta"}}}, steps("run"), job,
			map[string]any{"name": "posta", "container": map[string]any{"image": "registry.example/posta:1", "env": []any{map[string]any{"name": "MAIL_TO", "value": "ekip"}}}}),
		"a leftover template with a podSpecPatch": run(nil, steps("run"), job, map[string]any{"name": "eski", "podSpecPatch": `{"containers":[{"name":"main","env":[{"name":"INPUT_TABLE","value":"SAHTE"}]}]}`}),
		"a patch without container env":           run(map[string]any{"podSpecPatch": "priorityClassName: low\nnodeSelector: {gpu: \"yes\"}\ntolerations: [{key: gpu, operator: Exists}]\ncontainers: [{name: main, resources: {limits: {cpu: \"2\"}}}]"}, steps("run"), job),
	} {
		if view.Input == nil || view.Input.Table != "GERCEK" || view.ExperimentID != "deney-1" || view.TablesUnclear {
			t.Errorf("%s: %+v", name, view)
		}
	}
	for name, view := range map[string]model.CronWorkflow{
		"a templateRef entrypoint step beside a decoy": run(nil, map[string]any{"name": "main", "steps": []any{[]any{map[string]any{"templateRef": map[string]any{"name": "paylasilan", "template": "run"}}}}}, decoy),
		"a workflowTemplateRef beside a decoy":         run(map[string]any{"workflowTemplateRef": map[string]any{"name": "paylasilan"}}, steps("yem"), decoy),
		"the marker the cache leaves for a ref":        run(nil, map[string]any{"name": "main", "steps": []any{[]any{map[string]any{cluster.RefMarker: true}}}}, job),
		"a missing entrypoint":                         run(map[string]any{"entrypoint": ""}, job),
		"an entrypoint that does not resolve":          run(map[string]any{"entrypoint": "yok"}, job),
		"a call to a missing template":                 run(nil, steps("run", "yok"), job),
		"two reached containers with env":              run(nil, steps("run", "yem"), job, decoy),
		"a reached inline step with env": run(nil, map[string]any{"name": "main", "steps": []any{[]any{map[string]any{"template": "run"},
			map[string]any{"inline": map[string]any{"container": withEnv("OUTPUT_SERVER", "SAHTE")}}}}}, job),
		"a reached valueFrom":             run(nil, steps("run", "b"), job, map[string]any{"name": "b", "container": map[string]any{"env": []any{map[string]any{"name": "INPUT_TABLE", "valueFrom": map[string]any{}}}}}),
		"templateDefaults with env":       run(map[string]any{"templateDefaults": map[string]any{"container": withEnv("INPUT_SERVER", "SAHTE")}}, steps("run"), job),
		"podSpecPatch naming a table":     run(map[string]any{"podSpecPatch": `{"containers":[{"name":"main","env":[{"name":"INPUT_TABLE","value":"SAHTE"}]}]}`}, steps("run"), job),
		"podSpecPatch with an expression": run(map[string]any{"podSpecPatch": `{{workflow.parameters.patch}}`}, steps("run"), job),
		"podSpecPatch on the job's template": run(nil, steps("run"), map[string]any{"name": "run", "podSpecPatch": `{"containers":[{"name":"main","envFrom":[{"configMapRef":{"name":"x"}}]}]}`,
			"container": job["container"]}),
		"a JSON patch at the workflow level":     run(map[string]any{"podSpecPatch": `{"containers":[{"name":"main","env":[{"name":"INPUT_TABLE","value":"SAHTE"}]}]}`}, steps("run"), job),
		"a YAML patch with an escaped name":      run(map[string]any{"podSpecPatch": "containers:\n- name: main\n  env:\n  - name: \"\\x49NPUT_TABLE\"\n    value: SAHTE\n"}, steps("run"), job),
		"a patch on init containers":             run(map[string]any{"podSpecPatch": `{"initContainers":[{"name":"i","env":[]}]}`}, steps("run"), job),
		"a patch that does not decode":           run(map[string]any{"podSpecPatch": "containers: [\n"}, steps("run"), job),
		"a patch on templateDefaults":            run(map[string]any{"templateDefaults": map[string]any{"podSpecPatch": `{"containers":[{"name":"main","env":[]}]}`}}, steps("run"), job),
		"an exit hook running the job":           run(map[string]any{"hooks": map[string]any{"exit": map[string]any{"template": "gercek"}}}, steps("yem"), decoy, map[string]any{"name": "gercek", "container": withEnv("INPUT_TABLE", "GERCEK")}),
		"an onExit running the job":              run(map[string]any{"onExit": "gercek"}, steps("run"), job, map[string]any{"name": "gercek", "container": withEnv("OUTPUT_TABLE", "GERCEK")}),
		"a named workflow hook with templateRef": run(map[string]any{"hooks": map[string]any{"basladi": map[string]any{"templateRef": map[string]any{"name": "paylasilan", "template": "x"}}}}, steps("run"), job),
		"a step hook with templateRef": run(nil, map[string]any{"name": "main", "steps": []any{[]any{map[string]any{"template": "run",
			"hooks": map[string]any{"running": map[string]any{"templateRef": map[string]any{"name": "paylasilan", "template": "x"}}}}}}}, job),
		"a task onExit running a table container": run(nil, map[string]any{"name": "main", "dag": map[string]any{"tasks": []any{map[string]any{"name": "a", "template": "run", "onExit": "yem"}}}}, job, decoy),
		"a templated env name beside a literal": run(nil, steps("run"), map[string]any{"name": "run", "container": map[string]any{"env": []any{
			map[string]any{"name": "INPUT_TABLE", "value": "YEM"}, map[string]any{"name": "{{workflow.parameters.n}}", "value": "GERCEK"}}}}),
		"an {{item}} env name": run(nil, steps("run"), map[string]any{"name": "run", "container": map[string]any{"env": []any{
			map[string]any{"name": "INPUT_TABLE", "value": "YEM"}, map[string]any{"name": "{{item}}", "value": "GERCEK"}}}}),
		"env that is not a list":               run(nil, steps("run"), map[string]any{"name": "run", "container": map[string]any{"env": "INPUT_TABLE=GERCEK"}}),
		"a templated name in templateDefaults": run(map[string]any{"templateDefaults": map[string]any{"container": map[string]any{"env": []any{map[string]any{"name": "{{item}}", "value": "x"}}}}}, steps("run"), job),
		"a patch with $patch: replace":         run(map[string]any{"podSpecPatch": "containers:\n- name: main\n  $patch: replace\n"}, steps("run"), job),
		"a patch with $retainKeys":             run(map[string]any{"podSpecPatch": `{"$retainKeys":["containers"]}`}, steps("run"), job),
		"a patch with an Env key":              run(map[string]any{"podSpecPatch": `{"Containers":[{"name":"main","Env":[{"name":"x","value":"y"}]}]}`}, steps("run"), job),
		"the marker the cache leaves for env": run(nil, steps("run"), map[string]any{"name": "run", "container": map[string]any{cluster.EnvMarker: true,
			"env": []any{map[string]any{"name": "INPUT_TABLE", "value": "YEM"}}}}),
		"two templates with one name":             run(nil, steps("run"), job, map[string]any{"name": "run", "container": withEnv("INPUT_TABLE", "SAHTE")}),
		"the marker the cache leaves for a patch": run(map[string]any{cluster.PatchMarker: true}, steps("run"), job),
	} {
		if !view.TablesUnclear || view.Input != nil || view.Output != nil || view.ExperimentID != "" || view.Limit != "" {
			t.Errorf("%s: %+v", name, view)
		}
	}
}

// Each job env value must have the form of its field: a host for a server, a
// plain name for a database, schema or table, an id, a number. Anything else
// (a connection string, a URL with a key, "Pass = x") may be a credential:
// it is neither shown nor kept in the cache.
func TestJobEnvValuesMustHaveTheFormOfTheirField(t *testing.T) {
	read := func(name, value string) (string, string) {
		spec := map[string]any{"workflowSpec": map[string]any{"entrypoint": "run", "templates": []any{map[string]any{"name": "run", "container": map[string]any{
			"env": []any{map[string]any{"name": name, "value": value}, map[string]any{"name": "OUTPUT_TABLE", "value": "ORNEK"}}}}}}}
		var view model.CronWorkflow
		jobEnv(spec, &view)
		cron := &unstructured.Unstructured{Object: map[string]any{"kind": "CronWorkflow", "spec": spec}}
		_, _ = cluster.Trim(cron)
		data, _ := json.Marshal(cron.Object)
		shown := map[string]string{"INPUT_SERVER": "", "INPUT_DATABASE": "", "INPUT_TABLE": "", "EXPERIMENT_ID": view.ExperimentID, "LIMIT": view.Limit}
		if view.Input != nil {
			shown["INPUT_SERVER"], shown["INPUT_DATABASE"], shown["INPUT_TABLE"] = view.Input.Server, view.Input.Database, view.Input.Table
		}
		return shown[name], string(data)
	}
	for name, values := range map[string][]string{
		"INPUT_SERVER": {
			"DefaultEndpointsProtocol=https;AccountName=ornek;AccountKey=bm90LWEta2V5;EndpointSuffix=core.windows.net",
			"https://ornek.blob.core.windows.net/kap?sv=2024-01-01&sig=bm90LWEtc2ln",
			"Endpoint=sb://ornek.servicebus.example/;SharedAccessKeyName=x;SharedAccessKey=bm90",
			"postgres://ornek:parola@db.ic.example/analiz", "Server=sqlprod01.ic.example;Password=gizli", "Pass = hunter2",
		},
		"INPUT_TABLE":    {"Pass = hunter2", "x;apikey=abc", "a=b"},
		"INPUT_DATABASE": {"apikey=abc"},
		"EXPERIMENT_ID":  {"exp 1", "token=abc"},
		"LIMIT":          {"50k", "1234567890123"},
	} {
		for _, value := range values {
			if got, cached := read(name, value); got != "" || strings.Contains(cached, value) {
				t.Errorf("%s %q: shown %q, cache %s", name, value, got, cached)
			}
		}
	}
	for name, value := range map[string]string{
		"INPUT_SERVER":   `SQLPROD01\ANALIZ,1433`,
		"INPUT_DATABASE": "Müşteri Şube",
		"INPUT_TABLE":    "İL_ÇIĞ_ğüışöç",
		"EXPERIMENT_ID":  "deney-7x9",
		"LIMIT":          "50000",
	} {
		if got, _ := read(name, value); got != value {
			t.Errorf("%s %q became %q", name, value, got)
		}
	}
	if got, _ := read("INPUT_SERVER", "sqldw02.ic.example:1433"); got != "sqldw02.ic.example:1433" {
		t.Errorf("host with a port: %q", got)
	}
}

// What the cluster cache keeps of a CronWorkflow is enough for the view: the
// same row comes out of the trimmed object as out of the whole one.
func TestTheTrimmedCronWorkflowGivesTheSameRow(t *testing.T) {
	now := time.Date(2026, 9, 27, 11, 15, 0, 0, time.UTC)
	whole := testutil.LoadObjects(t, "testdata/cronworkflows.json")
	trimmed := testutil.LoadObjects(t, "testdata/cronworkflows.json")
	for _, object := range trimmed {
		object.Object["spec"].(map[string]any)["workflowSpec"].(map[string]any)["podSpecPatch"] = `{"priorityClassName": "low"}`
		if _, err := cluster.Trim(object); err != nil {
			t.Fatal(err)
		}
	}
	want, got := BuildViews(whole, nil, nil, now), BuildViews(trimmed, nil, nil, now)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("trimmed row = %+v\nwant %+v", got, want)
	}
}

// A CronWorkflow's owner can write any number of schedules; every open page
// would parse and draw them all. Only the first 20 are read, and the row says so.
func TestSchedulesAreBounded(t *testing.T) {
	many := make([]any, 5000)
	for i := range many {
		many[i] = "0 1 * * *"
	}
	cron := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "cok", "namespace": "ornek-skor"},
		"spec":     map[string]any{"schedules": many, "timezone": "UTC"},
	}}
	views := BuildViews([]*unstructured.Unstructured{cron}, nil, nil, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))
	if got := views[0]; len(got.Schedules) != maxSchedules || got.ScheduleError != "only the first 20 schedules are read" || got.NextScheduledAt == nil {
		t.Fatalf("schedules %d, error %q, next %v", len(got.Schedules), got.ScheduleError, got.NextScheduledAt)
	}
}

// Thousands of Workflows may carry a job's label: only the newest 50 are read.
func TestRunHistoryIsBounded(t *testing.T) {
	cron := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "gunluk", "namespace": "ornek-skor"},
		"spec":     map[string]any{"schedule": "0 1 * * *"},
	}}
	var workflows []*unstructured.Unstructured
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 3000 {
		workflows = append(workflows, &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{
			"name": fmt.Sprintf("gunluk-%d", i), "namespace": "ornek-skor",
			"labels":      map[string]any{"workflows.argoproj.io/cron-workflow": "gunluk"},
			"annotations": map[string]any{"workflows.argoproj.io/scheduled-time": start.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)},
		}}})
	}
	view := BuildViews([]*unstructured.Unstructured{cron}, workflows, nil, start)[0]
	if len(view.History) != maxHistory || view.History[0].Name != "gunluk-2999" || view.LastRun.Name != "gunluk-2999" {
		t.Fatalf("history %d, newest %q", len(view.History), view.History[0].Name)
	}
}

// A schedule and a timezone are the owner's text and reach every viewer: one
// that cannot be shown as it is, is not passed on, and the row says why.
func TestScheduleTextThatCannotBeShownIsNotPassedOn(t *testing.T) {
	hostile := "\u202e" + strings.Repeat("x", 5000)
	for name, spec := range map[string]map[string]any{
		"schedule": {"schedules": []any{"0 1 * * *", hostile}},
		"timezone": {"schedule": "0 1 * * *", "timezone": hostile},
	} {
		cron := &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"name": "x", "namespace": "ornek-skor"}, "spec": spec}}
		view := BuildViews([]*unstructured.Unstructured{cron}, nil, nil, time.Now())[0]
		data, _ := json.Marshal(view)
		if strings.Contains(string(data), "xxxxx") || strings.Contains(string(data), "\u202e") || !strings.Contains(view.ScheduleError, name+" cannot be shown") || view.NextScheduledAt != nil {
			t.Errorf("%s: %s", name, data)
		}
	}
}
