package pages

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"monitor/internal/screens"
)

// roleOf takes the role from a test header, as access.Checker.Role would from groups.
func roleOf(r *http.Request) string { return r.Header.Get("Test-Role") }

func write(method, id, role, body string) *http.Request {
	r := httptest.NewRequest(method, "https://izleme.example/api/pages/"+id, strings.NewReader(body))
	r.Header.Set("Test-Role", role)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(csrfHeader, "1")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Origin", "https://izleme.example")
	r.Header.Set("X-Forwarded-User", "ayse")
	return r
}

// groupsOf takes the OpenShift groups from a test header, comma separated.
func groupsOf(r *http.Request) []string {
	if g := r.Header.Get("Test-Groups"); g != "" {
		return strings.Split(g, ",")
	}
	return nil
}

// shared is what the shared screens file holds in these tests.
func shared() screens.Snapshot {
	return screens.Snapshot{
		Screens: []screens.Screen{{ID: "rag-ekibi", Title: "RAG", Audience: "manager", Widgets: []screens.Widget{{Widget: "a"}}}},
		Metrics: []screens.Metric{{ID: "gpu-by-team", Title: "GPU", View: "bar", Query: "sum(x)"}, {ID: "gizli-metrik", Title: "Gizli", View: "kpi", Query: "sum(y)"}},
	}
}

func serve(s *Store, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Handler(roleOf, groupsOf, shared).ServeHTTP(rec, r)
	return rec
}

