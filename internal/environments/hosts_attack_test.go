package environments

import (
	"strings"
	"testing"

	"monitor/internal/config"
)

// Adversarial: the file is written by hand, one entry copied from another.
// A thanosURL (or apiURL) left pointing at another environment's host makes
// the app send THIS environment's long-lived token to THAT host, in the
// clear inside TLS, on every query, forever: a prod token to the UAT
// cluster's Thanos, or a remote token to the local THANOS_URL. Nothing in
// Parse notices. "Token sent only to its own host" should be checked where
// the hosts are first known: two environments may not share an API server
// or Thanos host, and a remote one may not use the local environment's.
func TestParseRefusesAHostSharedBetweenEnvironments(t *testing.T) {
	cfg := config.Config{EnvironmentID: "prod2", EnvironmentName: "Prod2 (UAT)",
		ThanosURL: "https://thanos-querier-openshift-monitoring.apps.prod2.sirket.example"}
	for name, file := range map[string]string{
		"thanos of another entry": `environments:
  - id: prod
    name: Prod
    apiURL: https://api.prod.sirket.example:6443
    thanosURL: https://thanos-querier-openshift-monitoring.apps.prod.sirket.example
  - id: uat
    name: UAT
    apiURL: https://api.uat.sirket.example:6443
    thanosURL: https://thanos-querier-openshift-monitoring.apps.prod.sirket.example
`,
		"api server of another entry": `environments:
  - id: prod
    name: Prod
    apiURL: https://api.prod.sirket.example:6443
  - id: prod-copy
    name: Prod Copy
    apiURL: https://API.prod.sirket.example:6443/
`,
		"the local thanos": `environments:
  - id: prod
    name: Prod
    apiURL: https://api.prod.sirket.example:6443
    thanosURL: https://thanos-querier-openshift-monitoring.apps.prod2.sirket.example
`,
		"api server used as another's thanos": `environments:
  - id: prod
    name: Prod
    apiURL: https://api.prod.sirket.example:6443
  - id: uat
    name: UAT
    apiURL: https://api.uat.sirket.example:6443
    thanosURL: https://api.prod.sirket.example:6443
`,
	} {
		specs, err := Parse([]byte(file), cfg)
		if err == nil {
			t.Errorf("%s: accepted, the second environment's token would go to the first's host: %+v", name, specs)
		} else if strings.Contains(err.Error(), "sirket.example") {
			t.Errorf("%s: the error quotes a value: %v", name, err)
		}
	}
}

// The temporary API relay (docs/relay.md) is a Route on the remote cluster's
// apps domain, beside its Thanos Route: two hosts of the same environment,
// which the host check (O3) allows.
func TestParseAcceptsARelayRouteBesideThanos(t *testing.T) {
	cfg := config.Config{EnvironmentID: "prod2", EnvironmentName: "Prod2 (UAT)",
		ThanosURL: "https://thanos-querier-openshift-monitoring.apps.prod2.sirket.example"}
	specs, err := Parse([]byte(`environments:
  - id: prod
    name: Prod
    apiURL: https://mlops-dashboard-relay-mlops-apps.apps.prod.sirket.example
    thanosURL: https://thanos-querier-openshift-monitoring.apps.prod.sirket.example
`), cfg)
	if err != nil || len(specs) != 1 {
		t.Fatalf("relay apiURL beside thanosURL refused: %v", err)
	}
}
