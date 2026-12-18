package report

import (
	"testing"
	"time"
)

// A mail's window is n whole days ending yesterday; today is left out, and the
// previous window counts only metrics whose data reaches back that far.
func TestWindowIsClosedDaysEndingYesterday(t *testing.T) {
	s := newState()
	for day, rows := range map[string]float64{"2026-11-30": 5, "2026-12-06": 20, "2026-12-07": 30, "2026-12-13": 40, "2026-12-14": 50} {
		s.Days[day] = Values{Rows: {"kredi-skor": rows}}
	}
	s.Days["2026-12-13"][Spend] = map[string]float64{"asistan": 5}
	w := window(s, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), 7)
	if w.From != "2026-12-07" || w.To != "2026-12-13" || len(w.Days) != 7 || w.Days[0].Date != "2026-12-07" {
		t.Fatalf("%+v", w)
	}
	if w.Current[Rows] != 30+40 || w.Previous[Rows] != 25 || w.ByModel[Rows][0].Name != "kredi-skor" {
		t.Errorf("current %v previous %v", w.Current, w.Previous)
	}
	if _, ok := w.Previous[Spend]; ok {
		t.Error("spend has no data that far back, yet it is compared")
	}
	if one := window(s, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), 1); one.From != "2026-12-13" || one.Current[Rows] != 40 {
		t.Errorf("one day %+v", one)
	}
}

// Where clocks go forward at midnight (Cuba, 8 March 2026: 00:00 becomes
// 01:00), the local day still has its own date: today's figures, the periods,
// the days and the mail's window are not written under the day before.
func TestDaysKeepTheirDateWhereMidnightIsSkipped(t *testing.T) {
	havana, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 3, 8, 12, 0, 0, 0, havana)
	if start := startOfDay(now); start.Day() != 8 || start.Hour() != 1 {
		t.Fatalf("the day begins at %v", start)
	}
	r := build(newState(), now)
	if p := r.Periods[0]; p.From != "2026-03-02" || p.To != "2026-03-08" || p.Days != 6.5-1.0/24 {
		t.Errorf("7d period %s..%s, %v days", p.From, p.To, p.Days)
	}
	if last := r.Days[len(r.Days)-1].Date; last != "2026-03-08" {
		t.Errorf("the last day is %s", last)
	}
	if w := window(newState(), now, 1); w.From != "2026-03-07" || w.To != "2026-03-07" {
		t.Errorf("window %s..%s", w.From, w.To)
	}
	// the day after: yesterday is the short day, not the one before it
	if w := window(newState(), now.Add(24*time.Hour), 2); w.From != "2026-03-07" || w.To != "2026-03-08" {
		t.Errorf("next day's window %s..%s", w.From, w.To)
	}
	if keepFrom, firstMonth := windows(time.Date(2026, 3, 1, 0, 30, 0, 0, havana)); keepFrom[:7] != "2026-01" || firstMonth != "2023-04" {
		t.Errorf("kept from %s, months from %s", keepFrom, firstMonth)
	}
}
