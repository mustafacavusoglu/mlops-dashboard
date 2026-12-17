// Package config loads every environment-specific setting from the process
// environment, which the Deployment fills from a ConfigMap (and an optional
// Secret). Nothing here has an in-code default: a missing key is a startup error.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // REPORT_TIMEZONE does not depend on the image's zone files

	"k8s.io/apimachinery/pkg/runtime/schema"
)

type Config struct {
	HTTPAddr string
	WebDir   string

	AzureRepoURL      string
	AzureRepoBranch   string
	AzureProjectsPath string
	// AzureValuesRepoURLTemplate is the repository of each project, with
	// {project} (the key in the project list) or {namespace} in it; the batch
	// jobs' input and output tables are read from AzureValuesPath there, on
	// AzureValuesBranch. An empty template turns this off.
	AzureValuesRepoURLTemplate string
	AzureValuesBranch          string
	AzureValuesPath            string
	// AzureValuesOtherBranches are further branches (environments) whose
	// values.yaml is read for every project, to show where each one is deployed.
	AzureValuesOtherBranches []string
	// AzureScreensPath is the shared screens JSON in the same repository; empty turns shared screens off.
	AzureScreensPath string
	// AccessFile is the YAML file that lists the OpenShift groups of viewers
	// and editors (mounted from a ConfigMap). Required: an app started without
	// it would be open to everyone by accident.
	AccessFile string
	// CustomMetrics lets the screens file define PromQL queries (CUSTOM_METRICS=on). Off unless set.
	CustomMetrics          bool
	AzureToken             string // optional, from Secret
	AzureTokenFile         string // optional, from Secret mount
	ProjectRefreshInterval time.Duration

	// NexusManifestURLTemplate contains {namespace} and {imageId} placeholders.
	NexusManifestURLTemplate string
	ImageCacheTTL            time.Duration
	RegistryCheckConcurrency int
	// RegistryCheckMethod is HEAD or GET: how the registry is asked for a manifest.
	RegistryCheckMethod string
	UpstreamTimeout     time.Duration

	Serving   ServingRules
	Resources Resources

	UIRefreshInterval time.Duration
	// ConsoleURL is the OpenShift web console the UI links resources to.
	ConsoleURL string

	// LiteLLM pages are optional: leave both empty to turn them off.
	LiteLLMURL       string
	LiteLLMMasterKey string // from Secret

	// ThanosURL turns on scaling history (plan vs actual replicas); empty turns it off.
	ThanosURL string

	// ReportTimezone is the zone whose calendar days the period report counts
	// in (REPORT_TIMEZONE, optional, UTC when empty).
	ReportTimezone *time.Location
	// ReportDataDir is the directory of the app's own volume where the period
	// report keeps its monthly figures (report.json). Empty: nothing is
	// written, and the report covers only what Thanos and LiteLLM still hold.
	ReportDataDir string

	// ManagerShowProblems lets the manager view show problems (lists, counts,
	// badges). The UI does the hiding; the server only reports the setting.
	ManagerShowProblems bool

	// ShareLinks turns on share links: editors make links that show a manager
	// page without login. On unless SHARE_LINKS=off; no link exists until an
	// editor makes one.
	ShareLinks bool
	// ShareLinkKey (SHARE_LINK_KEY, from Secret, optional) seals new links'
	// tokens so editors can show a link again; empty: a link is shown once.
	ShareLinkKey string
	// EmbedAllowedOrigins are the sites (exact https origins) that may show a
	// share page in a frame, e.g. https://app.powerbi.com. Empty: none.
	EmbedAllowedOrigins []string

	// Mail holds the scheduled e-mail reports' settings (MAIL_ENABLED and SMTP_*).
	Mail Mail
}

