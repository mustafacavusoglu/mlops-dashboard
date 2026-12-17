package mail

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var domains = []string{"sirket.example"}

func schedule() Schedule {
	return Schedule{Template: "haftalik-batch", Frequency: "weekly", Weekday: 1, Time: "09:00", Recipients: []string{"ayse@sirket.example"}, Enabled: true}
}

func TestBuiltinsAreValid(t *testing.T) {
	for _, id := range BuiltinIDs {
		tpl, ok := Book{}.Lookup(id)
		if !ok || !tpl.Builtin || tpl.Period != "7d" {
			t.Fatalf("%s: %+v", id, tpl)
		}
		tpl.ID, tpl.Builtin = "", false
		if err := CheckTemplate(tpl); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestTemplateRules(t *testing.T) {
	ok := Template{Title: "Günlük özet", Period: "1d", Sections: []Section{{Kind: "summary"}, {Kind: "llm-models", Limit: 10}}}
	if err := CheckTemplate(ok); err != nil {
		t.Fatal(err)
	}
	many := make([]Section, MaxSections+1)
	for i := range many {
		many[i] = Section{Kind: "metric", Metric: "rows", View: "total"} // metric sections may repeat
	}
	if err := CheckTemplate(Template{Title: "a", Period: "7d", Sections: many[:MaxSections]}); err != nil {
		t.Errorf("repeated metric sections: %v", err)
	}
	for name, tpl := range map[string]Template{
		"no title":         {Period: "7d", Sections: ok.Sections},
		"long title":       {Title: strings.Repeat("a", MaxTitle+1), Period: "7d", Sections: ok.Sections},
		"title with CR LF": {Title: "Rapor\r\nBcc: x@dis.example", Period: "7d", Sections: ok.Sections},
		"bidi title":       {Title: "Rapor‮", Period: "7d", Sections: ok.Sections},
		"bad period":       {Title: "a", Period: "3d", Sections: ok.Sections},
		"no sections":      {Title: "a", Period: "7d"},
		"too many":         {Title: "a", Period: "7d", Sections: many},
		"unknown kind":     {Title: "a", Period: "7d", Sections: []Section{{Kind: "script"}}},
		"limit on summary": {Title: "a", Period: "7d", Sections: []Section{{Kind: "summary", Limit: 3}}},
		"limit too big":    {Title: "a", Period: "7d", Sections: []Section{{Kind: "llm-models", Limit: MaxLimit + 1}}},
		"negative limit":   {Title: "a", Period: "7d", Sections: []Section{{Kind: "llm-models", Limit: -1}}},
	} {
		if CheckTemplate(tpl) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// every kind but metric once at most, as the editor offers it; the error names no kind
	for _, kind := range Kinds {
		if kind == "metric" {
			continue
		}
		tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: kind}, {Kind: "summary"}, {Kind: kind}}}
		if kind == "summary" {
			tpl.Sections = tpl.Sections[1:]
		}
		err := CheckTemplate(tpl)
		if err == nil {
			t.Errorf("%s twice: accepted", kind)
		} else if strings.Contains(err.Error(), kind) {
			t.Errorf("%s twice: the error repeats the kind: %v", kind, err)
		}
	}
}

// Views and metric sections: only the listed values, each where it applies;
// the errors never repeat a value.
func TestViewRules(t *testing.T) {
	check := func(s ...Section) error { return CheckTemplate(Template{Title: "a", Period: "7d", Sections: s}) }
	for kind, views := range Views {
		for _, view := range views {
			s := Section{Kind: kind, View: view}
			if kind == "metric" {
				s.Metric = "requests"
			}
			if err := check(s); err != nil {
				t.Errorf("%s %s: %v", kind, view, err)
			}
		}
	}
	for _, metric := range Metrics {
		for _, view := range []string{"total", "daily", "daily-table"} {
			if err := check(Section{Kind: "metric", Metric: metric, View: view}); err != nil {
				t.Errorf("%s %s: %v", metric, view, err)
			}
		}
	}
	// metric sections repeat; the model views take a limit
	if err := check(Section{Kind: "metric", Metric: "spend", View: "models", Limit: 20}, Section{Kind: "metric", Metric: "spend", View: "models-table", Limit: 1},
		Section{Kind: "metric", Metric: "spend", View: "total"}, Section{Kind: "litellm-spend", View: "table", Limit: 3}); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Section{
		"unknown view":            {Kind: "batch-daily", View: "pie"},
		"view of another kind":    {Kind: "batch-daily", View: "bars"},
		"view on summary":         {Kind: "summary", View: "table"},
		"view on gpu":             {Kind: "gpu", View: "columns"},
		"metric on a kind":        {Kind: "llm-daily", Metric: "requests"},
		"metric without metric":   {Kind: "metric", View: "total"},
		"unknown metric":          {Kind: "metric", Metric: "<script>", View: "total"},
		"metric case":             {Kind: "metric", Metric: "Requests", View: "total"},
		"metric without view":     {Kind: "metric", Metric: "requests"},
		"metric unknown view":     {Kind: "metric", Metric: "requests", View: "columns"},
		"gpu models":              {Kind: "metric", Metric: "gpuUtilization", View: "models"},
		"gpu models table":        {Kind: "metric", Metric: "gpuAllocation", View: "models-table"},
		"limit on total":          {Kind: "metric", Metric: "requests", View: "total", Limit: 3},
		"limit on daily":          {Kind: "metric", Metric: "requests", View: "daily", Limit: 3},
		"metric limit too big":    {Kind: "metric", Metric: "requests", View: "models", Limit: MaxLimit + 1},
		"metric negative limit":   {Kind: "metric", Metric: "requests", View: "models", Limit: -1},
		"limit on daily table":    {Kind: "batch-daily", View: "table", Limit: 3},
		"view with a line break":  {Kind: "llm-models", View: "table\r\n"},
		"metric with a line feed": {Kind: "metric", Metric: "spend\n", View: "total"},
	} {
		err := check(s)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "<script>") || strings.Contains(err.Error(), "pie") {
			t.Errorf("%s: the error repeats the value: %v", name, err)
		}
	}
}

