package report

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/config"
	"monitor/internal/litellm"
)

// activity is LiteLLM's answer with spend for the model group "sohbet" on each day.
func activity(spend map[string]float64) string {
	var results []string
	for day, value := range spend {
		results = append(results, fmt.Sprintf(`{"date":%q,"breakdown":{"model_groups":{"sohbet":{"metrics":{"spend":%v,"api_requests":1}}}}}`, day, value))
	}
	return `{"results":[` + strings.Join(results, ",") + `],"metadata":{"has_more":false}}`
}

// fakeLiteLLM answers by start_date (a month's first day or refresh's first
// day); a start not in answers is an empty month, one in failing an error.
type fakeLiteLLM struct {
	mu       sync.Mutex
	requests []string // "start..end"
	answers  map[string]map[string]float64
	failing  map[string]bool
}

func (f *fakeLiteLLM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, q.Get("start_date")+".."+q.Get("end_date"))
	if f.failing[q.Get("start_date")] {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	fmt.Fprint(w, activity(f.answers[q.Get("start_date")]))
}

func (f *fakeLiteLLM) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func newFakeSource(t *testing.T, fake *fakeLiteLLM) *Source {
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	s := NewSource(nil, litellm.NewClient(server.URL, "sk-ornek", time.Second), config.ServingRules{}, time.UTC, t.TempDir())
	s.writable = true
	return s
}

func captureLog(t *testing.T) *bytes.Buffer {
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &out
}

// Prices corrected in LiteLLM reach a rolled month and the kept days; Thanos
// figures stay, a month LiteLLM fails on keeps its figures, a month it answers
// empty loses only its LiteLLM figures.
func TestResyncReplacesOnlyLiteLLMFigures(t *testing.T) {
	fake := &fakeLiteLLM{
		answers: map[string]map[string]float64{
			"2026-03-01": {"2026-03-01": 2, "2026-03-02": 0.5},
			"2026-10-01": {"2026-10-05": 3, "2026-10-06": 2},
			"2026-12-01": {"2026-12-05": 4}, // the current month
		},
		failing: map[string]bool{"2026-04-01": true},
	}
	s := newFakeSource(t, fake)
	gpu := map[string]float64{meanKey: 50, daysKey: 2}
	s.state.Months["2026-03"] = monthRecord{Values: Values{Spend: {"sohbet": 1, "eski": 9}, GatewayRequests: {"sohbet": 4}, Rows: {"ornek-skor": 7}, GPUUtilization: gpu}, Days: 31}
	s.state.Months["2026-04"] = monthRecord{Values: Values{Spend: {"sohbet": 5}, Rows: {"ornek-skor": 1}}, Days: 30}
	s.state.Months["2026-05"] = monthRecord{Values: Values{Spend: {"sohbet": 5}, Rows: {"ornek-skor": 2}}, Days: 31}
	s.state.Months["2026-06"] = monthRecord{Values: Values{Spend: {"sohbet": 5}}, Days: 30}
	s.state.Days["2026-10-05"] = Values{Spend: {"sohbet": 1}, Rows: {"ornek-skor": 3}}
	s.state.Days["2026-11-02"] = Values{Spend: {"sohbet": 1}}
	s.state.Days["2026-12-05"] = Values{Spend: {"sohbet": 1}} // the current month
	logged := captureLog(t)

	s.resync(context.Background(), time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC))

	march := s.state.Months["2026-03"]
	if march.Values[Spend]["sohbet"] != 2.5 || len(march.Values[Spend]) != 1 || march.Values[GatewayRequests]["sohbet"] != 2 ||
		march.Values[Rows]["ornek-skor"] != 7 || march.Values[GPUUtilization][meanKey] != 50 || march.Days != 31 {
		t.Errorf("March = %+v", march)
	}
	if april := s.state.Months["2026-04"]; april.Values[Spend]["sohbet"] != 5 {
		t.Errorf("a failed read changed April: %+v", april)
	}
	if may := s.state.Months["2026-05"]; may.Values[Spend] != nil || may.Values[Rows]["ornek-skor"] != 2 {
		t.Errorf("May = %+v", may)
	}
	if _, ok := s.state.Months["2026-06"]; ok {
		t.Error("June, which had only LiteLLM figures, was kept")
	}
	if day := s.state.Days["2026-10-05"]; day[Spend]["sohbet"] != 3 || day[Rows]["ornek-skor"] != 3 {
		t.Errorf("2026-10-05 = %v", day)
	}
	if day := s.state.Days["2026-10-06"]; day[Spend]["sohbet"] != 2 {
		t.Errorf("2026-10-06 = %v", day)
	}
	if _, ok := s.state.Days["2026-11-02"]; ok {
		t.Error("a day LiteLLM no longer has was kept")
	}
	if s.state.Days["2026-12-05"][Spend]["sohbet"] != 4 {
		t.Errorf("the current month: 2026-12-05 = %v", s.state.Days["2026-12-05"])
	}
	if got := strings.Count(logged.String(), "resync 2026-04"); got != 1 {
		t.Errorf("April's error logged %d times", got)
	}
	if !strings.Contains(logged.String(), "report: LiteLLM resync: 12 months checked, 6 changed") || strings.Contains(logged.String(), "sohbet") {
		t.Errorf("log: %s", logged)
	}
	if _, err := os.Stat(filepath.Join(s.dir, fileName)); err != nil {
		t.Errorf("a changed report was not written: %v", err)
	}
}

