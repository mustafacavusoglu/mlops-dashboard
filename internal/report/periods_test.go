package report

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"monitor/internal/config"
	"monitor/internal/thanos"
)

func istanbul(t *testing.T) *time.Location {
	t.Helper()
	location, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}
	return location
}

func TestPeriodsCompareOnlyWithFullData(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 30, 0, 0, istanbul(t))
	s := newState()
	for d := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC); d.Before(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		values := Values{Rows: {"ornek-skor": 1, "metin-analiz": 2}}
		if d.Day() >= 5 && d.Month() == 12 {
			values[Spend] = map[string]float64{"sohbet": 0.5}
		}
		s.merge(d.Format(dateLayout), values, false)
	}
	s.Months["2026-08"] = monthRecord{Values: Values{Spend: {"sohbet": 40}}, Days: 31}

	r := build(s, now)
	if len(r.Periods) != 3 || r.Timezone != "Europe/Istanbul" || r.Currency != "USD" {
		t.Fatalf("response = %+v", r)
	}
	week := r.Periods[0]
	if week.ID != "7d" || week.From != "2026-12-05" || week.To != "2026-12-11" || week.Days != 6.4375 {
		t.Fatalf("week = %+v", week)
	}
	if week.Current[Rows] != 21 || week.Current[Spend] != 3.5 || week.Previous[Rows] != 21 {
		t.Fatalf("week totals = %v / %v", week.Current, week.Previous)
	}
	if _, ok := week.Previous[Spend]; ok {
		t.Fatal("spend compared with a week it has no data for")
	}
	if models := week.ByModel[Rows]; len(models) != 2 || models[0].Name != "metin-analiz" || models[0].Value != 14 {
		t.Fatalf("by model = %v", models)
	}
	month := r.Periods[2]
	if month.From != "2026-11-12" || month.Current[Rows] != 90 || len(month.Previous) != 0 {
		t.Fatalf("30 days = %+v", month)
	}

	if len(r.Days) != readDays || r.Days[0].Date != "2026-10-11" || r.Days[readDays-1].Date != "2026-12-11" || r.Days[readDays-1].Totals[Rows] != 3 {
		t.Fatalf("days = %d, %+v … %+v", len(r.Days), r.Days[0], r.Days[len(r.Days)-1])
	}
	var names []string
	for _, m := range r.Months {
		names = append(names, fmt.Sprintf("%s:%d:%v", m.Month, m.Days, m.Complete))
	}
	if strings.Join(names, " ") != "2026-08:31:true 2026-11:30:true 2026-12:11:false" {
		t.Fatalf("months = %v", names)
	}
	if r.Months[1].Totals[Rows] != 90 || r.Months[0].Totals[Spend] != 40 {
		t.Fatalf("month totals = %v %v", r.Months[1].Totals, r.Months[0].Totals)
	}
	out, _ := json.Marshal(r.Days[readDays-1])
	if string(out) != `{"date":"2026-12-11","rows":3,"spend":0.5}` {
		t.Fatalf("day JSON = %s", out)
	}
}