// Mail is how report e-mails leave: one SMTP server, one sender address and
// the recipient domains they may go to. Off unless MAIL_ENABLED=on; off, the
// other keys are not read.
type Mail struct {
	Enabled bool
	Host    string // SMTP_HOST: the only address mail is sent to
	Port    int    // SMTP_PORT, 587 when empty
	// TLS is starttls (the default), tls (TLS from the first byte, usually
	// port 465) or none (only with AllowPlain: an in-cluster relay).
	TLS        string
	AllowPlain bool
	From       string // SMTP_FROM: a bare address
	// AllowedDomains are the recipient domains (lower case); every recipient
	// must be in one of them.
	AllowedDomains []string
	// Username and Password (from the optional Secret) turn on SMTP AUTH; never logged.
	Username, Password string
}

// Mail TLS modes.
const (
	MailSTARTTLS = "starttls"
	MailTLS      = "tls"
	MailPlain    = "none"
)

// ServingRules classifies KServe InferenceServices by their ServingRuntime image.
type ServingRules struct {
	LLMImageKeywords []string
	MLImageKeywords  []string
	GPUResourceName  string
	// MIGResourcePrefix matches MIG slice resources; the rest of the name is the profile.
	MIGResourcePrefix string
	// GPUFullName is how a whole GPU is called on screen (e.g. "GH200").
	GPUFullName string
	// GPUShownProfiles limits the MIG profiles shown (e.g. "1g.20gb"); empty shows all.
	GPUShownProfiles []string
	// BatchMetricsNamespace, when set, is the only namespace whose series of
	// the batch metrics (mlops_batch_*) are read: that of the platform's
	// exporter. Empty reads them from anywhere.
	BatchMetricsNamespace string
}

// Resources holds the API group/version/resource of each watched CRD so that
// cluster-specific API versions are configured, not compiled in.
type Resources struct {
	CronWorkflows        schema.GroupVersionResource
	Workflows            schema.GroupVersionResource
	InferenceServices    schema.GroupVersionResource
	ServingRuntimes      schema.GroupVersionResource
	LLMInferenceServices schema.GroupVersionResource
	ScaledObjects        schema.GroupVersionResource // KEDA; skipped when not installed
}

