package mail

import (
	"math"
	"slices"
	"time"

	"monitor/internal/report"
)

// Sample is fixed, invented data for a window of days (1 or more) that ends
// the day before SampleTime: the golden samples (testdata/<id>.html, 7 days),
// which the web demo shows as the built-ins' previews, and cmd/mailpreview
// (the template's period) render it. Sample(7) is the week below as written;
// other lengths repeat its weekdays, a little lower and uneven week by week
// further back, with the totals, the previous period and the per-model
// figures scaled to match.
func Sample(days int) Data {
	if days == 7 {
		return week()
	}
	return stretch(week(), max(days, 1))
}

// SampleSources are the sample's two environments for a mail of a template
// that names them: "prod2", "Prod2 (UAT)", the default (Sample) and the
// schedule's, and "prod", "Prod", busier (other figures, the same names). An
// id of neither has no data, as an environment the server does not list.
func SampleSources(days int) Sources {
	return Sources{Default: "prod2", Local: "prod2", Envs: map[string]Source{
		"prod2": {Name: "Prod2 (UAT)", Data: Sample(days)},
		"prod":  {Name: "Prod", Data: busier(Sample(days), 2.6)},
	}}
}

// SampleSourcesFor are SampleSources for t's period. A template with a
// section on DefaultEnvironment is drawn as scheduled on "prod", so it sets
// Prod beside the default Prod2 (UAT): on the default one its sections would
// stand twice for one environment, which a schedule may not save.
func SampleSourcesFor(t Template) Sources {
	src := SampleSources(Periods[t.Period])
	if slices.ContainsFunc(t.Sections, func(s Section) bool { return s.Environment == DefaultEnvironment }) {
		src.Default = "prod"
	}
	return src
}

// busier is d with its counts and sums times f, the GPUs a little busier.
func busier(d Data, f float64) Data {
	scale := func(t report.Totals) report.Totals {
		out := report.Totals{}
		for k, v := range t {
			out[k] = v * f
			if k == report.GPUUtilization || k == report.GPUAllocation {
				out[k] = min(v+14, 100)
			}
		}
		return out
	}
	w := d.Window
	w.Current, w.Previous = scale(w.Current), scale(w.Previous)
	w.Days = slices.Clone(w.Days)
	for i := range w.Days {
		w.Days[i].Totals = scale(w.Days[i].Totals)
	}
	byModel := report.ByModel{}
	for k, list := range w.ByModel {
		for _, n := range list {
			byModel[k] = append(byModel[k], report.Named{Name: n.Name, Value: n.Value * f})
		}
	}
	w.ByModel = byModel // before d.Window = w: in one assignment d.Window took the unscaled lists
	d.Window = w
	d.Batch.Jobs, d.Batch.Runs, d.Batch.Succeeded = 41, int(float64(d.Batch.Runs)*f), int(float64(d.Batch.Runs)*f)-1
	d.Batch.Failed = d.Batch.Failed[:1]
	d.Inventory = []Count{{Label: "Dil modeli (LLM)", Total: 14, Healthy: 14}, {Label: "Tahmin modeli (ML)", Total: 31, Healthy: 31},
		{Label: "Özel servis", Total: 6, Healthy: 5}, {Label: "Zamanlanmış batch işi", Total: 41, Healthy: 40}}
	d.Problems = []Count{{Label: "Özel servis", Total: 1}, {Label: "Zamanlanmış batch işi", Total: 1}}
	return d
}

// wobble makes the weeks before the last differ from each other.
var wobble = []float64{0, 0.04, -0.03, 0.02, -0.05, 0.03, -0.02}

