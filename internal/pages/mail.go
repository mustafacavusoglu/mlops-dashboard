package pages

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"monitor/internal/access"
	"monitor/internal/datafile"
	"monitor/internal/mail"
	"monitor/internal/screens"
	"monitor/internal/webui"
)

// The report e-mail routes (/api/mail) and their scheduler. Templates and
// schedules live in mail.json beside pages.json, written the same way
// (internal/datafile, the same lock and size limit) but read on their own: a
// bad mail.json is set aside as mail.json.bad-<unix> and mail starts empty,
// whatever pages.json holds, and the other way round. The routes are for
// editors only and their writes take the same guards as every other write
// (sameOrigin, JSON, maxBody).

// mailFile is the mail book's file in REPORT_DATA_DIR.
const mailFile = "mail.json"

// openMail reads dir/mail.json (see datafile.Load): strictly, every rule of
// mail.Book.Check. Writes to it stay off while it cannot be read or set aside.
// Only UseMail calls it: with mail off, mail.json is never read, cleaned or
// set aside, so a rollback to a build with mail off keeps it as it is.
func (s *Store) openMail() {
	if s.dir == "" {
		return
	}
	writable, err := datafile.Load(s.dir, mailFile, maxFile, time.Now(), func(data []byte) error {
		var b mail.Book
		if err := screens.Strict(data, &b); err != nil {
			return err
		}
		if err := b.Check(); err != nil {
			return err
		}
		s.read.Lock()
		s.mailBook = b
		s.read.Unlock()
		return nil
	})
	if err != nil {
		log.Printf("mail: %v", err)
	}
	s.mailEditable = writable
}

// moveMail moves the "mail" object a build of 0.0.52 before mail.json kept in
// pages.json (dev and test installs only; 0.0.52 was released with mail.json)
// into mail.json, as it is: a bad one is then set aside as mail.json, never
// as pages.json. A mail.json already there wins (a move whose pages.json write
// failed). Then pages.json is written without it; on a failure it keeps it
// until the next start.
func (s *Store) moveMail(legacy json.RawMessage) {
	_, err := os.Stat(filepath.Join(s.dir, mailFile))
	switch {
	case err == nil:
		log.Printf("mail: pages.json and %s both hold mail; %s is kept", mailFile, mailFile)
	case errors.Is(err, os.ErrNotExist):
		err = nil
		if string(legacy) != "null" {
			err = datafile.Save(s.dir, mailFile, maxFile, legacy)
		}
	}
	if err == nil {
		err = s.write(func(*file) error { return nil })
	}
	if err != nil {
		log.Printf("mail: moving the mail of pages.json to %s: %v", mailFile, err)
		return
	}
	log.Printf("mail: moved the mail templates and schedules from pages.json to %s", mailFile)
}

