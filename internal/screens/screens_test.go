package screens

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const validFile = `{
  "version": 1,
  "metrics": [
    {"id": "queue", "title": "Bekleyen istek", "unit": "istek", "view": "table", "label": "namespace", "query": "sum by (namespace) (vllm:num_requests_waiting)"}
  ],
  "screens": [
    {"id": "kredi", "title": "Kredi Ekibi", "audience": "manager", "namespaces": ["kredi-skor"],
     "widgets": [{"widget": "kpi-models-serving"}, {"widget": "metric", "width": "half", "options": {"metric": "queue", "limit": 5}}]}
  ]
}`

func TestParseAcceptsAValidFile(t *testing.T) {
	screens, metrics, skipped, err := Parse([]byte(validFile))
	if err != nil || len(skipped) != 0 {
		t.Fatalf("err %v, skipped %v", err, skipped)
	}
	if len(screens) != 1 || len(screens[0].Widgets) != 2 || screens[0].Widgets[1].Options["metric"] != "queue" {
		t.Fatalf("screens = %+v", screens)
	}
	if len(metrics) != 1 || metrics[0].Query == "" || metrics[0].Label != "namespace" {
		t.Fatalf("metrics = %+v", metrics)
	}
}

// One bad entry is skipped with a reason; the others still load.
func TestParseSkipsBadEntries(t *testing.T) {
	screen := func(body string) string { return `{"version":1,"screens":[` + body + `]}` }
	ok := `{"id":"ok","title":"Tamam","audience":"mlops","widgets":[{"widget":"a"}]}`
	for name, bad := range map[string]string{
		"id pattern":      `{"id":"Bad Id","title":"x","audience":"mlops","widgets":[{"widget":"a"}]}`,
		"duplicate id":    ok,
		"empty title":     `{"id":"a","title":"","audience":"mlops","widgets":[{"widget":"a"}]}`,
		"long title":      `{"id":"a","title":"` + strings.Repeat("x", 61) + `","audience":"mlops","widgets":[{"widget":"a"}]}`,
		"control char":    `{"id":"a","title":"x\ny","audience":"mlops","widgets":[{"widget":"a"}]}`,
		"audience":        `{"id":"a","title":"x","audience":"admin","widgets":[{"widget":"a"}]}`,
		"no widgets":      `{"id":"a","title":"x","audience":"mlops","widgets":[]}`,
		"namespace":       `{"id":"a","title":"x","audience":"mlops","namespaces":["Bad_NS"],"widgets":[{"widget":"a"}]}`,
		"width":           `{"id":"a","title":"x","audience":"mlops","widgets":[{"widget":"a","width":"huge"}]}`,
		"nested option":   `{"id":"a","title":"x","audience":"mlops","widgets":[{"widget":"a","options":{"type":{"html":"<b>"}}}]}`,
		"long option":     `{"id":"a","title":"x","audience":"mlops","widgets":[{"widget":"a","options":{"type":"` + strings.Repeat("x", 101) + `"}}]}`,
		"unknown field":   `{"id":"a","title":"x","audience":"mlops","widgets":[{"widget":"a"}],"html":"<script>"}`,
		"query on screen": `{"id":"a","title":"x","audience":"mlops","widgets":[{"widget":"a","query":"up"}]}`,
		"not an object":   `"text"`,
	} {
		screens, _, skipped, err := Parse([]byte(screen(ok + "," + bad)))
		if err != nil || len(screens) != 1 || screens[0].ID != "ok" || len(skipped) != 1 {
			t.Errorf("%s: screens %v, skipped %v, err %v; want only the good screen and one reason", name, screens, skipped, err)
		}
	}
	for name, bad := range map[string]string{
		"no query":   `{"id":"m","title":"x","view":"kpi"}`,
		"long query": `{"id":"m","title":"x","view":"kpi","query":"` + strings.Repeat("x", 1001) + `"}`,
		"view":       `{"id":"m","title":"x","view":"pie","query":"up"}`,
		"label":      `{"id":"m","title":"x","view":"table","query":"up","label":"a b"}`,
	} {
		if _, metrics, skipped, err := Parse([]byte(`{"version":1,"metrics":[` + bad + `]}`)); err != nil || len(metrics) != 0 || len(skipped) != 1 {
			t.Errorf("metric %s: metrics %v, skipped %v, err %v", name, metrics, skipped, err)
		}
	}
}