// Days are Istanbul calendar days: the range query's points fall on Istanbul
// midnights (21:00 UTC) and each stands for the day before it; today is the
// increase since Istanbul midnight. Rows are levels (0.0.50): a day's rows are
// its level less the one before, the first day's against the 31-day seed.
func TestThanosDaysAlignToTheLocalCalendar(t *testing.T) {
	location := istanbul(t)
	now := time.Date(2026, 12, 11, 10, 30, 0, 0, location)
	midnight := time.Date(2026, 12, 11, 0, 0, 0, 0, location).Unix()
	pieces := map[string][][2]int64{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		query := q.Get("query")
		labels := `"model_name":"ornek-skor"`
		gpu := strings.Contains(query, "DCGM") || strings.Contains(query, "kube_node")
		switch {
		case strings.Contains(query, "vllm"):
			labels = `"namespace":"metin-analiz","workload":"sohbet","model_name":"model-a"`
		case gpu:
			labels = ""
			if strings.Contains(query, "kube_node") && !strings.Contains(query, `kube_node_status_allocatable{resource="nvidia_com_gpu"}`) {
				t.Errorf("allocation query %s", query)
			}
		}
		if r.URL.Path == "/api/v1/query_range" {
			// the 61 closed days come in pieces of at most rangeDays points, back to back
			start, _ := strconv.ParseInt(q.Get("start"), 10, 64)
			end, _ := strconv.ParseInt(q.Get("end"), 10, 64)
			first := time.Date(2026, 10, 12, 0, 0, 0, 0, location).Unix()
			if start < first || end > midnight+3600 || end < start || (end-start)/86400 >= rangeDays || q.Get("step") != "86400" ||
				!strings.Contains(query, "[1d]") && !(gpu && strings.Contains(query, "[1d:5m]")) {
				t.Errorf("range query %v", q)
			}
			pieces[query] = append(pieces[query], [2]int64{start, end})
			// a real server answers only the points inside the range
			points := []string{}
			for _, p := range [][2]any{{midnight - 86400, "3"}, {midnight, "5"}} {
				if at := p[0].(int64); at >= start && at <= end {
					points = append(points, fmt.Sprintf(`[%d,"%s"]`, at, p[1]))
				}
			}
			fmt.Fprintf(w, `{"data":{"result":[{"metric":{%s},"values":[%s]},{"metric":{"model_name":"Bad\nName"},"values":[[%d,"9"]]}]}}`,
				labels, strings.Join(points, ","), end)
			return
		}
		if strings.Contains(query, "[31d]") {
			// the rows' level before the first day: 0.0.50 adds this query
			if q.Get("time") != strconv.FormatInt(time.Date(2026, 10, 11, 0, 0, 0, 0, location).Unix(), 10) || !strings.Contains(query, "max_over_time(mlops_batch") {
				t.Errorf("seed query %v", q)
			}
			fmt.Fprintf(w, `{"data":{"result":[{"metric":{%s},"value":[%d,"1"]}]}}`, labels, now.Unix())
			return
		}
		if !strings.Contains(query, "[37800s]") && !(gpu && strings.Contains(query, "[37800s:5m]")) {
			t.Errorf("today's query %s", query)
		}
		fmt.Fprintf(w, `{"data":{"result":[{"metric":{%s},"value":[%d,"2"]}]}}`, labels, now.Unix())
	}))
	defer server.Close()

	days, failed, total := readThanos(context.Background(), thanos.New(server.URL, time.Second), config.ServingRules{GPUResourceName: "nvidia.com/gpu"}, now)
	if failed != 0 || total != 26 {
		t.Fatalf("failed %d of %d", failed, total)
	}
	// every metric's pieces cover the 61 closed days, back to back, without overlap;
	// the last ends an hour after midnight, for a grid point shifted by summer time
	for query, ranges := range pieces {
		if ranges[0][0] != time.Date(2026, 10, 12, 0, 0, 0, 0, location).Unix() || ranges[len(ranges)-1][1] != midnight+3600 {
			t.Errorf("%s covers %v", query, ranges)
		}
		for i := 1; i < len(ranges); i++ {
			if ranges[i][0] != ranges[i-1][1]+86400 {
				t.Errorf("%s pieces %v and %v are not back to back", query, ranges[i-1], ranges[i])
			}
		}
	}
	// levels 1 (seed), 3, 5, then 2 today: a reset, so today's rows are 2
	for day, want := range map[string]float64{"2026-12-09": 2, "2026-12-10": 2, "2026-12-11": 2} {
		if got := days[day][Rows]["ornek-skor"]; got != want {
			t.Errorf("%s rows = %v, want %v", day, got, want)
		}
	}
	for day, want := range map[string]float64{"2026-12-09": 3, "2026-12-10": 5, "2026-12-11": 2} {
		if got := days[day][Requests]["metin-analiz/sohbet/model-a"]; got != want {
			t.Errorf("%s requests = %v, want %v", day, got, want)
		}
	}
	if got := days["2026-12-10"][GPUUtilization]; len(got) != 1 || got[meanKey] != 5 || days["2026-12-11"][GPUAllocation][meanKey] != 2 {
		t.Fatalf("GPU means = %v, %v", got, days["2026-12-11"][GPUAllocation])
	}
	if len(days) != 3 || len(days["2026-12-10"][Rows]) != 1 {
		t.Fatalf("days = %v", days)
	}
}

