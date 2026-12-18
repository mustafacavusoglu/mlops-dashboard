package pages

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
	"monitor/internal/config"
	"monitor/internal/mail"
	"monitor/internal/report"
)

// envMailStore is mailStore with testEnvs; collected records the environment
// of every Collect.
func envMailStore(t *testing.T, dir string, envs []Env) (s *Store, f *fakeSend, collected func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	s, f = Open(dir), &fakeSend{}
	s.UseEnvironments(envs, "prod2")
	s.UseMail(&mail.Service{
		Config:   config.Mail{Enabled: true, From: "rapor@sirket.example", AllowedDomains: []string{"sirket.example"}},
		Location: time.UTC, Send: f.send,
		Collect: func(env string, days int, now time.Time) mail.Data {
			mu.Lock()
			seen = append(seen, env)
			mu.Unlock()
			return mail.Data{Window: report.Window{From: "2026-12-07", To: "2026-12-13", Current: report.Totals{report.Rows: 1000}}}
		},
	})
	return s, f, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

func withEnv(schedule, env string) string {
	return strings.TrimSuffix(schedule, "}") + `,"environment":"` + env + `"}`
}

// A schedule sends its own environment's data; the default one is kept as ""
// (what 0.0.52 reads); an unknown environment or one for editors only is
// refused; the preview takes ?env=.
func TestMailScheduleEnvironment(t *testing.T) {
	dir := t.TempDir()
	s, f, collected := envMailStore(t, dir, testEnvs)
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	for body, want := range map[string]int{
		withEnv(goodSchedule, "nope"): 400, withEnv(goodSchedule, "sandbox"): 400, withEnv(goodSchedule, "../x"): 400,
	} {
		if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/x", access.RoleEditor, body)); rec.Code != want {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	for id, body := range map[string]string{"varsayilan": withEnv(goodSchedule, "prod2"), "bos": goodSchedule, "prod": withEnv(goodSchedule, "prod")} {
		if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/"+id, access.RoleEditor, body)); rec.Code != http.StatusNoContent {
			t.Fatalf("PUT %s: %d %s", id, rec.Code, rec.Body)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, mailFile))
	if strings.Count(string(raw), `"environment"`) != 1 || !strings.Contains(string(raw), `"environment":"prod"`) {
		t.Errorf("mail.json keeps the default environment by name: %s", raw)
	}
	for _, id := range []string{"varsayilan", "prod"} {
		if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/"+id+"/send", access.RoleEditor, "")); rec.Code != http.StatusAccepted {
			t.Fatalf("send %s: %d %s", id, rec.Code, rec.Body)
		}
	}
	for _, query := range []string{"", "?env=prod", "?env=sandbox"} {
		if rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/gunluk/preview"+query, access.RoleEditor, "")); rec.Code != http.StatusOK {
			t.Errorf("preview %q: %d", query, rec.Code)
		}
	}
	if got := strings.Join(collected(), ","); got != "prod2,prod,prod2,prod,sandbox" || len(f.sent) != 2 {
		t.Errorf("collected %s, sent %d", got, len(f.sent))
	}
	for _, query := range []string{"?env=nope", "?env=prod&env=prod2"} {
		if rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/gunluk/preview"+query, access.RoleEditor, "")); rec.Code != http.StatusNotFound || rec.Body.String() != "404 page not found\n" {
			t.Errorf("preview %q: %d %s", query, rec.Code, rec.Body)
		}
	}
}

// A schedule whose environment was removed (or is now for editors only) is
// not sent: its lastError says "Ortam bulunamadı ya da yalnız editörlere açık.", the log says why, and
// mail.json is kept as it is otherwise.
func TestMailScheduleOfARemovedEnvironmentIsNotSent(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := envMailStore(t, dir, testEnvs)
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/prod", access.RoleEditor, withEnv(dueSchedule(time.Now().UTC()), "prod")))
	for _, envs := range [][]Env{testEnvs[:1], {testEnvs[0], {ID: "prod", Name: "Prod", EditorsOnly: true}}} {
		gone, f, collected := envMailStore(t, dir, envs)
		logs := captureLog(t, func() { gone.tick(context.Background(), time.Now().UTC().Add(3*time.Minute)) })
		rec := serveMail(gone, mailRequest(http.MethodPost, "/api/mail/schedules/prod/send", access.RoleEditor, ""))
		got := getMail(t, gone)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), noEnvOrHidden) || len(f.sent) != 0 || len(collected()) != 0 {
			t.Errorf("send now: %d %s, sent %d, collected %v", rec.Code, rec.Body, len(f.sent), collected())
		}
		if len(got.Schedules) != 1 || got.Schedules[0].LastError != noEnvOrHidden || got.Schedules[0].Environment != "prod" {
			t.Errorf("schedules %+v", got.Schedules)
		}
		if !strings.Contains(logs, "send of schedule prod on schedule to 2 recipients failed") || strings.Contains(logs, "@") {
			t.Errorf("log: %s", logs)
		}
	}
}

// After a rollback to 0.0.52, which sets aside a mail.json with a schedule's
// environment, the roll forward puts it back (once, logged), when mail.json is
// missing and the newest set-aside copy reads; else nothing is restored.
func TestMailJSONSelfHealsOnRollForward(t *testing.T) {
	schedule := strings.Replace(withEnv(goodSchedule, "prod"), "Ayse@Sirket.example", "ayse@sirket.example", 1)
	good := `{"templates":{"gunluk":` + goodTemplate + `},"schedules":{"prod":` + schedule + `}}`
	write := func(t *testing.T, dir, name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("restored", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, mailFile+".bad-100", good)
		write(t, dir, mailFile+".bad-50", `{"broken":`)
		var s *Store
		logs := captureLog(t, func() { s, _, _ = envMailStore(t, dir, testEnvs) })
		if got := getMail(t, s); len(got.Schedules) != 1 || got.Schedules[0].Environment != "prod" || !s.mailEditable {
			t.Errorf("schedules %+v", got.Schedules)
		}
		if strings.Count(logs, "restored") != 1 || len(setAside(dir, mailFile)) != 1 {
			t.Errorf("log %s, set aside %q", logs, setAside(dir, mailFile))
		}
		logs = captureLog(t, func() { envMailStore(t, dir, testEnvs) })
		if strings.Contains(logs, "restored") {
			t.Errorf("restored twice: %s", logs)
		}
	})
	t.Run("newest does not read", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, mailFile+".bad-50", good)
		write(t, dir, mailFile+".bad-100", `{"templates":{},"schedules":{},"signature":"0.0.99"}`)
		var s *Store
		logs := captureLog(t, func() { s, _, _ = envMailStore(t, dir, testEnvs) })
		if got := getMail(t, s); len(got.Schedules) != 0 || strings.Contains(logs, "restored") || len(setAside(dir, mailFile)) != 2 {
			t.Errorf("schedules %+v, log %s", got.Schedules, logs)
		}
	})
	t.Run("mail.json there wins", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, mailFile, `{"templates":{},"schedules":{}}`)
		write(t, dir, mailFile+".bad-100", good)
		s, _, _ := envMailStore(t, dir, testEnvs)
		if got := getMail(t, s); len(got.Schedules) != 0 {
			t.Errorf("schedules %+v", got.Schedules)
		}
	})
}
