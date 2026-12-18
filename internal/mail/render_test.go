package mail

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"monitor/internal/model"
	"monitor/internal/report"
)

// metricSample uses a metric section of every view and the table view of
// every kind that has one, merged totals and half sections side by side
// (testdata/ornek-metrik.html).
var metricSample = Template{Title: "Örnek Metrik Raporu", Period: "7d", Sections: []Section{
	{Kind: "summary"},
	{Kind: "metric", Metric: "requests", View: "total"}, {Kind: "metric", Metric: "spend", View: "total"},
	{Kind: "metric", Metric: "gpuUtilization", View: "total"},
	{Kind: "metric", Metric: "rows", View: "daily", Width: Half}, {Kind: "metric", Metric: "gpuUtilization", View: "daily", Width: Half},
	{Kind: "metric", Metric: "tokens", View: "daily-table"},
	{Kind: "metric", Metric: "spend", View: "models", Width: Half}, {Kind: "metric", Metric: "gatewayRequests", View: "models-table", Limit: 3, Width: Half},
	{Kind: "batch-daily", View: "table", Width: Half}, {Kind: "llm-daily", View: "table", Width: Half},
	{Kind: "batch-models", View: "table", Limit: 8, Width: Half}, {Kind: "llm-models", View: "table", Width: Half},
	{Kind: "litellm-spend", View: "table"},
}}

// wideSample is the wide layout with two environments: Prod2 (UAT), the
// schedule's, and Prod: a row of three, a row of two, merged totals (six a
// row), two thirds left over as halves (testdata/ornek-genis.html).
var wideSample = Template{Title: "Örnek Geniş Rapor", Period: "7d", Layout: Wide, Sections: []Section{
	{Kind: "summary"},
	{Kind: "metric", Metric: "rows", View: "total", Environment: "prod"}, {Kind: "metric", Metric: "requests", View: "total", Environment: "prod"},
	{Kind: "metric", Metric: "tokens", View: "total", Environment: "prod"}, {Kind: "metric", Metric: "spend", View: "total", Environment: "prod"},
	{Kind: "metric", Metric: "gatewayRequests", View: "total", Environment: "prod"}, {Kind: "metric", Metric: "gpuUtilization", View: "total", Environment: "prod"},
	{Kind: "batch-daily", Width: Third, Environment: "prod"}, {Kind: "batch-health", Width: Third, Environment: "prod"}, {Kind: "inventory", Width: Third, Environment: "prod"},
	{Kind: "batch-daily", Width: Half}, {Kind: "batch-models", Width: Half},
	{Kind: "highlights", Width: Third}, {Kind: "llm-models", Width: Third, Environment: "prod"},
	{Kind: "litellm-spend", Environment: "prod"},
}}

// The golden samples are the renderer's output for the built-ins, a sample of
// the views, a wide sample and the sample data:  UPDATE=1 go test ./internal/mail/  writes them again.
func TestGoldenSamples(t *testing.T) {
	dir := "testdata"
	for _, tpl := range []Template{metricSample, wideSample} {
		if err := CheckTemplate(tpl); err != nil {
			t.Fatal(err)
		}
	}
	book := Book{Templates: map[string]Template{"ornek-metrik": metricSample, "ornek-genis": wideSample}}
	for _, id := range append(slices.Clone(BuiltinIDs), "ornek-metrik", "ornek-genis") {
		tpl, _ := book.Lookup(id)
		msg, err := Render(tpl, Sample(Periods[tpl.Period]), "", SampleTime()) // a day for the daily built-ins
		// two environments: the comparison as scheduled on Prod (SampleSourcesFor)
		if id == "ornek-genis" || id == "karsilastirma-batch-litellm" {
			msg, err = RenderSources(tpl, SampleSourcesFor(tpl), "", SampleTime())
		}
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, id+".html")
		if os.Getenv("UPDATE") != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, msg.HTML, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		golden, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (write it with: UPDATE=1 go test ./internal/mail/)", err)
		}
		if !bytes.Equal(golden, msg.HTML) {
			t.Errorf("%s differs from the renderer's output; write it again with: UPDATE=1 go test ./internal/mail/", path)
		}
	}
}