// keepFrom is a month's first day in use; were a month split, its days before
// keepFrom go to its record and the rest stay days, each counted once.
func TestResyncMonthSplitsAtKeepFrom(t *testing.T) {
	s := newState()
	s.Months["2026-10"] = monthRecord{Values: Values{Spend: {"a": 100}, Rows: {"r": 1}}, Days: 3}
	s.Days["2026-10-15"] = Values{Spend: {"a": 9}}
	answer := map[string]Values{
		"2026-10-01": {Spend: {"a": 1}}, "2026-10-14": {Spend: {"a": 2}},
		"2026-10-15": {Spend: {"a": 4}}, "2026-10-31": {Spend: {"a": 8}},
		"2026-11-01": {Spend: {"a": 16}}, // the next month
	}
	if !s.resyncMonth("2026-10", answer, "2026-10-15", "2026-10-31") {
		t.Fatal("nothing changed")
	}
	record := s.Months["2026-10"]
	if record.Values[Spend]["a"] != 3 || record.Values[Rows]["r"] != 1 || record.Days != 3 {
		t.Errorf("record = %+v", record)
	}
	if len(s.Days) != 2 || s.Days["2026-10-15"][Spend]["a"] != 4 || s.Days["2026-10-31"][Spend]["a"] != 8 {
		t.Errorf("days = %v", s.Days)
	}
	if s.resyncMonth("2026-10", answer, "2026-10-15", "2026-10-31") {
		t.Error("the same answer changed the month again")
	}
}

// A resync runs on the first tick and then not again before 24 hours; each
// tick between reads LiteLLM in refreshRequests chunks (refresh: 14 days, 2
// chunks, 192 a day). An unchanged answer writes nothing. On 29 December the
// 12 complete months are 59 chunks (a month of 29 to 31 days is 5, February
// 4, any 12 months) and 1 to 29 December 5 more: at most 64 a day.
func TestResyncRunsOnStartThenDaily(t *testing.T) {
	const refreshRequests, resyncRequests = 2, 11*5 + 4 + 5
	fake := &fakeLiteLLM{answers: map[string]map[string]float64{"2026-02-01": {"2026-02-03": 1.1}, "2026-11-01": {"2026-11-03": 0.7}}}
	s := newFakeSource(t, fake)
	captureLog(t)
	start := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	s.tick(context.Background(), start)
	want := resyncRequests + refreshRequests
	if got := fake.count(); got != want {
		t.Fatalf("first tick: %d requests, want %d", got, want)
	}
	if s.state.Months["2026-02"].Values[Spend]["sohbet"] != 1.1 || s.state.Days["2026-11-03"][Spend]["sohbet"] != 0.7 {
		t.Fatalf("state = %+v", s.state)
	}
	for _, after := range []time.Duration{15 * time.Minute, 12 * time.Hour, 24*time.Hour - time.Minute} {
		s.tick(context.Background(), start.Add(after))
		want += refreshRequests
		if got := fake.count(); got != want {
			t.Fatalf("tick after %v: %d requests, want %d", after, got, want)
		}
	}
	path := filepath.Join(s.dir, fileName)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.tick(context.Background(), start.Add(24*time.Hour))
	if want += resyncRequests + refreshRequests; fake.count() != want {
		t.Fatalf("%d requests, want %d", fake.count(), want)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("an unchanged report was written again")
	}
}

