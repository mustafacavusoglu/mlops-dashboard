package mail

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var domains = []string{"sirket.example"}

func schedule() Schedule {
	return Schedule{Template: "haftalik-batch", Frequency: "weekly", Weekday: 1, Time: "09:00", Recipients: []string{"ayse@sirket.example"}, Enabled: true}
}

// Every built-in is valid, has a purpose and a suggested schedule the
// schedule rules accept; a daily one shows no day chart (one column).
func TestBuiltinsAreValid(t *testing.T) {
	if len(BuiltinIDs) != len(Builtins) {
		t.Fatalf("%d ids, %d built-ins", len(BuiltinIDs), len(Builtins))
	}
	for _, id := range BuiltinIDs {
		tpl, ok := Book{}.Lookup(id)
		if !ok || !tpl.Builtin || tpl.Description == "" || tpl.Suggest == nil || !Text(tpl.Description, 1, 80) {
			t.Fatalf("%s: %+v", id, tpl)
		}
		s := tpl.Suggest
		if err := CheckSchedule(Schedule{Template: id, Frequency: s.Frequency, Weekday: s.Weekday, Time: s.Time, Recipients: []string{"a@sirket.example"}}, nil); err != nil {
			t.Errorf("%s: suggestion %v", id, err)
		}
		tpl.ID, tpl.Builtin, tpl.Description, tpl.Suggest = "", false, "", nil
		if err := CheckTemplate(tpl); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		for _, sec := range tpl.Sections {
			if tpl.Period == "1d" && (sec.View == "daily" || sec.Kind == "batch-daily" || sec.Kind == "llm-daily" || sec.Kind == "litellm-spend" || sec.Kind == "summary") {
				t.Errorf("%s: %+v in a mail of one day", id, sec)
			}
		}
	}
	if s := Builtins["yonetim-haftalik"].Suggest; s.Frequency != "weekly" || s.Weekday != 5 || s.Time != "17:30" {
		t.Errorf("managers' suggestion %+v", s)
	}
}

