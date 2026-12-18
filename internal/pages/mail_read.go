package pages

// The report e-mail routes that read (MailHandler in mail.go holds their
// guards): the editors' settings, templates and schedules, and a preview.

import (
	"cmp"
	"log"
	"monitor/internal/mail"
	"net/http"
	"slices"
	"time"
)

// mailAnswer is GET /api/mail: the settings an editor needs (never the SMTP
// user or password), the built-in and saved templates and the schedules.
func (s *Store) mailAnswer() map[string]any {
	b := s.book()
	templates := []mail.Template{}
	for _, id := range mail.BuiltinIDs {
		t, _ := b.Lookup(id)
		templates = append(templates, t)
	}
	var custom []mail.Template
	for id := range b.Templates {
		t, _ := b.Lookup(id)
		custom = append(custom, t)
	}
	slices.SortFunc(custom, func(a, b mail.Template) int { return cmp.Compare(a.ID, b.ID) })
	schedules := []mail.Schedule{}
	for id, sc := range b.Schedules {
		sc.ID = id
		schedules = append(schedules, sc)
	}
	slices.SortFunc(schedules, func(a, b mail.Schedule) int { return cmp.Compare(a.ID, b.ID) })
	// the environments a section may name, editors-only ones marked: the
	// editor offers those for the preview only (a schedule may not send them)
	type env struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Default     bool   `json:"default"`
		EditorsOnly bool   `json:"editorsOnly"`
	}
	envs := []env{}
	for _, e := range s.envs {
		envs = append(envs, env{e.ID, e.Name, e.ID == s.defaultEnv, e.EditorsOnly})
	}
	cfg := s.mail.Config
	return map[string]any{"enabled": true, "editable": s.mailEditable, "from": cfg.From, "allowedDomains": cfg.AllowedDomains,
		"timezone": s.mail.Location.String(), "templates": append(templates, custom...), "schedules": schedules, "environments": envs}
}

// previewPolicy: the preview is shown in the app's own sandboxed iframe; it
// runs nothing and loads nothing.
const previewPolicy = "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox"

// preview answers GET /api/mail/templates/<id>/preview: the mail as it would
// be sent now, as HTML for the editor's iframe, with the data of the env
// parameter's environment (the default one when absent; an unknown one is the
// 404 of an unknown route; editors may preview one for editors only).
func (s *Store) preview(w http.ResponseWriter, r *http.Request, id string) {
	env, ok := s.queryEnv(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	t, ok := s.book().Lookup(id)
	if !ok {
		fail(w, http.StatusNotFound, "Böyle bir şablon yok.")
		return
	}
	// the editors' data path: an editors-only environment shows its figures here (MailHandler let only an editor in)
	msg, err := s.mail.ComposePreview(t, mail.EnvIDs{Schedule: env, Default: s.defaultEnv}, time.Now(), s.envName)
	if err != nil {
		log.Printf("mail: preview %s: %v", id, err)
		fail(w, http.StatusInternalServerError, "Önizleme hazırlanamadı.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", previewPolicy)
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(msg.HTML)
}