func get(t *testing.T, s *Store, role string) (editable bool, pages map[string]map[string]any) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/pages", nil)
	r.Header.Set("Test-Role", role)
	rec := serve(s, r)
	var out struct {
		Editable bool                      `json:"editable"`
		Pages    map[string]map[string]any `json:"pages"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	return out.Editable, out.Pages
}

const body = `{"widgets":[{"widget":"highlights"},{"widget":"team-bars","width":"half","options":{"limit":6}}],"roles":["manager"]}`

func TestSaveResetAndReload(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if rec := serve(s, write(http.MethodPut, "exec", "editor", body)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body)
	}
	// roles only: the page keeps its built-in widgets
	if rec := serve(s, write(http.MethodPut, "exec-teams", "editor", `{"roles":[]}`)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT roles only = %d %s", rec.Code, rec.Body)
	}
	info, err := os.Stat(filepath.Join(dir, fileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", info, err)
	}
	// a new start reads what was saved
	s = Open(dir)
	editable, pages := get(t, s, "editor")
	if !editable || len(pages) != len(ids) || len(pages["exec"]["widgets"].([]any)) != 2 ||
		pages["exec-teams"]["widgets"] != nil || len(pages["exec-teams"]["roles"].([]any)) != 0 || len(pages["exec-usage"]["roles"].([]any)) != 2 {
		t.Fatalf("editor GET = %v %v", editable, pages)
	}
	if rec := serve(s, write(http.MethodDelete, "exec", "editor", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body)
	}
	if _, pages = get(t, Open(dir), "editor"); pages["exec"]["widgets"] != nil {
		t.Fatalf("after DELETE: %v", pages["exec"])
	}
}

func TestGetIsFilteredByRole(t *testing.T) {
	s := Open(t.TempDir())
	serve(s, write(http.MethodPut, "exec", "editor", body))                         // managers only
	serve(s, write(http.MethodPut, "exec-teams", "editor", `{"roles":[]}`))         // editors only
	serve(s, write(http.MethodPut, "exec-usage", "editor", `{"roles":["viewer"]}`)) // viewers only
	for role, want := range map[string][]string{
		"manager": {"exec", "exec-capacity", "exec-inventory"},
		"viewer":  {"exec-usage", "exec-capacity", "exec-inventory"},
		"":        {},
	} {
		_, pages := get(t, s, role)
		if len(pages) != len(want) {
			t.Errorf("%s gets %v", role, pages)
		}
		for _, id := range want {
			page, found := pages[id]
			if _, hasRoles := page["roles"]; !found || hasRoles {
				t.Errorf("%s: page %s = %v (found %v)", role, id, page, found)
			}
		}
	}
	if _, pages := get(t, s, "manager"); len(pages["exec"]["widgets"].([]any)) != 2 {
		t.Errorf("manager does not get the edited widgets: %v", pages["exec"])
	}
}

func TestWritesAreGuarded(t *testing.T) {
	s := Open(t.TempDir())
	for name, tc := range map[string]struct {
		r    func() *http.Request
		want int
	}{
		"viewer":         {func() *http.Request { return write(http.MethodPut, "exec", "viewer", body) }, http.StatusForbidden},
		"manager":        {func() *http.Request { return write(http.MethodPut, "exec", "manager", body) }, http.StatusForbidden},
		"manager delete": {func() *http.Request { return write(http.MethodDelete, "exec", "manager", "") }, http.StatusForbidden},
		"no role":        {func() *http.Request { return write(http.MethodDelete, "exec", "", "") }, http.StatusForbidden},
		"no csrf header": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Del(csrfHeader)
			return r
		}, http.StatusForbidden},
		"wrong csrf value": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Set(csrfHeader, "true")
			return r
		}, http.StatusForbidden},
		"cross-site": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			return r
		}, http.StatusForbidden},
		"same-site": {func() *http.Request {
			r := write(http.MethodDelete, "exec", "editor", "")
			r.Header.Set("Sec-Fetch-Site", "same-site")
			return r
		}, http.StatusForbidden},
		"other origin": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Set("Origin", "https://kotu.example")
			return r
		}, http.StatusForbidden},
		"null origin": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Set("Origin", "null")
			return r
		}, http.StatusForbidden},
		"no fetch headers": {func() *http.Request { // an older browser or a script: the custom header is enough
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Del("Origin")
			r.Header.Del("Sec-Fetch-Site")
			return r
		}, http.StatusNoContent},
		"unknown page": {func() *http.Request { return write(http.MethodPut, "exec-reliability", "editor", body) }, http.StatusNotFound},
		"nested id":    {func() *http.Request { return write(http.MethodDelete, "exec/x", "editor", "") }, http.StatusNotFound},
		"empty id":     {func() *http.Request { return write(http.MethodDelete, "", "editor", "") }, http.StatusNotFound},
		"post":         {func() *http.Request { return write(http.MethodPost, "exec", "editor", body) }, http.StatusMethodNotAllowed},
		"get one":      {func() *http.Request { return write(http.MethodGet, "exec", "editor", "") }, http.StatusMethodNotAllowed},
		"text body": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Set("Content-Type", "text/plain")
			return r
		}, http.StatusUnsupportedMediaType},
		"no type": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Del("Content-Type")
			return r
		}, http.StatusUnsupportedMediaType},
		"type with utf8": {func() *http.Request {
			r := write(http.MethodPut, "exec", "editor", body)
			r.Header.Set("Content-Type", "application/json; charset=utf-8")
			return r
		}, http.StatusNoContent},
		"too large": {func() *http.Request {
			return write(http.MethodPut, "exec", "editor", `{"roles":[],"widgets":[{"widget":"a","options":{"type":"`+strings.Repeat("x", maxBody)+`"}}]}`)
		}, http.StatusRequestEntityTooLarge},
		"unknown field": {func() *http.Request { return write(http.MethodPut, "exec", "editor", `{"roles":[],"title":"x"}`) }, http.StatusBadRequest},
		"no roles":      {func() *http.Request { return write(http.MethodPut, "exec", "editor", `{"widgets":[{"widget":"a"}]}`) }, http.StatusBadRequest},
		"null roles":    {func() *http.Request { return write(http.MethodPut, "exec", "editor", `{"roles":null}`) }, http.StatusBadRequest},
		"editor role":   {func() *http.Request { return write(http.MethodPut, "exec", "editor", `{"roles":["editor"]}`) }, http.StatusBadRequest},
		"role twice":    {func() *http.Request { return write(http.MethodPut, "exec", "editor", `{"roles":["viewer","viewer"]}`) }, http.StatusBadRequest},
		"empty widgets": {func() *http.Request { return write(http.MethodPut, "exec", "editor", `{"widgets":[],"roles":[]}`) }, http.StatusBadRequest},
		"bad widget id": {func() *http.Request {
			return write(http.MethodPut, "exec", "editor", `{"widgets":[{"widget":"A B"}],"roles":[]}`)
		}, http.StatusBadRequest},
		"bad option": {func() *http.Request {
			return write(http.MethodPut, "exec", "editor", `{"widgets":[{"widget":"a","options":{"query":"up"}}],"roles":[]}`)
		}, http.StatusBadRequest},
		"two values": {func() *http.Request { return write(http.MethodPut, "exec", "editor", `{"roles":[]}{"roles":[]}`) }, http.StatusBadRequest},
		"not json":   {func() *http.Request { return write(http.MethodPut, "exec", "editor", `roles`) }, http.StatusBadRequest},
		"too many widget": {func() *http.Request {
			return write(http.MethodPut, "exec", "editor", `{"widgets":[`+strings.Repeat(`{"widget":"a"},`, 40)+`{"widget":"a"}],"roles":[]}`)
		}, http.StatusBadRequest},
	} {
		if rec := serve(s, tc.r()); rec.Code != tc.want {
			t.Errorf("%s: %d, want %d (%s)", name, rec.Code, tc.want, rec.Body)
		}
	}
	// nothing refused reached the file
	_, pages := get(t, s, "editor")
	if w := pages["exec"]["widgets"].([]any); len(w) != 2 {
		t.Fatalf("exec = %v", pages["exec"])
	}
	// GET /api/pages is the one read; any other method there is refused
	r := write(http.MethodPut, "", "editor", body)
	r.URL.Path = "/api/pages"
	if rec := serve(s, r); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT /api/pages = %d", rec.Code)
	}
}

func TestEditingIsOffWithoutADirectory(t *testing.T) {
	s := Open("")
	if editable, pages := get(t, s, "editor"); editable || len(pages) != len(ids) {
		t.Fatalf("GET = %v %v", editable, pages)
	}
	if rec := serve(s, write(http.MethodPut, "exec", "editor", body)); rec.Code != http.StatusConflict {
		t.Fatalf("PUT = %d", rec.Code)
	}
}

func TestABadFileIsSetAsideNotOverwritten(t *testing.T) {
	for name, content := range map[string]string{
		"not json":     `{"version":1,"pages":{"exec":`,
		"unknown page": `{"version":1,"pages":{"gizli":{"roles":[]}}}`,
		"bad role":     `{"version":1,"pages":{"exec":{"roles":["herkes"]}}}`,
		"no roles":     `{"version":1,"pages":{"exec":{"widgets":[{"widget":"a"}]}}}`,
		"version":      `{"version":2,"pages":{}}`,
		"extra field":  `{"version":1,"pages":{},"owner":"x"}`,
		"too large":    `{"version":1,"pages":{}}` + strings.Repeat(" ", maxFile),
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, fileName)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		s := Open(dir)
		editable, pages := get(t, s, "editor")
		if !editable || pages["exec"]["widgets"] != nil {
			t.Errorf("%s: %v %v", name, editable, pages)
		}
		if bad, _ := filepath.Glob(path + ".bad-*"); len(bad) != 1 {
			t.Errorf("%s: set aside = %v", name, bad)
		} else if data, _ := os.ReadFile(bad[0]); string(data) != content {
			t.Errorf("%s: the bad file's content was lost", name)
		}
	}
	// a file that is in the way and cannot be read turns editing off
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, fileName), 0o700); err != nil {
		t.Fatal(err)
	}
	if editable, _ := get(t, Open(dir), "editor"); editable {
		t.Fatal("editable while pages.json cannot be read")
	}
}

func TestAuditLineNamesTheWriteNotTheBody(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	s := Open(t.TempDir())
	serve(s, write(http.MethodPut, "exec", "editor", `{"widgets":[{"widget":"gizli-kart"}],"roles":["viewer"]}`))
	serve(s, write(http.MethodDelete, "exec", "editor", ""))
	serve(s, write(http.MethodDelete, "exec", "viewer", "")) // refused: no audit line
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, `"gizli-grup"`, "gpu-by-team")))
	serve(s, write(http.MethodDelete, "screens/ekran", "editor", ""))
	got := buf.String()
	if strings.Count(got, "audit:") != 4 || !strings.Contains(got, `user "ayse" published screen ekran (2 widgets, roles ["viewer"], 1 groups)`) ||
		!strings.Contains(got, `user "ayse" unpublished screen ekran`) || strings.Contains(got, "gizli-grup") || !strings.Contains(got, `user "ayse" saved page exec (1 widgets`) ||
		!strings.Contains(got, `user "ayse" reset page exec`) || strings.Contains(got, "gizli-kart") {
		t.Fatalf("log = %s", got)
	}
}

// Writes are one at a time: concurrent saves of different pages all land.
func TestConcurrentWritesAreNotLost(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	done := make(chan int)
	for _, id := range ids {
		go func() { done <- serve(s, write(http.MethodPut, id, "editor", `{"roles":["viewer"]}`)).Code }()
	}
	for range ids {
		if code := <-done; code != http.StatusNoContent {
			t.Fatalf("PUT = %d", code)
		}
	}
	if _, pages := get(t, Open(dir), "manager"); len(pages) != 0 {
		t.Fatalf("a write was lost: manager still sees %v", pages)
	}
}

// screen is a published screen's PUT body.
func screen(id, audience, roles, groups, metric string) string {
	return `{"id":"` + id + `","title":"Ekran ` + id + `","audience":"` + audience + `","roles":[` + roles + `],"groups":[` + groups + `],` +
		`"widgets":[{"widget":"inventory"},{"widget":"metric","options":{"metric":"` + metric + `"}}]}`
}

// seen lists the published screens GET /api/pages sends a user, and whether any carries roles or groups.
func seen(t *testing.T, s *Store, role, groups string) (ids []string, leaked bool) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/pages", nil)
	r.Header.Set("Test-Role", role)
	r.Header.Set("Test-Groups", groups)
	rec := serve(s, r)
	var out struct {
		Screens []map[string]any `json:"screens"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Screens == nil {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	for _, sc := range out.Screens {
		ids = append(ids, sc["id"].(string))
		_, hasRoles := sc["roles"]
		_, hasGroups := sc["groups"]
		leaked = leaked || hasRoles || hasGroups
	}
	return ids, leaked
}

func TestPublishedScreensVisibility(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	for id, body := range map[string]string{
		"herkes":     screen("herkes", "manager", `"manager","viewer"`, ``, "gpu-by-team"),
		"yonetici":   screen("yonetici", "manager", `"manager"`, ``, "gpu-by-team"),
		"mlops-grup": screen("mlops-grup", "manager", ``, `"mlops"`, "gizli-metrik"),
		"editor":     screen("editor", "manager", ``, ``, "gizli-metrik"),
		"teknik":     screen("teknik", "mlops", ``, ``, "gizli-metrik"),
	} {
		if rec := serve(s, write(http.MethodPut, "screens/"+id, "editor", body)); rec.Code != http.StatusNoContent {
			t.Fatalf("PUT %s = %d %s", id, rec.Code, rec.Body)
		}
	}
	s = Open(dir) // read back from the file
	for _, tc := range []struct {
		role, groups string
		want         string
	}{
		{"editor", "", "editor herkes mlops-grup teknik yonetici"},
		{"manager", "", "herkes yonetici"},
		{"viewer", "", "herkes"},
		{"viewer", "mlops", "herkes mlops-grup"},
		{"viewer", "baska,mlops", "herkes mlops-grup"},
		{"manager", "mlops", "herkes mlops-grup yonetici"},
		{"", "mlops", "mlops-grup"}, // the Guard keeps a user with no role out before this
	} {
		ids, leaked := seen(t, s, tc.role, tc.groups)
		if strings.Join(ids, " ") != tc.want || leaked != (tc.role == "editor") {
			t.Errorf("%s %q sees %v (roles/groups sent: %v), want %s", tc.role, tc.groups, ids, leaked, tc.want)
		}
	}
	// a metric's results follow the same rule: gizli-metrik only with the group
	if m := s.Metrics("viewer", nil); !m["gpu-by-team"] || m["gizli-metrik"] {
		t.Errorf("viewer metrics = %v", m)
	}
	if m := s.Metrics("viewer", []string{"mlops"}); !m["gizli-metrik"] {
		t.Errorf("viewer in mlops metrics = %v", m)
	}
	if m := s.Metrics("manager", []string{"baska"}); m["gizli-metrik"] {
		t.Errorf("manager metrics = %v", m)
	}
	// unpublish
	if rec := serve(s, write(http.MethodDelete, "screens/herkes", "editor", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d", rec.Code)
	}
	if rec := serve(s, write(http.MethodDelete, "screens/herkes", "editor", "")); rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE again = %d", rec.Code)
	}
	if ids, _ := seen(t, Open(dir), "viewer", ""); len(ids) != 0 {
		t.Fatalf("after DELETE viewer sees %v", ids)
	}
}

func TestPublishIsGuarded(t *testing.T) {
	s := Open(t.TempDir())
	ok := screen("ekran", "manager", `"viewer"`, `"mlops"`, "gpu-by-team")
	for name, tc := range map[string]struct {
		r    *http.Request
		want int
	}{
		"viewer":           {write(http.MethodPut, "screens/ekran", "viewer", ok), http.StatusForbidden},
		"manager":          {write(http.MethodPut, "screens/ekran", "manager", ok), http.StatusForbidden},
		"manager delete":   {write(http.MethodDelete, "screens/ekran", "manager", ""), http.StatusForbidden},
		"id not the url":   {write(http.MethodPut, "screens/baska", "editor", ok), http.StatusBadRequest},
		"page id":          {write(http.MethodPut, "screens/exec", "editor", screen("exec", "manager", ``, ``, "gpu-by-team")), http.StatusBadRequest},
		"route name":       {write(http.MethodPut, "screens/overview", "editor", screen("overview", "manager", ``, ``, "gpu-by-team")), http.StatusBadRequest},
		"shared id":        {write(http.MethodPut, "screens/rag-ekibi", "editor", screen("rag-ekibi", "manager", ``, ``, "gpu-by-team")), http.StatusBadRequest},
		"unknown metric":   {write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", ``, ``, "yok")), http.StatusBadRequest},
		"mlops with roles": {write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "mlops", `"viewer"`, ``, "gpu-by-team")), http.StatusBadRequest},
		"mlops with group": {write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "mlops", ``, `"mlops"`, "gpu-by-team")), http.StatusBadRequest},
		"editor role":      {write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"editor"`, ``, "gpu-by-team")), http.StatusBadRequest},
		"star group":       {write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", ``, `"*"`, "gpu-by-team")), http.StatusBadRequest},
		"bad id":           {write(http.MethodPut, "screens/Ekran", "editor", strings.ReplaceAll(ok, `"ekran"`, `"Ekran"`)), http.StatusBadRequest},
		"replaces":         {write(http.MethodPut, "screens/ekran", "editor", strings.Replace(ok, `"audience"`, `"replaces":"exec","audience"`, 1)), http.StatusBadRequest},
		"query":            {write(http.MethodPut, "screens/ekran", "editor", strings.Replace(ok, `"audience"`, `"query":"up","audience"`, 1)), http.StatusBadRequest},
		"nested":           {write(http.MethodPut, "screens/ekran/x", "editor", ok), http.StatusBadRequest},
		"no csrf": {func() *http.Request {
			r := write(http.MethodPut, "screens/ekran", "editor", ok)
			r.Header.Del(csrfHeader)
			return r
		}(), http.StatusForbidden},
		"cross-site": {func() *http.Request {
			r := write(http.MethodPut, "screens/ekran", "editor", ok)
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			return r
		}(), http.StatusForbidden},
		"text body": {func() *http.Request {
			r := write(http.MethodPut, "screens/ekran", "editor", ok)
			r.Header.Set("Content-Type", "text/plain")
			return r
		}(), http.StatusUnsupportedMediaType},
		"too large":      {write(http.MethodPut, "screens/ekran", "editor", strings.Replace(ok, `"title"`, `"description":"`+strings.Repeat("x", maxBody)+`","title"`, 1)), http.StatusRequestEntityTooLarge},
		"delete unknown": {write(http.MethodDelete, "screens/yok", "editor", ""), http.StatusNotFound},
	} {
		if rec := serve(s, tc.r); rec.Code != tc.want {
			t.Errorf("%s: %d, want %d (%s)", name, rec.Code, tc.want, rec.Body)
		}
	}
	if ids, _ := seen(t, s, "editor", ""); len(ids) != 0 {
		t.Fatalf("a refused write was kept: %v", ids)
	}
	// at most maxPublished; replacing one that exists still works at the limit
	for i := range maxPublished {
		id := fmt.Sprintf("ekran-%d", i)
		if rec := serve(s, write(http.MethodPut, "screens/"+id, "editor", screen(id, "manager", ``, ``, "gpu-by-team"))); rec.Code != http.StatusNoContent {
			t.Fatalf("PUT %s = %d %s", id, rec.Code, rec.Body)
		}
	}
	if rec := serve(s, write(http.MethodPut, "screens/fazla", "editor", screen("fazla", "manager", ``, ``, "gpu-by-team"))); rec.Code != http.StatusConflict {
		t.Fatalf("PUT over the limit = %d", rec.Code)
	}
	if rec := serve(s, write(http.MethodPut, "screens/ekran-0", "editor", screen("ekran-0", "manager", `"viewer"`, ``, "gpu-by-team"))); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT an existing one at the limit = %d", rec.Code)
	}
}

func TestBadPublishedScreensInTheFile(t *testing.T) {
	widgets := `"widgets":[{"widget":"a"}]`
	for name, content := range map[string]string{
		"key is not the id": `{"version":1,"pages":{},"screens":{"a":{"id":"b","title":"x","audience":"manager",` + widgets + `}}}`,
		"page id":           `{"version":1,"pages":{},"screens":{"exec":{"id":"exec","title":"x","audience":"manager",` + widgets + `}}}`,
		"mlops with roles":  `{"version":1,"pages":{},"screens":{"a":{"id":"a","title":"x","audience":"mlops","roles":["viewer"],` + widgets + `}}}`,
		"unknown field":     `{"version":1,"pages":{},"screens":{"a":{"id":"a","title":"x","audience":"manager","query":"up",` + widgets + `}}}`,
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, fileName)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if ids, _ := seen(t, Open(dir), "editor", ""); len(ids) != 0 {
			t.Errorf("%s: %v", name, ids)
		}
		if bad, _ := filepath.Glob(path + ".bad-*"); len(bad) != 1 {
			t.Errorf("%s: not set aside", name)
		}
	}
	// a 0.0.45 file (no screens) still reads
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(`{"version":1,"pages":{"exec":{"roles":["viewer"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, pages := get(t, Open(dir), "viewer"); len(pages) != len(ids) {
		t.Fatalf("old file: %v", pages)
	}
}

// OpenShift's virtual groups name every signed-in user: a published screen may not use them.
func TestPublishedScreenRefusesSystemGroups(t *testing.T) {
	p := Published{Screen: screens.Screen{ID: "ornek-ekran", Title: "Örnek", Audience: "manager", Groups: []string{"system:authenticated"},
		Widgets: []screens.Widget{{Widget: "highlights"}}}}
	if err := checkPublished(p); err == nil || !strings.Contains(err.Error(), "system:") {
		t.Fatalf("err = %v", err)
	}
}
