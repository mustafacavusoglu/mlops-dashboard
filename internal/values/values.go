// Package values reads, from each project's own repository, the values.yaml
// its chart is deployed with: the project's team, name and description, and
// its batchDeploys entries (image, experiment, schedule, tables). It reads
// the file on the branch of this cluster's environment and on the branches
// of the other environments, so the dashboard shows where each project is
// deployed and with what.
//
// The file is written by the project's team, so it is read as something a
// stranger wrote: never expanded (see yamlsafe), and shown only where what is
// written and what the chart reads are the same. Only the fields named here
// are kept; everything else in it (users, e-mail addresses) is dropped while
// parsing.
package values

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor/internal/display"
	"monitor/internal/model"
	"monitor/internal/yamlsafe"

	"sigs.k8s.io/yaml"
)

const (
	maxFile        = 256 << 10      // bytes of a values.yaml that is read
	maxNodes       = 20000          // YAML values in it
	maxDeploys     = 200            // batchDeploys of one file; a file with more is refused
	maxDescription = 500            // bytes of project.description that are shown
	maxErrors      = 5              // readings named in the health message
	maxStale       = 24 * time.Hour // a file that cannot be read keeps what was read last for this long
)

// File is what one values.yaml says.
type File struct {
	Team, Name, Description string
	Deploys                 []model.BatchDeploy
}

// The values of one batchDeploys entry that are read, in a fixed order.
const (
	fImageID = iota
	fExperimentID
	fRunID
	fLimit
	fEnabled
	fEnabledIsBool // "bool" when enabled is a YAML boolean, not text that reads like one
	fCron
	fInput               // server, database, schema, table
	fOutput = fInput + 4 // the same four
	fields  = fOutput + 4
)

var (
	entryKeys   = map[int]string{fImageID: "imageId", fExperimentID: "experimentId", fRunID: "runId", fLimit: "limit", fEnabled: "enabled", fCron: "cronExpression"}
	tableKeys   = map[int]string{fInput: "inputDB", fOutput: "outputDB"}
	tableFields = [4]string{"server", "database", "schema", "table"}
	projectKeys = [3]string{"team", "name", "description"}
)

// notShown never equals a value of the file: it stands for something the
// chart may print in more than one way.
const notShown = "\x00"

// shown is a value as a chart template prints it. A number that is not whole
// prints one way in a template and another through toJson (1e-05, 0.00001),
// so it is no name until it is written in quotes. A large whole number prints
// as Helm prints it (1.2345678e+07), which is not how it is written: such a
// file is refused until the number is written in quotes, as it should be.
func shown(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return fmt.Sprint(v)
	case float64:
		if v != math.Trunc(v) {
			return notShown
		}
		return fmt.Sprint(v)
	}
	return ""
}

// reading is a file's values in a fixed order: the project's own, then those
// of every batchDeploys entry.
type reading struct {
	project [3]string
	entries [][fields]string
}

// The shapes the chart expects. Something of another shape is not skipped:
// a template walks a mapping the way it walks a list, so batchDeploys written
// as a mapping still gives jobs, and would show as "no tables" here.
func mapping(n *yamlsafe.Node, what string) (map[string]*yamlsafe.Node, error) {
	entries, err := yamlsafe.Map(n)
	if err == nil && entries == nil && n != nil && n.Tag != "!!null" {
		err = fmt.Errorf("%s is not a mapping", what)
	}
	return entries, err
}

