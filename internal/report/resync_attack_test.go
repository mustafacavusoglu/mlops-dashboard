package report

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"monitor/internal/config"
	"monitor/internal/litellm"
)

// LiteLLM pages /user/daily/activity over the rows of LiteLLM_DailyUserSpend
// (one row per user × key × model × provider × date), newest date first, not
// over dates. readLiteLLM stops after maxActivityPages (20 × 1000 rows) and
// returns what it has with a nil error. A month with more rows than that
// (645 rows a day: ~100 keys × 6 models) comes back without its first days.
// A refresh only replaces the days it got; a resync takes the answer as the
// whole month: it deletes the stored days LiteLLM "no longer has" and sums a
// rolled month from the part it got. Each page below holds one day; page n is
// day 31-n of October, has_more stays true past page 20.
func cutLiteLLM(t *testing.T, pagesServed *int) *litellm.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		*pagesServed = max(*pagesServed, page)
		day := fmt.Sprintf("2026-10-%02d", 31-page+1)
		if page > 31 {
			fmt.Fprint(w, `{"results":[],"metadata":{"has_more":false,"total_pages":31}}`)
			return
		}
		fmt.Fprintf(w, `{"results":[{"date":%q,"breakdown":{"model_groups":{"sohbet":{"metrics":{"spend":1}}}}}],"metadata":{"has_more":true,"total_pages":31}}`, day)
	}))
	t.Cleanup(server.Close)
	return litellm.NewClient(server.URL, "sk-ornek", time.Second)
}

// readLiteLLM must either read every page or say the answer is incomplete.
func TestAttackReadLiteLLMCutAtMaxPagesIsNotASuccess(t *testing.T) {
	var pages int
	days, err := readLiteLLM(context.Background(), cutLiteLLM(t, &pages), "2026-10-01", "2026-10-31")
	if err == nil && len(days) != 31 {
		t.Fatalf("readLiteLLM returned %d of 31 days (stopped at page %d) and no error", len(days), pages)
	}
}

// A resync on a cut answer must not delete the kept days LiteLLM did not get to.
func TestAttackResyncOnCutAnswerDeletesStoredDays(t *testing.T) {
	var pages int
	s := NewSource(nil, cutLiteLLM(t, &pages), config.ServingRules{}, time.UTC, "")
	for d := 1; d <= 31; d++ {
		s.state.Days[fmt.Sprintf("2026-10-%02d", d)] = Values{Spend: {"sohbet": 1}, Rows: {"ornek": 1}}
	}
	captureLog(t)
	// 29 Dec: October's days are kept (keepFrom 2026-10-01)
	s.resync(context.Background(), time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC))
	for d := 1; d <= 31; d++ {
		if s.state.Days[fmt.Sprintf("2026-10-%02d", d)][Spend]["sohbet"] != 1 {
			t.Fatalf("2026-10-%02d lost its spend after a resync cut at page %d", d, pages)
		}
	}
}

// Once the month is rolled, the same cut answer replaces its sum with the part read.
func TestAttackResyncOnCutAnswerShrinksRolledMonth(t *testing.T) {
	var pages int
	s := NewSource(nil, cutLiteLLM(t, &pages), config.ServingRules{}, time.UTC, "")
	s.state.Months["2026-10"] = monthRecord{Values: Values{Spend: {"sohbet": 31}}, Days: 31}
	captureLog(t)
	// 29 Jan: October is a rolled month (keepFrom 2026-11-01)
	s.resync(context.Background(), time.Date(2027, 1, 29, 9, 0, 0, 0, time.UTC))
	if got := s.state.Months["2026-10"].Values[Spend]["sohbet"]; got != 31 {
		t.Fatalf("October's spend = %v after a resync cut at page %d, want 31", got, pages)
	}
}

// A resync that fails as a whole (LiteLLM not up yet when the pod starts, the
// usual order on a cluster) is not tried again for 24 hours: resyncedAt is set
// before the read. A new install then shows no past year for a day, and a
// price correction waits a day longer than documented. The next refresh (15
// minutes later) reaches LiteLLM; the resync should too.
func TestAttackFailedFirstResyncIsNotRetriedBeforeADay(t *testing.T) {
	fake := &fakeLiteLLM{answers: map[string]map[string]float64{"2026-03-01": {"2026-03-03": 2}}}
	// every month fails on the first tick
	fake.failing = map[string]bool{}
	for back := 1; back <= 12; back++ {
		start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).AddDate(0, -back, 0)
		fake.failing[start.Format(dateLayout)] = true
	}
	s := newFakeSource(t, fake)
	captureLog(t)
	start := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	s.tick(context.Background(), start)
	fake.mu.Lock()
	fake.failing = nil // LiteLLM is up now
	fake.mu.Unlock()
	s.tick(context.Background(), start.Add(15*time.Minute))
	if got := s.state.Months["2026-03"].Values[Spend]["sohbet"]; got != 2 {
		t.Fatalf("March's spend = %v after LiteLLM came up: the failed resync was not retried", got)
	}
}
