package pages

// Attack tests of the per-section environments (0.0.53 security round, mail
// addendum). Each failed before its fix (docs/guvenlik-incelemesi.md, M26).

import (
	"net/http"
	"strings"
	"testing"

	"monitor/internal/access"
)

// The rule "every kind but metric is in a template once at most per
// environment" (mail.CheckTemplate, web templatePayload) compares the
// section's string, not the environment the section resolves to. Two sections
// of one kind, one with no environment and one naming the environment the
// absent one resolves to, pass every check and the mail shows the kind twice
// for one environment:
//   - a template naming the DEFAULT environment explicitly beside an absent one
//     (writeSchedule normalises the default id to "" for a schedule; writeTemplate
//     does not for a section);
//   - a schedule whose own environment is the one a section names explicitly.
//
// The web editor leads to the first (TemplateDialog offers a kind again once
// the one in the list names an environment). Low: no data crosses an
// environment; the invariant the model and the editor state does not hold.
func TestAttackKindTwiceForOneEnvironmentThroughResolution(t *testing.T) {
	s, _, _ := envMailStore(t, t.TempDir(), testEnvs)
	put := func(path, body string) (int, string) {
		rec := serveMail(s, mailRequest(http.MethodPut, path, access.RoleEditor, body))
		return rec.Code, rec.Body.String()
	}
	// 1. the default environment named explicitly beside the absent one (prod2 is the default)
	explicitDefault := `{"title":"a","period":"7d","sections":[{"kind":"summary"},{"kind":"summary","environment":"prod2"}]}`
	if code, body := put("/api/mail/templates/ikikez", explicitDefault); code != http.StatusBadRequest {
		t.Errorf("a template with summary twice for the default environment was saved: %d %s", code, body)
		rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/ikikez/preview", access.RoleEditor, ""))
		if n := strings.Count(rec.Body.String(), "Dönem özeti"); n != 1 {
			t.Errorf("the preview shows the summary of one environment %d times", n)
		}
	}
	// 2. the schedule's environment is the one a section names explicitly
	viaSchedule := `{"title":"a","period":"7d","sections":[{"kind":"gpu"},{"kind":"gpu","environment":"prod"}]}`
	if code, body := put("/api/mail/templates/prodda", viaSchedule); code != http.StatusNoContent {
		t.Fatalf("the template alone is fine (its sections resolve to two environments by default): %d %s", code, body)
	}
	if code, body := put("/api/mail/schedules/x", withEnv(strings.Replace(goodSchedule, "gunluk", "prodda", 1), "prod")); code != http.StatusBadRequest {
		t.Errorf("a schedule making both gpu sections show Prod was saved: %d %s", code, body)
	}
}
