package pages

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"monitor/internal/screens"
	"monitor/internal/webui"
)

func openShares(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s := Open(dir)
	s.ShareLinks = true
	return s, dir
}

type created struct{ ID, Token, URL string }

// create makes a link as an editor and fails the test if it is refused.
func create(t *testing.T, s *Store, body string) created {
	t.Helper()
	rec := serve(s, write(http.MethodPost, "shares", "editor", body))
	var out created
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("POST %s = %d %s", body, rec.Code, rec.Body)
	}
	return out
}

// views answers with markers, so a test sees which view a route used; the
// insight view echoes the metrics it was allowed to send.
var views = Views{
	Dashboard: func(context.Context) any { return map[string]string{"view": "dashboard-viewer"} },
	Insight:   func(metrics map[string]bool) any { return map[string]any{"view": "insight-viewer", "metrics": metrics} },
	Report:    func() any { return map[string]string{"view": "report"} },
}

// shareRequest asks /api/share/<part> the way the share page does: the token
// in the X-Share-Token header (none when it is ""), never in the path.
func shareRequest(method, part, token string) *http.Request {
	r := httptest.NewRequest(method, "/api/share/"+part, nil)
	if token != "" {
		r.Header.Set(webui.ShareHeader, token)
	}
	return r
}

func public(s *Store, v Views, method, part, token string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Public(shared, only(v)).ServeHTTP(rec, shareRequest(method, part, token))
	return rec
}

func TestTokenIsRandomShownOnceAndOnlyItsHashIsKept(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	s, dir := openShares(t)
	a := create(t, s, `{"target":{"kind":"page","id":"exec"},"label":"Power BI"}`)
	b := create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	raw, err := base64.RawURLEncoding.DecodeString(a.Token)
	if len(a.Token) != 43 || err != nil || len(raw) != 32 || a.URL != "/share#"+a.Token || a.ID != hash(a.Token)[:12] || a.Token == b.Token {
		t.Fatalf("link %+v (%d bytes, %v), second %+v", a, len(raw), err, b)
	}
	file, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{a.Token, b.Token} {
		if strings.Contains(string(file), token) || !strings.Contains(string(file), `"`+hash(token)+`"`) {
			t.Fatalf("the file holds the token or not its hash: %s", file)
		}
	}
	// the list shows no token, only the short id
	rec := serve(s, write(http.MethodGet, "shares", "editor", ""))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), a.Token) || strings.Contains(rec.Body.String(), hash(a.Token)) ||
		!strings.Contains(rec.Body.String(), `"id":"`+a.ID+`","targets":[{"kind":"page","id":"exec"}],"layout":"tabs","label":"Power BI","createdBy":"ayse"`) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	// it still works after a restart, from the file
	s = Open(dir)
	s.ShareLinks = true
	if rec := public(s, views, http.MethodGet, "meta", a.Token); rec.Code != http.StatusOK {
		t.Fatalf("after reopening: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(s, write(http.MethodDelete, "shares/"+a.ID, "editor", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body)
	}
	got := buf.String()
	if strings.Contains(got, a.Token) || strings.Contains(got, b.Token) || strings.Count(got, "audit:") != 3 ||
		!strings.Contains(got, `user "ayse" created share link `+a.ID+` (page exec, expires never)`) ||
		!strings.Contains(got, `user "ayse" revoked share link `+a.ID+` (page exec)`) {
		t.Fatalf("log = %s", got)
	}
}

