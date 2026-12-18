package mail

import (
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// titlesOf is each row's block titles: "A" for a full row, "A | B" for a pair, "A | B | C" for three.
func titlesOf(t *testing.T, tpl Template, d Data) []string {
	t.Helper()
	var out []string
	src := Sources{Envs: map[string]Source{"": {Data: d}}}
	for _, r := range layout(blocksOf(tpl, src, d.Window), tpl.Layout == Wide) {
		var names []string
		for _, b := range r {
			if b.Half != (len(r) > 1) || b.Wide != (tpl.Layout == Wide && len(r) == 1) {
				t.Errorf("%q: Half %v in a row of %d", b.Title, b.Half, len(r))
			}
			names = append(names, b.Title)
		}
		out = append(out, strings.Join(names, " | "))
	}
	return out
}

func TestLayoutPairs(t *testing.T) {
	half := func(kind string) Section { return Section{Kind: kind, Width: Half} }
	for name, c := range map[string]struct {
		sections []Section
		want     []string
	}{
		"two halves pair": {[]Section{half("gpu"), half("inventory")}, []string{"GPU | Envanter"}},
		"odd half is full": {[]Section{half("gpu"), half("inventory"), half("llm-latency")},
			[]string{"GPU | Envanter", "Yanıt süreleri"}},
		"half next to full": {[]Section{half("gpu"), {Kind: "inventory"}, half("llm-latency")},
			[]string{"GPU", "Envanter", "Yanıt süreleri"}},
		"full stays full": {[]Section{{Kind: "gpu"}, {Kind: "inventory"}}, []string{"GPU", "Envanter"}},
		"a dropped section does not break a pair": {[]Section{half("gpu"), {Kind: "metric", Metric: "nope", View: "total"}, half("inventory")},
			[]string{"GPU | Envanter"}},
	} {
		got := titlesOf(t, Template{Title: "a", Period: "7d", Sections: c.sections}, Sample(7))
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s: rows %q, want %q", name, got, c.want)
		}
	}
}

// A day chart of more than seven days is drawn across the mail; its day table may be half.
func TestLayoutLongChartIsFull(t *testing.T) {
	sections := []Section{{Kind: "batch-daily", Width: Half}, {Kind: "gpu", Width: Half}}
	for period, want := range map[string]string{"7d": "Günlük tahmin edilen satır | GPU", "14d": "Günlük tahmin edilen satır\nGPU", "30d": "Günlük tahmin edilen satır\nGPU"} {
		got := titlesOf(t, Template{Title: "a", Period: period, Sections: sections}, Sample(Periods[period]))
		if strings.Join(got, "\n") != want {
			t.Errorf("%s: rows %q", period, got)
		}
	}
	table := []Section{{Kind: "batch-daily", View: "table", Width: Half}, {Kind: "gpu", Width: Half}}
	if got := titlesOf(t, Template{Title: "a", Period: "30d", Sections: table}, Sample(30)); len(got) != 1 {
		t.Errorf("30 days as a table: rows %q", got)
	}
}

func TestLayoutMergesTotals(t *testing.T) {
	total := func(metric string) Section { return Section{Kind: "metric", Metric: metric, View: "total"} }
	for name, c := range map[string]struct {
		sections []Section
		want     []string
	}{
		"sums":           {[]Section{total("requests"), total("spend")}, []string{"Dönem toplamları"}},
		"means":          {[]Section{total("gpuUtilization"), total("gpuAllocation")}, []string{"Dönem ortalamaları"}},
		"both":           {[]Section{total("rows"), total("gpuUtilization")}, []string{"Dönem toplamları ve ortalamaları"}},
		"one stays":      {[]Section{total("rows"), {Kind: "gpu"}, total("spend")}, []string{"Tahmin edilen satır · dönem toplamı", "GPU", "LiteLLM harcaması · dönem toplamı"}},
		"runs split":     {[]Section{total("rows"), total("spend"), {Kind: "gpu"}, total("requests"), total("tokens")}, []string{"Dönem toplamları", "GPU", "Dönem toplamları"}},
		"merged is full": {[]Section{{Kind: "gpu", Width: Half}, {Kind: "metric", Metric: "rows", View: "total", Width: Half}, {Kind: "metric", Metric: "spend", View: "total", Width: Half}}, []string{"GPU", "Dönem toplamları"}},
		"a lone half total pairs": {[]Section{{Kind: "metric", Metric: "rows", View: "total", Width: Half}, {Kind: "gpu", Width: Half}},
			[]string{"Tahmin edilen satır · dönem toplamı | GPU"}},
	} {
		got := titlesOf(t, Template{Title: "a", Period: "7d", Sections: c.sections}, Sample(7))
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s: rows %q, want %q", name, got, c.want)
		}
	}
	// the merged block has every tile, four a row at most; an empty total is not merged
	empty := Sample(7)
	delete(empty.Window.Current, "spend")
	msg, err := Render(Template{Title: "a", Period: "7d", Sections: []Section{total("requests"), total("tokens"), total("rows"), total("gatewayRequests"), total("gpuUtilization"), total("spend")}}, empty, "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DÖNEM TOPLAMLARI VE ORTALAMALARI\n", "- LLM isteği: 283 bin", "- GPU kullanımı ort.: %61", "LİTELLM HARCAMASI · DÖNEM TOPLAMI\n" + strings.Repeat("-", 33) + "\n" + noData} {
		if !strings.Contains(msg.Text, want) {
			t.Errorf("no %q in:\n%s", want, msg.Text)
		}
	}
	if n := strings.Count(string(msg.HTML), `bgcolor="#f7f9fb" style="width:32%;`); n != 3 {
		t.Errorf("5 tiles: %d of 32 %% (a row of 3), want 3 and a row of 2", n)
	}
}