// A resync that read no month is tried again on the next tick, not twice in
// one: a tick that comes right after a slow one does not resync again.
func TestFailedResyncIsRetriedOncePerTick(t *testing.T) {
	fake := &fakeLiteLLM{failing: map[string]bool{}}
	for back := 1; back <= 12; back++ {
		fake.failing[time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).AddDate(0, -back, 0).Format(dateLayout)] = true
	}
	s := newFakeSource(t, fake)
	captureLog(t)
	start := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	s.tick(context.Background(), start)
	// each complete month fails on its first chunk (12), the current month
	// answers (5, but it is not what a resync is for), refresh 2
	const first = 12 + 5 + 2
	if got := fake.count(); got != first {
		t.Fatalf("first tick: %d requests", got)
	}
	s.tick(context.Background(), start.Add(time.Minute))
	if got := fake.count(); got != first+2 {
		t.Fatalf("a tick right after: %d requests, want refresh only", got)
	}
	s.tick(context.Background(), start.Add(Interval))
	if got := fake.count(); got != 2*first+2 {
		t.Fatalf("next tick: %d requests, want a resync again", got)
	}
}

// The daily resync corrects a day of the current month older than the 14
// days refresh reads, drops a closed day LiteLLM no longer has, and keeps
// today's stored figures while LiteLLM has no row for today yet.
func TestResyncCorrectsTheCurrentMonth(t *testing.T) {
	fake := &fakeLiteLLM{answers: map[string]map[string]float64{"2026-12-08": {"2026-12-09": 3}}}
	s := newFakeSource(t, fake)
	s.state.Days["2026-12-09"] = Values{Spend: {"sohbet": 1}, Rows: {"ornek": 2}} // 20 days old
	s.state.Days["2026-12-20"] = Values{Spend: {"sohbet": 1}}
	s.state.Days["2026-12-29"] = Values{Spend: {"sohbet": 5}} // today, from refresh
	captureLog(t)
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	s.resync(context.Background(), now)
	if day := s.state.Days["2026-12-09"]; day[Spend]["sohbet"] != 3 || day[Rows]["ornek"] != 2 {
		t.Errorf("2026-12-09 = %v", day)
	}
	if _, ok := s.state.Days["2026-12-20"]; ok {
		t.Error("a closed day LiteLLM no longer has was kept")
	}
	if s.state.Days["2026-12-29"][Spend]["sohbet"] != 5 {
		t.Errorf("today = %v, want the stored figures", s.state.Days["2026-12-29"])
	}
	// once LiteLLM has today, its answer is used
	fake.mu.Lock()
	fake.answers["2026-12-29"] = map[string]float64{"2026-12-29": 7}
	fake.mu.Unlock()
	s.resync(context.Background(), now)
	if s.state.Days["2026-12-29"][Spend]["sohbet"] != 7 {
		t.Errorf("today = %v, want LiteLLM's", s.state.Days["2026-12-29"])
	}

	// 1 December 01:00 in Istanbul is still 30 November in UTC: LiteLLM's
	// November is not closed, its stored today stays; December is not read yet
	istanbul, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Skip(err)
	}
	fake = &fakeLiteLLM{}
	s = newFakeSource(t, fake)
	s.state.Days["2026-11-30"] = Values{Spend: {"sohbet": 5}}
	s.resync(context.Background(), time.Date(2026, 12, 1, 1, 0, 0, 0, istanbul))
	if s.state.Days["2026-11-30"][Spend]["sohbet"] != 5 {
		t.Errorf("UTC today = %v, want the stored figures", s.state.Days["2026-11-30"])
	}
	for _, r := range fake.requests {
		if strings.HasPrefix(r, "2026-12") {
			t.Errorf("a December not begun in UTC was read: %s", r)
		}
	}
}
