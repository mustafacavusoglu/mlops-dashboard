package pages

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/screens"
)

// only answers every environment with v (one environment, as before 0.0.53).
func only(v Views) func(string) (Views, bool) {
	return func(string) (Views, bool) { return v, true }
}

// testEnvs are prod2 (the default), prod, and sandbox (editors only).
var testEnvs = []Env{{ID: "prod2", Name: "Prod2 (UAT)"}, {ID: "prod", Name: "Prod"}, {ID: "sandbox", Name: "Sandbox", EditorsOnly: true}}

// envViews answers each environment's dashboard with its id, so a test sees
// whose data a link read; an environment not in known has no views.
func envViews(known ...string) func(string) (Views, bool) {
	return func(env string) (Views, bool) {
		for _, k := range known {
			if k == env {
				return Views{Dashboard: func(context.Context) any { return map[string]string{"env": env} }}, true
			}
		}
		return Views{}, false
	}
}

func openEnvs(t *testing.T, dir string, envs []Env) *Store {
	t.Helper()
	s := Open(dir)
	s.ShareLinks = true
	s.UseEnvironments(envs, "prod2")
	return s
}

// createIn makes a link in env ("" sends no env parameter).
func createIn(t *testing.T, s *Store, env, body string) created {
	t.Helper()
	out, err := tryCreate(s, env, body)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func tryCreate(s *Store, env, body string) (created, error) {
	r := write(http.MethodPost, "shares", "editor", body)
	if env != "" {
		r.URL.RawQuery = "env=" + env
	}
	rec := serve(s, r)
	var out created
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		return out, fmt.Errorf("POST ?env=%s %s = %d %s", env, body, rec.Code, rec.Body)
	}
	return out, nil
}

// dashboardOf is whose dashboard a token reads, or the status and body of a miss.
func dashboardOf(s *Store, views func(string) (Views, bool), token, query string) string {
	rec := httptest.NewRecorder()
	r := shareRequest(http.MethodGet, "dashboard"+query, token)
	s.Public(shared, views).ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		return fmt.Sprintf("%d %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	var out map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out["env"]
}

// readableBy0052 is pages.json as 0.0.52 reads it, with the share record
// frozen as 0.0.52 had it: a field this build added to Share fails here.
func readableBy0052(data []byte) error {
	type target struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	type share struct {
		Targets   []target   `json:"targets"`
		Legacy    *target    `json:"target,omitempty"`
		Layout    string     `json:"layout"`
		Label     string     `json:"label,omitempty"`
		CreatedBy string     `json:"createdBy"`
		CreatedAt time.Time  `json:"createdAt"`
		ExpiresAt *time.Time `json:"expiresAt,omitempty"`
		Sealed    string     `json:"sealed,omitempty"`
	}
	var f struct {
		Version int                        `json:"version"`
		Pages   map[string]json.RawMessage `json:"pages"`
		Screens map[string]json.RawMessage `json:"screens,omitempty"`
		Shares  map[string]share           `json:"shares,omitempty"`
		Legacy  json.RawMessage            `json:"mail,omitempty"`
	}
	if err := screens.Strict(data, &f); err != nil {
		return err
	}
	return readableBy0051(data)
}

const miss = "404 " + `{"error":"` + invalidLink + `"}`

// A link made in an environment reads that environment's data only, whatever
// the request says; pages.json keeps the default environment's links only and
// stays what 0.0.51 and 0.0.52 read, through page edits, publishing and
// unpublishing; after a rollback (no environments) the other links are 404.
func TestEnvLinksArePinnedAndPagesJSONStaysRollbackSafe(t *testing.T) {
	dir := t.TempDir()
	s := openEnvs(t, dir, testEnvs)
	views := envViews("prod2", "prod", "sandbox")
	serve(s, write(http.MethodPut, "screens/donem", "editor", screen("donem", "manager", `"viewer"`, "", "gpu-by-team")))
	plain := createIn(t, s, "", `{"target":{"kind":"page","id":"exec"}}`)
	named := createIn(t, s, "prod2", `{"target":{"kind":"page","id":"exec"}}`)
	prod := createIn(t, s, "prod", `{"targets":[{"kind":"page","id":"exec"},{"kind":"screen","id":"donem"}],"label":"Prod"}`)
	if rec := serve(s, write(http.MethodPut, "exec-usage", "editor", body)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT page: %d %s", rec.Code, rec.Body)
	}
	for token, want := range map[string]string{plain.Token: "prod2", named.Token: "prod2", prod.Token: "prod"} {
		for _, query := range []string{"", "?env=prod2", "?env=prod", "?env=sandbox"} {
			if got := dashboardOf(s, views, token, query); got != want {
				t.Errorf("token of %s with %q reads %q", want, query, got)
			}
		}
	}
	data, _ := os.ReadFile(filepath.Join(dir, fileName))
	if err := readableBy0052(data); err != nil || strings.Contains(string(data), hash(prod.Token)) || strings.Contains(string(data), "environment") {
		t.Fatalf("pages.json after env links: %v\n%s", err, data)
	}
	envFile := filepath.Join(dir, "envs", "prod", envSharesFile)
	if info, err := os.Stat(envFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%s: %v", envFile, err)
	}
	if info, err := os.Stat(filepath.Dir(envFile)); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("envs/prod: %v", err)
	}
	if raw, _ := os.ReadFile(envFile); !strings.Contains(string(raw), hash(prod.Token)) || strings.Contains(string(raw), prod.Token) {
		t.Fatalf("envs/prod/shares.json: %s", raw)
	}

	// the list holds every environment's links, each with its environment
	rec := serve(s, httptestGet("/api/pages/shares", "editor"))
	var list []listed
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	envOf := map[string]string{}
	for _, l := range list {
		envOf[l.ID] = l.Environment
	}
	if len(list) != 3 || envOf[prod.ID] != "prod" || envOf[plain.ID] != "prod2" || envOf[named.ID] != "prod2" {
		t.Fatalf("list %s", rec.Body)
	}
	var meta struct{ Environment envName }
	rec = httptest.NewRecorder()
	s.Public(shared, views).ServeHTTP(rec, shareRequest(http.MethodGet, "meta", prod.Token))
	_ = json.Unmarshal(rec.Body.Bytes(), &meta)
	if meta.Environment != (envName{ID: "prod", Name: "Prod"}) {
		t.Errorf("meta %s", rec.Body)
	}

	// unpublishing takes the screen out of the prod link too
	serve(s, write(http.MethodDelete, "screens/donem", "editor", ""))
	if sh := s.links("prod")[hash(prod.Token)]; len(sh.Targets) != 1 || sh.Targets[0] != (Target{"page", "exec"}) {
		t.Errorf("prod link after unpublish: %+v", sh)
	}
	data, _ = os.ReadFile(filepath.Join(dir, fileName))
	if err := readableBy0052(data); err != nil {
		t.Fatalf("pages.json after unpublish: %v", err)
	}

	// rollback: a build without environments reads pages.json alone
	old := Open(dir)
	old.ShareLinks = true
	if got := dashboardOf(old, envViews("", "prod2", "prod"), prod.Token, ""); got != miss {
		t.Errorf("after a rollback the prod link reads %q", got)
	}
	if got := dashboardOf(old, envViews(""), plain.Token, ""); got != "" {
		t.Errorf("after a rollback the default link reads %q", got)
	}
}

