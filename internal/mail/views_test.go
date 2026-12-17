package mail

import (
	"strings"
	"testing"
	"unicode"

	"monitor/internal/report"
)

func renderOne(t *testing.T, s Section, d Data) Message {
	t.Helper()
	msg, err := Render(Template{Title: "Görünüm", Period: "7d", Sections: []Section{s}}, d, "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(msg.HTML), "ZgotmplZ") {
		t.Errorf("%+v: html/template refused a value", s)
	}
	return msg
}

// Every view of every metric renders in both parts; the text part says what the HTML shows.
func TestMetricViews(t *testing.T) {
	for _, metric := range Metrics {
		for _, view := range Views["metric"] {
			s := Section{Kind: "metric", Metric: metric, View: view}
			if CheckTemplate(Template{Title: "a", Period: "7d", Sections: []Section{s}}) != nil {
				continue // models of a GPU average
			}
			msg := renderOne(t, s, Sample(7))
			title := metricInfos[metric].name + " · "
			if !strings.Contains(string(msg.HTML), title) || !strings.Contains(msg.Text, strings.ToUpperSpecial(unicode.TurkishCase, title)) {
				t.Errorf("%s %s: no title %q:\n%s", metric, view, title, msg.Text)
			}
			if strings.Contains(msg.Text, noData) {
				t.Errorf("%s %s: no data with the sample:\n%s", metric, view, msg.Text)
			}
		}
	}
	for s, want := range map[Section][]string{
		{Kind: "metric", Metric: "requests", View: "total"}:               {"LLM isteği: 283 bin (önceki 7 güne göre ▲ %11)"},
		{Kind: "metric", Metric: "gpuUtilization", View: "total"}:         {"GPU KULLANIMI · DÖNEM ORTALAMASI", "%61 (önceki 7 güne göre ▲ 3,5 puan)"},
		{Kind: "metric", Metric: "requests", View: "daily"}:               {"\nLLM İSTEĞİ · GÜNLÜK\n"}, // Turkish casing: İ, not I
		{Kind: "metric", Metric: "spend", View: "daily"}:                  {"Toplam: $395,10", "En yoğun gün: 11 Aralık Cuma"},
		{Kind: "metric", Metric: "gpuAllocation", View: "daily"}:          {"Ortalama: %71", "En yüksek gün"},
		{Kind: "metric", Metric: "tokens", View: "daily-table"}:           {"- 7 Aralık Pazartesi · İşlenen token 38,1 milyon", "Toplam: 265 milyon · Günlük ortalama: 37,9 milyon"},
		{Kind: "metric", Metric: "requests", View: "models"}:              {"asistan-70b (llm-genel): 121 bin · %43 pay"},
		{Kind: "metric", Metric: "spend", View: "models-table", Limit: 2}: {"- gpt-dis-genel · LiteLLM harcaması $162,40 · Pay %41", "Toplam 5 model; ilk 2 gösteriliyor."},
		{Kind: "batch-daily", View: "table"}:                              {"- 13 Aralık Pazar · Tahmin edilen satır 690 bin"},
		{Kind: "llm-daily", View: "table"}:                                {"- 7 Aralık Pazartesi · LLM isteği 41,2 bin · İşlenen token 38,1 milyon"},
		{Kind: "batch-models", View: "table", Limit: 2}:                   {"- kredi-skor · Tahmin edilen satır 2,4 milyon · Pay %23", "Toplam 8 iş; ilk 2"},
		{Kind: "llm-models", View: "table"}:                               {"- embed-m3 (llm-genel) · İstek 29,8 bin · Token 22,4 milyon"},
		{Kind: "litellm-spend", View: "table"}:                            {"- gpt-dis-genel · Harcama $162,40 · Pay %41 · İstek 38,2 bin · 1.000 istek başına $4,25"},
	} {
		msg := renderOne(t, s, Sample(7))
		for _, w := range want {
			if !strings.Contains(msg.Text, w) {
				t.Errorf("%+v: no %q in:\n%s", s, w, msg.Text)
			}
		}
		if s.View == "table" || strings.HasSuffix(s.View, "-table") {
			if !strings.Contains(string(msg.HTML), "border-bottom:1px solid #d5dbe1") {
				t.Errorf("%+v: no table in the HTML", s)
			}
		}
	}
	// a GPU average is never a "Toplam"
	for _, view := range []string{"total", "daily", "daily-table"} {
		if msg := renderOne(t, Section{Kind: "metric", Metric: "gpuUtilization", View: view}, Sample(7)); strings.Contains(msg.Text, "Toplam") {
			t.Errorf("gpu %s says Toplam:\n%s", view, msg.Text)
		}
	}
}

// No data: the usual line; a metric or view the rules refuse never reaches
// the page, and the renderer does not trust them either.
func TestMetricViewsWithoutData(t *testing.T) {
	for _, view := range Views["metric"] {
		msg := renderOne(t, Section{Kind: "metric", Metric: "spend", View: view}, Data{Window: report.Window{From: "2026-12-07", To: "2026-12-13"}})
		if !strings.Contains(msg.Text, noData) {
			t.Errorf("%s: %s", view, msg.Text)
		}
	}
	if msg := renderOne(t, Section{Kind: "metric", Metric: "<script>", View: "total"}, Sample(7)); strings.Contains(msg.Text, "script") || strings.Contains(string(msg.HTML), "script") {
		t.Errorf("an unknown metric rendered:\n%s", msg.Text)
	}
	if msg := renderOne(t, Section{Kind: "metric", Metric: "rows", View: "<b>"}, Sample(7)); !strings.Contains(msg.Text, "TAHMİN EDİLEN SATIR · DÖNEM TOPLAMI") {
		t.Errorf("an unknown view is not the default:\n%s", msg.Text)
	}
	if msg := renderOne(t, Section{Kind: "batch-models", View: "<b>"}, Sample(7)); strings.Contains(string(msg.HTML), "<b>") || !strings.Contains(string(msg.HTML), "kredi-skor") {
		t.Error("an unknown view of a kind is not its default")
	}
}

// A metric block is a topic of the summary and the highlights, as its kind.
func TestMetricBlockIsATopic(t *testing.T) {
	msg, err := Render(Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "summary"}, {Kind: "metric", Metric: "gpuAllocation", View: "daily"}}},
		Sample(7), "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Text, "Ayrılan GPU ort.") || strings.Contains(msg.Text, "LLM isteği:") {
		t.Errorf("summary is not about the GPU only:\n%s", msg.Text)
	}
}
