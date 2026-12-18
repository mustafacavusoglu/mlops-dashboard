package mail

import (
	"fmt"
	"maps"
	"slices"
)

// Suggest is a built-in's suggested schedule: the editor fills a new
// schedule's frequency, weekday and time from it. It is never stored.
type Suggest struct {
	Frequency string `json:"frequency"`
	Weekday   int    `json:"weekday,omitempty"` // weekly only
	Time      string `json:"time"`
}

var (
	mondayMorning = &Suggest{Frequency: "weekly", Weekday: 1, Time: "09:00"}
	fridayEvening = &Suggest{Frequency: "weekly", Weekday: 5, Time: "17:30"}
	everyMorning  = &Suggest{Frequency: "daily", Time: "08:30"}
)

// total is a metric section of the total view; a run of them is one block.
func total(metric string) Section { return Section{Kind: "metric", Metric: metric, View: "total"} }

// local is s showing the default environment's data (DefaultEnvironment).
func local(s Section) Section { s.Environment = DefaultEnvironment; return s }

// pair is s beside the same section of the default environment, halves of the mail.
func pair(s Section) []Section { s.Width = Half; return []Section{s, local(s)} }

// comparison sets the schedule's environment (left) beside the default one
// (right): scheduled on Prod, Prod beside Prod2 (UAT). Scheduled on the
// default environment its kinds stand twice for one environment, which a
// schedule may not save (internal/pages, kindTwice).
func comparison() []Section {
	out := []Section{total("rows"), local(total("rows")), total("spend"), local(total("spend"))}
	for _, s := range []Section{{Kind: "batch-daily"}, {Kind: "batch-models", Limit: 5}, {Kind: "metric", Metric: "spend", View: "daily"},
		{Kind: "metric", Metric: "spend", View: "models", Limit: 5}} {
		out = append(out, pair(s)...)
	}
	return out
}

