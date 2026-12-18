package values

import (
	"context"
	"sync"
	"time"

	"monitor/internal/model"
)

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
