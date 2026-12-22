package relay

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

// Resource is one custom resource the app watches cluster-wide. Only its
// version can be configured: the group and the resource are fixed here, so a
// setting cannot turn the relay into a path to anything else.
type Resource struct {
	Key, Group, Version, Resource string
}

// DefaultResources are the app's watched custom resources with the versions
// of deploy/install.example.yaml (the *_RESOURCE settings; a test keeps the
// two the same). Pods and namespaces are core and always allowed.
func DefaultResources() []Resource {
	return []Resource{
		{"CRONWORKFLOW_RESOURCE", "argoproj.io", "v1alpha1", "cronworkflows"},
		{"WORKFLOW_RESOURCE", "argoproj.io", "v1alpha1", "workflows"},
		{"INFERENCE_SERVICE_RESOURCE", "serving.kserve.io", "v1beta1", "inferenceservices"},
		{"SERVING_RUNTIME_RESOURCE", "serving.kserve.io", "v1alpha1", "servingruntimes"},
		{"LLM_INFERENCE_SERVICE_RESOURCE", "serving.kserve.io", "v1alpha1", "llminferenceservices"},
		{"SCALED_OBJECT_RESOURCE", "keda.sh", "v1alpha1", "scaledobjects"},
	}
}

var version = regexp.MustCompile(`^v[1-9][0-9]*((alpha|beta)[1-9][0-9]*)?$`)

// ResourcesFromEnv reads the same keys as the app ("group/version/resource",
// e.g. CRONWORKFLOW_RESOURCE=argoproj.io/v1alpha1/cronworkflows); an empty key
// keeps the default. A value naming another group or resource is an error.
func ResourcesFromEnv(getenv func(string) string) ([]Resource, error) {
	resources := DefaultResources()
	for i, r := range resources {
		value := strings.TrimSpace(getenv(r.Key))
		if value == "" {
			continue
		}
		parts := strings.Split(value, "/")
		if len(parts) != 3 || parts[0] != r.Group || parts[2] != r.Resource || !version.MatchString(parts[1]) {
			return nil, fmt.Errorf("%s must be %s/<version>/%s with a version such as v1 or v1beta1, got %.80q", r.Key, r.Group, r.Resource, value)
		}
		resources[i].Version = parts[1]
	}
	return resources, nil
}

// kind is what an allowed path is: discovery (no query) or a collection
// (list and watch, with the list query parameters).
type kind int

const (
	refused kind = iota
	discovery
	collection
)

// Rules are the exact paths the relay forwards. Every path is compared
// whole and as sent: no cleaning, no decoding, no prefix match.
type Rules struct {
	exact map[string]kind
}

func NewRules(resources []Resource) Rules {
	exact := map[string]kind{
		"/version": discovery, "/api": discovery, "/apis": discovery, "/api/v1": discovery,
		"/api/v1/namespaces": collection,
	}
	for _, r := range resources {
		exact["/apis/"+r.Group] = discovery
		exact["/apis/"+r.Group+"/"+r.Version] = discovery
		exact["/apis/"+r.Group+"/"+r.Version+"/"+r.Resource] = collection
	}
	return Rules{exact: exact}
}

// podsPath is the pod watcher's per-namespace list and watch; the namespace
// is a DNS-1123 label, so nothing in it can be a separator or an escape.
var podsPath = regexp.MustCompile(`^/api/v1/namespaces/([a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?)/pods$`)

const podsPattern = "/api/v1/namespaces/{namespace}/pods"

// match is the kind of path and the pattern logged for it (the path itself
// for a fixed path, podsPattern for a namespace's pods: no namespace is logged).
func (r Rules) match(path string) (kind, string) {
	if k, ok := r.exact[path]; ok {
		return k, path
	}
	if podsPath.MatchString(path) {
		return collection, podsPattern
	}
	return refused, ""
}

// listParams are the query parameters client-go sends on a list or a watch
// (metav1.ListOptions) and "timeout", which client-go adds to every request
// of a client with a timeout (the app's discovery client). Nothing else.
var listParams = map[string]bool{
	"watch": true, "resourceVersion": true, "resourceVersionMatch": true, "allowWatchBookmarks": true,
	"timeoutSeconds": true, "limit": true, "continue": true, "labelSelector": true, "fieldSelector": true,
	"sendInitialEvents": true, "timeout": true,
}

// maxQuery bounds the raw query string; selectors and continue tokens fit well inside.
const maxQuery = 8 << 10

// checkQuery parses raw for a path of kind k: discovery takes "timeout" only,
// a collection the list parameters; each at most once. It returns the
// canonical query to forward and whether the request is a watch.
func checkQuery(k kind, raw string) (string, bool, error) {
	if len(raw) > maxQuery {
		return "", false, fmt.Errorf("query too long")
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "", false, fmt.Errorf("query does not parse")
	}
	for key, list := range values {
		if !listParams[key] || (k == discovery && key != "timeout") {
			return "", false, fmt.Errorf("query parameter %.40q is not allowed here", key)
		}
		if len(list) != 1 {
			return "", false, fmt.Errorf("query parameter %.40q is repeated", key)
		}
	}
	// The API server takes every value but "false" and "0" as a watch, ""
	// too: a value is either one of these four or refused, never guessed.
	watch := false
	switch value, present := values["watch"]; {
	case !present:
	case value[0] == "true" || value[0] == "1":
		watch = true
	case value[0] == "false" || value[0] == "0":
	default:
		return "", false, fmt.Errorf("watch must be true or false")
	}
	return values.Encode(), watch, nil
}

// ParseSources reads RELAY_ALLOWED_SOURCES: IPs and CIDRs separated by
// whitespace, the Route's ip_whitelist format. Empty, an unparsable token
// or a prefix wider than /8 (IPv4) or /32 (IPv6) is an error: the relay does
// not start. An IPv4-mapped IPv6 address or prefix (::ffff:a.b.c.d[/N]) is
// read as its IPv4 form (a.b.c.d[/N-96]): allowedSource unmaps every address.
func ParseSources(value string) ([]netip.Prefix, error) {
	var sources []netip.Prefix
	for _, field := range strings.Fields(value) {
		prefix, err := netip.ParsePrefix(field)
		if err != nil {
			addr, addrErr := netip.ParseAddr(field)
			if addrErr != nil || addr.Zone() != "" {
				return nil, fmt.Errorf("RELAY_ALLOWED_SOURCES: %.60q is neither an IP nor a CIDR", field)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		if addr := prefix.Addr(); addr.Is4In6() {
			if prefix.Bits() < 96 {
				return nil, fmt.Errorf("RELAY_ALLOWED_SOURCES: %s is an IPv4-mapped prefix shorter than /96", field)
			}
			prefix = netip.PrefixFrom(addr.Unmap(), prefix.Bits()-96)
		}
		minimum := 32
		if prefix.Addr().Is4() {
			minimum = 8
		}
		if prefix.Bits() < minimum {
			return nil, fmt.Errorf("RELAY_ALLOWED_SOURCES: %s is wider than /%d: an allowlist that wide is a mistake", field, minimum)
		}
		sources = append(sources, prefix.Masked())
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("RELAY_ALLOWED_SOURCES is empty: set the app cluster's egress (or NAT) addresses, the Route's ip_whitelist")
	}
	return sources, nil
}