// Builtins are the ready-made templates; their ids cannot be saved or deleted.
// The managers' weekly mail shows money and output only; the MLOps team's
// daily ones cover yesterday, so they show totals, bars and tables, no day charts.
var Builtins = map[string]Template{
	"haftalik-batch": {Title: "Haftalık Batch Raporu", Period: "7d", Sections: []Section{
		{Kind: "summary"}, {Kind: "batch-daily", Width: Half}, {Kind: "highlights", Width: Half}, {Kind: "batch-models", Limit: 8, Width: Half},
		{Kind: "batch-health", Limit: 5, Width: Half}, {Kind: "inventory"}},
		Description: "Batch ekibi için haftalık satır, iş ve başarı özeti.", Suggest: mondayMorning},
	"haftalik-llm": {Title: "Haftalık LLM Raporu", Period: "7d", Sections: []Section{
		{Kind: "summary"}, {Kind: "llm-daily", Width: Half}, {Kind: "highlights", Width: Half}, {Kind: "llm-models", Limit: 6, Width: Half},
		{Kind: "llm-latency", Limit: 6, Width: Half}, {Kind: "gpu"}},
		Description: "Haftalık LLM kullanımı, yanıt süreleri ve GPU.", Suggest: mondayMorning},
	"haftalik-litellm": {Title: "Haftalık LiteLLM Raporu", Period: "7d", Sections: []Section{
		{Kind: "summary"}, {Kind: "litellm-spend", Limit: 8}, {Kind: "highlights", Width: Half}, {Kind: "llm-models", Limit: 6, Width: Half}},
		Description: "Haftalık LiteLLM harcaması ve model grupları.", Suggest: mondayMorning},
	"yonetim-haftalik": {Title: "Haftalık Yönetim Özeti", Period: "7d", Sections: []Section{
		total("spend"), total("requests"), total("rows"), {Kind: "litellm-spend", Limit: 6}, {Kind: "inventory"}},
		Description: "Yöneticiler için harcama ve üretim özeti; her cuma, ortam: Prod.", Suggest: fridayEvening},
	"gunluk-platform": {Title: "Günlük Platform Durumu", Period: "1d", Sections: []Section{
		total("rows"), total("requests"),
		{Kind: "problems", Width: Half}, {Kind: "inventory", Width: Half}, {Kind: "batch-health", Limit: 5, Width: Half}, {Kind: "gpu", Width: Half}},
		Description: "MLOps ekibi için her sabah: sorunlar, envanter, batch ve GPU.", Suggest: everyMorning},
	"gunluk-batch": {Title: "Günlük Batch Raporu", Period: "1d", Sections: []Section{
		total("rows"), {Kind: "batch-health", Limit: 8, Width: Half}, {Kind: "batch-models", Limit: 5, Width: Half}},
		Description: "MLOps ekibi için her sabah: dünkü satırlar, işler ve başarısız çalışmalar.", Suggest: everyMorning},
	"gunluk-llm": {Title: "Günlük LLM (vLLM) Raporu", Period: "1d", Sections: []Section{
		total("requests"), total("tokens"), {Kind: "llm-models", Limit: 6, Width: Half}, {Kind: "llm-latency", Limit: 6, Width: Half}},
		Description: "MLOps ekibi için her sabah: dünkü istekler, modeller ve yanıt süreleri.", Suggest: everyMorning},
	"gunluk-maliyet-kapasite": {Title: "Günlük Maliyet Ve Kapasite", Period: "1d", Sections: []Section{
		total("spend"), total("gatewayRequests"),
		{Kind: "metric", Metric: "spend", View: "models", Limit: 6, Width: Half}, {Kind: "gpu", Width: Half}},
		Description: "MLOps ekibi için her sabah: dünkü harcama ve GPU kapasitesi.", Suggest: everyMorning},
	"karsilastirma-batch-litellm": {Title: "Batch Ve LiteLLM Karşılaştırma", Period: "7d", Layout: Wide, Sections: comparison(),
		Description: "Gönderimin ortamı ile varsayılan ortam yan yana; gönderimde ortam: Prod.", Suggest: mondayMorning},
	"haftalik-ekip-ozeti": {Title: "Haftalık Ekip Özeti", Period: "7d", Layout: Wide, Sections: []Section{
		total("rows"), total("requests"), total("tokens"), total("spend"), total("gpuUtilization"), total("gpuAllocation"),
		{Kind: "batch-daily", Width: Third}, {Kind: "llm-daily", Width: Third}, {Kind: "metric", Metric: "spend", View: "daily", Width: Third},
		{Kind: "batch-health", Limit: 5, Width: Third}, {Kind: "llm-models", Limit: 5, Width: Third}, {Kind: "gpu", Width: Third},
		{Kind: "problems", Width: Half}, {Kind: "llm-latency", Limit: 5, Width: Half}},
		Description: "MLOps ekibine haftanın özeti: toplamlar, grafikler, sağlık, GPU ve modeller.", Suggest: mondayMorning},
}

// BuiltinIDs lists the built-ins in a fixed order.
var BuiltinIDs = []string{"haftalik-batch", "haftalik-llm", "haftalik-litellm",
	"yonetim-haftalik", "gunluk-platform", "gunluk-batch", "gunluk-llm", "gunluk-maliyet-kapasite",
	"karsilastirma-batch-litellm", "haftalik-ekip-ozeti"}

// Unshadow moves each stored template whose id a newer build made a built-in's
// (0.0.54 added five, 0.0.55 two) to a free id, "<id>-ozel", and points its schedules
// there, so the upgrade keeps it (Check refuses a stored built-in id, which
// would set the whole mail.json aside). It says what it moved, for the log.
func (b *Book) Unshadow() []string {
	var moved []string
	taken := func(id string) bool {
		_, stored := b.Templates[id]
		_, builtin := Builtins[id]
		return stored || builtin
	}
	for _, id := range slices.Sorted(maps.Keys(b.Templates)) {
		if _, builtin := Builtins[id]; !builtin {
			continue
		}
		to := id + "-ozel"
		for n := 2; taken(to); n++ {
			to = fmt.Sprintf("%s-ozel-%d", id, n)
		}
		b.Templates[to] = b.Templates[id]
		delete(b.Templates, id)
		for sid, s := range b.Schedules {
			if s.Template == id {
				s.Template = to
				b.Schedules[sid] = s
			}
		}
		moved = append(moved, fmt.Sprintf("template %s is a built-in's id now; kept as %s", id, to))
	}
	return moved
}