// What Outlook for Windows (Word engine) cannot show is never in a mail.
func TestRenderIsOutlookSafe(t *testing.T) {
	everything := Template{Title: "Hepsi", Period: "30d"}
	for _, kind := range Kinds {
		everything.Sections = append(everything.Sections, Section{Kind: kind, Metric: map[string]string{"metric": "requests"}[kind]})
	}
	msg, err := Render(everything, Sample(7), "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	html := string(msg.HTML)
	for _, banned := range []string{"<svg", "<img", "<script", "<style", "<link", "display:flex", "display:grid", "@import", "url(", "src=", "href=", "background=", "position:", "float:"} {
		if strings.Contains(strings.ToLower(html), banned) {
			t.Errorf("the mail holds %q", banned)
		}
	}
	for _, want := range []string{`<!--[if mso]>`, `bgcolor="#ffffff"`, `width="640"`, "Segoe UI"} {
		if !strings.Contains(html, want) {
			t.Errorf("the mail lacks %q", want)
		}
	}
	if strings.Contains(html, "ZgotmplZ") {
		t.Error("html/template refused a value (ZgotmplZ)")
	}
	// every section kind rendered, problems too (MANAGER_SHOW_PROBLEMS on)
	if n := strings.Count(html, `border:1px solid #e3e7ec`); n != len(Kinds) {
		t.Errorf("%d section cards, want %d", n, len(Kinds))
	}
	if !strings.Contains(msg.Text, "AÇIK SORUNLAR") || !strings.Contains(msg.Text, "otomatik gönderilmiştir") {
		t.Errorf("text part:\n%s", msg.Text)
	}
	// off: the problems section is left out
	d := Sample(7)
	d.Problems = nil
	msg, _ = Render(everything, d, "Konu", SampleTime())
	if strings.Contains(msg.Text, "AÇIK SORUNLAR") {
		t.Error("problems shown with MANAGER_SHOW_PROBLEMS off")
	}
}

// MANAGER_SHOW_PROBLEMS=off: Collect names no failed job, and batch-health,
// inventory and summary count no failure or unhealthy item (as the manager
// view: how many run, a success rate); on, the same data names them.
func TestRenderWithProblemsOff(t *testing.T) {
	at := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	run := func(phase string) *model.WorkflowRun {
		return &model.WorkflowRun{RunSummary: model.RunSummary{Phase: phase, StartedAt: &at}}
	}
	dash := &model.DashboardResponse{
		Models: []model.Model{{Name: "kredi-skor", Type: model.TypeML, State: model.ModelReady}, {Name: "churn-tahmin", Type: model.TypeML, State: "NotReady"}},
		CronWorkflows: []model.CronWorkflow{
			{Namespace: "risk", Name: "iade-risk", LastRun: run("Failed"), History: []model.RunSummary{run("Failed").RunSummary}},
			{Namespace: "risk", Name: "fraud-puan", LastRun: run("Succeeded"), History: []model.RunSummary{run("Succeeded").RunSummary}},
		},
	}
	w := Sample(7).Window
	tpl := Template{Title: "Hepsi", Period: "7d", Sections: []Section{{Kind: "summary"}, {Kind: "batch-health"}, {Kind: "inventory"}, {Kind: "problems"}}}
	for _, on := range []bool{false, true} {
		dash.ManagerProblems = on
		d := Collect(w, nil, dash, time.UTC)
		msg, err := Render(tpl, d, "Konu", SampleTime())
		if err != nil {
			t.Fatal(err)
		}
		text := string(msg.HTML) + msg.Text
		named := strings.Contains(text, "iade-risk") || strings.Contains(text, "başarısız") || strings.Contains(text, "sağlıklı") || strings.Contains(text, "AÇIK SORUNLAR")
		if !on && (d.Batch.Failed != nil || d.Problems != nil || named) {
			t.Errorf("off: failed %v, problems %v, text:\n%s", d.Batch.Failed, d.Problems, msg.Text)
		}
		if on && (len(d.Batch.Failed) != 1 || !named) {
			t.Errorf("on: failed %v, text:\n%s", d.Batch.Failed, msg.Text)
		}
		if !on && (!strings.Contains(msg.Text, "1 / 2 çalışıyor") || !strings.Contains(msg.Text, "1 / 2 başarılı")) {
			t.Errorf("off: what runs is not shown:\n%s", msg.Text)
		}
	}
}

// Names come from the cluster and LiteLLM: they are escaped, never markup.
func TestRenderEscapesNames(t *testing.T) {
	d := Sample(7)
	d.Window.ByModel[report.Rows][0].Name = `<b onmouseover="x">kötü</b>`
	tpl, _ := Book{}.Lookup("haftalik-batch")
	msg, err := Render(tpl, d, "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(msg.HTML), "<b onmouseover") || !strings.Contains(string(msg.HTML), "&lt;b onmouseover=") {
		t.Error("a name was not escaped")
	}
}

// A hostile name (bidi override, control characters, markup, one long word)
// reaches neither part as it is: no bidi or control character, escaped, and
// clipped so one word cannot widen the mail.
func TestRenderCleansHostileNames(t *testing.T) {
	d := Sample(7)
	long := strings.Repeat("uzunad", 30)
	d.Window.ByModel[report.Rows] = append([]report.Named{{Name: "kötü ‮gnp.exe‬ <i>&\"'\x00\x1b", Value: 3e6}, {Name: long, Value: 2.5e6}}, d.Window.ByModel[report.Rows]...)
	d.Latency = append([]Latency{{Model: long, P95: 1, HasP95: true}}, d.Latency...)
	tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "highlights", Width: Half}, {Kind: "batch-models", Width: Half}, {Kind: "llm-latency"}}}
	msg, err := Render(tpl, d, "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	for part, text := range map[string]string{"html": string(msg.HTML), "text": msg.Text} {
		if strings.ContainsAny(text, "‮‬\x00\x1b") || strings.Contains(text, long) || !strings.Contains(text, strings.Repeat("uzunad", 9)+"uzuna…") {
			t.Errorf("%s part keeps a hostile name:\n%q", part, text)
		}
	}
	if strings.Contains(string(msg.HTML), "<i>") || !strings.Contains(string(msg.HTML), "kötü gnp.exe &lt;i&gt;&amp;&#34;&#39;") {
		t.Errorf("not escaped:\n%s", msg.HTML)
	}
	if !strings.Contains(msg.Text, "- kötü gnp.exe <i>&\"'  : 3 milyon") {
		t.Errorf("text part:\n%s", msg.Text)
	}
}

