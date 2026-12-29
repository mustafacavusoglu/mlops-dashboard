package report

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"math"
	"slices"
	"time"
)

const (
	// backfillMonths is how many complete months a resync asks LiteLLM for.
	backfillMonths = 12
	// resyncInterval is how often the complete months are read again from LiteLLM.
	resyncInterval = 24 * time.Hour
)

// litellmMetrics are the metrics LiteLLM answers; a resync replaces only these.
var litellmMetrics = []string{Spend, GatewayRequests, GatewayTokens}

// tick refreshes on every call and then resyncs on the first call and once
// every resyncInterval; refresh first, so a slow LiteLLM does not hold back
// the first figures. A resync that read no month (LiteLLM not up yet when the
// pod starts) is tried again on a later tick, at most once per half Interval
// (a tick delayed by a slow one comes right after it). Only Run's goroutine
// calls it.
func (s *Source) tick(ctx context.Context, now time.Time) {
	s.refresh(ctx, now.In(s.location))
	due := s.resyncedAt.IsZero() || now.Sub(s.resyncedAt) >= resyncInterval
	if !due || now.Sub(s.resyncTriedAt) < Interval/2 {
		return
	}
	s.resyncTriedAt = now
	if s.resync(ctx, now.In(s.location)) > 0 {
		s.resyncedAt = now
	}
}

// resync makes LiteLLM the source of its own figures for each of the last
// backfillMonths complete months and then the current month: it reads one
// month at a time, in order (each in chunkDays-day chunks, see
// readLiteLLMChunks), and puts the answer in place of the stored spend,
// gateway requests and tokens of that month (its kept days, or its sum once
// rolled). Prices corrected in LiteLLM so reach the past months, and every
// day of the current month older than litellmRefreshDays is read once a day;
// a new install gets the past year at once. A month whose read fails or is
// incomplete keeps its figures. It returns the number of complete months read.
func (s *Source) resync(ctx context.Context, now time.Time) int {
	if s.litellm == nil {
		return 0
	}
	keepFrom, firstMonth := windows(now)
	s.mu.Lock()
	// keepFrom is a month's first day: after this a month is either kept days or a sum
	s.state.rollUp(keepFrom, firstMonth)
	s.mu.Unlock()
	// LiteLLM's days are UTC days: today may have no row yet, so a stored day
	// from today on is replaced only by an answer that has it
	todayUTC := now.UTC()
	today := time.Date(todayUTC.Year(), todayUTC.Month(), todayUTC.Day(), 0, 0, 0, 0, time.UTC)
	yesterday := today.AddDate(0, 0, -1).Format(dateLayout)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	complete, checked, changed := 0, 0, 0
	for back := backfillMonths; back >= 0; back-- {
		start := first.AddDate(0, -back, 0)
		end := start.AddDate(0, 1, -1)
		if end.After(today) {
			end = today // the current month: up to today, never a future day
		}
		if end.Before(start) {
			continue // the local month began before LiteLLM's UTC one
		}
		month := start.Format(monthLayout)
		days, err := readLiteLLMChunks(ctx, s.litellm, start, end)
		if err != nil {
			log.Printf("report: LiteLLM resync %s: %v", month, err)
			if errors.Is(err, errNoDailyAPI) || ctx.Err() != nil {
				return complete
			}
			continue
		}
		checked++
		if back > 0 {
			complete++
		}
		s.mu.Lock()
		if s.state.resyncMonth(month, days, keepFrom, min(end.Format(dateLayout), yesterday)) {
			changed++
		}
		s.mu.Unlock()
	}
	log.Printf("report: LiteLLM resync: %d months checked, %d changed", checked, changed)
	if changed == 0 || s.dir == "" {
		return complete
	}
	s.mu.RLock()
	data, err := json.Marshal(s.state)
	s.mu.RUnlock()
	if err == nil {
		s.write(data)
	}
	return complete
}

// resyncMonth puts answer, LiteLLM's days as readLiteLLM gives them (UTC
// dates used as they are, as refresh does), in place of the LiteLLM figures
// of month: on its days from keepFrom, kept as days, and in its record for
// the sum of its days before keepFrom. A stored day the answer lacks loses its
// LiteLLM figures only up to through (the read's last closed day); later ones
// (today, a day not asked for) stay. Every other metric and month stays.
// Figures that differ from the stored ones only by the order of summing are
// left as they are. It reports whether anything changed.
func (s *state) resyncMonth(month string, answer map[string]Values, keepFrom, through string) bool {
	kept, sum, summed := map[string]Values{}, Values{}, 0
	for _, day := range slices.Sorted(maps.Keys(answer)) { // sorted: the same sum every time
		values := only(clean(answer[day]), litellmMetrics)
		if day[:7] != month || len(values) == 0 {
			continue
		}
		if day >= keepFrom {
			kept[day] = values
			continue
		}
		sum.addAll(values)
		summed++
	}

	changed := false
	days := slices.Collect(maps.Keys(kept))
	for day := range s.Days {
		if day[:7] == month && day >= keepFrom && day <= through && kept[day] == nil {
			days = append(days, day) // LiteLLM has nothing of it now
		}
	}
	for _, day := range days {
		if sameValues(only(s.Days[day], litellmMetrics), kept[day]) {
			continue
		}
		changed = true
		if v := withLiteLLM(s.Days[day], kept[day]); len(v) > 0 {
			s.Days[day] = v
		} else {
			delete(s.Days, day)
		}
	}

	record := s.Months[month]
	newSum := monthValues(sum)
	if sameValues(only(record.Values, litellmMetrics), newSum) {
		return changed
	}
	if v := withLiteLLM(record.Values, newSum); len(v) > 0 {
		record.Values, record.Days = v, max(record.Days, summed)
		s.Months[month] = record
	} else {
		delete(s.Months, month)
	}
	return true
}

// only is the part of v that is of metrics.
func only(v Values, metrics []string) Values {
	out := Values{}
	for _, metric := range metrics {
		if keys, ok := v[metric]; ok {
			out[metric] = keys
		}
	}
	return out
}

// withLiteLLM is v with litellm in place of its LiteLLM metrics.
func withLiteLLM(v, litellm Values) Values {
	out := Values{}
	for metric, keys := range v {
		if !slices.Contains(litellmMetrics, metric) {
			out[metric] = keys
		}
	}
	maps.Copy(out, litellm)
	return out
}

// sameValues: the same metrics and keys, values equal but for rounding.
func sameValues(a, b Values) bool {
	if len(a) != len(b) {
		return false
	}
	for metric, keys := range a {
		other, ok := b[metric]
		if !ok || len(other) != len(keys) {
			return false
		}
		for key, value := range keys {
			o, ok := other[key]
			if !ok || math.Abs(value-o) > 1e-9*max(math.Abs(value), math.Abs(o)) {
				return false
			}
		}
	}
	return true
}
