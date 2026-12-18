package mail

import (
	"fmt"
	"math"
	"slices"

	"monitor/internal/report"
)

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
