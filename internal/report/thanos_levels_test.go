package report

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"monitor/internal/config"
	"monitor/internal/thanos"
)

// sample is one raw sample of mlops_batch_cumulative_predicted_rows_total.
type sample struct {
	model, pod string
	at         time.Time
	v          float64
}

// fakeBatchThanos evaluates the two batch row queries over raw samples, as
// Prometheus does without extrapolation: max_over_time per model, and
// increase per series (last less first inside the window) summed per model.
// Every other query has no series.
func fakeBatchThanos(t *testing.T, samples []sample) *httptest.Server {
	window := regexp.MustCompile(`\[(\d+)([ds])\]`)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		query := q.Get("query")
		var at []int64
		if r.URL.Path == "/api/v1/query_range" {
			start, _ := strconv.ParseInt(q.Get("start"), 10, 64)
			end, _ := strconv.ParseInt(q.Get("end"), 10, 64)
			step, _ := strconv.ParseInt(q.Get("step"), 10, 64)
			for p := start; p <= end; p += step {
				at = append(at, p)
			}
		} else {
			p, _ := strconv.ParseInt(q.Get("time"), 10, 64)
			at = []int64{p}
		}
		type result struct {
			Metric map[string]string `json:"metric"`
			Values [][2]any          `json:"values"`
		}
		out := map[string]*result{}
		m := window.FindStringSubmatch(query)
		if strings.Contains(query, "mlops_batch_cumulative_predicted_rows_total") && m != nil {
			n, _ := strconv.ParseInt(m[1], 10, 64)
			seconds := n
			if m[2] == "d" {
				seconds = n * 86400
			}
			for _, p := range at {
				perModel := map[string]float64{}
				first, last := map[string]float64{}, map[string]float64{}
				for _, s := range samples {
					if ts := s.at.Unix(); ts <= p-seconds || ts > p {
						continue
					}
					id := s.model + "|" + s.pod
					if _, ok := first[id]; !ok {
						first[id] = s.v
					}
					last[id] = s.v
					if v, ok := perModel[s.model]; !ok || s.v > v {
						perModel[s.model] = s.v
					}
				}
				if strings.Contains(query, "increase(") {
					perModel = map[string]float64{}
					for id, v := range last {
						perModel[strings.Split(id, "|")[0]] += v - first[id]
					}
				}
				for model, v := range perModel {
					if out[model] == nil {
						out[model] = &result{Metric: map[string]string{"model_name": model}}
					}
					out[model].Values = append(out[model].Values, [2]any{p, strconv.FormatFloat(v, 'f', -1, 64)})
				}
			}
		}
		list := []any{}
		for _, r := range out {
			if q.Get("time") != "" {
				list = append(list, map[string]any{"metric": r.Metric, "value": r.Values[0]})
			} else {
				list = append(list, r)
			}
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"result": list}}); err != nil {
			t.Error(err)
		}
	}))
}

