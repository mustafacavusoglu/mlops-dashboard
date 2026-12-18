package mail

import (
	"testing"
	"time"

	"monitor/internal/model"
	"monitor/internal/report"
)

// Where clocks go forward at midnight (America/Santiago, 6 September 2026),
// the day begins at 01:00: a run at 23:30 of the day before is not in a
// period that starts that day, and one at 00:30 UTC-4 of the period's last
// day plus one is not in it either.
func TestCollectCountsRunsByLocalDayAcrossAMidnightChange(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	if time.Date(2026, 9, 6, 0, 0, 0, 0, loc).Day() == 6 {
		t.Skip("no summer-time change at midnight on 6 September 2026 in this tzdata")
	}
	at := func(t time.Time) model.RunSummary { return model.RunSummary{Phase: "Succeeded", StartedAt: &t} }
	runs := []model.RunSummary{
		at(time.Date(2026, 9, 5, 23, 30, 0, 0, loc)), // the day before: out
		at(time.Date(2026, 9, 6, 1, 30, 0, 0, loc)),  // the first hour of the day: in
		at(time.Date(2026, 9, 12, 23, 30, 0, 0, loc)),
		at(time.Date(2026, 9, 13, 0, 30, 0, 0, loc)), // the day after: out
	}
	dash := &model.DashboardResponse{CronWorkflows: []model.CronWorkflow{{Namespace: "risk", Name: "fraud-puan", History: runs}}}
	d := Collect(report.Window{From: "2026-09-06", To: "2026-09-12"}, nil, dash, loc)
	if d.Batch.Runs != 2 {
		t.Errorf("%d runs in the period, want 2", d.Batch.Runs)
	}
}