// written returns the values as they stand in the file.
func written(data []byte) (reading, error) {
	var out reading
	root, err := yamlsafe.Parse(data, maxFile, maxNodes)
	if err != nil {
		return out, err
	}
	top, err := mapping(root, "the file")
	if err != nil {
		return out, err
	}
	project, err := mapping(top["project"], "project")
	if err != nil {
		return out, err
	}
	for i, key := range projectKeys {
		// a list or a mapping here is left out, not refused: these are not table names
		out.project[i], _ = yamlsafe.Text(project[key])
	}
	entries, isList := yamlsafe.List(project["batchDeploys"])
	if list := project["batchDeploys"]; !isList && list != nil && list.Tag != "!!null" {
		return out, errors.New("batchDeploys is not a list")
	}
	out.entries = make([][fields]string, len(entries))
	for i, entry := range entries {
		deploy, err := mapping(entry, "a batchDeploys entry")
		if err != nil {
			return out, err
		}
		if deploy == nil {
			return out, errors.New("a batchDeploys entry is empty")
		}
		// a list or a mapping where a value belongs prints as something in a template, and would show as nothing here
		text := func(n *yamlsafe.Node) (string, error) {
			value, ok := yamlsafe.Text(n)
			if !ok && n != nil && n.Tag != "!!null" {
				return "", errors.New("a value in batchDeploys is a list or a mapping")
			}
			return value, nil
		}
		for at, key := range entryKeys {
			if out.entries[i][at], err = text(deploy[key]); err != nil {
				return out, err
			}
		}
		if enabled := deploy["enabled"]; enabled != nil && enabled.Tag == "!!bool" {
			// True and TRUE are booleans too, and the chart prints them as true
			out.entries[i][fEnabled], out.entries[i][fEnabledIsBool] = strings.ToLower(enabled.Value), "bool"
		}
		for at, key := range tableKeys {
			table, err := mapping(deploy[key], key)
			if err != nil {
				return out, err
			}
			for j, field := range tableFields {
				if out.entries[i][at+j], err = text(table[field]); err != nil {
					return out, err
				}
			}
		}
	}
	return out, nil
}

// chartReading returns the same values as the chart gets them. Helm reads a
// values file with sigs.k8s.io/yaml, a YAML 1.1 reader: to it an unquoted
// 017 is 15, on is true, and a key may be given by a tag or a merge. It
// expands aliases while reading, so it is used only on a file that yamlsafe
// has already accepted.
func chartReading(data []byte) (reading, error) {
	var out reading
	var file any
	if err := yaml.Unmarshal(data, &file); err != nil {
		return out, errors.New("not valid YAML")
	}
	top, _ := file.(map[string]any)
	project, _ := top["project"].(map[string]any)
	for i, key := range projectKeys {
		out.project[i] = shown(project[key])
	}
	entries, _ := project["batchDeploys"].([]any)
	out.entries = make([][fields]string, len(entries))
	for i, entry := range entries {
		deploy, _ := entry.(map[string]any)
		for at, key := range entryKeys {
			out.entries[i][at] = shown(deploy[key])
		}
		if _, isBool := deploy["enabled"].(bool); isBool {
			out.entries[i][fEnabledIsBool] = "bool"
		}
		for at, key := range tableKeys {
			table, _ := deploy[key].(map[string]any)
			for j, field := range tableFields {
				out.entries[i][at+j] = shown(table[field])
			}
		}
	}
	return out, nil
}

func table(values []string) *model.TableRef {
	ref := model.TableRef{Server: values[0], Database: values[1], Schema: values[2], Table: values[3]}
	if ref == (model.TableRef{}) {
		return nil
	}
	return &ref
}

