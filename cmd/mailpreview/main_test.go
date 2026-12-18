package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	good := `{"title":"Örnek","period":"7d","sections":[{"kind":"metric","metric":"requests","view":"daily"}]}`
	var out, errs bytes.Buffer
	if code := run(strings.NewReader(good), &out, &errs); code != 0 || !strings.Contains(out.String(), "LLM isteği · günlük") || errs.Len() != 0 {
		t.Fatalf("exit %d, stderr %q", code, errs.String())
	}
	// the sample covers the template's period: 30 day columns, 14 Kasım to 13 Aralık
	month := `{"title":"Aylık","period":"30d","sections":[{"kind":"metric","metric":"requests","view":"daily"}]}`
	out.Reset()
	if code := run(strings.NewReader(month), &out, &errs); code != 0 || strings.Count(out.String(), `width="3%" valign="bottom"`) != 30 ||
		!strings.Contains(out.String(), "14 Kasım – 13 Aralık 2026") || !strings.Contains(out.String(), "son 30 gün") {
		t.Errorf("30d: exit %d, stderr %q", code, errs.String())
	}
	// the answers' id and builtin are taken and ignored
	withID := `{"id":"x","builtin":true,"title":"Örnek","period":"7d","sections":[{"kind":"summary"}]}`
	if code := run(strings.NewReader(withID), &bytes.Buffer{}, &bytes.Buffer{}); code != 0 {
		t.Errorf("with id: exit %d", code)
	}
	// half sections side by side (two cells of 49 %)
	pair := `{"title":"Yan yana","period":"7d","sections":[{"kind":"gpu","width":"half"},{"kind":"inventory","width":"half"}]}`
	out.Reset()
	if code := run(strings.NewReader(pair), &out, &errs); code != 0 || strings.Count(out.String(), `<td width="49%" valign="top" bgcolor="#ffffff"`) != 2 {
		t.Errorf("half: exit %d, stderr %q", code, errs.String())
	}
	// wide, a row of three, Prod above the sample's default environment; an unknown one shows no data
	wide := `{"title":"Geniş","period":"7d","layout":"wide","sections":[{"kind":"gpu","width":"third","environment":"prod"},` +
		`{"kind":"inventory","width":"third","environment":"prod"},{"kind":"gpu","width":"third"},{"kind":"batch-models","environment":"yok"}]}`
	out.Reset()
	html := ""
	if code := run(strings.NewReader(wide), &out, &errs); code == 0 {
		html = out.String()
	}
	if strings.Count(html, `<td width="32%" valign="top" bgcolor="#ffffff"`) != 3 || !strings.Contains(html, `width="960"`) ||
		!strings.Contains(html, "Prod · GPU") || !strings.Contains(html, "Prod2 (UAT) · GPU") || !strings.Contains(html, "yok · En çok satır tahmin eden batch işleri") ||
		strings.Contains(html, "kredi-skor") {
		t.Errorf("wide: stderr %q", errs.String())
	}
	for name, in := range map[string]string{
		"empty":                "",
		"bad width":            `{"title":"a","period":"7d","sections":[{"kind":"gpu","width":"quarter"}]}`,
		"third, standard":      `{"title":"a","period":"7d","sections":[{"kind":"gpu","width":"third"}]}`,
		"bad layout":           `{"title":"a","period":"7d","layout":"tall","sections":[{"kind":"gpu"}]}`,
		"bad environment":      `{"title":"a","period":"7d","sections":[{"kind":"gpu","environment":"../x"}]}`,
		"spend half":           `{"title":"a","period":"7d","sections":[{"kind":"litellm-spend","width":"half"}]}`,
		"not json":             "<html>",
		"unknown field":        `{"title":"a","period":"7d","sections":[{"kind":"summary"}],"html":"<b>"}`,
		"unknown in a section": `{"title":"a","period":"7d","sections":[{"kind":"summary","style":"x"}]}`,
		"two values":           good + good,
		"trailing":             good + " x",
		"bad view":             `{"title":"a","period":"7d","sections":[{"kind":"metric","metric":"gpuUtilization","view":"models"}]}`,
		"too large":            `{"title":"a","period":"7d","sections":[{"kind":"summary"}]}` + strings.Repeat(" ", 64<<10),
	} {
		var out, errs bytes.Buffer
		if code := run(strings.NewReader(in), &out, &errs); code != 2 || out.Len() != 0 || !strings.Contains(errs.String(), "invalid template") {
			t.Errorf("%s: exit %d, stdout %d bytes, stderr %q", name, code, out.Len(), errs.String())
		}
	}
}
