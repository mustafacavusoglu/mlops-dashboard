package relay

import (
	"net/http"
	"strings"
	"testing"
)

// Every path the app's client-go reads is forwarded, as sent.
func TestAllowedPathsAreForwarded(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	allowed := []string{
		"/version", "/api", "/apis", "/api/v1", "/api/v1?timeout=30s",
		"/apis/argoproj.io", "/apis/argoproj.io/v1alpha1",
		"/apis/serving.kserve.io", "/apis/serving.kserve.io/v1beta1", "/apis/serving.kserve.io/v1alpha1",
		"/apis/keda.sh", "/apis/keda.sh/v1alpha1",
		"/api/v1/namespaces",
		"/api/v1/namespaces?limit=500&resourceVersion=0",
		"/api/v1/namespaces?allowWatchBookmarks=true&resourceVersion=123&timeoutSeconds=420&watch=true",
		"/apis/argoproj.io/v1alpha1/cronworkflows", "/apis/argoproj.io/v1alpha1/workflows?limit=500&continue=abc",
		"/apis/serving.kserve.io/v1beta1/inferenceservices",
		"/apis/serving.kserve.io/v1alpha1/servingruntimes",
		"/apis/serving.kserve.io/v1alpha1/llminferenceservices",
		"/apis/keda.sh/v1alpha1/scaledobjects?watch=1",
		"/api/v1/namespaces/team-a/pods",
		"/api/v1/namespaces/team-a/pods?labelSelector=app%3Dx&fieldSelector=status.phase%21%3DSucceeded",
		"/api/v1/namespaces/a/pods?resourceVersionMatch=NotOlderThan&sendInitialEvents=true&watch=true&resourceVersion=",
	}
	for _, target := range allowed {
		before := len(up.requests())
		rec := serve(h, http.MethodGet, target, bearer())
		if rec.Code != http.StatusOK || len(up.requests()) != before+1 {
			t.Errorf("GET %s: %d, forwarded %d; want 200 and one request upstream", target, rec.Code, len(up.requests())-before)
			continue
		}
		got := up.requests()[before]
		path, _, _ := strings.Cut(target, "?")
		if got.URL.Path != path || got.URL.RawPath != "" {
			t.Errorf("GET %s reached upstream as %q", target, got.URL.String())
		}
	}
}

