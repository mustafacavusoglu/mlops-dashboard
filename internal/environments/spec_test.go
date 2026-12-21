package environments

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"monitor/internal/config"
)

var localConfig = config.Config{EnvironmentID: "prod2", EnvironmentName: "Prod2 (UAT)",
	AzureValuesRepoURLTemplate: "https://dev.azure.com/ORG/PROJECT/_git/{namespace}"}

const example = `environments:
  - id: prod
    name: Prod
    apiURL: https://api.prod.sirket.example:6443/
    thanosURL: https://thanos-querier-openshift-monitoring.apps.prod.sirket.example
    litellmURL: https://litellm.apps.prod.sirket.example
    consoleURL: https://console-openshift-console.apps.prod.sirket.example
    valuesBranch: PROD
    editorsOnly: false
  - id: sandbox
    name: "Sandbox"
    apiURL: https://api.sandbox.sirket.example:6443
    valuesBranch: SANDBOX
    editorsOnly: true
`

func TestParseReadsTheExample(t *testing.T) {
	specs, err := Parse([]byte(example), localConfig)
	if err != nil {
		t.Fatal(err)
	}
	want := []Spec{
		{ID: "prod", Name: "Prod", APIURL: "https://api.prod.sirket.example:6443",
			ThanosURL:    "https://thanos-querier-openshift-monitoring.apps.prod.sirket.example",
			LiteLLMURL:   "https://litellm.apps.prod.sirket.example",
			ConsoleURL:   "https://console-openshift-console.apps.prod.sirket.example",
			ValuesBranch: "PROD"},
		{ID: "sandbox", Name: "Sandbox", APIURL: "https://api.sandbox.sirket.example:6443", ValuesBranch: "SANDBOX", EditorsOnly: true},
	}
	if fmt.Sprint(specs) != fmt.Sprint(want) {
		t.Fatalf("specs = %+v\nwant %+v", specs, want)
	}
	// the example in deploy/ is the one SETUP.md points to: it must stay valid
	data, err := os.ReadFile(filepath.Join("..", "..", "deploy", "environments.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if specs, err := Parse(data, localConfig); err != nil || len(specs) == 0 {
		t.Fatalf("deploy/environments.example.yaml: %v %v", specs, err)
	}
}

func TestParseEmptyListsNone(t *testing.T) {
	for _, data := range []string{"", "environments: []\n", "# nothing yet\n"} {
		if specs, err := Parse([]byte(data), localConfig); err != nil || len(specs) != 0 {
			t.Errorf("%q: %v %v", data, specs, err)
		}
	}
}

// Every rule of the file, each with the field its error must name.
func TestParseRefusesEveryRuleBreak(t *testing.T) {
	entry := func(lines ...string) string {
		fields := map[string]string{"id": "prod", "name": "Prod", "apiURL": "https://api.prod.sirket.example:6443", "valuesBranch": "PROD"}
		extra := []string{}
		for _, line := range lines {
			key, value, _ := strings.Cut(line, ": ")
			if _, known := fields[key]; known {
				fields[key] = value
			} else {
				extra = append(extra, line)
			}
		}
		out := "  - id: " + fields["id"] + "\n"
		for _, key := range []string{"name", "apiURL", "valuesBranch"} {
			if fields[key] != "-" {
				out += "    " + key + ": " + fields[key] + "\n"
			}
		}
		for _, line := range extra {
			out += "    " + line + "\n"
		}
		return out
	}
	cases := map[string]struct{ file, want string }{
		"unknown top-level key":   {"environments: []\nextra: 1\n", `unknown key "extra"`},
		"not a mapping":           {"- id: prod\n", `the file must be a mapping`},
		"environments not a list": {"environments: prod\n", `"environments" must be a list`},
		"unknown field":           {"environments:\n" + entry("token: abc"), `unknown field "token"`},
		"field written twice":     {"environments:\n" + entry("editorsOnly: true", "editorsOnly: false"), `written twice`},
		"list as a value":         {"environments:\n" + entry("thanosURL: [a]"), `thanosURL must be one value`},
		"bad id":                  {"environments:\n" + entry("id: Prod"), `environments[0]: id must be`},
		"long id":                 {"environments:\n" + entry("id: "+strings.Repeat("a", 21)), `id must be`},
		"dotted id":               {"environments:\n" + entry("id: ../x"), `id must be`},
		"local id":                {"environments:\n" + entry("id: prod2"), `(prod2): id is the local environment's`},
		"id twice":                {"environments:\n" + entry() + entry("name: Other"), `environments[1] (prod): id is listed twice`},
		"name twice":              {"environments:\n" + entry() + entry("id: other"), `(other): name is another environment's`},
		"local name":              {"environments:\n" + entry("name: Prod2 (UAT)"), `name is another environment's`},
		"no name":                 {"environments:\n" + entry("name: -"), `(prod): name must be`},
		"long name":               {"environments:\n" + entry("name: "+strings.Repeat("x", 41)), `name must be`},
		"no apiURL":               {"environments:\n" + entry("apiURL: -"), `environments[0] (prod): apiURL is required, or thanosURL`},
		"bad apiURL, metrics":     {"environments:\n" + entry("apiURL: http://api.prod.sirket.example:6443", "thanosURL: https://thanos.apps.prod.sirket.example"), `apiURL must be https`},
		"http apiURL":             {"environments:\n" + entry("apiURL: http://api.prod.sirket.example:6443"), `apiURL must be https`},
		"apiURL with path":        {"environments:\n" + entry("apiURL: https://api.prod.sirket.example:6443/k8s"), `apiURL must be https`},
		"apiURL with user":        {"environments:\n" + entry("apiURL: https://admin@api.prod.sirket.example"), `apiURL must be https`},
		"apiURL with query":       {"environments:\n" + entry("apiURL: https://api.prod.sirket.example?x=1"), `apiURL must be https`},
		"apiURL bad port":         {"environments:\n" + entry("apiURL: https://api.prod.sirket.example:70000"), `apiURL must be https`},
		"http thanosURL":          {"environments:\n" + entry("thanosURL: http://thanos.apps.prod.sirket.example"), `thanosURL must be an https address`},
		"http litellmURL":         {"environments:\n" + entry("litellmURL: http://litellm:4000"), `litellmURL must be an https address`},
		"consoleURL with query":   {"environments:\n" + entry("consoleURL: https://console.apps.prod.sirket.example/?a=b"), `consoleURL must be an https address`},
		"no valuesBranch":         {"environments:\n" + entry("valuesBranch: -"), `valuesBranch is required`},
		"bad valuesBranch":        {"environments:\n" + entry("valuesBranch: a..b"), `valuesBranch takes a branch name`},
		"editorsOnly yes":         {"environments:\n" + entry("editorsOnly: yes"), `editorsOnly must be true or false`},
		"alias":                   {"environments:\n  - &a {id: prod}\n  - *a\n", `alias`},
	}
	for name, c := range cases {
		_, err := Parse([]byte(c.file), localConfig)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %q", name, err, c.want)
		}
	}
	var many strings.Builder
	many.WriteString("environments:\n")
	for i := range MaxRemote + 1 {
		many.WriteString(entry(fmt.Sprintf("id: e%d", i), fmt.Sprintf("name: E%d", i)))
	}
	if _, err := Parse([]byte(many.String()), localConfig); err == nil || !strings.Contains(err.Error(), "at most 8 environments") {
		t.Errorf("9 environments: %v", err)
	}
}