// Every link that shows nothing gets the same answer, whatever the reason.
func TestALinkThatShowsNothingIsOneAndTheSame404(t *testing.T) {
	s, dir := openShares(t)
	if rec := serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team"))); rec.Code != http.StatusNoContent {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	if rec := serve(s, write(http.MethodPut, "screens/mlops", "editor", screen("mlops", "mlops", "", "", "gpu-by-team"))); rec.Code != http.StatusNoContent {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	page := create(t, s, `{"target":{"kind":"page","id":"exec-usage"}}`)
	unpublished := create(t, s, `{"target":{"kind":"screen","id":"ekran"}}`)
	revoked := create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	if rec := public(s, views, http.MethodGet, "meta", unpublished.Token); rec.Code != http.StatusOK {
		t.Fatalf("published screen: %d %s", rec.Code, rec.Body)
	}
	serve(s, write(http.MethodDelete, "screens/ekran", "editor", ""))
	// published again under the same id: the old link stays dead
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")))
	serve(s, write(http.MethodDelete, "shares/"+revoked.ID, "editor", ""))

	// an expired link, and a link to a screen that is not for managers, as the file may hold them
	expiredToken, expiredKey := newToken()
	mlopsToken, mlopsKey := newToken()
	past := time.Now().Add(-time.Minute)
	f := s.snapshot()
	f.Shares[expiredKey] = Share{Targets: []Target{{Kind: "page", ID: "exec"}}, CreatedBy: "ayse", CreatedAt: past.Add(-time.Hour), ExpiresAt: &past}
	f.Shares[mlopsKey] = Share{Targets: []Target{{Kind: "screen", ID: "mlops"}}, CreatedBy: "ayse", CreatedAt: past}
	data, _ := json.Marshal(f)
	if err := os.WriteFile(filepath.Join(dir, fileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	s = Open(dir)
	s.ShareLinks = true
	if rec := public(s, views, http.MethodGet, "meta", page.Token); rec.Code != http.StatusOK {
		t.Fatalf("the file was not read: %d %s", rec.Code, rec.Body)
	}

	unknown, _ := newToken()
	// part and token, as the share page would send them
	asks := map[string][2]string{
		"unknown":           {"meta", unknown},
		"unknown data":      {"dashboard", unknown},
		"expired":           {"meta", expiredToken},
		"expired data":      {"report", expiredToken},
		"unpublished":       {"meta", unpublished.Token},
		"unpublished data":  {"insight", unpublished.Token},
		"revoked":           {"meta", revoked.Token},
		"not for managers":  {"meta", mlopsToken},
		"the hash":          {"meta", hash(page.Token)},
		"the short id":      {"meta", page.ID},
		"too short":         {"meta", page.Token[:42]},
		"no token":          {"meta", ""},
		"no token, data":    {"dashboard", ""},
		"no part":           {"", page.Token},
		"unknown part":      {"pages", page.Token},
		"trailing slash":    {"meta/", page.Token},
		"part with a slash": {"dashboard/", page.Token},
		"part and more":     {"meta/x", page.Token},
		// the old form: the token in the path is no token, with or without the header
		"token in the path":            {page.Token, ""},
		"token in the path, data":      {page.Token + "/dashboard", ""},
		"token in the path and header": {page.Token, page.Token},
		"token after the part":         {"meta/" + page.Token, ""},
	}
	want := public(s, views, http.MethodGet, "meta", unknown)
	if want.Code != http.StatusNotFound || !strings.Contains(want.Body.String(), invalidLink) {
		t.Fatalf("unknown: %d %s", want.Code, want.Body)
	}
	for name, ask := range asks {
		rec := public(s, views, http.MethodGet, ask[0], ask[1])
		if rec.Code != http.StatusNotFound || rec.Body.String() != want.Body.String() || !reflect.DeepEqual(rec.Header(), want.Header()) {
			t.Errorf("%s: %d %v %s", name, rec.Code, rec.Header(), rec.Body)
		}
	}
	// a token in the query, or in two headers, is no token either
	for name, r := range map[string]*http.Request{
		"query":         httptest.NewRequest(http.MethodGet, "/api/share/meta?token="+page.Token, nil),
		"query, part":   httptest.NewRequest(http.MethodGet, "/api/share/meta?"+page.Token, nil),
		"two headers":   shareRequest(http.MethodGet, "meta", page.Token),
		"other header":  httptest.NewRequest(http.MethodGet, "/api/share/meta", nil),
		"authorization": httptest.NewRequest(http.MethodGet, "/api/share/meta", nil),
	} {
		switch name {
		case "two headers":
			r.Header.Add(webui.ShareHeader, page.Token)
		case "other header":
			r.Header.Set("X-Share", page.Token)
		case "authorization":
			r.Header.Set("Authorization", "Bearer "+page.Token)
		}
		rec := httptest.NewRecorder()
		s.Public(shared, only(views)).ServeHTTP(rec, r)
		if rec.Code != http.StatusNotFound || rec.Body.String() != want.Body.String() {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// a data route that is off answers the same
	if rec := public(s, Views{}, http.MethodGet, "insight", page.Token); rec.Code != http.StatusNotFound || rec.Body.String() != want.Body.String() {
		t.Errorf("insight off: %d %s", rec.Code, rec.Body)
	}
}

func TestLinkRoutesAreForEditorsAndGuarded(t *testing.T) {
	s, _ := openShares(t)
	body := `{"target":{"kind":"page","id":"exec"}}`
	for _, role := range []string{"viewer", "manager", ""} {
		for _, r := range []*http.Request{write(http.MethodGet, "shares", role, ""), write(http.MethodPost, "shares", role, body), write(http.MethodDelete, "shares/0123456789ab", role, "")} {
			if rec := serve(s, r); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s by %q = %d", r.Method, r.URL.Path, role, rec.Code)
			}
		}
	}
	link := create(t, s, body)
	for name, change := range map[string]func(*http.Request){
		"no csrf header":    func(r *http.Request) { r.Header.Del(csrfHeader) },
		"cross-site":        func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"same-site":         func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"another origin":    func(r *http.Request) { r.Header.Set("Origin", "https://app.powerbi.com") },
		"origin null":       func(r *http.Request) { r.Header.Set("Origin", "null") },
		"wrong csrf header": func(r *http.Request) { r.Header.Set(csrfHeader, "evet") },
	} {
		for _, r := range []*http.Request{write(http.MethodPost, "shares", "editor", body), write(http.MethodDelete, "shares/"+link.ID, "editor", "")} {
			change(r)
			if rec := serve(s, r); rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s = %d", name, r.Method, rec.Code)
			}
		}
	}
	form := write(http.MethodPost, "shares", "editor", body)
	form.Header.Set("Content-Type", "text/plain")
	if rec := serve(s, form); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain = %d", rec.Code)
	}
	big := `{"target":{"kind":"page","id":"exec"},"label":"` + strings.Repeat("a", maxBody) + `"}`
	if rec := serve(s, write(http.MethodPost, "shares", "editor", big)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("large body = %d", rec.Code)
	}
	for _, r := range []*http.Request{write(http.MethodPut, "shares", "editor", body), write(http.MethodGet, "shares/"+link.ID, "editor", ""),
		write(http.MethodPost, "shares/"+link.ID, "editor", body), write(http.MethodDelete, "shares", "editor", "")} {
		if rec := serve(s, r); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d", r.Method, r.URL.Path, rec.Code)
		}
	}
	for _, id := range []string{"0123456789ab", "ABCDEF012345", link.ID + "0", "../exec"} {
		if rec := serve(s, write(http.MethodDelete, "shares/"+id, "editor", "")); rec.Code != http.StatusNotFound {
			t.Errorf("DELETE %s = %d", id, rec.Code)
		}
	}
	// the public routes take GET only
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		if rec := public(s, views, method, "meta", link.Token); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("public %s = %d", method, rec.Code)
		}
	}
	// without the data directory nothing can be kept
	off := Open("")
	off.ShareLinks = true
	if rec := serve(off, write(http.MethodPost, "shares", "editor", body)); rec.Code != http.StatusConflict {
		t.Errorf("no directory = %d", rec.Code)
	}
}

