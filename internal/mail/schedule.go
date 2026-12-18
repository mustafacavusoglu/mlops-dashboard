package mail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"strconv"
	"time"

	"monitor/internal/config"
)

// Scheduling rules.
const (
	// MissedWindow: a slot missed while the pod was down is sent when it is
	// younger than this; an older one is skipped.
	MissedWindow = 6 * time.Hour
	// MaxAttempts per slot; after them the slot is given up until the next one.
	MaxAttempts = 3
	// Tick is how often the scheduler looks.
	Tick = time.Minute
)

// Slot is the latest time at or before now when s was due, in loc: today's
// (or the weekday's) HH:MM as a local wall-clock time, so a DST change moves
// it with the clock. A schedule with a bad time has none (zero).
func Slot(s Schedule, now time.Time, loc *time.Location) time.Time {
	if !clock.MatchString(s.Time) {
		return time.Time{}
	}
	hh, _ := strconv.Atoi(s.Time[:2])
	mm, _ := strconv.Atoi(s.Time[3:])
	local := now.In(loc)
	back := 0
	if s.Frequency == "weekly" {
		back = (int(local.Weekday()) - s.Weekday%7 + 7) % 7
	}
	at := func(back int) time.Time {
		return time.Date(local.Year(), local.Month(), local.Day()-back, hh, mm, 0, 0, loc)
	}
	slot := at(back)
	if slot.After(now) {
		step := 1
		if s.Frequency == "weekly" {
			step = 7
		}
		slot = at(back + step)
	}
	return slot
}

// Due reports whether s should be sent now, and for which slot: it is
// enabled, its slot has not been sent (LastSent before it), was not before
// the schedule was saved, and is less than MissedWindow old.
func Due(s Schedule, now time.Time, loc *time.Location) (time.Time, bool) {
	slot := Slot(s, now, loc)
	switch {
	case !s.Enabled || slot.IsZero():
		return slot, false
	case s.LastSent != nil && !s.LastSent.Before(slot):
		return slot, false
	case s.UpdatedAt != nil && slot.Before(*s.UpdatedAt):
		return slot, false
	}
	return slot, now.Sub(slot) < MissedWindow
}

// Service makes and sends report mail. Collect gives environment env's data
// ("" for the default environment) of a period of n closed days as of now;
// the caller has checked that env exists; it gives no figures of an
// environment for editors only. Preview is Collect for the editors' preview
// only, which may read one (nil: Collect); Compose, which every send takes,
// never calls it. Send delivers (Sender.Send).
type Service struct {
	Config   config.Mail
	Location *time.Location
	Collect  func(env string, days int, now time.Time) Data
	Preview  func(env string, days int, now time.Time) Data
	Send     func(ctx context.Context, to []string, msg Message) error
}

// Compose renders t as of now: each section with its environment's data
// (env.Of), each environment collected once; name names an
// environment in the titles when the mail shows more than one. The caller
// has checked that every one of them may be sent. Subject "" takes the default.
func (m *Service) Compose(t Template, env EnvIDs, subject string, now time.Time, name func(id string) string) (Message, error) {
	return m.compose(m.Collect, t, env, subject, now, name)
}

// ComposePreview is Compose with the data of Preview: for an editor's
// preview, never for a mail that is sent.
func (m *Service) ComposePreview(t Template, env EnvIDs, now time.Time, name func(id string) string) (Message, error) {
	collect := m.Preview
	if collect == nil {
		collect = m.Collect
	}
	return m.compose(collect, t, env, "", now, name)
}

func (m *Service) compose(collect func(string, int, time.Time) Data, t Template, env EnvIDs, subject string, now time.Time, name func(id string) string) (Message, error) {
	src := Sources{Default: env.Schedule, Local: env.Default, Envs: map[string]Source{}}
	for _, id := range t.Environments(env) {
		src.Envs[id] = Source{Name: name(id), Data: collect(id, Periods[t.Period], now)}
	}
	return RenderSources(t, src, subject, now.In(m.Location))
}

// Failure is the generic text kept in a schedule's lastError and shown to editors.
const Failure = "Gönderilemedi; ayrıntı pod logunda."

// Describe is an error as it may be logged: an SMTP reply by its code only
// (its text may repeat an address), anything else as it is (no address in it).
func Describe(err error) string {
	var reply *textproto.Error
	var netErr net.Error
	switch {
	case errors.As(err, &reply):
		return fmt.Sprintf("SMTP reply %d", reply.Code)
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	}
	return err.Error()
}
