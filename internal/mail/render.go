package mail

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"monitor/internal/report"
)

// palette is one kind of figure's colours: the accent (bars, peaks, rules)
// and a light tint of it (the other bars, the rest of a ratio bar).
type palette struct{ Accent, Tint string }

var (
	llmColors     = palette{"#3d68a6", "#c3d2e8"}
	batchColors   = palette{"#3c8a5e", "#c0ddcc"}
	spendColors   = palette{"#a2852c", "#e6d9b0"}
	gpuColors     = palette{"#5b6472", "#d3d8de"}
	problemColors = palette{"#a5473d", "#eccbc6"}
	plainColors   = palette{"#1f2933", "#d5dbe1"}
)

// chartHeight is the day charts' height in pixels; the tallest bar is
// barMax high, so the figure above it fits.
const (
	chartHeight = 128
	barMax      = 104
)

// The blocks a section renders to. The HTML template and the plain-text
// writer read the same blocks, so both parts of a mail say the same.
type block struct {
	Title  string
	Color  palette
	Tiles  []tile  // figures side by side
	Cards  []card  // highlights: a big figure and one short line
	Chart  *chart  // a vertical bar per day
	Ratios []ratio // two-colour share bars
	Bars   []bar   // top N as horizontal bars
	Table  *table
	Notes  []string
	Empty  string // shown (and nothing else) when there is no data
}

type tile struct {
	Label, Value, Unit, Note string
	Change                   *change
	Color                    palette
}

// change is a badge: "▲ %11" on green, "▼ %5" on red, "aynı" on grey.
type change struct{ Text, Tone string }

type card struct {
	Value, Text string
	Color       palette
}

type chart struct {
	Columns []column
	Side    []stat // total, average, peak day beside the chart
}

type stat struct{ Label, Value string }

// column is one day of a chart.
type column struct {
	Label  string
	Value  string // shown above the peak only
	Height int    // bar, px
	Spacer int    // chartHeight - Height
	Peak   bool
}

// ratio is a share as a bar: Pct filled in the accent, the rest in the tint.
type ratio struct {
	Label, Value, Note string
	Pct                int
	Color              palette
}

// bar is one row of a top-N chart: Pct of the track is filled.
type bar struct {
	Name, Sub, Value, Extra string
	Pct                     int
}

type table struct {
	Head []string
	Rows [][]string
}

// view is the whole mail as the template reads it.
type view struct {
	Subject, Title, Dates, PeriodText, Generated string
	Blocks                                       []block
}

// Message is a rendered mail.
type Message struct {
	Subject string
	HTML    []byte
	Text    string
}

//go:embed mail.html.tmpl
var pageSource string

// Badge colours by tone: background and text.
var badges = map[string][2]string{"up": {"#e2f0e7", "#2d6a46"}, "down": {"#f6e1de", "#953c33"}, "flat": {"#eceff2", "#5b6472"}}

// msoOpen and msoClose fix the page's width in Outlook for Windows (Word
// engine), which ignores max-width; html/template drops comments, so they
// are added as fixed HTML here and nowhere else.
var page = template.Must(template.New("mail").Funcs(template.FuncMap{
	"msoHead": func() template.HTML {
		return `<!--[if gte mso 9]><xml><o:OfficeDocumentSettings><o:AllowPNG/><o:PixelsPerInch>96</o:PixelsPerInch></o:OfficeDocumentSettings></xml><![endif]-->`
	},
	"msoOpen": func() template.HTML {
		return `<!--[if mso]><table role="presentation" width="640" align="center" cellpadding="0" cellspacing="0" border="0"><tr><td width="640"><![endif]-->`
	},
	"msoClose": func() template.HTML { return `<!--[if mso]></td></tr></table><![endif]-->` },
	// tiles: up to four in one row; five or six in rows of three
	"rows": func(tiles []tile) [][]tile {
		size := len(tiles)
		if size > 4 {
			size = 3
		}
		return slices.Collect(slices.Chunk(tiles, max(size, 1)))
	},
	"pairs": func(cards []card) [][]card { return slices.Collect(slices.Chunk(cards, 2)) },
	"rest":  func(pct int) int { return 100 - pct },
	"width": func(n int) int { return 100 / max(n, 1) },
	// a tile's width when n share a row with a 2 % gap between two
	"spaced":  func(n int) int { return (100 - 2*(max(n, 1)-1)) / max(n, 1) },
	"big":     func(n int) int { return map[bool]int{true: 22, false: 28}[n >= 4] },
	"badgeBG": func(tone string) string { return badges[tone][0] },
	"badgeFG": func(tone string) string { return badges[tone][1] },
	"stripe":  func(i int) string { return map[bool]string{true: "#f7f9fb", false: "#ffffff"}[i%2 == 1] },
	// the space between two day bars: wide for a week, thin for a month
	"gap": func(n int) int { return map[bool]int{true: 8, false: max(1, 40/max(n, 1))}[n <= 7] },
}).Parse(pageSource))

