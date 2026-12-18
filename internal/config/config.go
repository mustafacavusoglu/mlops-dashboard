// Package config loads every environment-specific setting from the process
// environment, which the Deployment fills from a ConfigMap (and an optional
// Secret). Nothing here has an in-code default: a missing key is a startup error.
package config

import (
	"time"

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

	// EnvironmentID and EnvironmentName name the cluster the pod runs in, the
	// local environment (ENVIRONMENT_ID, ENVIRONMENT_NAME; "local" and "Bu küme"
	// when empty).
	EnvironmentID, EnvironmentName string
	// EnvironmentsFile lists the other clusters the app reads (environments.yaml,
	// optional: empty or a missing file means the local one only), and
	// EnvironmentSecretsDir holds their tokens (internal/environments).
	EnvironmentsFile, EnvironmentSecretsDir string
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