func TestHandlerIsGetOnly(t *testing.T) {
	s := NewSource(nil, nil, config.ServingRules{}, time.UTC, "")
	for method, want := range map[string]int{http.MethodGet: 200, http.MethodPost: 405} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(method, "/api/report", nil))
		if rec.Code != want {
			t.Errorf("%s = %d", method, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/report", nil))
	var body struct {
		Sources struct {
			Store StoreHealth `json:"store"`
		} `json:"sources"`
		Months []Month `json:"months"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Sources.Store.State != "off" || len(body.Months) != 1 {
		t.Fatalf("body = %s, %v", rec.Body, err)
	}
}

// A period's or a month's GPU figure is the mean of the days that have it, not
// a sum; it has no models; a month tells how many days its mean is of.
func TestAveragesInPeriodsAndMonths(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	s := newState()
	s.merge("2026-12-11", Values{GPUUtilization: {meanKey: 30}}, false)
	s.merge("2026-12-10", Values{GPUUtilization: {meanKey: 50}}, true)
	s.merge("2026-12-09", Values{Rows: {"ornek-skor": 1}}, true)
	s.merge("2026-12-02", Values{GPUUtilization: {meanKey: 70}}, true)
	s.Months["2026-09"] = monthRecord{Values: Values{GPUUtilization: {meanKey: 60, daysKey: 20}}, Days: 30}
	r := build(s, now)
	week := r.Periods[0]
	if week.Current[GPUUtilization] != 40 || week.ByModel[GPUUtilization] != nil {
		t.Fatalf("week = %+v", week)
	}
	if prev, ok := week.Previous[GPUUtilization]; !ok || prev != 70 {
		t.Fatalf("previous week = %v", week.Previous)
	}
	dec := r.Months[len(r.Months)-1]
	if dec.Totals[GPUUtilization] != 50 || dec.AverageDays[GPUUtilization] != 3 || dec.Days != 4 {
		t.Fatalf("December = %+v", dec)
	}
	if sep := r.Months[0]; sep.Totals[GPUUtilization] != 60 || sep.AverageDays[GPUUtilization] != 20 {
		t.Fatalf("September = %+v", sep)
	}
	if out, _ := json.Marshal(r.Days[len(r.Days)-1]); string(out) != `{"date":"2026-12-11","gpuUtilization":30}` {
		t.Fatalf("day JSON = %s", out)
	}
}

// One built response answers requests for cacheTTL; a later one is rebuilt.
func TestTheResponseIsBuiltOncePerTTL(t *testing.T) {
	s := NewSource(nil, nil, config.ServingRules{}, time.UTC, "")
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	first := s.cachedResponse(now)
	s.mu.Lock()
	s.state.merge("2026-12-10", Values{Rows: {"ornek-skor": 5}}, true)
	s.mu.Unlock()
	if again := s.cachedResponse(now.Add(cacheTTL / 2)); !again.GeneratedAt.Equal(first.GeneratedAt) {
		t.Fatal("rebuilt inside the TTL")
	}
	if later := s.cachedResponse(now.Add(cacheTTL)); later.Periods[0].Current[Rows] != 5 {
		t.Fatalf("not rebuilt after the TTL: %v", later.Periods[0].Current)
	}
}