func httptestGet(path, role string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Test-Role", role)
	return r
}

// Every way a link stops showing its environment's data is the one 404: an
// environment removed from the config, one now for editors only, one whose
// views are gone, a revoked link. The file stays: listed again, it works.
func TestEnvLinkMissesAreTheSame404(t *testing.T) {
	dir := t.TempDir()
	s := openEnvs(t, dir, testEnvs)
	prod := createIn(t, s, "prod", `{"target":{"kind":"page","id":"exec"}}`)
	all := envViews("prod2", "prod")
	if got := dashboardOf(s, all, prod.Token, ""); got != "prod" {
		t.Fatalf("prod link reads %q", got)
	}
	unknown := dashboardOf(s, all, strings.Repeat("A", 43), "")
	if unknown != miss {
		t.Fatalf("unknown token: %q", unknown)
	}
	if got := dashboardOf(s, envViews("prod2"), prod.Token, ""); got != miss {
		t.Errorf("no views for prod: %q", got)
	}
	gone := openEnvs(t, dir, testEnvs[:1])
	// removed, the link is still listed (with its environment) so an editor can revoke it
	if list := gone.listShares(time.Now()); dashboardOf(gone, all, prod.Token, "") != miss || len(list) != 1 || list[0].Environment != "prod" {
		t.Errorf("prod removed: list %+v", list)
	}
	hidden := openEnvs(t, dir, []Env{testEnvs[0], {ID: "prod", Name: "Prod", EditorsOnly: true}})
	if got := dashboardOf(hidden, all, prod.Token, ""); got != miss {
		t.Errorf("prod for editors only: %q", got)
	}
	back := openEnvs(t, dir, testEnvs)
	if got := dashboardOf(back, all, prod.Token, ""); got != "prod" {
		t.Errorf("prod listed again: %q", got)
	}
	if rec := serve(back, write(http.MethodDelete, "shares/"+prod.ID, "editor", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	if got := dashboardOf(back, all, prod.Token, ""); got != miss {
		t.Errorf("revoked: %q", got)
	}
	if got := dashboardOf(openEnvs(t, dir, testEnvs), all, prod.Token, ""); got != miss {
		t.Errorf("revoked, after a restart: %q", got)
	}
}

// A link is made for a listed environment only, never for one for editors
// only; an unknown or repeated env is the 404 of an unknown route.
func TestEnvLinkCreateRules(t *testing.T) {
	s := openEnvs(t, t.TempDir(), testEnvs)
	notFound := httptest.NewRecorder()
	http.NotFound(notFound, httptest.NewRequest(http.MethodGet, "/x", nil))
	for query, want := range map[string]int{"env=nope": 404, "env=prod&env=prod2": 404, "env=": 201, "env=../prod": 404, "env=sandbox": 400, "env=prod": 201} {
		r := write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"}}`)
		r.URL.RawQuery = query
		rec := serve(s, r)
		if rec.Code != want || want == 404 && rec.Body.String() != notFound.Body.String() {
			t.Errorf("%s: %d %s", query, rec.Code, rec.Body)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(s.dir, "envs")); len(entries) != 2 {
		t.Errorf("envs holds %d dirs, want prod and sandbox", len(entries))
	}
}

// A bad envs/<id>/shares.json is set aside on its own: pages.json, the
// default links and the other environments keep working.
func TestBadEnvSharesFileIsSetAsideAlone(t *testing.T) {
	dir := t.TempDir()
	s := openEnvs(t, dir, testEnvs)
	plain := createIn(t, s, "", `{"target":{"kind":"page","id":"exec"}}`)
	prod := createIn(t, s, "prod", `{"target":{"kind":"page","id":"exec"}}`)
	envFile := filepath.Join(dir, "envs", "prod", envSharesFile)
	raw, _ := os.ReadFile(envFile)
	bad := strings.Replace(string(raw), `"layout":"tabs"`, `"layout":"tabs","environment":"prod2"`, 1)
	if err := os.WriteFile(envFile, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	pagesBefore, _ := os.ReadFile(filepath.Join(dir, fileName))
	var again *Store
	logs := captureLog(t, func() { again = openEnvs(t, dir, testEnvs) })
	all := envViews("prod2", "prod")
	if dashboardOf(again, all, prod.Token, "") != miss || dashboardOf(again, all, plain.Token, "") != "prod2" {
		t.Error("a bad prod file broke the default links or kept the prod one")
	}
	if len(setAside(filepath.Dir(envFile), envSharesFile)) != 1 || len(setAside(dir, fileName)) != 0 || !strings.Contains(logs, `environment "prod"`) {
		t.Errorf("set aside: prod %q, pages %q; log %s", setAside(filepath.Dir(envFile), envSharesFile), setAside(dir, fileName), logs)
	}
	if pagesAfter, _ := os.ReadFile(filepath.Join(dir, fileName)); string(pagesAfter) != string(pagesBefore) {
		t.Error("pages.json changed")
	}
	createIn(t, again, "prod", `{"target":{"kind":"page","id":"exec"}}`) // writable again
}

// Links made, revoked and listed in several environments at once, with page
// writes between them: nothing lost, every file still reads (run with -race).
func TestConcurrentEnvLinkWrites(t *testing.T) {
	dir := t.TempDir()
	s := openEnvs(t, dir, testEnvs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	made := map[string][]created{}
	for i := range 12 {
		env := []string{"", "prod", "prod2"}[i%3]
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := tryCreate(s, env, `{"target":{"kind":"page","id":"exec"}}`)
			if err != nil {
				t.Error(err)
				return
			}
			serve(s, write(http.MethodPut, "exec-teams", "editor", body))
			_ = s.listShares(time.Now())
			dashboardOf(s, envViews("prod2", "prod"), c.Token, "")
			mu.Lock()
			made[env] = append(made[env], c)
			mu.Unlock()
		}()
	}
	wg.Wait()
	for _, c := range made["prod"][:2] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			serve(s, write(http.MethodDelete, "shares/"+c.ID, "editor", ""))
		}()
	}
	wg.Wait()
	again := openEnvs(t, dir, testEnvs)
	if n, p := len(again.links("prod2")), len(again.links("prod")); n != 8 || p != 2 {
		t.Errorf("after a restart: %d default links, %d prod links", n, p)
	}
	data, _ := os.ReadFile(filepath.Join(dir, fileName))
	if err := readableBy0052(data); err != nil {
		t.Error(err)
	}
}