func TestTurkishNumbers(t *testing.T) {
	for got, want := range map[string]string{
		words(850): "850", words(48_200): "48,2 bin", words(12_400_000): "12,4 milyon", words(1.2e9): "1,2 milyar", words(250_000): "250 bin", words(999.7): "1 bin", words(999_499): "999 bin", words(999_700): "1 milyon", words(999_700_000): "1 milyar",
		money(1234.56): "$1.234,56", money(0.5): "$0,50", group(1234567): "1.234.567", percent(4.54): "%4,5", percent(61.4): "%61",
		seconds(0.82): "820 ms", seconds(6.4): "6,4 sn",
		span(day("2026-12-07"), day("2026-12-13")): "7–13 Aralık 2026", span(day("2026-11-28"), day("2026-12-04")): "28 Kasım – 4 Aralık 2026",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestSubject(t *testing.T) {
	tpl, _ := Book{}.Lookup("haftalik-llm")
	if got := Subject(tpl, Sample(7).Window, ""); got != "Haftalık LLM Raporu · 7–13 Aralık 2026" {
		t.Errorf("subject %q", got)
	}
	if got := Subject(tpl, Sample(7).Window, "Kendi konum"); got != "Kendi konum" {
		t.Errorf("subject %q", got)
	}
}

// no number in a mail is in English form (1,234.56)
func TestNoEnglishNumbers(t *testing.T) {
	tpl, _ := Book{}.Lookup("haftalik-litellm")
	msg, _ := Render(tpl, Sample(7), "Konu", SampleTime())
	if m := regexp.MustCompile(`\$[0-9]+,[0-9]{3}|[0-9]\.[0-9]{2}\b`).FindString(msg.Text); m != "" {
		t.Errorf("English number form %q in:\n%s", m, msg.Text)
	}
}

// Sample(n) covers n days ending the day before SampleTime, its totals the
// sum of its days; Sample(7) is the goldens' week (TestGoldenSamples).
func TestSampleDays(t *testing.T) {
	for _, n := range []int{1, 7, 14, 30} {
		w := Sample(n).Window
		if len(w.Days) != n || w.To != "2026-12-13" || w.Days[n-1].Date != w.To || w.Days[0].Date != w.From ||
			w.From != SampleTime().AddDate(0, 0, -n).Format("2006-01-02") {
			t.Fatalf("%d days: %s to %s, %d days", n, w.From, w.To, len(w.Days))
		}
		sum := 0.0
		for i, d := range w.Days {
			sum += d.Totals[report.Rows]
			if i > 0 && day(d.Date).Sub(day(w.Days[i-1].Date)) != 24*time.Hour {
				t.Errorf("%d days: %s after %s", n, d.Date, w.Days[i-1].Date)
			}
		}
		if math.Abs(sum-w.Current[report.Rows]) > 1 || w.Previous[report.Rows] <= 0 || len(w.ByModel[report.Requests]) != 5 ||
			w.Current[report.GPUUtilization] < 40 || w.Current[report.GPUUtilization] > 70 {
			t.Errorf("%d days: rows %v of %v, previous %v, gpu %v", n, sum, w.Current[report.Rows], w.Previous[report.Rows], w.Current[report.GPUUtilization])
		}
	}
	if got := Subject(Template{Title: "Aylık", Period: "30d"}, Sample(30).Window, ""); got != "Aylık · 14 Kasım – 13 Aralık 2026" {
		t.Errorf("subject %q", got)
	}
}
