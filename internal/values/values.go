// Package values reads, from each project's own repository, the part of its
// values.yaml that says which database tables its batch jobs read and write
// (project.batchDeploys[].inputDB / outputDB), and joins it to the
// CronWorkflows of the project's namespace.
//
// The file is written by the project's team, so it is read as something a
// stranger wrote: never expanded (see yamlsafe), and shown only where what
// is written and what the chart reads are the same. Only the fields named here are
// kept; everything else in it (users, e-mail addresses, experiment ids) is
// dropped while parsing.
package values

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"monitor/internal/model"
	"monitor/internal/yamlsafe"

	"sigs.k8s.io/yaml"
)

const (
	maxFile    = 256 << 10      // bytes of a values.yaml that is read
	maxNodes   = 20000          // YAML values in it
	maxDeploys = 200            // batchDeploys of one project; a file with more is refused
	maxPerJob  = 3              // batchDeploys shown on one CronWorkflow
	maxText    = 253            // bytes kept of a server, database, schema or table name
	maxErrors  = 5              // projects named in the health message
	maxStale   = 24 * time.Hour // a project that cannot be read keeps what was read last for this long
)

// Deploy is one batchDeploys entry: the image it runs, its schedule, and its tables.
type Deploy struct {
	ImageID string
	Cron    string
	Input   *model.TableRef
	Output  *model.TableRef
}

// showable reports whether a value can be shown exactly as the job gets it:
// bounded, no space at either end, and made of visible characters only.
// Those are printable ASCII and the Latin letters with their accents (ç, ğ,
// ı, İ, ö, ş, ü). Control and format characters, line breaks, blank and
// invisible letters of other scripts and combining marks can make one name
// read as another. A file with such a value is refused rather than shown
// without it: a table left out would be a table hidden.
func showable(value string) bool {
	visible := func(r rune) bool { return r >= 0x20 && r <= 0x7E || r < 0x250 && unicode.IsLetter(r) }
	return len(value) <= maxText && value == strings.TrimSpace(value) && !strings.ContainsFunc(value, func(r rune) bool { return !visible(r) })
}

// The values of one batchDeploys entry that are read, in a fixed order.
const (
	fImageID = iota
	fCron
	fInput               // server, database, schema, table
	fOutput = fInput + 4 // the same four
	fields  = fOutput + 4
)

var tableFields = [4]string{"server", "database", "schema", "table"}

// shown is a value as a chart template prints it; a list or a mapping where
// a name belongs is no name.
func shown(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool, float64:
		return fmt.Sprint(v)
	}
	return ""
}