// Single objects, subresources, other resources, OpenAPI, metrics, and every
// spelling trick are refused here: nothing reaches the API server.
func TestOtherPathsAreRefusedLocally(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	refusedPaths := []string{
		"/", "/healthz/", "/livez", "/readyz", "/metrics", "/openapi/v2", "/openapi/v3", "/logs", "/debug/pprof",
		"/api/v1/pods", // cluster-wide pods: the app lists pods per namespace only
		"/api/v1/secrets", "/api/v1/namespaces/default/secrets", "/api/v1/namespaces/default/configmaps",
		"/api/v1/namespaces/default", "/api/v1/namespaces/default/pods/p1",
		"/api/v1/namespaces/default/pods/p1/log", "/api/v1/namespaces/default/pods/p1/exec",
		"/api/v1/namespaces/default/pods/p1/attach", "/api/v1/namespaces/default/pods/p1/portforward",
		"/api/v1/namespaces/default/pods/p1/proxy", "/api/v1/namespaces/default/services/s1/proxy/x",
		"/api/v1/nodes", "/api/v1/nodes/n1/proxy/metrics",
		"/apis/argoproj.io/v1alpha1/cronworkflows/x", "/apis/argoproj.io/v1alpha1/namespaces/a/workflows",
		"/apis/argoproj.io/v1alpha1/workflows/x/log", "/apis/serving.kserve.io/v1beta1/inferenceservices/x/status",
		"/apis/rbac.authorization.k8s.io", "/apis/rbac.authorization.k8s.io/v1",
		"/apis/apps/v1/deployments", "/apis/argoproj.io/v1", "/apis/keda.sh/v1alpha1/scaledjobs",
		"/apis/authentication.k8s.io/v1/tokenreviews", "/apis/user.openshift.io/v1/users/~",
		// spelling tricks
		"/api/v1/", "/api/v1/namespaces/", "//api/v1/namespaces", "/api//v1/namespaces", "/API/v1/namespaces",
		"/api/v1/namespaces/default/pods/", "/api/v1/namespaces/Default/pods", "/api/v1/namespaces/-a/pods",
		"/api/v1/namespaces/../namespaces", "/api/v1/namespaces/default/pods/..", "/api/v1/namespaces/./pods",
		"/api/v1/namespaces/default/pods/../secrets", "/api/v1/namespaces/default/../../v1/secrets",
		"/api/v1/namespaces%2Fdefault%2Fpods", "/api/v1/namespaces/default%2Fpods", "/api/v1/namespaces/default/pods%2Fp1",
		"/api/v1/namespaces/%2e%2e/pods", "/api/v1/namespaces/%2E%2E/secrets", "/api/v1/%6eamespaces",
		"/api/v1/namespaces/default/pods;x", "/api/v1/namespaces;/default/pods", "/api/v1/namespaces/default/pods%3Bx",
		"/api/v1/namespaces/default/pods%00", "/api/v1/namespaces/default/pods%20", "/api/v1/namespaces/default/pods#x",
		"/api/v1/namespaces/default\\pods", "/apis/argoproj.io/v1alpha1/cronworkflows/",
		"/api/v1/namespaces/" + strings.Repeat("a", 64) + "/pods",
		"http://kubernetes.default.svc/api/v1/namespaces", "https://evil.example/api/v1/namespaces",
	}
	for _, target := range refusedPaths {
		rec := serve(h, http.MethodGet, target, bearer())
		if rec.Code != http.StatusForbidden {
			t.Errorf("GET %s: %d, want 403", target, rec.Code)
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d refused requests reached the API server: %v", n, up.requests()[0].URL)
	}
}

func TestOnlyGetIsRelayed(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE", "PROPFIND", "get"} {
		rec := serve(h, method, "/api/v1/namespaces", bearer())
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
			t.Errorf("%s: %d (Allow %q), want 405 and Allow: GET", method, rec.Code, rec.Header().Get("Allow"))
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d non-GET requests reached the API server", n)
	}
}

func TestNoBearerTokenNoForward(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	for name, header := range map[string]http.Header{
		"none":                     {},
		"basic":                    {"Authorization": {"Basic dXNlcjpwYXNz"}},
		"empty":                    {"Authorization": {"Bearer "}},
		"lowercase":                {"Authorization": {"bearer abc"}},
		"two":                      {"Authorization": {testToken, testToken}},
		"space":                    {"Authorization": {"Bearer abc def"}},
		"newline":                  {"Authorization": {"Bearer abc\r\nImpersonate-User: x"}},
		"long":                     {"Authorization": {"Bearer " + strings.Repeat("a", 17<<10)}},
		"only proxy-authorization": {"Proxy-Authorization": {testToken}},
		"only cookie":              {"Cookie": {"token=abc"}},
	} {
		if rec := serve(h, http.MethodGet, "/api/v1/namespaces", header); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, rec.Code)
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests without a bearer token reached the API server", n)
	}
}

func TestQueryParametersAreAllowListed(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	for _, target := range []string{
		"/api/v1/namespaces?pretty=true", "/api/v1/namespaces?dryRun=All", "/api/v1/namespaces?fieldManager=x",
		"/api/v1/namespaces?watch=true&watch=false", "/api/v1/namespaces?limit=1&limit=2", "/api/v1/namespaces?watch=yes",
		"/api/v1/namespaces?a;b", "/api/v1/namespaces?limit=%zz", "/api/v1/namespaces?Watch=true",
		"/api/v1?watch=true", "/api/v1?limit=1", "/version?pretty=1", "/apis?labelSelector=x",
		"/api/v1/namespaces?labelSelector=" + strings.Repeat("a", 9<<10),
	} {
		if rec := serve(h, http.MethodGet, target, bearer()); rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s: %d, want 400", target, rec.Code)
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests with refused parameters reached the API server", n)
	}
}

