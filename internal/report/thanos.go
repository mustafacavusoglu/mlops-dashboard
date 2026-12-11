package report

import (
	"context"
	"fmt"
	"strings"
	"time"

	"monitor/internal/config"
	"monitor/internal/insight"
	"monitor/internal/thanos"
)

// readDays is how many days the sources are asked for on every refresh, today included.
const readDays = 62

// thanosQuery is one daily figure: its PromQL for a window ("1d", "3600s")
// and how a series is named.
type thanosQuery struct {
	metric string
	expr   func(window string) string
	key    func(labels map[string]string) (string, bool)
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
		{Rows, func(w string) string {
			return "sum by (model_name) (increase(mlops_batch_cumulative_predicted_rows_total" + selector + "[" + w + "]))"
		}, func(labels map[string]string) (string, bool) {
			// the batch metric's model_name label holds the job's namespace
			return labels["model_name"], insight.IsNamespace(labels["model_name"])
		}},
		{Requests, func(w string) string {
			return insight.ByModel("sum", "increase(vllm:request_success_total["+w+"])")
		}, usage},
		{Tokens, func(w string) string {
			return insight.ByModel("sum", "increase(vllm:prompt_tokens_total["+w+"])") + " + " +
				insight.ByModel("sum", "increase(vllm:generation_tokens_total["+w+"])")
		}, usage},
		// averages: the mean over the window of a cluster-wide figure sampled every 5 minutes
		{GPUUtilization, func(w string) string {
			return "avg_over_time((avg(DCGM_FI_DEV_GPU_UTIL))[" + w + ":5m])"
		}, cluster},
		{GPUAllocation, func(w string) string {
			// no running pod asks for a GPU: no series, so 0; no GPU at all: no answer
			return "100 * avg_over_time(((" + requested + " or vector(0)) / " + allocatable + ")[" + w + ":5m])"
		}, cluster},
	}
}

// cluster names the one series of a cluster-wide average: it has no labels.
func cluster(labels map[string]string) (string, bool) { return meanKey, len(labels) == 0 }

// readThanos reads the daily figures of the last readDays local days. For the
// days before today one range query each, a point at every local midnight: the
// point at midnight D+1 is the increase during day D. For today one instant
// query over the time since midnight. failed counts the queries that failed;
// a day without a point is not in the answer, so the stored figures stay.
func readThanos(ctx context.Context, client *thanos.Client, rules config.ServingRules, now time.Time) (days map[string]Values, failed, total int) {
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := midnight.AddDate(0, 0, -(readDays - 2))
	sinceMidnight := int(now.Sub(midnight).Seconds())
	days = map[string]Values{}
	put := func(q thanosQuery, day string, series []thanos.Series) {
		for _, r := range series {
			key, ok := q.key(r.Labels)
			if !ok {
				continue
			}
			for _, p := range r.Points {
				d := day
				if d == "" {
					d = dayOf(p.T, now.Location())
				}
				if days[d] == nil {
					days[d] = Values{}
				}
				days[d].add(q.metric, key, p.V)
			}
		}
	}
	for _, q := range thanosQueries(rules) {
		total++
		series, err := client.QueryRange(ctx, q.expr("1d"), start, midnight, 24*time.Hour)
		if err != nil {
			failed++
		}
		put(q, "", series)
		// a window under a minute has too few samples for increase()
		if sinceMidnight >= 60 {
			total++
			series, err := client.Query(ctx, q.expr(fmt.Sprintf("%ds", sinceMidnight)), now)
			if err != nil {
				failed++
			}
			put(q, midnight.Format(dateLayout), series)
		}
	}
	return days, failed, total
}

// dayOf is the local day a midnight point stands for: the day before it. The
// step is a fixed 24 h, so in a zone with summer time a point can be an hour
// off midnight; going back 12 h still lands in the right day.
func dayOf(unix int64, location *time.Location) string {
	return time.Unix(unix, 0).In(location).Add(-12 * time.Hour).Format(dateLayout)
}
