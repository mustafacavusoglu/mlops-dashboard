package environments

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// echo answers with the environment's id, so a test sees which one served.
type echo string

func (e echo) ServeHTTP(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, string(e)) }

// testSet is prod2 (local, default), prod, and sandbox (editors only);
// only prod2 has Thanos (an insight route). The "X-Editor: 1" header makes an editor.
func testSet() *Set {
	env := func(spec Spec, routes ...Route) *Environment {
		e := &Environment{Spec: spec}
		for _, route := range routes {
			e.handlers[route] = echo(spec.ID)
		}
		return e
	}
	return &Set{
		editor:   func(r *http.Request) bool { return r.Header.Get("X-Editor") == "1" },
		location: time.UTC,
		list: []*Environment{
			env(Spec{ID: "prod2", Name: "Prod2 (UAT)"}, Dashboard, Insight, Report, History, LiteLLM),
			env(Spec{ID: "prod", Name: "Prod"}, Dashboard, Report, LiteLLM),
			env(Spec{ID: "sandbox", Name: "Sandbox", EditorsOnly: true}, Dashboard, LiteLLM),
		},
	}
}

func serve(h http.Handler, target string, editor bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if editor {
		req.Header.Set("X-Editor", "1")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRouterPicksTheEnvironment(t *testing.T) {
	set := testSet()
	dashboard := set.Handler(Dashboard)
	for target, want := range map[string]string{
		"/api/dashboard":                 "prod2", // no env: the default, as old links and the old UI ask
		"/api/dashboard?env=":            "prod2",
		"/api/dashboard?env=prod2":       "prod2",
		"/api/dashboard?env=prod":        "prod",
		"/api/dashboard?env=prod&x=1":    "prod",
		"/api/dashboard?x=1&env=sandbox": "sandbox",
	} {
		if rec := serve(dashboard, target, true); rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("%s: %d %q, want %s", target, rec.Code, rec.Body, want)
		}
	}
}

// An unknown environment, an editors-only one asked for by a non-editor, a
// repeated parameter and a route that is off there all answer exactly like
// an address that does not exist.
func TestRouterNotFoundLooksLikeAnUnknownRoute(t *testing.T) {
	unknownRoute := httptest.NewRecorder()
	http.NewServeMux().ServeHTTP(unknownRoute, httptest.NewRequest(http.MethodGet, "/api/yok", nil))
	set := testSet()
	cases := []struct {
		route  Route
		target string
		editor bool
	}{
		{Dashboard, "/api/dashboard?env=yok", true},
		{Dashboard, "/api/dashboard?env=PROD", true},
		{Dashboard, "/api/dashboard?env=sandbox", false},
		{LiteLLM, "/api/litellm?env=sandbox", false},
		{Dashboard, "/api/dashboard?env=prod&env=prod2", true},
		{Insight, "/api/insight?env=prod", true}, // no Thanos there
		{History, "/api/history?env=sandbox&namespace=a&deployment=b", true},
	}
	for _, c := range cases {
		rec := serve(set.Handler(c.route), c.target, c.editor)
		if rec.Code != http.StatusNotFound || rec.Body.String() != unknownRoute.Body.String() || rec.Header().Get("Content-Type") != unknownRoute.Header().Get("Content-Type") {
			t.Errorf("%s (editor %t): %d %q", c.target, c.editor, rec.Code, rec.Body)
		}
	}
}

func TestEnvironmentsList(t *testing.T) {
	set := testSet()
	list := func(editor bool) string {
		rec := serve(set, "/api/environments", editor)
		if rec.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %s", rec.Code, rec.Body)
		}
		var got []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(got)
		return string(out)
	}
	if got, want := list(true), `[{"default":true,"id":"prod2","name":"Prod2 (UAT)"},{"default":false,"id":"prod","name":"Prod"},{"default":false,"editorsOnly":true,"id":"sandbox","name":"Sandbox"}]`; got != want {
		t.Errorf("editor: %s", got)
	}
	// a manager or viewer never sees the editors-only environment, nor the key
	if got := list(false); strings.Contains(got, "editorsOnly") || strings.Contains(got, "sandbox") {
		t.Errorf("viewer sees an editors-only trace: %s", got)
	}
	if got, want := list(false), `[{"default":true,"id":"prod2","name":"Prod2 (UAT)"},{"default":false,"id":"prod","name":"Prod"}]`; got != want {
		t.Errorf("viewer: %s", got)
	}
	if rec := serve(set, "/api/environments/prod", true); rec.Code != http.StatusNotFound {
		t.Errorf("a sub-path: %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/environments", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	set.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", rec.Code)
	}
}

func TestPagesAndShareViews(t *testing.T) {
	set := testSet()
	envs, defaultID := set.Pages()
	if defaultID != "prod2" || len(envs) != 3 || envs[2].ID != "sandbox" || !envs[2].EditorsOnly || envs[1].Name != "Prod" {
		t.Fatalf("pages envs = %+v, default %q", envs, defaultID)
	}
	for _, id := range []string{"yok", "sandbox"} {
		if _, ok := set.ShareViews(id); ok {
			t.Errorf("%s has share views: an unknown or editors-only environment never leaves the app", id)
		}
	}
	if d := set.MailData("sandbox", 7, time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)); d.Window.To != "2026-12-17" || len(d.Latency) != 0 {
		t.Errorf("an editors-only environment's mail data: %+v", d)
	}
	// a link pinned to prod reads prod's (here absent) insight and report, never the default's
	views, ok := set.ShareViews("prod")
	if !ok || views.Dashboard == nil || views.Insight != nil || views.Report != nil {
		t.Errorf("prod views: %t %+v", ok, views)
	}
}

// A mail of an unknown environment names its days and holds no figures:
// never another environment's.
func TestMailDataOfAnUnknownEnvironment(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	d := testSet().MailData("yok", 7, now)
	if d.Window.From != "2026-12-11" || d.Window.To != "2026-12-17" {
		t.Fatalf("window = %+v", d.Window)
	}
	if len(d.Latency) != 0 {
		t.Fatalf("data = %+v", d)
	}
}

// Where midnight is skipped (Cuba, 8 March 2026), the day after it still
// names the short day as yesterday.
func TestMailDataDaysWhereMidnightIsSkipped(t *testing.T) {
	havana, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Skip(err)
	}
	set := testSet()
	set.location = havana
	d := set.MailData("yok", 2, time.Date(2026, 3, 9, 0, 30, 0, 0, havana))
	if d.Window.From != "2026-03-07" || d.Window.To != "2026-03-08" {
		t.Fatalf("window = %+v", d.Window)
	}
}
