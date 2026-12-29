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
	for _, body := range []string{`{"results":"sk-ornek-gizli"}`, `<html>sk-ornek-gizli`, `{"detail":"sk-ornek-gizli"}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, err := readLiteLLM(context.Background(), litellm.NewClient(server.URL, "sk-ornek", time.Second), "2026-11-01", "2026-11-30")
		server.Close()
		if err == nil || strings.Contains(err.Error(), "gizli") {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}

// chunks checks that ranges ("start..end") are chunks of at most chunkDays
// days that follow each other without a gap or an overlap from from to to.
func chunks(t *testing.T, ranges []string, from, to string) {
	t.Helper()
	next := from
	for _, r := range ranges {
		start, _ := time.Parse(dateLayout, r[:10])
		end, _ := time.Parse(dateLayout, r[12:])
		if r[:10] != next || end.Before(start) || end.Sub(start) > (chunkDays-1)*24*time.Hour {
			t.Fatalf("chunk %s after %v (want start %s)", r, ranges, next)
		}
		next = end.AddDate(0, 0, 1).Format(dateLayout)
	}
	if last := ranges[len(ranges)-1]; last[12:] != to {
		t.Fatalf("chunks end %s, want %s", last[12:], to)
	}
}

// On start LiteLLM fills the last 12 complete months, a stored one included,
// and the current month up to today, in 7-day chunks (59 requests for 12
// months, here 2 for 1-11 December; 2 for a refresh of 14 days); months that
// leave the kept days are summed, and the file is written only on change.
func TestResyncRefreshAndWrite(t *testing.T) {
	var ranges []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := r.URL.Query().Get("start_date")
		ranges = append(ranges, start+".."+r.URL.Query().Get("end_date"))
		fmt.Fprintf(w, `{"results":[{"date":%q,"breakdown":{"model_groups":{"sohbet":{"metrics":{"spend":2,"api_requests":4}}}}}],"metadata":{"has_more":false}}`, start)
	}))
	defer server.Close()
	dir := t.TempDir()
	s := NewSource(nil, litellm.NewClient(server.URL, "sk-ornek", time.Second), config.ServingRules{}, time.UTC, dir)
	s.state.Months["2026-03"] = monthRecord{Values: Values{Spend: {"sohbet": 1}}, Days: 1}
	s.writable = true
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	s.resync(context.Background(), now)
	if len(ranges) != 59+2 {
		t.Fatalf("resync: %d requests, want 61", len(ranges))
	}
	chunks(t, ranges, "2025-12-01", "2026-12-11")
	for _, r := range ranges {
		if r[:7] != r[12:19] {
			t.Fatalf("resync chunk %s crosses a month", r)
		}
	}
	s.refresh(context.Background(), now)
	if len(ranges) != 61+2 {
		t.Fatalf("refresh: %d requests, want 2", len(ranges)-61)
	}
	chunks(t, ranges[61:], "2026-11-28", "2026-12-11")
	// each chunk answers its first day with 2: January has 5 chunks, February 4
	if len(s.state.Months) != 10 || s.state.Months["2026-01"].Values[Spend]["sohbet"] != 10 ||
		s.state.Months["2026-02"].Values[Spend]["sohbet"] != 8 || s.state.Months["2026-03"].Values[Spend]["sohbet"] != 10 {
		t.Fatalf("months = %v", s.state.Months)
	}
	// resync: October and November 01 08 15 22 29, December 01 08; refresh: 28 November, 5 December
	if len(s.state.Days) != 14 {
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

// A refresh whose chunk is cut keeps every stored day, earlier chunks' days
// are not used either, and the LiteLLM health says it could not read.
func TestRefreshOnCutChunkKeepsStoredDays(t *testing.T) {
	var pages int
	s := NewSource(nil, cutLiteLLM(t, &pages), config.ServingRules{}, time.UTC, "")
	s.state.Days["2026-10-30"] = Values{Spend: {"sohbet": 5}}
	captureLog(t)
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s.refresh(context.Background(), now)
	if pages != maxActivityPages || len(s.state.Days) != 1 || s.state.Days["2026-10-30"][Spend]["sohbet"] != 5 {
		t.Fatalf("pages %d, days = %v", pages, s.state.Days)
	}
	if h := s.Response(now).Sources.LiteLLM; h == nil || h.State != "degraded" || h.Error != errLiteLLM {
		t.Fatalf("health = %+v", h)
	}
}