func TestLinkLimits(t *testing.T) {
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/mlops", "editor", screen("mlops", "mlops", "", "", "gpu-by-team")))
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	for body, want := range map[string]int{
		`{"target":{"kind":"page","id":"exec"},"label":"` + strings.Repeat("ş", 60) + `"}`:  http.StatusCreated,
		`{"target":{"kind":"page","id":"exec"},"label":"` + strings.Repeat("ş", 61) + `"}`:  http.StatusBadRequest,
		`{"target":{"kind":"page","id":"exec"},"label":"a\u0007b"}`:                         http.StatusBadRequest,
		`{"target":{"kind":"page","id":"exec"},"label":"a‮b"}`:                              http.StatusBadRequest,
		`{"target":{"kind":"page","id":"exec"},"expiresAt":"` + at(time.Hour) + `"}`:        http.StatusCreated,
		`{"target":{"kind":"page","id":"exec"},"expiresAt":"` + at(-time.Minute) + `"}`:     http.StatusBadRequest,
		`{"target":{"kind":"page","id":"exec"},"expiresAt":"` + at(729*24*time.Hour) + `"}`: http.StatusCreated,
		`{"target":{"kind":"page","id":"exec"},"expiresAt":"` + at(732*24*time.Hour) + `"}`: http.StatusBadRequest,
		`{"target":{"kind":"page","id":"exec"},"expiresAt":"yarın"}`:                        http.StatusBadRequest,
		`{"target":{"kind":"page","id":"exec"},"token":"benim"}`:                            http.StatusBadRequest,
		`{"target":{"kind":"page","id":"overview"}}`:                                        http.StatusBadRequest,
		`{"target":{"kind":"page","id":"exec-reliability"}}`:                                http.StatusBadRequest,
		`{"target":{"kind":"mlops","id":"exec"}}`:                                           http.StatusBadRequest,
		`{"target":{"kind":"screen","id":"../x"}}`:                                          http.StatusBadRequest,
		`{"target":{"kind":"screen","id":"yok"}}`:                                           http.StatusNotFound,
		`{"target":{"kind":"screen","id":"mlops"}}`:                                         http.StatusNotFound,
		`{}`: http.StatusBadRequest,
	} {
		if rec := serve(s, write(http.MethodPost, "shares", "editor", body)); rec.Code != want {
			t.Errorf("%.80s = %d %s, want %d", body, rec.Code, rec.Body, want)
		}
	}
	for len(s.snapshot().Shares) < maxShares {
		create(t, s, `{"target":{"kind":"page","id":"exec-teams"}}`)
	}
	if rec := serve(s, write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"}}`)); rec.Code != http.StatusConflict {
		t.Fatalf("link %d = %d %s", maxShares+1, rec.Code, rec.Body)
	}
	// an expired link makes room
	f := s.snapshot()
	for key, sh := range f.Shares {
		past := now.Add(-time.Second)
		sh.ExpiresAt = &past
		f.Shares[key] = sh
		break
	}
	create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	if n := len(s.snapshot().Shares); n != maxShares {
		t.Fatalf("%d links", n)
	}
}