func TestTileRows(t *testing.T) {
	for n, want := range map[int]string{0: "", 1: "1", 3: "3", 4: "4", 5: "3 2", 6: "3 3", 7: "4 3", 8: "4 4", 9: "3 3 3", 20: "4 4 4 4 4"} {
		var sizes []string
		for _, r := range tileRows(make([]tile, n), false) {
			sizes = append(sizes, strings.Repeat("x", len(r)))
		}
		got := strings.Join(sizes, " ")
		got = regexp.MustCompile(`x+`).ReplaceAllStringFunc(got, func(s string) string { return string(rune('0' + len(s))) })
		if got != want {
			t.Errorf("%d tiles: rows %q, want %q", n, got, want)
		}
	}
}

// A pair is a two-cell table with widths Outlook keeps; no layout by div;
// the MSO comments open and close; the text part reads left then right.
func TestHalfIsOutlookSafe(t *testing.T) {
	var sections []Section
	for _, kind := range Kinds {
		s := Section{Kind: kind, Width: Half, Metric: map[string]string{"metric": "requests"}[kind]}
		if kind == "metric" {
			s.View = "daily"
		}
		if checkWidth(s, "") == nil {
			sections = append(sections, s)
		}
	}
	tpl := Template{Title: "Yarım", Period: "7d", Sections: sections}
	if err := CheckTemplate(tpl); err != nil {
		t.Fatal(err)
	}
	msg, err := Render(tpl, Sample(7), "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	html := string(msg.HTML)
	cards := strings.Count(html, `border:1px solid #e3e7ec`)
	halves := strings.Count(html, `<td width="49%" valign="top" bgcolor="#ffffff" style="width:49%;background-color:#ffffff;border:1px solid #e3e7ec;">`)
	if cards != len(sections) || halves != len(sections)-len(sections)%2 {
		t.Errorf("%d sections: %d cards, %d of them half", len(sections), cards, halves)
	}
	for _, div := range regexp.MustCompile(`<div[^>]*>`).FindAllString(html, -1) {
		if regexp.MustCompile(`(?i)width|display|float|position|max-width`).MatchString(div) {
			t.Errorf("a div lays out: %s", div)
		}
	}
	if open, closed := strings.Count(html, "<!--[if"), strings.Count(html, "<![endif]-->"); open != closed || open != 3 {
		t.Errorf("MSO comments: %d open, %d closed", open, closed)
	}
	for _, td := range regexp.MustCompile(`<td[^>]*width="[0-9]+%"[^>]*>`).FindAllString(html, -1) {
		attr := regexp.MustCompile(`width="([0-9]+)%"`).FindStringSubmatch(td)[1]
		if !strings.Contains(td, "width:"+attr+"%") {
			t.Errorf("a cell's width attribute and style differ: %s", td)
		}
	}
	// reading order: the sections' order, a pair left then right
	last := -1
	for _, s := range sections {
		b, _ := build(s, "7d", topicsOf(sections), Sample(7))
		at := strings.Index(msg.Text, "\n"+strings.ToUpperSpecial(unicode.TurkishCase, b.Title)+"\n")
		if at <= last {
			t.Errorf("%s is out of order in the text part", b.Title)
		}
		last = at
	}
}
