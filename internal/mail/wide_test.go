package mail

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"monitor/internal/report"
)

// The rows of a wide template: like widths fill a row (three thirds, two
// halves); two thirds left over are two halves, one is across; a day chart of
// more than seven days in a third is a half (across when alone).
func TestWideLayoutRows(t *testing.T) {
	third := func(kind string) Section { return Section{Kind: kind, Width: Third} }
	half := func(kind string) Section { return Section{Kind: kind, Width: Half} }
	for name, c := range map[string]struct {
		period   string
		sections []Section
		want     []string
	}{
		"three thirds":          {"7d", []Section{third("gpu"), third("inventory"), third("llm-latency")}, []string{"GPU | Envanter | Yanıt süreleri"}},
		"two thirds are halves": {"7d", []Section{third("gpu"), third("inventory")}, []string{"GPU | Envanter"}},
		"one third is across":   {"7d", []Section{third("gpu"), {Kind: "inventory"}}, []string{"GPU", "Envanter"}},
		"four thirds":           {"7d", []Section{third("gpu"), third("inventory"), third("llm-latency"), third("batch-health")}, []string{"GPU | Envanter | Yanıt süreleri", "Zamanlanmış işlerin durumu"}},
		"five thirds":           {"7d", []Section{third("gpu"), third("inventory"), third("llm-latency"), third("batch-health"), third("problems")}, []string{"GPU | Envanter | Yanıt süreleri", "Zamanlanmış işlerin durumu | Açık sorunlar"}},
		"halves then thirds": {"7d", []Section{half("gpu"), half("inventory"), third("llm-latency"), third("batch-health"), third("problems")},
			[]string{"GPU | Envanter", "Yanıt süreleri | Zamanlanmış işlerin durumu | Açık sorunlar"}},
		"a half between thirds": {"7d", []Section{third("gpu"), half("inventory"), third("llm-latency")}, []string{"GPU", "Envanter", "Yanıt süreleri"}},
		"a week chart is a third": {"7d", []Section{third("batch-daily"), third("gpu"), third("inventory")},
			[]string{"Günlük tahmin edilen satır | GPU | Envanter"}},
		"a month chart in a third is a half": {"30d", []Section{third("batch-daily"), half("gpu")}, []string{"Günlük tahmin edilen satır | GPU"}},
		"alone, across":                      {"30d", []Section{third("batch-daily"), third("gpu"), third("inventory")}, []string{"Günlük tahmin edilen satır", "GPU | Envanter"}},
		"a month chart may be half":          {"30d", []Section{half("batch-daily"), half("gpu")}, []string{"Günlük tahmin edilen satır | GPU"}},
	} {
		got := titlesOf(t, Template{Title: "a", Period: c.period, Layout: Wide, Sections: c.sections}, Sample(Periods[c.period]))
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s: rows %q, want %q", name, got, c.want)
		}
	}
}

// In the wide layout merged totals are up to six a row; in the standard one four.
func TestWideMergedTotals(t *testing.T) {
	var sections []Section
	for _, m := range []string{report.Rows, report.Requests, report.Tokens, report.Spend, report.GatewayRequests, report.GPUUtilization} {
		sections = append(sections, Section{Kind: "metric", Metric: m, View: "total"})
	}
	for layout, want := range map[string]string{Wide: "width:15%;", "": "width:32%;"} { // 6 in a row; 3 and 3
		tpl := Template{Title: "a", Period: "7d", Layout: layout, Sections: sections}
		if err := CheckTemplate(tpl); err != nil {
			t.Fatal(err)
		}
		msg, err := Render(tpl, Sample(7), "Konu", SampleTime())
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(msg.HTML), `bgcolor="#f7f9fb" style="`+want); n != 6 {
			t.Errorf("layout %q: %d tiles of %s", layout, n, want)
		}
	}
	if got := tileRows(make([]tile, 9), true); len(got) != 2 || len(got[0]) != 5 {
		t.Errorf("9 wide tiles: %d rows", len(got))
	}
}

// twoEnvs are environments whose figures tell them apart: Prod's rows are 7
// a day, UAT's 3; each knows how often it was read.
func twoEnvs() Sources {
	data := func(perDay float64, job string) Data {
		d := Sample(7)
		for i := range d.Window.Days {
			d.Window.Days[i].Totals = report.Totals{report.Rows: perDay}
		}
		d.Window.Current = report.Totals{report.Rows: perDay * 7}
		d.Window.Previous = report.Totals{}
		d.Window.ByModel = report.ByModel{report.Rows: {{Name: job, Value: perDay * 7}}}
		return d
	}
	return Sources{Default: "prod2", Envs: map[string]Source{
		"prod2": {Name: "Prod2 (UAT)", Data: data(3, "uat-isi")},
		"prod":  {Name: "Prod", Data: data(7, "prod-isi")},
	}}
}