func TestParseRejectsTheWholeFile(t *testing.T) {
	many := `{"version":1,"screens":[` + strings.TrimSuffix(strings.Repeat(`{},`, maxScreens+1), ",") + `]}`
	for name, data := range map[string]string{
		"not json": `{`, "version": `{"version":2}`, "unknown top field": `{"version":1,"scripts":[]}`,
		"trailing data": `{"version":1} {}`, "too many screens": many,
	} {
		if _, _, _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The query stays on the server; a failed refresh keeps the last good screens.
func TestSourceServesScreensWithoutQueries(t *testing.T) {
	content, fail := validFile, false
	source := NewSource(func(context.Context, string) ([]byte, error) {
		if fail {
			return nil, errors.New("fetch failed")
		}
		return []byte(content), nil
	}, "screens.json", time.Minute, true)
	source.refresh(context.Background())

	rec := httptest.NewRecorder()
	source.Handler(nil, nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"enabled":true`) || !strings.Contains(body, `"id":"kredi"`) || !strings.Contains(body, `"view":"table"`) {
		t.Fatalf("status %d: %s", rec.Code, body)
	}
	if strings.Contains(body, "vllm:") || strings.Contains(body, "query") {
		t.Fatalf("the PromQL query reached the browser: %s", body)
	}
	post := httptest.NewRecorder()
	source.Handler(nil, nil, nil).ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/screens", strings.NewReader(validFile)))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status %d", post.Code)
	}

	// the custom metric a manager screen shows is the one a viewer may be sent
	if ids := source.ManagerMetrics(nil); len(ids) != 1 || !ids["queue"] {
		t.Fatalf("manager metrics = %v", ids)
	}

	fail = true
	source.refresh(context.Background())
	if snapshot := source.Snapshot(); len(snapshot.Screens) != 1 || snapshot.Health.State != "degraded" {
		t.Fatalf("after a failed refresh: %+v", snapshot)
	}
	if off := NewSource(nil, "", time.Minute, false).Snapshot(); off.Enabled || off.Screens == nil || off.Health.State != "ready" {
		t.Fatalf("off = %+v", off)
	}
}

// The example shipped in deploy/ must stay valid.
func TestExampleFileIsValid(t *testing.T) {
	data, err := os.ReadFile("../../deploy/screens.example.json")
	if err != nil {
		t.Fatal(err)
	}
	screens, metrics, skipped, err := Parse(data)
	if err != nil || len(skipped) != 0 || len(screens) != 2 || len(metrics) != 2 {
		t.Fatalf("screens %d, metrics %d, skipped %v, err %v", len(screens), len(metrics), skipped, err)
	}
}

// Security review N-01, N-05, N-06: custom metrics are off unless the installer
// turns them on; skip reasons and option numbers are bounded.
func TestCustomMetricsAreOffByDefaultAndReasonsAreBounded(t *testing.T) {
	source := NewSource(func(context.Context, string) ([]byte, error) { return []byte(validFile), nil }, "screens.json", time.Minute, false)
	source.refresh(context.Background())
	snapshot := source.Snapshot()
	if len(snapshot.Metrics) != 0 || len(snapshot.Screens) != 1 || !strings.Contains(snapshot.Health.Error, "CUSTOM_METRICS") {
		t.Fatalf("snapshot = %+v", snapshot)
	}

	long := strings.Repeat("x", 100_000)
	_, _, skipped, err := Parse([]byte(`{"version":1,"screens":[{"id":"` + long + `\nforged line","title":"x","audience":"mlops","widgets":[{"widget":"a"}]},` +
		`{"id":"a","title":"x","audience":"mlops","widgets":[{"widget":"a","options":{"limit":1e308}}]}]}`))
	if err != nil || len(skipped) != 2 || len(skipped[0]) > 200 || strings.Contains(skipped[0], "\n") || !strings.Contains(skipped[1], "out of range") {
		t.Fatalf("skipped = %d entries, first %d bytes, err %v", len(skipped), len(skipped[0]), err)
	}
}

// A viewer is sent only the screens made for managers.
func TestViewerGetsManagerScreensOnly(t *testing.T) {
	file := `{"version":1,"screens":[
		{"id":"yonetim","title":"Yönetim","audience":"manager","widgets":[{"widget":"a"}]},
		{"id":"ops","title":"Operasyon","audience":"mlops","widgets":[{"widget":"a"}]},
		{"id":"Bozuk Kimlik","title":"x","audience":"mlops","widgets":[{"widget":"a"}]}]}`
	source := NewSource(func(context.Context, string) ([]byte, error) { return []byte(file), nil }, "screens.json", time.Minute, false)
	source.refresh(context.Background())
	for editor, want := range map[bool][2]bool{true: {true, true}, false: {false, false}} { // {the mlops screen, the skip reasons}
		rec := httptest.NewRecorder()
		source.Handler(func(*http.Request) bool { return editor }, nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
		body := rec.Body.String()
		if !strings.Contains(body, `"id":"yonetim"`) || strings.Contains(body, `"id":"ops"`) != want[0] || strings.Contains(body, "skipped") != want[1] {
			t.Errorf("editor %v: %s", editor, body)
		}
	}
}

// The manager pages are edited by a shared screen that names the page it
// replaces. Only a manager page can be named, only by a manager screen, and
// by one screen: what managers see must not depend on which entry wins.
func TestScreenMayReplaceAManagerPage(t *testing.T) {
	file := func(body string) []byte { return []byte(`{"version":1,"screens":[` + body + `]}`) }
	edited := `{"id":"kapasite-yeni","title":"Kapasite","audience":"manager","replaces":"exec-capacity","widgets":[{"widget":"kpi-gpu-total"}]}`
	screens, _, skipped, err := Parse(file(edited))
	if err != nil || len(skipped) != 0 || len(screens) != 1 || screens[0].Replaces != "exec-capacity" {
		t.Fatalf("screens %+v, skipped %v, err %v", screens, skipped, err)
	}
	for name, bad := range map[string]string{
		"an MLOps page":       `{"id":"a","title":"x","audience":"manager","replaces":"overview","widgets":[{"widget":"a"}]}`,
		"the LiteLLM page":    `{"id":"a","title":"x","audience":"manager","replaces":"litellm","widgets":[{"widget":"a"}]}`,
		"another screen":      `{"id":"a","title":"x","audience":"manager","replaces":"kapasite-yeni","widgets":[{"widget":"a"}]}`,
		"by an MLOps screen":  `{"id":"a","title":"x","audience":"mlops","replaces":"exec","widgets":[{"widget":"a"}]}`,
		"the same page twice": `{"id":"a","title":"x","audience":"manager","replaces":"exec-capacity","widgets":[{"widget":"a"}]}`,
		"not text":            `{"id":"a","title":"x","audience":"manager","replaces":["exec"],"widgets":[{"widget":"a"}]}`,
	} {
		screens, _, skipped, err := Parse(file(edited + "," + bad))
		if err != nil || len(screens) != 1 || screens[0].ID != "kapasite-yeni" || len(skipped) != 1 {
			t.Errorf("%s: screens %+v, skipped %v, err %v", name, screens, skipped, err)
		}
	}
	// a viewer is sent the screen that replaces a manager page, with the page it replaces
	source := NewSource(func(context.Context, string) ([]byte, error) { return file(edited), nil }, "screens.json", time.Minute, false)
	source.refresh(context.Background())
	rec := httptest.NewRecorder()
	source.Handler(func(*http.Request) bool { return false }, nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
	if body := rec.Body.String(); !strings.Contains(body, `"replaces":"exec-capacity"`) {
		t.Errorf("viewer: %s", body)
	}
}

// groupFile has one screen for everyone and one for the members of risk-ekibi
// and analitik-ekibi; each shows its own custom metric.
const groupFile = `{"version":1,
 "metrics":[
  {"id":"genel","title":"Genel","view":"bar","label":"namespace","query":"up"},
  {"id":"gizli","title":"Gizli","view":"bar","label":"namespace","query":"up"}],
 "screens":[
  {"id":"herkes","title":"Herkes","audience":"manager","widgets":[{"widget":"metric","options":{"metric":"genel"}}]},
  {"id":"risk","title":"Risk","audience":"manager","groups":["risk-ekibi","analitik-ekibi"],"widgets":[{"widget":"metric","options":{"metric":"gizli"}}]},
  {"id":"ops","title":"Operasyon","audience":"mlops","groups":["yonetim"],"widgets":[{"widget":"a"}]}]}`

func groupSource(t *testing.T) *Source {
	t.Helper()
	source := NewSource(func(context.Context, string) ([]byte, error) { return []byte(groupFile), nil }, "screens.json", time.Minute, true)
	source.refresh(context.Background())
	if got := source.Snapshot(); len(got.Screens) != 3 || len(got.Metrics) != 2 {
		t.Fatalf("snapshot = %+v", got)
	}
	return source
}

// An editor sees every screen with its groups; a viewer sees the screens for
// everyone and those of a group they are in, never the group names.
func TestScreensWithGroupsGoOnlyToMembersAndEditors(t *testing.T) {
	source := groupSource(t)
	get := func(editor bool, groups ...string) string {
		rec := httptest.NewRecorder()
		source.Handler(func(*http.Request) bool { return editor }, func(*http.Request) []string { return groups }, nil).
			ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
		return rec.Body.String()
	}
	if body := get(true); !strings.Contains(body, `"groups":["risk-ekibi","analitik-ekibi"]`) || !strings.Contains(body, `"id":"risk"`) || !strings.Contains(body, `"id":"ops"`) {
		t.Errorf("editor: %s", body)
	}
	member := get(false, "system:authenticated", "analitik-ekibi")
	if !strings.Contains(member, `"id":"risk"`) || !strings.Contains(member, `"id":"herkes"`) || strings.Contains(member, `"id":"ops"`) || strings.Contains(member, "groups") {
		t.Errorf("member viewer: %s", member)
	}
	other := get(false, "system:authenticated", "yonetim")
	if !strings.Contains(other, `"id":"herkes"`) || strings.Contains(other, `"id":"risk"`) {
		t.Errorf("non-member viewer: %s", other)
	}
	for _, body := range []string{member, other, get(false)} {
		if strings.Contains(body, "risk-ekibi") || strings.Contains(body, "analitik-ekibi") || strings.Contains(body, "yonetim") {
			t.Errorf("a viewer was sent a group name: %s", body)
		}
	}
	// stripping the groups for a viewer must not touch the shared snapshot
	if got := source.Snapshot().Screens[1].Groups; len(got) != 2 {
		t.Errorf("the snapshot lost its groups: %v", got)
	}
	// a handler without a groups function sends a viewer only what is for everyone
	rec := httptest.NewRecorder()
	source.Handler(func(*http.Request) bool { return false }, nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
	if body := rec.Body.String(); strings.Contains(body, `"id":"risk"`) || !strings.Contains(body, `"id":"herkes"`) {
		t.Errorf("no groups function: %s", body)
	}
}

// A metric of a published screen the viewer sees (extra) is defined for them too.
func TestExtraMetricsAreSentToTheViewer(t *testing.T) {
	source := groupSource(t)
	rec := httptest.NewRecorder()
	source.Handler(func(*http.Request) bool { return false }, nil, func(*http.Request) map[string]bool { return map[string]bool{"gizli": true} }).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
	if body := rec.Body.String(); !strings.Contains(body, `"id":"gizli"`) || !strings.Contains(body, `"id":"genel"`) || strings.Contains(body, `"id":"risk"`) {
		t.Errorf("viewer with a published metric: %s", body)
	}
}

// The metrics a viewer may be sent follow the screens the viewer may see.
func TestManagerMetricsFollowTheViewersGroups(t *testing.T) {
	source := groupSource(t)
	if ids := source.ManagerMetrics([]string{"yonetim"}); len(ids) != 1 || !ids["genel"] {
		t.Errorf("non-member: %v", ids)
	}
	if ids := source.ManagerMetrics(nil); len(ids) != 1 || !ids["genel"] {
		t.Errorf("no groups: %v", ids)
	}
	if ids := source.ManagerMetrics([]string{"risk-ekibi"}); len(ids) != 2 || !ids["genel"] || !ids["gizli"] {
		t.Errorf("member: %v", ids)
	}
}

func TestScreenWithBadGroupsIsSkipped(t *testing.T) {
	quoted := func(names ...string) string {
		out, _ := json.Marshal(names)
		return string(out)
	}
	var many []string
	for i := 0; i <= maxGroups; i++ {
		many = append(many, fmt.Sprintf("grup-%d", i))
	}
	for name, groups := range map[string]string{
		"too many":   quoted(many...),
		"star":       quoted("*"),
		"star among": quoted("yonetim", "*"),
		"control":    quoted("risk\nekibi"),
		"invisible":  quoted("risk\u200bekibi"),
		"too long":   quoted(strings.Repeat("x", 254)),
		"empty":      quoted(""),
		"spaces":     quoted(" yonetim"),
		"duplicate":  quoted("yonetim", "yonetim"),
	} {
		file := `{"version":1,"screens":[{"id":"a","title":"x","audience":"manager","groups":` + groups + `,"widgets":[{"widget":"a"}]}]}`
		if screens, _, skipped, err := Parse([]byte(file)); err != nil || len(screens) != 0 || len(skipped) != 1 {
			t.Errorf("%s: screens %v, skipped %v, err %v", name, screens, skipped, err)
		}
	}
	file := `{"version":1,"screens":[{"id":"a","title":"x","audience":"manager","groups":` + quoted(many[:maxGroups]...) + `,"widgets":[{"widget":"a"}]}]}`
	if screens, _, skipped, err := Parse([]byte(file)); err != nil || len(screens) != 1 || len(skipped) != 0 {
		t.Errorf("%d groups: screens %v, skipped %v, err %v", maxGroups, screens, skipped, err)
	}
}

// The bar view reads the same series as the table; the two new manager pages
// can be replaced like the others.
func TestBarViewAndTheNewManagerPagesAreAccepted(t *testing.T) {
	file := `{"version":1,"metrics":[{"id":"m","title":"x","view":"bar","query":"up"}],"screens":[
		{"id":"a","title":"x","audience":"manager","replaces":"exec-inventory","widgets":[{"widget":"a"}]},
		{"id":"b","title":"x","audience":"manager","replaces":"exec-teams","widgets":[{"widget":"a"}]}]}`
	screens, metrics, skipped, err := Parse([]byte(file))
	if err != nil || len(skipped) != 0 || len(screens) != 2 || len(metrics) != 1 || metrics[0].View != "bar" {
		t.Fatalf("screens %v, metrics %v, skipped %v, err %v", screens, metrics, skipped, err)
	}
}

// A viewer is sent the definitions of only the metrics the screens sent to
// them show: not one used only by another group's screen.
func TestViewerGetsOnlyTheMetricDefinitionsOfItsScreens(t *testing.T) {
	source := groupSource(t)
	get := func(editor bool, groups []string) string {
		rec := httptest.NewRecorder()
		source.Handler(func(*http.Request) bool { return editor }, func(*http.Request) []string { return groups }, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
		return rec.Body.String()
	}
	if body := get(false, []string{"yonetim"}); !strings.Contains(body, `"id":"genel"`) || strings.Contains(body, `"id":"gizli"`) {
		t.Errorf("non-member: %s", body)
	}
	if body := get(false, []string{"risk-ekibi"}); !strings.Contains(body, `"id":"gizli"`) {
		t.Errorf("member: %s", body)
	}
	if body := get(true, nil); !strings.Contains(body, `"id":"gizli"`) || !strings.Contains(body, `"id":"genel"`) {
		t.Errorf("editor: %s", body)
	}
}

// The card options the UI reads are accepted (their values it checks itself); other names are not.
func TestWidgetOptionNames(t *testing.T) {
	ok := []Widget{{Widget: "period-metric", Width: "half", Options: map[string]any{"metric": "requests", "view": "columns", "limit": 5.0}},
		{Widget: "period-trend", Options: map[string]any{"view": "line"}}}
	if err := CheckWidgets(ok); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"charts", "Chart", "html", "onclick"} {
		if CheckWidgets([]Widget{{Widget: "period-metric", Options: map[string]any{name: "line"}}}) == nil {
			t.Errorf("option %q accepted", name)
		}
	}
}

// "chart" and "measure" were option names of 0.0.52 before its release. They
// stay refused: 0.0.51 refuses every option name but its five and sets the
// whole pages.json aside, so a page saved with a new name is lost on a
// rollback (internal/pages TestAttackRollbackTo0051ReadsPagesJSON). A new card
// setting reuses view or metric instead.
func TestNoOptionNameBeyond0051(t *testing.T) {
	for _, name := range []string{"chart", "measure"} {
		if CheckWidgets([]Widget{{Widget: "period-metric", Options: map[string]any{name: "requests"}}}) == nil {
			t.Errorf("option %q accepted: a rollback to 0.0.51 would set pages.json aside", name)
		}
	}
	if len(optionNames) != 5 {
		t.Errorf("option names %v: 0.0.51 knows type, limit, range, metric and view only", optionNames)
	}
}
