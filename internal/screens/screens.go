// Package screens reads the shared screen definitions: one JSON file in the
// Azure Repos repository that also holds the project list. A screen is a list
// of widget ids from the web UI's catalog; a metric is a PromQL query that the
// server runs itself and that a screen can show.
//
// The file is the only place a custom query can come from. It is changed by a
// reviewed commit, never by a request, and the query text is never sent to the
// browser.
package screens

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"monitor/internal/access"
	"monitor/internal/model"
	"monitor/internal/webui"
)

// Limits of the file. The web UI's validator uses the same ones for imports.
const (
	maxScreens      = 50
	maxMetrics      = 20
	maxWidgets      = 40
	maxNamespaces   = 50
	maxOptions      = 10
	maxTitle        = 60
	maxDescription  = 200
	maxOptionText   = 100
	maxOptionNumber = 1e6
	maxQuery        = 1000
	maxUnit         = 12
	maxGroups       = 20
)

var (
	idPattern        = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	namespacePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	labelPattern     = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,59}$`)
	audiences        = map[string]bool{"manager": true, "mlops": true}
	widths           = map[string]bool{"": true, "kpi": true, "half": true, "full": true}
	views            = map[string]bool{"kpi": true, "table": true, "trend": true, "bar": true}
	// optionNames are the options a card of the catalog reads (web/src/exec/widget.ts).
	// Keep them the five 0.0.51 knows: its CheckWidgets refuses any other name
	// and sets the whole pages.json aside, so a rollback would lose every edited
	// page, published screen and share link. A new card setting reuses a name
	// (the chart type is "view", the period card's measure "metric").
	optionNames = map[string]bool{"type": true, "limit": true, "range": true, "metric": true, "view": true}
	// managerPages are the built-in pages of the manager view (web/src/exec/validate.ts).
	managerPages = map[string]bool{"exec": true, "exec-capacity": true, "exec-usage": true, "exec-reliability": true, "exec-inventory": true, "exec-teams": true}
)

type Screen struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Audience    string `json:"audience"` // "manager" or "mlops": the mode that lists it
	// Replaces names a built-in manager page: the screen is shown in its
	// place, for everyone. A page editors saved in the app (internal/pages)
	// wins over it.
	Replaces   string   `json:"replaces,omitempty"`
	Namespaces []string `json:"namespaces,omitempty"`
	Widgets    []Widget `json:"widgets"`
	// Groups are OpenShift group names: with them, a manager screen goes only
	// to members of one of them (and to editors). A viewer is never sent the list.
	Groups []string `json:"groups,omitempty"`
}

type Widget struct {
	Widget  string         `json:"widget"`
	Width   string         `json:"width,omitempty"`
	Options map[string]any `json:"options,omitempty"`
}

// Metric is a centrally defined Thanos query. Only id, title, unit and view go
// to the browser.
type Metric struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Unit  string `json:"unit,omitempty"`
	View  string `json:"view"` // "kpi" (one value), "table" (one row per series), "trend" (7 days) or "bar" (the table's series as bars)
	Query string `json:"-"`
	Label string `json:"-"` // the series label that names a table row
}

type Snapshot struct {
	Enabled bool               `json:"enabled"`
	Health  model.SourceHealth `json:"health"`
	Screens []Screen           `json:"screens"`
	Metrics []Metric           `json:"metrics"`
}

// Parse validates the file. An entry that breaks a rule is left out and
// reported in skipped, so one mistake does not hide every other screen.
func Parse(data []byte) (screens []Screen, metrics []Metric, skipped []string, err error) {
	var file struct {
		Version int               `json:"version"`
		Metrics []json.RawMessage `json:"metrics"`
		Screens []json.RawMessage `json:"screens"`
	}
	if err := Strict(data, &file); err != nil {
		return nil, nil, nil, fmt.Errorf("screen file: %w", err)
	}
	if file.Version != 1 {
		return nil, nil, nil, fmt.Errorf("screen file: version must be 1, got %d", file.Version)
	}
	if len(file.Screens) > maxScreens || len(file.Metrics) > maxMetrics {
		return nil, nil, nil, fmt.Errorf("screen file: at most %d screens and %d metrics", maxScreens, maxMetrics)
	}

	screens, metrics = []Screen{}, []Metric{} // [] not null in JSON: the UI maps over them
	seen := map[string]bool{}
	for i, raw := range file.Metrics {
		var m struct {
			Metric
			Query string `json:"query"`
			Label string `json:"label"`
		}
		if err := Strict(raw, &m); err == nil {
			m.Metric.Query, m.Metric.Label = strings.TrimSpace(m.Query), m.Label
			err = checkMetric(m.Metric)
			if err == nil && seen["m/"+m.ID] {
				err = fmt.Errorf("id %q is used twice", m.ID)
			}
			if err == nil {
				seen["m/"+m.ID] = true
				metrics = append(metrics, m.Metric)
				continue
			}
			skipped = append(skipped, fmt.Sprintf("metric %d (%.40q): %v", i+1, m.ID, err))
		} else {
			skipped = append(skipped, fmt.Sprintf("metric %d: %v", i+1, err))
		}
	}
	for i, raw := range file.Screens {
		var s Screen
		err := Strict(raw, &s)
		if err == nil {
			err = CheckScreen(s)
		}
		if err == nil && seen["s/"+s.ID] {
			err = fmt.Errorf("id %q is used twice", s.ID)
		}
		if err == nil && s.Replaces != "" && seen["r/"+s.Replaces] {
			err = fmt.Errorf("replaces %q, which a screen above already replaces", s.Replaces)
		}
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("screen %d (%.40q): %v", i+1, s.ID, err))
			continue
		}
		seen["s/"+s.ID], seen["r/"+s.Replaces] = true, true
		screens = append(screens, s)
	}
	return screens, metrics, skipped, nil
}

// Strict decodes one JSON value and rejects unknown fields, so a misspelled
// key is reported instead of silently ignored.
func Strict(data []byte, v any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		return err
	}
	if decoder.More() {
		return fmt.Errorf("unexpected data after the JSON value")
	}
	return nil
}

func checkMetric(m Metric) error {
	switch {
	case !idPattern.MatchString(m.ID):
		return fmt.Errorf("id must match %s", idPattern)
	case !text(m.Title, 1, maxTitle):
		return fmt.Errorf("title must be 1 to %d characters", maxTitle)
	case !text(m.Unit, 0, maxUnit):
		return fmt.Errorf("unit must be at most %d characters", maxUnit)
	case !views[m.View]:
		return fmt.Errorf("view must be kpi, table, trend or bar")
	case !text(m.Query, 1, maxQuery):
		return fmt.Errorf("query must be 1 to %d characters", maxQuery)
	case m.Label != "" && !labelPattern.MatchString(m.Label):
		return fmt.Errorf("label must be a Prometheus label name")
	}
	return nil
}

// CheckScreen checks one screen as the file holds it (published screens too, internal/pages).
func CheckScreen(s Screen) error {
	switch {
	case !idPattern.MatchString(s.ID):
		return fmt.Errorf("id must match %s", idPattern)
	case !text(s.Title, 1, maxTitle):
		return fmt.Errorf("title must be 1 to %d characters", maxTitle)
	case !text(s.Description, 0, maxDescription):
		return fmt.Errorf("description must be at most %d characters", maxDescription)
	case !audiences[s.Audience]:
		return fmt.Errorf("audience must be manager or mlops")
	case s.Replaces != "" && (!managerPages[s.Replaces] || s.Audience != "manager"):
		return fmt.Errorf("replaces must be exec, exec-capacity, exec-usage, exec-reliability, exec-inventory or exec-teams, on a screen with audience manager")
	case len(s.Namespaces) > maxNamespaces:
		return fmt.Errorf("at most %d namespaces", maxNamespaces)
	case len(s.Groups) > maxGroups:
		return fmt.Errorf("at most %d groups", maxGroups)
	}
	for _, namespace := range s.Namespaces {
		if !namespacePattern.MatchString(namespace) {
			return fmt.Errorf("namespace %.70q is not a valid name", namespace)
		}
	}
	seen := map[string]bool{}
	for _, group := range s.Groups {
		switch {
		case group == access.Everyone:
			return fmt.Errorf(`groups cannot hold "*": a screen for everyone has no groups`)
		case !access.ValidGroupName(group):
			return fmt.Errorf("group name %.40q is not valid", group)
		case seen[group]:
			return fmt.Errorf("group %.40q is listed twice", group)
		}
		seen[group] = true
	}
	return CheckWidgets(s.Widgets)
}

// CheckWidgets checks the shape of a screen's widget list: 1 to 40 items,
// each a widget id, a width and a few plain options. The ids are not checked
// against the UI's catalog (it shows an unknown one as a placeholder).
func CheckWidgets(widgets []Widget) error {
	if len(widgets) == 0 || len(widgets) > maxWidgets {
		return fmt.Errorf("1 to %d widgets", maxWidgets)
	}
	for i, w := range widgets {
		switch {
		case !idPattern.MatchString(w.Widget):
			return fmt.Errorf("widget %d: id must match %s", i+1, idPattern)
		case !widths[w.Width]:
			return fmt.Errorf("widget %d: width must be kpi, half or full", i+1)
		case len(w.Options) > maxOptions:
			return fmt.Errorf("widget %d: at most %d options", i+1, maxOptions)
		}
		for key, value := range w.Options {
			if !optionNames[key] {
				return fmt.Errorf("widget %d: option name %.40q", i+1, key)
			}
			switch v := value.(type) {
			case bool:
			case float64:
				if v < -maxOptionNumber || v > maxOptionNumber {
					return fmt.Errorf("widget %d: option %q is out of range", i+1, key)
				}
			case string:
				if !text(v, 0, maxOptionText) {
					return fmt.Errorf("widget %d: option %q is longer than %d characters", i+1, key, maxOptionText)
				}
			default:
				return fmt.Errorf("widget %d: option %q must be text, a number or true/false", i+1, key)
			}
		}
	}
	return nil
}

// Text is text, for the labels of share links (internal/pages).
func Text(s string, min, max int) bool { return text(s, min, max) }

// text accepts printable text of min to max characters: no control characters,
// which have no use in a title and can forge log lines.
func text(s string, min, max int) bool {
	if n := utf8.RuneCountInString(s); n < min || n > max || !utf8.ValidString(s) {
		return false
	}
	// control and format characters (the latter include the bidi overrides
	// that make one title read as another)
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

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
