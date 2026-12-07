// Package litellm serves a read-only snapshot of a LiteLLM proxy: keys, teams,
// users, model deployments and tags. The master key stays on the server; the
// browser only receives the lists, and nothing is ever written to LiteLLM.
package litellm

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// list is one LiteLLM list endpoint. Nothing outside this table is reachable.
type list struct {
	name      string
	path      string
	query     url.Values
	itemsKey  string // "" = the response is a bare array
	sizeParam string // page-size parameter of paged lists, "" = not paged
	optional  bool   // a 404 means this LiteLLM version has no such list: served empty, no error
}

var lists = []list{
	{"keys", "/key/list", url.Values{"return_full_object": {"true"}, "include_team_keys": {"true"}}, "keys", "size", false},
	{"teams", "/v2/team/list", nil, "teams", "page_size", false},
	{"users", "/user/list", nil, "users", "page_size", false},
	{"models", "/model/info", nil, "data", "", false},
	{"tags", "/tag/list", nil, "", "", false},
	// Unified access groups (newer LiteLLM): keys and teams reach their models too.
	{"accessGroups", "/v1/access_group", nil, "", "", true},
}

type Handler struct {
	client *client
}

// NewHandler returns the /api/litellm handler. With an empty baseURL the
// LiteLLM pages are off and the handler explains that instead.
func NewHandler(baseURL, masterKey string, timeout time.Duration) *Handler {
	if baseURL == "" {
		return &Handler{}
	}
	return &Handler{client: &client{base: strings.TrimRight(baseURL, "/"), key: masterKey, http: &http.Client{Timeout: timeout}}}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.client == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "LiteLLM bağlantısı ayarlı değil (LITELLM_URL, LITELLM_MASTER_KEY)."})
		return
	}
	w.Header().Set("Vary", "Accept-Encoding")
	var out io.Writer = w
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		out = gz
	}
	if err := json.NewEncoder(out).Encode(h.snapshot(r.Context())); err != nil {
		log.Printf("litellm response: %v", err)
	}
}

// snapshot reads every list in parallel. A failing list (e.g. an Enterprise-only
// endpoint) is reported under "errors" and the rest is still served.
func (h *Handler) snapshot(ctx context.Context) map[string]any {
	out := map[string]any{"generatedAt": time.Now().UTC()}
	errs := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, l := range lists {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := h.client.items(ctx, l)
			var missing *httpError
			if l.optional && errors.As(err, &missing) && missing.status == http.StatusNotFound {
				items, err = []json.RawMessage{}, nil
			}
			if err == nil && l.name == "models" {
				items, err = publicModels(items)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				log.Printf("litellm %s: %v", l.name, err)
				errs[l.name] = err.Error()
				items = []json.RawMessage{}
			}
			out[l.name] = items
		}()
	}
	wg.Wait()
	out["errors"] = errs
	return out
}

// publicModels keeps the parts of a deployment the UI shows. litellm_params
// also carries api_base and other upstream settings, which stay on the server.
func publicModels(items []json.RawMessage) ([]json.RawMessage, error) {
	type deployment struct {
		ModelName     string `json:"model_name"`
		LitellmParams struct {
			Model string   `json:"model"`
			Tags  []string `json:"tags,omitempty"`
		} `json:"litellm_params"`
		ModelInfo json.RawMessage `json:"model_info"`
	}
	out := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		var d deployment
		if err := json.Unmarshal(item, &d); err != nil {
			return nil, err
		}
		clean, err := json.Marshal(d)
		if err != nil {
			return nil, err
		}
		out = append(out, clean)
	}
	return out, nil
}