// periodWords are how a period is named in sentences.
var periodWords = map[string]struct{ prose, against, label string }{
	"1d":  {"Dün", "önceki güne göre", "dün"},
	"7d":  {"Son 7 günde", "önceki 7 güne göre", "son 7 gün"},
	"14d": {"Son 14 günde", "önceki 14 güne göre", "son 14 gün"},
	"30d": {"Son 30 günde", "önceki 30 güne göre", "son 30 gün"},
}

// Subject is a schedule's subject, or "<title> · <dates>".
func Subject(t Template, w report.Window, custom string) string {
	if custom != "" {
		return custom
	}
	return t.Title + " · " + span(day(w.From), day(w.To))
}

// Render builds the mail of template t from d; generated is when, in the report's zone.
func Render(t Template, d Data, subject string, generated time.Time) (Message, error) {
	v := view{Subject: subject, Title: t.Title, Dates: span(day(d.Window.From), day(d.Window.To)),
		PeriodText: periodWords[t.Period].label, Generated: stamp(generated)}
	topics := topicsOf(t.Sections)
	for _, s := range t.Sections {
		if b, ok := build(s, t.Period, topics, d); ok {
			v.Blocks = append(v.Blocks, b)
		}
	}
	var out bytes.Buffer
	if err := page.Execute(&out, v); err != nil {
		return Message{}, err
	}
	return Message{Subject: subject, HTML: out.Bytes(), Text: plain(v)}, nil
}

// topics are which figures a template is about, in the order its sections
// name them; the summary and highlights show only those (all when it names none).
type topics []string

func (t topics) has(topic string) bool { return slices.Contains(t, topic) }

func topicsOf(sections []Section) topics {
	var out topics
	for _, s := range sections {
		topic := ""
		switch {
		case strings.HasPrefix(s.Kind, "batch-"):
			topic = "batch"
		case strings.HasPrefix(s.Kind, "llm-"):
			topic = "llm"
		case s.Kind == "litellm-spend":
			topic = "spend"
		case s.Kind == "gpu":
			topic = "gpu"
		case s.Kind == "metric":
			topic = metricInfos[s.Metric].topic // "" for an unknown metric
		}
		if topic != "" && !out.has(topic) {
			out = append(out, topic)
		}
	}
	if len(out) == 0 {
		out = topics{"batch", "llm", "spend", "gpu"}
	}
	return out
}

func limitOf(s Section) int {
	if s.Limit > 0 {
		return s.Limit
	}
	return DefaultLimit
}

const noData = "Bu dönem için veri yok."