// Without the values.yaml template, valuesBranch is optional (and unused).
func TestValuesBranchIsOptionalWithoutValues(t *testing.T) {
	cfg := localConfig
	cfg.AzureValuesRepoURLTemplate = ""
	specs, err := Parse([]byte("environments:\n  - id: prod\n    name: Prod\n    apiURL: https://api.prod.sirket.example:6443\n"), cfg)
	if err != nil || len(specs) != 1 || specs[0].ValuesBranch != "" {
		t.Fatalf("%+v %v", specs, err)
	}
}

func TestReadFileIsOptional(t *testing.T) {
	if specs, err := ReadFile("", localConfig); err != nil || specs != nil {
		t.Fatalf("no path: %v %v", specs, err)
	}
	dir := t.TempDir()
	if specs, err := ReadFile(filepath.Join(dir, "environments.yaml"), localConfig); err != nil || specs != nil {
		t.Fatalf("no file (the optional ConfigMap is absent): %v %v", specs, err)
	}
	path := filepath.Join(dir, "environments.yaml")
	if err := os.WriteFile(path, []byte("environments:\n  - id: Prod\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(path, localConfig); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("a bad file: %v", err)
	}
}

// One environment may reach its API server and Thanos on one host: its own
// token goes there either way.
func TestParseAllowsOneEnvironmentItsOwnHostTwice(t *testing.T) {
	cfg := localConfig
	cfg.AzureValuesRepoURLTemplate = ""
	file := "environments:\n  - id: prod\n    name: Prod\n    apiURL: https://api.prod.sirket.example:6443\n    thanosURL: https://API.prod.sirket.example:6443/thanos\n"
	if specs, err := Parse([]byte(file), cfg); err != nil || len(specs) != 1 {
		t.Fatalf("%v %v", specs, err)
	}
}

// 0.0.55-console: an entry without apiURL but with thanosURL is metrics-only;
// its URLs still claim their hosts (O3), and its token is still required.
func TestParseReadsAMetricsOnlyEnvironment(t *testing.T) {
	file := "environments:\n  - id: dr\n    name: DR\n    thanosURL: https://thanos.apps.dr.sirket.example\n    litellmURL: https://litellm.apps.dr.sirket.example\n    valuesBranch: DR\n" +
		"  - id: prod\n    name: Prod\n    apiURL: https://api.prod.sirket.example:6443\n    valuesBranch: PROD\n"
	specs, err := Parse([]byte(file), localConfig)
	if err != nil || len(specs) != 2 {
		t.Fatalf("%+v %v", specs, err)
	}
	if !specs[0].MetricsOnly || specs[0].APIURL != "" || specs[1].MetricsOnly {
		t.Fatalf("metrics-only is %v (apiURL %q), prod %v", specs[0].MetricsOnly, specs[0].APIURL, specs[1].MetricsOnly)
	}
	// a metrics-only environment's Thanos on another one's host is refused
	shared := "environments:\n  - id: prod\n    name: Prod\n    apiURL: https://api.prod.sirket.example:6443\n    valuesBranch: PROD\n" +
		"  - id: dr\n    name: DR\n    thanosURL: https://api.prod.sirket.example:6443/x\n    valuesBranch: DR\n"
	if _, err := Parse([]byte(shared), localConfig); err == nil || !strings.Contains(err.Error(), "environments[1] (dr): thanosURL has the host of environment prod") {
		t.Errorf("a shared host: %v", err)
	}
	// valuesBranch stays required, so the file stays valid for 0.0.55 once apiURL is added
	noBranch := "environments:\n  - id: dr\n    name: DR\n    thanosURL: https://thanos.apps.dr.sirket.example\n"
	if _, err := Parse([]byte(noBranch), localConfig); err == nil || !strings.Contains(err.Error(), "(dr): valuesBranch is required") {
		t.Errorf("no valuesBranch: %v", err)
	}
	dir := t.TempDir()
	if _, err := ReadCredentials(dir, specs[0]); err == nil || !strings.Contains(err.Error(), "dr.token") {
		t.Errorf("a metrics-only environment without a token: %v", err)
	}
}