// written returns the values of every batchDeploys entry as they stand in
// the file.
func written(data []byte) ([][fields]string, error) {
	root, err := yamlsafe.Parse(data, maxFile, maxNodes)
	if err != nil {
		return nil, err
	}
	top, err := yamlsafe.Map(root)
	if err != nil {
		return nil, err
	}
	project, err := yamlsafe.Map(top["project"])
	if err != nil {
		return nil, err
	}
	entries, _ := yamlsafe.List(project["batchDeploys"])
	out := make([][fields]string, len(entries))
	for i, entry := range entries {
		deploy, err := yamlsafe.Map(entry)
		if err != nil {
			return nil, err
		}
		// a list or a mapping where a name belongs prints as something in a template, and would show as nothing here
		text := func(n *yamlsafe.Node) (string, error) {
			value, ok := yamlsafe.Text(n)
			if !ok && n != nil && n.Tag != "!!null" {
				return "", errors.New("a name in batchDeploys is a list or a mapping")
			}
			return value, nil
		}
		if out[i][fImageID], err = text(deploy["imageId"]); err != nil {
			return nil, err
		}
		if out[i][fCron], err = text(deploy["cronExpression"]); err != nil {
			return nil, err
		}
		for at, key := range map[int]string{fInput: "inputDB", fOutput: "outputDB"} {
			table, err := yamlsafe.Map(deploy[key])
			if err != nil {
				return nil, err
			}
			for j, field := range tableFields {
				if out[i][at+j], err = text(table[field]); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

// chartReading returns the same values as the chart gets them. Helm reads a
// values file with sigs.k8s.io/yaml, a YAML 1.1 reader: to it an unquoted
// 017 is 15, on is true, and a key may be given by a tag or a merge. It
// expands aliases while reading, so it is used only on a file that
// yamlsafe has already accepted.
func chartReading(data []byte) ([][fields]string, error) {
	var file any
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, errors.New("not valid YAML")
	}
	top, _ := file.(map[string]any)
	project, _ := top["project"].(map[string]any)
	entries, _ := project["batchDeploys"].([]any)
	out := make([][fields]string, len(entries))
	for i, entry := range entries {
		deploy, _ := entry.(map[string]any)
		out[i][fImageID], out[i][fCron] = shown(deploy["imageId"]), shown(deploy["cronExpression"])
		for at, key := range map[int]string{fInput: "inputDB", fOutput: "outputDB"} {
			table, _ := deploy[key].(map[string]any)
			for j, field := range tableFields {
				out[i][at+j] = shown(table[field])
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

// Parse reads project.batchDeploys of a values.yaml. Entries without any
// table are left out, and so is an entry that is not a mapping.
//
// What is shown must be what the job gets, no more and no less. The file is
// therefore read twice, as it is written and as the chart reads it, and is
// refused when the two differ in any value that is shown: a name that YAML
// takes for a number or for yes/no (the fix is to write it in quotes), or a
// file made to show one table here and give the job another. It is refused
// as well when a value cannot be shown as it is (see showable), or when
// there are more entries than are kept: nothing is left out silently.
func Parse(data []byte) ([]Deploy, error) {
	entries, err := written(data)
	if err != nil {
		return nil, err
	}
	chart, err := chartReading(data)
	if err != nil {
		return nil, err
	}
	if len(chart) != len(entries) {
		return nil, errors.New("batchDeploys is not read the same way by the chart")
	}
	if len(entries) > maxDeploys {
		return nil, fmt.Errorf("more than %d batchDeploys", maxDeploys)
	}
	deploys := []Deploy{}
	for i, values := range entries {
		if values != chart[i] {
			return nil, errors.New("a value of batchDeploys is read differently by the chart than it is written: write names in quotes")
		}
		for at, value := range values {
			// the schedule is not shown; it only helps to match, as a list of fields
			if at != fCron && !showable(value) {
				return nil, fmt.Errorf("a name in batchDeploys cannot be shown as it is: a space at an end, a line break, more than %d bytes, or a character that is not ASCII or a Latin letter", maxText)
			}
		}
		d := Deploy{ImageID: values[fImageID], Input: table(values[fInput:fOutput]), Output: table(values[fOutput:])}
		if showable(values[fCron]) {
			d.Cron = strings.Join(strings.Fields(values[fCron]), " ")
		}
		if d.Input != nil || d.Output != nil {
			deploys = append(deploys, d)
		}
	}
	return deploys, nil
}

// File fetches one file of one repository; azure.Client provides it.
type File func(ctx context.Context, repoURL, path string) (data []byte, found bool, err error)

// read is what one project's file said, and when.
type read struct {
	deploys []Deploy
	at      time.Time
	stale   bool // the last attempt failed: deploys are from an earlier one
}

// Source keeps the batch deploys of every project in memory and reads them
// again on an interval. A project whose file cannot be read keeps what was
// read last, marked as stale, for at most maxStale.
type Source struct {
	file        File
	urlTemplate string
	path        string
	interval    time.Duration
	projects    func() []model.Project

	mu     sync.RWMutex
	reads  map[string]read // by namespace
	health model.SourceHealth
}

// NewSource reads path from the repository of each project. urlTemplate is a
// repository URL with {project} (the project key as written in the project
// list) or {namespace} in it.
func NewSource(file File, urlTemplate, path string, interval time.Duration, projects func() []model.Project) *Source {
	return &Source{file: file, urlTemplate: urlTemplate, path: path, interval: interval, projects: projects,
		reads: map[string]read{}, health: model.SourceHealth{State: model.StateSyncing}}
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
	reads := make(map[string]read, len(projects))
	var failed []string
	missing := 0
	for _, project := range projects {
		if ctx.Err() != nil {
			return
		}
		var deploys []Deploy
		var found bool
		repoURL, ok := RepoURL(s.urlTemplate, project)
		err := fmt.Errorf("the project key cannot be a repository name")
		if ok {
			var data []byte
			if data, found, err = s.file(ctx, repoURL, s.path); err == nil && found {
				deploys, err = Parse(data)
			}
		}
		if err != nil {
			// the namespace is a DNS label and the error names no part of the file
			log.Printf("values source: %s: %v", project.Namespace, err)
			failed = append(failed, project.Namespace)
			s.mu.RLock()
			last, known := s.reads[project.Namespace]
			s.mu.RUnlock()
			if known && now.Sub(last.at) < maxStale {
				last.stale = true
				reads[project.Namespace] = last
			}
			continue
		}
		if !found {
			missing++ // a project without the file has no deploys
		}
		reads[project.Namespace] = read{deploys: deploys, at: now}
	}
	sort.Strings(failed)
	health := model.SourceHealth{State: model.StateReady, LastSuccess: &now}
	switch {
	case len(failed) > 0:
		health.Error = fmt.Sprintf("%d of %d projects could not be read: %s", len(failed), len(projects), strings.Join(failed[:min(len(failed), maxErrors)], ", "))
	case missing == len(projects):
		// every repository answered "not found": the address or the token is wrong, not the projects
		health.Error = "no project has the values file: check AZURE_VALUES_REPO_URL_TEMPLATE, AZURE_VALUES_PATH and what the token may read"
	}
	if len(failed)+missing == len(projects) && health.Error != "" {
		health.State, health.LastSuccess = model.StateDegraded, s.Health().LastSuccess
	}
	log.Printf("values source: projects=%d read=%d without_file=%d failed=%d", len(projects), len(projects)-len(failed)-missing, missing, len(failed))
	s.mu.Lock()
	s.reads, s.health = reads, health
	s.mu.Unlock()
}

func (s *Source) Health() model.SourceHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.health
}

// Attach adds to each CronWorkflow the tables of the batch deploy it runs,
// and says how the two were matched (model.Match*): by the image id (the tag
// or digest of an image the CronWorkflow runs), which is evidence; else by
// the cron expression, or because the namespace has one deploy and one
// CronWorkflow, which are guesses and are shown as such. At most maxPerJob
// deploys are attached to one CronWorkflow.
func (s *Source) Attach(views []model.CronWorkflow) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	perNamespace := map[string]int{}
	for _, view := range views {
		perNamespace[view.Namespace]++
	}
	for i := range views {
		view := &views[i]
		project := s.reads[view.Namespace]
		if len(project.deploys) == 0 {
			continue
		}
		images, schedules := map[string]bool{}, map[string]bool{}
		for _, image := range view.Images {
			images[image.ImageID] = true
		}
		for _, schedule := range view.Schedules {
			schedules[strings.Join(strings.Fields(schedule), " ")] = true
		}
		byImage := func(d Deploy) bool { return d.ImageID != "" && images[d.ImageID] }
		byCron := func(d Deploy) bool { return d.Cron != "" && schedules[d.Cron] }
		matched := func(kind string, match func(Deploy) bool) []model.BatchData {
			var out []model.BatchData
			for _, d := range project.deploys {
				if len(out) < maxPerJob && match(d) {
					out = append(out, model.BatchData{ImageID: d.ImageID, Match: kind, Stale: project.stale, Input: d.Input, Output: d.Output})
				}
			}
			return out
		}
		// one image may run on several schedules: the schedule tells those deploys apart
		data := matched(model.MatchImage, func(d Deploy) bool { return byImage(d) && byCron(d) })
		if len(data) == 0 {
			data = matched(model.MatchImage, byImage)
		}
		if len(data) == 0 {
			data = matched(model.MatchSchedule, byCron)
		}
		if len(data) == 0 && len(project.deploys) == 1 && perNamespace[view.Namespace] == 1 {
			data = matched(model.MatchOnly, func(Deploy) bool { return true })
		}
		view.Data = data
	}
}