func build(s Section, period string, topics topics, d Data) (block, bool) {
	w := d.Window
	against := periodWords[period].against
	switch s.Kind {
	case "summary":
		b := block{Title: "Dönem özeti", Color: plainColors}
		type metric struct {
			key, topic, label string
			color             palette
		}
		for _, m := range []metric{
			{report.Rows, "batch", "Tahmin edilen satır", batchColors},
			{report.Requests, "llm", "LLM isteği", llmColors},
			{report.Tokens, "llm", "İşlenen token", llmColors},
			{report.Spend, "spend", "LiteLLM harcaması", spendColors},
			{report.GatewayRequests, "spend", "LiteLLM isteği", spendColors},
			{report.GPUUtilization, "gpu", "GPU kullanımı ort.", gpuColors},
			{report.GPUAllocation, "gpu", "Ayrılan GPU ort.", gpuColors},
		} {
			value, ok := w.Current[m.key]
			if !topics.has(m.topic) || !ok {
				continue
			}
			b.Tiles = append(b.Tiles, figureTile(m.label, m.key, value, w.Previous, against, m.color))
			if m.key == report.Rows && len(w.Days) > 1 {
				t := figureTile("Günde ortalama satır", m.key, value/float64(len(w.Days)), nil, "", m.color)
				t.Note = fmt.Sprintf("%d günün ortalaması", len(w.Days))
				b.Tiles = append(b.Tiles, t)
				if h := d.Batch; h.Runs > 0 {
					b.Tiles = append(b.Tiles, tile{Label: "Başarılı çalışma", Value: percent(float64(h.Succeeded) / float64(h.Runs) * 100),
						Note: fmt.Sprintf("%s çalışmanın %s tanesi", group(int64(h.Runs)), group(int64(h.Succeeded))), Color: m.color})
				}
			}
		}
		if len(b.Tiles) == 0 {
			b.Empty = noData
		}
		return b, true
	case "highlights":
		b := block{Title: "Öne çıkanlar", Color: plainColors, Cards: highlights(d, period, topics)}
		if len(b.Cards) == 0 {
			b.Empty = noData
		}
		return b, true
	case "batch-daily":
		b := daily("Günlük tahmin edilen satır", batchColors, w, report.Rows, words, "")
		if s.View == "table" {
			b = dayTable(b, w, []string{report.Rows})
		}
		return b, true
	case "llm-daily":
		b := daily("Günlük LLM isteği", llmColors, w, report.Requests, words, report.Tokens)
		if s.View == "table" {
			b = dayTable(b, w, []string{report.Requests, report.Tokens})
		}
		return b, true
	case "metric":
		return metricBlock(s, period, d)
	case "batch-models":
		b := block{Title: "En çok satır tahmin eden batch işleri", Color: batchColors}
		rows := w.ByModel[report.Rows]
		total := w.Current[report.Rows]
		t := &table{Head: []string{"İş", "Tahmin edilen satır", "Pay"}}
		for _, n := range rows[:min(len(rows), limitOf(s))] {
			b.Bars = append(b.Bars, bar{Name: n.Name, Value: words(n.Value), Extra: share(n.Value, total), Pct: pct(n.Value, rows[0].Value)})
			t.Rows = append(t.Rows, []string{n.Name, words(n.Value), shareCell(n.Value, total)})
		}
		if len(b.Bars) == 0 {
			b.Empty = noData
		} else if len(rows) > len(b.Bars) {
			b.Notes = []string{fmt.Sprintf("Toplam %d iş; ilk %d gösteriliyor. Değerler tahmin edilen satır sayısıdır.", len(rows), len(b.Bars))}
		}
		asTable(&b, s.View == "table", t)
		return b, true
	case "batch-health":
		b := block{Title: "Zamanlanmış işlerin durumu", Color: batchColors}
		h := d.Batch
		if h.Jobs == 0 {
			b.Empty = "İzlenen zamanlanmış iş yok."
			return b, true
		}
		b.Tiles = []tile{{Label: "Zamanlanmış iş", Value: group(int64(h.Jobs)), Color: batchColors},
			{Label: "Dönemdeki çalışma", Value: group(int64(h.Runs)), Color: batchColors}}
		if !problemsOff(d) {
			b.Tiles = append(b.Tiles, tile{Label: "Son çalışması başarısız", Value: group(int64(len(h.Failed))), Color: problemColors})
		}
		if h.Suspended > 0 {
			b.Tiles[0].Note = fmt.Sprintf("%d tanesi durdurulmuş", h.Suspended)
		}
		if h.Runs > 0 {
			r := ratio{Label: "Başarılı çalışma", Value: percent(float64(h.Succeeded) / float64(h.Runs) * 100),
				Note: fmt.Sprintf("%s başarılı, %s başarısız", group(int64(h.Succeeded)), group(int64(h.Runs-h.Succeeded))),
				Pct:  pct(float64(h.Succeeded), float64(h.Runs)), Color: palette{batchColors.Accent, problemColors.Tint}}
			if problemsOff(d) { // as the manager view: "M / N başarılı", no failure count
				r.Note, r.Color = fmt.Sprintf("%s / %s başarılı", group(int64(h.Succeeded)), group(int64(h.Runs))), palette{batchColors.Accent, neutralTint}
			}
			b.Ratios = []ratio{r}
		}
		if len(h.Failed) > 0 && !problemsOff(d) {
			t := &table{Head: []string{"Son çalışması başarısız olan iş"}}
			for _, name := range h.Failed[:min(len(h.Failed), limitOf(s))] {
				t.Rows = append(t.Rows, []string{name})
			}
			b.Table = t
			if len(h.Failed) > len(t.Rows) {
				b.Notes = []string{fmt.Sprintf("Toplam %d iş; ilk %d gösteriliyor.", len(h.Failed), len(t.Rows))}
			}
		}
		return b, true
	case "llm-models":
		b := block{Title: "En çok kullanılan dil modelleri", Color: llmColors}
		requests := w.ByModel[report.Requests]
		tokens := map[string]float64{}
		for _, n := range w.ByModel[report.Tokens] {
			tokens[n.Name] = n.Value
		}
		t := &table{Head: []string{"Model", "İstek", "Token"}}
		for _, n := range requests[:min(len(requests), limitOf(s))] {
			name, sub := modelName(n.Name)
			extra, tokenCell := "", "—"
			if tok, ok := tokens[n.Name]; ok {
				extra, tokenCell = words(tok)+" token", words(tok)
			}
			b.Bars = append(b.Bars, bar{Name: name, Sub: sub, Value: words(n.Value) + " istek", Extra: extra, Pct: pct(n.Value, requests[0].Value)})
			t.Rows = append(t.Rows, []string{withSub(name, sub), words(n.Value), tokenCell})
		}
		if len(b.Bars) == 0 {
			b.Empty = noData
		}
		asTable(&b, s.View == "table", t)
		return b, true
	case "llm-latency":
		b := block{Title: "Yanıt süreleri", Color: llmColors}
		if len(d.Latency) == 0 {
			b.Empty = "Ölçüm yok."
			return b, true
		}
		t := &table{Head: []string{"Model", "Yanıt (p95)", "İlk token (p95)"}}
		for _, l := range d.Latency[:min(len(d.Latency), limitOf(s))] {
			t.Rows = append(t.Rows, []string{l.Model, optional(l.HasP95, l.P95), optional(l.HasFirst, l.FirstToken)})
		}
		b.Table = t
		b.Notes = []string{"Son bir saatin değerleri, e-posta hazırlanırken ölçüldü: isteklerin %95'i bu süreden kısa sürdü."}
		return b, true
	case "litellm-spend":
		total, ok := w.Current[report.Spend]
		if !ok {
			return block{Title: "LiteLLM harcaması", Color: spendColors, Empty: noData}, true
		}
		b := daily("LiteLLM harcaması", spendColors, w, report.Spend, money, "")
		if b.Chart != nil {
			if c := compare(report.Spend, total, w.Previous); c != nil {
				b.Chart.Side[0].Value += " (" + c.Text + ")"
			}
			if r := w.Current[report.GatewayRequests]; r > 0 {
				b.Chart.Side = append(b.Chart.Side, stat{"1.000 istek başına", money(total / r * 1000)})
			}
		}
		spend := w.ByModel[report.Spend]
		requests := map[string]float64{}
		for _, n := range w.ByModel[report.GatewayRequests] {
			requests[n.Name] = n.Value
		}
		if len(spend) > 0 && total > 0 {
			b.Ratios = []ratio{{Label: "En büyük pay: " + spend[0].Name, Value: percent(spend[0].Value / total * 100), Note: money(spend[0].Value) + " / " + money(total),
				Pct: pct(spend[0].Value, total), Color: spendColors}}
		}
		t := &table{Head: []string{"Model", "Harcama", "Pay", "İstek", "1.000 istek başına"}}
		for _, n := range spend[:min(len(spend), limitOf(s))] {
			extra := share(n.Value, total)
			row := []string{n.Name, money(n.Value), shareCell(n.Value, total), "—", "—"}
			if r := requests[n.Name]; r > 0 {
				extra = fmt.Sprintf("%s istek · 1K: %s", words(r), money(n.Value/r*1000))
				row[3], row[4] = words(r), money(n.Value/r*1000)
			}
			b.Bars = append(b.Bars, bar{Name: n.Name, Value: money(n.Value), Extra: extra, Pct: pct(n.Value, spend[0].Value)})
			t.Rows = append(t.Rows, row)
		}
		asTable(&b, s.View == "table", t)
		return b, true
	case "gpu":
		b := block{Title: "GPU", Color: gpuColors}
		for _, m := range []struct{ key, label string }{{report.GPUUtilization, "Kullanım ortalaması"}, {report.GPUAllocation, "Ayrılan pay ortalaması"}} {
			if value, ok := w.Current[m.key]; ok {
				r := ratio{Label: m.label, Value: figure(m.key, value), Pct: min(100, max(0, int(math.Round(value)))), Color: gpuColors}
				if c := compare(m.key, value, w.Previous); c != nil {
					r.Note = against + " " + c.Text
				}
				b.Ratios = append(b.Ratios, r)
			}
		}
		for _, p := range d.Profiles {
			b.Ratios = append(b.Ratios, ratio{Label: p.Name + " (şu an)", Value: number(p.Requested) + " / " + number(p.Capacity),
				Note: "ayrılan / kapasite", Pct: pct(p.Requested, p.Capacity), Color: palette{gpuColors.Accent, "#e6e9ed"}})
		}
		if len(b.Ratios) == 0 {
			b.Empty = noData
		}
		return b, true
	case "inventory":
		b := block{Title: "Envanter", Color: plainColors}
		for _, c := range d.Inventory {
			r := ratio{Label: c.Label, Value: fmt.Sprintf("%d / %d sağlıklı", c.Healthy, c.Total), Pct: pct(float64(c.Healthy), float64(c.Total)),
				Color: palette{batchColors.Accent, problemColors.Tint}}
			if problemsOff(d) { // as the manager view: how many run, the rest is "other", not "unhealthy"
				r.Value = fmt.Sprintf("%d / %d çalışıyor", c.Healthy, c.Total)
			}
			if c.Total == 0 || problemsOff(d) {
				r.Color = palette{batchColors.Accent, neutralTint}
			}
			b.Ratios = append(b.Ratios, r)
		}
		if len(b.Ratios) == 0 {
			b.Empty = "İzlenen model ya da iş yok."
		}
		return b, true
	case "problems":
		if d.Problems == nil {
			return block{}, false // MANAGER_SHOW_PROBLEMS=off
		}
		b := block{Title: "Açık sorunlar", Color: problemColors}
		for _, c := range d.Problems {
			b.Tiles = append(b.Tiles, tile{Label: c.Label, Value: group(int64(c.Total)), Color: problemColors})
		}
		if len(b.Tiles) == 0 {
			b.Empty = "Açık sorun yok."
		}
		return b, true
	}
	return block{}, false
}