// A stored template on an id 0.0.54 made a built-in's moves to a free id with
// its schedules; a stored description or suggestion is refused.
func TestUnshadow(t *testing.T) {
	mine := Template{Title: "Benim", Period: "1d", Sections: []Section{{Kind: "summary"}}}
	b := Book{Templates: map[string]Template{"gunluk-batch": mine, "gunluk-batch-ozel": mine, "benim": mine},
		Schedules: map[string]Schedule{"x": {Template: "gunluk-batch"}, "y": {Template: "benim"}}}
	moved := b.Unshadow()
	if len(moved) != 1 || b.Templates["gunluk-batch-ozel-2"].Title != "Benim" || len(b.Templates) != 3 ||
		b.Schedules["x"].Template != "gunluk-batch-ozel-2" || b.Schedules["y"].Template != "benim" {
		t.Errorf("moved %v, book %+v", moved, b)
	}
	if b.Unshadow() != nil {
		t.Error("moved twice")
	}
	for _, tpl := range []Template{{Title: "a", Period: "7d", Sections: mine.Sections, Description: "x"}, {Title: "a", Period: "7d", Sections: mine.Sections, Suggest: everyMorning}} {
		if (Book{Templates: map[string]Template{"benim": tpl}}).Check() == nil {
			t.Errorf("stored %+v accepted", tpl)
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

// Width: absent or half; half on every kind but litellm-spend; the errors never repeat a value.
func TestWidthRules(t *testing.T) {
	check := func(s ...Section) error { return CheckTemplate(Template{Title: "a", Period: "30d", Sections: s}) }
	for _, kind := range Kinds {
		s := Section{Kind: kind, Width: Half}
		if kind == "metric" {
			s.Metric, s.View = "requests", "daily"
		}
		err := check(s)
		if (kind == "litellm-spend") != (err != nil) {
			t.Errorf("%s half: %v", kind, err)
		}
	}
	for _, view := range Views["metric"] {
		if err := check(Section{Kind: "metric", Metric: "spend", View: view, Width: Half}); err != nil {
			t.Errorf("metric %s half: %v", view, err)
		}
	}
	for name, s := range map[string]Section{
		"full spelled out":  {Kind: "gpu", Width: "full"},
		"upper case":        {Kind: "gpu", Width: "Half"},
		"unknown":           {Kind: "gpu", Width: "<b>third</b>"},
		"line break":        {Kind: "gpu", Width: "half\r\n"},
		"spend half":        {Kind: "litellm-spend", Width: Half},
		"spend table half":  {Kind: "litellm-spend", View: "table", Width: Half},
		"unknown kind half": {Kind: "script", Width: Half},
		"metric bad, half":  {Kind: "metric", Metric: "x", View: "total", Width: Half},
	} {
		err := check(s)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.ContainsAny(err.Error(), "<\r") || strings.Contains(err.Error(), "Half") || strings.Contains(err.Error(), "full") {
			t.Errorf("%s: the error repeats the value: %v", name, err)
		}
	}
	// absent is written as before: no width, environment or layout key
	data, _ := json.Marshal(Section{Kind: "gpu"})
	if string(data) != `{"kind":"gpu"}` {
		t.Errorf("a full section is stored as %s", data)
	}
	if data, _ := json.Marshal(Template{Title: "a", Period: "7d"}); strings.Contains(string(data), "layout") {
		t.Errorf("a standard template is stored with a layout: %s", data)
	}
}

// A third is for the wide layout only; the layout is wide or absent; a
// section's environment has an id's form; a kind repeats once per environment.
func TestWideAndEnvironmentRules(t *testing.T) {
	wide := func(s ...Section) error {
		return CheckTemplate(Template{Title: "a", Period: "7d", Layout: Wide, Sections: s})
	}
	standard := func(s ...Section) error { return CheckTemplate(Template{Title: "a", Period: "7d", Sections: s}) }
	for _, kind := range Kinds {
		s := Section{Kind: kind, Width: Third}
		if kind == "metric" {
			s.Metric, s.View = "requests", "daily"
		}
		if err := wide(s); (kind == "litellm-spend") != (err != nil) {
			t.Errorf("%s third: %v", kind, err)
		}
		if err := standard(s); err == nil {
			t.Errorf("%s third in a standard template: accepted", kind)
		}
	}
	for _, layout := range []string{"Wide", "standard", "narrow", "wide\n", "<b>"} {
		if err := CheckTemplate(Template{Title: "a", Period: "7d", Layout: layout, Sections: []Section{{Kind: "gpu"}}}); err == nil || strings.Contains(err.Error(), layout) {
			t.Errorf("layout %q: %v", layout, err)
		}
	}
	for _, env := range []string{"Prod", "../x", "-a", "a b", strings.Repeat("a", 21), "prod\n"} {
		if err := standard(Section{Kind: "gpu", Environment: env}); err == nil || strings.Contains(err.Error(), env) {
			t.Errorf("environment %q: %v", env, err)
		}
	}
	twice := []Section{{Kind: "batch-daily"}, {Kind: "batch-daily", Environment: "prod"}, {Kind: "batch-daily", Environment: "prod2"}}
	if err := standard(twice...); err != nil {
		t.Errorf("one kind per environment: %v", err)
	}
	if err := standard(append(twice, Section{Kind: "batch-daily", Environment: "prod"})...); err == nil {
		t.Error("a kind twice for one environment: accepted")
	}
	tpl := Template{Sections: []Section{{Kind: "summary"}, {Kind: "gpu", Environment: "prod"}, {Kind: "inventory"}, {Kind: "problems", Environment: "uat"}, {Kind: "highlights", Environment: "prod"}}}
	if got := strings.Join(tpl.Environments(EnvIDs{Schedule: "prod2", Default: "prod2"}), ","); got != "prod2,prod,uat" {
		t.Errorf("environments %s", got)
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
	for _, env := range []string{"prod", "prod2", "a", "uat-1", strings.Repeat("a", 20)} {
		s := schedule()
		s.Environment = env
		if err := CheckSchedule(s, domains); err != nil {
			t.Errorf("environment %s: %v", env, err)
		}
	}
	if data, _ := json.Marshal(schedule()); strings.Contains(string(data), "environment") {
		t.Errorf("a default-environment schedule is stored with an environment: %s", data)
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
		"environment upper":  change(func(s *Schedule) { s.Environment = "Prod" }),
		"environment path":   change(func(s *Schedule) { s.Environment = "../prod" }),
		"environment long":   change(func(s *Schedule) { s.Environment = strings.Repeat("a", 21) }),
		"environment dash":   change(func(s *Schedule) { s.Environment = "-prod" }),
		"environment CRLF":   change(func(s *Schedule) { s.Environment = "prod\r\n" }),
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

// RepeatedKind resolves each section (its own environment; "@default", the
// default one; none, the schedule's) before comparing; metric sections repeat.
func TestRepeatedKindResolvesEnvironments(t *testing.T) {
	tpl := Template{Sections: []Section{{Kind: "gpu"}, {Kind: "metric", Metric: "rows", View: "total"}, {Kind: "metric", Metric: "rows", View: "total", Environment: "prod"},
		{Kind: "gpu", Environment: "prod"}}}
	for def, want := range map[string]int{"": 0, "prod2": 0, "prod": 4} {
		if got := tpl.RepeatedKind(EnvIDs{Schedule: def, Default: "prod2"}); got != want {
			t.Errorf("schedule environment %q: %d, want %d", def, got, want)
		}
	}
	// the comparison built-in: refused only when scheduled on the default environment
	cmp := Builtins["karsilastirma-batch-litellm"]
	for env, want := range map[string]int{"prod": 0, "uat": 0, "prod2": 6} {
		if got := cmp.RepeatedKind(EnvIDs{Schedule: env, Default: "prod2"}); got != want {
			t.Errorf("comparison on %q: %d, want %d", env, got, want)
		}
	}
}

// "@default" is the configured default environment, whatever the schedule's;
// it is no environment id, and a schedule may not name it.
func TestDefaultEnvironment(t *testing.T) {
	if EnvironmentID.MatchString(DefaultEnvironment) || ID.MatchString(DefaultEnvironment) {
		t.Fatal("@default is an id")
	}
	ids := EnvIDs{Schedule: "prod", Default: "prod2"}
	for env, want := range map[string]string{"": "prod", DefaultEnvironment: "prod2", "uat": "uat", "prod2": "prod2"} {
		if got := ids.Of(Section{Kind: "gpu", Environment: env}); got != want {
			t.Errorf("%q: %s, want %s", env, got, want)
		}
	}
	tpl := Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "gpu"}, {Kind: "gpu", Environment: DefaultEnvironment}, {Kind: "inventory", Environment: DefaultEnvironment}}}
	if err := CheckTemplate(tpl); err != nil {
		t.Errorf("two spellings: %v", err)
	}
	if got := strings.Join(tpl.Environments(ids), ","); got != "prod,prod2" {
		t.Errorf("environments %s", got)
	}
	tpl.Sections = append(tpl.Sections, Section{Kind: "inventory", Environment: DefaultEnvironment})
	if err := CheckTemplate(tpl); err == nil {
		t.Error("a kind twice for @default: accepted")
	}
	for _, env := range []string{"@Default", "@default ", "@prod", "@", "__proto__", "@default\n", "＠default"} {
		if err := CheckTemplate(Template{Title: "a", Period: "7d", Sections: []Section{{Kind: "gpu", Environment: env}}}); err == nil {
			t.Errorf("section environment %q: accepted", env)
		}
	}
	s := schedule()
	s.Environment = DefaultEnvironment
	if err := CheckSchedule(s, domains); err == nil {
		t.Error("a schedule on @default: accepted")
	}
}
