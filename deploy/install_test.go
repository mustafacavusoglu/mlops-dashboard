// Package deploy holds no program. One test holds the app to reading only
// (TestTheAppOnlyReads). The other keeps install.example.yaml, the
// single-file install with example values, in step with the Template:
//
//	go test ./deploy/              fails when the two differ
//	UPDATE=1 go test ./deploy/     writes install.example.yaml again
package deploy

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

// examples are the values written where the Template has no default, or where
// the default must be looked at before going live. A line that carries one of
// them is marked in the output.
var examples = map[string]string{
	"OPENSHIFT_CONSOLE_URL":       "https://console-openshift-console.apps.CLUSTER.DOMAIN",
	"AZURE_REPO_URL":              "https://dev.azure.com/ORG/PROJECT/_git/REPOSITORY",
	"AZURE_PROJECTS_PATH":         "/path/to/project.json",
	"NEXUS_MANIFEST_URL_TEMPLATE": "https://nexus.example.com/repository/docker-internal/v2/mlops/app-{namespace}/manifests/{imageId}",
	// optional, but it names the environment's repositories: shown filled in, to be changed or emptied
	"AZURE_VALUES_REPO_URL_TEMPLATE": "https://dev.azure.com/ORG/PROJECT/_git/{namespace}",
	// optional as well: the file through which shared screens and edited manager pages reach everyone
	"AZURE_SCREENS_PATH": "/path/to/screens.json",
	// optional, and named after the environment: shown filled in with examples, to be changed or emptied
	"AZURE_VALUES_OTHER_BRANCHES": "PROD,PROD2",
	"GPU_FULL_NAME":               "GH200",
	"GPU_SHOWN_PROFILES":          "1g.20gb,2g.20gb,4g.40gb",
	// not a valid length on purpose: the proxy refuses to start until it is replaced
	"COOKIE_SECRET": "DEGISTIR",
}

// marked are defaults that work as they are but name something of the
// environment, so they are pointed out too.
var marked = []string{"IMAGE", "THANOS_URL", "LITELLM_URL"}

const header = `# MLOps Monitor: tek dosyayla kurulum (örnek değerlerle).
#
# Kullanım:
#   1. Kopyalayın:   cp deploy/install.example.yaml deploy/install.prod.yaml
#   2. "DEĞİŞTİR" yazan satırları kendi ortamınıza göre doldurun (dosyada aratın).
#      session_secret için 32 karakterlik rastgele bir değer üretin:   openssl rand -hex 16
#   3. Uygulayın (cluster-admin ile):   oc apply -f deploy/install.prod.yaml
#   4. Doğrulayın:   oc rollout status deployment/mlops-dashboard -n mlops-apps
#                    oc get route mlops-dashboard -n mlops-apps -o jsonpath='{.spec.host}{"\n"}'
#   5. Paylaşım bağlantılarının anahtarı (isteğe bağlı, yalnız ilk kurulumda bir kez; bu dosyada yoktur,
#      yeniden uygulamak onu değiştirmez; yoksa bağlantı yalnız oluşturulurken bir kez gösterilir):
#        oc create secret generic mlops-dashboard-share -n mlops-apps --from-literal=key="$(openssl rand -base64 32)"
#        oc rollout restart deployment/mlops-dashboard -n mlops-apps
#
# Yetkiyi sonradan değiştirmek için "mlops-dashboard-access" ConfigMap'indeki listeleri düzenleyip
# aynı komutu yeniden çalıştırın; pod yeniden başlamadan bir iki dakikada geçerli olur.
#
# Farklı bir namespace ya da uygulama adı için "mlops-apps" ve "mlops-dashboard" adlarını dosyanın
# tamamında değiştirin, ya da parametreli kurulumu kullanın (README, "Parametreli Kurulum").
#
# Bu dosya deploy/openshift.yaml Template'inden üretilir (deploy/install_test.go); elle düzenlemeyin,
# kopyasını düzenleyin. Doldurulmuş kopya sır içerir: Git'e eklemeyin (*.prod.yaml .gitignore'dadır).
---
apiVersion: v1
kind: Namespace
metadata:
  name: mlops-apps
---
# Azure Repos PAT'i ve LiteLLM anahtarı. LiteLLM kullanılmayacaksa LITELLM_MASTER_KEY satırını silin
# ve aşağıdaki ConfigMap'te LITELLM_URL değerini boş bırakın.
apiVersion: v1
kind: Secret
metadata:
  name: mlops-dashboard-secrets
  namespace: mlops-apps
type: Opaque
stringData:
  AZURE_TOKEN: DEGISTIR-AZURE-PAT # <-- DEĞİŞTİR
  LITELLM_MASTER_KEY: DEGISTIR-LITELLM-ANAHTARI # <-- DEĞİŞTİR
---
`

