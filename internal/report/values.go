// Package report builds the period report of the manager view: batch rows
// predicted, LLM requests and tokens (vLLM, from Thanos) and LiteLLM spend,
// per calendar day and per model, for the last 7, 14 and 30 days and per
// month. Days are read again every REPORT_INTERVAL; months are kept by the app
// itself (report.json in REPORT_DATA_DIR) so a year can be reported even when
// Thanos holds only a few weeks.
package report

import (
	"cmp"
	"math"
	"slices"

	"monitor/internal/display"
)

// The metrics of the report, by their JSON names.
const (
	Rows            = "rows"            // batch rows predicted, by batch namespace
	Requests        = "requests"        // vLLM requests, by "namespace/workload/model"
	Tokens          = "tokens"          // vLLM prompt + generation tokens, same keys
	Spend           = "spend"           // LiteLLM spend in USD, by model group
	GatewayRequests = "gatewayRequests" // LiteLLM requests, by model group
	GatewayTokens   = "gatewayTokens"   // LiteLLM tokens, by model group
	GPUUtilization  = "gpuUtilization"  // mean GPU utilisation, 0-100, cluster-wide
	GPUAllocation   = "gpuAllocation"   // mean share of whole GPUs requested by running pods, 0-100
)

var metrics = []string{Rows, Requests, Tokens, Spend, GatewayRequests, GatewayTokens, GPUUtilization, GPUAllocation}

// averages are the metrics that are means, not sums, and have no models. A
// day holds {meanKey: the day's mean}; a month {meanKey: the mean of its days,
// daysKey: how many days}, so months combine weighted by their days.
var averages = []string{GPUUtilization, GPUAllocation}

const (
	meanKey = "mean"
	daysKey = "days"
)

// addAll sums v into sum: summed metrics key by key; for an average the
// day-weighted mean and the days, which finish turns back into a mean.
func (sum Values) addAll(v Values) {
	for metric, keys := range v {
		if !slices.Contains(averages, metric) {
			for key, value := range keys {
				sum.add(metric, key, value)
			}
			continue
		}
		days := keys[daysKey]
		if days == 0 {
			days = 1 // a day
		}
		sum.add(metric, meanKey, keys[meanKey]*days)
		sum.add(metric, daysKey, days)
	}
}

// finish turns the averages summed by addAll into means.
func (sum Values) finish() Values {
	for _, metric := range averages {
		if keys := sum[metric]; keys[daysKey] > 0 {
			keys[meanKey] /= keys[daysKey]
		}
	}
	return sum
}

const (
	// maxKeyLen bounds a key: a namespace, a workload and a model name of
	// insight.UsageKey (63 + 120 + 120) with the two slashes.
	maxKeyLen = 320
	// maxKeys is the number of keys kept per metric of a day or a month, largest first.
	maxKeys = 500
	// maxMonthKeys is the number of keys a month keeps per metric when its days are summed.
	maxMonthKeys = 100
	// maxNamed is the number of models sent per metric of a period or a month.
	maxNamed = 50
)

// Values are the figures of one day or one month: metric → key → value.
type Values map[string]map[string]float64

// add sums v into the figure of metric and key.
func (v Values) add(metric, key string, value float64) {
	if v[metric] == nil {
		v[metric] = map[string]float64{}
	}
	v[metric][key] += value
}

// clean keeps what may be stored and shown: known metrics, keys that are
// plain visible names, finite values that are not negative, and of every
// metric the maxKeys largest. A metric left without keys is dropped.
func clean(v Values) Values {
	out := Values{}
	for _, metric := range metrics {
		kept := map[string]float64{}
		for key, value := range v[metric] {
			if goodKey(key) && goodValue(value) {
				kept[key] = value
			}
		}
		if len(kept) > maxKeys {
			for _, n := range top(kept, len(kept))[maxKeys:] {
				delete(kept, n.Name)
			}
		}
		if len(kept) > 0 {
			out[metric] = kept
		}
	}
	return out
}

// sanitize is clean for a stored file: what clean would drop is dropped and
// counted in dropped by kind, and so is an average that is not a mean.
func sanitize(v Values, dropped map[string]int) Values {
	for metric, keys := range v {
		if !slices.Contains(metrics, metric) {
			dropped["an unknown metric"]++
			delete(v, metric)
			continue
		}
		if slices.Contains(averages, metric) {
			_, hasMean := keys[meanKey]
			days, hasDays := keys[daysKey]
			if !hasMean || len(keys) > 2 || (len(keys) == 2 && !hasDays) || (hasDays && (days < 1 || days > 31 || days != math.Trunc(days))) {
				dropped["an average that is not a mean"]++
				delete(v, metric)
			}
		}
	}
	out := clean(v)
	for metric, keys := range v {
		if n := len(keys) - len(out[metric]); n > 0 {
			dropped["a key or value that is not allowed, or more keys than kept"] += n
		}
	}
	return out
}

func goodKey(key string) bool      { return key != "" && display.Showable(key, maxKeyLen) }
func goodValue(value float64) bool { return value >= 0 && !math.IsInf(value, 0) && !math.IsNaN(value) }

// Named is one model's figure.
type Named struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// top lists the n largest of keys, largest first, ties by name.
func top(keys map[string]float64, n int) []Named {
	out := make([]Named, 0, len(keys))
	for name, value := range keys {
		out = append(out, Named{name, value})
	}
	slices.SortFunc(out, func(a, b Named) int {
		if c := cmp.Compare(b.Value, a.Value); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out[:min(len(out), n)]
}
