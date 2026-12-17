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