// A section shows its own environment's data and never another's; titles
// name the environment only when the mail shows more than one; totals of two
// environments merge, each tile named; an environment without data shows none.
func TestSectionEnvironments(t *testing.T) {
	src := twoEnvs()
	mixed := Template{Title: "a", Period: "7d", Layout: Wide, Sections: []Section{
		{Kind: "batch-models", Environment: "prod"}, {Kind: "batch-models"},
		{Kind: "metric", Metric: report.Rows, View: "total", Environment: "prod"}, {Kind: "metric", Metric: report.Rows, View: "total"},
	}}
	if err := CheckTemplate(mixed); err != nil {
		t.Fatal(err)
	}
	msg, err := RenderSources(mixed, src, "", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"PROD · EN ÇOK SATIR TAHMİN EDEN BATCH İŞLERİ\n" + strings.Repeat("-", 44) + "\n- prod-isi: 49 · %100 pay",
		"PROD2 (UAT) · EN ÇOK SATIR TAHMİN EDEN BATCH İŞLERİ\n" + strings.Repeat("-", 51) + "\n- uat-isi: 21 · %100 pay",
		"\nDÖNEM TOPLAMLARI\n----------------\n- Prod · Tahmin edilen satır: 49\n- Prod2 (UAT) · Tahmin edilen satır: 21\n",
	} {
		if !strings.Contains(msg.Text, want) {
			t.Errorf("no %q in:\n%s", want, msg.Text)
		}
	}
	html := string(msg.HTML)
	if !strings.Contains(html, "Prod · En çok satır tahmin eden batch işleri") || !strings.Contains(html, ">Prod2 (UAT) · Tahmin edilen satır<") ||
		strings.Contains(html, "· Dönem toplamları") || strings.Contains(msg.Text, "DÖNEM TOPLAMI\n") {
		t.Error("the HTML names no environment, or two environments' totals are not one block of named tiles")
	}
	// totals of one environment in a mail of two: merged, the title names it, the tiles do not
	one := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "batch-models"},
		{Kind: "metric", Metric: report.Rows, View: "total", Environment: "prod"}, {Kind: "metric", Metric: report.Spend, View: "total", Environment: "prod"}}}
	src.Envs["prod"].Data.Window.Current[report.Spend] = 5
	if msg, err = RenderSources(one, src, "", SampleTime()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Text, "PROD · DÖNEM TOPLAMLARI\n") || strings.Contains(msg.Text, "- Prod ·") {
		t.Errorf("one environment's totals:\n%s", msg.Text)
	}
	// one environment: no prefix, whichever it is
	for _, env := range []string{"", "prod"} {
		one := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "batch-models", Environment: env}, {Kind: "summary", Environment: env}}}
		msg, err := RenderSources(one, src, "", SampleTime())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(msg.Text, "PROD") || strings.Contains(string(msg.HTML), "Prod") {
			t.Errorf("environment %q alone is named:\n%s", env, msg.Text)
		}
		job := map[string]string{"": "uat-isi", "prod": "prod-isi"}[env]
		other := map[string]string{"": "prod-isi", "prod": "uat-isi"}[env]
		if !strings.Contains(msg.Text, job) || strings.Contains(msg.Text, other) {
			t.Errorf("environment %q shows another's data:\n%s", env, msg.Text)
		}
	}
	// an environment the sources lack: no figures at all, the days still named
	lost := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "batch-models", Environment: "gone"}, {Kind: "batch-daily", Environment: "gone"}}}
	msg, err = RenderSources(lost, src, "", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.Text, "isi") || strings.Count(msg.Text, noData) != 2 || !strings.Contains(msg.Text, "7–13 Aralık 2026") {
		t.Errorf("an unknown environment:\n%s", msg.Text)
	}
}

// Compose collects each environment the mail shows once, the schedule's only
// when a section shows it, and names them with name.
func TestComposeCollectsEachEnvironmentOnce(t *testing.T) {
	src := twoEnvs()
	var collected []string
	m := &Service{Location: time.UTC, Collect: func(env string, days int, now time.Time) Data {
		collected = append(collected, env)
		return src.Envs[env].Data
	}}
	tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "summary", Environment: "prod"}, {Kind: "batch-models"},
		{Kind: "batch-daily", Environment: "prod"}, {Kind: "batch-health"}, {Kind: "inventory", Environment: "prod"}}}
	msg, err := m.Compose(tpl, EnvIDs{Schedule: "prod2"}, "", SampleTime(), func(id string) string { return "<" + id + ">" })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(collected, ",") != "prod,prod2" || !strings.Contains(string(msg.HTML), "&lt;prod&gt; · Dönem özeti") {
		t.Errorf("collected %v", collected)
	}
	collected = nil
	if _, err := m.Compose(Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "gpu", Environment: "prod"}}}, EnvIDs{Schedule: "prod2"}, "", SampleTime(), func(string) string { return "" }); err != nil || strings.Join(collected, ",") != "prod" {
		t.Errorf("collected %v, %v", collected, err)
	}
}

