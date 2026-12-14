package report

import (
	"context"
	"fmt"
	"strings"
	"time"

	"monitor/internal/config"
	"monitor/internal/display"
	"monitor/internal/insight"
	"monitor/internal/thanos"
)

// readDays is how many days the sources are asked for on every refresh, today included.
const readDays = 62

// rangeDays is how many daily points one range query asks for.
const rangeDays = 16

// QueryTimeout bounds one Thanos query of the report: a range of increase()
// over days of every series takes longer than the manager view's instant queries.
const QueryTimeout = 2 * time.Minute

// seedWindow is how far back the level before the first day is looked for: a
// batch job silent for longer starts again from zero (see levels).
const seedWindow = "31d"

// thanosQuery is one daily figure: its PromQL for a window ("1d", "3600s")
// and how a series is named. A level query gives a counter's level at the end
// of the window, not the window's figure: the day's figure is the rise from
// the level before (see levels).
type thanosQuery struct {
	metric string
	expr   func(window string) string
	key    func(labels map[string]string) (string, bool)
	level  bool
}

// thanosQueries are fixed; only BATCH_METRICS_NAMESPACE and GPU_RESOURCE_NAME,
// from the ConfigMap, enter the text, as quoted label values. The names are those of the
// insight figures, so a model has the same name on every screen.
func thanosQueries(rules config.ServingRules) []thanosQuery {
	selector := insight.BatchSelector(rules.BatchMetricsNamespace)
	allocatable, requested := insight.GPUTotals(rules.GPUResourceName)
	usage := func(labels map[string]string) (string, bool) {
		key, ok := insight.UsageKey(labels)
		return strings.Join(key[:], "/"), ok
	}
	return []thanosQuery{
		// Batch jobs publish only while they run, and each run is a new series
		// (pod, instance): increase() over a day sees only the samples of that day
		// and loses the step from the last run's value to this run's, so a sum of
		// daily increases falls far below an increase over the week. The level of a
		// job is the highest value any of its series had in the window.
		{Rows, func(w string) string {
			return "max by (model_name) (max_over_time(mlops_batch_cumulative_predicted_rows_total" + selector + "[" + w + "]))"
		}, func(labels map[string]string) (string, bool) {
			// model_name is the job's namespace as a rule, but any plain name is counted
			name := labels["model_name"]
			return name, name != "" && display.Showable(name, display.MaxName)
		}, true},
		{Requests, func(w string) string {
			return insight.ByModel("sum", "increase(vllm:request_success_total["+w+"])")
		}, usage, false},
		{Tokens, func(w string) string {
			return insight.ByModel("sum", "increase(vllm:prompt_tokens_total["+w+"])") + " + " +
				insight.ByModel("sum", "increase(vllm:generation_tokens_total["+w+"])")
		}, usage, false},
		// averages: the mean over the window of a cluster-wide figure sampled every 5 minutes
		{GPUUtilization, func(w string) string {
			return "avg_over_time((avg(DCGM_FI_DEV_GPU_UTIL))[" + w + ":5m])"
		}, cluster, false},
		{GPUAllocation, func(w string) string {
			// no running pod asks for a GPU: no series, so 0; no GPU at all: no answer
			return "100 * avg_over_time(((" + requested + " or vector(0)) / " + allocatable + ")[" + w + ":5m])"
		}, cluster, false},
	}
}

// cluster names the one series of a cluster-wide average: it has no labels.
func cluster(labels map[string]string) (string, bool) { return meanKey, len(labels) == 0 }