// Parse reads a values.yaml: project.team, name and description, and every
// project.batchDeploys entry.
//
// What is shown must be what the job gets, no more and no less. The file is
// therefore read twice, as it is written and as the chart reads it, and is
// refused when the two differ in any value of batchDeploys: a name that YAML
// takes for a number or for yes/no (the fix is to write it in quotes), or a
// file made to show one table here and give the job another. It is refused
// as well when such a value cannot be shown as it is (see display.Showable),
// or when there are more entries than are kept: nothing is left out
// silently. The project's team, name and description are not table names: one
// that cannot be shown as it is, is left empty and the file is still read.
func Parse(data []byte) (File, error) {
	file, chart := File{Deploys: []model.BatchDeploy{}}, reading{}
	asWritten, err := written(data)
	if err == nil {
		chart, err = chartReading(data)
	}
	if err != nil {
		return file, err
	}
	if len(chart.entries) != len(asWritten.entries) {
		return file, errors.New("batchDeploys is not read the same way by the chart")
	}
	if len(asWritten.entries) > maxDeploys {
		return file, fmt.Errorf("more than %d batchDeploys", maxDeploys)
	}
	project, limits := [3]string{}, [3]int{display.MaxName, display.MaxName, maxDescription}
	for i, value := range asWritten.project {
		if value == chart.project[i] && display.Showable(value, limits[i]) {
			project[i] = value
		}
	}
	file.Team, file.Name, file.Description = project[0], project[1], project[2]
	for i, values := range asWritten.entries {
		if values != chart.entries[i] {
			return file, errors.New("a value of batchDeploys is read differently by the chart than it is written: write names in quotes")
		}
		// the schedule is shown as cron reads it: any white space parts two fields
		values[fCron] = strings.Join(strings.Fields(values[fCron]), " ")
		for _, value := range values {
			if !display.Showable(value, display.MaxName) {
				return file, fmt.Errorf("a value of batchDeploys cannot be shown as it is: a space at an end, a line break, more than %d bytes, or a character that is not ASCII or a Latin letter", display.MaxName)
			}
		}
		deploy := model.BatchDeploy{
			ImageID: values[fImageID], ExperimentID: values[fExperimentID], RunID: values[fRunID], Limit: values[fLimit], Cron: values[fCron],
			Input: table(values[fInput:fOutput]), Output: table(values[fOutput:]),
		}
		// only a YAML boolean is one: "false" in quotes is text, which a template takes for true
		if values[fEnabledIsBool] == "bool" {
			enabled := values[fEnabled] == "true"
			deploy.Enabled = &enabled
		}
		file.Deploys = append(file.Deploys, deploy)
	}
	return file, nil
}

// Fetch fetches one file of one branch of one repository; found is false,
// with no error, when the repository, the branch or the file does not exist.
// azure.Client.FileOf provides it.
type Fetch func(ctx context.Context, branch, repoURL, path string) (data []byte, found bool, err error)

// read is what one project's file said on one branch, and when.
type read struct {
	file   *File // nil: not read (absent or failed)
	absent bool  // no such branch or file
	failed bool  // could not be read, and nothing earlier is kept
	stale  bool  // the last attempt failed: the rest is from an earlier one
	at     time.Time
}

// Source keeps every project's values.yaml of every configured branch in
// memory and reads them again on an interval, one after another. A file that
// cannot be read keeps what was read last, marked as stale, for at most
// maxStale.
type Source struct {
	fetch       Fetch
	urlTemplate string
	path        string
	branches    []string // own first
	interval    time.Duration
	projects    func() []model.Project

	mu     sync.RWMutex
	reads  map[string]map[string]read // by namespace, then branch
	health model.SourceHealth
}

// NewSource reads path from the repository of each project, on the branch
// own (this cluster's environment) and on others. urlTemplate is a
// repository URL with {project} (the project key as written in the project
// list) or {namespace} in it. Branch names come from the validated settings.
func NewSource(fetch Fetch, urlTemplate, path, own string, others []string, interval time.Duration, projects func() []model.Project) *Source {
	branches := []string{own}
	for _, branch := range others {
		if !contains(branches, branch) {
			branches = append(branches, branch)
		}
	}
	return &Source{fetch: fetch, urlTemplate: urlTemplate, path: path, branches: branches, interval: interval, projects: projects,
		reads: map[string]map[string]read{}, health: model.SourceHealth{State: model.StateSyncing}}
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (s *Source) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	// the project list is read first; until it is there, there is nothing to ask for
	first := time.After(20 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-ticker.C:
		}
		s.refresh(ctx)
	}
}

// repoName is what a project may put into the repository URL: one plain path
// segment. A key with anything else in it ("/", "\", "%", "..", a space) is
// not turned into a URL at all.
var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// RepoURL is the repository of a project; ok is false when the project's key
// or namespace cannot be a repository name.
func RepoURL(urlTemplate string, project model.Project) (repoURL string, ok bool) {
	for placeholder, value := range map[string]string{"{project}": project.Key, "{namespace}": project.Namespace} {
		if strings.Contains(urlTemplate, placeholder) && !repoName.MatchString(value) {
			return "", false
		}
	}
	return strings.NewReplacer("{project}", project.Key, "{namespace}", project.Namespace).Replace(urlTemplate), true
}

