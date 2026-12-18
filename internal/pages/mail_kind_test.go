package pages

// A kind once per environment the sections resolve to, and the editors'
// preview data path (0.0.53 security round).

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/access"
	"monitor/internal/mail"
	"monitor/internal/report"
)

// A section naming the default environment is kept as absent, as a schedule's.
func TestMailTemplateKeepsTheDefaultEnvironmentAsAbsent(t *testing.T) {
	s, _, _ := envMailStore(t, t.TempDir(), testEnvs)
	body := `{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"prod2"},{"kind":"summary","environment":"prod"}]}`
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/t", access.RoleEditor, body)); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if tpl, _ := s.book().Lookup("t"); tpl.Sections[0].Environment != "" || tpl.Sections[1].Environment != "prod" {
		t.Errorf("sections %+v", tpl.Sections)
	}
}

// A stored template naming the default environment beside an absent section
// of the same kind (written before writeTemplate kept the default as absent)
// passes every rule of mail.json, yet shows the kind twice for one
// environment: neither the scheduler nor a send by hand sends it, lastError
// says why; nor may a template edit make a schedule of it do so.
func TestMailSendRefusesAKindTwiceForOneEnvironment(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	book := `{"templates":{"gunluk":{"title":"a","period":"7d","sections":[{"kind":"summary"},{"kind":"summary","environment":"prod2"}]}},` +
		`"schedules":{"x":{"template":"gunluk","frequency":"daily","time":"` + now.Add(2*time.Minute).Format("15:04") + `","recipients":["ayse@sirket.example"],"enabled":true}}}`
	if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	s, f, collected := envMailStore(t, dir, testEnvs)
	if len(s.book().Schedules) != 1 {
		t.Fatal("mail.json was not read")
	}
	s.tick(context.Background(), now.Add(3*time.Minute))
	rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/x/send", access.RoleEditor, ""))
	got := getMail(t, s)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), kindTwice) || len(f.sent) != 0 || len(collected()) != 0 ||
		len(got.Schedules) != 1 || got.Schedules[0].LastError != kindTwice {
		t.Errorf("send %d %s, sent %d, collected %v, schedules %+v", rec.Code, rec.Body, len(f.sent), collected(), got.Schedules)
	}
	// saving a schedule of it is refused in Turkish
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/y", access.RoleEditor, goodSchedule)); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), kindTwice) {
		t.Errorf("schedule save: %d %s", rec.Code, rec.Body)
	}
	// a template edit that would make a schedule for Prod show gpu twice for Prod
	put := func(path, body string) *http.Response {
		return serveMail(s, mailRequest(http.MethodPut, path, access.RoleEditor, body)).Result()
	}
	if r := put("/api/mail/templates/prodda", `{"title":"a","period":"7d","sections":[{"kind":"gpu"}]}`); r.StatusCode != http.StatusNoContent {
		t.Fatalf("template: %d", r.StatusCode)
	}
	if r := put("/api/mail/schedules/z", withEnv(strings.Replace(goodSchedule, "gunluk", "prodda", 1), "prod")); r.StatusCode != http.StatusNoContent {
		t.Fatalf("schedule: %d", r.StatusCode)
	}
	rec = serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/prodda", access.RoleEditor, `{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"prod"}]}`))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "iki kez") {
		t.Errorf("template edit: %d %s", rec.Code, rec.Body)
	}
}

// Only the editors' preview reads Preview (which may read an editors-only
// environment); a mail that is sent, on schedule or by hand, reads Collect only.
func TestMailSendNeverUsesThePreviewData(t *testing.T) {
	s, f, collected := envMailStore(t, t.TempDir(), testEnvs)
	var mu sync.Mutex
	var previewed []string
	s.mail.Preview = func(env string, days int, now time.Time) mail.Data {
		mu.Lock()
		defer mu.Unlock()
		previewed = append(previewed, env)
		return mail.Data{Window: report.Window{From: "2026-12-07", To: "2026-12-13"}}
	}
	now := time.Now().UTC()
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, mixedTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/x", access.RoleEditor, dueSchedule(now)))
	s.tick(context.Background(), now.Add(3*time.Minute))
	serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/x/send", access.RoleEditor, ""))
	if len(f.sent) != 2 || len(previewed) != 0 || len(collected()) == 0 {
		t.Fatalf("sent %d, previewed %v, collected %v", len(f.sent), previewed, collected())
	}
	before := len(collected())
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gizli", access.RoleEditor, `{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"summary","environment":"prod"}]}`))
	rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/gizli/preview?env=sandbox", access.RoleEditor, ""))
	if rec.Code != http.StatusOK || strings.Join(previewed, ",") != "sandbox,prod" || len(collected()) != before {
		t.Errorf("preview %d, previewed %v, collected %v", rec.Code, previewed, collected())
	}
}