// readThanos reads the daily figures of the last readDays local days. For the
// days before today one range query each, a point at every local midnight: the
// point at midnight D+1 is the figure of day D. For today one instant query
// over the time since midnight (a level: since the last grid point). failed
// counts the queries that failed; a day without a point is not in the answer,
// so the stored figures stay.
func readThanos(ctx context.Context, client *thanos.Client, rules config.ServingRules, now time.Time) (days map[string]Values, failed, total int) {
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := midnight.AddDate(0, 0, -(readDays - 2))
	end := midnight.Add(time.Hour)
	// the last point of the fixed 24 h grid: today's level window starts there,
	// so the level windows follow each other without a gap after a summer-time change
	lastPoint := start.Add((end.Sub(start) / (24 * time.Hour)) * 24 * time.Hour)
	days = map[string]Values{}
	put := func(q thanosQuery, day string, series []thanos.Series, carry *levels) {
		for _, r := range series {
			key, ok := q.key(r.Labels)
			if !ok {
				continue
			}
			for _, p := range r.Points {
				v := p.V
				if q.level {
					if v, ok = carry.rise(key, p.V); !ok {
						continue
					}
				}
				d := day
				if d == "" {
					d = dayOf(p.T, now.Location())
				}
				if days[d] == nil {
					days[d] = Values{}
				}
				days[d].add(q.metric, key, v)
			}
		}
	}
	for _, q := range thanosQueries(rules) {
		var carry *levels
		if q.level {
			// the level at the start of the first day, looked for seedWindow back
			carry = &levels{last: map[string]float64{}, seed: map[string]float64{}}
			total++
			series, err := client.Query(ctx, q.expr(seedWindow), start.Add(-24*time.Hour))
			if err != nil {
				failed++
				carry.lost()
			}
			for _, r := range series {
				if key, ok := q.key(r.Labels); ok && len(r.Points) > 0 {
					carry.seed[key] = r.Points[len(r.Points)-1].V
				}
			}
		}
		// in pieces of rangeDays points: a 62-day increase over every batch series in one
		// query can outlast the time limit, and one slow piece then loses only its days.
		// The pieces follow the fixed 24 h step grid, not local midnights, so after a
		// summer-time change no grid point falls between two pieces; the last piece
		// ends an hour after midnight, where the grid point of yesterday lands after
		// clocks went forward. dayOf maps each point to its day.
		for from := start; !from.After(end); {
			to := from.Add(time.Duration(rangeDays-1) * 24 * time.Hour)
			if to.After(end) {
				to = end
			}
			total++
			series, err := client.QueryRange(ctx, q.expr("1d"), from, to, 24*time.Hour)
			if err != nil {
				failed++
				if carry != nil {
					carry.lost()
				}
			}
			put(q, "", series, carry)
			from = to.Add(24 * time.Hour)
		}
		since := now.Sub(midnight)
		if q.level {
			since = now.Sub(lastPoint)
		}
		// a window under a minute has too few samples for increase()
		if since >= time.Minute {
			total++
			series, err := client.Query(ctx, q.expr(fmt.Sprintf("%ds", int(since.Seconds()))), now)
			if err != nil {
				failed++
			}
			put(q, midnight.Format(dateLayout), series, carry)
		}
	}
	return days, failed, total
}

// levels carries each batch job's counter level from one day to the next, in
// time order. A day's rows are its level less the last level before it:
//   - a lower level is a counter reset: the counter started again from zero
//     during the day, so the whole level is the day's;
//   - a job with no level before it (not seen in the window nor in the
//     seedWindow before it) is new: its counter started at zero, the whole
//     level is the day's. A job silent for longer than seedWindow counts as
//     new when it comes back (ponytail: bounded lookback; a longer one costs
//     every refresh a longer read);
//   - against the seed, a lower level is not trusted as a reset: a maximum
//     over seedWindow can still hold a value from before one, so that first
//     day only sets the level (an earlier refresh already counted it);
//   - after a failed query the levels are unknown: the growth in the missing
//     days would land on the next day, so each job's next level only sets it.
//
// The figure of a closed day does not change between refreshes, so the store
// keeping the larger figure of a closed day (merge) still holds.
type levels struct {
	last  map[string]float64 // the level of the job's latest day
	seed  map[string]float64 // before the first day, not yet replaced by a day
	blind bool               // a query failed: a job not in last has no known level
}

// rise is the growth up to level v of key's counter, and false when it is not known.
func (c *levels) rise(key string, v float64) (float64, bool) {
	prev, seen := c.last[key]
	seed, seeded := c.seed[key]
	c.last[key] = v
	delete(c.seed, key)
	switch {
	case seen && v < prev:
		return v, true
	case seen:
		return v - prev, true
	case seeded && v >= seed:
		return v - seed, true
	case seeded || c.blind:
		return 0, false
	}
	return v, true
}

func (c *levels) lost() {
	c.last, c.seed, c.blind = map[string]float64{}, map[string]float64{}, true
}

// dayOf is the local day a midnight point stands for: the day before it. The
// step is a fixed 24 h, so in a zone with summer time a point can be an hour
// off midnight; going back 12 h still lands in the right day.
func dayOf(unix int64, location *time.Location) string {
	return time.Unix(unix, 0).In(location).Add(-12 * time.Hour).Format(dateLayout)
}
