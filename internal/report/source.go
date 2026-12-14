package report

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"monitor/internal/config"
	"monitor/internal/litellm"
	"monitor/internal/model"
	"monitor/internal/thanos"
	"monitor/internal/webui"
)

const (
	// Interval is how often the sources are read. Fixed: the figures are daily.
	Interval = 15 * time.Minute
	// backfillMonths: on start, complete months LiteLLM is asked for when the store has nothing of them.
	backfillMonths = 12
)

// The error texts the browser sees: fixed, without upstream text or paths.
const (
	errThanos      = "Thanos okunamadı"
	errLiteLLM     = "LiteLLM okunamadı"
	errNoDaily     = "LiteLLM sürümü günlük harcama API’sini desteklemiyor"
	errStoreLoad   = "Rapor dosyası okunamadı; rapor boş başladı"
	errStoreWrite  = "Rapor dosyası yazılamadı"
	errStoreLocked = "Rapor dosyası okunamadı; yeniden başlatılana kadar yazılmıyor"
)

type Source struct {
	thanos   *thanos.Client  // nil: Thanos off
	litellm  *litellm.Client // nil: LiteLLM off
	rules    config.ServingRules
	location *time.Location
	dir      string // "": nothing is written

	mu            sync.RWMutex
	state         *state
	thanosHealth  model.SourceHealth
	litellmHealth model.SourceHealth
	loadError     string
	writeError    string
	writable      bool
	written       []byte // the file's content as last written

	cacheMu sync.Mutex
	cache   *Response
	cacheAt time.Time
}

// NewSource reads from the sources that are given (a nil client is off) and,
// with dir set, keeps its figures in dir/report.json.
func NewSource(thanosClient *thanos.Client, litellmClient *litellm.Client, rules config.ServingRules, location *time.Location, dir string) *Source {
	syncing := model.SourceHealth{State: model.StateSyncing}
	return &Source{thanos: thanosClient, litellm: litellmClient, rules: rules, location: location, dir: dir,
		state: newState(), thanosHealth: syncing, litellmHealth: syncing}
}

