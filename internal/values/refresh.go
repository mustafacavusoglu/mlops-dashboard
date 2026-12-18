package values

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"

	"monitor/internal/model"
)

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
