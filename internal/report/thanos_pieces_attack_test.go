package report

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"monitor/internal/config"
	"monitor/internal/thanos"
)

// The range queries come in pieces of rangeDays points (0.0.49). A fake Thanos
// that answers "1" at every step point inside [start, end] (end inclusive, as
// Prometheus does) must give every closed day exactly one point: none missed at
// a piece boundary, none counted twice — also across a summer-time change, when
// the fixed 24 h step drifts an hour off local midnight.
func TestThanosPiecesCoverEveryDayOnceAcrossDST(t *testing.T) {
	for _, tc := range []struct {
		zone string
		now  time.Time
	}{
		{"Europe/Istanbul", time.Date(2026, 12, 11, 10, 30, 0, 0, time.UTC)},
		{"Europe/Berlin", time.Date(2026, 11, 10, 10, 30, 0, 0, time.UTC)}, // 25 Oct: clocks back
		{"America/New_York", time.Date(2026, 11, 20, 10, 30, 0, 0, time.UTC)},
		// clocks forward: before the pieces followed the 24 h grid, the grid point
		// landed an hour past a piece's end and that day had no point (the 0.0.49
		// review). Closed: every day below must have its one point.
		{"Europe/Berlin", time.Date(2026, 4, 10, 10, 30, 0, 0, time.UTC)},    // 29 Mar; yesterday (range end) was 2026-04-09
		{"Europe/Berlin", time.Date(2026, 5, 1, 10, 30, 0, 0, time.UTC)},     // the end of the piece that holds 29 Mar was 2026-04-01
		{"America/New_York", time.Date(2026, 3, 20, 15, 30, 0, 0, time.UTC)}, // 8 Mar
		{"America/New_York", time.Date(2026, 4, 2, 15, 30, 0, 0, time.UTC)},
	} {
		location, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Skip(err)
		}
		now := tc.now.In(location)
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
		var rangeQueries, instantQueries atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.URL.Path != "/api/v1/query_range" {
				instantQueries.Add(1)
				fmt.Fprintf(w, `{"data":{"result":[{"metric":{},"value":[%d,"1"]}]}}`, now.Unix())
				return
			}
			rangeQueries.Add(1)
			start, _ := strconv.ParseInt(q.Get("start"), 10, 64)
			end, _ := strconv.ParseInt(q.Get("end"), 10, 64)
			step, _ := strconv.ParseInt(q.Get("step"), 10, 64)
			if step != 86400 || end < start || end > midnight.Add(time.Hour).Unix() {
				t.Errorf("range query %v", q)
			}
			var points []string
			for at := start; at <= end; at += step {
				points = append(points, fmt.Sprintf(`[%d,"1"]`, at))
			}
			fmt.Fprintf(w, `{"data":{"result":[{"metric":{},"values":[%s]}]}}`, strings.Join(points, ","))
		}))
		days, failed, total := readThanos(context.Background(), thanos.New(server.URL, time.Second), config.ServingRules{GPUResourceName: "nvidia.com/gpu"}, now)
		server.Close()
		if failed != 0 {
			t.Fatalf("%s: %d of %d failed", tc.zone, failed, total)
		}
		// the cluster-wide averages have no labels: these series reach the days
		for day := midnight.AddDate(0, 0, -(readDays - 1)); !day.After(midnight); day = day.AddDate(0, 0, 1) {
			key := day.Format(dateLayout)
			for _, metric := range []string{GPUUtilization, GPUAllocation} {
				if got := days[key][metric][meanKey]; got != 1 {
					t.Errorf("%s now %s: %s %s = %v points, want 1", tc.zone, now.Format(dateLayout), key, metric, got)
				}
			}
		}
		for key := range days {
			if key < midnight.AddDate(0, 0, -(readDays-1)).Format(dateLayout) || key > midnight.Format(dateLayout) {
				t.Errorf("%s: a day outside the window: %s", tc.zone, key)
			}
		}
		// the load: 5 figures × 4 pieces + 5 instant queries on every refresh, and
		// since 0.0.50 one more instant query: the rows' level before the first day
		if rangeQueries.Load() != 20 || instantQueries.Load() != 6 || total != 26 {
			t.Errorf("%s: %d range + %d instant queries (total %d), want 20 + 6", tc.zone, rangeQueries.Load(), instantQueries.Load(), total)
		}
	}
}

// A Thanos that never answers costs one refresh at most QueryTimeout per
// query, and a cancelled context ends the refresh at once: the ticker loop in
// Run cannot start another refresh while one runs, so nothing piles up.
func TestASlowThanosIsCutByTheContext(t *testing.T) {
	block := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer server.Close()
	defer close(block)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	go func() {
		_, failed, _ := readThanos(ctx, thanos.New(server.URL, QueryTimeout), config.ServingRules{}, time.Now())
		done <- failed
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case failed := <-done:
		if failed != 26 { // 25 before 0.0.50, which added the rows' seed query
			t.Errorf("failed = %d, want every one of 26", failed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a cancelled refresh kept waiting on Thanos")
	}
}
