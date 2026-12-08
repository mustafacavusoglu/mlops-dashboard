package history

import (
	"encoding/json"
	"testing"
	"time"

	"monitor/internal/model"
)

// minutes builds one sample per minute from (minutes, target, available) runs.
func minutes(runs ...[3]int64) []sample {
	var out []sample
	var t int64
	for _, r := range runs {
		for i := int64(0); i < r[0]; i++ {
			out = append(out, sample{t: t * 60, target: r[1], available: r[2]})
			t++
		}
	}
	return out
}

func TestAnalyzeScaleUpsDropsAndWaste(t *testing.T) {
	samples := minutes(
		[3]int64{60, 2, 2},  // steady
		[3]int64{12, 4, 2},  // scale-up 2→4 …
		[3]int64{100, 4, 4}, // … reached after 12 min
		[3]int64{25, 4, 3},  // drop for 25 min
		[3]int64{50, 4, 4},
		[3]int64{25, 2, 4}, // scale-down, 25 min late (waste)
		[3]int64{60, 2, 2},
		[3]int64{18, 4, 2}, // scale-up …
		[3]int64{40, 4, 3}, // … never reaches 4, still running
	)
	summary, events := analyze(samples, time.Minute)

	if summary.ScaleUps != 2 || summary.Unreached != 0 || summary.AvgDelaySeconds != 12*60 || summary.WorstDelaySeconds != 12*60 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.Ongoing == nil || summary.Ongoing.Kind != "up" || summary.Ongoing.ReachedAt != nil || summary.Ongoing.MaxAvailable != 3 || summary.Ongoing.End != nil {
		t.Fatalf("ongoing = %+v", summary.Ongoing)
	}
	// missing: 12×2 + 25×1 + 18×2 + 40×1 = 125 replica-minutes; extra: 25×2 = 50
	if got := summary.MissingReplicaHours * 60; got < 124.9 || got > 125.1 {
		t.Fatalf("missing = %v replica-minutes", got)
	}
	if got := summary.ExtraReplicaHours * 60; got < 49.9 || got > 50.1 {
		t.Fatalf("extra = %v replica-minutes", got)
	}
	kinds := ""
	for _, e := range events {
		kinds += e.Kind + " "
	}
	if kinds != "up down drop up " { // newest first
		t.Fatalf("events = %q", kinds)
	}
	down := events[1]
	if down.ReachedAt == nil || down.ReachedAt.Sub(down.At) != 25*time.Minute {
		t.Fatalf("scale-down = %+v", down)
	}
	drop := events[2]
	if drop.From != 4 || drop.To != 3 || drop.ReachedAt == nil || drop.ReachedAt.Sub(drop.At) != 25*time.Minute {
		t.Fatalf("drop = %+v", drop)
	}
	if ratio := *summary.OnTargetRatio; ratio < 0.756 || ratio > 0.757 { // 295 of 390 minutes at or above target
		t.Fatalf("on-target ratio = %v", ratio)
	}
}

func TestAnalyzeUnreachedScaleUpThatEnded(t *testing.T) {
	summary, events := analyze(minutes([3]int64{10, 1, 1}, [3]int64{30, 2, 1}, [3]int64{10, 1, 1}), time.Minute)
	if summary.Unreached != 1 || summary.Ongoing != nil || events[1].Kind != "up" || events[1].End == nil || events[1].MaxAvailable != 1 {
		t.Fatalf("summary = %+v events = %+v", summary, events)
	}
}

// A target that never changed has no events; JSON must carry [] (the UI maps over it), not null.
func TestAnalyzeSteadyTargetEventsNotNull(t *testing.T) {
	samples := []sample{{0, 2, 2}, {60, 2, 2}, {120, 2, 2}}
	_, events := analyze(samples, time.Minute)
	if got, _ := json.Marshal(events); string(got) != "[]" {
		t.Fatalf("events JSON = %s, want []", got)
	}
	if got, _ := json.Marshal(func() []model.ScalingEvent { _, e := analyze(nil, time.Minute); return e }()); string(got) != "[]" {
		t.Fatalf("empty input events JSON = %s, want []", got)
	}
}