func Load() (Config, error) {
	var e env
	cfg := Config{
		HTTPAddr:                   e.str("HTTP_ADDR"),
		WebDir:                     e.str("WEB_DIR"),
		AzureRepoURL:               e.str("AZURE_REPO_URL"),
		AzureRepoBranch:            e.str("AZURE_REPO_BRANCH"),
		AzureProjectsPath:          e.str("AZURE_PROJECTS_PATH"),
		AzureScreensPath:           strings.TrimSpace(os.Getenv("AZURE_SCREENS_PATH")),
		AzureValuesRepoURLTemplate: strings.TrimSpace(os.Getenv("AZURE_VALUES_REPO_URL_TEMPLATE")),
		AzureValuesBranch:          strings.TrimSpace(os.Getenv("AZURE_VALUES_BRANCH")),
		AzureValuesPath:            strings.TrimSpace(os.Getenv("AZURE_VALUES_PATH")),
		AzureValuesOtherBranches:   optionalList("AZURE_VALUES_OTHER_BRANCHES"),
		AccessFile:                 e.str("ACCESS_FILE"),
		CustomMetrics:              strings.EqualFold(strings.TrimSpace(os.Getenv("CUSTOM_METRICS")), "on"),
		AzureToken:                 strings.TrimSpace(os.Getenv("AZURE_TOKEN")),
		AzureTokenFile:             strings.TrimSpace(os.Getenv("AZURE_TOKEN_FILE")),
		ProjectRefreshInterval:     e.duration("PROJECT_REFRESH_INTERVAL"),
		NexusManifestURLTemplate:   e.str("NEXUS_MANIFEST_URL_TEMPLATE"),
		ImageCacheTTL:              e.duration("IMAGE_CACHE_TTL"),
		RegistryCheckConcurrency:   e.positiveInt("REGISTRY_CHECK_CONCURRENCY"),
		RegistryCheckMethod:        e.str("REGISTRY_CHECK_METHOD"),
		UpstreamTimeout:            e.duration("UPSTREAM_TIMEOUT"),
		Serving: ServingRules{
			LLMImageKeywords:  e.list("LLM_RUNTIME_IMAGE_KEYWORDS"),
			MLImageKeywords:   e.list("ML_RUNTIME_IMAGE_KEYWORDS"),
			GPUResourceName:   e.str("GPU_RESOURCE_NAME"),
			MIGResourcePrefix: e.str("MIG_RESOURCE_PREFIX"),
			// optional: a ConfigMap made for an older Template does not have them
			GPUFullName:           strings.TrimSpace(os.Getenv("GPU_FULL_NAME")),
			GPUShownProfiles:      optionalList("GPU_SHOWN_PROFILES"),
			BatchMetricsNamespace: strings.TrimSpace(os.Getenv("BATCH_METRICS_NAMESPACE")),
		},
		Resources: Resources{
			CronWorkflows:        e.resource("CRONWORKFLOW_RESOURCE"),
			Workflows:            e.resource("WORKFLOW_RESOURCE"),
			InferenceServices:    e.resource("INFERENCE_SERVICE_RESOURCE"),
			ServingRuntimes:      e.resource("SERVING_RUNTIME_RESOURCE"),
			LLMInferenceServices: e.resource("LLM_INFERENCE_SERVICE_RESOURCE"),
			ScaledObjects:        e.resource("SCALED_OBJECT_RESOURCE"),
		},
		UIRefreshInterval: e.duration("UI_REFRESH_INTERVAL"),
		ConsoleURL:        strings.TrimRight(e.str("OPENSHIFT_CONSOLE_URL"), "/"),
		LiteLLMURL:        strings.TrimRight(strings.TrimSpace(os.Getenv("LITELLM_URL")), "/"),
		LiteLLMMasterKey:  strings.TrimSpace(os.Getenv("LITELLM_MASTER_KEY")),
		ThanosURL:         strings.TrimRight(strings.TrimSpace(os.Getenv("THANOS_URL")), "/"),
	}
	// optional: a ConfigMap made for an older Template does not have them
	cfg.ReportTimezone = time.UTC
	if zone := strings.TrimSpace(os.Getenv("REPORT_TIMEZONE")); zone != "" {
		location, err := time.LoadLocation(zone)
		if err != nil || zone == "Local" {
			e.fail("REPORT_TIMEZONE must be an IANA time zone such as Europe/Istanbul, got %.50q", zone)
		} else {
			cfg.ReportTimezone = location
		}
	}
	cfg.ReportDataDir = strings.TrimSpace(os.Getenv("REPORT_DATA_DIR"))
	if dir := cfg.ReportDataDir; dir != "" && (!filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" || strings.ContainsAny(dir, "*?[\\")) {
		e.fail("REPORT_DATA_DIR must be a clean absolute directory path without * ? [ or \\, got %.110q", dir)
	}
	switch value := strings.TrimSpace(os.Getenv("MANAGER_SHOW_PROBLEMS")); value {
	case "", "on":
		cfg.ManagerShowProblems = true
	case "off":
	default:
		e.fail("MANAGER_SHOW_PROBLEMS must be on or off, got %.20q", value)
	}
	switch value := strings.TrimSpace(os.Getenv("SHARE_LINKS")); value {
	case "", "on":
		cfg.ShareLinks = true
	case "off":
	default:
		e.fail("SHARE_LINKS must be on or off, got %.20q", value)
	}
	// never in an error: only its length is checked
	cfg.ShareLinkKey = strings.TrimSpace(os.Getenv("SHARE_LINK_KEY"))
	if n := len(cfg.ShareLinkKey); n > 0 && n < minShareLinkKey {
		e.fail("SHARE_LINK_KEY must be at least %d characters (e.g. 32 random bytes in base64)", minShareLinkKey)
	}
	// they go into the Content-Security-Policy header: an exact origin and nothing else
	cfg.EmbedAllowedOrigins = optionalList("EMBED_ALLOWED_ORIGINS")
	for _, origin := range cfg.EmbedAllowedOrigins {
		if !validEmbedOrigin(origin) {
			e.fail("EMBED_ALLOWED_ORIGINS takes origins such as https://app.powerbi.com or https://*.powerbi.com (https, lower case, no path; a wildcard only as the first label, before at least two more that are not a public suffix such as co.uk or github.io), got %.110q", origin)
		}
	}
	if len(cfg.EmbedAllowedOrigins) > maxEmbedOrigins {
		e.fail("EMBED_ALLOWED_ORIGINS names at most %d origins", maxEmbedOrigins)
	}
	cfg.Mail = loadMail(&e)
	if (cfg.LiteLLMURL == "") != (cfg.LiteLLMMasterKey == "") {
		e.fail("LITELLM_URL and LITELLM_MASTER_KEY must be set together")
	}
	if cfg.RegistryCheckMethod != "" && cfg.RegistryCheckMethod != "HEAD" && cfg.RegistryCheckMethod != "GET" {
		e.fail("REGISTRY_CHECK_METHOD must be HEAD or GET")
	}
	if cfg.AzureValuesRepoURLTemplate != "" {
		if problem := valuesTemplateProblem(cfg.AzureValuesRepoURLTemplate, cfg.AzureRepoURL); problem != "" {
			e.fail("AZURE_VALUES_REPO_URL_TEMPLATE %s", problem)
		}
		if cfg.AzureValuesBranch == "" || cfg.AzureValuesPath == "" {
			e.fail("AZURE_VALUES_BRANCH and AZURE_VALUES_PATH must be set with AZURE_VALUES_REPO_URL_TEMPLATE")
		}
		for _, branch := range append([]string{cfg.AzureValuesBranch}, cfg.AzureValuesOtherBranches...) {
			if branch != "" && (!branchName.MatchString(branch) || strings.Contains(branch, "..") || strings.Contains(branch, "//")) {
				e.fail("AZURE_VALUES_BRANCH and AZURE_VALUES_OTHER_BRANCHES take branch names of letters, digits, '.', '_', '-' and '/' (at most 100), got %.110q", branch)
			}
		}
		if len(cfg.AzureValuesOtherBranches) > maxBranches {
			e.fail("AZURE_VALUES_OTHER_BRANCHES names at most %d branches", maxBranches)
		}
	}
	// Both are shown to every viewer: a plain, short name.
	if cfg.Serving.GPUFullName == "" {
		cfg.Serving.GPUFullName = "GPU" // the Template's default, for a ConfigMap without the key
	}
	if !screenName.MatchString(cfg.Serving.GPUFullName) {
		e.fail("GPU_FULL_NAME must be 1 to 40 letters, digits, spaces, '.', '_' or '-', got %.50q", cfg.Serving.GPUFullName)
	}
	// it goes into a PromQL label matcher
	if ns := cfg.Serving.BatchMetricsNamespace; ns != "" && !namespaceName.MatchString(ns) {
		e.fail("BATCH_METRICS_NAMESPACE must be a namespace name, got %.70q", ns)
	}
	for _, profile := range cfg.Serving.GPUShownProfiles {
		if !ValidMIGProfile(profile) {
			e.fail("GPU_SHOWN_PROFILES takes MIG profile names such as 1g.20gb, got %.50q", profile)
		}
	}
	if len(cfg.Serving.GPUShownProfiles) > maxProfiles {
		e.fail("GPU_SHOWN_PROFILES names at most %d profiles", maxProfiles)
	}
	// A shorter interval makes every open tab ask without pause.
	if cfg.UIRefreshInterval > 0 && cfg.UIRefreshInterval < time.Second {
		e.fail("UI_REFRESH_INTERVAL must be at least 1s")
	}
	// Resource links in the UI are built from it.
	if cfg.ConsoleURL != "" && !strings.HasPrefix(cfg.ConsoleURL, "https://") {
		e.fail("OPENSHIFT_CONSOLE_URL must start with https://")
	}
	// The ServiceAccount token is sent to Thanos, so never over cleartext.
	if cfg.ThanosURL != "" && !strings.HasPrefix(cfg.ThanosURL, "https://") {
		e.fail("THANOS_URL must start with https://")
	}
	for _, placeholder := range []string{"{namespace}", "{imageId}"} {
		if cfg.NexusManifestURLTemplate != "" && !strings.Contains(cfg.NexusManifestURLTemplate, placeholder) {
			e.fail("NEXUS_MANIFEST_URL_TEMPLATE must contain %s", placeholder)
		}
	}
	if err := e.err(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// env collects every missing or invalid key so one startup error lists them all.
type env struct {
	missing  []string
	problems []string
}

// repoNameLiteral is what may stand beside the placeholder in the repository name.
var repoNameLiteral = regexp.MustCompile(`^[A-Za-z0-9._-]*$`)

var (
	// branchName is a branch as it is written in the settings. It goes into a
	// request and a log line, so it holds nothing else: no space, no "..".
	branchName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._/-]{0,99}$`)
	screenName = regexp.MustCompile(`^[A-Za-z0-9._-][A-Za-z0-9 ._-]{0,39}$`)
	// a MIG profile as NVIDIA names it: 1g.20gb, 1c.3g.20gb, 1g.10gb+me (which
	// kube-state-metrics turns into 1g_10gb_me, read back as 1g.10gb.me)
	migProfile = regexp.MustCompile(`^([0-9]{1,2}c\.)?[0-9]{1,2}g\.[0-9]{1,4}gb([.+][a-z]{1,10})?$`)
	// embedOrigin is an https origin: lower-case DNS labels and an optional port, nothing else.
	embedOrigin = regexp.MustCompile(`^https://[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*(:[1-9][0-9]{0,4})?$`)
	// namespaceName is a Kubernetes namespace: a DNS label.
	namespaceName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// validEmbedOrigin: an https origin of ASCII DNS labels (an IDN as xn--) and,
// optionally, a port from 1 to 65535.
//
// A leading "*." (https://*.powerbi.com: every subdomain, as CSP frame-ancestors
// reads it) is allowed when at least two labels follow it, so a whole top-level
// domain (https://*.com) is never one, and those two are not a common public
// suffix (https://*.co.uk, https://*.github.io: every customer's site).
func validEmbedOrigin(origin string) bool {
	if rest, wild := strings.CutPrefix(origin, "https://*."); wild {
		host, _, _ := strings.Cut(rest, ":")
		return strings.Count(host, ".") >= 1 && !publicSuffix(host) && exactEmbedOrigin("https://"+rest)
	}
	return exactEmbedOrigin(origin)
}

// publicSuffix: a two-label host of the common public suffix forms, a country
// code under a generic second level (co.uk, com.tr) or a shared hosting domain.
// ponytail: not the Public Suffix List; the operator still names only domains
// the company controls or trusts. Use golang.org/x/net/publicsuffix if needed.
func publicSuffix(host string) bool {
	second, last, found := strings.Cut(host, ".")
	if !found || strings.Contains(last, ".") {
		return false
	}
	switch host {
	case "github.io", "gitlab.io", "azurewebsites.net", "cloudfront.net", "herokuapp.com", "appspot.com",
		"web.app", "firebaseapp.com", "netlify.app", "vercel.app", "pages.dev", "workers.dev":
		return true
	}
	switch second {
	case "co", "com", "org", "net", "gov", "edu", "ac", "gen", "biz", "ltd", "plc", "nic", "mil", "sch":
		return len(last) == 2
	}
	return false
}

// exactEmbedOrigin: an https origin without a wildcard.
func exactEmbedOrigin(origin string) bool {
	_, port, hasPort := strings.Cut(strings.TrimPrefix(origin, "https://"), ":")
	n, err := strconv.Atoi(port)
	return embedOrigin.MatchString(origin) && (!hasPort || err == nil && n <= 65535)
}

// ValidMIGProfile reports whether name can be a MIG profile name such as
// 1g.20gb: the rule for GPU_SHOWN_PROFILES, and for a profile name taken
// from a metric label before it is shown.
func ValidMIGProfile(name string) bool { return migProfile.MatchString(name) }

const (
	maxBranches = 10
	maxProfiles = 32
	// maxEmbedOrigins bounds EMBED_ALLOWED_ORIGINS
	maxEmbedOrigins = 10
	// minShareLinkKey is the shortest SHARE_LINK_KEY: about 190 bits in base64
	minShareLinkKey = 32
)

// optionalList is a comma list that may be missing: a key added after a
// release, which a ConfigMap made for an older Template does not have.
func optionalList(key string) []string {
	var items []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// valuesTemplateProblem says what is wrong with the template of the projects'
// repositories, or "". The Azure token is sent to these addresses, so they
// must be on the server of AZURE_REPO_URL; and a project chooses the
// repository name only, never the server, the organisation or one repository
// for all.
func valuesTemplateProblem(template, repoURL string) string {
	t, err := url.Parse(template)
	// no escape either: the placeholder is replaced in the address as it is written here
	if err != nil || t.Scheme != "https" || t.Host == "" || t.User != nil || strings.ContainsAny(template, `?#%\`) {
		return "must be an https Azure Repos repository URL without a user name, a query, a fragment, a % escape or a backslash"
	}
	if repo, err := url.Parse(repoURL); err != nil || !strings.EqualFold(t.Host, repo.Host) {
		return "must be on the same server as AZURE_REPO_URL"
	}
	before, name, found := strings.Cut(t.Path, "/_git/")
	literal := strings.NewReplacer("{project}", "", "{namespace}", "").Replace(name)
	switch {
	case !found || strings.ContainsAny(before, "{}"):
		return "must contain /_git/, with {project} or {namespace} only after it"
	case literal == name:
		return "must contain {project} or {namespace}"
	case !repoNameLiteral.MatchString(literal):
		return "must end in one repository name: {project} or {namespace}, with only letters, digits, '.', '_' and '-' beside it"
	}
	return ""
}

func (e *env) str(key string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		e.missing = append(e.missing, key)
	}
	return value
}

func (e *env) duration(key string) time.Duration {
	value := e.str(key)
	if value == "" {
		return 0
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		e.fail("%s must be a positive duration, got %q", key, value)
	}
	return d
}

func (e *env) positiveInt(key string) int {
	value := e.str(key)
	if value == "" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		e.fail("%s must be a positive integer, got %q", key, value)
	}
	return n
}

func (e *env) list(key string) []string {
	var items []string
	for _, item := range strings.Split(e.str(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// resource parses "group/version/resource"; the core group is written "/v1/pods".
func (e *env) resource(key string) schema.GroupVersionResource {
	value := e.str(key)
	if value == "" {
		return schema.GroupVersionResource{}
	}
	parts := strings.Split(value, "/")
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		e.fail("%s must look like group/version/resource, got %q", key, value)
		return schema.GroupVersionResource{}
	}
	return schema.GroupVersionResource{Group: parts[0], Version: parts[1], Resource: parts[2]}
}

func (e *env) fail(format string, args ...any) {
	e.problems = append(e.problems, fmt.Sprintf(format, args...))
}

func (e *env) err() error {
	var errs []error
	if len(e.missing) > 0 {
		errs = append(errs, fmt.Errorf("missing required settings: %s", strings.Join(e.missing, ", ")))
	}
	for _, problem := range e.problems {
		errs = append(errs, errors.New(problem))
	}
	return errors.Join(errs...)
}