// writeMail is write for mail.json: change gets a copy of the book (its maps
// never nil), saved in the file first and in memory after.
func (s *Store) writeMail(change func(b *mail.Book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.book()
	next := mail.Book{Templates: maps.Clone(cur.Templates), Schedules: maps.Clone(cur.Schedules)}
	if next.Templates == nil {
		next.Templates = map[string]mail.Template{}
	}
	if next.Schedules == nil {
		next.Schedules = map[string]mail.Schedule{}
	}
	if err := change(&next); err != nil {
		return err
	}
	if err := s.save(mailFile, next); err != nil {
		return err
	}
	s.read.Lock()
	s.mailBook = next
	s.read.Unlock()
	return nil
}

// attempt is a schedule's current slot as the scheduler saw it: how often it
// failed and whether it went out (kept in memory as well, so a mail.json that
// cannot be written does not make a slot go out every minute).
type attempt struct {
	slot     time.Time
	failures int
	sent     bool
}

// manualGap is how often one schedule may be sent by hand; maxManual is how
// many sends by hand all schedules together may make in a manualGap.
const (
	manualGap = time.Minute
	maxManual = 20
)

// UseMail turns report e-mail on (MAIL_ENABLED) and reads mail.json; call it
// once, after Open and before serving.
func (s *Store) UseMail(m *mail.Service) {
	s.mail = m
	s.manual, s.tries = map[string]time.Time{}, map[string]attempt{}
	s.openMail()
}

// templateBody and scheduleBody are what an editor sends; the server's own
// fields (lastSent, lastError, updatedAt) are never taken from a body.
type templateBody struct {
	Title    string         `json:"title"`
	Period   string         `json:"period"`
	Sections []mail.Section `json:"sections"`
}

type scheduleBody struct {
	Template   string   `json:"template"`
	Frequency  string   `json:"frequency"`
	Weekday    int      `json:"weekday"`
	Time       string   `json:"time"`
	Recipients []string `json:"recipients"`
	Enabled    bool     `json:"enabled"`
	Subject    string   `json:"subject"`
}

var (
	errInUse = errors.New("template in use")
	errLimit = errors.New("too many")
)

func (s *Store) book() mail.Book {
	s.read.RLock()
	defer s.read.RUnlock()
	return s.mailBook
}

// MailHandler answers /api/mail and /api/mail/...: 404 when mail is off,
// 403 for anyone but an editor.
func (s *Store) MailHandler(role func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.mail == nil {
			http.NotFound(w, r)
			return
		}
		rest, _ := strings.CutPrefix(r.URL.Path, "/api/mail")
		parts := strings.Split(strings.TrimPrefix(rest, "/"), "/")
		var kind, id, action string
		switch {
		case rest == "":
		case len(parts) == 2 && (parts[0] == "templates" || parts[0] == "schedules"):
			kind, id = parts[0], parts[1]
		case len(parts) == 3 && (parts[0] == "templates" && parts[2] == "preview" || parts[0] == "schedules" && parts[2] == "send"):
			kind, id, action = parts[0], parts[1], parts[2]
		default:
			http.NotFound(w, r)
			return
		}
		allowed := []string{http.MethodPut, http.MethodDelete}
		switch {
		case kind == "" || action == "preview":
			allowed = []string{http.MethodGet}
		case action == "send":
			allowed = []string{http.MethodPost}
		}
		if !slices.Contains(allowed, r.Method) {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			fail(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if role(r) != access.RoleEditor {
			fail(w, http.StatusForbidden, "E-posta raporlarını yalnızca editörler yönetebilir.")
			return
		}
		if !mail.ID.MatchString(id) && kind != "" {
			fail(w, http.StatusNotFound, "Böyle bir şablon ya da gönderim yok.")
			return
		}
		switch {
		case kind == "":
			webui.WriteJSON(w, r, s.mailAnswer())
			return
		case action == "preview":
			s.preview(w, id)
			return
		}
		if !sameOrigin(r) {
			fail(w, http.StatusForbidden, "İstek uygulamanın kendi sayfasından gelmedi.")
			return
		}
		if action == "send" {
			s.sendNow(w, r, id)
			return
		}
		if !s.mailEditable {
			fail(w, http.StatusConflict, "Düzenleme kapalı: rapor diski (REPORT_DATA_DIR) yok ya da mail.json okunamadı.")
			return
		}
		var data []byte
		if r.Method == http.MethodPut {
			var ok bool
			if data, ok = readBody(w, r); !ok {
				return
			}
		}
		if kind == "templates" {
			s.writeTemplate(w, r, id, data)
		} else {
			s.writeSchedule(w, r, id, data)
		}
	})
}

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
	cfg := s.mail.Config
	return map[string]any{"enabled": true, "editable": s.mailEditable, "from": cfg.From, "allowedDomains": cfg.AllowedDomains,
		"timezone": s.mail.Location.String(), "templates": append(templates, custom...), "schedules": schedules}
}

