package config

import (
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

var validEnv = map[string]string{
	"HTTP_ADDR":                      ":8080",
	"WEB_DIR":                        "web/dist",
	"AZURE_REPO_URL":                 "https://dev.azure.com/example/project/_git/repo",
	"AZURE_REPO_BRANCH":              "main",
	"AZURE_PROJECTS_PATH":            "/projects.json",
	"PROJECT_REFRESH_INTERVAL":       "5m",
	"NEXUS_MANIFEST_URL_TEMPLATE":    "https://nexus.example.test/v2/mlops/app-{namespace}/manifests/{imageId}",
	"IMAGE_CACHE_TTL":                "24h",
	"REGISTRY_CHECK_CONCURRENCY":     "4",
	"REGISTRY_CHECK_METHOD":          "HEAD",
	"UPSTREAM_TIMEOUT":               "10s",
	"LLM_RUNTIME_IMAGE_KEYWORDS":     "vllm",
	"ML_RUNTIME_IMAGE_KEYWORDS":      "triton, tritonserver",
	"GPU_RESOURCE_NAME":              "nvidia.com/gpu",
	"MIG_RESOURCE_PREFIX":            "nvidia.com/mig-",
	"CRONWORKFLOW_RESOURCE":          "argoproj.io/v1alpha1/cronworkflows",
	"WORKFLOW_RESOURCE":              "argoproj.io/v1alpha1/workflows",
	"INFERENCE_SERVICE_RESOURCE":     "serving.kserve.io/v1beta1/inferenceservices",
	"SERVING_RUNTIME_RESOURCE":       "serving.kserve.io/v1alpha1/servingruntimes",
	"LLM_INFERENCE_SERVICE_RESOURCE": "serving.kserve.io/v1alpha1/llminferenceservices",
	"SCALED_OBJECT_RESOURCE":         "keda.sh/v1alpha1/scaledobjects",
	"UI_REFRESH_INTERVAL":            "30s",
	"OPENSHIFT_CONSOLE_URL":          "https://console.apps.example.test/",
	"ACCESS_FILE":                    "/etc/mlops-monitor/access/access.yaml",
}

func setEnv(t *testing.T, overrides map[string]string) {
	t.Helper()
	for key, value := range validEnv {
		t.Setenv(key, value)
	}
	for key, value := range overrides {
		t.Setenv(key, value)
	}
}

func TestLoadParsesConfigMapValues(t *testing.T) {
	setEnv(t, nil)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ImageCacheTTL != 24*time.Hour || cfg.UIRefreshInterval != 30*time.Second || cfg.RegistryCheckConcurrency != 4 {
		t.Fatalf("durations/ints = %s %s %d", cfg.ImageCacheTTL, cfg.UIRefreshInterval, cfg.RegistryCheckConcurrency)
	}
	if got := cfg.Serving.MLImageKeywords; len(got) != 2 || got[1] != "tritonserver" {
		t.Fatalf("ML keywords = %q", got)
	}
	want := schema.GroupVersionResource{Group: "serving.kserve.io", Version: "v1alpha1", Resource: "llminferenceservices"}
	if cfg.Resources.LLMInferenceServices != want {
		t.Fatalf("LLM resource = %v, want %v", cfg.Resources.LLMInferenceServices, want)
	}
}

func TestLoadReportsEveryMissingAndInvalidKey(t *testing.T) {
	setEnv(t, map[string]string{
		"NEXUS_MANIFEST_URL_TEMPLATE": "",
		"UI_REFRESH_INTERVAL":         "",
		"IMAGE_CACHE_TTL":             "-1h",
		"WORKFLOW_RESOURCE":           "workflows",
	})
	_, err := Load()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"NEXUS_MANIFEST_URL_TEMPLATE", "UI_REFRESH_INTERVAL", "IMAGE_CACHE_TTL", "WORKFLOW_RESOURCE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestLoadRequiresManifestTemplatePlaceholders(t *testing.T) {
	setEnv(t, map[string]string{"NEXUS_MANIFEST_URL_TEMPLATE": "https://nexus.example.test/{namespace}"})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "{imageId}") {
		t.Fatalf("error = %v, want missing {imageId}", err)
	}
}