var param = regexp.MustCompile(`\$\{\{?([A-Z_]+)\}?\}`)

// groupLine is a group of the access lists: every one of them is an example.
var groupLine = regexp.MustCompile(`(?m)^(      - .+)$`)

func render(t *testing.T) string {
	t.Helper()
	template, err := os.ReadFile("openshift.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Parameters []struct {
			Name, Value string
			Required    bool
		} `json:"parameters"`
	}
	if err := yaml.Unmarshal(template, &parsed); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, p := range parsed.Parameters {
		values[p.Name] = p.Value
		if example, ok := examples[p.Name]; ok {
			values[p.Name] = example
		} else if p.Required {
			t.Fatalf("required parameter %s has no example value", p.Name)
		}
	}
	point := map[string]bool{}
	for name := range examples {
		point[name] = true
	}
	for _, name := range marked {
		point[name] = true
	}

	access, err := os.ReadFile("access.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// the access file without its own "how to use" lines, which this file's header replaces
	_, accessManifest, found := strings.Cut(string(access), "apiVersion:")
	if !found {
		t.Fatal("access.example.yaml has no manifest")
	}
	out := header + "# Yetki: kim görebilir (viewers, managers), kim düzenleyebilir (editors). OpenShift grup adları, birebir aynı yazımla.\n" +
		"# Herkes için tek satır:  - \"*\"   Boş liste kimseye izin vermez:  viewers: []\n" +
		"apiVersion:" + groupLine.ReplaceAllString(accessManifest, "$1 # <-- DEĞİŞTİR")

	_, objects, found := strings.Cut(string(template), "\nobjects:\n")
	if !found {
		t.Fatal("the Template has no objects")
	}
	for _, line := range strings.Split(strings.TrimRight(objects, "\n"), "\n") {
		change := false
		line = param.ReplaceAllStringFunc(line, func(ref string) string {
			name := param.FindStringSubmatch(ref)[1]
			value, known := values[name]
			if !known {
				t.Fatalf("the Template uses ${%s}, which is not a parameter", name)
			}
			change = change || point[name]
			return value
		})
		switch {
		case strings.HasPrefix(line, "  - "): // a new object of the list
			out += "---\n" + line[4:]
		case strings.HasPrefix(line, "    "):
			out += line[4:]
		default: // a comment between two objects, or a blank line
			out += strings.TrimPrefix(line, "  ")
		}
		if change {
			out += " # <-- DEĞİŞTİR"
		}
		out += "\n"
	}
	return out
}

