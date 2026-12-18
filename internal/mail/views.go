package mail

import (
	"fmt"
	"slices"
	"strings"

	"monitor/internal/report"
)

// The views a section can take besides its default look: tables of the
// existing kinds, and the metric block (one report figure as a tile, days or
// models). They reuse the blocks' tiles, charts, bars and tables.

// metricInfo is how a metric section names and colours its figure.
type metricInfo struct {
	name, topic string
	color       palette
	item        string // what its models are, as a table's first column
	vllm        bool   // keys are "namespace/workload/model"
}

var metricInfos = map[string]metricInfo{
	report.Rows:            {"Tahmin edilen satır", "batch", batchColors, "İş", false},
	report.Requests:        {"LLM isteği", "llm", llmColors, "Model", true},
	report.Tokens:          {"İşlenen token", "llm", llmColors, "Model", true},
	report.Spend:           {"LiteLLM harcaması", "spend", spendColors, "Model", false},
	report.GatewayRequests: {"LiteLLM isteği", "spend", spendColors, "Model", false},
	report.GatewayTokens:   {"LiteLLM token", "spend", spendColors, "Model", false},
	report.GPUUtilization:  {"GPU kullanımı", "gpu", gpuColors, "", false},
	report.GPUAllocation:   {"Ayrılan GPU", "gpu", gpuColors, "", false},
}

// viewTitles name a metric section's view after its metric: "LLM isteği · günlük".
var viewTitles = map[string]string{"total": "dönem toplamı", "daily": "günlük", "daily-table": "günlük tablo",
	"models": "model başına", "models-table": "model başına tablo"}

// metricBlock is a metric section; an unknown metric shows nothing and an
// unknown view the default (CheckTemplate lets neither through).
func metricBlock(s Section, period string, d Data) (block, bool) {
	m, ok := metricInfos[s.Metric]
	if !ok {
		return block{}, false
	}
	view := s.View
	if viewTitles[view] == "" {
		view = Views["metric"][0]
	}
	average := slices.Contains(averages, s.Metric)
	title := viewTitles[view]
	if average && view == "total" {
		title = "dönem ortalaması"
	}
	w := d.Window
	b := block{Title: m.name + " · " + title, Color: m.color}
	format := func(v float64) string { return figure(s.Metric, v) }
	switch view {
	case "daily", "daily-table":
		b = daily(b.Title, m.color, w, s.Metric, format, "")
		if average && b.Chart != nil { // a mean of days is no total
			side := b.Chart.Side
			b.Chart.Side = []stat{{"Ortalama", side[1].Value}, {"En yüksek gün", side[2].Value}}
		}
		if view == "daily-table" {
			b = dayTable(b, w, []string{s.Metric})
		}
	case "models", "models-table":
		rows := w.ByModel[s.Metric]
		total := w.Current[s.Metric]
		t := &table{Head: []string{m.item, m.name, "Pay"}}
		for _, n := range rows[:min(len(rows), limitOf(s))] {
			name, sub := n.Name, ""
			if m.vllm {
				name, sub = modelName(n.Name)
			}
			b.Bars = append(b.Bars, bar{Name: name, Sub: sub, Value: format(n.Value), Extra: share(n.Value, total), Pct: pct(n.Value, rows[0].Value)})
			t.Rows = append(t.Rows, []string{withSub(name, sub), format(n.Value), shareCell(n.Value, total)})
		}
		if len(b.Bars) == 0 {
			b.Empty = noData
		} else if len(rows) > len(b.Bars) {
			b.Notes = []string{fmt.Sprintf("Toplam %d %s; ilk %d gösteriliyor.", len(rows), strings.ToLower(m.item), len(b.Bars))}
		}
		asTable(&b, view == "models-table", t)
	default: // total
		v, ok := w.Current[s.Metric]
		if !ok {
			b.Empty = noData
			break
		}
		b.Tiles = []tile{figureTile(m.name, s.Metric, v, w.Previous, periodWords[period].against, m.color)}
		b.total = sumTotal
		if average {
			b.Tiles[0].Label, b.total = m.name+" ort.", meanTotal
		}
	}
	return b, true
}

// dayTable turns a daily block's chart into a table of the days (date and
// each metric's figure) and its side figures into a note.
func dayTable(b block, w report.Window, metrics []string) block {
	if b.Chart == nil {
		return b
	}
	t := &table{Head: []string{"Tarih"}}
	for _, m := range metrics {
		t.Head = append(t.Head, metricInfos[m].name)
	}
	for _, d := range w.Days {
		row := []string{dayLabel(day(d.Date))}
		for _, m := range metrics {
			cell := "—"
			if v, ok := d.Totals[m]; ok {
				cell = figure(m, v)
			}
			row = append(row, cell)
		}
		t.Rows = append(t.Rows, row)
	}
	var side []string
	for _, st := range b.Chart.Side {
		side = append(side, st.Label+": "+st.Value)
	}
	b.Chart, b.Table = nil, t
	b.Notes = append([]string{strings.Join(side, " · ") + "."}, b.Notes...)
	return b
}

// asTable shows t in place of a block's bars when on (the section asks for a table).
func asTable(b *block, on bool, t *table) {
	if on && len(b.Bars) > 0 {
		b.Bars, b.Table = nil, t
	}
}

// shareCell is v's share of total for a table: %12, or "—".
func shareCell(v, total float64) string {
	if total <= 0 {
		return "—"
	}
	return percent(v / total * 100)
}

// withSub writes a model and its namespace in one cell: ozet-8b (rag-ekibi).
func withSub(name, sub string) string {
	if sub == "" {
		return name
	}
	return name + " (" + sub + ")"
}