// Run loads the stored file, fills complete months from LiteLLM once, then
// reads the sources every Interval.
func (s *Source) Run(ctx context.Context) {
	if s.dir != "" {
		st, writable, err := load(s.dir, time.Now())
		s.mu.Lock()
		s.state, s.writable = st, writable
		if err != nil {
			log.Printf("report: %v", err)
			s.loadError = errStoreLoad
			if !writable {
				s.loadError = errStoreLocked
			}
		}
		s.mu.Unlock()
	}
	s.backfill(ctx, time.Now().In(s.location))
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	for {
		s.refresh(ctx, time.Now().In(s.location))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// backfill asks LiteLLM, one month at a time, for each of the last
// backfillMonths complete months the store has neither days nor a sum of.
// LiteLLM keeps its daily spend table long-term, so a new install reports
// spend for the past year at once.
func (s *Source) backfill(ctx context.Context, now time.Time) {
	if s.litellm == nil {
		return
	}
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for back := backfillMonths; back >= 1; back-- {
		start := first.AddDate(0, -back, 0)
		month := start.Format(monthLayout)
		if s.holds(month) {
			continue
		}
		days, err := readLiteLLM(ctx, s.litellm, start.Format(dateLayout), start.AddDate(0, 1, -1).Format(dateLayout))
		if err != nil {
			log.Printf("report: LiteLLM backfill %s: %v", month, err)
			if errors.Is(err, errNoDailyAPI) || ctx.Err() != nil {
				return
			}
			continue
		}
		s.mu.Lock()
		for day, values := range days {
			if day[:7] == month {
				s.state.merge(day, values, true)
			}
		}
		s.mu.Unlock()
	}
}

// holds reports whether the store has anything of month.
func (s *Source) holds(month string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.state.Months[month]; ok {
		return true
	}
	for day := range s.state.Days {
		if day[:7] == month {
			return true
		}
	}
	return false
}

// refresh reads the last readDays days from every source, merges them, rolls
// old days into months and writes the file when it changed.
func (s *Source) refresh(ctx context.Context, now time.Time) {
	fetched := map[string]Values{}
	collect := func(days map[string]Values) {
		for day, values := range days {
			if fetched[day] == nil {
				fetched[day] = Values{}
			}
			for metric, keys := range values {
				for key, value := range keys {
					fetched[day].add(metric, key, value)
				}
			}
		}
	}
	at := now.UTC()
	if s.thanos != nil {
		days, failed, total := readThanos(ctx, s.thanos, s.rules, now)
		collect(days)
		// a failed query leaves its metric at the stored figures: say so
		s.setHealth(&s.thanosHealth, failed > 0, errThanos, at)
		if failed > 0 {
			log.Printf("report: %d of %d Thanos queries failed", failed, total)
		}
	}
	if s.litellm != nil {
		today := now.UTC()
		days, err := readLiteLLM(ctx, s.litellm, today.AddDate(0, 0, -(readDays-1)).Format(dateLayout), today.Format(dateLayout))
		collect(days)
		message := errLiteLLM
		if errors.Is(err, errNoDailyAPI) {
			message = errNoDaily
		}
		if err != nil {
			log.Printf("report: LiteLLM: %v", err)
		}
		s.setHealth(&s.litellmHealth, err != nil, message, at)
	}

	keepFrom, firstMonth := windows(now)
	today := now.Format(dateLayout)
	s.mu.Lock()
	for day, values := range fetched {
		// a day older than the kept days is already summed into its month
		if day >= keepFrom {
			s.state.merge(day, values, day < today)
		}
	}
	s.state.rollUp(keepFrom, firstMonth)
	data, err := json.Marshal(s.state)
	s.mu.Unlock()
	if err != nil || s.dir == "" {
		return
	}
	s.write(data)
}

// write saves data when it differs from what the file holds; at most once per
// refresh. The lock is not held while the file is written and synced: only
// refresh (one goroutine) writes, so nothing changes written in between.
func (s *Source) write(data []byte) {
	s.mu.RLock()
	skip := !s.writable || bytes.Equal(data, s.written)
	s.mu.RUnlock()
	if skip {
		return
	}
	err := save(s.dir, data)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		// memory now holds more than the file: the health says so until a write succeeds
		log.Printf("report: write: %v", err)
		s.writeError = errStoreWrite
		return
	}
	s.written, s.writeError = data, ""
}

func (s *Source) setHealth(health *model.SourceHealth, failed bool, message string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if failed {
		health.State, health.Error = model.StateDegraded, message
		return
	}
	*health = model.SourceHealth{State: model.StateReady, LastSuccess: &at}
}

// Response builds the payload from memory.
func (s *Source) Response(now time.Time) Response {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := build(s.state, now.In(s.location))
	if s.thanos != nil {
		health := s.thanosHealth
		out.Sources.Thanos = &health
	}
	if s.litellm != nil {
		health := s.litellmHealth
		out.Sources.LiteLLM = &health
	}
	switch {
	case s.dir == "":
		out.Sources.Store = StoreHealth{State: "off"}
	case s.writeError != "":
		out.Sources.Store = StoreHealth{Enabled: true, State: "error", Error: s.writeError}
	case s.loadError != "":
		out.Sources.Store = StoreHealth{Enabled: true, State: "error", Error: s.loadError}
	default:
		out.Sources.Store = StoreHealth{Enabled: true, State: "ok"}
	}
	return out
}

// ServeHTTP answers GET /api/report from memory; it takes no parameters.
// Viewers get the same answer as editors: it holds sums only.
func (s *Source) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/report" {
		http.NotFound(w, r)
		return
	}
	if !webui.GetOnly(w, r) {
		return
	}
	webui.WriteJSON(w, r, s.Current())
}

// Current is the answer of /api/report, the same for every role; a share link
// (internal/pages) answers with it too.
func (s *Source) Current() Response { return s.cachedResponse(time.Now()) }

// cacheTTL is how long one built response answers every request, so a client
// looping on /api/report cannot make the server rebuild it each time.
const cacheTTL = 30 * time.Second

func (s *Source) cachedResponse(now time.Time) Response {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.cache == nil || now.Sub(s.cacheAt) >= cacheTTL || now.Before(s.cacheAt) {
		built := s.Response(now)
		s.cache, s.cacheAt = &built, now
	}
	return *s.cache
}
