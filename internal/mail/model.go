// Package mail builds and sends the scheduled report e-mails: the templates
// editors design and the schedules that send them (kept in mail.json by
// internal/pages), the Outlook-safe rendering, and the SMTP client. Mail goes
// to one server (SMTP_HOST:SMTP_PORT) and only to the recipient domains of
// MAIL_ALLOWED_DOMAINS; it carries what a viewer sees, never more.
package mail

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"monitor/internal/config"
	"monitor/internal/report"
)

// Limits of the stored templates and schedules.
const (
	MaxTemplates  = 30
	MaxSections   = 20
	MaxSchedules  = 30
	MaxRecipients = 50
	MaxSubject    = 120
	MaxTitle      = 80
	// MaxTextBytes also bounds a subject and a title in bytes: Q-encoded, 200
	// bytes stay within a few short header lines whatever the characters
	MaxTextBytes = 200
	MaxLimit     = 20
	DefaultLimit = 5
)

// ID is the form of a template or schedule id.
var ID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Periods a template covers, in days.
var Periods = map[string]int{"1d": 1, "7d": 7, "14d": 14, "30d": 30}

// Kinds are the section kinds, in the order the editor offers them.
var Kinds = []string{"summary", "highlights", "batch-daily", "batch-models", "batch-health", "llm-daily", "llm-models",
	"llm-latency", "litellm-spend", "gpu", "inventory", "problems", "metric"}

// limited are the kinds that take a limit (top N); a metric section takes one
// with its model views only.
var limited = []string{"batch-models", "batch-health", "llm-models", "llm-latency", "litellm-spend"}

// Views are the views a kind can take, its default (the view when absent)
// first; the other kinds take none.
var Views = map[string][]string{
	"batch-daily": {"columns", "table"}, "llm-daily": {"columns", "table"},
	"batch-models": {"bars", "table"}, "llm-models": {"bars", "table"}, "litellm-spend": {"bars", "table"},
	"metric": {"total", "daily", "daily-table", "models", "models-table"},
}

// Metrics are the report figures a metric section can show.
var Metrics = []string{report.Rows, report.Requests, report.Tokens, report.Spend, report.GatewayRequests, report.GatewayTokens,
	report.GPUUtilization, report.GPUAllocation}

// averages are the metrics that are means (0-100 %) of the cluster, with no models.
var averages = []string{report.GPUUtilization, report.GPUAllocation}

// modelViews are a metric section's views by model, which take a limit.
var modelViews = []string{"models", "models-table"}

// Section is one block of a template. View, Metric, Width and Environment are
// left out when empty, so a template stored before they existed is written back the same.
type Section struct {
	Kind   string `json:"kind"`
	Limit  int    `json:"limit,omitempty"`
	View   string `json:"view,omitempty"`
	Metric string `json:"metric,omitempty"`
	// Width "half" or (wide layout only) "third": beside the next sections of
	// the same width (layout.go); absent: across the mail.
	Width string `json:"width,omitempty"`
	// Environment is the id of the environment whose data the section shows;
	// absent: the schedule's; DefaultEnvironment: the configured default one,
	// whatever the schedule's (EnvIDs.Of). internal/pages checks that an id is listed.
	Environment string `json:"environment,omitempty"`
}

// The widths a section may name; absent is the full width.
const (
	Half  = "half"
	Third = "third" // the wide layout only
)

// Wide is the one layout a template may name: a mail 960 px wide; absent is
// the standard 640 px.
const Wide = "wide"

// fullOnly are the kinds that never fit half the mail: litellm-spend shows a
// day chart with four figures beside it and a table of five columns.
var fullOnly = []string{"litellm-spend"}

