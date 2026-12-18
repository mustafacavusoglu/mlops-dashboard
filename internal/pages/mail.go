package pages

import (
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
	// a mail.json an older build set aside (an environment, a width or the wide
	// layout, after a rollback to 0.0.52) comes back when this build reads it (datafile.Restore)
	restored, err := datafile.Restore(s.dir, mailFile, maxFile, func(data []byte) error {
		_, err := decodeBook(data)
		return err
	})
	if err != nil {
		log.Printf("mail: restoring a set-aside %s: %v", mailFile, err)
	} else if restored {
		log.Printf("mail: %s was missing; restored its newest set-aside copy, which this build reads", mailFile)
	}
	writable, err := datafile.Load(s.dir, mailFile, maxFile, time.Now(), func(data []byte) error {
		b, err := decodeBook(data)
		if err == nil {
			s.read.Lock()
			s.mailBook = b
			s.read.Unlock()
		}
		return err
	})
	if err != nil {
		log.Printf("mail: %v", err)
	}
	s.mailEditable = writable
}

// decodeBook reads mail.json strictly, every rule of mail.Book.Check. A
// schedule's or a section's environment is checked for its form only: one no
// longer listed stops the schedules that would show it (deliver), not the file.
func decodeBook(data []byte) (mail.Book, error) {
	var b mail.Book
	if err := screens.Strict(data, &b); err != nil {
		return b, err
	}
	return b, b.Check()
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
	if err := s.save(s.dir, mailFile, next); err != nil {
		return err
	}
	s.read.Lock()
	s.mailBook = next
	s.read.Unlock()
	return nil
}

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
	Layout   string         `json:"layout"`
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
	// Environment is the environment whose data goes out; "" the default one.
	Environment string `json:"environment"`
}

var (
	errInUse = errors.New("template in use")
	errLimit = errors.New("too many")
	errNoEnv = errors.New("an environment of the schedule's mail is not listed, or is for editors only")
	// errEnvInUse: a template edit would make a schedule of it send such an environment
	errEnvInUse = errors.New("a schedule would send an environment not listed or for editors only")
	// errKindInUse: a template edit would make a schedule of it show a kind twice for one environment
	errKindInUse = errors.New("a schedule would show a kind twice for one environment")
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
			s.preview(w, r, id)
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
			// a section naming the default environment is kept as "" (the
			// schedule's), as a schedule's is: one kind cannot then stand twice
			// for the default environment under two spellings
			for i := range body.Sections {
				if body.Sections[i].Environment == s.defaultEnv {
					body.Sections[i].Environment = ""
				}
			}
			t = &mail.Template{Title: body.Title, Period: body.Period, Layout: body.Layout, Sections: body.Sections}
			err = mail.CheckTemplate(*t)
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "Şablon geçersiz: "+err.Error())
			return
		}
		// a section may name only a listed environment (editors may preview one
		// for editors only; a schedule may not send it)
		for i, sec := range t.Sections {
			if _, ok := s.env(sec.Environment); sec.Environment != "" && !ok {
				fail(w, http.StatusBadRequest, fmt.Sprintf("Şablon geçersiz: %d. bölümün ortamı bulunamadı.", i+1))
				return
			}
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
			for _, sc := range b.Schedules {
				if sc.Template != id {
					continue
				}
				switch err := s.sendable(*t, sc); {
				case errors.Is(err, errKindTwice):
					return errKindInUse
				case err != nil:
					return errEnvInUse
				}
			}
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
			if body.Environment != s.defaultEnv {
				sc.Environment = body.Environment // the default one is kept as "", which 0.0.52 reads
			}
			err = mail.CheckSchedule(*sc, s.mail.Config.AllowedDomains)
		}
		var t mail.Template
		if err == nil {
			var ok bool
			if t, ok = s.book().Lookup(sc.Template); !ok {
				err = errors.New("no such template")
			}
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "Gönderim geçersiz: "+err.Error())
			return
		}
		// not listed, or for editors only: a mail goes to whoever it is sent to;
		// or a kind twice for one environment once each section is resolved
		if err := s.sendable(t, *sc); err != nil {
			mailSaved(w, "schedule "+id, err)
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
			t, ok := b.Lookup(sc.Template)
			switch {
			case !ok:
				return errNotFound // deleted meanwhile
			}
			if err := s.sendable(t, *sc); err != nil {
				return err // changed meanwhile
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
		log.Printf("mail: audit: user %q saved schedule %s (template %s, environment %q, %s %d %s, %d recipients, enabled %t)",
			access.User(r), id, sc.Template, s.scheduleEnv(*sc), sc.Frequency, sc.Weekday, sc.Time, len(sc.Recipients), sc.Enabled)
	}
}
