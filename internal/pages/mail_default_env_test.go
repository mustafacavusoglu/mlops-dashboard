package pages

// The section environment "@default" (mail.DefaultEnvironment) and the
// comparison built-in of 0.0.55: Prod beside the default environment.

import (
	"cmp"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"monitor/internal/access"
	"monitor/internal/mail"
)

// "@default" is kept as written (a pin; the default's own id still becomes
// absent), resolves to the default environment whatever the schedule's, and
// odd spellings of it are refused.
func TestMailDefaultEnvironmentSection(t *testing.T) {
	s, f, collected := envMailStore(t, t.TempDir(), testEnvs)
	put := func(path, body string) *http.Response {
		return serveMail(s, mailRequest(http.MethodPut, path, access.RoleEditor, body)).Result()
	}
	body := `{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"@default"},{"kind":"summary","environment":"prod2"}]}`
	if r := put("/api/mail/templates/yan", body); r.StatusCode != http.StatusNoContent {
		t.Fatalf("%d", r.StatusCode)
	}
	if tpl, _ := s.book().Lookup("yan"); tpl.Sections[1].Environment != mail.DefaultEnvironment || tpl.Sections[2].Environment != "" {
		t.Errorf("sections %+v", tpl.Sections)
	}
	for _, env := range []string{"@Default", "@default ", "@prod", "@", "__proto__", "constructor", "@default\\n"} {
		odd := `{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"` + env + `"}]}`
		if r := put("/api/mail/templates/tek", odd); r.StatusCode != http.StatusBadRequest {
			t.Errorf("section environment %q: %d", env, r.StatusCode)
		}
	}
	// a schedule may not name it
	if r := put("/api/mail/schedules/x", withEnv(strings.Replace(goodSchedule, "gunluk", "yan", 1), "@default")); r.StatusCode != http.StatusBadRequest {
		t.Errorf("schedule on @default: %d", r.StatusCode)
	}
	// on Prod: the gpu of Prod beside the default's, each collected once
	if r := put("/api/mail/schedules/x", withEnv(strings.Replace(goodSchedule, "gunluk", "yan", 1), "prod")); r.StatusCode != http.StatusNoContent {
		t.Fatalf("schedule on prod: %d", r.StatusCode)
	}
	if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/x/send", access.RoleEditor, "")); rec.Code != http.StatusAccepted || len(f.sent) != 1 {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	if got := strings.Join(collected(), ","); got != "prod,prod2" {
		t.Errorf("collected %s", got)
	}
	// on the default environment both gpu sections show it: refused, as the comparison built-in is
	if r := put("/api/mail/schedules/y", strings.Replace(goodSchedule, "gunluk", "yan", 1)); r.StatusCode != http.StatusBadRequest {
		t.Errorf("schedule on the default: %d", r.StatusCode)
	}
}

// The comparison built-in sets the schedule's environment beside the default
// one: on Prod it is saved and shows both; on the default environment (or
// none, which is the default) it is refused with the Turkish text.
func TestMailComparisonBuiltin(t *testing.T) {
	s, _, collected := envMailStore(t, t.TempDir(), testEnvs)
	body := strings.Replace(goodSchedule, `"gunluk"`, `"karsilastirma-batch-litellm"`, 1)
	for env, want := range map[string]int{"prod": http.StatusNoContent, "prod2": http.StatusBadRequest, "": http.StatusBadRequest} {
		b := body
		if env != "" {
			b = withEnv(body, env)
		}
		rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/k-"+cmp.Or(env, "yok"), access.RoleEditor, b))
		if rec.Code != want || (want == http.StatusBadRequest && !strings.Contains(rec.Body.String(), kindTwice)) {
			t.Errorf("on %q: %d %s", env, rec.Code, rec.Body)
		}
	}
	rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/karsilastirma-batch-litellm/preview?env=prod", access.RoleEditor, ""))
	if got := collected(); rec.Code != http.StatusOK || !slices.Equal(got, []string{"prod", "prod2"}) ||
		!strings.Contains(rec.Body.String(), "Prod · Günlük tahmin edilen satır") || !strings.Contains(rec.Body.String(), "Prod2 (UAT) · Günlük tahmin edilen satır") {
		t.Errorf("preview %d, collected %v", rec.Code, got)
	}
}

// A section on "@default" and a schedule on a 0.0.55 built-in: 0.0.54 knows
// neither, so it sets mail.json aside; the roll forward restores it.
func TestMailJSONWithDefaultEnvironmentSelfHeals(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := envMailStore(t, dir, testEnvs)
	tpl := `{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"@default"}]}`
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/yan", access.RoleEditor, tpl)); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	body := withEnv(strings.Replace(goodSchedule, `"gunluk"`, `"haftalik-ekip-ozeti"`, 1), "prod")
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/ekip", access.RoleEditor, body)); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// what 0.0.54 does with a mail.json it cannot read
	if err := os.Rename(filepath.Join(dir, mailFile), filepath.Join(dir, mailFile+".bad-100")); err != nil {
		t.Fatal(err)
	}
	var back *Store
	logs := captureLog(t, func() { back, _, _ = envMailStore(t, dir, testEnvs) })
	got, _ := back.book().Lookup("yan")
	if len(got.Sections) != 2 || got.Sections[1].Environment != mail.DefaultEnvironment || back.book().Schedules["ekip"].Template != "haftalik-ekip-ozeti" ||
		!back.mailEditable || !strings.Contains(logs, "restored") || len(setAside(dir, mailFile)) != 0 {
		t.Errorf("template %+v, schedules %+v, log %s", got, back.book().Schedules, logs)
	}
}
