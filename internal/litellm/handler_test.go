package litellm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLiteLLM serves 250 keys over 3 pages and records every request.
func fakeLiteLLM(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer sk-master" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/key/list":
			var page int
			fmt.Sscan(r.URL.Query().Get("page"), &page)
			n := map[int]int{1: 100, 2: 100, 3: 50}[page]
			keys := make([]map[string]int, n)
			for i := range keys {
				keys[i] = map[string]int{"spend": (page-1)*100 + i}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys, "total_pages": 3})
		case "/v2/team/list":
			_, _ = w.Write([]byte(`{"teams":[{"team_id":"t1"}],"total_pages":1}`))
		case "/user/list":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"detail":"Enterprise only"}`))
		case "/model/info":
			_, _ = w.Write([]byte(`{"data":[{"model_name":"gpt","litellm_params":{"model":"openai/gpt","api_base":"http://internal:9000","tags":["prod"]},"model_info":{"id":"m1","access_groups":["premium"]}}]}`))
		case "/tag/list":
			_, _ = w.Write([]byte(`[{"name":"prod"}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

func TestSnapshot(t *testing.T) {
	upstream, seen := fakeLiteLLM(t)
	handler := NewHandler(upstream.URL+"/", "sk-master", 5*time.Second)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	var got struct {
		Keys   []map[string]int  `json:"keys"`
		Teams  []json.RawMessage `json:"teams"`
		Users  []json.RawMessage `json:"users"`
		Models []json.RawMessage `json:"models"`
		Tags   []json.RawMessage `json:"tags"`
		Groups []json.RawMessage `json:"accessGroups"`
		Errors map[string]string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Keys) != 250 || got.Keys[249]["spend"] != 249 {
		t.Fatalf("pagination: %d keys", len(got.Keys))
	}
	if len(got.Teams) != 1 || len(got.Tags) != 1 || len(got.Models) != 1 {
		t.Fatalf("lists: teams %d tags %d models %d", len(got.Teams), len(got.Tags), len(got.Models))
	}
	// one failing list is reported with its status, not fatal; LiteLLM's error text stays on the server
	if len(got.Users) != 0 || !strings.Contains(got.Errors["users"], "HTTP 403") || strings.Contains(body, "Enterprise only") {
		t.Fatalf("users error = %q", got.Errors["users"])
	}
	// an optional list this LiteLLM lacks (404) is empty, not an error
	if _, reported := got.Errors["accessGroups"]; reported || got.Groups == nil || len(got.Groups) != 0 {
		t.Fatalf("accessGroups = %v, error %q", got.Groups, got.Errors["accessGroups"])
	}
	// upstream settings of a deployment never reach the browser
	if strings.Contains(body, "internal:9000") || !strings.Contains(string(got.Models[0]), `"access_groups":["premium"]`) || !strings.Contains(string(got.Models[0]), `"tags":["prod"]`) {
		t.Fatalf("models not cleaned: %s", got.Models[0])
	}
	if strings.Contains(body, "sk-master") {
		t.Fatal("response leaks the master key")
	}
	for _, request := range seen() {
		if !strings.HasPrefix(request, "GET ") {
			t.Fatalf("non-GET request to LiteLLM: %s", request)
		}
	}

	before := len(seen())
	post := httptest.NewRecorder()
	handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/litellm", nil))
	if post.Code != http.StatusMethodNotAllowed || len(seen()) != before {
		t.Fatalf("POST: status %d, reached LiteLLM %v", post.Code, len(seen()) != before)
	}
}

func TestNotConfigured(t *testing.T) {
	rec := httptest.NewRecorder()
	NewHandler("", "", time.Second).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/litellm", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "LITELLM_URL") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
}

// A named client (another environment's LiteLLM) says which environment
// failed, and still never passes LiteLLM's text on.
func TestNamedClientSaysWhichEnvironmentFailed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad key sk-gizli", http.StatusUnauthorized)
	}))
	defer server.Close()
	_, err := NewClient(server.URL, "sk-gizli", time.Second).Named("prod").Get(context.Background(), "/key/list", nil)
	if err == nil || err.Error() != "prod LiteLLM /key/list: HTTP 401" {
		t.Fatalf("error = %v", err)
	}
}
