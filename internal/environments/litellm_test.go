package environments

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"log"
	"math/big"
	"net"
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
	"monitor/internal/projects"
	"monitor/internal/report"
	"monitor/internal/screens"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// litellmServer is a TLS stand-in for one environment's LiteLLM, its
// certificate signed by a private CA of its own (caPEM), as an internal route
// is by the cluster's ingress CA or a company CA: it answers the report's
// daily activity with no days, 404 to every other list, and records the
// path and Authorization header of each request.
type litellmServer struct {
	*httptest.Server
	caPEM string
	mu    sync.Mutex
	seen  map[string][]string // Authorization headers by path
}

func newLiteLLMServer(t *testing.T) *litellmServer {
	s := &litellmServer{seen: map[string][]string{}}
	var leaf tls.Certificate
	s.caPEM, leaf = privateCA(t)
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen[r.URL.Path] = append(s.seen[r.URL.Path], r.Header.Get("Authorization"))
		s.mu.Unlock()
		if r.URL.Path == "/user/daily/activity" {
			_, _ = w.Write([]byte(`{"results":[],"metadata":{"total_pages":1,"has_more":false}}`))
			return
		}
		http.NotFound(w, r)
	}))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}}
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

// privateCA makes a CA (its PEM) and a certificate it signs for 127.0.0.1.
func privateCA(t *testing.T) (string, tls.Certificate) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTemplate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sirket-ca"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "litellm"},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})), tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// startFrom writes files (paths under a temporary directory) and starts the
// environments of its environments.yaml, the secrets under secrets/.
func startFrom(t *testing.T, ctx context.Context, files map[string]string) *Set {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, content := range files {
		write(name, content)
	}
	gvr := func(resource string) schema.GroupVersionResource {
		return schema.GroupVersionResource{Group: "example.test", Version: "v1", Resource: resource}
	}
	cfg := config.Config{
		EnvironmentID: "prod2", EnvironmentName: "Prod2 (UAT)", EnvironmentsFile: filepath.Join(dir, "environments.yaml"), EnvironmentSecretsDir: filepath.Join(dir, "secrets"),
		ReportTimezone: time.UTC, UpstreamTimeout: 2 * time.Second, UIRefreshInterval: 30 * time.Second,
		Resources: config.Resources{CronWorkflows: gvr("cronworkflows"), Workflows: gvr("workflows"), InferenceServices: gvr("inferenceservices"),
			ServingRuntimes: gvr("servingruntimes"), LLMInferenceServices: gvr("llminferenceservices"), ScaledObjects: gvr("scaledobjects")},
	}
	local := newAPIServer(t)
	localRoots, err := cluster.TrustedRoots(write("local-ca.crt", certPEM(local.Server)))
	if err != nil {
		t.Fatal(err)
	}
	localClients, err := cluster.NewRemoteClients(local.URL, write("local.token", "local-sa-token"), localRoots)
	if err != nil {
		t.Fatal(err)
	}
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
	return set
}

func certPEM(s *httptest.Server) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
}