func TestInstallExampleMatchesTheTemplate(t *testing.T) {
	want := render(t)
	// what is written must be manifests oc can read: every document parses and has a kind
	for i, doc := range strings.Split(want, "\n---\n") {
		var object struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		}
		if err := yaml.Unmarshal([]byte(doc), &object); err != nil {
			t.Fatalf("document %d does not parse: %v\n%s", i, err, doc)
		}
		if i > 0 && (object.Kind == "" || object.Metadata.Name == "") {
			t.Fatalf("document %d has no kind or name:\n%s", i, doc)
		}
		if strings.Contains(doc, "${") {
			t.Fatalf("document %d still has a parameter in it", i)
		}
		// oc reads on, off and 4 as a boolean and a number, and an empty value as
		// null; ConfigMap data must be text (write it in quotes in the Template)
		if object.Kind == "ConfigMap" {
			var data struct {
				Data map[string]any `json:"data"`
			}
			if err := yaml.Unmarshal([]byte(doc), &data); err != nil {
				t.Fatal(err)
			}
			for key, value := range data.Data {
				if _, isText := value.(string); !isText {
					t.Fatalf("ConfigMap %s: %s is %v, not text", object.Metadata.Name, key, value)
				}
			}
		}
	}
	if os.Getenv("UPDATE") != "" {
		if err := os.WriteFile("install.example.yaml", []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile("install.example.yaml")
	if err != nil {
		t.Fatalf("%v (write it with: UPDATE=1 go test ./deploy/)", err)
	}
	if string(got) != want {
		t.Fatal(fmt.Sprintf("install.example.yaml is out of step with openshift.yaml or access.example.yaml (%d bytes, want %d); write it again with: UPDATE=1 go test ./deploy/", len(got), len(want)))
	}
}

// skipAuth are the only addresses the login proxy lets through without
// login: the share page, its four data routes and the app's script and style
// (internal/pages, internal/webui). Exact paths: a share link's token is in
// the URL fragment and the X-Share-Token header, never in a path.
var skipAuth = []string{
	`^/share$`,
	`^/api/share/(meta|dashboard|insight|report)$`,
	`^/assets/[A-Za-z0-9_-][A-Za-z0-9._-]*$`,
}

func TestOnlyShareLinksPassTheLoginProxyWithoutLogin(t *testing.T) {
	template, err := os.ReadFile("openshift.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Objects []struct {
			Kind string `json:"kind"`
			Spec struct {
				Template struct {
					Spec struct {
						Containers []struct {
							Name string   `json:"name"`
							Args []string `json:"args"`
						} `json:"containers"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"objects"`
	}
	if err := yaml.Unmarshal(template, &parsed); err != nil {
		t.Fatal(err)
	}
	var skipped []string
	proxies := 0
	for _, object := range parsed.Objects {
		for _, container := range object.Spec.Template.Spec.Containers {
			if container.Name == "oauth-proxy" {
				proxies++
				// oauth-proxy 4.4 logs every request path; none holds a token, but a made-up one may
				if !slices.Contains(container.Args, "--request-logging=false") {
					t.Error("oauth-proxy: --request-logging=false is missing; it would log every request path")
				}
			}
			for _, arg := range container.Args {
				regex, isSkip := strings.CutPrefix(arg, "--skip-auth-regex=")
				switch {
				case isSkip && container.Name == "oauth-proxy":
					skipped = append(skipped, regex)
				// any other way to let a request through without login
				case strings.Contains(arg, "skip-auth") || strings.Contains(arg, "bypass-auth") || strings.Contains(arg, "skip-jwt") ||
					strings.Contains(arg, "openshift-delegate") || strings.Contains(arg, "htpasswd"):
					t.Errorf("%s: %q lets requests in another way", container.Name, arg)
				}
			}
		}
	}
	if proxies != 1 || strings.Join(skipped, "\n") != strings.Join(skipAuth, "\n") {
		t.Fatalf("%d proxies; skipped without login:\n%s\nwant exactly:\n%s", proxies, strings.Join(skipped, "\n"), strings.Join(skipAuth, "\n"))
	}
	token := strings.Repeat("aZ0_-", 8) + "abc"
	pass := []string{"/share", "/api/share/meta", "/api/share/dashboard", "/api/share/insight", "/api/share/report",
		"/assets/index-D6scyW2l.js", "/assets/index-DFt-9oa8.css", "/assets/index-D6scyW2l.js.gz"}
	block := []string{"/", "/exec", "/api/me", "/api/pages", "/api/pages/shares", "/api/dashboard", "/api/insight", "/api/report", "/api/litellm", "/healthz",
		// no token in a path: the old /share/<token> and /api/share/<token>[/part] forms, and anything after /share/
		"/share/", "/share/" + token, "/share/" + token[:42], "/share/" + token + "/", "/share/x", "/share/" + token + "/../../api/dashboard",
		"/api/share/" + token, "/api/share/" + token + "/dashboard", "/api/share/" + token + "/insight", "/api/share/" + token + "/report",
		// the exact share paths and nothing longer, shorter or different in case
		"/share?x", "/share#" + token, "/share?t=" + token, "/sharex", "/Share", "/SHARE", "/share.html", "//share", "/x/share",
		"/api/share", "/api/share/", "/api/share/meta/", "/api/share/meta/x", "/api/share/metax", "/api/share/Meta", "/api/share/pages",
		"/api/share/dashboard/", "/api/share/dashboard/../../dashboard", "/api/share/meta/../../../api/pages", "/api/share/meta?x", "/api/sharex/meta",
		"/assets/", "/assets/..", "/assets/../api/dashboard", "/assets/.hidden", "/assets/a/b.js", "/x/assets/a.js"}
	matches := func(path string) bool {
		for _, regex := range skipped {
			if regexp.MustCompile(regex).MatchString(path) {
				return true
			}
		}
		return false
	}
	for _, path := range pass {
		if !matches(path) {
			t.Errorf("%s needs login: the share page cannot load", path)
		}
	}
	for _, path := range block {
		if matches(path) {
			t.Errorf("%s passes the login proxy without login", path)
		}
	}
}

// The app only reads: it changes nothing in the cluster or in any system it
// talks to (Azure Repos, Nexus, Thanos, LiteLLM). Its writes are two files on
// its own volume: the period report (report.json) and the manager pages
// editors changed, the screens they published and the share links they made
// (pages.json). The only requests it accepts other than GET are PUT and
// DELETE on /api/pages/<id> and /api/pages/screens/<id>, and POST and DELETE
// on /api/pages/shares, from editors, which change pages.json and nothing
// else. Four things make that so, and this test holds them in place:
//
//   - the ClusterRole grants nothing but list and watch;
//   - every mount is read-only but the report volume, which only the
//     dashboard container mounts, and only internal/datafile writes files;
//   - only internal/pages handles a method other than GET (inbound);
//   - every HTTP and Kubernetes client is built on readonly.Transport, which
//     refuses any request other than GET and HEAD before it is sent (tested
//     in internal/readonly) - this, not the search below, is the guarantee;
//   - the token the login proxy passes on can only read who the user is.
//
// The search of the source for write calls is a tripwire for a reviewer, not
// a proof: a write can be written in ways no pattern finds.
func TestTheAppOnlyReads(t *testing.T) {
	template, err := os.ReadFile("openshift.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Parameters []struct {
			Name, Value string
		} `json:"parameters"`
		Objects []struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Rules []struct {
				Verbs []string `json:"verbs"`
			} `json:"rules"`
			RoleRef struct {
				Name string `json:"name"`
			} `json:"roleRef"`
			Spec struct {
				Strategy struct {
					Type string `json:"type"`
				} `json:"strategy"`
				Template struct {
					Spec struct {
						Containers []struct {
							Name         string   `json:"name"`
							Args         []string `json:"args"`
							VolumeMounts []struct {
								Name      string `json:"name"`
								MountPath string `json:"mountPath"`
								ReadOnly  bool   `json:"readOnly"`
							} `json:"volumeMounts"`
						} `json:"containers"`
						Volumes []struct {
							Name                  string `json:"name"`
							PersistentVolumeClaim *struct {
								ClaimName string `json:"claimName"`
							} `json:"persistentVolumeClaim"`
						} `json:"volumes"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"objects"`
	}
	if err := yaml.Unmarshal(template, &parsed); err != nil {
		t.Fatal(err)
	}
	roles, bound, claims := 0, []string{}, []string{}
	for _, object := range parsed.Objects {
		switch object.Kind {
		case "ClusterRole", "Role":
			roles++
			for _, rule := range object.Rules {
				for _, verb := range rule.Verbs {
					if verb != "list" && verb != "watch" {
						t.Errorf("the %s grants %q; only list and watch are read", object.Kind, verb)
					}
				}
			}
		case "ClusterRoleBinding", "RoleBinding":
			bound = append(bound, object.RoleRef.Name)
		case "PersistentVolumeClaim":
			claims = append(claims, object.Metadata.Name)
		case "Deployment":
			pod := object.Spec.Template.Spec
			if object.Spec.Strategy.Type != "Recreate" {
				t.Errorf("Deployment strategy %q: the report volume has one writer, so Recreate", object.Spec.Strategy.Type)
			}
			for _, volume := range pod.Volumes {
				if volume.PersistentVolumeClaim != nil && (volume.Name != "report" || volume.PersistentVolumeClaim.ClaimName != "${APP_NAME}-report") {
					t.Errorf("volume %s mounts claim %q: only the report volume is a claim", volume.Name, volume.PersistentVolumeClaim.ClaimName)
				}
			}
			for _, container := range pod.Containers {
				for _, mount := range container.VolumeMounts {
					report := container.Name == "dashboard" && mount.Name == "report" && mount.MountPath == "/var/lib/mlops-monitor/report"
					if !mount.ReadOnly && !report {
						t.Errorf("%s mounts %s writable; only the dashboard's report volume may be", container.Name, mount.Name)
					}
					if mount.Name == "report" && !report {
						t.Errorf("%s mounts the report volume at %s", container.Name, mount.MountPath)
					}
				}
			}
		}
	}
	if len(claims) != 1 || claims[0] != "${APP_NAME}-report" {
		t.Errorf("claims = %q: the report volume is the only one", claims)
	}
	if !strings.Contains(string(template), "REPORT_DATA_DIR: /var/lib/mlops-monitor/report\n") {
		t.Error("REPORT_DATA_DIR is not the report volume's mount path")
	}
	defaults := map[string]string{}
	for _, p := range parsed.Parameters {
		defaults[p.Name] = p.Value
	}
	// the report volume is ReadWriteOnce: one writer
	if defaults["REPLICAS"] != "1" {
		t.Errorf("REPLICAS = %q, want 1", defaults["REPLICAS"])
	}
	// user:info reads the user's name and groups and nothing else; the registry is asked without transferring the manifest
	if defaults["OAUTH_SCOPE"] != "user:info" || defaults["REGISTRY_CHECK_METHOD"] != "HEAD" {
		t.Errorf("OAUTH_SCOPE = %q, REGISTRY_CHECK_METHOD = %q", defaults["OAUTH_SCOPE"], defaults["REGISTRY_CHECK_METHOD"])
	}
	if !strings.Contains(string(template), `"--scope=${OAUTH_SCOPE}"`) || strings.Contains(string(template), "- --openshift-sar") || strings.Contains(string(template), "- --openshift-delegate-urls") {
		t.Error("the login proxy's arguments changed: it must ask for OAUTH_SCOPE only and make no access reviews")
	}
	// its own reader role, and OpenShift's read-only view of the metrics
	if roles != 1 || len(bound) != 2 || !strings.HasSuffix(bound[0], "-reader") || bound[1] != "cluster-monitoring-view" {
		t.Errorf("roles = %d, bound to %q: a role or binding was added; it must be read-only and listed here", roles, bound)
	}

	writes := regexp.MustCompile(`http\.Method(Post|Put|Patch|Delete)|"(POST|PUT|PATCH|DELETE)"|http\.Post|\.PostForm\(|` +
		`\.(Create|Update|UpdateStatus|Patch|Delete|DeleteCollection|Apply|Evict)\(|` +
		`\.(UpdateScale|ApplyScale|ApplyStatus|CreateToken|Verb|Post|Put)\(|` +
		`os\.(WriteFile|Create|CreateTemp|OpenFile|Remove|RemoveAll|Mkdir|MkdirAll|MkdirTemp|Rename|Chmod|Chown|Symlink|Link|Truncate)\(|"os/exec"|ioutil\.WriteFile`)
	// files are written here and nowhere else; PUT and DELETE are accepted
	// (never sent: internal/pages makes no client) there and nowhere else
	allowed := map[string]*regexp.Regexp{
		"../internal/datafile/datafile.go": regexp.MustCompile(`^os\.(CreateTemp|Rename|Remove)\($`),
		"../internal/pages/pages.go":       regexp.MustCompile(`^http\.Method(Put|Delete|Post)$`),
	}
	allowedUsed := map[string]int{}
	// whoever makes a client makes it on the read-only transport
	makesClient := regexp.MustCompile(`http\.Client\{|rest\.InClusterConfig\(|rest\.TransportFor\(|http\.DefaultClient|http\.Get\(|http\.Head\(`)
	checked, clients := 0, 0
	for _, root := range []string{"../cmd", "../internal"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			checked++
			if makesClient.Match(source) {
				clients++
				if !strings.Contains(string(source), "readonly.Transport") || strings.Contains(string(source), "http.DefaultClient") {
					t.Errorf("%s makes an HTTP or Kubernetes client that is not on readonly.Transport", path)
				}
			}
			for number, line := range strings.Split(string(source), "\n") {
				if found := writes.FindString(line); found != "" && !strings.HasPrefix(strings.TrimSpace(line), "//") {
					if allow := allowed[filepath.ToSlash(path)]; allow != nil && allow.MatchString(found) {
						allowedUsed[filepath.ToSlash(path)]++
						continue
					}
					t.Errorf("%s:%d has %q: the app must not change anything, here or elsewhere", path, number+1, found)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for path := range allowed {
		if allowedUsed[path] == 0 {
			t.Errorf("%s has no write: the allowance for it is stale", path)
		}
	}
	if checked < 20 || clients < 6 {
		t.Fatalf("%d source files read, %d of them make a client: the test no longer looks at the program", checked, clients)
	}
}

// The share links' key (SHARE_LINK_KEY) is in a Secret made once by hand
// (SHARE_SECRET_NAME): the Template neither makes nor generates it, so no
// "oc process | oc apply" changes it. Only the dashboard container reads it,
// as an optional env value: never a mount, never the proxy.
func TestTheShareKeyReachesTheDashboardOnly(t *testing.T) {
	template, err := os.ReadFile("openshift.yaml")
	if err != nil {
		t.Fatal(err)
	}
	type envVar struct {
		Name      string `json:"name"`
		ValueFrom *struct {
			SecretKeyRef *struct {
				Name, Key string
				Optional  bool
			} `json:"secretKeyRef"`
		} `json:"valueFrom"`
	}
	var parsed struct {
		Parameters []struct {
			Name, Value, Generate string
		} `json:"parameters"`
		Objects []struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			StringData map[string]string `json:"stringData"`
			Spec       struct {
				Template struct {
					Spec struct {
						Containers []struct {
							Name    string   `json:"name"`
							Env     []envVar `json:"env"`
							EnvFrom []any    `json:"envFrom"`
						} `json:"containers"`
						Volumes []struct {
							Secret *struct {
								SecretName string `json:"secretName"`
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
	values := map[string]string{}
	for _, p := range parsed.Parameters {
		values[p.Name] = p.Value
		if p.Name == "SHARE_LINK_KEY" || p.Name == "SHARE_SECRET_NAME" && p.Generate != "" {
			t.Errorf("parameter %s would give a new key on every oc process", p.Name)
		}
	}
	if values["SHARE_SECRET_NAME"] != values["APP_NAME"]+"-share" {
		t.Errorf("SHARE_SECRET_NAME defaults to %q, want APP_NAME-share", values["SHARE_SECRET_NAME"])
	}
	readers := []string{}
	for _, object := range parsed.Objects {
		if object.Kind == "Secret" && object.Metadata.Name != "${APP_NAME}-proxy" {
			t.Errorf("the Template makes Secret %s: a re-deploy would change it", object.Metadata.Name)
		}
		pod := object.Spec.Template.Spec
		for _, volume := range pod.Volumes {
			if volume.Secret != nil && volume.Secret.SecretName == "${SHARE_SECRET_NAME}" {
				t.Error("the share Secret is mounted as a volume")
			}
		}
		for _, container := range pod.Containers {
			for _, env := range container.Env {
				ref := env.ValueFrom
				if env.Name == "SHARE_LINK_KEY" || ref != nil && ref.SecretKeyRef != nil && ref.SecretKeyRef.Name == "${SHARE_SECRET_NAME}" {
					readers = append(readers, container.Name)
					if env.Name != "SHARE_LINK_KEY" || ref == nil || ref.SecretKeyRef == nil || ref.SecretKeyRef.Name != "${SHARE_SECRET_NAME}" || ref.SecretKeyRef.Key != "key" || !ref.SecretKeyRef.Optional {
						t.Errorf("%s reads the share key as %+v", container.Name, env)
					}
				}
			}
		}
	}
	if !slices.Equal(readers, []string{"dashboard"}) {
		t.Errorf("the share key is read by %q: by the dashboard only", readers)
	}
	if strings.Count(string(template), "${SHARE_SECRET_NAME}") != 1 || strings.Contains(string(template), "${SHARE_LINK_KEY}") {
		t.Error("the share Secret is named somewhere else as well")
	}
}
