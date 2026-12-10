package history

import (
	"sort"
	"time"

	"monitor/internal/model"
)

type sample struct {
	t                 int64 // unix seconds
	target, available int64
}

// analyze walks samples (sorted, one per step) once. A target change opens a
// scale-up or scale-down that is "reached" when available replicas meet it; a
// later fall below an unchanged target is a drop. Gaps count as one step.
// A target that moves again in the same direction before it was reached is
// still the same scale event (KEDA activates 0→1 before the HPA asks for N,
// and the HPA may step up): it runs from the first change to the final target.
func analyze(samples []sample, step time.Duration) (model.ScalingHistory, []model.ScalingEvent) {
	var summary model.ScalingHistory
	if len(samples) == 0 {
		return summary, []model.ScalingEvent{}
	}
	summary.From, summary.To = at(samples[0].t), at(samples[len(samples)-1].t)
	hours := step.Hours()
	events := []model.ScalingEvent{} // [] not null in JSON: the UI maps over it
	var period, drop *model.ScalingEvent
	reached := true // the period already running when data starts counts as reached
	var total, onTarget, periodTotal, periodOK float64

	closePeriod := func() {
		if period != nil {
			if periodTotal > 0 {
				period.OnTargetRatio = periodOK / periodTotal
			}
			events = append(events, *period)
		}
	}
	for i, s := range samples {
		changed := i > 0 && s.target != samples[i-1].target
		kind := "up"
		if changed && s.target < samples[i-1].target {
			kind = "down"
		}
		if changed && period != nil && !reached && period.Kind == kind {
			period.To = s.target // a further step of the scale event still under way
		} else if changed {
			end := at(s.t)
			if drop != nil {
				drop.End = &end
				events = append(events, *drop)
				drop = nil
			}
			if period != nil {
				period.End = &end
			}
			closePeriod()
			period = &model.ScalingEvent{Kind: kind, At: end, From: samples[i-1].target, To: s.target}
			reached, periodTotal, periodOK = false, 0, 0
		}

		missing := float64(max(0, s.target-s.available)) * hours
		extra := float64(max(0, s.available-s.target)) * hours
		summary.MissingReplicaHours += missing
		summary.ExtraReplicaHours += extra
		if s.target > 0 {
			total++
			if s.available >= s.target {
				onTarget++
			}
		}
		if period != nil {
			period.MissingReplicaHours += missing
			period.ExtraReplicaHours += extra
			period.MaxAvailable = max(period.MaxAvailable, s.available)
			periodTotal++
			if s.available >= s.target {
				periodOK++
			}
		}

		if !reached {
			if (period.Kind == "up" && s.available >= s.target) || (period.Kind == "down" && s.available <= s.target) {
				t := at(s.t)
				period.ReachedAt, reached = &t, true
			}
			continue
		}
		switch {
		case s.available < s.target && drop == nil:
			drop = &model.ScalingEvent{Kind: "drop", At: at(s.t), From: s.target, To: s.available, MaxAvailable: s.available}
			drop.MissingReplicaHours = missing
		case s.available < s.target:
			drop.To = min(drop.To, s.available)
			drop.MissingReplicaHours += missing
		case drop != nil:
			t := at(s.t)
			drop.ReachedAt = &t
			events = append(events, *drop)
			drop = nil
		}
	}
	closePeriod()
	if drop != nil {
		events = append(events, *drop)
		summary.Ongoing = drop
	} else if period != nil && !reached && period.Kind == "up" {
		summary.Ongoing = period
	}

	if total > 0 {
		ratio := onTarget / total
		summary.OnTargetRatio = &ratio
	}
	var delays int64
	var reachedUps int64
	for _, e := range events {
		if e.Kind != "up" {
			continue
		}
		summary.ScaleUps++
		switch {
		case e.ReachedAt != nil:
			delay := int64(e.ReachedAt.Sub(e.At).Seconds())
			delays += delay
			reachedUps++
			summary.WorstDelaySeconds = max(summary.WorstDelaySeconds, delay)
		case e.End != nil:
			summary.Unreached++
		}
	}
	if reachedUps > 0 {
		summary.AvgDelaySeconds = delays / reachedUps
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].At.After(events[j].At) }) // newest first
	return summary, events
}

func at(unix int64) time.Time { return time.Unix(unix, 0).UTC() }
