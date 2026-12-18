package pages

// Sending report mail: by hand (POST /api/mail/schedules/<id>/send, whose
// guards MailHandler in mail.go holds) and on schedule (RunMail).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"monitor/internal/access"
	"monitor/internal/mail"
)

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
	err := s.deliver(context.WithoutCancel(r.Context()), id, sc, now, "by user "+fmt.Sprintf("%q", access.User(r)))
	switch {
	case errors.Is(err, errNoEnv):
		fail(w, http.StatusConflict, noEnvOrHidden)
		return
	case errors.Is(err, errKindTwice):
		fail(w, http.StatusConflict, kindTwice)
		return
	case err != nil:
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
// or the content). A schedule whose mail shows an environment no longer
// listed (or now for editors only), its own or a section's, is not sent:
// errNoEnv, and its lastError says so; nor one that would show a kind twice
// for one environment (errKindTwice: a template stored naming the default
// environment, or the default changed since).
func (s *Store) deliver(ctx context.Context, id string, sc mail.Schedule, now time.Time, who string) error {
	t, ok := s.book().Lookup(sc.Template)
	var err error
	if !ok {
		err = errors.New("template gone")
	} else {
		err = s.sendable(t, sc)
	}
	var msg mail.Message
	if err == nil {
		msg, err = s.mail.Compose(t, s.scheduleEnv(sc), sc.Subject, now, s.envName)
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
			switch {
			case errors.Is(err, errNoEnv):
				cur.LastError = noEnvOrHidden
			case errors.Is(err, errKindTwice):
				cur.LastError = kindTwice
			case err != nil:
				cur.LastError = mail.Failure
			default:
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
