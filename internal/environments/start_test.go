package environments

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/model"
	"monitor/internal/projects"
	"monitor/internal/screens"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// apiServer is a TLS stand-in for a cluster's API server and Thanos: it
// answers 404 to everything (no resource is served, no query answered) and
// records the path and Authorization header of each request.
type apiServer struct {
	*httptest.Server
	mu   sync.Mutex
	seen map[string][]string // Authorization headers by "kubernetes" or "thanos"
}

func newAPIServer(t *testing.T) *apiServer {
	s := &apiServer{seen: map[string][]string{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := "kubernetes"
		if strings.HasPrefix(r.URL.Path, "/api/v1/query") {
			kind = "thanos"
		}
		s.mu.Lock()
		s.seen[kind] = append(s.seen[kind], r.Header.Get("Authorization"))
		s.mu.Unlock()
		http.NotFound(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *apiServer) auth() map[string][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]string{}
	for k, v := range s.seen {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// syncBuffer collects the log of goroutines that run on during a test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type noImages struct{}

func (noImages) ManifestURL(string, string) string { return "" }
func (noImages) Lookup(context.Context, []string) map[string]model.ImageResult {
	return nil
}

// Start reads the file and the Secret, reaches each environment with its own
// token only (on its own host only), names it in its answers, keeps its
// report in envs/<id> and logs one line per environment without a secret.
func TestStartReachesEachEnvironmentWithItsOwnToken(t *testing.T) {
	const localToken, remoteToken = "yerel-sa-tokeni", "uzak-sa-tokeni-gizli"
	local, remote := newAPIServer(t), newAPIServer(t)
	logs := &syncBuffer{}
	log.SetOutput(logs)
	defer log.SetOutput(os.Stderr)

	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	secrets := filepath.Join(dir, "secrets")
	if err := os.Mkdir(secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	write("secrets/prod.token", remoteToken+"\n")
	write("secrets/prod.ca.crt", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: remote.Certificate().Raw})))
	file := write("environments.yaml", "environments:\n  - id: prod\n    name: Prod\n    apiURL: "+remote.URL+"\n    thanosURL: "+remote.URL+
		"\n    consoleURL: https://console-openshift-console.apps.prod.sirket.example\n")
	dataDir := filepath.Join(dir, "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}

	gvr := func(resource string) schema.GroupVersionResource {
		return schema.GroupVersionResource{Group: "example.test", Version: "v1", Resource: resource}
	}
	cfg := config.Config{
		EnvironmentID: "prod2", EnvironmentName: "Prod2 (UAT)", EnvironmentsFile: file, EnvironmentSecretsDir: secrets,
		ConsoleURL: "https://console-openshift-console.apps.prod2.sirket.example", ReportDataDir: dataDir,
		ReportTimezone: time.UTC, UpstreamTimeout: 2 * time.Second, UIRefreshInterval: 30 * time.Second,
		Resources: config.Resources{CronWorkflows: gvr("cronworkflows"), Workflows: gvr("workflows"), InferenceServices: gvr("inferenceservices"),
			ServingRuntimes: gvr("servingruntimes"), LLMInferenceServices: gvr("llminferenceservices"), ScaledObjects: gvr("scaledobjects")},
	}
	localRoots, err := cluster.TrustedRoots(write("local-ca.crt", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: local.Certificate().Raw}))))
	if err != nil {
		t.Fatal(err)
	}
	localClients, err := cluster.NewRemoteClients(local.URL, write("local.token", localToken), localRoots)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	set, err := Start(ctx, Shared{
		Config:        cfg,
		Projects:      func() projects.Snapshot { return projects.Snapshot{} },
		Screens:       func() screens.Snapshot { return screens.Snapshot{} },
		Images:        noImages{},
		Editor:        func(*http.Request) bool { return true },
		ViewerMetrics: func(*http.Request) map[string]bool { return nil },
	}, localClients)
	if err != nil {
		t.Fatal(err)
	}

	// wait until the remote cluster's API server and Thanos were both asked
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		seen := remote.auth()
		if len(seen["kubernetes"]) > 0 && len(seen["thanos"]) > 0 && len(local.auth()["kubernetes"]) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not every server was asked: remote %v, local %v", seen, local.auth())
		}
	}

	// a failure of the remote Thanos is logged under its environment (SETUP.md, Adım 8.6)
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(logs.String(), "prod thanos /api/v1/query"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the remote Thanos failure is not logged under prod:\n%s", logs.String())
		}
	}

	rec := serve(set.Handler(Dashboard), "/api/dashboard?env=prod", true)
	var answer model.DashboardResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("HTTP %d: %v", rec.Code, err)
	}
	if answer.Environment != (model.Environment{ID: "prod", Name: "Prod"}) || answer.Console.URL != "https://console-openshift-console.apps.prod.sirket.example" {
		t.Errorf("prod answers as %+v, console %q", answer.Environment, answer.Console.URL)
	}
	rec = serve(set.Handler(Dashboard), "/api/dashboard", false)
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || answer.Environment.ID != "prod2" {
		t.Errorf("the default answers as %+v (%v)", answer.Environment, err)
	}
	if rec := serve(set.Handler(Insight), "/api/insight", true); rec.Code != http.StatusNotFound {
		t.Errorf("the local environment has no Thanos, yet /api/insight answered %d", rec.Code)
	}
	cancel()

	for kind, headers := range remote.auth() {
		for _, got := range headers {
			if got != "Bearer "+remoteToken {
				t.Errorf("the remote %s got %q", kind, got)
			}
		}
	}
	for kind, headers := range local.auth() {
		for _, got := range headers {
			if got != "Bearer "+localToken {
				t.Errorf("the local %s got %q", kind, got)
			}
		}
	}
	info, err := os.Stat(filepath.Join(dataDir, "envs", "prod"))
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Errorf("the report directory of prod: %v %v", info, err)
	}
	out := logs.String()
	for _, line := range []string{
		"environment prod2: kubernetes in-cluster, thanos off, litellm off, values off\n",
		"environment prod: kubernetes " + remote.URL + ", thanos on, litellm off, values off, extra CA\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("the log lacks %q:\n%s", line, out)
		}
	}
	if strings.Contains(out, remoteToken) || strings.Contains(out, localToken) {
		t.Errorf("a token reached the log:\n%s", out)
	}
}

// A configuration error stops the start before anything runs.
func TestStartRefusesABadConfiguration(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "environments.yaml")
	if err := os.WriteFile(file, []byte("environments:\n  - id: prod\n    name: Prod\n    apiURL: https://api.prod.sirket.example:6443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{EnvironmentID: "prod2", EnvironmentName: "Prod2", EnvironmentsFile: file, EnvironmentSecretsDir: dir}
	if _, err := Start(context.Background(), Shared{Config: cfg}, cluster.Clients{}); err == nil || !strings.Contains(err.Error(), "prod.token") {
		t.Fatalf("a missing token: %v", err)
	}
}