func TestLoadLiteLLMIsOptionalButComesAsAPair(t *testing.T) {
	setEnv(t, map[string]string{"LITELLM_URL": "", "LITELLM_MASTER_KEY": ""})
	if _, err := Load(); err != nil {
		t.Fatalf("LiteLLM off: %v", err)
	}
	setEnv(t, map[string]string{"LITELLM_URL": "http://litellm:4000/", "LITELLM_MASTER_KEY": ""})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "LITELLM_MASTER_KEY") {
		t.Fatalf("URL without key: error = %v", err)
	}
	setEnv(t, map[string]string{"LITELLM_URL": "http://litellm:4000/", "LITELLM_MASTER_KEY": "sk-x"})
	cfg, err := Load()
	if err != nil || cfg.LiteLLMURL != "http://litellm:4000" {
		t.Fatalf("cfg.LiteLLMURL = %q, err = %v", cfg.LiteLLMURL, err)
	}
}

func TestValuesTemplateStaysOnTheServerAndNamesOneRepository(t *testing.T) {
	const repo = "https://dev.azure.com/ORG/PROJECT/_git/mlops-config"
	for _, template := range []string{
		"https://dev.azure.com/ORG/PROJECT/_git/{namespace}",
		"https://dev.azure.com/ORG/OTHER/_git/{project}",
		"https://DEV.azure.com/ORG/PROJECT/_git/app-{namespace}-values",
	} {
		if problem := valuesTemplateProblem(template, repo); problem != "" {
			t.Errorf("%s: %s", template, problem)
		}
	}
	for name, template := range map[string]string{
		"plain http":             "http://dev.azure.com/ORG/PROJECT/_git/{namespace}",
		"another server":         "https://evil.example/ORG/PROJECT/_git/{namespace}",
		"user name":              "https://dev.azure.com@evil.example/ORG/PROJECT/_git/{namespace}",
		"credentials":            "https://user:secret@dev.azure.com/ORG/PROJECT/_git/{namespace}",
		"another port":           "https://dev.azure.com:8443/ORG/PROJECT/_git/{namespace}",
		"query":                  "https://dev.azure.com/ORG/PROJECT/_git/{namespace}?version=GBmain",
		"fragment":               "https://dev.azure.com/ORG/PROJECT/_git/{namespace}#x",
		"no placeholder":         "https://dev.azure.com/ORG/PROJECT/_git/values",
		"one repository for all": "https://dev.azure.com/ORG/PROJECT/_git/shared/{project}",
		"path after the name":    "https://dev.azure.com/ORG/PROJECT/_git/{namespace}/sub",
		"project chooses org":    "https://dev.azure.com/{project}/PROJECT/_git/{namespace}",
		"project chooses host":   "https://{project}.azure.com/ORG/PROJECT/_git/{namespace}",
		"no _git":                "https://dev.azure.com/ORG/PROJECT/{namespace}",
		"unknown placeholder":    "https://dev.azure.com/ORG/PROJECT/_git/{team}-{namespace}",
		"escaped slash":          "https://dev.azure.com/ORG/PROJECT/_git/a%2F{namespace}",
		"escaped placeholder":    "https://dev.azure.com/ORG/PROJECT/_git/%7Bproject%7D",
		"backslash":              `https://dev.azure.com/OR\..\G/_git/{namespace}`,
		"space":                  "https://dev.azure.com/ORG/PROJECT/_git/a {namespace}",
	} {
		if valuesTemplateProblem(template, repo) == "" {
			t.Errorf("%s was accepted: %s", name, template)
		}
	}

	setEnv(t, map[string]string{"AZURE_VALUES_REPO_URL_TEMPLATE": "https://evil.example/ORG/PROJECT/_git/{namespace}", "AZURE_VALUES_BRANCH": "main", "AZURE_VALUES_PATH": "/values.yaml"})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "same server as AZURE_REPO_URL") {
		t.Fatalf("Load = %v", err)
	}
	server, _, _ := strings.Cut(strings.TrimPrefix(validEnv["AZURE_REPO_URL"], "https://"), "/")
	setEnv(t, map[string]string{"AZURE_VALUES_REPO_URL_TEMPLATE": "https://" + server + "/ORG/PROJECT/_git/{namespace}", "AZURE_VALUES_BRANCH": "", "AZURE_VALUES_PATH": ""})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AZURE_VALUES_BRANCH and AZURE_VALUES_PATH") {
		t.Fatalf("Load without branch and path = %v", err)
	}
}