// stretch makes week's data n days long, ending on its last day.
func stretch(d Data, n int) Data {
	w := d.Window
	end := day(w.To)
	out := report.Window{From: end.AddDate(0, 0, 1-n).Format("2006-01-02"), To: w.To, Current: report.Totals{}, Previous: report.Totals{}, ByModel: report.ByModel{}}
	for i := range n {
		date := end.AddDate(0, 0, i+1-n)
		back := (n - 1 - i) / 7 // weeks before the last
		f := (1 - 0.04*float64(back)) * (1 + wobble[(i+back)%len(wobble)])
		if back == 0 {
			f = 1
		}
		totals := report.Totals{}
		for k, v := range w.Days[(int(date.Weekday())+6)%7].Totals { // w.Days starts on a Monday
			switch k {
			case report.GPUUtilization:
				totals[k] = v - float64(back)
			case report.GPUAllocation:
				totals[k] = v
			default:
				totals[k] = v * f
			}
			out.Current[k] += totals[k]
		}
		out.Days = append(out.Days, report.Day{Date: date.Format("2006-01-02"), Totals: totals})
	}
	for k, v := range out.Current {
		switch k {
		case report.GPUUtilization, report.GPUAllocation: // means, not sums
			out.Current[k] = math.Round(v/float64(n)*10) / 10
			out.Previous[k] = w.Previous[k]
		default:
			scale := v / w.Current[k]
			out.Previous[k] = w.Previous[k] * scale
			for _, m := range w.ByModel[k] {
				out.ByModel[k] = append(out.ByModel[k], report.Named{Name: m.Name, Value: m.Value * scale})
			}
		}
	}
	d.Window = out
	runs, failed := int(math.Round(154*float64(n)/7)), int(math.Round(4*float64(n)/7))
	d.Batch.Runs, d.Batch.Succeeded = runs, runs-failed
	return d
}

