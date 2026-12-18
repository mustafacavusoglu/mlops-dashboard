package config

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // REPORT_TIMEZONE does not depend on the image's zone files
)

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
	loadEnvironment(&e, &cfg)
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
			if branch != "" && !ValidBranch(branch) {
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