// A link shows the viewer answers and the page's own custom metrics, nothing more.
func TestALinkShowsTheViewerAnswersOfItsPage(t *testing.T) {
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", `{"id":"ekran","title":"RAG Ekibi","description":"Haftalık","audience":"manager","roles":["viewer"],"groups":["gizli-grup"],`+
		`"widgets":[{"widget":"inventory"},{"widget":"metric","options":{"metric":"gpu-by-team"}},{"widget":"metric","options":{"metric":"gpu-by-team"}}]}`))
	serve(s, write(http.MethodPut, "exec-usage", "editor", `{"widgets":[{"widget":"llm-trend"}],"roles":[]}`))
	screenLink := create(t, s, `{"target":{"kind":"screen","id":"ekran"},"label":"Gizli etiket"}`)
	builtIn := create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	edited := create(t, s, `{"target":{"kind":"page","id":"exec-usage"}}`)

	body := func(part, token string) string {
		t.Helper()
		rec := public(s, views, http.MethodGet, part, token)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Values("Vary")[0] != webui.ShareHeader {
			t.Fatalf("%s = %d %v %s", part, rec.Code, rec.Header(), rec.Body)
		}
		return strings.TrimSpace(rec.Body.String())
	}
	page := body("meta", screenLink.Token)
	for _, want := range []string{`"target":{"kind":"screen","id":"ekran"}`, `"title":"RAG Ekibi"`, `"description":"Haftalık"`, `"widget":"inventory"`,
		`"metrics":[{"id":"gpu-by-team","title":"GPU","view":"bar"}]`, `"generatedAt":`} {
		if !strings.Contains(page, want) {
			t.Errorf("screen page lacks %s: %s", want, page)
		}
	}
	// who made it, for whom, and the metrics of other screens stay out; so does every query
	for _, leak := range []string{"gizli-grup", "roles", "groups", "Gizli etiket", "ayse", "createdBy", "gizli-metrik", "sum(", screenLink.Token} {
		if strings.Contains(page, leak) {
			t.Errorf("screen page holds %q: %s", leak, page)
		}
	}
	if got := body("meta", builtIn.Token); !strings.Contains(got, `"target":{"kind":"page","id":"exec"},"title":"Özet","widgets":null,"metrics":[]`) {
		t.Errorf("built-in page: %s", got)
	}
	// a page the shared file replaces shows the replacement, as a viewer sees it (one limited to groups does not count)
	replaced := create(t, s, `{"target":{"kind":"page","id":"exec-capacity"}}`)
	withReplacement := func() screens.Snapshot {
		snap := shared()
		snap.Screens = append(snap.Screens,
			screens.Screen{ID: "gizli-kapasite", Title: "Gizli", Audience: "manager", Replaces: "exec-capacity", Groups: []string{"gizli-grup"}, Widgets: []screens.Widget{{Widget: "gizli-kart"}}},
			screens.Screen{ID: "kapasite", Title: "Kapasite (GPU)", Audience: "manager", Replaces: "exec-capacity",
				Widgets: []screens.Widget{{Widget: "gpu-profiles"}, {Widget: "metric", Options: map[string]any{"metric": "gizli-metrik"}}}})
		return snap
	}
	rec := httptest.NewRecorder()
	s.Public(withReplacement, only(views)).ServeHTTP(rec, shareRequest(http.MethodGet, "meta", replaced.Token))
	if got := rec.Body.String(); !strings.Contains(got, `"target":{"kind":"page","id":"exec-capacity"},"title":"Kapasite (GPU)","widgets":[{"widget":"gpu-profiles"},{"widget":"metric","options":{"metric":"gizli-metrik"}}],"metrics":[{"id":"gizli-metrik","title":"Gizli","view":"kpi"}]`) ||
		strings.Contains(got, "gizli-kart") || strings.Contains(got, "sum(") {
		t.Errorf("replaced page: %s", got)
	}
	rec = httptest.NewRecorder()
	s.Public(withReplacement, only(views)).ServeHTTP(rec, shareRequest(http.MethodGet, "insight", replaced.Token))
	if got := strings.TrimSpace(rec.Body.String()); got != `{"metrics":{"gizli-metrik":true},"view":"insight-viewer"}` {
		t.Errorf("insight of a replaced page = %s", got)
	}
	// a page saved for editors only can still be shared: the link shows the viewer answers either way
	if got := body("meta", edited.Token); !strings.Contains(got, `"title":"Kullanım","widgets":[{"widget":"llm-trend"}]`) {
		t.Errorf("edited page: %s", got)
	}
	if got := body("dashboard", screenLink.Token); got != `{"view":"dashboard-viewer"}` {
		t.Errorf("dashboard = %s", got)
	}
	if got := body("insight", screenLink.Token); got != `{"metrics":{"gpu-by-team":true},"view":"insight-viewer"}` {
		t.Errorf("insight = %s", got)
	}
	if got := body("insight", builtIn.Token); got != `{"metrics":{},"view":"insight-viewer"}` {
		t.Errorf("insight of a built-in page = %s", got)
	}
	if got := body("report", builtIn.Token); got != `{"view":"report"}` {
		t.Errorf("report = %s", got)
	}
}