func (s *Store) writeTemplate(w http.ResponseWriter, r *http.Request, id string, data []byte) {
	if _, builtin := mail.Builtins[id]; builtin {
		fail(w, http.StatusConflict, "Hazır şablonlar değiştirilemez ya da silinemez; kopyalayıp düzenleyin.")
		return
	}
	var t *mail.Template
	if data != nil {
		var body templateBody
		err := screens.Strict(data, &body)
		if err == nil {
			t = &mail.Template{Title: body.Title, Period: body.Period, Sections: body.Sections}
			err = mail.CheckTemplate(*t)
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "Şablon geçersiz: "+err.Error())
			return
		}
	}
	err := s.writeMail(func(b *mail.Book) error {
		_, exists := b.Templates[id]
		switch {
		case t == nil && !exists:
			return errNotFound
		case t == nil:
			for _, sc := range b.Schedules {
				if sc.Template == id {
					return errInUse
				}
			}
			delete(b.Templates, id)
		case !exists && len(b.Templates) >= mail.MaxTemplates:
			return errLimit
		default:
			b.Templates[id] = *t
		}
		return nil
	})
	if !mailSaved(w, "template "+id, err) {
		return
	}
	if t == nil {
		log.Printf("mail: audit: user %q deleted template %s", access.User(r), id)
	} else {
		log.Printf("mail: audit: user %q saved template %s (period %s, %d sections)", access.User(r), id, t.Period, len(t.Sections))
	}
}

func (s *Store) writeSchedule(w http.ResponseWriter, r *http.Request, id string, data []byte) {
	var sc *mail.Schedule
	now := time.Now().UTC().Truncate(time.Second)
	if data != nil {
		var body scheduleBody
		err := screens.Strict(data, &body)
		if err == nil {
			for i, address := range body.Recipients {
				body.Recipients[i] = strings.ToLower(strings.TrimSpace(address))
			}
			sc = &mail.Schedule{Template: body.Template, Frequency: body.Frequency, Weekday: body.Weekday, Time: body.Time,
				Recipients: body.Recipients, Enabled: body.Enabled, Subject: strings.TrimSpace(body.Subject), UpdatedAt: &now}
			err = mail.CheckSchedule(*sc, s.mail.Config.AllowedDomains)
		}
		if err == nil {
			if _, ok := s.book().Lookup(sc.Template); !ok {
				err = errors.New("no such template")
			}
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "Gönderim geçersiz: "+err.Error())
			return
		}
	}
	err := s.writeMail(func(b *mail.Book) error {
		old, exists := b.Schedules[id]
		switch {
		case sc == nil && !exists:
			return errNotFound
		case sc == nil:
			delete(b.Schedules, id)
		case !exists && len(b.Schedules) >= mail.MaxSchedules:
			return errLimit
		default:
			if _, ok := b.Lookup(sc.Template); !ok {
				return errNotFound // deleted meanwhile
			}
			sc.LastSent, sc.LastError = old.LastSent, old.LastError
			b.Schedules[id] = *sc
		}
		return nil
	})
	if !mailSaved(w, "schedule "+id, err) {
		return
	}
	s.mailMu.Lock()
	delete(s.tries, id)
	s.mailMu.Unlock()
	// the audit line: who, which schedule, how many recipients; never an address
	if sc == nil {
		log.Printf("mail: audit: user %q deleted schedule %s", access.User(r), id)
	} else {
		log.Printf("mail: audit: user %q saved schedule %s (template %s, %s %d %s, %d recipients, enabled %t)",
			access.User(r), id, sc.Template, sc.Frequency, sc.Weekday, sc.Time, len(sc.Recipients), sc.Enabled)
	}
}

func mailSaved(w http.ResponseWriter, what string, err error) bool {
	switch {
	case errors.Is(err, errInUse):
		fail(w, http.StatusConflict, "Şablon bir gönderimde kullanılıyor; önce gönderimi silin ya da değiştirin.")
	case errors.Is(err, errLimit):
		fail(w, http.StatusConflict, fmt.Sprintf("En çok %d şablon ve %d gönderim olabilir.", mail.MaxTemplates, mail.MaxSchedules))
	case errors.Is(err, errNotFound):
		fail(w, http.StatusNotFound, "Böyle bir şablon ya da gönderim yok.")
	case errors.Is(err, errTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "E-posta ayarları dosyası sınırı aşıyor.")
	default:
		return saved(w, what, err)
	}
	return false
}

// previewPolicy: the preview is shown in the app's own sandboxed iframe; it
// runs nothing and loads nothing.
const previewPolicy = "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox"

