package screens

// The shared screens file as the server keeps it: read on an interval, the
// last valid one in memory, and GET /api/screens filtered for viewers.

import (
	"context"
	"fmt"
	"log"
	"maps"
	"monitor/internal/model"
	"monitor/internal/webui"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Source keeps the last valid file in memory and re-reads it on an interval.
type Source struct {
	file          func(ctx context.Context, path string) ([]byte, error)
	path          string
	interval      time.Duration
	customMetrics bool

	mu       sync.RWMutex
	snapshot Snapshot
}

// NewSource reads path through file (azure.Client.File). An empty path turns
// shared screens off. The file's metrics are honoured only when customMetrics
// is set: a query there reads any metric the ServiceAccount can, so whoever
// installs the app turns that on, not whoever can edit the file.
func NewSource(file func(ctx context.Context, path string) ([]byte, error), path string, interval time.Duration, customMetrics bool) *Source {
	s := &Source{file: file, path: path, interval: interval, customMetrics: customMetrics}
	s.snapshot = Snapshot{Enabled: path != "", Health: model.SourceHealth{State: model.StateSyncing}, Screens: []Screen{}, Metrics: []Metric{}}
	if path == "" {
		s.snapshot.Health = model.SourceHealth{State: model.StateReady}
	}
	return s
}

func (s *Source) Run(ctx context.Context) {
	if s.path == "" {
		return
	}
	s.refresh(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refresh(ctx)
		}
	}
}

// refresh keeps the previous screens when the file cannot be read or parsed.
func (s *Source) refresh(ctx context.Context) {
	var screens []Screen
	var metrics []Metric
	var skipped []string
	data, err := s.file(ctx, s.path)
	if err == nil {
		screens, metrics, skipped, err = Parse(data)
	}
	if err == nil && !s.customMetrics && len(metrics) > 0 {
		skipped = append(skipped, fmt.Sprintf("%d metrics: custom metrics are off (CUSTOM_METRICS)", len(metrics)))
		metrics = []Metric{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		log.Printf("screen source refresh failed: %v", err)
		s.snapshot.Health.State, s.snapshot.Health.Error = model.StateDegraded, err.Error()
		return
	}
	now := time.Now().UTC()
	health := model.SourceHealth{State: model.StateReady, LastSuccess: &now}
	if len(skipped) > 0 {
		health.Error = fmt.Sprintf("%d entries skipped: %s", len(skipped), strings.Join(skipped, "; "))
		log.Printf("screen source: %s", health.Error)
	}
	s.snapshot = Snapshot{Enabled: true, Health: health, Screens: screens, Metrics: metrics}
}

// Snapshot's slices are replaced on refresh, never changed, so sharing is safe.
func (s *Source) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot
}

// shownTo reports whether a user in these groups is sent the screen as a
// viewer: a manager screen with no groups, or one that names a group they are in.
func (s Screen) shownTo(groups []string) bool {
	if s.Audience != "manager" {
		return false
	}
	if len(s.Groups) == 0 {
		return true
	}
	for _, g := range groups {
		if slices.Contains(s.Groups, g) {
			return true
		}
	}
	return false
}

// ManagerMetrics are the ids of the custom metrics that the manager screens
// shown to a viewer in these groups use; the viewer is sent the results of
// these and of no other, so a metric of a screen they cannot see stays hidden.
func (s *Source) ManagerMetrics(groups []string) map[string]bool {
	ids := map[string]bool{}
	for _, screen := range s.Snapshot().Screens {
		if !screen.shownTo(groups) {
			continue
		}
		for _, w := range screen.Widgets {
			if id, ok := w.Options["metric"].(string); ok && w.Widget == "metric" {
				ids[id] = true
			}
		}
	}
	return ids
}

// Handler answers GET /api/screens from memory. An editor (editor reports
// true, or is nil) gets all screens with their groups. A viewer gets the
// manager screens that are for everyone or for a group they are in, without
// the groups field: a viewer never learns the group list. A viewer is sent the
// definitions (id, title, unit, view) of only the metrics those screens show,
// and of those that extra names (the metrics of the screens editors published
// that the viewer sees, internal/pages; nil for none).
func (s *Source) Handler(editor func(*http.Request) bool, groups func(*http.Request) []string, extra func(*http.Request) map[string]bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !webui.GetOnly(w, r) {
			return
		}
		snapshot := s.Snapshot()
		if editor != nil && !editor(r) {
			var mine []string
			if groups != nil {
				mine = groups(r)
			}
			// new slice, and screens are copied by value: the shared snapshot stays as it is
			all := snapshot.Screens
			snapshot.Screens = make([]Screen, 0, len(all))
			for _, screen := range all {
				if screen.shownTo(mine) {
					screen.Groups = nil
					snapshot.Screens = append(snapshot.Screens, screen)
				}
			}
			// of the metric definitions only those a screen sent here shows
			shown := s.ManagerMetrics(mine)
			if extra != nil {
				maps.Copy(shown, extra(r))
			}
			metrics := snapshot.Metrics
			snapshot.Metrics = make([]Metric, 0, len(shown))
			for _, m := range metrics {
				if shown[m.ID] {
					snapshot.Metrics = append(snapshot.Metrics, m)
				}
			}
			snapshot.Health.Error = "" // which entries were skipped is for whoever edits the file
		}
		webui.WriteJSON(w, r, snapshot)
	})
}
