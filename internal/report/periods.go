package report

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"monitor/internal/model"
)

// Totals are the sums of a period, a day or a month by metric; for an average
// (gpuUtilization, gpuAllocation) the mean of the days that have it. A metric
// that is absent had no source or no data.
type Totals map[string]float64

// ByModel lists each metric's models, largest first, at most maxNamed.
type ByModel map[string][]Named

type Period struct {
	ID   string `json:"id"`   // "7d", "14d", "30d"
	From string `json:"from"` // local dates, inclusive; To is today
	To   string `json:"to"`
	// Days is how much of the period has passed: its whole days plus the part
	// of today gone by (6.5 for a week at noon). The UI scales the previous
	// period to this length before comparing, so a part of today is not a fall.
	Days float64 `json:"days"`
	// Previous is the same length right before From, with only the metrics
	// whose data reaches back that far.
	Current  Totals  `json:"current"`
	Previous Totals  `json:"previous"`
	ByModel  ByModel `json:"byModel"`
}

// Day is one local day's totals, written as {"date": ..., <metric>: ...}.
type Day struct {
	Date   string
	Totals Totals
}

func (d Day) MarshalJSON() ([]byte, error) {
	out := map[string]any{"date": d.Date}
	for metric, value := range d.Totals {
		out[metric] = value
	}
	return json.Marshal(out)
}

type Month struct {
	Month    string  `json:"month"`    // "2026-11"
	Days     int     `json:"days"`     // days that had data
	Complete bool    `json:"complete"` // the month is over
	Totals   Totals  `json:"totals"`
	ByModel  ByModel `json:"byModel"`
	// AverageDays is, per average metric (gpuUtilization, gpuAllocation), how
	// many days its mean is of: a year is the day-weighted mean of its months.
	AverageDays map[string]int `json:"averageDays,omitempty"`
}

type StoreHealth struct {
	Enabled bool   `json:"enabled"`
	State   string `json:"state"` // ok, error, off
	Error   string `json:"error,omitempty"`
}

// Response is the GET /api/report payload. Everything in it is a sum; it
// names models, never LiteLLM keys, users or teams, and goes to viewers too.
type Response struct {
	GeneratedAt time.Time `json:"generatedAt"`
	Timezone    string    `json:"timezone"`
	Currency    string    `json:"currency"`
	Sources     struct {
		Thanos  *model.SourceHealth `json:"thanos,omitempty"`
		LiteLLM *model.SourceHealth `json:"litellm,omitempty"`
		Store   StoreHealth         `json:"store"`
	} `json:"sources"`
	Periods []Period `json:"periods"`
	Days    []Day    `json:"days"`
	Months  []Month  `json:"months"`
}

// build computes the periods, days and months of s as seen at now (in the
// report's zone). The sources' health is filled in by the caller.
func build(s *state, now time.Time) Response {
	today := startOfDay(now)
	date := func(daysBack int) string { return calendarDay(now).AddDate(0, 0, -daysBack).Format(dateLayout) }
	out := Response{GeneratedAt: now.UTC(), Timezone: now.Location().String(), Currency: "USD", Periods: []Period{}, Days: []Day{}, Months: []Month{}}

	earliest := firstDays(s)
	sumDays := func(from, to string) Values { return sumDays(s, from, to) }

	// Periods end today, so a fresh source shows at once; Days says how much
	// of today is in them.
	elapsed := now.Sub(today).Hours() / 24
	for _, n := range []int{7, 14, 30} {
		from, to := date(n-1), date(0)
		current := sumDays(from, to)
		period := Period{ID: map[int]string{7: "7d", 14: "14d", 30: "30d"}[n], From: from, To: to,
			Days: float64(n-1) + elapsed, Current: totals(current), Previous: Totals{}, ByModel: byModel(current)}
		previousFrom := date(2*n - 1)
		// A metric whose data begins after the previous period's first day would
		// compare a part with a whole. A quiet day inside it is not a gap: the
		// sources are read again over the whole window on every refresh.
		for metric, value := range totals(sumDays(previousFrom, date(n))) {
			if first, ok := earliest[metric]; ok && first <= previousFrom {
				period.Previous[metric] = value
			}
		}
		out.Periods = append(out.Periods, period)
	}

	for back := readDays - 1; back >= 0; back-- {
		day := date(back)
		out.Days = append(out.Days, Day{Date: day, Totals: totals(s.Days[day])})
	}

	current := now.Format(monthLayout)
	months := map[string]*Month{current: {Month: current}}
	values := map[string]Values{}
	for month, record := range s.Months {
		months[month] = &Month{Month: month, Days: record.Days}
		values[month] = Values{} // a copy: the stored record is not changed below
		for metric, keys := range record.Values {
			values[month][metric] = keys
		}
	}
	dayValues, dayCounts := map[string]Values{}, map[string]int{}
	for day, v := range s.Days {
		month := day[:7]
		if dayValues[month] == nil {
			dayValues[month] = Values{}
		}
		dayValues[month].addAll(v)
		dayCounts[month]++
	}
	for month, v := range dayValues {
		v.finish()
		if months[month] == nil {
			months[month] = &Month{Month: month}
		}
		if values[month] == nil {
			values[month] = Values{}
		}
		// days are the finer record: where both have a metric, the days count
		for metric, keys := range v {
			values[month][metric] = keys
		}
		months[month].Days = max(months[month].Days, dayCounts[month])
	}
	for name, m := range months {
		if name > current {
			continue // a LiteLLM (UTC) day already in the next local month
		}
		m.Complete = name < current
		m.Totals, m.ByModel = totals(values[name]), byModel(values[name])
		for _, metric := range averages {
			if days := values[name][metric][daysKey]; days > 0 {
				if m.AverageDays == nil {
					m.AverageDays = map[string]int{}
				}
				m.AverageDays[metric] = int(days)
			}
		}
		out.Months = append(out.Months, *m)
	}
	slices.SortFunc(out.Months, func(a, b Month) int { return cmp.Compare(a.Month, b.Month) })
	out.Months = out.Months[max(0, len(out.Months)-maxMonths):]
	return out
}

