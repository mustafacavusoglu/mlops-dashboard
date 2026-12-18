package cluster

import (
	"regexp"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// JobEnvNames are the only container env entries of a CronWorkflow that are
// kept and read: where a batch job reads and writes, its experiment and its
// row limit. Every other entry is dropped before the object is cached: a
// literal there can be a password.
var JobEnvNames = map[string]bool{
	"INPUT_SERVER": true, "INPUT_DATABASE": true, "INPUT_SCHEMA": true, "INPUT_TABLE": true,
	"OUTPUT_SERVER": true, "OUTPUT_DATABASE": true, "OUTPUT_SCHEMA": true, "OUTPUT_TABLE": true,
	"EXPERIMENT_ID": true, "LIMIT": true,
}

// Trim drops what the dashboard never reads before an object enters the
// cache. That keeps memory flat on a large cluster and keeps data the
// dashboard has no use for (container environment values, command lines, a
// Workflow's templates and node tree) out of the process.
func Trim(obj any) (any, error) {
	object, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return obj, nil
	}
	object.SetManagedFields(nil)
	// of the annotations only those the views read; the rest (the last applied
	// configuration among them) can hold anything
	if annotations := object.GetAnnotations(); len(annotations) > 0 {
		kept := map[string]string{}
		for name, value := range annotations {
			if ReadAnnotations[name] {
				kept[name] = value
			}
		}
		object.SetAnnotations(kept)
	}
	switch object.GetKind() {
	case "CronWorkflow":
		// rebuilt from what is read; everything else, where a secret may be, is dropped
		spec, _ := object.Object["spec"].(map[string]any)
		object.Object["spec"] = trimCronSpec(spec)
		if status, _ := object.Object["status"].(map[string]any); status != nil {
			kept := map[string]any{}
			for _, field := range []string{"lastScheduledTime", "active"} {
				if value, found := status[field]; found {
					kept[field] = value
				}
			}
			object.Object["status"] = kept
		}
	case "Workflow":
		// a run is shown by its phase and times only
		status, _ := object.Object["status"].(map[string]any)
		kept := map[string]any{}
		for _, field := range []string{"phase", "startedAt", "finishedAt"} {
			if value, found := status[field]; found {
				kept[field] = value
			}
		}
		delete(object.Object, "spec")
		object.Object["status"] = kept
	case "Pod":
		spec, _ := object.Object["spec"].(map[string]any)
		for field := range spec {
			switch field {
			case "nodeName":
			case "containers", "initContainers":
				items, _ := spec[field].([]any)
				for i, item := range items {
					container, _ := item.(map[string]any)
					items[i] = map[string]any{"name": container["name"], "image": container["image"], "resources": container["resources"]}
				}
			default:
				delete(spec, field)
			}
		}
	}
	return obj, nil
}

