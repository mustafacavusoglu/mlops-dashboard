package pages

// Attack tests of the section environment "@default" (0.0.55 security round).
// Each probes a way "@default" could carry a viewer's mail data of an
// environment for editors only, or slip past a check that an id goes through.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"monitor/internal/access"
	"monitor/internal/config"
	"monitor/internal/mail"
)

// Should a build ever let the default environment be for editors only (the
// config refuses it today: the local entry has no editorsOnly), "@default"
// must still go through sendable as that environment's id: a schedule on Prod
// whose template pins the default one is refused, and a stored one is not sent.
func TestAttackDefaultEnvironmentEditorsOnlyThroughAtDefault(t *testing.T) {
	dir := t.TempDir()
	hiddenDefault := []Env{{ID: "prod2", Name: "Prod2 (UAT)", EditorsOnly: true}, {ID: "prod", Name: "Prod"}}
	s, f, collected := envMailStore(t, dir, hiddenDefault)
	put := func(path, body string) *http.Response {
		return serveMail(s, mailRequest(http.MethodPut, path, access.RoleEditor, body)).Result()
	}
	if r := put("/api/mail/templates/yan", `{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"@default"}]}`); r.StatusCode != http.StatusNoContent {
		t.Fatalf("template: %d", r.StatusCode)
	}
	if r := put("/api/mail/schedules/x", withEnv(strings.Replace(goodSchedule, "gunluk", "yan", 1), "prod")); r.StatusCode != http.StatusBadRequest {
		t.Errorf("a schedule on Prod pinning an editors-only default environment was saved: %d", r.StatusCode)
	}
	// the comparison built-in, scheduled on Prod, pins the default one too
	if r := put("/api/mail/schedules/k", withEnv(strings.Replace(goodSchedule, `"gunluk"`, `"karsilastirma-batch-litellm"`, 1), "prod")); r.StatusCode != http.StatusBadRequest {
		t.Errorf("the comparison on Prod with an editors-only default was saved: %d", r.StatusCode)
	}
	// a stored schedule (saved while the default was open to all) is not sent, nothing collected
	now := time.Now().UTC()
	book := `{"templates":{"yan":{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"@default"}]}},` +
		`"schedules":{"x":{"template":"yan","environment":"prod","frequency":"daily","time":"` + now.Add(2*time.Minute).Format("15:04") + `","recipients":["ayse@sirket.example"],"enabled":true}}}`
	if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	s, f, collected = envMailStore(t, dir, hiddenDefault)
	if len(s.book().Schedules) != 1 {
		t.Fatal("mail.json was not read")
	}
	s.tick(context.Background(), now.Add(3*time.Minute))
	rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/x/send", access.RoleEditor, ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), noEnvOrHidden) || len(f.sent) != 0 || len(collected()) != 0 {
		t.Errorf("send %d %s, sent %d, collected %v", rec.Code, rec.Body, len(f.sent), collected())
	}
}

// The default environment changes between a save and a send (ENVIRONMENT_ID
// of a new rollout): a template whose sections resolved to two environments
// now resolves to one, or a pinned "@default" now names a section's own
// environment. Every send resolves again: refused, lastError says so.
func TestAttackDefaultEnvironmentChangedSinceSave(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	slot := now.Add(2 * time.Minute).Format("15:04")
	// saved when prod2 was the default: gpu of Prod beside gpu of the default (then prod2), scheduled on prod2
	book := `{"templates":{"yan":{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"prod"},{"kind":"gpu","environment":"@default"}]},` +
		`"ikisi":{"title":"b","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"@default"}]}},` +
		`"schedules":{"x":{"template":"yan","frequency":"daily","time":"` + slot + `","recipients":["ayse@sirket.example"],"enabled":true},` +
		`"y":{"template":"ikisi","environment":"prod2","frequency":"daily","time":"` + slot + `","recipients":["ayse@sirket.example"],"enabled":true}}}`
	if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	// the new rollout: prod is the default, prod2 a remote environment
	s, f := Open(dir), &fakeSend{}
	s.UseEnvironments([]Env{{ID: "prod", Name: "Prod"}, {ID: "prod2", Name: "Prod2 (UAT)"}}, "prod")
	var seen []string
	s.UseMail(&mail.Service{Config: envMailConfig(), Location: time.UTC, Send: f.send,
		Collect: func(env string, days int, now time.Time) mail.Data { seen = append(seen, env); return mail.Data{} }})
	if len(s.book().Schedules) != 2 {
		t.Fatal("mail.json was not read")
	}
	s.tick(context.Background(), now.Add(3*time.Minute))
	got := getMail(t, s)
	for _, sc := range got.Schedules {
		switch sc.ID {
		case "x": // gpu of prod and gpu of @default = prod: twice for one environment
			if sc.LastError != kindTwice {
				t.Errorf("x: lastError %q", sc.LastError)
			}
		case "y": // schedule on prod2 (no longer the default): gpu of prod2 beside gpu of prod: fine, sent
			if sc.LastError != "" || sc.LastSent == nil {
				t.Errorf("y: lastError %q, lastSent %v", sc.LastError, sc.LastSent)
			}
		}
	}
	if len(f.sent) != 1 || strings.Join(seen, ",") != "prod2,prod" {
		t.Errorf("sent %d, collected %v", len(f.sent), seen)
	}
}

