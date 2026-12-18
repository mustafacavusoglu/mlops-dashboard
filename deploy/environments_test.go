package deploy

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"monitor/internal/config"
	"monitor/internal/environments"

	"sigs.k8s.io/yaml"
)

// The example SETUP.md's Adım 8 copies goes through the app's own parser
// and secret reader: four environments, LiteLLM on some only, one editors-only.
func TestTheEnvironmentsExampleParses(t *testing.T) {
	data, err := os.ReadFile("environments.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{EnvironmentID: "prod2", EnvironmentName: "Prod2 (UAT)",
		AzureValuesRepoURLTemplate: "https://dev.azure.com/ORG/PROJECT/_git/{namespace}"}
	specs, err := environments.Parse(data, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	secrets := t.TempDir()
	for _, spec := range specs {
		got = append(got, fmt.Sprintf("%s litellm=%t editorsOnly=%t", spec.ID, spec.LiteLLMURL != "", spec.EditorsOnly))
		files := []string{spec.ID + ".token"}
		if spec.LiteLLMURL != "" {
			files = append(files, spec.ID+".litellm-key")
		}
		for _, name := range files {
			if err := os.WriteFile(filepath.Join(secrets, name), []byte("stub\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := environments.ReadCredentials(secrets, spec); err != nil {
			t.Errorf("%s: %v", spec.ID, err)
		}
	}
	want := []string{"prod litellm=true editorsOnly=false", "prod3 litellm=false editorsOnly=false",
		"sandbox litellm=false editorsOnly=true", "dr litellm=true editorsOnly=false"}
	if !slices.Equal(got, want) {
		t.Errorf("the example lists %q, want %q", got, want)
	}
}

// rule is an RBAC rule as both files write it.
type rule struct {
	APIGroups []string `json:"apiGroups"`
	Resources []string `json:"resources"`
	Verbs     []string `json:"verbs"`
}

// The other environments' list and tokens reach the dashboard container
// only, read-only, from an optional ConfigMap and an optional Secret: an
// install without them starts as before, reading its own cluster.
func TestEnvironmentMountsAreReadOnlyAndOptional(t *testing.T) {
	template, err := os.ReadFile("openshift.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Objects []struct {
			Kind string            `json:"kind"`
			Data map[string]string `json:"data"`
			Spec struct {
				Template struct {
					Spec struct {
						Containers []struct {
							Name         string `json:"name"`
							VolumeMounts []struct {
								Name      string `json:"name"`
								MountPath string `json:"mountPath"`
								ReadOnly  bool   `json:"readOnly"`
							} `json:"volumeMounts"`
						} `json:"containers"`
						Volumes []struct {
							Name      string `json:"name"`
							ConfigMap *struct {
								Name     string `json:"name"`
								Optional bool   `json:"optional"`
							} `json:"configMap"`
							Secret *struct {
								SecretName  string `json:"secretName"`
								Optional    bool   `json:"optional"`
								DefaultMode *int   `json:"defaultMode"`
							} `json:"secret"`
						} `json:"volumes"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"objects"`
	}
	if err := yaml.Unmarshal(template, &parsed); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"environments": "/etc/mlops/environments", "environment-secrets": "/etc/mlops/environment-secrets"}
	mounted, volumes := map[string]bool{}, 0
	for _, object := range parsed.Objects {
		switch object.Kind {
		case "ConfigMap":
			if object.Data["ENVIRONMENTS_FILE"] != want["environments"]+"/environments.yaml" || object.Data["ENVIRONMENT_SECRETS_DIR"] != want["environment-secrets"] {
				t.Errorf("ConfigMap: ENVIRONMENTS_FILE = %q, ENVIRONMENT_SECRETS_DIR = %q", object.Data["ENVIRONMENTS_FILE"], object.Data["ENVIRONMENT_SECRETS_DIR"])
			}
		case "Deployment":
			pod := object.Spec.Template.Spec
			for _, volume := range pod.Volumes {
				switch volume.Name {
				case "environments":
					volumes++
					if volume.ConfigMap == nil || !volume.ConfigMap.Optional || volume.ConfigMap.Name != "${APP_NAME}-environments" {
						t.Errorf("volume environments: %+v, want the optional ConfigMap ${APP_NAME}-environments", volume.ConfigMap)
					}
				case "environment-secrets":
					volumes++
					if volume.Secret == nil || !volume.Secret.Optional || volume.Secret.SecretName != "${ENVIRONMENTS_SECRET_NAME}" {
						t.Errorf("volume environment-secrets: %+v, want the optional Secret ${ENVIRONMENTS_SECRET_NAME}", volume.Secret)
					} else if volume.Secret.DefaultMode == nil || *volume.Secret.DefaultMode != 0o440 {
						t.Errorf("volume environment-secrets: defaultMode %v, want 0440 (the tokens readable by owner and group only)", volume.Secret.DefaultMode)
					}
				}
			}
			for _, container := range pod.Containers {
				for _, mount := range container.VolumeMounts {
					path, ours := want[mount.Name]
					if !ours {
						continue
					}
					if container.Name != "dashboard" || mount.MountPath != path || !mount.ReadOnly {
						t.Errorf("%s mounts %s at %s (read-only %t); only the dashboard, at %s, read-only", container.Name, mount.Name, mount.MountPath, mount.ReadOnly, path)
					}
					mounted[mount.Name] = true
				}
			}
		}
	}
	if volumes != 2 || len(mounted) != 2 {
		t.Errorf("%d environment volumes, mounted %v: want both", volumes, mounted)
	}
}

// The account an admin makes in a remote cluster reads exactly what the app
// reads in its own cluster (list and watch of the same resources) and the
// metrics (cluster-monitoring-view), and nothing else.
func TestTheRemoteReaderOnlyReads(t *testing.T) {
	template, err := os.ReadFile("openshift.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var local struct {
		Objects []struct {
			Kind  string `json:"kind"`
			Rules []rule `json:"rules"`
		} `json:"objects"`
	}
	if err := yaml.Unmarshal(template, &local); err != nil {
		t.Fatal(err)
	}
	var localRules []rule
	for _, object := range local.Objects {
		if object.Kind == "ClusterRole" {
			localRules = object.Rules
		}
	}
	reader, err := os.ReadFile("remote-reader.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	var roleName string
	var bound []string
	for i, doc := range strings.Split(string(reader), "\n---\n") {
		var object struct {
			Kind     string `json:"kind"`
			Type     string `json:"type"`
			Metadata struct {
				Name        string            `json:"name"`
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
			Rules    []rule `json:"rules"`
			Subjects []struct {
				Kind, Name, Namespace string
			} `json:"subjects"`
			RoleRef struct {
				Kind string `json:"kind"`
				Name string `json:"name"`
			} `json:"roleRef"`
		}
		if err := yaml.Unmarshal([]byte(doc), &object); err != nil {
			t.Fatalf("document %d: %v", i, err)
		}
		kinds = append(kinds, object.Kind)
		switch object.Kind {
		case "ClusterRole":
			roleName = object.Metadata.Name
			for _, r := range object.Rules {
				for _, verb := range r.Verbs {
					if verb != "get" && verb != "list" && verb != "watch" {
						t.Errorf("the remote reader's ClusterRole grants %q; only get, list and watch", verb)
					}
				}
			}
			if fmt.Sprint(object.Rules) != fmt.Sprint(localRules) {
				t.Errorf("the remote reader's rules %v differ from the local ClusterRole's %v", object.Rules, localRules)
			}
		case "ClusterRoleBinding":
			bound = append(bound, object.RoleRef.Name)
			if len(object.Subjects) != 1 || object.Subjects[0].Kind != "ServiceAccount" || object.Subjects[0].Name != "mlops-dashboard-reader" {
				t.Errorf("binding %s binds %+v", object.Metadata.Name, object.Subjects)
			}
		case "Secret":
			if object.Type != "kubernetes.io/service-account-token" || object.Metadata.Annotations["kubernetes.io/service-account.name"] != "mlops-dashboard-reader" {
				t.Errorf("Secret %s: type %q, annotations %v", object.Metadata.Name, object.Type, object.Metadata.Annotations)
			}
		}
	}
	slices.Sort(kinds)
	if !slices.Equal(kinds, []string{"ClusterRole", "ClusterRoleBinding", "ClusterRoleBinding", "Secret", "ServiceAccount"}) {
		t.Errorf("remote-reader.example.yaml holds %q", kinds)
	}
	slices.Sort(bound)
	if roleName == "" || !slices.Equal(bound, []string{"cluster-monitoring-view", roleName}) {
		t.Errorf("bound to %q: the reader role and cluster-monitoring-view only", bound)
	}
}
