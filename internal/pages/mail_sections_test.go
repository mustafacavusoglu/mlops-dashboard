package pages

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"monitor/internal/access"
)

// mixedTemplate shows Prod's batch above the schedule's environment's.
const mixedTemplate = `{"title":"Karma","period":"7d","layout":"wide","sections":[{"kind":"summary"},` +
	`{"kind":"batch-daily","width":"third","environment":"prod"},{"kind":"batch-health","width":"third","environment":"prod"},{"kind":"inventory","width":"third","environment":"prod"},` +
	`{"kind":"batch-daily","width":"half"},{"kind":"batch-models","width":"half"}]}`

// A template may name only listed environments (an editors-only one too: an
// editor may preview it); its layout and widths follow internal/mail's rules.
func TestMailTemplateEnvironments(t *testing.T) {
	s, _, _ := envMailStore(t, t.TempDir(), testEnvs)
	for body, want := range map[string]int{
		mixedTemplate: http.StatusNoContent,
		`{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"sandbox"}]}`:                                  http.StatusNoContent,
		`{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"nope"}]}`:                                     http.StatusBadRequest,
		`{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"../x"}]}`:                                     http.StatusBadRequest,
		`{"title":"a","period":"7d","sections":[{"kind":"gpu","width":"third"}]}`:                                          http.StatusBadRequest,
		`{"title":"a","period":"7d","layout":"tall","sections":[{"kind":"gpu"}]}`:                                          http.StatusBadRequest,
		`{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"prod","style":"x"}]}`:                         http.StatusBadRequest,
		`{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"prod"},{"kind":"gpu","environment":"prod"}]}`: http.StatusBadRequest,
	} {
		rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/t", access.RoleEditor, body))
		if rec.Code != want {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
		if strings.Contains(body, "nope") && !strings.Contains(rec.Body.String(), "1. bölümün ortamı bulunamadı") {
			t.Errorf("unknown environment: %s", rec.Body)
		}
	}
	// without environments no section may name one
	plain, _ := mailStore(t, t.TempDir())
	if rec := serveMail(plain, mailRequest(http.MethodPut, "/api/mail/templates/t", access.RoleEditor, mixedTemplate)); rec.Code != http.StatusBadRequest {
		t.Errorf("no environments: %d", rec.Code)
	}
	// the editor's list: every environment, the editors-only one marked
	rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail", access.RoleEditor, ""))
	var answer struct {
		Environments []struct {
			ID          string `json:"id"`
			Default     bool   `json:"default"`
			EditorsOnly bool   `json:"editorsOnly"`
		} `json:"environments"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || len(answer.Environments) != 3 ||
		!answer.Environments[0].Default || answer.Environments[1].Default || !answer.Environments[2].EditorsOnly || answer.Environments[1].EditorsOnly {
		t.Errorf("environments %+v, %v", answer.Environments, err)
	}
}

// A schedule is refused when its mail would show an environment for editors
// only or not listed, its own or a section's; so is a template edit that
// would make a schedule of it show one.
func TestMailScheduleSectionEnvironments(t *testing.T) {
	s, _, _ := envMailStore(t, t.TempDir(), testEnvs)
	put := func(path, body string) *http.Response {
		return serveMail(s, mailRequest(http.MethodPut, path, access.RoleEditor, body)).Result()
	}
	put("/api/mail/templates/gunluk", mixedTemplate)
	put("/api/mail/templates/gizli", `{"title":"a","period":"7d","sections":[{"kind":"summary"},{"kind":"gpu","environment":"sandbox"}]}`)
	for body, want := range map[string]int{
		strings.Replace(goodSchedule, "gunluk", "gizli", 1):                  http.StatusBadRequest,
		withEnv(strings.Replace(goodSchedule, "gunluk", "gizli", 1), "prod"): http.StatusBadRequest,
		goodSchedule:                     http.StatusNoContent,
		withEnv(goodSchedule, "sandbox"): http.StatusBadRequest,
	} {
		if r := put("/api/mail/schedules/x", body); r.StatusCode != want {
			t.Errorf("%s: %d", body, r.StatusCode)
		}
	}
	rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, strings.Replace(mixedTemplate, `"prod"}`, `"sandbox"}`, 1)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "yalnız editörlere açık") {
		t.Errorf("template edit to an editors-only environment: %d %s", rec.Code, rec.Body)
	}
	if tpl, _ := s.book().Lookup("gunluk"); tpl.Sections[1].Environment != "prod" {
		t.Errorf("the template changed: %+v", tpl)
	}
}

// A mail collects each environment it shows once, the schedule's and the
// sections'; the preview's env is the schedule's environment.
func TestMailCollectsEachEnvironmentOnce(t *testing.T) {
	s, f, collected := envMailStore(t, t.TempDir(), testEnvs)
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, mixedTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/x", access.RoleEditor, goodSchedule))
	if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/x/send", access.RoleEditor, "")); rec.Code != http.StatusAccepted || len(f.sent) != 1 {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/gunluk/preview?env=prod", access.RoleEditor, ""))
	if got := strings.Join(collected(), ","); got != "prod2,prod,prod" || rec.Code != http.StatusOK {
		t.Errorf("collected %s, preview %d", got, rec.Code)
	}
	// with ?env=prod only Prod is shown: no title names it
	if strings.Contains(rec.Body.String(), "Prod · ") {
		t.Error("a mail of one environment names it")
	}
	rec = serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/gunluk/preview", access.RoleEditor, ""))
	if !strings.Contains(rec.Body.String(), "Prod · Günlük tahmin edilen satır") || !strings.Contains(rec.Body.String(), "Prod2 (UAT) · Günlük tahmin edilen satır") {
		t.Error("a mail of two environments does not name them")
	}
}

// A section's environment removed or made editors-only after the schedule
// was saved: at the next send nothing is collected or sent, lastError says why.
func TestMailSendRechecksSectionEnvironments(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := envMailStore(t, dir, testEnvs)
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, mixedTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/x", access.RoleEditor, dueSchedule(time.Now().UTC())))
	for _, envs := range [][]Env{{testEnvs[0]}, {testEnvs[0], {ID: "prod", Name: "Prod", EditorsOnly: true}}} {
		gone, f, collected := envMailStore(t, dir, envs)
		gone.tick(context.Background(), time.Now().UTC().Add(3*time.Minute))
		rec := serveMail(gone, mailRequest(http.MethodPost, "/api/mail/schedules/x/send", access.RoleEditor, ""))
		got := getMail(t, gone)
		if rec.Code != http.StatusConflict || len(f.sent) != 0 || len(collected()) != 0 || len(got.Schedules) != 1 || got.Schedules[0].LastError != noEnvOrHidden {
			t.Errorf("%v: send %d, sent %d, collected %v, schedules %+v", envs, rec.Code, len(f.sent), collected(), got.Schedules)
		}
	}
}

// A mail.json 0.0.52 set aside for its wide template and section environments
// comes back on the roll forward, as one set aside for a schedule's environment.
func TestMailJSONWithWideTemplateSelfHeals(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, mailFile+".bad-100"), []byte(`{"templates":{"karma":`+mixedTemplate+`},"schedules":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _, _ := envMailStore(t, dir, testEnvs)
	if tpl, ok := s.book().Lookup("karma"); !ok || tpl.Layout != "wide" || tpl.Sections[1].Environment != "prod" || tpl.Sections[1].Width != "third" || !s.mailEditable {
		t.Errorf("not restored: %+v", tpl)
	}
}