// The three keys of 0.0.40 are optional, so a ConfigMap made for 0.0.39
// still starts the app; what they hold reaches a request, a log line or
// every viewer's screen, so it is held to plain names.
func TestNewKeysAreOptionalAndValidated(t *testing.T) {
	setEnv(t, nil)
	cfg, err := Load()
	if err != nil || cfg.Serving.GPUFullName != "GPU" || cfg.Serving.GPUShownProfiles != nil || cfg.AzureValuesOtherBranches != nil || cfg.Serving.BatchMetricsNamespace != "" || !cfg.ManagerShowProblems {
		t.Fatalf("without the new keys: %+v, %v", cfg.Serving, err)
	}
	server, _, _ := strings.Cut(strings.TrimPrefix(validEnv["AZURE_REPO_URL"], "https://"), "/")
	values := map[string]string{"AZURE_VALUES_REPO_URL_TEMPLATE": "https://" + server + "/ORG/PROJECT/_git/{namespace}", "AZURE_VALUES_BRANCH": "UAT", "AZURE_VALUES_PATH": "/values.yaml"}
	with := func(extra map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range values {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	setEnv(t, with(map[string]string{"AZURE_VALUES_OTHER_BRANCHES": " PROD, release/PROD2 ,", "GPU_FULL_NAME": "GH200", "GPU_SHOWN_PROFILES": "1g.20gb,2g.20gb,4g.40gb", "BATCH_METRICS_NAMESPACE": "mlops-metrics"}))
	cfg, err = Load()
	if err != nil || len(cfg.AzureValuesOtherBranches) != 2 || cfg.AzureValuesOtherBranches[1] != "release/PROD2" || cfg.Serving.GPUFullName != "GH200" || len(cfg.Serving.GPUShownProfiles) != 3 || cfg.Serving.BatchMetricsNamespace != "mlops-metrics" {
		t.Fatalf("with the new keys: %+v %+v, %v", cfg.AzureValuesOtherBranches, cfg.Serving, err)
	}
	for name, bad := range map[string]map[string]string{
		"branch with a space":         {"AZURE_VALUES_OTHER_BRANCHES": "PROD 2"},
		"branch going up":             {"AZURE_VALUES_OTHER_BRANCHES": "a/../b"},
		"branch with a query":         {"AZURE_VALUES_OTHER_BRANCHES": "PROD&x=1"},
		"branch with a new line":      {"AZURE_VALUES_BRANCH": "UAT\nforged"},
		"branch too long":             {"AZURE_VALUES_OTHER_BRANCHES": strings.Repeat("a", 101)},
		"too many branches":           {"AZURE_VALUES_OTHER_BRANCHES": strings.Repeat("b,", maxBranches+1)},
		"markup as the GPU name":      {"GPU_FULL_NAME": "<b>GH200</b>"},
		"profile with a space":        {"GPU_SHOWN_PROFILES": "1g 20gb"},
		"profile in capitals":         {"GPU_SHOWN_PROFILES": "1G.20GB"},
		"namespace as a matcher":      {"BATCH_METRICS_NAMESPACE": `a",namespace=~".*`},
		"namespace in capitals":       {"BATCH_METRICS_NAMESPACE": "Platform"},
		"problems neither on nor off": {"MANAGER_SHOW_PROBLEMS": "yes"},
		"profile as a regex":          {"GPU_SHOWN_PROFILES": ".*"},
	} {
		setEnv(t, with(bad))
		if _, err := Load(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestManagerProblemsAreShownUnlessTurnedOff(t *testing.T) {
	for value, want := range map[string]bool{"": true, "on": true, " off ": false} {
		setEnv(t, map[string]string{"MANAGER_SHOW_PROBLEMS": value})
		if cfg, err := Load(); err != nil || cfg.ManagerShowProblems != want {
			t.Errorf("%q: %v, %v", value, cfg.ManagerShowProblems, err)
		}
	}
}

// The report keys of 0.0.41 are optional too: without them days are UTC days
// and nothing is written.
func TestReportKeysAreOptionalAndValidated(t *testing.T) {
	setEnv(t, map[string]string{"REPORT_TIMEZONE": "", "REPORT_DATA_DIR": ""})
	cfg, err := Load()
	if err != nil || cfg.ReportTimezone != time.UTC || cfg.ReportDataDir != "" {
		t.Fatalf("without the keys: %v %q, %v", cfg.ReportTimezone, cfg.ReportDataDir, err)
	}
	setEnv(t, map[string]string{"REPORT_TIMEZONE": "Europe/Istanbul", "REPORT_DATA_DIR": "/var/lib/mlops-monitor/report"})
	cfg, err = Load()
	if err != nil || cfg.ReportTimezone.String() != "Europe/Istanbul" || cfg.ReportDataDir != "/var/lib/mlops-monitor/report" {
		t.Fatalf("with the keys: %v %q, %v", cfg.ReportTimezone, cfg.ReportDataDir, err)
	}
	for name, bad := range map[string]map[string]string{
		"unknown zone":     {"REPORT_TIMEZONE": "Europe/Nowhere"},
		"local zone":       {"REPORT_TIMEZONE": "Local"},
		"relative dir":     {"REPORT_DATA_DIR": "data/report"},
		"dir going up":     {"REPORT_DATA_DIR": "/var/lib/../etc"},
		"dir with a slash": {"REPORT_DATA_DIR": "/var/lib/report/"},
		"root as the dir":  {"REPORT_DATA_DIR": "/"},
		"glob in the dir":  {"REPORT_DATA_DIR": "/var/lib/rep*rt"},
		"class in the dir": {"REPORT_DATA_DIR": "/var/lib/[a]"},
	} {
		setEnv(t, bad)
		if _, err := Load(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Share links (0.0.48) are on unless SHARE_LINKS=off; the embedding origins
// go into a CSP header, so only exact https origins pass.
func TestShareKeysAreOptionalAndStrict(t *testing.T) {
	setEnv(t, map[string]string{"SHARE_LINKS": "", "EMBED_ALLOWED_ORIGINS": ""})
	cfg, err := Load()
	if err != nil || !cfg.ShareLinks || cfg.EmbedAllowedOrigins != nil {
		t.Fatalf("without the keys: %v %q, %v", cfg.ShareLinks, cfg.EmbedAllowedOrigins, err)
	}
	setEnv(t, map[string]string{"SHARE_LINKS": "off"})
	if cfg, err = Load(); err != nil || cfg.ShareLinks {
		t.Fatalf("off: %v, %v", cfg.ShareLinks, err)
	}
	setEnv(t, map[string]string{"SHARE_LINKS": "on", "EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com, https://bi.example.test:65535, https://xn--bak-iua.example.test"})
	cfg, err = Load()
	if err != nil || !cfg.ShareLinks || strings.Join(cfg.EmbedAllowedOrigins, " ") != "https://app.powerbi.com https://bi.example.test:65535 https://xn--bak-iua.example.test" {
		t.Fatalf("with the keys: %v %q, %v", cfg.ShareLinks, cfg.EmbedAllowedOrigins, err)
	}
	for _, bad := range []map[string]string{
		{"SHARE_LINKS": "yes"},
		{"EMBED_ALLOWED_ORIGINS": "http://app.powerbi.com"},
		{"EMBED_ALLOWED_ORIGINS": "https://*.powerbi.com"},
		{"EMBED_ALLOWED_ORIGINS": "*"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com/"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com/groups"},
		{"EMBED_ALLOWED_ORIGINS": "https://App.PowerBI.com"},
		{"EMBED_ALLOWED_ORIGINS": "https://user@app.powerbi.com"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com; script-src *"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com 'self'"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com?x=1"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com:0"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com:00"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com:65536"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com:99999"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com:"},
		{"EMBED_ALLOWED_ORIGINS": "https://bıçak.example.test"},
		{"EMBED_ALLOWED_ORIGINS": "https://app.powerbі.com"}, // Cyrillic і
		{"EMBED_ALLOWED_ORIGINS": "'none'"},
		{"EMBED_ALLOWED_ORIGINS": strings.Repeat("https://a.example.test,", 11)},
	} {
		setEnv(t, bad)
		if _, err := Load(); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// SHARE_LINK_KEY (0.0.49) is optional; when set it is at least 32 characters,
// and an error about it never holds the value.
func TestShareLinkKeyIsOptionalAndLongEnough(t *testing.T) {
	setEnv(t, map[string]string{"SHARE_LINK_KEY": ""})
	if cfg, err := Load(); err != nil || cfg.ShareLinkKey != "" {
		t.Fatalf("without the key: %q %v", cfg.ShareLinkKey, err)
	}
	key := strings.Repeat("k", 43)
	setEnv(t, map[string]string{"SHARE_LINK_KEY": " " + key + "\n"})
	if cfg, err := Load(); err != nil || cfg.ShareLinkKey != key {
		t.Fatalf("with a key: %v", err)
	}
	short := "kisa-anahtar-degeri-31-karakter"
	setEnv(t, map[string]string{"SHARE_LINK_KEY": short})
	if _, err := Load(); err == nil || strings.Contains(err.Error(), short) {
		t.Fatalf("a short key: %v", err)
	}
}