// Template is what a mail shows: a title, a period and its sections.
type Template struct {
	ID     string `json:"id,omitempty"` // filled in answers only, never stored
	Title  string `json:"title"`
	Period string `json:"period"`
	// Layout "wide": 960 px, thirds allowed; absent: 640 px.
	Layout   string    `json:"layout,omitempty"`
	Sections []Section `json:"sections"`
	Builtin  bool      `json:"builtin,omitempty"` // answers only
	// Description and Suggest: a built-in's purpose and suggested schedule,
	// in answers only (builtins.go); a stored template carries neither.
	Description string   `json:"description,omitempty"`
	Suggest     *Suggest `json:"suggest,omitempty"`
}

// Schedule sends a template to recipients daily or weekly at a local time.
// LastSent, LastError and UpdatedAt are kept by the server; a body's are ignored.
type Schedule struct {
	ID         string   `json:"id,omitempty"` // answers only
	Template   string   `json:"template"`
	Frequency  string   `json:"frequency"`         // daily, weekly
	Weekday    int      `json:"weekday,omitempty"` // 1 (Monday) to 7, weekly only
	Time       string   `json:"time"`              // HH:MM, REPORT_TIMEZONE
	Recipients []string `json:"recipients"`
	Enabled    bool     `json:"enabled"`
	Subject    string   `json:"subject,omitempty"`
	// Environment is the id of the environment (cluster) whose data it sends;
	// absent: the default environment. internal/pages checks that it exists.
	Environment string     `json:"environment,omitempty"`
	LastSent    *time.Time `json:"lastSent,omitempty"`
	LastError   string     `json:"lastError,omitempty"`
	// UpdatedAt is when an editor last saved it: a slot before it is not sent,
	// so a schedule saved at 15:00 for 09:00 does not go out at once.
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// Book is mail.json, in REPORT_DATA_DIR beside pages.json.
type Book struct {
	Templates map[string]Template `json:"templates"`
	Schedules map[string]Schedule `json:"schedules"`
}

// Text accepts printable text of min to max characters: no control or
// format characters, so no CR or LF can reach a header or a log line.
func Text(s string, min, max int) bool {
	if n := utf8.RuneCountInString(s); n < min || n > max || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

// CheckTemplate applies the template rules. Every kind but metric is in a
// template once at most per environment (so Prod's batch can stand above
// UAT's); metric sections repeat.
func CheckTemplate(t Template) error {
	switch {
	case !Text(t.Title, 1, MaxTitle) || len(t.Title) > MaxTextBytes:
		return fmt.Errorf("title must be 1 to %d characters and at most %d bytes, without control characters", MaxTitle, MaxTextBytes)
	case Periods[t.Period] == 0:
		return errors.New("period must be 1d, 7d, 14d or 30d")
	case t.Layout != "" && t.Layout != Wide:
		return errors.New("layout must be wide or left out")
	case len(t.Sections) == 0 || len(t.Sections) > MaxSections:
		return fmt.Errorf("a template has 1 to %d sections", MaxSections)
	}
	for i, s := range t.Sections {
		if !slices.Contains(Kinds, s.Kind) {
			return fmt.Errorf("section %d: unknown kind %.30q", i+1, s.Kind)
		}
		if err := checkView(s); err != nil {
			return fmt.Errorf("section %d: %w", i+1, err)
		}
		if err := checkWidth(s, t.Layout); err != nil {
			return fmt.Errorf("section %d: %w", i+1, err)
		}
		if s.Environment != "" && s.Environment != DefaultEnvironment && !EnvironmentID.MatchString(s.Environment) {
			return fmt.Errorf("section %d: environment must be an environment id or %s", i+1, DefaultEnvironment)
		}
		if s.Kind == "metric" {
			continue // checkView checked its metric and limit
		}
		if slices.ContainsFunc(t.Sections[:i], func(o Section) bool { return o.Kind == s.Kind && o.Environment == s.Environment }) {
			return fmt.Errorf("section %d: its kind is in the template already for this environment; only metric sections repeat", i+1)
		}
		if s.Limit != 0 && (!slices.Contains(limited, s.Kind) || s.Limit < 1 || s.Limit > MaxLimit) {
			return fmt.Errorf("section %d: a limit (1 to %d) applies to %s only", i+1, MaxLimit, strings.Join(limited, ", "))
		}
	}
	return nil
}

// checkView applies the view rules of a section, and a metric section's
// metric and limit rules. The errors never repeat the values.
func checkView(s Section) error {
	views := Views[s.Kind]
	switch {
	case s.View != "" && views == nil:
		return fmt.Errorf("%s takes no view", s.Kind)
	case s.View != "" && !slices.Contains(views, s.View):
		return fmt.Errorf("the view of %s must be one of %s", s.Kind, strings.Join(views, ", "))
	case s.Kind != "metric" && s.Metric != "":
		return errors.New("only a metric section takes a metric")
	case s.Kind != "metric":
		return nil
	case !slices.Contains(Metrics, s.Metric):
		return fmt.Errorf("metric must be one of %s", strings.Join(Metrics, ", "))
	case s.View == "":
		return fmt.Errorf("a metric section needs a view: %s", strings.Join(views, ", "))
	case slices.Contains(modelViews, s.View) && slices.Contains(averages, s.Metric):
		return fmt.Errorf("%s is a cluster-wide average with no models: use total, daily or daily-table", s.Metric)
	case s.Limit != 0 && (!slices.Contains(modelViews, s.View) || s.Limit < 1 || s.Limit > MaxLimit):
		return fmt.Errorf("a metric section takes a limit (1 to %d) with the models and models-table views only", MaxLimit)
	}
	return nil
}

// checkWidth: absent, or half (or, in the wide layout, third) on a kind that
// fits half a standard mail; a third of the wide one is as wide. A day chart
// of more than 7 days is drawn wider all the same (layout.go).
func checkWidth(s Section, layout string) error {
	switch {
	case s.Width == "":
		return nil
	case s.Width != Half && s.Width != Third:
		return errors.New("width must be half, third or left out")
	case s.Width == Third && layout != Wide:
		return errors.New("a third of the mail needs the wide layout")
	case slices.Contains(fullOnly, s.Kind):
		return fmt.Errorf("%s is too wide for half the mail", s.Kind)
	}
	return nil
}

// DefaultEnvironment is a section's environment that means the configured
// default (local) environment, not the schedule's: so a template scheduled on
// Prod can set Prod beside the default one (karsilastirma-batch-litellm). It is
// no environment id ("@" is outside EnvironmentID), and a schedule may not name it.
const DefaultEnvironment = "@default"

// EnvIDs are the two environments a section may stand for without naming an
// id: Schedule, the schedule's (a section naming none), and Default, the
// configured default (a section naming DefaultEnvironment).
type EnvIDs struct{ Schedule, Default string }

// Of is the id of the environment whose data section s shows.
func (e EnvIDs) Of(s Section) string {
	switch s.Environment {
	case "":
		return e.Schedule
	case DefaultEnvironment:
		return e.Default
	}
	return s.Environment
}

// Environments are the ids of the environments t's mail shows, each once, in
// the order its sections name them, each resolved (EnvIDs.Of).
func (t Template) Environments(e EnvIDs) []string {
	var out []string
	for _, s := range t.Sections {
		if id := e.Of(s); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// RepeatedKind is the place (from 1) of the first section whose kind, metric
// aside, is in t already for the environment both resolve to (EnvIDs.Of); 0
// when none. CheckTemplate holds the rule for the ids as written;
// internal/pages for the environments they resolve to.
func (t Template) RepeatedKind(e EnvIDs) int {
	for i, s := range t.Sections {
		env := e.Of(s)
		if s.Kind != "metric" && slices.ContainsFunc(t.Sections[:i], func(o Section) bool { return o.Kind == s.Kind && e.Of(o) == env }) {
			return i + 1
		}
	}
	return 0
}

// EnvironmentID is the form of an environment id (internal/environments
// lists the ones that exist).
var EnvironmentID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,19}$`)

// clock is HH:MM, 00:00 to 23:59.
var clock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// CheckSchedule applies the schedule rules; every recipient must be a bare
// address in one of domains (nil: any domain, for a stored file).
func CheckSchedule(s Schedule, domains []string) error {
	switch {
	case s.Frequency != "daily" && s.Frequency != "weekly":
		return errors.New("frequency must be daily or weekly")
	case s.Frequency == "weekly" && (s.Weekday < 1 || s.Weekday > 7):
		return errors.New("weekday must be 1 (Monday) to 7 (Sunday)")
	case s.Frequency == "daily" && s.Weekday != 0:
		return errors.New("a daily schedule has no weekday")
	case !clock.MatchString(s.Time):
		return errors.New("time must be HH:MM")
	case len(s.Recipients) == 0 || len(s.Recipients) > MaxRecipients:
		return fmt.Errorf("a schedule has 1 to %d recipients", MaxRecipients)
	case !Text(s.Subject, 0, MaxSubject) || len(s.Subject) > MaxTextBytes:
		return fmt.Errorf("subject must be at most %d characters and %d bytes, without line breaks or control characters", MaxSubject, MaxTextBytes)
	case !ID.MatchString(s.Template):
		return errors.New("template must be a template id")
	case s.Environment != "" && !EnvironmentID.MatchString(s.Environment):
		return errors.New("environment must be an environment id")
	}
	for i, r := range s.Recipients {
		if err := CheckRecipient(r, domains); err != nil {
			return fmt.Errorf("recipient %d: %w", i+1, err)
		}
		if slices.Contains(s.Recipients[:i], r) {
			return fmt.Errorf("recipient %d is listed twice", i+1)
		}
	}
	return nil
}

// CheckRecipient: a bare address whose domain is one of domains exactly (a
// subdomain is another domain; nil domains: any). The error never repeats the address.
func CheckRecipient(address string, domains []string) error {
	if !config.BareAddress(address) || address != strings.ToLower(address) {
		return errors.New("not one bare lower-case e-mail address")
	}
	_, domain, _ := strings.Cut(address, "@")
	if domains != nil && !slices.Contains(domains, domain) {
		return errors.New("its domain is not in MAIL_ALLOWED_DOMAINS")
	}
	return nil
}

// Lookup finds a template: a built-in or one of book's.
func (b Book) Lookup(id string) (Template, bool) {
	if t, ok := Builtins[id]; ok {
		t.ID, t.Builtin = id, true
		return t, true
	}
	t, ok := b.Templates[id]
	t.ID = id
	return t, ok
}

// Check applies every rule to a stored book but the recipient domains: a
// domain taken out of MAIL_ALLOWED_DOMAINS stops a stored schedule when it
// would send (the sender checks every recipient again), not the whole file.
func (b Book) Check() error {
	if len(b.Templates) > MaxTemplates {
		return fmt.Errorf("at most %d templates", MaxTemplates)
	}
	if len(b.Schedules) > MaxSchedules {
		return fmt.Errorf("at most %d schedules", MaxSchedules)
	}
	for id, t := range b.Templates {
		if !ID.MatchString(id) || Builtins[id].Title != "" {
			return fmt.Errorf("template id %.50q is not allowed", id)
		}
		if t.ID != "" || t.Builtin || t.Description != "" || t.Suggest != nil {
			return fmt.Errorf("template %s: id, builtin, description and suggest are not stored", id)
		}
		if err := CheckTemplate(t); err != nil {
			return fmt.Errorf("template %s: %w", id, err)
		}
	}
	for id, s := range b.Schedules {
		if !ID.MatchString(id) || s.ID != "" {
			return fmt.Errorf("schedule id %.50q is not allowed", id)
		}
		if err := CheckSchedule(s, nil); err != nil {
			return fmt.Errorf("schedule %s: %w", id, err)
		}
		if _, ok := b.Lookup(s.Template); !ok {
			return fmt.Errorf("schedule %s: no template %.50q", id, s.Template)
		}
		if !Text(s.LastError, 0, 200) {
			return fmt.Errorf("schedule %s: lastError is not plain text", id)
		}
	}
	return nil
}
