package batch

import (
	"strings"

	"monitor/internal/cluster"
	"monitor/internal/display"
	"monitor/internal/model"
)

// jobEnv reads the job's tables from the CronWorkflow spec: the literal env
// values of the container that runs the job. The spec is followed from its
// entrypoint through the templates its steps and dag tasks call; only
// containers of templates reached that way are read (container, script,
// containerSet), so a leftover template is neither shown nor in the way.
// Init containers and sidecars do not run the job.
//
// Tables are shown only where the spec leaves no doubt which values the job
// gets. It is unclear (view.TablesUnclear, nothing shown) when:
//   - the entrypoint is missing or does not resolve, two templates share a
//     name, or a call names no template of the spec;
//   - a reference leaves the spec (templateRef, workflowTemplateRef): what
//     runs there is not in this object;
//   - more than one reached container names an INPUT_ or OUTPUT_ variable;
//   - what runs beside the entrypoint (onExit and hooks, of the workflow or
//     of a step or task) leaves the spec or reaches a container that names
//     one: the job may run from there. An exit handler without such env (a
//     mail sender) changes nothing;
//   - templateDefaults names one, or a podSpecPatch that applies may change
//     the env (cluster.PatchMayChangeJobEnv).
//
// A table that may not be the job's is worse than none.
func jobEnv(spec any, view *model.CronWorkflow) {
	workflowSpec := asMap(asMap(spec)["workflowSpec"])
	if workflowSpec == nil {
		return
	}
	unclear := workflowSpec[cluster.RefMarker] == true || workflowSpec["workflowTemplateRef"] != nil ||
		workflowSpec[cluster.PatchMarker] == true || cluster.PatchMayChangeJobEnv(workflowSpec["podSpecPatch"])
	byName := map[string]map[string]any{}
	templates, _ := workflowSpec["templates"].([]any)
	for _, item := range templates {
		if name, isText := asMap(item)["name"].(string); isText {
			if byName[name] != nil {
				unclear = true // which of the two runs is not for this program to guess
			}
			byName[name] = asMap(item)
		}
	}
	var side []map[string]any // onExit and hooks met on the way, run beside the job
	sideCalls := func(from map[string]any) {
		if name, isText := from["onExit"].(string); isText {
			side = append(side, map[string]any{"template": name})
		}
		for _, hook := range asMap(from["hooks"]) {
			side = append(side, asMap(hook))
		}
	}
	var walk func(template map[string]any, visited map[string]bool, into *[][]any)
	call := func(c map[string]any, visited map[string]bool, into *[][]any) {
		switch name, isText := c["template"].(string); {
		case c[cluster.RefMarker] == true || c["templateRef"] != nil:
			unclear = true
		case c["inline"] != nil:
			walk(asMap(c["inline"]), visited, into)
		case !isText:
			unclear = true
		case !visited[name]: // a template called twice, or in a cycle, is read once
			visited[name] = true
			walk(byName[name], visited, into)
		}
	}
	walk = func(template map[string]any, visited map[string]bool, into *[][]any) {
		if template == nil {
			unclear = true // a call to a template that is not there
			return
		}
		if template[cluster.PatchMarker] == true || cluster.PatchMayChangeJobEnv(template["podSpecPatch"]) {
			unclear = true
		}
		set, _ := asMap(template["containerSet"])["containers"].([]any)
		for _, container := range append([]any{template["container"], template["script"]}, set...) {
			// an env name made at run time may become a table's
			if asMap(container)[cluster.EnvMarker] == true || cluster.EnvUnclear(asMap(container)["env"]) {
				unclear = true
			}
			if env, _ := asMap(container)["env"].([]any); namesATable(env) {
				*into = append(*into, env)
			}
		}
		var calls []any
		groups, _ := template["steps"].([]any)
		for _, group := range groups {
			steps, _ := group.([]any)
			calls = append(calls, steps...)
		}
		tasks, _ := asMap(template["dag"])["tasks"].([]any)
		for _, c := range append(calls, tasks...) {
			sideCalls(asMap(c))
			call(asMap(c), visited, into)
		}
	}

	var named [][]any // env lists on the entrypoint's path that name a table
	entrypoint, _ := workflowSpec["entrypoint"].(string)
	walk(byName[entrypoint], map[string]bool{entrypoint: true}, &named)
	// what runs beside it: its own path, followed the same way, must name no table
	sideCalls(workflowSpec)
	var beside [][]any
	sideVisited := map[string]bool{}
	for i := 0; i < len(side); i++ { // side grows while it is walked
		call(side[i], sideVisited, &beside)
	}
	if template := asMap(workflowSpec["templateDefaults"]); template != nil {
		unclear = unclear || cluster.PatchMayChangeJobEnv(template["podSpecPatch"])
		set, _ := asMap(template["containerSet"])["containers"].([]any)
		for _, container := range append([]any{template["container"], template["script"]}, set...) {
			if env, _ := asMap(container)["env"].([]any); namesATable(env) || asMap(container)[cluster.EnvMarker] == true || cluster.EnvUnclear(asMap(container)["env"]) {
				unclear = true
			}
		}
	}
	if unclear || len(beside) > 0 || len(named) > 1 {
		view.TablesUnclear = true
		return
	}
	if len(named) == 1 {
		env := literals(named[0])
		view.Input, view.Output = table(env, "INPUT_"), table(env, "OUTPUT_")
		view.ExperimentID, view.Limit = env["EXPERIMENT_ID"], env["LIMIT"]
	}
}

// namesATable reports whether an env list has an INPUT_ or OUTPUT_ variable
// of JobEnvNames, with a value or a valueFrom.
func namesATable(env []any) bool {
	for _, item := range env {
		name, _ := asMap(item)["name"].(string)
		if cluster.JobEnvNames[name] && (strings.HasPrefix(name, "INPUT_") || strings.HasPrefix(name, "OUTPUT_")) {
			return true
		}
	}
	return false
}

// literals returns the env entries of cluster.JobEnvNames that have a literal value
// that can be shown as it is. A valueFrom is not a value; neither is an Argo
// expression ("{{inputs.parameters.table}}"), which the job only gets
// replaced at run time; a value that does not have the form of its field
// (cluster.JobEnvValueAllowed: it may be a credential), or that is not
// showable, is left out.
func literals(list any) map[string]string {
	items, _ := list.([]any)
	out := map[string]string{}
	for _, item := range items {
		entry := asMap(item)
		name, _ := entry["name"].(string)
		if !cluster.JobEnvNames[name] {
			continue
		}
		// of a name written twice the container gets the last: that one decides
		delete(out, name)
		value, isText := entry["value"].(string)
		if isText && entry["valueFrom"] == nil && value != "" && !strings.Contains(value, "{{") && cluster.JobEnvValueAllowed(name, value) && display.Showable(value, display.MaxName) {
			out[name] = value
		}
	}
	return out
}

func table(env map[string]string, prefix string) *model.TableRef {
	ref := model.TableRef{Server: env[prefix+"SERVER"], Database: env[prefix+"DATABASE"], Schema: env[prefix+"SCHEMA"], Table: env[prefix+"TABLE"]}
	if ref == (model.TableRef{}) {
		return nil
	}
	return &ref
}

func asMap(value any) map[string]any {
	m, _ := value.(map[string]any)
	return m
}