// preview answers GET /api/mail/templates/<id>/preview: the mail as it would
// be sent now, as HTML for the editor's iframe.
func (s *Store) preview(w http.ResponseWriter, id string) {
	t, ok := s.book().Lookup(id)
	if !ok {
		fail(w, http.StatusNotFound, "Böyle bir şablon yok.")
		return
	}
	msg, err := s.mail.Compose(t, "", time.Now())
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

// sendNow answers POST /api/mail/schedules/<id>/send: the schedule's mail,
// now, to its recipients; once a minute per schedule, maxManual a minute in all.
func (s *Store) sendNow(w http.ResponseWriter, r *http.Request, id string) {
	sc, ok := s.book().Schedules[id]
	if !ok {
		fail(w, http.StatusNotFound, "Böyle bir gönderim yok.")
		return
	}
	now := time.Now()
	s.mailMu.Lock()
	// the entries older than a minute limit nothing: dropped, so the map stays small
	for other, at := range s.manual {
		if now.Sub(at) >= manualGap {
			delete(s.manual, other)
		}
	}
	_, sent := s.manual[id]
	if sent || len(s.manual) >= maxManual {
		s.mailMu.Unlock()
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, fmt.Sprintf("Bir gönderim dakikada bir, bütün gönderimler dakikada en çok %d kez elle gönderilebilir.", maxManual))
		return
	}
	s.manual[id] = now
	s.mailMu.Unlock()
	// a client that goes away does not cut the conversation (mid DATA); Send
	// bounds it at 45 seconds
	if err := s.deliver(context.WithoutCancel(r.Context()), id, sc, now, "by user "+fmt.Sprintf("%q", access.User(r))); err != nil {
		fail(w, http.StatusBadGateway, mail.Failure)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte(`{"status":"sent"}` + "\n"))
}

// deliver composes and sends a schedule's mail, records the outcome in
// mail.json and writes the audit line (recipient count, never an address
// or the content).
func (s *Store) deliver(ctx context.Context, id string, sc mail.Schedule, now time.Time, who string) error {
	t, ok := s.book().Lookup(sc.Template)
	var err error
	if !ok {
		err = errors.New("template gone")
	}
	var msg mail.Message
	if err == nil {
		msg, err = s.mail.Compose(t, sc.Subject, now)
	}
	if err == nil {
		err = s.mail.Send(ctx, sc.Recipients, msg)
	}
	if err != nil {
		log.Printf("mail: audit: send of schedule %s %s to %d recipients failed: %s", id, who, len(sc.Recipients), mail.Describe(err))
	} else {
		log.Printf("mail: audit: sent schedule %s (template %s) %s to %d recipients", id, sc.Template, who, len(sc.Recipients))
	}
	if s.mailEditable {
		writeErr := s.writeMail(func(b *mail.Book) error {
			cur, ok := b.Schedules[id]
			if !ok {
				return errNotFound // deleted meanwhile: nothing to record
			}
			if err != nil {
				cur.LastError = mail.Failure
			} else {
				at := now.UTC().Truncate(time.Second)
				cur.LastSent, cur.LastError = &at, ""
			}
			b.Schedules[id] = cur
			return nil
		})
		if writeErr != nil && !errors.Is(writeErr, errNotFound) {
			log.Printf("mail: recording schedule %s: %v", id, writeErr)
		}
	}
	return err
}

// RunMail is the scheduler: every minute, in REPORT_TIMEZONE, it sends each
// schedule that is due (mail.Due), at most once per slot, retrying a failed
// one at the next minutes up to mail.MaxAttempts times. Off: it returns.
func (s *Store) RunMail(ctx context.Context) {
	if s.mail == nil {
		return
	}
	ticker := time.NewTicker(mail.Tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.tick(ctx, now)
		}
	}
}

// tick sends what is due at now.
func (s *Store) tick(ctx context.Context, now time.Time) {
	for id, sc := range s.book().Schedules {
		slot, due := mail.Due(sc, now, s.mail.Location)
		if !due {
			continue
		}
		s.mailMu.Lock()
		a := s.tries[id]
		if !a.slot.Equal(slot) {
			a = attempt{slot: slot}
		}
		skip := a.sent || a.failures >= mail.MaxAttempts
		s.mailMu.Unlock()
		if skip || ctx.Err() != nil {
			continue
		}
		if err := s.deliver(ctx, id, sc, now, "on schedule"); err != nil {
			a.failures++
		} else {
			a.sent = true
		}
		s.mailMu.Lock()
		s.tries[id] = a
		s.mailMu.Unlock()
	}
}