// The wide mail is fixed at 960 px for Outlook's Word engine, lays out with
// tables only, and a row of three keeps its widths in attribute and style.
func TestWideIsOutlookSafe(t *testing.T) {
	msg, err := RenderSources(wideSample, SampleSources(7), "", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	html := string(msg.HTML)
	if !strings.Contains(html, `<!--[if mso]><table role="presentation" width="960" align="center" cellpadding="0" cellspacing="0" border="0"><tr><td width="960"><![endif]-->`) ||
		!strings.Contains(html, "max-width:960px;") || strings.Contains(html, "640") {
		t.Error("the wide mail is not 960 px for Outlook")
	}
	if open, closed := strings.Count(html, "<!--[if"), strings.Count(html, "<![endif]-->"); open != closed || open != 3 {
		t.Errorf("MSO comments: %d open, %d closed", open, closed)
	}
	if n := strings.Count(html, `<td width="32%" valign="top" bgcolor="#ffffff" style="width:32%;background-color:#ffffff;border:1px solid #e3e7ec;">`); n != 3 {
		t.Errorf("%d cells of a third", n)
	}
	for _, div := range regexp.MustCompile(`<div[^>]*>`).FindAllString(html, -1) {
		if regexp.MustCompile(`(?i)width|display|float|position`).MatchString(div) {
			t.Errorf("a div lays out: %s", div)
		}
	}
	for _, td := range regexp.MustCompile(`<td[^>]*width="[0-9]+%"[^>]*>`).FindAllString(html, -1) {
		attr := regexp.MustCompile(`width="([0-9]+)%"`).FindStringSubmatch(td)[1]
		if !strings.Contains(td, "width:"+attr+"%") {
			t.Errorf("a cell's width attribute and style differ: %s", td)
		}
	}
	for _, banned := range []string{"<svg", "<img", "<script", "<style", "display:flex", "display:grid", "position:", "float:"} {
		if strings.Contains(strings.ToLower(html), banned) {
			t.Errorf("the mail holds %q", banned)
		}
	}
}

// An environment's name is text in both parts: escaped in the HTML, on its
// own line in the text part.
func TestAttackEnvironmentNameEscaped(t *testing.T) {
	src := twoEnvs()
	bad := `<b onmouseover="x">Prod</b>"'--><!--[if mso]>` + "‮\n- sahte: satır"
	src.Envs["prod"] = Source{Name: bad, Data: src.Envs["prod"].Data}
	tpl := Template{Title: "a", Period: "7d", Layout: Wide, Sections: []Section{{Kind: "gpu", Width: Third, Environment: "prod"}, {Kind: "gpu", Width: Third}}}
	msg, err := RenderSources(tpl, src, "", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	html := string(msg.HTML)
	if strings.Contains(html, "<b onmouseover") || !strings.Contains(html, "&lt;b onmouseover=") || strings.Count(html, "<!--[if") != strings.Count(html, "<![endif]-->") {
		t.Error("an environment name was not escaped in the HTML")
	}
	if strings.ContainsRune(html+msg.Text, '‮') {
		t.Error("a bidi control survived")
	}
}

// LiteLLM is optional per environment: one with it shows its spend, one
// without says it has none, in the same mail.
func TestLiteLLMPerEnvironment(t *testing.T) {
	without := Sample(7)
	for _, k := range []string{report.Spend, report.GatewayRequests, report.GatewayTokens} {
		delete(without.Window.Current, k)
		delete(without.Window.ByModel, k)
	}
	src := Sources{Default: "prod2", Envs: map[string]Source{"prod2": {Name: "Prod2 (UAT)", Data: without}, "prod": {Name: "Prod", Data: Sample(7)}}}
	tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "litellm-spend", Environment: "prod"}, {Kind: "litellm-spend"}}}
	msg, err := RenderSources(tpl, src, "", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Text, "PROD · LİTELLM HARCAMASI\n"+strings.Repeat("-", 24)+"\n- Toplam: $395,10") ||
		!strings.Contains(msg.Text, "PROD2 (UAT) · LİTELLM HARCAMASI\n"+strings.Repeat("-", 31)+"\n"+noData) {
		t.Errorf("text:\n%s", msg.Text)
	}
}

// Titles name the environments only when more than one shows a block: a
// template naming Prod for a section that shows nothing there (problems with
// MANAGER_SHOW_PROBLEMS off) is a mail of one environment.
func TestEnvironmentPrefixCountsOnlyEnvironmentsWithABlock(t *testing.T) {
	src := twoEnvs()
	prod := src.Envs["prod"]
	prod.Data.Problems = nil
	src.Envs["prod"] = prod
	tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "batch-models"}, {Kind: "problems", Environment: "prod"}}}
	msg, err := RenderSources(tpl, src, "", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.Text, " · EN ÇOK") || strings.Contains(string(msg.HTML), "Prod2 (UAT) · ") || !strings.Contains(msg.Text, "EN ÇOK SATIR TAHMİN EDEN BATCH İŞLERİ\n") {
		t.Errorf("one environment shows a block, yet a title names it:\n%s", msg.Text)
	}
	// Prod's problems shown: two environments, both named
	prod.Data.Problems = []Count{}
	src.Envs["prod"] = prod
	if msg, _ = RenderSources(tpl, src, "", SampleTime()); !strings.Contains(msg.Text, "PROD2 (UAT) · EN ÇOK") || !strings.Contains(msg.Text, "PROD · AÇIK SORUNLAR") {
		t.Errorf("two environments, not named:\n%s", msg.Text)
	}
}