// "@default" is no environment id anywhere an id is read: the preview's
// ?env=, a schedule's environment, a template or schedule id.
func TestAttackAtDefaultWhereAnIDIsExpected(t *testing.T) {
	s, _, collected := envMailStore(t, t.TempDir(), testEnvs)
	for _, query := range []string{"?env=@default", "?env=%40default", "?env=@Default", "?env=prod&env=@default"} {
		rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/haftalik-batch/preview"+query, access.RoleEditor, ""))
		if rec.Code != http.StatusNotFound {
			t.Errorf("preview %s: %d", query, rec.Code)
		}
	}
	if n := len(collected()); n != 0 {
		t.Errorf("collected %d times", n)
	}
	for _, path := range []string{"/api/mail/templates/@default", "/api/mail/schedules/@default", "/api/mail/templates/%40default/preview"} {
		rec := serveMail(s, mailRequest(http.MethodGet, path, access.RoleEditor, ""))
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	// a schedule body naming it, however spelled
	for _, env := range []string{"@default", "@Default", "\\u0040default"} {
		rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/x", access.RoleEditor, withEnv(goodSchedule, env)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("schedule on %q: %d", env, rec.Code)
		}
	}
}

// A template edit that adds a pinned "@default" section beside one of the
// same kind is refused (409) while a schedule on the default environment uses
// the template; accepted once that schedule moves to Prod.
func TestAttackPinnedDefaultAddedUnderALiveSchedule(t *testing.T) {
	s, _, _ := envMailStore(t, t.TempDir(), testEnvs)
	put := func(path, body string) *http.Response {
		return serveMail(s, mailRequest(http.MethodPut, path, access.RoleEditor, body)).Result()
	}
	if r := put("/api/mail/templates/yan", `{"title":"a","period":"7d","sections":[{"kind":"gpu"}]}`); r.StatusCode != http.StatusNoContent {
		t.Fatalf("template: %d", r.StatusCode)
	}
	if r := put("/api/mail/schedules/x", strings.Replace(goodSchedule, "gunluk", "yan", 1)); r.StatusCode != http.StatusNoContent {
		t.Fatalf("schedule: %d", r.StatusCode)
	}
	twice := `{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"@default"}]}`
	if r := put("/api/mail/templates/yan", twice); r.StatusCode != http.StatusConflict {
		t.Errorf("edit under a schedule on the default: %d", r.StatusCode)
	}
	if r := put("/api/mail/schedules/x", withEnv(strings.Replace(goodSchedule, "gunluk", "yan", 1), "prod")); r.StatusCode != http.StatusNoContent {
		t.Fatalf("schedule to prod: %d", r.StatusCode)
	}
	if r := put("/api/mail/templates/yan", twice); r.StatusCode != http.StatusNoContent {
		t.Errorf("edit under a schedule on Prod: %d", r.StatusCode)
	}
	// and a section pinning the default beside one naming the default's id is one kind twice, as written
	if r := put("/api/mail/templates/iki", `{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"prod2"},{"kind":"gpu","environment":"@default"}]}`); r.StatusCode != http.StatusNoContent {
		t.Fatalf("template: %d", r.StatusCode) // prod2 folds to "", so as written they differ; the schedule decides
	}
	if r := put("/api/mail/schedules/iki", strings.Replace(goodSchedule, "gunluk", "iki", 1)); r.StatusCode != http.StatusBadRequest {
		t.Errorf("schedule on the default of a template with gpu for prod2 and @default: %d", r.StatusCode)
	}
}

func envMailConfig() config.Mail {
	return config.Mail{Enabled: true, From: "rapor@sirket.example", AllowedDomains: []string{"sirket.example"}}
}
