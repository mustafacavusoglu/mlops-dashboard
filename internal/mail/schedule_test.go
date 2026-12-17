package mail

import (
	"testing"
	"time"
)

func TestSlotDailyAndWeekly(t *testing.T) {
	istanbul, _ := time.LoadLocation("Europe/Istanbul")
	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, istanbul); return v }
	daily := Schedule{Frequency: "daily", Time: "08:30", Enabled: true}
	weekly := Schedule{Frequency: "weekly", Weekday: 1, Time: "09:00", Enabled: true} // Monday
	sunday := Schedule{Frequency: "weekly", Weekday: 7, Time: "18:00", Enabled: true}
	for _, c := range []struct {
		s         Schedule
		now, want string
	}{
		{daily, "2026-12-16 08:30", "2026-12-16 08:30"},
		{daily, "2026-12-16 08:29", "2026-12-15 08:30"},
		{daily, "2026-12-16 23:59", "2026-12-16 08:30"},
		{weekly, "2026-12-14 09:00", "2026-12-14 09:00"}, // Monday
		{weekly, "2026-12-14 08:59", "2026-12-07 09:00"},
		{weekly, "2026-12-17 12:00", "2026-12-14 09:00"}, // Thursday
		{sunday, "2026-12-20 18:05", "2026-12-20 18:00"},
		{sunday, "2026-12-19 18:05", "2026-12-13 18:00"},
	} {
		if got := Slot(c.s, at(c.now), istanbul); !got.Equal(at(c.want)) {
			t.Errorf("%+v at %s: slot %s, want %s", c.s, c.now, got, c.want)
		}
	}
	if !Slot(Schedule{Frequency: "daily", Time: "8:30"}, time.Now(), istanbul).IsZero() {
		t.Error("a bad time has a slot")
	}
}

func TestDue(t *testing.T) {
	loc := time.UTC
	slot := time.Date(2026, 12, 14, 9, 0, 0, 0, loc)
	s := Schedule{Frequency: "weekly", Weekday: 1, Time: "09:00", Enabled: true}
	due := func(s Schedule, now time.Time) bool { _, ok := Due(s, now, loc); return ok }
	if !due(s, slot) || !due(s, slot.Add(time.Minute)) {
		t.Error("not due at its time")
	}
	// missed while the pod was down: under 6 hours it goes, older it is skipped
	if !due(s, slot.Add(5*time.Hour+59*time.Minute)) || due(s, slot.Add(6*time.Hour)) || due(s, slot.Add(3*24*time.Hour)) {
		t.Error("missed slot rule")
	}
	sent := slot.Add(2 * time.Minute)
	s.LastSent = &sent
	if due(s, slot.Add(time.Hour)) {
		t.Error("sent twice in one slot")
	}
	before := slot.Add(-time.Minute)
	s.LastSent = &before
	if !due(s, slot.Add(time.Hour)) {
		t.Error("a send before the slot hides the slot")
	}
	s.LastSent = nil
	s.Enabled = false
	if due(s, slot) {
		t.Error("disabled but due")
	}
	// saved after its slot: that slot is not sent at once
	s.Enabled = true
	saved := slot.Add(time.Hour)
	s.UpdatedAt = &saved
	if due(s, slot.Add(90*time.Minute)) {
		t.Error("a slot before the save went out")
	}
	early := slot.Add(-time.Hour)
	s.UpdatedAt = &early
	if !due(s, slot) {
		t.Error("saved before its slot but not due")
	}
}

// In a zone with daylight saving time the slot stays at the local clock time.
func TestSlotAcrossDST(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	daily := Schedule{Frequency: "daily", Time: "09:00", Enabled: true}
	// 29 March 2026: clocks go from 02:00 to 03:00
	before := Slot(daily, time.Date(2026, 3, 28, 12, 0, 0, 0, berlin), berlin)
	after := Slot(daily, time.Date(2026, 3, 29, 12, 0, 0, 0, berlin), berlin)
	if before.In(berlin).Hour() != 9 || after.In(berlin).Hour() != 9 || after.Sub(before) != 23*time.Hour {
		t.Errorf("slots %s and %s", before, after)
	}
	if after.UTC().Hour() != 7 || before.UTC().Hour() != 8 {
		t.Errorf("UTC hours %d and %d", before.UTC().Hour(), after.UTC().Hour())
	}
	// a weekly slot one week back across the change is still 09:00 local
	weekly := Schedule{Frequency: "weekly", Weekday: 6, Time: "09:00", Enabled: true} // Saturday
	got := Slot(weekly, time.Date(2026, 3, 30, 12, 0, 0, 0, berlin), berlin)
	if want := time.Date(2026, 3, 28, 9, 0, 0, 0, berlin); !got.Equal(want) {
		t.Errorf("weekly slot %s, want %s", got, want)
	}
}