// calendarDay is t's local date at noon UTC: whole days are added to it and
// its date written without meeting a summer-time change.
func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC)
}

// startOfDay is the first instant of t's local day. Where clocks go forward
// at midnight (America/Havana, America/Santiago, Asia/Beirut) 00:00 does not
// exist, and time.Date may answer 23:00 of the day before: that day begins
// at the change, an hour later.
func startOfDay(t time.Time) time.Time {
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	for start.Day() != t.Day() {
		start = start.Add(time.Hour)
	}
	return start
}

// firstDays is where each metric's data begins, stored days or months.
func firstDays(s *state) map[string]string {
	earliest := map[string]string{}
	note := func(metric, day string) {
		if first, ok := earliest[metric]; !ok || day < first {
			earliest[metric] = day
		}
	}
	for day, values := range s.Days {
		for metric := range values {
			note(metric, day)
		}
	}
	for month, record := range s.Months {
		for metric := range record.Values {
			note(metric, month+"-01")
		}
	}
	return earliest
}

// sumDays sums the stored days from..to (inclusive); an average is the mean
// of the days that have it.
func sumDays(s *state, from, to string) Values {
	sum := Values{}
	for day, values := range s.Days {
		if day >= from && day <= to {
			sum.addAll(values)
		}
	}
	return sum.finish()
}

// Window is a closed period for a report e-mail: n whole local days ending
// yesterday, the n days before it (only metrics whose data reaches back that
// far, as in Period), the models, and each day's totals.
type Window struct {
	From, To string // local dates, inclusive
	Current  Totals
	Previous Totals
	ByModel  ByModel
	Days     []Day
}

// Window builds the closed window of n days (1 to readDays/2) before now's
// local day, from memory.
func (s *Source) Window(now time.Time, n int) Window {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return window(s.state, now.In(s.location), n)
}

func window(s *state, now time.Time, n int) Window {
	n = min(max(n, 1), readDays/2)
	date := func(daysBack int) string { return calendarDay(now).AddDate(0, 0, -daysBack).Format(dateLayout) }
	current := sumDays(s, date(n), date(1))
	w := Window{From: date(n), To: date(1), Current: totals(current), Previous: Totals{}, ByModel: byModel(current)}
	earliest := firstDays(s)
	previousFrom := date(2 * n)
	for metric, value := range totals(sumDays(s, previousFrom, date(n+1))) {
		if first, ok := earliest[metric]; ok && first <= previousFrom {
			w.Previous[metric] = value
		}
	}
	for back := n; back >= 1; back-- {
		w.Days = append(w.Days, Day{Date: date(back), Totals: totals(s.Days[date(back)])})
	}
	return w
}

func totals(v Values) Totals {
	out := Totals{}
	for metric, keys := range v {
		if slices.Contains(averages, metric) {
			out[metric] = keys[meanKey]
			continue
		}
		var sum float64
		for _, value := range keys {
			sum += value
		}
		out[metric] = sum
	}
	return out
}

func byModel(v Values) ByModel {
	out := ByModel{}
	for metric, keys := range v {
		if slices.Contains(averages, metric) {
			continue // cluster-wide only
		}
		out[metric] = top(keys, maxNamed)
	}
	return out
}