func (s *litellmServer) requests() map[string][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]string{}
	for k, v := range s.seen {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// LiteLLM is optional per environment (SETUP.md, Adım 8): with litellmURL and
// its key an environment gets its own /api/litellm and report client, both
// sending its own key to its own host only; without litellmURL it has no
// LiteLLM client at all and its period report runs on Thanos alone.
func TestLiteLLMIsPerEnvironment(t *testing.T) {
	logs := &syncBuffer{}
	log.SetOutput(logs)
	defer log.SetOutput(os.Stderr)

	// prod: Thanos and LiteLLM; dr: LiteLLM only; sandbox: Thanos only.
	// <id>.ca.crt holds the API server's CA and, with LiteLLM, its CA too.
	apiProd, apiDR, apiSandbox := newAPIServer(t), newAPIServer(t), newAPIServer(t)
	llmProd, llmDR := newLiteLLMServer(t), newLiteLLMServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	set := startFrom(t, ctx, map[string]string{
		"secrets/prod.token": "prod-sa-token\n", "secrets/dr.token": "dr-sa-token\n", "secrets/sandbox.token": "sandbox-sa-token\n",
		"secrets/prod.ca.crt":      certPEM(apiProd.Server) + llmProd.caPEM,
		"secrets/dr.ca.crt":        certPEM(apiDR.Server) + llmDR.caPEM,
		"secrets/sandbox.ca.crt":   certPEM(apiSandbox.Server),
		"secrets/prod.litellm-key": "prod-litellm-key\n", "secrets/dr.litellm-key": "dr-litellm-key\n",
		"environments.yaml": "environments:\n" +
			"  - id: prod\n    name: Prod\n    apiURL: " + apiProd.URL + "\n    thanosURL: " + apiProd.URL + "\n    litellmURL: " + llmProd.URL + "\n" +
			"  - id: dr\n    name: DR\n    apiURL: " + apiDR.URL + "\n    litellmURL: " + llmDR.URL + "\n" +
			"  - id: sandbox\n    name: Sandbox\n    apiURL: " + apiSandbox.URL + "\n    thanosURL: " + apiSandbox.URL + "\n    editorsOnly: true\n",
	})

	// each LiteLLM environment's report client reads its daily activity
	for deadline := time.Now().Add(10 * time.Second); len(llmProd.requests()["/user/daily/activity"]) == 0 || len(llmDR.requests()["/user/daily/activity"]) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the report clients did not read LiteLLM: prod %v, dr %v", llmProd.requests(), llmDR.requests())
		}
	}
	// each LiteLLM environment's own /api/litellm handler
	for _, id := range []string{"prod", "dr"} {
		if rec := serve(set.Handler(LiteLLM), "/api/litellm?env="+id, true); rec.Code != http.StatusOK {
			t.Errorf("/api/litellm?env=%s: HTTP %d", id, rec.Code)
		}
	}
	// without litellmURL there is no LiteLLM client: the route explains it is off
	// (the UI matches "ayarlı değil") and names where it is set, nothing is asked
	for target, want := range map[string]string{
		"/api/litellm?env=sandbox": "Bu ortamda LiteLLM adresi ayarlı değil (environments.yaml: litellmURL).",
		"/api/litellm":             "LiteLLM bağlantısı ayarlı değil (LITELLM_URL, LITELLM_MASTER_KEY).",
	} {
		rec := serve(set.Handler(LiteLLM), target, true)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: HTTP %d %s, want %q", target, rec.Code, rec.Body, want)
		}
	}
	cancel()

	for name, s := range map[string]*litellmServer{"prod": llmProd, "dr": llmDR} {
		seen := s.requests()
		if len(seen["/key/list"]) == 0 {
			t.Errorf("the %s LiteLLM was not read by its /api/litellm handler: %v", name, seen)
		}
		for path, headers := range seen {
			for _, got := range headers {
				if got != "Bearer "+name+"-litellm-key" {
					t.Errorf("the %s LiteLLM got %q on %s", name, got, path)
				}
			}
		}
	}

	// the report: prod both sources, dr LiteLLM only, sandbox Thanos only; the local one has neither (404)
	sources := func(id string) (thanos, litellm bool) {
		rec := serve(set.Handler(Report), "/api/report?env="+id, true)
		var answer report.Response
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &answer) != nil {
			t.Fatalf("/api/report?env=%s: HTTP %d %s", id, rec.Code, rec.Body)
		}
		return answer.Sources.Thanos != nil, answer.Sources.LiteLLM != nil
	}
	for id, want := range map[string][2]bool{"prod": {true, true}, "dr": {false, true}, "sandbox": {true, false}} {
		if thanos, litellm := sources(id); thanos != want[0] || litellm != want[1] {
			t.Errorf("the report of %s reads thanos %t, litellm %t; want %v", id, thanos, litellm, want)
		}
	}
	if rec := serve(set.Handler(Report), "/api/report", true); rec.Code != http.StatusNotFound {
		t.Errorf("the local environment has neither Thanos nor LiteLLM, yet /api/report answered %d", rec.Code)
	}

	out := logs.String()
	for _, line := range []string{
		"environment prod: kubernetes " + apiProd.URL + ", thanos on, litellm on, values off, extra CA\n",
		"environment dr: kubernetes " + apiDR.URL + ", thanos off, litellm on, values off, extra CA\n",
		"environment sandbox: kubernetes " + apiSandbox.URL + ", thanos on, litellm off, values off, extra CA, editors only\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("the log lacks %q:\n%s", line, out)
		}
	}
	for _, secret := range []string{"prod-litellm-key", "dr-litellm-key", "-sa-token"} {
		if strings.Contains(out, secret) {
			t.Errorf("a secret (%s) reached the log", secret)
		}
	}
}

// A remote LiteLLM signed by a private CA is reached only when that CA is in
// <id>.ca.crt: without it the TLS handshake fails, so its key never leaves.
func TestRemoteLiteLLMNeedsItsCAInTheBundle(t *testing.T) {
	logs := &syncBuffer{}
	log.SetOutput(logs)
	defer log.SetOutput(os.Stderr)

	api, llm := newAPIServer(t), newLiteLLMServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	set := startFrom(t, ctx, map[string]string{
		"secrets/edge.token": "edge-sa-token\n", "secrets/edge.litellm-key": "edge-litellm-key\n",
		"secrets/edge.ca.crt": certPEM(api.Server), // the API server's CA only
		"environments.yaml":   "environments:\n  - id: edge\n    name: Edge\n    apiURL: " + api.URL + "\n    litellmURL: " + llm.URL + "\n",
	})
	rec := serve(set.Handler(LiteLLM), "/api/litellm?env=edge", true)
	if !strings.Contains(rec.Body.String(), "edge LiteLLM /key/list: connection failed") {
		t.Errorf("without its CA: HTTP %d %s", rec.Code, rec.Body)
	}
	cancel()
	if seen := llm.requests(); len(seen) != 0 {
		t.Errorf("LiteLLM was reached without its CA in edge.ca.crt: %v", seen)
	}
	if out := logs.String(); !strings.Contains(out, "x509") || strings.Contains(out, "edge-litellm-key") {
		t.Errorf("the log should name the certificate error, never the key:\n%s", out)
	}
}
