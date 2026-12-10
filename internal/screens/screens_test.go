package screens

import (
	"context"
	"errors"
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
	source.Handler(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"enabled":true`) || !strings.Contains(body, `"id":"kredi"`) || !strings.Contains(body, `"view":"table"`) {
		t.Fatalf("status %d: %s", rec.Code, body)
	}
	if strings.Contains(body, "vllm:") || strings.Contains(body, "query") {
		t.Fatalf("the PromQL query reached the browser: %s", body)
	}
	post := httptest.NewRecorder()
	source.Handler(nil).ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/screens", strings.NewReader(validFile)))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status %d", post.Code)
	}

	// the custom metric a manager screen shows is the one a viewer may be sent
	if ids := source.ManagerMetrics(); len(ids) != 1 || !ids["queue"] {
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
		source.Handler(func(*http.Request) bool { return editor }).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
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
	source.Handler(func(*http.Request) bool { return false }).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/screens", nil))
	if body := rec.Body.String(); !strings.Contains(body, `"replaces":"exec-capacity"`) {
		t.Errorf("viewer: %s", body)
	}
}
