package mail

import (
	"strings"
	"testing"

	"monitor/internal/report"
)

// Every name the data carries, drawn in the half layout, in merged total
// tiles and in the full layout, stays text: no tag of it survives in the HTML,
// MSO comments stay balanced, and no name opens a new line of the text part.
//
// Security review, 0.0.53: html/template keeps the HTML part safe, but the
// text part wrote names as they were, so a name holding "\n- " forged a line
// of text/plain (every name source is filtered upstream by display.Showable,
// Kubernetes names or config, so this was defence in depth). The mail package
// now cleans names itself; this test keeps it so.
func TestAttackHalfLayoutEscapesEveryName(t *testing.T) {
	bad := `<b onmouseover="x">kötü</b>"'--><!--[if mso]>` + "\n- sahte: satır"
	d := Sample(7)
	for _, key := range []string{report.Rows, report.Requests, report.Tokens, report.Spend, report.GatewayRequests} {
		if n := d.Window.ByModel[key]; len(n) > 0 {
			n[0].Name = bad
		}
	}
	d.Latency[0].Model = bad
	d.Batch.Failed[0] = bad
	d.Profiles[0].Name = bad
	d.Inventory[0].Label = bad
	d.Problems[0].Label = bad
	tpl := Template{Title: "T", Period: "7d", Sections: []Section{
		{Kind: "metric", Metric: report.Rows, View: "total"}, {Kind: "metric", Metric: report.Requests, View: "total"}, {Kind: "metric", Metric: report.GPUUtilization, View: "total"},
		{Kind: "batch-models", Width: Half}, {Kind: "llm-models", Width: Half}, {Kind: "batch-health", Width: Half}, {Kind: "llm-latency", Width: Half},
		{Kind: "gpu", Width: Half}, {Kind: "inventory", Width: Half}, {Kind: "problems", Width: Half}, {Kind: "highlights", Width: Half},
		{Kind: "metric", Metric: report.Spend, View: "models-table", Width: Half}, {Kind: "batch-daily", View: "table", Width: Half}, {Kind: "litellm-spend"}}}
	if err := CheckTemplate(tpl); err != nil {
		t.Fatal(err)
	}
	msg, err := Render(tpl, d, "Konu", SampleTime())
	if err != nil {
		t.Fatal(err)
	}
	html := string(msg.HTML)
	if strings.Contains(html, "<b onmouseover") || strings.Contains(html, `"'-->`) || !strings.Contains(html, "&lt;b onmouseover=") {
		t.Error("a name was not escaped in the HTML")
	}
	if strings.Count(html, "<!--[if") != strings.Count(html, "<![endif]-->") {
		t.Error("MSO comments are not balanced")
	}
	if strings.Contains(msg.Text, "\n- sahte") {
		t.Error("a name opened a line of the text part")
	}
}
