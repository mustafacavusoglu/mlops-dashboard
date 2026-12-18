// Package litellm serves a read-only snapshot of a LiteLLM proxy: keys, teams,
// users, model deployments and tags. The master key stays on the server, the
// browser receives only the fields listed in this file, and nothing is ever
// written to LiteLLM.
package litellm

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"monitor/internal/webui"
)

// snapshotTTL is how long one read of LiteLLM answers every request, so the
// number of calls made with the master key does not grow with the viewers.
const snapshotTTL = 30 * time.Second

// readDeadline bounds one whole read of LiteLLM (every list, every page).
const readDeadline = 45 * time.Second

// allow is the shape of what may leave the server: a field maps to nil (keep
// its value) or to the shape of its object, or of the objects in its array.
// A field that is not named is dropped. LiteLLM keeps callback credentials
// and other settings in the same objects (metadata, config, litellm_params).
type allow map[string]allow

var (
	keyFields = allow{
		"token":     nil, // replaced by rowID below: the stored hash never leaves
		"key_alias": nil, "user_id": nil, "team_id": nil, "org_id": nil, "models": nil, "access_group_ids": nil,
		"metadata": {"tags": nil, "model_rpm_limit": nil, "model_tpm_limit": nil},
		"spend":    nil, "max_budget": nil, "budget_duration": nil, "tpm_limit": nil, "rpm_limit": nil, "max_parallel_requests": nil,
		"blocked": nil, "expires": nil, "created_at": nil, "created_by": nil, "updated_at": nil, "last_active": nil,
	}
	teamFields = allow{
		"team_id": nil, "team_alias": nil, "organization_id": nil, "models": nil, "access_group_ids": nil,
		"metadata":      {"tags": nil},
		"members_count": nil, "members_with_roles": {"user_id": nil, "user_email": nil, "role": nil},
		"max_budget": nil, "spend": nil, "tpm_limit": nil, "rpm_limit": nil, "blocked": nil, "created_at": nil,
	}
	userFields = allow{
		"user_id": nil, "user_email": nil, "user_alias": nil, "user_role": nil, "teams": nil, "models": nil,
		"key_count": nil, "spend": nil, "max_budget": nil, "created_at": nil,
	}
	modelFields = allow{
		"model_name":     nil,
		"litellm_params": {"model": nil, "tags": nil}, // api_base, api_key and the rest stay on the server
		"model_info": {
			"id": nil, "mode": nil, "db_model": nil, "access_groups": nil, "team_id": nil, "litellm_provider": nil, "key": nil,
			"max_input_tokens": nil, "max_output_tokens": nil, "input_cost_per_token": nil, "output_cost_per_token": nil,
		},
	}
	tagFields         = allow{"name": nil, "description": nil, "models": nil, "created_at": nil}
	accessGroupFields = allow{"access_group_id": nil, "access_group_name": nil, "access_model_names": nil}
)

// list is one LiteLLM list endpoint. Nothing outside this table is reachable.
type list struct {
	name      string
	path      string
	query     url.Values
	itemsKey  string // "" = the response is a bare array
	sizeParam string // page-size parameter of paged lists, "" = not paged
	optional  bool   // a 404 means this LiteLLM version has no such list: served empty, no error
	fields    allow
}

var lists = []list{
	{"keys", "/key/list", url.Values{"return_full_object": {"true"}, "include_team_keys": {"true"}}, "keys", "size", false, keyFields},
	{"teams", "/v2/team/list", nil, "teams", "page_size", false, teamFields},
	{"users", "/user/list", nil, "users", "page_size", false, userFields},
	{"models", "/model/info", nil, "data", "", false, modelFields},
	{"tags", "/tag/list", nil, "", "", false, tagFields},
	// Unified access groups (newer LiteLLM): keys and teams reach their models too.
	{"accessGroups", "/v1/access_group", nil, "", "", true, accessGroupFields},
}

type Handler struct {
	client *Client
	off    string // why the LiteLLM pages are off (client nil)

	mu       sync.Mutex
	cached   map[string]any
	cachedAt time.Time
}

// NewHandler returns the /api/litellm handler. With an empty baseURL the
// LiteLLM pages are off and the handler explains that instead.
func NewHandler(baseURL, masterKey string, timeout time.Duration) *Handler {
	if baseURL == "" {
		return &Handler{off: "LiteLLM bağlantısı ayarlı değil (LITELLM_URL, LITELLM_MASTER_KEY)."}
	}
	return &Handler{client: NewClient(baseURL, masterKey, timeout)}
}

