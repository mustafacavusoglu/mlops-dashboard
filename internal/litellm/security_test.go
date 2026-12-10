package litellm

// Regression tests for the security review of 2026-12 (F-03, F-05, F-08).

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// F-03: only allow-listed fields of keys, teams and users leave the server.
func TestOnlyAllowedFieldsLeaveTheServer(t *testing.T) {
	const hash = "88dc28d0f030c55ed4ab77ed8faf098196cb1c05df778539800c9f1243fe6b4b"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/key/list":
			_, _ = w.Write([]byte(`{"keys":[{"token":"` + hash + `","key_name":"sk-...Xy9Q","key_alias":"kredi-batch",` +
				`"metadata":{"tags":["prod"],"model_rpm_limit":{"gpt":60},"logging":[{"callback_vars":{"langfuse_secret_key":"sk-lf-SECRET-1"}}]},` +
				`"config":{"api_key":"provider-secret-1"},"user_id":"u1"}],"total_pages":1}`))
		case "/v2/team/list":
			_, _ = w.Write([]byte(`{"teams":[{"team_id":"t1","metadata":{"tags":["chat"],"callback_settings":{"callback_vars":{"langsmith_api_key":"ls-SECRET-2"}}},` +
				`"members_with_roles":[{"user_id":"u1","user_email":"a@corp.example","role":"admin","secret":"member-SECRET-3"}]}],"total_pages":1}`))
		case "/user/list":
			_, _ = w.Write([]byte(`{"users":[{"user_id":"u1","user_email":"a@corp.example","sso_user_id":"sso-SECRET-4"}],"total_pages":1}`))
		case "/model/info":
			_, _ = w.Write([]byte(`{"data":[{"model_name":"gpt","litellm_params":{"model":"openai/gpt","api_key":"sk-SECRET-5","api_base":"http://internal:9000"},"model_info":{"id":"m1","note":"SECRET-6"}}]}`))
		case "/tag/list":
			_, _ = w.Write([]byte(`[{"name":"prod","created_by":"SECRET-7"}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer upstream.Close()

	rec := httptest.NewRecorder()
	NewHandler(upstream.URL, "sk-master", 5*time.Second).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
	body := rec.Body.String()
	for _, secret := range []string{hash, "sk-...Xy9Q", "SECRET", "provider-secret-1", "internal:9000", "sk-master", "logging", "config"} {
		if strings.Contains(body, secret) {
			t.Errorf("%q reached the browser: %s", secret, body)
		}
	}
	// what the UI reads is still there
	for _, kept := range []string{`"key_alias":"kredi-batch"`, `"tags":["prod"]`, `"model_rpm_limit":{"gpt":60}`, `"token":"` + rowID(hash) + `"`,
		`"user_email":"a@corp.example"`, `"role":"admin"`, `"tags":["chat"]`, `"model":"openai/gpt"`, `"id":"m1"`, `"name":"prod"`} {
		if !strings.Contains(body, kept) {
			t.Errorf("%s is missing: %s", kept, body)
		}
	}
}

// F-08: neither LiteLLM's error text nor its address reaches the browser.
func TestUpstreamErrorsStayOnTheServer(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Received API Key = sk-...aB3d, Key Hash (Token) =4f1c0e"}}`))
	}))
	defer upstream.Close()
	rec := httptest.NewRecorder()
	NewHandler(upstream.URL, "sk-master", 5*time.Second).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
	if body := rec.Body.String(); strings.Contains(body, "aB3d") || strings.Contains(body, "4f1c0e") || !strings.Contains(body, "HTTP 401") {
		t.Fatalf("error text: %s", body)
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	addr := dead.URL
	dead.Close()
	rec = httptest.NewRecorder()
	NewHandler(addr, "sk-master", time.Second).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
	if body := rec.Body.String(); strings.Contains(body, strings.TrimPrefix(addr, "http://")) || strings.Contains(body, "return_full_object") {
		t.Fatalf("internal address in response: %s", body)
	}
}

// F-05: concurrent and repeated requests share one read of LiteLLM.
func TestRequestsShareOneRead(t *testing.T) {
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/key/list", "/v2/team/list", "/user/list":
			_, _ = w.Write([]byte(`{"keys":[],"teams":[],"users":[],"total_pages":1}`))
		case "/model/info":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer upstream.Close()
	h := NewHandler(upstream.URL, "sk-master", 5*time.Second)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
		}()
	}
	wg.Wait()
	if got := calls.Load(); got != int64(len(lists)) {
		t.Fatalf("20 requests made %d upstream calls, want one per list (%d)", got, len(lists))
	}
}

// W-02: a field arrives in the type the UI expects or not at all.
func TestFieldsArriveInTheExpectedType(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/key/list":
			_, _ = w.Write([]byte(`{"keys":[{"token":"h","key_alias":{"x":1},"models":{"length":1},"spend":"12","blocked":"yes",` +
				`"metadata":{"tags":"prod","model_rpm_limit":{"gpt":60,"bad":"x"}}},` +
				`{"token":"h2","key_alias":"ok","models":["a",7,{"b":1},"c"],"spend":3.5,"blocked":true,"metadata":{"tags":["x",1,"y"]}}],"total_pages":1}`))
		case "/v2/team/list", "/user/list":
			_, _ = w.Write([]byte(`{"teams":[],"users":[],"total_pages":1}`))
		case "/model/info":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer upstream.Close()
	rec := httptest.NewRecorder()
	NewHandler(upstream.URL, "sk-master", 5*time.Second).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
	body := rec.Body.String()
	var got struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Keys) != 2 {
		t.Fatalf("keys: %v %s", err, body)
	}
	// the hostile key keeps only its row id and the valid part of its metadata
	bad, _ := json.Marshal(got.Keys[0])
	if len(got.Keys[0]) != 2 || !strings.Contains(string(bad), `"metadata":{"model_rpm_limit":{"gpt":60}}`) {
		t.Errorf("wrong-typed fields were passed on: %s", bad)
	}
	for _, want := range []string{`"key_alias":"ok"`, `"models":["a","c"]`, `"spend":3.5`, `"blocked":true`, `"tags":["x","y"]`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in %s", want, body)
		}
	}
}

// The client litellm.NewHandler builds sends nothing but GET and HEAD.
func TestTheLiteLLMClientRefusesAPost(t *testing.T) {
	var seen atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { seen.Add(1) }))
	defer server.Close()
	client := NewHandler(server.URL, "sk-ornek", time.Second).client.http
	req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	if resp, err := client.Do(req); err == nil || !strings.Contains(err.Error(), "the app only reads") {
		if resp != nil {
			resp.Body.Close()
		}
		t.Fatalf("POST: %v", err)
	}
	if seen.Load() != 0 {
		t.Fatalf("the server saw %d requests", seen.Load())
	}
}