// Only Authorization (as sent), Accept, Accept-Encoding and User-Agent reach the API server.
func TestRequestHeadersAreStripped(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	header := bearer()
	for key, value := range map[string]string{
		"Accept": "application/json", "User-Agent": "monitor/0.0.55",
		"Impersonate-User": "system:admin", "Impersonate-Group": "system:masters", "Impersonate-Uid": "0",
		"Impersonate-Extra-Scopes": "x", "X-Remote-User": "admin", "X-Remote-Group": "system:masters",
		"X-Remote-Extra-Foo": "x", "Cookie": "a=b", "X-Forwarded-For": "1.2.3.4, " + testSource, "X-Forwarded-Host": "x",
		"X-Forwarded-Proto": "http", "Forwarded": "for=1.2.3.4", "Proxy-Authorization": "Bearer other",
		"X-Csrf-Token": "x", "Accept-Encoding": "gzip", "Connection": "Upgrade", "Upgrade": "websocket",
		"Sec-Websocket-Protocol": "base64.binary.k8s.io", "Te": "trailers", "Content-Type": "application/json",
	} {
		header.Set(key, value)
	}
	if rec := serve(h, http.MethodGet, "/api/v1/namespaces?watch=true", header); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	got := up.requests()[0].Header
	if got.Get("Authorization") != testToken || got.Get("Accept") != "application/json" || got.Get("User-Agent") != "monitor/0.0.55" || got.Get("Accept-Encoding") != "gzip" {
		t.Errorf("forwarded headers changed: %v", got)
	}
	for key := range got {
		switch key {
		case "Authorization", "Accept", "Accept-Encoding", "User-Agent":
		default:
			t.Errorf("header %s reached the API server", key)
		}
	}
}

func TestHealthzNeedsNoTokenAndNoUpstream(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	if rec := serve(h, http.MethodGet, "/healthz", nil); rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Errorf("/healthz: %d %q", rec.Code, rec.Body.String())
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("/healthz called the API server")
	}
}

func TestRequestWithBodyIsRefused(t *testing.T) {
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, nil)
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/namespaces", strings.NewReader("{}"))
	req.RequestURI = "/api/v1/namespaces"
	req.Header.Set("Authorization", testToken)
	req.Header.Set("X-Forwarded-For", testSource)
	rec := &recorderForTest{header: http.Header{}}
	h.ServeHTTP(rec, req)
	if rec.code != http.StatusBadRequest || len(up.requests()) != 0 {
		t.Errorf("GET with a body: %d, forwarded %d", rec.code, len(up.requests()))
	}
}

type recorderForTest struct {
	header http.Header
	code   int
}

func (r *recorderForTest) Header() http.Header         { return r.header }
func (r *recorderForTest) Write(b []byte) (int, error) { return len(b), nil }
func (r *recorderForTest) WriteHeader(code int)        { r.code = code }

func TestResourceVersionsFromEnv(t *testing.T) {
	env := map[string]string{"INFERENCE_SERVICE_RESOURCE": "serving.kserve.io/v1/inferenceservices"}
	resources, err := ResourcesFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	rules := NewRules(resources)
	if k, _ := rules.match("/apis/serving.kserve.io/v1/inferenceservices"); k != collection {
		t.Error("the configured version is not allowed")
	}
	if k, _ := rules.match("/apis/serving.kserve.io/v1beta1/inferenceservices"); k != refused {
		t.Error("the default version is still allowed")
	}
	for _, bad := range []string{
		"/v1/secrets", "serving.kserve.io/v1/secrets", "rbac.authorization.k8s.io/v1/inferenceservices",
		"serving.kserve.io/v1/inferenceservices/x", "serving.kserve.io/../inferenceservices", "serving.kserve.io/V1/inferenceservices",
		"serving.kserve.io//inferenceservices", "serving.kserve.io/v1beta/inferenceservices",
	} {
		env["INFERENCE_SERVICE_RESOURCE"] = bad
		if _, err := ResourcesFromEnv(func(k string) string { return env[k] }); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