// NewRemoteHandler is another environment's /api/litellm handler, on
// NewRemoteClient. Its off text names environments.yaml, not the local settings
// (the UI matches "ayarlı değil").
func NewRemoteHandler(baseURL, masterKey string, timeout time.Duration, roots *x509.CertPool) *Handler {
	if baseURL == "" {
		return &Handler{off: "Bu ortamda LiteLLM adresi ayarlı değil (environments.yaml: litellmURL)."}
	}
	return &Handler{client: NewRemoteClient(baseURL, masterKey, timeout, roots)}
}

// Named names the environment in the log lines and errors of its client (Client.Named).
func (h *Handler) Named(env string) *Handler {
	if h.client != nil {
		h.client.Named(env)
	}
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !webui.GetOnly(w, r) {
		return
	}
	if h.client == nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": h.off})
		return
	}
	webui.WriteJSON(w, r, h.current(r.Context()))
}

// current returns the snapshot, reading LiteLLM again when the last read is
// older than snapshotTTL. Requests that arrive during a read wait for it.
func (h *Handler) current(ctx context.Context) map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.cachedAt) >= snapshotTTL {
		// not tied to the request that happened to trigger it, and bounded so a slow
		// LiteLLM cannot hold every waiting request for long
		read, cancel := context.WithTimeout(context.WithoutCancel(ctx), readDeadline)
		h.cached, h.cachedAt = h.snapshot(read), time.Now()
		cancel()
	}
	return h.cached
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
			var public []any
			if err == nil {
				public, err = publicItems(items, l)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				// the error names the list and the status, never upstream text
				log.Printf("litellm %s: %v", l.name, err)
				errs[l.name] = err.Error()
				public = []any{}
			}
			out[l.name] = public
		}()
	}
	wg.Wait()
	out["errors"] = errs
	return out
}

// publicItems keeps the allowed fields of every item of a list.
func publicItems(items []json.RawMessage, l list) ([]any, error) {
	out := make([]any, 0, len(items))
	for _, item := range items {
		var value any
		if err := json.Unmarshal(item, &value); err != nil {
			return nil, errors.New("LiteLLM " + l.path + ": unexpected response")
		}
		value = pick(value, l.fields)
		if key, ok := value.(map[string]any); ok && l.name == "keys" {
			if token, _ := key["token"].(string); token != "" {
				key["token"] = rowID(token)
			}
		}
		out = append(out, value)
	}
	return out, nil
}

// pick keeps the allowed fields of an object, or of every object in an array.
func pick(value any, fields allow) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(fields))
		for name, nested := range fields {
			field, found := v[name]
			if !found {
				continue
			}
			if nested != nil {
				field = pick(field, nested)
			} else if field != nil {
				if field = typed(name, field); field == nil {
					continue // not the type the UI expects: left out
				}
			}
			out[name] = field
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = pick(item, fields)
		}
		return out
	}
	if fields != nil {
		return nil // a scalar where an object was expected is not passed on
	}
	return value
}

// Fields that are not plain text. Every other allowed field is text.
var (
	textLists  = map[string]bool{"models": true, "access_group_ids": true, "tags": true, "teams": true, "access_groups": true, "access_model_names": true}
	numbers    = map[string]bool{"spend": true, "max_budget": true, "tpm_limit": true, "rpm_limit": true, "max_parallel_requests": true, "members_count": true, "key_count": true, "max_input_tokens": true, "max_output_tokens": true, "input_cost_per_token": true, "output_cost_per_token": true}
	flags      = map[string]bool{"blocked": true, "db_model": true}
	numberMaps = map[string]bool{"model_rpm_limit": true, "model_tpm_limit": true}
)

// typed passes a value on only in the type the UI expects for that field;
// anything else gives nil and the field is left out. Key and team metadata is written by their
// owners, and one text where a list belongs must not break the page for all.
func typed(name string, value any) any {
	switch v := value.(type) {
	case string:
		if !textLists[name] && !numbers[name] && !flags[name] && !numberMaps[name] {
			return v
		}
	case float64:
		if numbers[name] {
			return v
		}
	case bool:
		if flags[name] {
			return v
		}
	case []any:
		if textLists[name] {
			out := make([]any, 0, len(v))
			for _, item := range v {
				if text, ok := item.(string); ok {
					out = append(out, text)
				}
			}
			return out
		}
	case map[string]any:
		if numberMaps[name] {
			out := make(map[string]any, len(v))
			for key, item := range v {
				if n, ok := item.(float64); ok {
					out[key] = n
				}
			}
			return out
		}
	}
	return nil
}

// rowID names a key in the UI without sending the hash LiteLLM stores for it.
func rowID(token string) string {
	sum := sha256.Sum256([]byte("mlops-monitor/key/" + token))
	return hex.EncodeToString(sum[:8])
}