func (s *Source) refresh(ctx context.Context) {
	projects := s.projects()
	if len(projects) == 0 {
		return
	}
	now := time.Now().UTC()
	reads := make(map[string]map[string]read, len(projects))
	var failed []string
	ownRead, ownMissing := 0, 0
	for _, project := range projects {
		reads[project.Namespace] = map[string]read{}
		repoURL, ok := RepoURL(s.urlTemplate, project)
		for i, branch := range s.branches {
			if ctx.Err() != nil {
				return
			}
			var file File
			var data []byte
			found, err := false, errors.New("the project key cannot be a repository name")
			if ok {
				if data, found, err = s.fetch(ctx, branch, repoURL, s.path); err == nil && found {
					file, err = Parse(data)
				}
			}
			switch {
			case err != nil:
				// The namespace is a DNS label and the branch a validated setting; the
				// error names no value of the file.
				log.Printf("values source: %s %s: %v", project.Namespace, branch, err)
				failed = append(failed, project.Namespace+" "+branch)
				s.mu.RLock()
				last, known := s.reads[project.Namespace][branch]
				s.mu.RUnlock()
				if known && !last.failed && now.Sub(last.at) < maxStale {
					last.stale = true
					reads[project.Namespace][branch] = last
				} else {
					reads[project.Namespace][branch] = read{failed: true}
				}
				continue
			case !found:
				// another environment without the project is no error: the project is not deployed there
				reads[project.Namespace][branch] = read{absent: true, at: now}
			default:
				reads[project.Namespace][branch] = read{file: &file, at: now}
			}
			if i == 0 && found {
				ownRead++
			} else if i == 0 {
				ownMissing++
			}
		}
	}
	sort.Strings(failed)
	health := model.SourceHealth{State: model.StateReady, LastSuccess: &now}
	switch {
	case len(failed) > 0:
		health.Error = fmt.Sprintf("%d of %d files could not be read: %s", len(failed), len(projects)*len(s.branches), strings.Join(failed[:min(len(failed), maxErrors)], ", "))
	case ownMissing == len(projects):
		// every repository answered "not found" on the own branch: the address or the token is wrong, not the projects
		health.Error = "no project has the values file: check AZURE_VALUES_REPO_URL_TEMPLATE, AZURE_VALUES_BRANCH, AZURE_VALUES_PATH and what the token may read"
	}
	if ownRead == 0 && health.Error != "" {
		health.State, health.LastSuccess = model.StateDegraded, s.Health().LastSuccess
	}
	log.Printf("values source: projects=%d branches=%d own_read=%d own_without_file=%d failed=%d", len(projects), len(s.branches), ownRead, ownMissing, len(failed))
	s.mu.Lock()
	s.reads, s.health = reads, health
	s.mu.Unlock()
}

func (s *Source) Health() model.SourceHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.health
}

// Describe fills a project's team, name and description (from the own
// environment) and its environments, own one first. The deploys are copies:
// the caller may add the registry check to them.
func (s *Source) Describe(project *model.Project) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	byBranch := s.reads[project.Namespace]
	project.Environments = make([]model.ProjectEnvironment, len(s.branches))
	for i, branch := range s.branches {
		r, known := byBranch[branch]
		env := model.ProjectEnvironment{Name: branch, Own: i == 0, Stale: r.stale}
		switch {
		case !known:
			env.State = model.EnvUnknown
		case r.failed:
			env.State = model.EnvError
		case r.absent:
			env.State = model.EnvAbsent
		default:
			env.State, env.DeployCount = model.EnvPresent, len(r.file.Deploys)
			env.Deploys = append([]model.BatchDeploy(nil), r.file.Deploys...)
			if i == 0 {
				project.Team, project.Name, project.Description = r.file.Team, r.file.Name, r.file.Description
			}
		}
		project.Environments[i] = env
	}
}

// Team is project.team of the namespace's values.yaml on the own branch, or "".
func (s *Source) Team(namespace string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if file := s.reads[namespace][s.branches[0]].file; file != nil {
		return file.Team
	}
	return ""
}
