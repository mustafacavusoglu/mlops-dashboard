package pages

// The environments a report mail shows: the schedule's own and its template
// sections' (0.0.53). Every one must be listed and not for editors only, when
// a schedule is saved, when its template is, and at every send.

import (
	"cmp"
	"errors"
	"slices"

	"monitor/internal/mail"
)

// noEnvOrHidden refuses a schedule whose mail would show an environment not
// listed or for editors only, and is the lastError of one errNoEnv stopped.
const noEnvOrHidden = "Ortam bulunamadı ya da yalnız editörlere açık."

// kindTwice refuses a schedule whose mail would show a kind (metric aside)
// twice for one environment, and is the lastError of one errKindTwice stopped.
const kindTwice = "Şablonda aynı bölüm aynı ortam için iki kez var."

// errKindTwice: two sections of one kind resolve to one environment (a
// section's own, else the schedule's), though their ids as written differ.
var errKindTwice = errors.New("a kind is in the mail twice for one environment")

// scheduleEnv is the environment sc sends: its own, else the default one.
func (s *Store) scheduleEnv(sc mail.Schedule) string { return cmp.Or(sc.Environment, s.defaultEnv) }

// sectionEnvs resolve the sections of sc's mail: none named, the schedule's
// environment; mail.DefaultEnvironment, the default one.
func (s *Store) sectionEnvs(sc mail.Schedule) mail.EnvIDs {
	return mail.EnvIDs{Schedule: s.scheduleEnv(sc), Default: s.defaultEnv}
}

// sendable is nil when every environment sc's mail of template t carries may
// leave the app (shareable), the schedule's own and its sections', else
// errNoEnv: a viewer's data never comes from an environment for editors only;
// and when no kind (metric aside) is in it twice for one environment, each
// section resolved (its own; "@default", the default; none, the schedule's,
// else the default), else errKindTwice.
func (s *Store) sendable(t mail.Template, sc mail.Schedule) error {
	ids := s.sectionEnvs(sc)
	switch {
	case !s.shareable(ids.Schedule) || slices.ContainsFunc(t.Environments(ids), func(id string) bool { return !s.shareable(id) }):
		return errNoEnv
	case t.RepeatedKind(ids) != 0:
		return errKindTwice
	}
	return nil
}

// envName names environment id in a mail's titles: its name, else its id.
func (s *Store) envName(id string) string {
	env, _ := s.env(id)
	return cmp.Or(env.Name, id)
}
