package report

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"monitor/internal/config"
	"monitor/internal/litellm"
)

// One day as LiteLLM answers it, with the parts that must never be read.
const activityDay = `{"date":%q,"metrics":{"spend":99},
 "breakdown":{"model_groups":{
   "sohbet":{"metrics":{"spend":1.25,"api_requests":10,"total_tokens":500,"prompt_tokens":1},"metadata":{"x":"y"},
             "api_key_breakdown":{"sk-hash-ornek":{"metrics":{"spend":1.25},"metadata":{"key_alias":"gizli-anahtar","user_id":"ornek-kullanici"}}}},
   "ozet":{"metrics":{"spend":0.5,"api_requests":2,"prompt_tokens":30,"completion_tokens":12}},
   "bad\u0007name":{"metrics":{"spend":7}}},
  "api_keys":{"sk-hash-ornek":{"metadata":{"key_alias":"gizli-anahtar"}}},
  "teams":{"Analitik":{}},"entities":{"ornek-kullanici":{}}}}`

func TestLiteLLMDailyActivityReadsOnlyModelGroupFigures(t *testing.T) {
	var pages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != activityPath || r.Header.Get("Authorization") != "Bearer sk-ornek" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("start_date") != "2026-11-01" || q.Get("end_date") != "2026-11-30" || q.Get("page_size") != "1000" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		pages = append(pages, q.Get("page"))
		day, more := "2026-11-03", true
		if q.Get("page") == "2" {
			day, more = "2026-11-04", false
		}
		fmt.Fprintf(w, `{"results":[`+activityDay+`],"metadata":{"total_pages":5,"has_more":%v,"total_spend":1}}`, day, more)
	}))
	defer server.Close()

	days, err := readLiteLLM(context.Background(), litellm.NewClient(server.URL, "sk-ornek", time.Second), "2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pages, ",") != "1,2" {
		t.Fatalf("pages read: %v", pages)
	}
	day := days["2026-11-03"]
	if day[Spend]["sohbet"] != 1.25 || day[GatewayRequests]["sohbet"] != 10 || day[GatewayTokens]["sohbet"] != 500 {
		t.Fatalf("sohbet = %v", day)
	}
	// no total_tokens: prompt + completion
	if day[GatewayTokens]["ozet"] != 42 {
		t.Fatalf("ozet tokens = %v", day[GatewayTokens]["ozet"])
	}
	out, _ := json.Marshal(days)
	for _, secret := range []string{"sk-hash", "gizli", "ornek-kullanici", "Analitik", "bad", "99"} {
		if strings.Contains(string(out), secret) {
			t.Errorf("%q was kept: %s", secret, out)
		}
	}
}

func TestLiteLLMWithoutTheDailyAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"Not Found sk-ornek"}`, http.StatusNotFound)
	}))
	defer server.Close()
	_, err := readLiteLLM(context.Background(), litellm.NewClient(server.URL, "sk-ornek", time.Second), "2026-11-01", "2026-11-30")
	if err != errNoDailyAPI {
		t.Fatalf("err = %v", err)
	}
}

func TestLiteLLMErrorsDoNotQuoteTheAnswer(t *testing.T) {
	for _, body := range []string{`{"results":"sk-ornek-gizli"}`, `<html>sk-ornek-gizli`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, err := readLiteLLM(context.Background(), litellm.NewClient(server.URL, "sk-ornek", time.Second), "2026-11-01", "2026-11-30")
		server.Close()
		if err == nil || strings.Contains(err.Error(), "gizli") {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}

// On start LiteLLM fills the complete months the store has nothing of; months
// that leave the kept days are summed, and the file is written only on change.
func TestBackfillRefreshAndWrite(t *testing.T) {
	var ranges []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := r.URL.Query().Get("start_date")
		ranges = append(ranges, start)
		fmt.Fprintf(w, `{"results":[{"date":%q,"breakdown":{"model_groups":{"sohbet":{"metrics":{"spend":2,"api_requests":4}}}}}],"metadata":{"has_more":false}}`, start)
	}))
	defer server.Close()
	dir := t.TempDir()
	s := NewSource(nil, litellm.NewClient(server.URL, "sk-ornek", time.Second), config.ServingRules{}, time.UTC, dir)
	s.state.Months["2026-03"] = monthRecord{Values: Values{Spend: {"sohbet": 1}}, Days: 1}
	s.writable = true
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	s.backfill(context.Background(), now)
	if len(ranges) != 11 || ranges[0] != "2025-12-01" || ranges[10] != "2026-11-01" {
		t.Fatalf("backfill ranges = %v", ranges)
	}
	s.refresh(context.Background(), now)
	if ranges[11] != "2026-10-11" {
		t.Fatalf("refresh range starts %s", ranges[11])
	}
	if len(s.state.Months) != 10 || s.state.Months["2026-01"].Values[Spend]["sohbet"] != 2 || s.state.Months["2026-03"].Values[Spend]["sohbet"] != 1 {
		t.Fatalf("months = %v", s.state.Months)
	}
	if len(s.state.Days) != 3 {
		t.Fatalf("days = %v", s.state.Days)
	}
	path := filepath.Join(dir, fileName)
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.refresh(context.Background(), now)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("an unchanged report was written again")
	}
	if r := s.Response(now); r.Sources.LiteLLM == nil || r.Sources.LiteLLM.State != "ready" || r.Sources.Store.State != "ok" || r.Sources.Thanos != nil {
		t.Fatalf("sources = %+v", r.Sources)
	}
}
