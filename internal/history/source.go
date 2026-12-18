// Package history reads from Thanos how many replicas each KEDA-scaled
// workload was asked for and how many were available, and keeps the last week
// in memory. A refresh asks only for what is new (two queries for all
// workloads); a workload seen for the first time gets its week once, a day
// per query.
package history

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor/internal/model"
	"monitor/internal/thanos"
	"monitor/internal/webui"
)

const (
	Window   = 7 * 24 * time.Hour
	Step     = time.Minute
	Interval = time.Minute
	overlap  = 10 * time.Minute // each refresh re-reads this much, so late scrapes land
	// chunk is the longest range of one query: a slow Thanos has to answer a
	// day, not a week, and a failed day is asked for again without the others.
	chunk = 24 * time.Hour
	// QueryTimeout bounds one query (the timeout of the client NewSource is
	// given). It is not UPSTREAM_TIMEOUT: a day of every workload takes longer
	// than the registry and LiteLLM calls that one is set for.
	QueryTimeout = 30 * time.Second
)

// Workload is a Deployment KEDA scales.
type Workload struct{ Namespace, Deployment string }

func (w Workload) key() string { return w.Namespace + "/" + w.Deployment }

type entry struct {
	samples map[int64]sample
	// from..to (unix seconds) is the range read from Thanos so far. The week is
	// read backwards from now, so from moves down to the window start.
	from, to int64
	summary  model.ScalingHistory
	events   []model.ScalingEvent
	sorted   []sample
}

type Source struct {
	thanos    *thanos.Client
	workloads func() []Workload

	mu      sync.RWMutex
	entries map[string]*entry
	health  model.SourceHealth
}

// NewSource reads through client, which should time out after QueryTimeout.
func NewSource(client *thanos.Client, workloads func() []Workload) *Source {
	return &Source{
		thanos:    client,
		workloads: workloads,
		entries:   make(map[string]*entry),
		health:    model.SourceHealth{State: model.StateSyncing},
	}
}

func (s *Source) Run(ctx context.Context) {
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	// the cluster watcher needs a moment to list ScaledObjects
	first := time.After(15 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-ticker.C:
		}
		s.refresh(ctx, time.Now().UTC())
	}
}