func TestScheduleRules(t *testing.T) {
	if err := CheckSchedule(schedule(), domains); err != nil {
		t.Fatal(err)
	}
	daily := schedule()
	daily.Frequency, daily.Weekday = "daily", 0
	if err := CheckSchedule(daily, domains); err != nil {
		t.Fatal(err)
	}
	change := func(f func(*Schedule)) Schedule { s := schedule(); f(&s); return s }
	tooMany := make([]string, MaxRecipients+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("k%d@sirket.example", i)
	}
	for name, s := range map[string]Schedule{
		"monthly":            change(func(s *Schedule) { s.Frequency = "monthly" }),
		"weekday 0":          change(func(s *Schedule) { s.Weekday = 0 }),
		"weekday 8":          change(func(s *Schedule) { s.Weekday = 8 }),
		"daily with weekday": change(func(s *Schedule) { s.Frequency = "daily" }),
		"time 24:00":         change(func(s *Schedule) { s.Time = "24:00" }),
		"time 9:00":          change(func(s *Schedule) { s.Time = "9:00" }),
		"no recipients":      change(func(s *Schedule) { s.Recipients = nil }),
		"too many":           change(func(s *Schedule) { s.Recipients = tooMany }),
		"twice":              change(func(s *Schedule) { s.Recipients = []string{"a@sirket.example", "a@sirket.example"} }),
		"long subject":       change(func(s *Schedule) { s.Subject = strings.Repeat("ş", MaxSubject+1) }),
		"subject CRLF":       change(func(s *Schedule) { s.Subject = "Rapor\r\nBcc: x@dis.example" }),
		"subject LF":         change(func(s *Schedule) { s.Subject = "Rapor\nX: y" }),
		"subject NUL":        change(func(s *Schedule) { s.Subject = "Rapor\x00" }),
		"bad template":       change(func(s *Schedule) { s.Template = "../x" }),
	} {
		if CheckSchedule(s, domains) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Recipients: one bare address, in an allowed domain exactly; the error never repeats the address.
func TestRecipientRule(t *testing.T) {
	if err := CheckRecipient("ayse.kaya@sirket.example", domains); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{
		"x@dis.example", "x@alt.sirket.example", "x@sirket.example.dis.example", "x@sirketexample", "x@Sirket.example",
		"Ayse <ayse@sirket.example>", "ayse@sirket.example, x@dis.example", "ayse@sirket.example\r\nBcc: x@dis.example",
		"ayse@sirket.example\nRCPT TO:<x@dis.example>", `"x@dis.example"@sirket.example`, "x@dis.example@sirket.example",
		"ayse@sirket.example ", "", "@sirket.example", "ayse", "ayse@sirket.example>", "<ayse@sirket.example>",
	} {
		err := CheckRecipient(address, domains)
		if err == nil {
			t.Errorf("%q accepted", address)
		} else if address != "" && strings.Contains(err.Error(), address) {
			t.Errorf("the error repeats the address: %v", err)
		}
	}
	// a stored file is read with any domain (nil), the format still applies
	if CheckRecipient("x@dis.example", nil) != nil || CheckRecipient("x@dis.example\r\n", nil) == nil {
		t.Error("nil domains")
	}
}

func TestBookCheck(t *testing.T) {
	now := time.Now()
	good := Book{Templates: map[string]Template{"benim": {Title: "Benim", Period: "7d", Sections: []Section{{Kind: "summary"}}}},
		Schedules: map[string]Schedule{"pazartesi": schedule()}}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]Book{
		"builtin id":       {Templates: map[string]Template{"haftalik-llm": good.Templates["benim"]}},
		"bad id":           {Templates: map[string]Template{"Benim!": good.Templates["benim"]}},
		"stored id":        {Templates: map[string]Template{"benim": {ID: "x", Title: "a", Period: "7d", Sections: []Section{{Kind: "summary"}}}}},
		"missing template": {Schedules: map[string]Schedule{"x": func() Schedule { s := schedule(); s.Template = "yok"; return s }()}},
		"error with CRLF":  {Schedules: map[string]Schedule{"x": func() Schedule { s := schedule(); s.LastError = "a\r\nb"; s.LastSent = &now; return s }()}},
	}
	tooMany := Book{Schedules: map[string]Schedule{}}
	for i := range MaxSchedules + 1 {
		tooMany.Schedules[fmt.Sprint("s", i)] = schedule()
	}
	bad["too many schedules"] = tooMany
	for name, b := range bad {
		if b.Check() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
