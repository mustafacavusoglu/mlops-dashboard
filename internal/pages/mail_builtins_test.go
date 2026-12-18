package pages

// The built-ins of 0.0.54: their purpose and suggested schedule in answers
// only, a schedule on a new one across a rollback, and a custom template on a
// new built-in's id across the upgrade.

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"monitor/internal/access"
	"monitor/internal/mail"
)

// GET /api/mail gives every built-in its purpose and suggestion, a custom
// template neither; a template body carrying one is refused.
func TestMailBuiltinSuggestions(t *testing.T) {
	s, _ := mailStore(t, t.TempDir())
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	got := getMail(t, s)
	if len(got.Templates) != len(mail.BuiltinIDs)+1 {
		t.Fatalf("%d templates", len(got.Templates))
	}
	for _, tpl := range got.Templates {
		if tpl.Builtin != (tpl.Description != "" && tpl.Suggest != nil) {
			t.Errorf("%s: builtin %t, description %q, suggest %+v", tpl.ID, tpl.Builtin, tpl.Description, tpl.Suggest)
		}
		if tpl.ID == "yonetim-haftalik" && *tpl.Suggest != (mail.Suggest{Frequency: "weekly", Weekday: 5, Time: "17:30"}) {
			t.Errorf("managers' suggestion %+v", tpl.Suggest)
		}
	}
	for _, extra := range []string{`"suggest":{"frequency":"daily","time":"08:30"}`, `"description":"x"`, `"builtin":true`} {
		body := strings.Replace(goodTemplate, `"title"`, extra+`,"title"`, 1)
		if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/kopya", access.RoleEditor, body)); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", extra, rec.Code)
		}
	}
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk-llm", access.RoleEditor, goodTemplate)); rec.Code != http.StatusConflict {
		t.Errorf("new built-in overwritten: %d", rec.Code)
	}
}

// A schedule on a new built-in: 0.0.53 knows none of them, so it sets
// mail.json aside (template not found); the roll forward restores it.
func TestMailJSONWithNewBuiltinSelfHeals(t *testing.T) {
	dir := t.TempDir()
	s, _ := mailStore(t, dir)
	body := strings.Replace(goodSchedule, `"gunluk"`, `"gunluk-platform"`, 1)
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, body)); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if slices.Contains([]string{"haftalik-batch", "haftalik-llm", "haftalik-litellm"}, s.book().Schedules["sabah"].Template) {
		t.Fatal("0.0.53 would read it")
	}
	// what 0.0.53 does with a mail.json it cannot read
	if err := os.Rename(filepath.Join(dir, mailFile), filepath.Join(dir, mailFile+".bad-100")); err != nil {
		t.Fatal(err)
	}
	var back *Store
	logs := captureLog(t, func() { back, _ = mailStore(t, dir) })
	if got := getMail(t, back); len(got.Schedules) != 1 || got.Schedules[0].Template != "gunluk-platform" || !back.mailEditable ||
		!strings.Contains(logs, "restored") || len(setAside(dir, mailFile)) != 0 {
		t.Errorf("schedules %+v, log %s", got.Schedules, logs)
	}
}

// A 0.0.53 custom template on an id that is a built-in's now is kept under
// "<id>-ozel" with its schedules, not set aside with the whole mail.json.
func TestMailJSONCustomTemplateOnNewBuiltinID(t *testing.T) {
	dir := t.TempDir()
	schedule := strings.Replace(strings.Replace(goodSchedule, "Ayse@Sirket.example", "ayse@sirket.example", 1), `"gunluk"`, `"gunluk-batch"`, 1)
	book := `{"templates":{"gunluk-batch":` + goodTemplate + `},"schedules":{"sabah":` + schedule + `}}`
	if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	var s *Store
	logs := captureLog(t, func() { s, _ = mailStore(t, dir) })
	kept, ok := s.book().Templates["gunluk-batch-ozel"]
	if !ok || kept.Title != "Günlük özet" || s.book().Schedules["sabah"].Template != "gunluk-batch-ozel" || !s.mailEditable ||
		len(setAside(dir, mailFile)) != 0 || !strings.Contains(logs, "kept as gunluk-batch-ozel") {
		t.Errorf("book %+v, log %s", s.book(), logs)
	}
	if tpl, _ := s.book().Lookup("gunluk-batch"); !tpl.Builtin {
		t.Error("the built-in is shadowed")
	}
}