func (s *Source) refresh(ctx context.Context, now time.Time) {
	workloads := s.workloads()
	end := now.Truncate(Step).Unix()
	windowStart, day, late := end-int64(Window.Seconds()), int64(chunk.Seconds()), int64(overlap.Seconds())
	var errs []string
	// read asks for one range of a group; what it gets is kept even when a
	// later range fails.
	read := func(group []Workload, lo, hi int64) bool {
		got, err := s.fetch(ctx, group, time.Unix(lo, 0), time.Unix(hi, 0))
		if err != nil {
			errs = append(errs, err.Error())
			return false
		}
		s.merge(group, got, lo, hi)
		return true
	}

	// Head: what is new. Workloads read up to the same time share one pair of
	// queries. A new workload, or one last read more than a chunk ago (Thanos
	// was down), starts with the newest chunk.
	heads := make(map[int64][]Workload)
	s.mu.RLock()
	for _, w := range workloads {
		start := end - day
		if e := s.entries[w.key()]; e != nil && e.to-late > start {
			start = e.to - late
		}
		heads[start] = append(heads[start], w)
	}
	s.mu.RUnlock()
	for start, group := range heads {
		read(group, start, end)
	}

	// Tail: the rest of the week, backwards, a chunk per query. A group stops
	// at its first failure and goes on from there at the next refresh.
	tails := make(map[int64][]Workload)
	s.mu.RLock()
	for _, w := range workloads {
		if e := s.entries[w.key()]; e != nil && e.from > windowStart {
			tails[e.from] = append(tails[e.from], w)
		}
	}
	s.mu.RUnlock()
	for from, group := range tails {
		for hi := from; hi > windowStart; hi = max(hi-day, windowStart) {
			if !read(group, max(hi-day, windowStart), hi) {
				break
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	live := make(map[string]bool, len(workloads))
	for _, w := range workloads {
		live[w.key()] = true
	}
	for key, e := range s.entries {
		if !live[key] {
			delete(s.entries, key)
			continue
		}
		e.sorted = e.sorted[:0]
		for t, smp := range e.samples {
			if t < windowStart {
				delete(e.samples, t)
				continue
			}
			e.sorted = append(e.sorted, smp)
		}
		sort.Slice(e.sorted, func(i, j int) bool { return e.sorted[i].t < e.sorted[j].t })
		e.summary, e.events = analyze(e.sorted, Step)
	}
	if len(errs) > 0 {
		s.health.State, s.health.Error = model.StateDegraded, strings.Join(errs, "; ")
		log.Printf("history refresh failed: %s", s.health.Error)
		return
	}
	s.health = model.SourceHealth{State: model.StateReady, LastSuccess: &now}
}

// merge stores what one query returned for lo..hi. A workload Thanos has
// nothing for still gets its entry, so it is known as read (and empty).
func (s *Source) merge(group []Workload, got map[string]map[int64]sample, lo, hi int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range group {
		e := s.entries[w.key()]
		if e == nil {
			e = &entry{samples: make(map[int64]sample), from: lo, to: hi}
			s.entries[w.key()] = e
		}
		if lo > e.to || hi < e.from {
			e.from, e.to = lo, hi // a gap: what is read so far starts over here
		}
		e.from, e.to = min(e.from, lo), max(e.to, hi)
		for t, smp := range got[w.key()] {
			e.samples[t] = smp
		}
	}
}

// maxBatch is how many workloads one query names, so the request line stays
// small however many ScaledObjects the cluster holds.
const maxBatch = 200

// fetch reads the workloads in batches; one failing batch fails the read.
func (s *Source) fetch(ctx context.Context, workloads []Workload, start, end time.Time) (map[string]map[int64]sample, error) {
	out := make(map[string]map[int64]sample, len(workloads))
	for len(workloads) > 0 {
		n := min(len(workloads), maxBatch)
		got, err := s.fetchBatch(ctx, workloads[:n], start, end)
		if err != nil {
			return nil, err
		}
		for key, samples := range got {
			out[key] = samples
		}
		workloads = workloads[n:]
	}
	return out, nil
}

// fetchBatch asks for target and available replicas of a batch of workloads in
// one query each; the name regexes may match extra pairs, which are dropped.
func (s *Source) fetchBatch(ctx context.Context, workloads []Workload, start, end time.Time) (map[string]map[int64]sample, error) {
	namespaces, deployments := make([]string, 0, len(workloads)), make([]string, 0, len(workloads))
	wanted := make(map[string]bool, len(workloads))
	for _, w := range workloads {
		namespaces = append(namespaces, regexp.QuoteMeta(w.Namespace))
		deployments = append(deployments, regexp.QuoteMeta(w.Deployment))
		wanted[w.key()] = true
	}
	selector := fmt.Sprintf(`{namespace=~%q,deployment=~%q}`, strings.Join(namespaces, "|"), strings.Join(deployments, "|"))
	values := func(metric string) (map[string]map[int64]int64, error) {
		result, err := s.thanos.QueryRange(ctx, fmt.Sprintf("max by (namespace, deployment) (%s%s)", metric, selector), start, end, Step)
		if err != nil {
			return nil, err
		}
		out := make(map[string]map[int64]int64, len(result))
		for _, r := range result {
			if key := r.Labels["namespace"] + "/" + r.Labels["deployment"]; wanted[key] {
				byTime := make(map[int64]int64, len(r.Points))
				for _, p := range r.Points {
					byTime[p.T] = int64(p.V + 0.5)
				}
				out[key] = byTime
			}
		}
		return out, nil
	}
	targets, err := values("kube_deployment_spec_replicas")
	if err != nil {
		return nil, err
	}
	available, err := values("kube_deployment_status_replicas_available")
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[int64]sample, len(targets))
	for key, byTime := range targets {
		samples := make(map[int64]sample, len(byTime))
		for t, target := range byTime {
			if a, ok := available[key][t]; ok {
				samples[t] = sample{t: t, target: target, available: a}
			}
		}
		out[key] = samples
	}
	return out, nil
}

// Health is the Thanos source state for the sidebar.
func (s *Source) Health() model.SourceHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.health
}

// Summary returns the analysis of one workload. read is true once Thanos was
// asked for it: a nil summary then means Thanos has no series for it.
func (s *Source) Summary(namespace, deployment string) (summary *model.ScalingHistory, read bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e := s.entries[namespace+"/"+deployment]
	if e == nil || len(e.sorted) == 0 {
		return nil, e != nil
	}
	out := e.summary
	return &out, true
}

// ServeHTTP answers GET /api/history?namespace=..&deployment=.. with one
// workload's samples and events, from memory.
func (s *Source) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !webui.GetOnly(w, r) {
		return
	}
	s.mu.RLock()
	e := s.entries[r.URL.Query().Get("namespace")+"/"+r.URL.Query().Get("deployment")]
	var detail *model.ScalingHistoryDetail
	if e != nil {
		detail = &model.ScalingHistoryDetail{Summary: e.summary, Events: e.events, Samples: make([][3]int64, len(e.sorted))}
		for i, smp := range e.sorted {
			detail.Samples[i] = [3]int64{smp.t, smp.target, smp.available}
		}
	}
	s.mu.RUnlock()
	if detail == nil {
		http.Error(w, "no history for this workload", http.StatusNotFound)
		return
	}
	webui.WriteJSON(w, r, detail)
}
