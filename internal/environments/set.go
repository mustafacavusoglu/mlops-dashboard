package environments

import (
	"context"
	"net/http"
	"time"

	"monitor/internal/insight"
	"monitor/internal/mail"
	"monitor/internal/pages"
	"monitor/internal/report"
	"monitor/internal/webui"
)

// Set is every environment of the app, the default (local) one first.
type Set struct {
	list     []*Environment
	editor   func(*http.Request) bool
	location *time.Location // REPORT_TIMEZONE, of the mail's days
}

func (s *Set) find(id string) *Environment {
	for _, e := range s.list {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// Lookup is the environment a request names in ?env=<id>; without one (or
// with an empty one), the default. An unknown id, a repeated env parameter,
// or an editors-only environment asked for by a non-editor is not found.
func (s *Set) Lookup(r *http.Request) (*Environment, bool) {
	ids := r.URL.Query()["env"]
	switch {
	case len(ids) == 0 || len(ids) == 1 && ids[0] == "":
		return s.list[0], true
	case len(ids) > 1:
		return nil, false
	}
	e := s.find(ids[0])
	if e == nil || e.EditorsOnly && (s.editor == nil || !s.editor(r)) {
		return nil, false
	}
	return e, true
}

// Handler answers route for the environment of each request. Not found, or
// a route that is off in that environment (no Thanos), answers 404 with the
// body of an unknown route, so an id cannot be told from a wrong address.
func (s *Set) Handler(route Route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e, ok := s.Lookup(r)
		if !ok || e.handlers[route] == nil {
			http.NotFound(w, r)
			return
		}
		e.handlers[route].ServeHTTP(w, r)
	})
}

// listed is one environment in GET /api/environments: no address, no health.
type listed struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
	// EditorsOnly is there, true, for an editors-only environment, which only
	// editors are sent: the UI keeps it out of the share-link and mail dialogs.
	EditorsOnly bool `json:"editorsOnly,omitempty"`
	// MetricsOnly is there, true, for an environment read from its Thanos
	// only (0.0.55-console): the UI says so beside its name.
	MetricsOnly bool `json:"metricsOnly,omitempty"`
}

// ServeHTTP answers GET /api/environments: the environments the user may
// choose, in configured order, the default first; editors-only ones for
// editors only, marked "editorsOnly": true.
func (s *Set) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/environments" {
		http.NotFound(w, r)
		return
	}
	if !webui.GetOnly(w, r) {
		return
	}
	editor := s.editor != nil && s.editor(r)
	out := make([]listed, 0, len(s.list))
	for i, e := range s.list {
		if !e.EditorsOnly || editor {
			out = append(out, listed{ID: e.ID, Name: e.Name, Default: i == 0, EditorsOnly: e.EditorsOnly, MetricsOnly: e.MetricsOnly})
		}
	}
	webui.WriteJSON(w, r, out)
}

// Pages are the environments as internal/pages knows them, and the default's id.
func (s *Set) Pages() ([]pages.Env, string) {
	out := make([]pages.Env, 0, len(s.list))
	for _, e := range s.list {
		out = append(out, pages.Env{ID: e.ID, Name: e.Name, EditorsOnly: e.EditorsOnly})
	}
	return out, s.list[0].ID
}

// shared is environment id when its viewer answers may leave the app (a
// share link, a mail): never an editors-only one, whatever internal/pages
// decided before (the file may have changed since a link was made).
func (s *Set) shared(id string) *Environment {
	if e := s.find(id); e != nil && !e.EditorsOnly {
		return e
	}
	return nil
}

// ShareViews are the viewer answers of environment id that a share link
// pinned to it reads (internal/pages): what a viewer sees, nothing else.
func (s *Set) ShareViews(id string) (pages.Views, bool) {
	e := s.shared(id)
	if e == nil {
		return pages.Views{}, false
	}
	views := pages.Views{Dashboard: func(ctx context.Context) any { return e.dashboard.Viewer(ctx) }}
	if e.insight != nil {
		views.Insight = func(metrics map[string]bool) any { return e.insight.Viewer(metrics) }
	}
	if e.report != nil {
		views.Report = func() any { return e.report.Current() }
	}
	return views, true
}

// MailData is what a report e-mail of environment id holds: the viewer
// answers, the same a share link reads. An unknown or editors-only id
// (internal/pages refuses both before) gets the days only, never another
// environment's figures. Every mail that is sent reads this.
func (s *Set) MailData(id string, days int, now time.Time) mail.Data {
	return s.mailData(s.shared(id), days, now)
}

// PreviewData is MailData for an editor's preview only (internal/pages'
// preview route, editors only): an editors-only environment shows its viewer
// answers too. A mail that is sent never reads it (mail.Service.Compose).
func (s *Set) PreviewData(id string, days int, now time.Time) mail.Data {
	return s.mailData(s.find(id), days, now)
}

// mailData is e's viewer answers for a mail of days as of now; nil e: the days only.
func (s *Set) mailData(e *Environment, days int, now time.Time) mail.Data {
	location := s.location
	// without a report the mail still names its days
	// a calendar date: AddDate on the local time can land on a skipped midnight, a day off
	local := now.In(location)
	yesterday := time.Date(local.Year(), local.Month(), local.Day()-1, 12, 0, 0, 0, time.UTC)
	window := report.Window{From: yesterday.AddDate(0, 0, 1-days).Format(time.DateOnly), To: yesterday.Format(time.DateOnly)}
	if e == nil {
		return mail.Collect(window, nil, nil, location)
	}
	if e.report != nil {
		window = e.report.Window(now, days)
	}
	var snap *insight.Snapshot
	if e.insight != nil {
		viewer := e.insight.Viewer(nil)
		snap = &viewer
	}
	dash := e.dashboard.Viewer(context.Background())
	return mail.Collect(window, snap, &dash, location)
}
