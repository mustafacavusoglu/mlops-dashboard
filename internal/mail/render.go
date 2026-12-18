package mail

import (
	"bytes"
	"cmp"
	_ "embed"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"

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
// barMax high, so the figure above it fits (two short lines in half the mail).
const (
	chartHeight = 108
	barMax      = 84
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
	Half   bool   // drawn narrow, beside another block (layout.go)
	Wide   bool   // drawn across the wide mail

	want  int    // the blocks its section's width puts in a row: 0 or 1 across, 2 half, 3 third
	total string // a metric block of the total view: sumTotal or meanTotal
	env   string // the id of the environment whose data it shows
	mixed bool   // merged totals of more than one environment: each tile's env names it
}

type tile struct {
	Label, Value, Unit, Note string
	Change                   *change
	Color                    palette
	env                      string // set in merged totals (layout.go)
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

// track is a horizontal share bar as the template draws it.
type track struct {
	Pct, Height int
	Color       string
}

// view is the whole mail as the template reads it.
type view struct {
	Subject, Title, Dates, PeriodText, Generated string
	Width                                        int // px: 640, or 960 wide
	Rows                                         []row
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
	"msoOpen": func(width int) template.HTML {
		return template.HTML(fmt.Sprintf(`<!--[if mso]><table role="presentation" width="%d" align="center" cellpadding="0" cellspacing="0" border="0"><tr><td width="%d"><![endif]-->`, width, width))
	},
	"msoClose": func() template.HTML { return `<!--[if mso]></td></tr></table><![endif]-->` },
	"rows":     tileRows,
	"cardRows": cardRows,
	// a row's cell: the whole width, or 49 % (32 % for three) each beside 2 % gaps
	"cell": func(n int) int { return map[int]int{1: 100, 2: 49, 3: 32}[max(n, 1)] },
	"rest": func(pct int) int { return 100 - pct },
	// a share bar: pct of the track filled in color, height px high
	"track": func(pct, height int, color string) track { return track{pct, height, color} },
	"width": func(n int) int { return 100 / max(n, 1) },
	// a tile's width when n share a row with a 2 % gap between two
	"spaced":  func(n int) int { return (100 - 2*(max(n, 1)-1)) / max(n, 1) },
	"big":     func(n int) int { return map[bool]int{true: 22, false: 26}[n >= 4] },
	"badgeBG": func(tone string) string { return badges[tone][0] },
	"badgeFG": func(tone string) string { return badges[tone][1] },
	"stripe":  func(i int) string { return map[bool]string{true: "#f7f9fb", false: "#ffffff"}[i%2 == 1] },
	// the space either side of a day bar: wide for a week, thin for a month or in half the mail
	"gap": func(n int, half bool) int {
		if half {
			return 3
		}
		return map[bool]int{true: 8, false: max(1, 40/max(n, 1))}[n <= 7]
	},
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

// Render builds the mail of template t from d, the data of every section;
// generated is when, in the report's zone. A section that names an
// environment shows no data here (see RenderSources).
func Render(t Template, d Data, subject string, generated time.Time) (Message, error) {
	return RenderSources(t, Sources{Envs: map[string]Source{"": {Data: d}}}, subject, generated)
}

// RenderSources builds the mail of template t, each section with the data of
// its environment; subject "" takes the default.
func RenderSources(t Template, src Sources, subject string, generated time.Time) (Message, error) {
	envs := t.Environments(src.ids())
	// the dates of the schedule's environment, else the first one shown: all cover the same days
	head, ok := src.Envs[src.Default]
	if !ok && len(envs) > 0 {
		head = src.Envs[envs[0]]
	}
	w := head.Data.Window
	v := view{Subject: Subject(t, w, subject), Title: t.Title, Dates: span(day(w.From), day(w.To)),
		PeriodText: periodWords[t.Period].label, Generated: stamp(generated), Width: 640}
	if t.Layout == Wide {
		v.Width = 960
	}
	blocks := blocksOf(t, src, w)
	// the environments that show a block: one whose sections all show nothing
	// (problems with MANAGER_SHOW_PROBLEMS off) names no other's titles
	var shown []string
	for _, b := range blocks {
		if !slices.Contains(shown, b.env) {
			shown = append(shown, b.env)
		}
	}
	v.Rows = layout(blocks, t.Layout == Wide)
	if len(shown) > 1 { // "Prod · Günlük tahmin edilen satır"; a name on one line, as every name
		name := func(env string) string { return clip(cmp.Or(src.Envs[env].Name, env), maxName) + " · " }
		for _, r := range v.Rows {
			for i := range r {
				if !r[i].mixed {
					r[i].Title = name(r[i].env) + r[i].Title
					continue
				}
				for k := range r[i].Tiles { // "Prod · Tahmin edilen satır" under "Dönem toplamları"
					r[i].Tiles[k].Label = name(r[i].Tiles[k].env) + r[i].Tiles[k].Label
				}
			}
		}
	}
	var out bytes.Buffer
	if err := page.Execute(&out, v); err != nil {
		return Message{}, err
	}
	// names from the cluster and LiteLLM may hold bidi or control characters
	// that reorder or hide the text around them: neither part keeps one
	return Message{Subject: v.Subject, HTML: bytes.Map(dropUnsafe, out.Bytes()), Text: strings.Map(dropUnsafe, plain(v))}, nil
}

// blocksOf is the blocks of t's sections that show something, in order, each
// built from its own environment's data; one src lacks shows no figures
// (fail closed: never another environment's), only w's days.
func blocksOf(t Template, src Sources, w report.Window) []block {
	topics := topicsOf(t.Sections)
	ids := src.ids()
	var blocks []block
	for _, s := range t.Sections {
		env := ids.Of(s)
		d, ok := src.Envs[env]
		if !ok {
			d.Data = Data{Window: report.Window{From: w.From, To: w.To}}
		}
		if b, ok := build(s, t.Period, topics, d.Data); ok {
			if !slices.Contains(fullOnly, s.Kind) {
				b.want = map[string]int{Half: 2, Third: 3}[s.Width]
			}
			b.env = env
			clipNames(&b)
			blocks = append(blocks, b)
		}
	}
	return blocks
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

// Source is one environment's data for a mail and its name, which prefixes
// every block title when a mail shows more than one environment.
type Source struct {
	Name string
	Data Data
}

// Sources are the environments a mail shows, by id; Default is the one of the
// sections that name none (the schedule's), Local the configured default
// environment, of the sections that name DefaultEnvironment.
type Sources struct {
	Default string
	Local   string
	Envs    map[string]Source
}

func (s Sources) ids() EnvIDs { return EnvIDs{Schedule: s.Default, Default: s.Local} }