// neutralTint is the rest of a bar that names no problem.
const neutralTint = "#e6e9ed"

// problemsOff: MANAGER_SHOW_PROBLEMS=off (Collect leaves Problems nil). The
// mail then counts no failure or unhealthy item beyond what the manager view
// shows with the setting off.
func problemsOff(d Data) bool { return d.Problems == nil }

// figureTile is a metric's tile: its figure (a count as number and unit),
// and the change against the previous period as a badge.
func figureTile(label, metric string, v float64, previous report.Totals, against string, color palette) tile {
	t := tile{Label: label, Value: figure(metric, v), Color: color, Change: compare(metric, v, previous)}
	if t.Change != nil {
		t.Note = against
	}
	if value, unit, found := strings.Cut(t.Value, " "); found {
		t.Value, t.Unit = value, unit
	}
	return t
}

// figure writes a metric's value.
func figure(metric string, v float64) string {
	switch metric {
	case report.Spend:
		return money(v)
	case report.GPUUtilization, report.GPUAllocation:
		return "%" + group(int64(math.Round(v)))
	}
	return words(v)
}

// compare is the change against the previous period, nil when it has none.
// Averages move in percentage points.
func compare(metric string, v float64, previous report.Totals) *change {
	before, ok := previous[metric]
	if !ok {
		return nil
	}
	if metric == report.GPUUtilization || metric == report.GPUAllocation {
		return badge(v-before, number(math.Abs(v-before))+" puan")
	}
	if before <= 0 {
		return nil
	}
	c := (v - before) / before * 100
	return badge(c, percent(math.Abs(c)))
}

