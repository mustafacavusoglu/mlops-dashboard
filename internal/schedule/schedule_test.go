package schedule

import "testing"

func TestParseNeverPanics(t *testing.T) {
	for _, spec := range []string{"TZ=UTC", "CRON_TZ=Europe/Istanbul", "TZ=", "", "* * *", "61 * * * *"} {
		if s, err := Parse(spec); err == nil || s != nil {
			t.Errorf("Parse(%q) = %v, %v; want an error", spec, s, err)
		}
	}
	for _, spec := range []string{"0 7 * * 1-5", "CRON_TZ=Europe/Istanbul 0 7 * * *", "@daily"} {
		if _, err := Parse(spec); err != nil {
			t.Errorf("Parse(%q): %v", spec, err)
		}
	}
}
