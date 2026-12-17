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
	for name, in := range map[string]string{
		"empty":                "",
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