func badge(delta float64, size string) *change {
	switch {
	case math.Abs(delta) < 0.5:
		return &change{"aynı", "flat"}
	case delta > 0:
		return &change{"▲ " + size, "up"}
	}
	return &change{"▼ " + size, "down"}
}

func pct(v, of float64) int {
	if of <= 0 || v <= 0 {
		return 0
	}
	return min(100, max(1, int(math.Round(v/of*100))))
}

func share(v, total float64) string {
	if total <= 0 {
		return ""
	}
	return percent(v/total*100) + " pay"
}

func optional(has bool, v float64) string {
	if !has {
		return "—"
	}
	return seconds(v)
}

// modelName splits a vLLM key "namespace/workload/model" into the model and its namespace.
func modelName(key string) (name, sub string) {
	parts := strings.SplitN(key, "/", 3)
	if len(parts) < 3 || parts[2] == "" {
		return key, ""
	}
	return parts[2], parts[0]
}

// daily is a bar per day of metric, the peak in the accent and the others in
// the tint, with the total, the daily average and the peak day beside it; a
// second metric (tokens) as a note.
func daily(title string, color palette, w report.Window, metric string, format func(float64) string, second string) block {
	b := block{Title: title, Color: color}
	peak, total, days := 0.0, 0.0, 0
	peakAt := -1
	for i, d := range w.Days {
		v, ok := d.Totals[metric]
		if ok {
			days++
			total += v
		}
		if v > peak {
			peak, peakAt = v, i
		}
	}
	if peak == 0 {
		b.Empty = noData
		return b
	}
	c := &chart{}
	for i, d := range w.Days {
		v := d.Totals[metric]
		h := 0
		if v > 0 {
			h = max(2, int(math.Round(v/peak*barMax)))
		}
		col := column{Height: h, Spacer: chartHeight - h, Peak: i == peakAt, Label: dayTick(day(d.Date), len(w.Days), i)}
		if col.Peak {
			col.Value = format(v)
		}
		c.Columns = append(c.Columns, col)
	}
	c.Side = []stat{{"Toplam", format(total)}, {"Günlük ortalama", format(total / float64(max(days, 1)))}, {"En yoğun gün", dayLabel(day(w.Days[peakAt].Date))}}
	b.Chart = c
	if second != "" {
		sum := 0.0
		for _, d := range w.Days {
			sum += d.Totals[second]
		}
		if sum > 0 {
			b.Notes = append(b.Notes, fmt.Sprintf("İşlenen token: toplam %s, günlük ortalama %s.", words(sum), words(sum/float64(max(days, 1)))))
		}
	}
	return b
}

