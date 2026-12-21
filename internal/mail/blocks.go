package mail

import (
	"fmt"
	"math"

	"monitor/internal/report"
)

// The blocks of the section kinds: build turns a section and the data into
// the block the template and the plain-text writer read.

const noData = "Bu dönem için veri yok."

// build is section s's block; false: the section shows nothing (problems
// with MANAGER_SHOW_PROBLEMS off, an unknown kind or metric).
func build(s Section, period string, topics topics, d Data) (block, bool) {
	w := d.Window
	switch s.Kind {
	case "summary":
		return summaryBlock(period, topics, d), true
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
		return batchModelsBlock(s, w), true
	case "batch-health":
		if d.NoCluster {
			return block{Title: "Zamanlanmış işlerin durumu", Color: batchColors, Empty: noData}, true
		}
		return batchHealthBlock(s, d), true
	case "llm-models":
		return llmModelsBlock(s, w), true
	case "llm-latency":
		return latencyBlock(s, d), true
	case "litellm-spend":
		return spendBlock(s, w), true
	case "gpu":
		return gpuBlock(periodWords[period].against, d), true
	case "inventory":
		if d.NoCluster {
			return block{Title: "Envanter", Color: plainColors, Empty: noData}, true
		}
		return inventoryBlock(d), true
	case "problems":
		if d.Problems == nil {
			return block{}, false // MANAGER_SHOW_PROBLEMS=off
		}
		b := block{Title: "Açık sorunlar", Color: problemColors}
		if d.NoCluster {
			b.Empty = noData // not "Açık sorun yok": nothing was looked at
			return b, true
		}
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

// summaryBlock: the period's main figures of the template's topics, with the
// change against the previous period.
func summaryBlock(period string, topics topics, d Data) block {
	w := d.Window
	against := periodWords[period].against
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
	return b
}

func batchModelsBlock(s Section, w report.Window) block {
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
	return b
}

func batchHealthBlock(s Section, d Data) block {
	b := block{Title: "Zamanlanmış işlerin durumu", Color: batchColors}
	h := d.Batch
	if h.Jobs == 0 {
		b.Empty = "İzlenen zamanlanmış iş yok."
		return b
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
	return b
}

func llmModelsBlock(s Section, w report.Window) block {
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
	return b
}

func latencyBlock(s Section, d Data) block {
	b := block{Title: "Yanıt süreleri", Color: llmColors}
	if len(d.Latency) == 0 {
		b.Empty = "Ölçüm yok."
		return b
	}
	t := &table{Head: []string{"Model", "Yanıt (p95)", "İlk token (p95)"}}
	for _, l := range d.Latency[:min(len(d.Latency), limitOf(s))] {
		t.Rows = append(t.Rows, []string{l.Model, optional(l.HasP95, l.P95), optional(l.HasFirst, l.FirstToken)})
	}
	b.Table = t
	b.Notes = []string{"Son bir saatin değerleri, e-posta hazırlanırken ölçüldü: isteklerin %95'i bu süreden kısa sürdü."}
	return b
}

func spendBlock(s Section, w report.Window) block {
	total, ok := w.Current[report.Spend]
	if !ok {
		return block{Title: "LiteLLM harcaması", Color: spendColors, Empty: noData}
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
	return b
}

func gpuBlock(against string, d Data) block {
	w := d.Window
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
	return b
}

func inventoryBlock(d Data) block {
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
	return b
}

// neutralTint is the rest of a bar that names no problem.
const neutralTint = "#e6e9ed"

// problemsOff: MANAGER_SHOW_PROBLEMS=off (Collect leaves Problems nil). The
// mail then counts no failure or unhealthy item beyond what the manager view
// shows with the setting off.
func problemsOff(d Data) bool { return d.Problems == nil }
