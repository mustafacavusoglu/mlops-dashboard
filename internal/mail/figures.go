package mail

import (
	"fmt"
	"math"
	"strings"
	"time"

	"monitor/internal/report"
)

// figureTile is a metric's tile: its figure (a count as number and unit),
// and the change against the previous period as a badge.
func figureTile(label, metric string, v float64, previous report.Totals, against string, color palette) tile {
	t := tile{Label: label, Value: figure(metric, v), Color: color, Change: compare(metric, v, previous)}
	if t.Change != nil {
		t.Note = against
	}
	if value, unit, found := strings.Cut(t.Value, " "); found {
		t.Value, t.Unit = value, unit
	}
	return t
}

// figure writes a metric's value.
func figure(metric string, v float64) string {
	switch metric {
	case report.Spend:
		return money(v)
	case report.GPUUtilization, report.GPUAllocation:
		return "%" + group(int64(math.Round(v)))
	}
	return words(v)
}

// compare is the change against the previous period, nil when it has none.
// Averages move in percentage points.
func compare(metric string, v float64, previous report.Totals) *change {
	before, ok := previous[metric]
	if !ok {
		return nil
	}
	if metric == report.GPUUtilization || metric == report.GPUAllocation {
		return badge(v-before, number(math.Abs(v-before))+" puan")
	}
	if before <= 0 {
		return nil
	}
	c := (v - before) / before * 100
	return badge(c, percent(math.Abs(c)))
}

func badge(delta float64, size string) *change {
	switch {
	case math.Abs(delta) < 0.5:
		return &change{"aynı", "flat"}
	case delta > 0:
		return &change{"▲ " + size, "up"}
	}
	return &change{"▼ " + size, "down"}
}

func pct(v, of float64) int {
	if of <= 0 || v <= 0 {
		return 0
	}
	return min(100, max(1, int(math.Round(v/of*100))))
}

func share(v, total float64) string {
	if total <= 0 {
		return ""
	}
	return percent(v/total*100) + " pay"
}

func optional(has bool, v float64) string {
	if !has {
		return "—"
	}
	return seconds(v)
}

// modelName splits a vLLM key "namespace/workload/model" into the model and its namespace.
func modelName(key string) (name, sub string) {
	parts := strings.SplitN(key, "/", 3)
	if len(parts) < 3 || parts[2] == "" {
		return key, ""
	}
	return parts[2], parts[0]
}

// daily is a bar per day of metric, the peak in the accent and the others in
// the tint, with the total, the daily average and the peak day beside it; a
// second metric (tokens) as a note.
func daily(title string, color palette, w report.Window, metric string, format func(float64) string, second string) block {
	b := block{Title: title, Color: color}
	peak, total, days := 0.0, 0.0, 0
	peakAt := -1
	for i, d := range w.Days {
		v, ok := d.Totals[metric]
		if ok {
			days++
			total += v
		}
		if v > peak {
			peak, peakAt = v, i
		}
	}
	if peak == 0 {
		b.Empty = noData
		return b
	}
	c := &chart{}
	for i, d := range w.Days {
		v := d.Totals[metric]
		h := 0
		if v > 0 {
			h = max(2, int(math.Round(v/peak*barMax)))
		}
		col := column{Height: h, Spacer: chartHeight - h, Peak: i == peakAt, Label: dayTick(day(d.Date), len(w.Days), i)}
		if col.Peak {
			col.Value = format(v)
		}
		c.Columns = append(c.Columns, col)
	}
	c.Side = []stat{{"Toplam", format(total)}, {"Günlük ortalama", format(total / float64(max(days, 1)))}, {"En yoğun gün", dayLabel(day(w.Days[peakAt].Date))}}
	b.Chart = c
	if second != "" {
		sum := 0.0
		for _, d := range w.Days {
			sum += d.Totals[second]
		}
		if sum > 0 {
			b.Notes = append(b.Notes, fmt.Sprintf("İşlenen token: toplam %s, günlük ortalama %s.", words(sum), words(sum/float64(max(days, 1)))))
		}
	}
	return b
}

// dayTick labels a column: a week shows weekdays, longer periods the day of the month (every few days).
func dayTick(t time.Time, n, i int) string {
	switch {
	case n <= 7:
		return shortDay[t.Weekday()]
	case n <= 14 || i%3 == 0 || i == n-1:
		return fmt.Sprint(t.Day())
	}
	return ""
}
