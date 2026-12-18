package pages

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"monitor/internal/access"
)

// A screen unpublished while an environment is not listed (taken out of the
// config, or the default one now) leaves that environment's links too: listed
// again, its link must not open a screen published again under the id.
func TestUnpublishCleansTheLinksOfUnlistedEnvironments(t *testing.T) {
	dir := t.TempDir()
	s := openEnvs(t, dir, testEnvs)
	if rec := serve(s, write(http.MethodPut, "screens/donem", "editor", screen("donem", "manager", `"viewer"`, "", "gpu-by-team"))); rec.Code != http.StatusNoContent {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	only := createIn(t, s, "prod", `{"target":{"kind":"screen","id":"donem"}}`)
	both := createIn(t, s, "prod", `{"targets":[{"kind":"page","id":"exec"},{"kind":"screen","id":"donem"}]}`)

	// prod is taken out of the config; the screen goes and comes back as another one
	gone := openEnvs(t, dir, testEnvs[:1])
	if rec := serve(gone, write(http.MethodDelete, "screens/donem", "editor", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(gone, write(http.MethodPut, "screens/donem", "editor", screen("donem", "manager", `"viewer"`, "", "gpu-by-team"))); rec.Code != http.StatusNoContent {
		t.Fatalf("publish again: %d %s", rec.Code, rec.Body)
	}

	back := openEnvs(t, dir, testEnvs)
	all := envViews("prod2", "prod")
	if got := dashboardOf(back, all, only.Token, ""); got != miss {
		t.Errorf("a link to the unpublished screen opens the new one: %q", got)
	}
	if targets, _ := metaPages(t, back, both.Token); len(targets) != 1 || targets[0] != (Target{"page", "exec"}) {
		t.Errorf("the two-page link shows %v, want the page only", targets)
	}
}

// Without environments at all (a build with one), the envs directory left by
// an earlier config is cleaned the same way.
func TestUnpublishWithoutEnvironmentsCleansEnvsOnDisk(t *testing.T) {
	dir := t.TempDir()
	s := openEnvs(t, dir, testEnvs)
	serve(s, write(http.MethodPut, "screens/donem", "editor", screen("donem", "manager", `"viewer"`, "", "gpu-by-team")))
	link := createIn(t, s, "prod", `{"target":{"kind":"screen","id":"donem"}}`)
	single := Open(dir)
	single.ShareLinks = true
	if rec := serve(single, write(http.MethodDelete, "screens/donem", "editor", "")); rec.Code != http.StatusNoContent {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "envs", "prod", envSharesFile))
	if err != nil {
		t.Fatal(err)
	}
	if links, err := decodeEnv(raw); err != nil || len(links) != 0 {
		t.Errorf("prod's file after the unpublish: %v %s", err, raw)
	}
	_ = link
}

// Links made in one second (one clock tick of createdAt) are listed in one
// order every time, across environments, not in map order.
func TestLinkListOrderIsStable(t *testing.T) {
	s := openEnvs(t, t.TempDir(), testEnvs)
	for i := range 8 {
		createIn(t, s, []string{"", "prod"}[i%2], `{"target":{"kind":"page","id":"exec"}}`)
	}
	ids := func() (out []string) {
		for _, l := range s.listShares(time.Now()) {
			out = append(out, l.ID)
		}
		return out
	}
	first := strings.Join(ids(), " ")
	for range 20 {
		if again := strings.Join(ids(), " "); again != first {
			t.Fatalf("order changed:\n%s\n%s", first, again)
		}
	}
}

// A listed environment whose links file cannot be read holds links nobody can
// clean: the unpublish is refused (409) and the screen stays published.
func TestUnpublishStopsAtAnUnreadableEnvFile(t *testing.T) {
	dir := t.TempDir()
	s := openEnvs(t, dir, testEnvs)
	serve(s, write(http.MethodPut, "screens/donem", "editor", screen("donem", "manager", `"viewer"`, "", "gpu-by-team")))
	if err := os.Mkdir(filepath.Join(dir, "envs", "prod", envSharesFile), 0o700); err != nil { // read fails, set-aside too
		t.Fatal(err)
	}
	stuck := openEnvs(t, dir, testEnvs)
	if rec := serve(stuck, write(http.MethodDelete, "screens/donem", "editor", "")); rec.Code != http.StatusConflict {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if _, ok := stuck.snapshot().Screens["donem"]; !ok {
		t.Error("the screen was unpublished")
	}
}

// With one environment (the app always lists the local one) the share page
// names none, as before 0.0.53; with more it names the link's.
func TestShareMetaNamesTheEnvironmentOnlyAmongSeveral(t *testing.T) {
	for n, want := range map[int]bool{1: false, 3: true} {
		s := openEnvs(t, t.TempDir(), testEnvs[:n])
		link := createIn(t, s, "", `{"target":{"kind":"page","id":"exec"}}`)
		rec := httptest.NewRecorder()
		s.Public(shared, envViews("prod2")).ServeHTTP(rec, shareRequest(http.MethodGet, "meta", link.Token))
		if named := strings.Contains(rec.Body.String(), `"environment"`); rec.Code != http.StatusOK || named != want {
			t.Errorf("%d environments: %d %s", n, rec.Code, rec.Body)
		}
	}
}

// A schedule for an environment not listed or for editors only is refused
// with one Turkish text, like every other answer the editor reads.
func TestScheduleOfAHiddenEnvironmentIsRefusedInTurkish(t *testing.T) {
	s, _, _ := envMailStore(t, t.TempDir(), testEnvs)
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	for _, env := range []string{"nope", "sandbox"} {
		rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/x", access.RoleEditor, withEnv(goodSchedule, env)))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), noEnvOrHidden) {
			t.Errorf("%s: %d %s", env, rec.Code, rec.Body)
		}
	}
}