// The forms a job env value may have to be kept and shown: a server is a
// host (with an SQL Server instance and a port), a database, schema or table
// a plain name, an experiment an id, a limit a number. Anything else (a
// connection string, a URL with a key in it, "Pass = x") is no name and may
// be a credential: it is kept and shown as empty. An allow-list, because a
// list of credential signs is never complete.
var (
	serverValue     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?(\\[A-Za-z0-9_$-]{1,64})?([,:][0-9]{1,5})?$`)
	nameValue       = regexp.MustCompile(`^[A-Za-zÇĞİÖŞÜçğıöşü0-9_$#. \[\]-]{1,128}$`)
	experimentValue = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	limitValue      = regexp.MustCompile(`^[0-9]{1,12}$`)
)

// JobEnvValueAllowed reports whether value has the form the JobEnvNames entry
// name may have (see serverValue and the rest).
func JobEnvValueAllowed(name, value string) bool {
	switch {
	case strings.HasSuffix(name, "_SERVER"):
		return serverValue.MatchString(value)
	case name == "EXPERIMENT_ID":
		return experimentValue.MatchString(value)
	case name == "LIMIT":
		return limitValue.MatchString(value)
	}
	return JobEnvNames[name] && nameValue.MatchString(value)
}

// trimCronSpec keeps of a CronWorkflow spec only what is read: the schedule,
// the entrypoint, and of every template its name, the images of its
// containers (for the registry check) and the JobEnvNames entries of the
// containers that run the job. Arguments, parameters, command lines, script
// sources, HTTP headers, resource manifests and podSpecPatch are dropped:
// any of them can hold a secret. Of podSpecPatch only PatchMarker is kept.
func trimCronSpec(spec map[string]any) map[string]any {
	kept := map[string]any{}
	for _, field := range []string{"schedule", "schedules", "timezone", "suspend"} {
		if value, found := spec[field]; found {
			kept[field] = value
		}
	}
	workflow, _ := spec["workflowSpec"].(map[string]any)
	if workflow == nil {
		return kept
	}
	out := map[string]any{}
	if entrypoint, isText := workflow["entrypoint"].(string); isText {
		out["entrypoint"] = entrypoint
	}
	if workflow["workflowTemplateRef"] != nil {
		out[RefMarker] = true
	}
	// what else runs besides the entrypoint: an exit handler and hooks
	keepSideCalls(workflow, out)
	// a patch here or on templateDefaults applies to every template the job runs
	patched := PatchMayChangeJobEnv(workflow["podSpecPatch"])
	if defaults, isMap := workflow["templateDefaults"].(map[string]any); isMap {
		trimmed := trimTemplate(defaults)
		patched = patched || trimmed[PatchMarker] == true
		delete(trimmed, PatchMarker)
		out["templateDefaults"] = trimmed
	}
	if list, isList := workflow["templates"].([]any); isList {
		templates := make([]any, 0, len(list))
		for _, item := range list {
			if template, isMap := item.(map[string]any); isMap {
				templates = append(templates, trimTemplate(template))
			}
		}
		out["templates"] = templates
	}
	if patched {
		out[PatchMarker] = true
	}
	kept["workflowSpec"] = out
	return kept
}

// trimTemplate keeps a template's name and containers, and of its steps and
// dag tasks what is needed to follow the entrypoint: the name of the template
// each one runs, its inline template (trimmed the same way) and RefMarker for
// a templateRef. A podSpecPatch of the template that may change the job's
// env leaves PatchMarker on it.
func trimTemplate(template map[string]any) map[string]any {
	kept := map[string]any{}
	if name, isText := template["name"].(string); isText {
		kept["name"] = name
	}
	if PatchMayChangeJobEnv(template["podSpecPatch"]) {
		kept[PatchMarker] = true
	}
	for _, field := range []string{"container", "script"} {
		if container, isMap := template[field].(map[string]any); isMap {
			kept[field] = trimContainer(container, true)
		}
	}
	if set, isMap := template["containerSet"].(map[string]any); isMap {
		list, _ := set["containers"].([]any)
		kept["containerSet"] = map[string]any{"containers": trimContainers(list, true)}
	}
	// these do not run the job: their image is checked, their env is not read
	for _, field := range []string{"initContainers", "sidecars"} {
		if list, isList := template[field].([]any); isList {
			kept[field] = trimContainers(list, false)
		}
	}
	inline := func(item any) []any {
		step, _ := item.(map[string]any)
		call := map[string]any{}
		keepSideCalls(step, call)
		if name, isText := step["template"].(string); isText {
			call["template"] = name
		}
		if body, isMap := step["inline"].(map[string]any); isMap {
			call["inline"] = trimTemplate(body)
		}
		if step["templateRef"] != nil {
			call[RefMarker] = true
		}
		if len(call) == 0 {
			return nil
		}
		return []any{call}
	}
	if groups, isList := template["steps"].([]any); isList {
		var steps []any
		for _, group := range groups {
			parallel, _ := group.([]any)
			var keptGroup []any
			for _, step := range parallel {
				keptGroup = append(keptGroup, inline(step)...)
			}
			if keptGroup != nil {
				steps = append(steps, keptGroup)
			}
		}
		if steps != nil {
			kept["steps"] = steps
		}
	}
	if dag, isMap := template["dag"].(map[string]any); isMap {
		tasks, _ := dag["tasks"].([]any)
		var keptTasks []any
		for _, task := range tasks {
			keptTasks = append(keptTasks, inline(task)...)
		}
		if keptTasks != nil {
			kept["dag"] = map[string]any{"tasks": keptTasks}
		}
	}
	return kept
}

// EnvMarker is set on a trimmed container whose env the cache cannot keep
// faithfully: an entry whose name is an Argo expression ("{{item}}") or not
// a plain variable name, or an env that is not a list of entries. Such an
// entry may become INPUT_TABLE at run time and override a literal one.
const EnvMarker = "envNamesUnclear"

var plainEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// EnvUnclear reports whether an env field is not a list of entries with
// plain names (see EnvMarker).
func EnvUnclear(env any) bool {
	if env == nil {
		return false
	}
	list, isList := env.([]any)
	if !isList {
		return true
	}
	for _, item := range list {
		entry, isMap := item.(map[string]any)
		name, isText := entry["name"].(string)
		if !isMap || !isText || !plainEnvName.MatchString(name) {
			return true
		}
	}
	return false
}

// keepSideCalls copies, from a workflowSpec, a step or a dag task, what runs
// besides it: onExit (a template name) and every hook, as the template it
// calls or RefMarker for a templateRef. Their expressions are not kept.
func keepSideCalls(from, to map[string]any) {
	if name, isText := from["onExit"].(string); isText {
		to["onExit"] = name
	}
	hooks, isMap := from["hooks"].(map[string]any)
	if !isMap {
		return
	}
	kept := map[string]any{}
	for name, item := range hooks {
		hook, _ := item.(map[string]any)
		call := map[string]any{}
		if template, isText := hook["template"].(string); isText {
			call["template"] = template
		}
		if hook["templateRef"] != nil {
			call[RefMarker] = true
		}
		kept[name] = call
	}
	to["hooks"] = kept
}

func trimContainers(list []any, withEnv bool) []any {
	kept := make([]any, 0, len(list))
	for _, item := range list {
		if container, isMap := item.(map[string]any); isMap {
			kept = append(kept, trimContainer(container, withEnv))
		}
	}
	return kept
}

// trimContainer keeps a container's image and, when withEnv, its JobEnvNames
// entries: a literal with its value, a valueFrom as an empty marker (it
// still overrides a literal of the same name before it).
func trimContainer(container map[string]any, withEnv bool) map[string]any {
	kept := map[string]any{}
	if image, isText := container["image"].(string); isText {
		kept["image"] = image
	}
	if withEnv && EnvUnclear(container["env"]) {
		kept[EnvMarker] = true
	}
	list, isList := container["env"].([]any)
	if !withEnv || !isList {
		return kept
	}
	env := []any{}
	for _, item := range list {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		if !JobEnvNames[name] {
			continue
		}
		if value, isText := entry["value"].(string); isText && entry["valueFrom"] == nil {
			if !JobEnvValueAllowed(name, value) {
				value = "" // still there, so it overrides an earlier value; shown as nothing
			}
			env = append(env, map[string]any{"name": name, "value": value})
		} else {
			env = append(env, map[string]any{"name": name, "valueFrom": map[string]any{}})
		}
	}
	kept["env"] = env
	return kept
}
