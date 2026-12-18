package insight

import (
	"context"
	"log"
	"sort"
	"strings"
	"time"

	"monitor/internal/model"
	"monitor/internal/thanos"
)

func (s *Source) Run(ctx context.Context) {
	instant, trends := time.NewTicker(InstantInterval), time.NewTicker(TrendInterval)
	defer instant.Stop()
	defer trends.Stop()
	// the cluster watcher needs a moment to list the models
	first := time.After(15 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
			s.refreshInstant(ctx, time.Now().UTC())
			s.refreshTrends(ctx, time.Now().UTC())
		case <-instant.C:
			s.refreshInstant(ctx, time.Now().UTC())
		case <-trends.C:
			s.refreshTrends(ctx, time.Now().UTC())
		}
	}
}

// refreshInstant runs the instant queries one after another, so Thanos never
// sees a burst. Health follows these: all failing means Thanos is unreachable.
func (s *Source) refreshInstant(ctx context.Context, now time.Time) {
	queries := instantQueries(s.rules)
	results := make(map[string][]thanos.Series, len(queries))
	var missing, errs []string
	for _, q := range queries {
		series, err := s.client.Query(ctx, q.expr, now)
		if err != nil {
			errs = append(errs, q.name+": "+err.Error())
		}
		if series = withPoints(series); len(series) == 0 {
			missing = append(missing, q.name)
			continue
		}
		results[q.name] = series
	}
	// custom queries run after the built-in ones and are not counted in health
	customNow := make(map[string]CustomResult)
	for _, m := range s.customMetrics() {
		series, err := s.client.Query(ctx, m.Query, now)
		if err != nil {
			customNow[m.ID] = CustomResult{Error: truncate(err.Error())}
			continue
		}
		result := CustomResult{Series: []LabeledValue{}}
		for _, r := range withPoints(series) {
			result.Series = append(result.Series, LabeledValue{Label: clip(seriesLabel(r.Labels, m.Label), maxLabelText), Value: r.Points[0].V})
		}
		sort.SliceStable(result.Series, func(i, j int) bool { return result.Series[i].Value > result.Series[j].Value })
		result.Series = result.Series[:min(len(result.Series), maxCustomSeries)]
		customNow[m.ID] = result
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.instant, s.instantMissing, s.customNow = results, missing, customNow
	if len(errs) == len(queries) {
		s.health.State, s.health.Error = model.StateDegraded, errs[0]
		log.Printf("insight refresh failed: %s", errs[0])
		return
	}
	s.health = model.SourceHealth{State: model.StateReady, LastSuccess: &now}
	if len(errs) > 0 {
		log.Printf("insight: %d of %d queries failed, first: %s", len(errs), len(queries), errs[0])
	}
}

func (s *Source) refreshTrends(ctx context.Context, now time.Time) {
	s.mu.RLock()
	previous, previousAvailability := s.trends, s.availability
	s.mu.RUnlock()
	end := now.Truncate(TrendStep)
	trends := make(map[string][][2]float64)
	var missing []string
	for _, q := range trendQueries(s.rules) {
		series, err := s.client.QueryRange(ctx, q.expr, end.Add(-TrendWindow), end, TrendStep)
		if err != nil {
			// a week changes little in five minutes: a failed read keeps the last one
			log.Printf("insight trend %s: %v", q.name, err)
			if previous[q.name] != nil {
				trends[q.name] = previous[q.name]
				continue
			}
		}
		if series = withPoints(series); len(series) == 0 {
			missing = append(missing, q.name+"Trend")
			continue
		}
		points := make([][2]float64, len(series[0].Points))
		for i, p := range series[0].Points {
			points[i] = [2]float64{float64(p.T), p.V}
		}
		trends[q.name] = points
	}

	availability := []Availability{}
	if workloads := s.workloads(); len(workloads) > 0 {
		wanted := make(map[Workload]bool, len(workloads))
		for _, w := range workloads {
			wanted[w] = true
		}
		// in batches, so the request line stays small however many models there are
		var series []thanos.Series
		for rest := workloads; len(rest) > 0; {
			n := min(len(rest), maxBatch)
			batch, err := s.client.Query(ctx, availabilityQuery(rest[:n]), now)
			if err != nil {
				log.Printf("insight availability: %v", err)
				availability, series = previousAvailability, nil
				break
			}
			series, rest = append(series, batch...), rest[n:]
		}
		for _, r := range withPoints(series) {
			if w := (Workload{r.Labels["namespace"], r.Labels["deployment"]}); wanted[w] {
				availability = append(availability, Availability{Namespace: w.Namespace, Deployment: w.Deployment, Ratio: r.Points[0].V})
			}
		}
		if len(availability) == 0 {
			missing = append(missing, "availability")
		}
		sort.Slice(availability, func(i, j int) bool {
			a, b := availability[i], availability[j]
			if a.Ratio != b.Ratio {
				return a.Ratio < b.Ratio // worst first, so a cut keeps the ones that matter
			}
			return a.Namespace+"/"+a.Deployment < b.Namespace+"/"+b.Deployment
		})
		availability = availability[:min(len(availability), maxAvailability)]
	}

	customTrends := make(map[string][][2]float64)
	for _, m := range s.customMetrics() {
		if !m.Trend {
			continue
		}
		series, err := s.client.QueryRange(ctx, m.Query, end.Add(-TrendWindow), end, TrendStep)
		if err != nil {
			log.Printf("insight custom trend %s: %v", m.ID, err)
			continue
		}
		if series = withPoints(series); len(series) > 0 {
			points := make([][2]float64, len(series[0].Points))
			for i, p := range series[0].Points {
				points[i] = [2]float64{float64(p.T), p.V}
			}
			customTrends[m.ID] = points
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.trends, s.trendMissing, s.availability, s.customTrends = trends, missing, availability, customTrends
}

// seriesLabel is what a custom metric's row is called: the value of the
// configured label, or every label value when none is configured.
func seriesLabel(labels map[string]string, name string) string {
	if name != "" {
		return labels[name]
	}
	keys := make([]string, 0, len(labels))
	for key := range labels {
		if key != "__name__" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, labels[key])
	}
	return strings.Join(values, " · ")
}

func truncate(text string) string { return clip(text, maxErrorText) }

// clip bounds text that comes from Thanos (label values, error text) before it
// is kept in memory and sent to every viewer.
func clip(text string, limit int) string {
	if len(text) > limit {
		return strings.ToValidUTF8(text[:limit], "") + "…"
	}
	return text
}

// withPoints drops series that carry no finite sample.
func withPoints(series []thanos.Series) []thanos.Series {
	out := series[:0]
	for _, r := range series {
		if len(r.Points) > 0 {
			out = append(out, r)
		}
	}
	return out
}