// week is the sample's seven days, 7 to 13 December 2026.
func week() Data {
	days := []report.Day{}
	rows := []float64{1.62e6, 1.71e6, 1.58e6, 1.94e6, 2.08e6, 0.74e6, 0.69e6}
	requests := []float64{41200, 45800, 47100, 52300, 61300, 18900, 16400}
	tokens := []float64{38.1e6, 42.6e6, 44.0e6, 49.8e6, 58.2e6, 17.3e6, 15.1e6}
	spend := []float64{58.4, 63.1, 66.9, 72.5, 88.2, 24.7, 21.3}
	gw := []float64{21400, 23900, 24800, 27100, 31600, 9100, 8200}
	gwTokens := []float64{17.9e6, 20.1e6, 20.8e6, 22.7e6, 26.4e6, 7.6e6, 6.9e6}
	for i := range 7 {
		days = append(days, report.Day{Date: time.Date(2026, 12, 7+i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), Totals: report.Totals{
			report.Rows: rows[i], report.Requests: requests[i], report.Tokens: tokens[i], report.Spend: spend[i], report.GatewayRequests: gw[i], report.GatewayTokens: gwTokens[i],
			report.GPUUtilization: 58 + float64(i), report.GPUAllocation: 71}})
	}
	sum := func(v []float64) (s float64) {
		for _, x := range v {
			s += x
		}
		return s
	}
	return Data{
		Window: report.Window{From: "2026-12-07", To: "2026-12-13", Days: days,
			Current: report.Totals{report.Rows: sum(rows), report.Requests: sum(requests), report.Tokens: sum(tokens), report.Spend: sum(spend),
				report.GatewayRequests: sum(gw), report.GatewayTokens: sum(gwTokens), report.GPUUtilization: 61.4, report.GPUAllocation: 71.2},
			Previous: report.Totals{report.Rows: 9.62e6, report.Requests: 255400, report.Tokens: 236.9e6, report.Spend: 371.8,
				report.GatewayRequests: 139800, report.GatewayTokens: 117.3e6, report.GPUUtilization: 57.9, report.GPUAllocation: 70.4},
			ByModel: report.ByModel{
				report.Rows: {{Name: "kredi-skor", Value: 2.41e6}, {Name: "churn-tahmin", Value: 2.02e6}, {Name: "kampanya-oneri", Value: 1.66e6},
					{Name: "fraud-puan", Value: 1.31e6}, {Name: "stok-tahmin", Value: 1.02e6}, {Name: "iade-risk", Value: 0.87e6},
					{Name: "segment-ata", Value: 0.66e6}, {Name: "fiyat-esnek", Value: 0.41e6}},
				report.Requests: {{Name: "llm-genel/asistan-70b/asistan-70b", Value: 121400}, {Name: "llm-genel/kod-yardim/kod-yardim-32b", Value: 68300},
					{Name: "rag-ekibi/belge-ozet/ozet-8b", Value: 46100}, {Name: "llm-genel/embed-m3/embed-m3", Value: 29800}, {Name: "cagri-merkezi/cagri-ozet/ozet-8b", Value: 17400}},
				report.Tokens: {{Name: "llm-genel/asistan-70b/asistan-70b", Value: 131.5e6}, {Name: "llm-genel/kod-yardim/kod-yardim-32b", Value: 58.2e6},
					{Name: "rag-ekibi/belge-ozet/ozet-8b", Value: 41.7e6}, {Name: "llm-genel/embed-m3/embed-m3", Value: 22.4e6}, {Name: "cagri-merkezi/cagri-ozet/ozet-8b", Value: 11.3e6}},
				report.Spend: {{Name: "gpt-dis-genel", Value: 162.4}, {Name: "asistan-70b", Value: 103.8}, {Name: "kod-yardim-32b", Value: 61.2},
					{Name: "ozet-8b", Value: 40.9}, {Name: "embed-m3", Value: 26.8}},
				report.GatewayRequests: {{Name: "gpt-dis-genel", Value: 38200}, {Name: "asistan-70b", Value: 51900}, {Name: "kod-yardim-32b", Value: 22400},
					{Name: "ozet-8b", Value: 24100}, {Name: "embed-m3", Value: 9500}},
				report.GatewayTokens: {{Name: "asistan-70b", Value: 48.6e6}, {Name: "gpt-dis-genel", Value: 31.2e6}, {Name: "kod-yardim-32b", Value: 21.5e6},
					{Name: "ozet-8b", Value: 16.8e6}, {Name: "embed-m3", Value: 4.3e6}},
			}},
		Latency: []Latency{{Model: "asistan-70b", P95: 6.4, FirstToken: 0.82, HasP95: true, HasFirst: true}, {Model: "kod-yardim-32b", P95: 4.1, FirstToken: 0.46, HasP95: true, HasFirst: true},
			{Model: "ozet-8b", P95: 2.3, FirstToken: 0.21, HasP95: true, HasFirst: true}, {Model: "embed-m3", P95: 0.09, HasP95: true}},
		Profiles:  []Profile{{Name: "GH200", Capacity: 16, Requested: 12}, {Name: "1g.20gb", Capacity: 28, Requested: 19}, {Name: "2g.20gb", Capacity: 14, Requested: 6}, {Name: "4g.40gb", Capacity: 6, Requested: 5}},
		Inventory: []Count{{Label: "Dil modeli (LLM)", Total: 9, Healthy: 9}, {Label: "Tahmin modeli (ML)", Total: 14, Healthy: 13}, {Label: "Özel servis", Total: 4, Healthy: 4}, {Label: "Zamanlanmış batch işi", Total: 23, Healthy: 21}},
		Batch:     BatchHealth{Jobs: 23, Suspended: 1, Runs: 154, Succeeded: 150, Failed: []string{"pazarlama/kampanya-oneri", "risk/iade-risk"}},
		Problems:  []Count{{Label: "Tahmin modeli (ML)", Total: 1}, {Label: "Zamanlanmış batch işi", Total: 2}},
	}
}

// SampleTime is when the sample mails say they were generated.
func SampleTime() time.Time { return time.Date(2026, 12, 14, 8, 30, 0, 0, time.UTC) }