// Batch jobs publish only while they run and each run is a new series (pod).
// The old daily increase() lost the rows done before a run's first sample and
// read nothing on a day with one sample; the level difference gives each
// day's true rows, also across a counter reset and for a model_name that is
// not a namespace name.
func TestSparseBatchRowsAreLevelDifferences(t *testing.T) {
	location := istanbul(t)
	now := time.Date(2026, 12, 11, 10, 30, 0, 0, location)
	var samples []sample
	truth := map[string]map[string]float64{}
	level := map[string]float64{}
	run := 0
	for day := time.Date(2026, 11, 1, 0, 0, 0, 0, location); !day.After(now); day = day.AddDate(0, 0, 1) {
		// ornek-skor runs on odd days, Fraud_Scoring_V2 on even days, once with one sample only
		model, per := "ornek-skor", 100.0
		if day.Day()%2 == 0 {
			model, per = "Fraud_Scoring_V2", 50
		}
		run++
		pod := "run-" + strconv.Itoa(run)
		if day.Equal(time.Date(2026, 11, 21, 0, 0, 0, 0, location)) {
			level[model] = 0 // the job lost its counter: it starts again from zero
		}
		date := day.Format(dateLayout)
		scrapes := 4
		if day.Day() == 14 {
			scrapes = 1
		}
		for i := range scrapes {
			at := day.Add(10*time.Hour + time.Duration(i)*15*time.Minute)
			if at.After(now) {
				break
			}
			// rows were done before each scrape, the first included
			level[model] += per
			samples = append(samples, sample{model, pod, at, level[model]})
			if truth[date] == nil {
				truth[date] = map[string]float64{}
			}
			truth[date][model] += per
		}
	}
	server := fakeBatchThanos(t, samples)
	defer server.Close()
	client := thanos.New(server.URL, time.Second)

	days, failed, _ := readThanos(context.Background(), client, config.ServingRules{}, now)
	if failed != 0 {
		t.Fatalf("%d queries failed", failed)
	}
	for date, models := range truth {
		for model, want := range models {
			if got := days[date][Rows][model]; got != want {
				t.Errorf("%s %s rows = %v, want %v", date, model, got, want)
			}
		}
	}
	for date, values := range days {
		for model, got := range values[Rows] {
			if got != 0 && truth[date][model] != got {
				t.Errorf("%s %s rows = %v, not in the truth", date, model, got)
			}
		}
	}

	// the old query undercounts the same data
	old, err := client.QueryRange(context.Background(), "sum by (model_name) (increase(mlops_batch_cumulative_predicted_rows_total[1d]))",
		time.Date(2026, 11, 2, 0, 0, 0, 0, location), time.Date(2026, 12, 11, 0, 0, 0, 0, location), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var oldSum, trueSum float64
	for _, s := range old {
		for _, p := range s.Points {
			oldSum += p.V
		}
	}
	for date, models := range truth {
		if date < "2026-12-11" {
			for _, v := range models {
				trueSum += v
			}
		}
	}
	if oldSum >= trueSum*0.9 {
		t.Fatalf("old method %v, truth %v: the fake does not show the undercount", oldSum, trueSum)
	}

	// a closed day reads the same a day later, so the store's "closed days only grow" holds
	later, _, _ := readThanos(context.Background(), client, config.ServingRules{}, now.Add(24*time.Hour))
	for date := range truth {
		if date < "2026-12-11" && later[date][Rows] != nil && !maps.Equal(later[date][Rows], days[date][Rows]) {
			t.Errorf("%s changed: %v, then %v", date, days[date][Rows], later[date][Rows])
		}
	}
}

// On a counter that is always scraped, the 7- and 14-day sums of the daily
// rows equal the counter's growth over the same window, and every day of the
// window together equals the growth since the level before the first day —
// also across a summer-time change, where the grid drifts an hour off midnight.
func TestPeriodRowsEqualTheIncreaseOverTheWindow(t *testing.T) {
	for _, tc := range []struct {
		zone string
		now  time.Time
	}{
		{"Europe/Istanbul", time.Date(2026, 12, 11, 7, 30, 0, 0, time.UTC)},
		{"Europe/Berlin", time.Date(2026, 11, 10, 10, 30, 0, 0, time.UTC)}, // 25 Oct: clocks back
	} {
		location, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Skip(err)
		}
		now := tc.now.In(location)
		value := func(at time.Time) float64 { // the counter's value at its last hourly scrape up to at
			hours := math.Floor(at.Sub(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)).Hours())
			return hours * 37.5
		}
		var samples []sample
		for at := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC); !at.After(now); at = at.Add(time.Hour) {
			samples = append(samples, sample{"ornek-skor", "p", at, value(at)})
		}
		server := fakeBatchThanos(t, samples)
		days, failed, _ := readThanos(context.Background(), thanos.New(server.URL, time.Second), config.ServingRules{}, now)
		server.Close()
		if failed != 0 {
			t.Fatalf("%s: %d failed", tc.zone, failed)
		}
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
		var all float64
		for _, v := range days {
			all += v[Rows]["ornek-skor"]
		}
		if seed := midnight.AddDate(0, 0, -(readDays - 1)); all != value(now)-value(seed) {
			t.Errorf("%s: the window's days sum to %v, want %v", tc.zone, all, value(now)-value(seed))
		}
		s := newState()
		today := now.Format(dateLayout)
		for day, v := range days {
			s.merge(day, v, day < today)
		}
		r := build(s, now)
		start := midnight.AddDate(0, 0, -(readDays - 2))
		for i, n := range []int{7, 14} {
			// the period starts at the grid point of its first midnight, an hour off it after a summer-time change
			from := midnight.AddDate(0, 0, -(n - 1))
			want := value(now) - value(start.Add((from.Sub(start)+12*time.Hour)/(24*time.Hour)*24*time.Hour))
			if got := r.Periods[i].Current[Rows]; got != want {
				t.Errorf("%s %dd rows = %v, want the increase %v", tc.zone, n, got, want)
			}
		}
	}
}