// dayTick labels a column: a week shows weekdays, longer periods the day of the month (every few days).
func dayTick(t time.Time, n, i int) string {
	switch {
	case n <= 7:
		return shortDay[t.Weekday()]
	case n <= 14 || i%3 == 0 || i == n-1:
		return fmt.Sprint(t.Day())
	}
	return ""
}

// highlights are the web's "Öne Çıkanlar" for the template's topics, as at
// most four cards (a big figure and one short line): with more than one
// topic, at most two of each, in the template's order.
func highlights(d Data, period string, topics topics) []card {
	w := d.Window
	cur, prev := w.Current, w.Previous
	against := periodWords[period].against
	byTopic := map[string][]card{}
	topic := ""
	add := func(value, text string, color palette) {
		byTopic[topic] = append(byTopic[topic], card{value, text, color})
	}
	busiest := func(metric string) (report.Day, int) {
		peak, days := report.Day{}, 0
		for _, day := range w.Days {
			if v, ok := day.Totals[metric]; ok {
				days++
				if v > peak.Totals[metric] {
					peak = day
				}
			}
		}
		return peak, days
	}
	topic = "batch"
	if topics.has("batch") && cur[report.Rows] > 0 {
		if rows := w.ByModel[report.Rows]; len(rows) > 5 {
			top := 0.0
			for _, r := range rows[:5] {
				top += r.Value
			}
			add(percent(top/cur[report.Rows]*100), "ilk 5 işin satır payı; en çok "+rows[0].Name, batchColors)
		}
		if peak, _ := busiest(report.Rows); len(w.Days) > 1 && peak.Date != "" {
			add(words(peak.Totals[report.Rows]), "satırla en yoğun gün: "+dayLabel(day(peak.Date)), batchColors)
		}
		if p := prev[report.Rows]; p > 0 {
			c := badge((cur[report.Rows]-p)/p*100, percent(math.Abs((cur[report.Rows]-p)/p*100)))
			add(c.Text, "tahmin edilen satır, "+against, batchColors)
		}
	}
	topic = "llm"
	if topics.has("llm") && cur[report.Requests] > 0 {
		peak, days := busiest(report.Requests)
		add(words(cur[report.Requests]/float64(max(days, 1))), "günde ortalama LLM isteği", llmColors)
		if len(w.Days) > 1 && peak.Date != "" {
			add(words(peak.Totals[report.Requests]), "istekle en yoğun gün: "+dayLabel(day(peak.Date)), llmColors)
		}
		if p := prev[report.Tokens]; p > 0 && cur[report.Tokens] > 0 {
			c := (cur[report.Tokens] - p) / p * 100
			add(badge(c, percent(math.Abs(c))).Text, "işlenen token, "+against, llmColors)
		}
	}
	topic = "spend"
	if topics.has("spend") && cur[report.Spend] > 0 {
		if top := w.ByModel[report.Spend]; len(top) > 0 {
			add(percent(top[0].Value/cur[report.Spend]*100), "harcamada en büyük pay: "+top[0].Name, spendColors)
		}
		if r := cur[report.GatewayRequests]; r > 0 {
			add(money(cur[report.Spend]/r*1000), "1.000 istek başına ortalama maliyet", spendColors)
		}
	}
	topic = "gpu"
	if topics.has("gpu") {
		if u, ok := cur[report.GPUUtilization]; ok {
			text := "ortalama GPU kullanımı"
			if a, ok := cur[report.GPUAllocation]; ok {
				text += "; ayrılan pay %" + group(int64(math.Round(a)))
			}
			add("%"+group(int64(math.Round(u))), text, gpuColors)
		}
	}
	topic = "fleet"
	models, jobs := 0, 0
	for _, c := range d.Inventory {
		if c.Label == jobsLabel {
			jobs = c.Total
		} else {
			models += c.Healthy
		}
	}
	if models > 0 && (topics.has("llm") || topics.has("batch")) {
		text := "model hizmette"
		if jobs > 0 {
			text = fmt.Sprintf("model hizmette, %s batch işi zamanlanmış", group(int64(jobs)))
		}
		add(group(int64(models)), text, plainColors)
	}
	each := 4
	if len(topics) > 1 {
		each = 2
	}
	var out []card
	for _, t := range append(slices.Clone(topics), "fleet") {
		cards := byTopic[t]
		out = append(out, cards[:min(len(cards), each)]...)
	}
	return out[:min(len(out), 4)]
}

