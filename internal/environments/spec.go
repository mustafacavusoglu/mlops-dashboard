// Package environments lets the app read more than one OpenShift cluster.
// An environment is one cluster seen read-only: the local one the pod runs
// in, and up to MaxRemote others listed in environments.yaml, each reached
// with its own ServiceAccount token. Each environment has its own watchers,
// Thanos, LiteLLM, values.yaml branch, scaling history and period report;
// the project list, screens, access roles, pages and mail are shared.
//
// This package reads the file and the token Secret (spec.go, secrets.go),
// builds and starts each environment (build.go), and routes a request's
// ?env=<id> to its environment (set.go).
package environments

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"monitor/internal/config"
	"monitor/internal/yamlsafe"
)

// MaxRemote bounds the environments of the file: each adds watchers and
// pollers, and memory, to one pod.
const MaxRemote = 8

const (
	maxFile  = 64 << 10
	maxNodes = 1000
)

// Spec is one environment as configured. The local environment has no
// APIURL: it is the cluster the pod runs in. A remote environment without
// APIURL is metrics-only (0.0.55-console): read from its Thanos (and
// LiteLLM) only, its Kubernetes API is never reached.
type Spec struct {
	ID, Name     string
	APIURL       string // https://host[:port], no path; "" for the local environment and a metrics-only one
	MetricsOnly  bool   // a remote environment without apiURL: no Kubernetes client, no watchers
	ThanosURL    string // optional, https
	LiteLLMURL   string // optional, https for a remote environment
	ConsoleURL   string // optional, https
	ValuesBranch string // the projects' values.yaml branch of this environment
	EditorsOnly  bool   // managers and viewers never see it
}

// Local is the environment the pod runs in, as config.Load read it.
func Local(cfg config.Config) Spec {
	return Spec{ID: cfg.EnvironmentID, Name: cfg.EnvironmentName, ThanosURL: cfg.ThanosURL, LiteLLMURL: cfg.LiteLLMURL,
		ConsoleURL: cfg.ConsoleURL, ValuesBranch: cfg.AzureValuesBranch}
}

// ReadFile reads the environments file at path; a path that is empty or a
// file that does not exist (the optional ConfigMap is not there) lists none.
func ReadFile(path string, cfg config.Config) ([]Spec, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("environments file: %w", err)
	}
	specs, err := Parse(data, cfg)
	if err != nil {
		return nil, fmt.Errorf("environments file %s: %w", path, err)
	}
	return specs, nil
}

// fields are the keys an entry may have; any other is an error.
var fields = map[string]bool{"id": true, "name": true, "apiURL": true, "thanosURL": true, "litellmURL": true,
	"consoleURL": true, "valuesBranch": true, "editorsOnly": true}

// Parse reads environments.yaml strictly: one key "environments", a list of
// at most MaxRemote entries of the fields above. An error names the entry
// and the field, never a value other than the id.
func Parse(data []byte, cfg config.Config) ([]Spec, error) {
	root, err := yamlsafe.Parse(data, maxFile, maxNodes)
	if err != nil || root == nil {
		return nil, err
	}
	file, err := yamlsafe.Map(root)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, errors.New(`the file must be a mapping with the key "environments"`)
	}
	for key := range file {
		if key != "environments" {
			return nil, fmt.Errorf(`unknown key %.40q: only "environments" is read`, key)
		}
	}
	items, ok := yamlsafe.List(file["environments"])
	if !ok {
		return nil, errors.New(`"environments" must be a list ("- id: ..." entries, or [] for none)`)
	}
	if len(items) > MaxRemote {
		return nil, fmt.Errorf("at most %d environments can be listed, got %d", MaxRemote, len(items))
	}
	specs := make([]Spec, 0, len(items))
	ids := map[string]bool{cfg.EnvironmentID: true}
	names := map[string]bool{cfg.EnvironmentName: true}
	// the hosts each environment's token goes to; the local Thanos gets the pod's own
	hosts := map[string]string{}
	if host := hostKey(cfg.ThanosURL); host != "" {
		hosts[host] = cfg.EnvironmentID
	}
	for i, item := range items {
		spec, err := parseEntry(item, cfg)
		if err != nil {
			return nil, fmt.Errorf("environments[%d]%s: %w", i, label(spec.ID), err)
		}
		switch {
		case spec.ID == cfg.EnvironmentID:
			return nil, fmt.Errorf("environments[%d]%s: id is the local environment's (ENVIRONMENT_ID)", i, label(spec.ID))
		case ids[spec.ID]:
			return nil, fmt.Errorf("environments[%d]%s: id is listed twice", i, label(spec.ID))
		case names[spec.Name]:
			return nil, fmt.Errorf("environments[%d]%s: name is another environment's (ENVIRONMENT_NAME or an entry above)", i, label(spec.ID))
		}
		if err := claimHosts(hosts, spec); err != nil {
			return nil, fmt.Errorf("environments[%d]%s: %w", i, label(spec.ID), err)
		}
		ids[spec.ID], names[spec.Name] = true, true
		specs = append(specs, spec)
	}
	return specs, nil
}