// Off (the default), every share route is 404 and /api/pages does not offer links.
func TestShareLinksOffAnswer404Everywhere(t *testing.T) {
	s, dir := openShares(t)
	link := create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	r := httptest.NewRequest(http.MethodGet, "/api/pages", nil)
	r.Header.Set("Test-Role", "editor")
	if rec := serve(s, r); !strings.Contains(rec.Body.String(), `"shareLinks":true`) {
		t.Fatalf("on, editor: %s", rec.Body)
	}
	r.Header.Set("Test-Role", "viewer")
	if rec := serve(s, r); strings.Contains(rec.Body.String(), "shareLinks") {
		t.Fatalf("on, viewer: %s", rec.Body)
	}

	off := Open(dir) // the file still holds the link
	for _, role := range []string{"editor", "manager", "viewer"} {
		r.Header.Set("Test-Role", role)
		if rec := serve(off, r); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "shareLinks") {
			t.Errorf("off, %s: %s", role, rec.Body)
		}
	}
	for _, r := range []*http.Request{write(http.MethodGet, "shares", "editor", ""), write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"}}`),
		write(http.MethodDelete, "shares/"+link.ID, "editor", "")} {
		if rec := serve(off, r); rec.Code != http.StatusNotFound {
			t.Errorf("off: %s %s = %d", r.Method, r.URL.Path, rec.Code)
		}
	}
	for _, part := range []string{"meta", "dashboard", "insight", "report"} {
		if rec := public(off, views, http.MethodGet, part, link.Token); rec.Code != http.StatusNotFound {
			t.Errorf("off: %s = %d", part, rec.Code)
		}
	}
}