// plain is the text/plain part: the same blocks as lines.
func plain(v view) string {
	var b strings.Builder
	fmt.Fprintf(&b, "MLOps Monitoring · %s\n%s (%s)\n", v.Title, v.Dates, v.PeriodText)
	item := func(format string, args ...any) { fmt.Fprintf(&b, "- "+format+"\n", args...) }
	for _, blk := range v.Blocks {
		fmt.Fprintf(&b, "\n%s\n%s\n", strings.ToUpperSpecial(unicode.TurkishCase, blk.Title), strings.Repeat("-", len([]rune(blk.Title))))
		if blk.Empty != "" {
			fmt.Fprintf(&b, "%s\n", blk.Empty)
			continue
		}
		for _, t := range blk.Tiles {
			line := strings.TrimSpace(t.Value + " " + t.Unit)
			if t.Change != nil {
				line += " (" + t.Note + " " + t.Change.Text + ")"
			} else if t.Note != "" {
				line += " (" + t.Note + ")"
			}
			item("%s: %s", t.Label, line)
		}
		for _, c := range blk.Cards {
			item("%s: %s", c.Value, c.Text)
		}
		if blk.Chart != nil {
			for _, s := range blk.Chart.Side {
				item("%s: %s", s.Label, s.Value)
			}
		}
		for _, r := range blk.Ratios {
			if r.Note != "" {
				item("%s: %s (%s)", r.Label, r.Value, r.Note)
			} else {
				item("%s: %s", r.Label, r.Value)
			}
		}
		for _, bar := range blk.Bars {
			name := bar.Name
			if bar.Sub != "" {
				name += " (" + bar.Sub + ")"
			}
			if bar.Extra != "" {
				item("%s: %s · %s", name, bar.Value, bar.Extra)
			} else {
				item("%s: %s", name, bar.Value)
			}
		}
		if blk.Table != nil {
			for _, row := range blk.Table.Rows {
				cells := slices.Clone(row)
				for i := 1; i < len(cells) && i < len(blk.Table.Head); i++ {
					cells[i] = blk.Table.Head[i] + " " + cells[i]
				}
				item("%s", strings.Join(cells, " · "))
			}
		}
		for _, n := range blk.Notes {
			fmt.Fprintf(&b, "%s\n", n)
		}
	}
	fmt.Fprintf(&b, "\n%s tarihinde hazırlandı. Bu e-posta MLOps Monitoring tarafından otomatik gönderilmiştir; yanıtlamayın.\n", v.Generated)
	return b.String()
}