// claimHosts records the hosts spec's token goes to (apiURL, thanosURL) in
// hosts, by owner. A host another environment owns, the local THANOS_URL's
// included, is an error: a copied line would send this environment's token
// there on every query. The error names fields and ids, never an address.
func claimHosts(hosts map[string]string, spec Spec) error {
	for _, field := range []struct{ key, url string }{{"apiURL", spec.APIURL}, {"thanosURL", spec.ThanosURL}} {
		host := hostKey(field.url)
		if host == "" {
			continue
		}
		if owner, taken := hosts[host]; taken && owner != spec.ID {
			return fmt.Errorf("%s has the host of environment %s: its token would be sent there", field.key, owner)
		}
		hosts[host] = spec.ID
	}
	return nil
}

// hostKey is an address's host and port (443 when not written), lower-case; "" for none.
func hostKey(raw string) string {
	u, err := url.Parse(raw)
	if raw == "" || err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return strings.ToLower(u.Hostname()) + ":" + port
}

// label is " (<id>)" for an error once the id is known to be valid.
func label(id string) string {
	if id == "" {
		return ""
	}
	return " (" + id + ")"
}

// parseEntry reads one entry; the id it returns is set only when valid.
func parseEntry(item *yamlsafe.Node, cfg config.Config) (Spec, error) {
	entry, err := yamlsafe.Map(item)
	if err != nil {
		return Spec{}, err
	}
	if entry == nil {
		return Spec{}, errors.New("must be a mapping of id, name, apiURL and the optional fields")
	}
	text := map[string]string{}
	for key, value := range entry {
		if !fields[key] {
			return Spec{}, fmt.Errorf("unknown field %.40q (fields: id, name, apiURL, thanosURL, litellmURL, consoleURL, valuesBranch, editorsOnly)", key)
		}
		written, ok := yamlsafe.Text(value)
		if !ok {
			return Spec{}, fmt.Errorf(`%s must be one value (write "" for none), not a list or a mapping`, key)
		}
		text[key] = strings.TrimSpace(written)
	}
	var spec Spec
	if id := text["id"]; !config.ValidEnvironmentID(id) {
		return Spec{}, errors.New("id must be 1 to 20 lower-case letters, digits or '-' (not first)")
	} else {
		spec.ID = id
	}
	if spec.Name = text["name"]; !config.ValidEnvironmentName(spec.Name) {
		return spec, errors.New("name must be 1 to 40 printable characters")
	}
	var ok bool
	if spec.APIURL, ok = httpsURL(text["apiURL"], false); !ok {
		return spec, errors.New("apiURL must be https://host[:port] without a path, query or user name")
	}
	for _, field := range []struct {
		key   string
		value *string
	}{{"thanosURL", &spec.ThanosURL}, {"litellmURL", &spec.LiteLLMURL}, {"consoleURL", &spec.ConsoleURL}} {
		if *field.value, ok = httpsURL(text[field.key], true); !ok {
			// http is refused: the environment's token or LiteLLM key would cross networks in clear text
			return spec, fmt.Errorf("%s must be an https address without a query or user name", field.key)
		}
	}
	// 0.0.55-console: without apiURL the environment is read from its Thanos only
	if spec.MetricsOnly = spec.APIURL == ""; spec.MetricsOnly && spec.ThanosURL == "" {
		return spec, errors.New("apiURL is required, or thanosURL for a metrics-only environment (both are empty)")
	}
	spec.ValuesBranch = text["valuesBranch"]
	switch {
	case spec.ValuesBranch == "" && cfg.AzureValuesRepoURLTemplate != "":
		return spec, errors.New("valuesBranch is required while AZURE_VALUES_REPO_URL_TEMPLATE is set")
	case spec.ValuesBranch != "" && !config.ValidBranch(spec.ValuesBranch):
		return spec, errors.New("valuesBranch takes a branch name of letters, digits, '.', '_', '-' and '/' (at most 100)")
	}
	switch text["editorsOnly"] {
	case "", "false":
	case "true":
		spec.EditorsOnly = true
	default:
		return spec, errors.New("editorsOnly must be true or false")
	}
	return spec, nil
}

// httpsURL checks an optional address: "" stays "", anything else must be
// https with a host and an optional valid port, without user name, query or
// fragment (and without a path unless path). A trailing "/" is dropped.
func httpsURL(raw string, path bool) (string, bool) {
	if raw == "" {
		return "", true
	}
	raw = strings.TrimRight(raw, "/")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.Opaque != "" || strings.ContainsAny(raw, " \\#?@%") || (!path && u.Path != "") {
		return "", false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return "", false
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", false
	}
	return raw, true
}
