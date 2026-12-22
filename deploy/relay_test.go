package deploy

import (
	"os"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

type relayObject struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name        string            `json:"name"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	AutomountServiceAccountToken *bool `json:"automountServiceAccountToken"`
	Spec                         struct {
		Replicas *int `json:"replicas"`
		Template struct {
			Spec struct {
				AutomountServiceAccountToken *bool `json:"automountServiceAccountToken"`
				SecurityContext              struct {
					RunAsNonRoot   *bool `json:"runAsNonRoot"`
					SeccompProfile struct {
						Type string `json:"type"`
					} `json:"seccompProfile"`
				} `json:"securityContext"`
				Containers []struct {
					SecurityContext struct {
						RunAsNonRoot             *bool `json:"runAsNonRoot"`
						AllowPrivilegeEscalation *bool `json:"allowPrivilegeEscalation"`
						ReadOnlyRootFilesystem   *bool `json:"readOnlyRootFilesystem"`
						Capabilities             struct {
							Drop []string `json:"drop"`
						} `json:"capabilities"`
					} `json:"securityContext"`
					Resources struct {
						Requests map[string]string `json:"requests"`
						Limits   map[string]string `json:"limits"`
					} `json:"resources"`
					VolumeMounts []struct {
						Name     string `json:"name"`
						ReadOnly bool   `json:"readOnly"`
					} `json:"volumeMounts"`
				} `json:"containers"`
				Volumes []map[string]any `json:"volumes"`
			} `json:"spec"`
		} `json:"template"`
		TLS struct {
			Termination                   string `json:"termination"`
			InsecureEdgeTerminationPolicy string `json:"insecureEdgeTerminationPolicy"`
		} `json:"tls"`
		PolicyTypes []string `json:"policyTypes"`
		Ingress     []struct {
			From []struct {
				NamespaceSelector *struct {
					MatchLabels map[string]string `json:"matchLabels"`
				} `json:"namespaceSelector"`
				PodSelector any `json:"podSelector"`
				IPBlock     any `json:"ipBlock"`
			} `json:"from"`
			Ports []struct {
				Port int `json:"port"`
			} `json:"ports"`
		} `json:"ingress"`
	} `json:"spec"`
}

// The temporary API relay holds no credential and runs locked down: no
// ServiceAccount token, no role, only the cluster CA and its own serving
// certificate mounted read-only, the restricted SCC's settings, a reencrypt
// Route behind an IP allowlist, and only the router may reach it.
func TestTheRelayHoldsNoCredential(t *testing.T) {
	data, err := os.ReadFile("relay.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "serviceAccountToken:") || strings.Contains(string(data), "/var/run/secrets/kubernetes.io") {
		t.Error("the relay mounts a ServiceAccount token")
	}
	kinds := map[string]relayObject{}
	for _, doc := range strings.Split(string(data), "\n---\n") {
		var object relayObject
		if err := yaml.Unmarshal([]byte(doc), &object); err != nil {
			t.Fatal(err)
		}
		if _, dup := kinds[object.Kind]; dup {
			t.Errorf("two %s objects", object.Kind)
		}
		kinds[object.Kind] = object
	}
	for kind := range kinds {
		switch kind {
		case "ServiceAccount", "Deployment", "Service", "Route", "NetworkPolicy":
		default:
			t.Errorf("relay.example.yaml has a %s: the relay gets no role, binding, Secret or anything else", kind)
		}
	}
	if sa := kinds["ServiceAccount"]; sa.AutomountServiceAccountToken == nil || *sa.AutomountServiceAccountToken {
		t.Error("ServiceAccount: automountServiceAccountToken must be false")
	}

	deployment := kinds["Deployment"]
	pod := deployment.Spec.Template.Spec
	if deployment.Spec.Replicas == nil || *deployment.Spec.Replicas != 1 {
		t.Error("Deployment: one replica")
	}
	if pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken {
		t.Error("pod: automountServiceAccountToken must be false")
	}
	if pod.SecurityContext.RunAsNonRoot == nil || !*pod.SecurityContext.RunAsNonRoot || pod.SecurityContext.SeccompProfile.Type != "RuntimeDefault" {
		t.Error("pod: runAsNonRoot and seccomp RuntimeDefault")
	}
	if len(pod.Containers) != 1 {
		t.Fatalf("%d containers", len(pod.Containers))
	}
	c := pod.Containers[0]
	sc := c.SecurityContext
	if sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot || sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation ||
		sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem || len(sc.Capabilities.Drop) != 1 || sc.Capabilities.Drop[0] != "ALL" {
		t.Errorf("container securityContext %+v", sc)
	}
	if c.Resources.Requests["cpu"] == "" || c.Resources.Requests["memory"] == "" || c.Resources.Limits["cpu"] == "" || c.Resources.Limits["memory"] == "" {
		t.Error("container: requests and limits for cpu and memory")
	}
	for _, mount := range c.VolumeMounts {
		if !mount.ReadOnly {
			t.Errorf("volume %s is mounted writable", mount.Name)
		}
	}
	volumes := map[string]bool{}
	for _, volume := range pod.Volumes {
		volumes[volume["name"].(string)] = true
		switch volume["name"] {
		case "tls":
			if secret, _ := volume["secret"].(map[string]any); secret == nil || secret["secretName"] != "mlops-dashboard-relay-tls" || len(volume) != 2 {
				t.Errorf("tls volume %v: the serving certificate Secret only", volume)
			}
		case "kube-ca":
			sources, _ := volume["projected"].(map[string]any)["sources"].([]any)
			if len(sources) != 1 || len(volume) != 2 {
				t.Fatalf("kube-ca volume %v: one source", volume)
			}
			source := sources[0].(map[string]any)
			if configMap, _ := source["configMap"].(map[string]any); len(source) != 1 || configMap == nil || configMap["name"] != "kube-root-ca.crt" {
				t.Errorf("kube-ca volume source %v: the kube-root-ca.crt ConfigMap only", source)
			}
		default:
			t.Errorf("volume %v: only tls and kube-ca", volume)
		}
	}
	if !volumes["tls"] || !volumes["kube-ca"] {
		t.Errorf("volumes %v", volumes)
	}

	if kinds["Service"].Metadata.Annotations["service.beta.openshift.io/serving-cert-secret-name"] != "mlops-dashboard-relay-tls" {
		t.Error("Service: the serving certificate annotation names the tls volume's Secret")
	}
	route := kinds["Route"]
	if route.Spec.TLS.Termination != "reencrypt" || route.Spec.TLS.InsecureEdgeTerminationPolicy != "None" {
		t.Errorf("Route TLS %+v: reencrypt, no plain http", route.Spec.TLS)
	}
	if strings.TrimSpace(route.Metadata.Annotations["haproxy.router.openshift.io/ip_whitelist"]) == "" ||
		route.Metadata.Annotations["haproxy.router.openshift.io/rate-limit-connections"] != "true" {
		t.Errorf("Route annotations %v: an IP allowlist and a connection rate limit", route.Metadata.Annotations)
	}

	policy := kinds["NetworkPolicy"]
	if len(policy.Spec.PolicyTypes) != 1 || policy.Spec.PolicyTypes[0] != "Ingress" || len(policy.Spec.Ingress) != 1 {
		t.Fatalf("NetworkPolicy %+v", policy.Spec)
	}
	rule := policy.Spec.Ingress[0]
	router := false
	if len(rule.From) == 1 && rule.From[0].NamespaceSelector != nil {
		value, ok := rule.From[0].NamespaceSelector.MatchLabels["policy-group.network.openshift.io/ingress"]
		router = ok && value == "" && len(rule.From[0].NamespaceSelector.MatchLabels) == 1
	}
	if !router || rule.From[0].PodSelector != nil || rule.From[0].IPBlock != nil ||
		len(rule.Ports) != 1 || rule.Ports[0].Port != 8443 {
		t.Errorf("NetworkPolicy: ingress only from the router's namespaces to 8443, got %+v", rule)
	}

	// the relay's only upstream client is on the read-only transport
	source, err := os.ReadFile("../internal/relay/proxy.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "return readonly.Transport(t)") {
		t.Error("internal/relay's upstream transport is not readonly.Transport")
	}
}