func TestBadShareLinksInTheFile(t *testing.T) {
	_, key := newToken()
	for name, shares := range map[string]string{
		"not a hash":     `{"abc":{"target":{"kind":"page","id":"exec"},"createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`,
		"unknown page":   fmt.Sprintf(`{%q:{"target":{"kind":"page","id":"overview"},"createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`, key),
		"no createdAt":   fmt.Sprintf(`{%q:{"target":{"kind":"page","id":"exec"},"createdBy":"a"}}`, key),
		"long label":     fmt.Sprintf(`{%q:{"target":{"kind":"page","id":"exec"},"label":%q,"createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`, key, strings.Repeat("a", 61)),
		"token in it":    fmt.Sprintf(`{%q:{"target":{"kind":"page","id":"exec"},"token":"x","createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`, key),
		"unknown target": fmt.Sprintf(`{%q:{"target":{"kind":"x","id":"exec"},"createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`, key),
	} {
		if _, err := decode([]byte(`{"version":1,"pages":{},"shares":` + shares + `}`)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// A screen with fixed namespaces shows only those through a link too: the
// published screen's and the shared-file screen's that replaces a page.
func TestALinkKeepsTheScreensFixedNamespaces(t *testing.T) {
	s, _ := openShares(t)
	if rec := serve(s, write(http.MethodPut, "screens/ekip", "editor", `{"id":"ekip","title":"Ekip","audience":"manager","roles":["viewer"],"namespaces":["ns-a","ns-b"],"widgets":[{"widget":"inventory"}]}`)); rec.Code != http.StatusNoContent {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	published := create(t, s, `{"target":{"kind":"screen","id":"ekip"}}`)
	replaced := create(t, s, `{"target":{"kind":"page","id":"exec-capacity"}}`)
	builtIn := create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	withReplacement := func() screens.Snapshot {
		snap := shared()
		snap.Screens = append(snap.Screens, screens.Screen{ID: "kapasite", Title: "Kapasite", Audience: "manager", Replaces: "exec-capacity",
			Namespaces: []string{"ns-c"}, Widgets: []screens.Widget{{Widget: "gpu-profiles"}}})
		return snap
	}
	get := func(token string) string {
		rec := httptest.NewRecorder()
		s.Public(withReplacement, only(views)).ServeHTTP(rec, shareRequest(http.MethodGet, "meta", token))
		return rec.Body.String()
	}
	if got := get(published.Token); !strings.Contains(got, `"namespaces":["ns-a","ns-b"]`) {
		t.Errorf("published screen: %s", got)
	}
	if got := get(replaced.Token); !strings.Contains(got, `"namespaces":["ns-c"]`) {
		t.Errorf("replaced page: %s", got)
	}
	if got := get(builtIn.Token); strings.Contains(got, "namespaces") {
		t.Errorf("built-in page: %s", got)
	}
}

// An expired link is not listed and is dropped when the store opens; the file
// loses it on the next write.
func TestExpiredLinksAreDropped(t *testing.T) {
	s, dir := openShares(t)
	live := create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	_, expiredKey := newToken()
	past := time.Now().Add(-time.Minute)
	f := s.snapshot()
	f.Shares[expiredKey] = Share{Targets: []Target{{Kind: "page", ID: "exec"}}, CreatedBy: "ayse", CreatedAt: past.Add(-time.Hour), ExpiresAt: &past}
	data, _ := json.Marshal(f)
	if err := os.WriteFile(filepath.Join(dir, fileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	// listed only while live, even before a restart
	s.read.Lock()
	s.data = f
	s.read.Unlock()
	if got := s.listShares(time.Now()); len(got) != 1 || got[0].ID != live.ID {
		t.Fatalf("list = %+v", got)
	}
	s = Open(dir)
	s.ShareLinks = true
	if _, found := s.snapshot().Shares[expiredKey]; found || len(s.snapshot().Shares) != 1 {
		t.Fatalf("open kept the expired link: %+v", s.snapshot().Shares)
	}
	rec := serve(s, write(http.MethodGet, "shares", "editor", ""))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), expiredKey[:shareIDLength]) || !strings.Contains(rec.Body.String(), live.ID) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	create(t, s, `{"target":{"kind":"page","id":"exec-usage"}}`)
	file, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil || strings.Contains(string(file), expiredKey) || !strings.Contains(string(file), hash(live.Token)) {
		t.Fatalf("file after a write (%v): %s", err, file)
	}
}

// metaPages reads GET /api/share/meta: the pages' targets and their metric ids.
func metaPages(t *testing.T, s *Store, token string) (targets []Target, metrics [][]string) {
	t.Helper()
	rec := public(s, views, http.MethodGet, "meta", token)
	var out struct {
		Pages []struct {
			Target  Target
			Metrics []map[string]any
		}
		GeneratedAt time.Time
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.GeneratedAt.IsZero() {
		t.Fatalf("meta = %d %s", rec.Code, rec.Body)
	}
	for _, p := range out.Pages {
		targets = append(targets, p.Target)
		ids := []string{}
		for _, m := range p.Metrics {
			ids = append(ids, m["id"].(string))
		}
		metrics = append(metrics, ids)
	}
	return targets, metrics
}

// One link shows several pages, in the order given; its custom metrics are
// the union of its pages' ones and no other screen's.
func TestALinkShowsSeveralPages(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")))
	serve(s, write(http.MethodPut, "screens/baska", "editor", screen("baska", "manager", `"viewer"`, "", "gizli-metrik")))
	link := create(t, s, `{"targets":[{"kind":"page","id":"exec"},{"kind":"screen","id":"ekran"},{"kind":"page","id":"exec-usage"}],"label":"Üç sayfa"}`)
	targets, metrics := metaPages(t, s, link.Token)
	want := []Target{{"page", "exec"}, {"screen", "ekran"}, {"page", "exec-usage"}}
	if !reflect.DeepEqual(targets, want) || !reflect.DeepEqual(metrics, [][]string{{}, {"gpu-by-team"}, {}}) {
		t.Fatalf("pages %v, metrics %v", targets, metrics)
	}
	meta := public(s, views, http.MethodGet, "meta", link.Token).Body.String()
	if !strings.Contains(meta, `"layout":"tabs","generatedAt"`) {
		t.Errorf("the default layout is tabs: %s", meta)
	}
	stacked := create(t, s, `{"targets":[{"kind":"page","id":"exec"},{"kind":"page","id":"exec-usage"}],"layout":"stacked"}`)
	if got := public(s, views, http.MethodGet, "meta", stacked.Token).Body.String(); !strings.Contains(got, `"layout":"stacked"`) {
		t.Errorf("stacked meta: %s", got)
	}
	if strings.Contains(meta, "sum(") || strings.Contains(meta, "Üç sayfa") || strings.Contains(meta, "gizli-metrik") {
		t.Errorf("meta tells too much: %s", meta)
	}
	if got := strings.TrimSpace(public(s, views, http.MethodGet, "insight", link.Token).Body.String()); got != `{"metrics":{"gpu-by-team":true},"view":"insight-viewer"}` {
		t.Errorf("insight = %s", got)
	}
	list := serve(s, write(http.MethodGet, "shares", "editor", "")).Body.String()
	if !strings.Contains(list, `"targets":[{"kind":"page","id":"exec"},{"kind":"screen","id":"ekran"},{"kind":"page","id":"exec-usage"}]`) || strings.Contains(list, `"target":`) {
		t.Errorf("list = %s", list)
	}
	if !strings.Contains(buf.String(), `created share link `+link.ID+` (page exec, screen ekran, page exec-usage, expires never)`) {
		t.Errorf("log = %s", buf.String())
	}
}

func TestLinkTargetLimits(t *testing.T) {
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")))
	serve(s, write(http.MethodPut, "screens/mlops", "editor", screen("mlops", "mlops", "", "", "gpu-by-team")))
	ten := []string{}
	for _, id := range ids[:5] {
		ten = append(ten, `{"kind":"page","id":"`+id+`"}`)
	}
	for i := range 5 {
		id := fmt.Sprintf("e%d", i)
		serve(s, write(http.MethodPut, "screens/"+id, "editor", screen(id, "manager", `"viewer"`, "", "gpu-by-team")))
		ten = append(ten, `{"kind":"screen","id":"`+id+`"}`)
	}
	list := func(t ...string) string { return `{"targets":[` + strings.Join(t, ",") + `]}` }
	for body, want := range map[string]int{
		list(ten...): http.StatusCreated,
		list(append(ten, `{"kind":"screen","id":"ekran"}`)...): http.StatusBadRequest,
		list():             http.StatusBadRequest,
		`{"targets":null}`: http.StatusBadRequest,
		list(`{"kind":"page","id":"exec"}`, `{"kind":"page","id":"exec"}`):                     http.StatusBadRequest,
		list(`{"kind":"page","id":"exec"}`, `{"kind":"widget","id":"exec"}`):                   http.StatusBadRequest,
		list(`{"kind":"page","id":"exec"}`, `{"kind":"screen","id":"yok"}`):                    http.StatusNotFound,
		list(`{"kind":"page","id":"exec"}`, `{"kind":"screen","id":"mlops"}`):                  http.StatusNotFound,
		list(`{"kind":"page","id":"exec"}`, `{"kind":"screen","id":"ekran"}`):                  http.StatusCreated,
		`{"target":{"kind":"page","id":"exec"},"targets":[{"kind":"page","id":"exec-usage"}]}`: http.StatusBadRequest,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":"stacked"}`:                         http.StatusCreated,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":"grid"}`:                            http.StatusBadRequest,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":"Tabs"}`:                            http.StatusBadRequest,
	} {
		if rec := serve(s, write(http.MethodPost, "shares", "editor", body)); rec.Code != want {
			t.Errorf("%.120s = %d %s, want %d", body, rec.Code, rec.Body, want)
		}
	}
}

// A page of a link that is gone is skipped; when none is left, the link gets
// the same 404 as an unknown token, and unpublishing its last screen drops it.
func TestALinkSkipsItsDeadPages(t *testing.T) {
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")))
	serve(s, write(http.MethodPut, "screens/ekip", "editor", screen("ekip", "manager", `"viewer"`, "", "gizli-metrik")))
	link := create(t, s, `{"targets":[{"kind":"screen","id":"ekran"},{"kind":"screen","id":"ekip"}]}`)
	serve(s, write(http.MethodDelete, "screens/ekran", "editor", ""))
	if targets, metrics := metaPages(t, s, link.Token); !reflect.DeepEqual(targets, []Target{{"screen", "ekip"}}) || !reflect.DeepEqual(metrics, [][]string{{"gizli-metrik"}}) {
		t.Fatalf("after one unpublished: %v %v", targets, metrics)
	}
	if got := strings.TrimSpace(public(s, views, http.MethodGet, "insight", link.Token).Body.String()); got != `{"metrics":{"gizli-metrik":true},"view":"insight-viewer"}` {
		t.Errorf("insight = %s", got)
	}
	// made an MLOps screen, the last page is gone: the 404 of an unknown token
	serve(s, write(http.MethodPut, "screens/ekip", "editor", screen("ekip", "mlops", "", "", "gizli-metrik")))
	unknown, _ := newToken()
	for _, part := range []string{"meta", "dashboard", "insight", "report"} {
		want, got := public(s, views, http.MethodGet, part, unknown), public(s, views, http.MethodGet, part, link.Token)
		if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() || !reflect.DeepEqual(got.Header(), want.Header()) {
			t.Errorf("%s: %d %v %s", part, got.Code, got.Header(), got.Body)
		}
	}
	serve(s, write(http.MethodDelete, "screens/ekip", "editor", ""))
	if n := len(s.snapshot().Shares); n != 0 {
		t.Errorf("%d links left after their screens went", n)
	}
}

// A 0.0.48 file keeps a link's one page as "target": it is read as a
// one-page link, and written back as "targets".
func TestA0048LinkStillWorks(t *testing.T) {
	dir := t.TempDir()
	token, key := newToken()
	old := `{"version":1,"pages":{},"shares":{"` + key + `":{"target":{"kind":"page","id":"exec-usage"},"label":"Eski","createdBy":"ayse","createdAt":"2026-12-01T10:00:00Z"}}}`
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(dir)
	s.ShareLinks = true
	if targets, _ := metaPages(t, s, token); !reflect.DeepEqual(targets, []Target{{"page", "exec-usage"}}) {
		t.Fatalf("old link: %v", targets)
	}
	list := serve(s, write(http.MethodGet, "shares", "editor", "")).Body.String()
	if !strings.Contains(list, `"targets":[{"kind":"page","id":"exec-usage"}],"layout":"tabs","label":"Eski"`) || strings.Contains(list, `"target":`) {
		t.Errorf("list = %s", list)
	}
	create(t, s, `{"targets":[{"kind":"page","id":"exec"}]}`)
	file, _ := os.ReadFile(filepath.Join(dir, fileName))
	if strings.Contains(string(file), `"target":`) || !strings.Contains(string(file), `"targets":[{"kind":"page","id":"exec-usage"}],"layout":"tabs"`) {
		t.Errorf("file = %s", file)
	}
	// both forms in one entry are refused
	bad := strings.Replace(old, `"label"`, `"layout":"grid","label"`, 1)
	if _, err := decode([]byte(bad)); err == nil {
		t.Error("an unknown layout was accepted")
	}
	both := strings.Replace(old, `"label"`, `"targets":[{"kind":"page","id":"exec"}],"label"`, 1)
	if _, err := decode([]byte(both)); err == nil {
		t.Error("target and targets together were accepted")
	}
}
