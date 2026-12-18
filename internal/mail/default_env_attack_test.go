package mail

// Attack tests of DefaultEnvironment ("@default", 0.0.55 security round) in
// the renderer and the composer: a pinned section never borrows another
// environment's figures, and the pin resolves the same way everywhere.

import (
	"strings"
	"testing"
	"time"
)

// Sources without Local (a caller of RenderSources that predates the pin):
// a section on "@default" resolves to "", which no environment is, so it
// shows no figures, never the schedule's environment's (fail closed).
func TestAttackPinnedDefaultWithoutLocalShowsNothing(t *testing.T) {
	src := SampleSources(7)
	src.Default, src.Local = "prod", ""
	tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "metric", Metric: "rows", View: "total", Environment: DefaultEnvironment}}}
	msg, err := RenderSources(tpl, src, "", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	prod := busier(Sample(7), 2.6).Window.Current[`rows`]
	for _, figure := range []string{number(prod), number(Sample(7).Window.Current[`rows`])} {
		if figure != "" && strings.Contains(string(msg.HTML), figure) {
			t.Errorf("a pinned section without a Local environment shows %s", figure)
		}
	}
}

// Compose collects the pinned environment once under its own id and names
// it in the titles with the default environment's name, not "@default".
func TestAttackComposeNamesThePinnedEnvironment(t *testing.T) {
	var collected []string
	m := &Service{Location: time.UTC, Collect: func(env string, days int, now time.Time) Data {
		collected = append(collected, env)
		return Sample(days)
	}}
	tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "gpu"}, {Kind: "gpu", Environment: DefaultEnvironment}}}
	msg, err := m.Compose(tpl, EnvIDs{Schedule: "prod", Default: "prod2"}, "", SampleTime(), func(id string) string { return "<" + id + ">" })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(collected, ",") != "prod,prod2" {
		t.Errorf("collected %v", collected)
	}
	html := string(msg.HTML)
	if strings.Contains(html, "@default") || strings.Contains(msg.Text, "@default") || !strings.Contains(html, "&lt;prod2&gt;") {
		t.Errorf("titles: %s", msg.Text)
	}
}
