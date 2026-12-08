// Package history reads from Thanos how many replicas each KEDA-scaled
// workload was asked for and how many were available, and keeps the last week
// in memory. A refresh asks only for what is new (two queries for all
// workloads); a workload seen for the first time gets its week once.
package history

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor/internal/model"
)

const (
	Window   = 7 * 24 * time.Hour
	Step     = time.Minute
	Interval = 5 * time.Minute
	overlap  = 10 * time.Minute // each refresh re-reads this much, so late scrapes land
)

// Workload is a Deployment KEDA scales.
type Workload struct{ Namespace, Deployment string }

func (w Workload) key() string { return w.Namespace + "/" + w.Deployment }

type entry struct {
	samples map[int64]sample
	summary model.ScalingHistory
	events  []model.ScalingEvent
	sorted  []sample
}

type Source struct {
	thanos    *thanos
	workloads func() []Workload

	mu        sync.RWMutex
	entries   map[string]*entry
	health    model.SourceHealth
	lastFetch time.Time
}

func NewSource(thanosURL string, timeout time.Duration, workloads func() []Workload) *Source {
	return &Source{
		thanos:    newThanos(thanosURL, timeout),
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
	s.mu.RLock()
	var fresh, known []Workload
	for _, w := range workloads {
		if _, ok := s.entries[w.key()]; ok {
			known = append(known, w)
		} else {
			fresh = append(fresh, w)
		}
	}
	since := s.lastFetch
	s.mu.RUnlock()

	end := now.Truncate(Step)
	updates := make(map[string]map[int64]sample)
	var errs []string
	fetch := func(group []Workload, start time.Time) {
		if len(group) == 0 {
			return
		}
		got, err := s.fetch(ctx, group, start, end)
		if err != nil {
			errs = append(errs, err.Error())
			return
		}
		// a workload Thanos has nothing for still counts as fetched, so it is
		// not asked for its whole week again on every refresh
		for _, w := range group {
			updates[w.key()] = got[w.key()]
		}
	}
	fetch(fresh, end.Add(-Window))
	if since.IsZero() || end.Sub(since) > Window {
		since = end.Add(-Window)
	}
	fetch(known, since.Add(-overlap))

	s.mu.Lock()
	defer s.mu.Unlock()
	live := make(map[string]bool, len(workloads))
	for _, w := range workloads {
		live[w.key()] = true
	}
	for key := range s.entries {
		if !live[key] {
			delete(s.entries, key)
		}
	}
	cutoff := end.Add(-Window).Unix()
	for key, samples := range updates {
		e := s.entries[key]
		if e == nil {
			e = &entry{samples: make(map[int64]sample)}
			s.entries[key] = e
		}
		for t, smp := range samples {
			e.samples[t] = smp
		}
		for t := range e.samples {
			if t < cutoff {
				delete(e.samples, t)
			}
		}
		e.sorted = e.sorted[:0]
		for _, smp := range e.samples {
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
	s.lastFetch = end
	s.health = model.SourceHealth{State: model.StateReady, LastSuccess: &now}
}

// fetch asks for target and available replicas of every workload in one
// query each; the name regexes may match extra pairs, which are dropped.
func (s *Source) fetch(ctx context.Context, workloads []Workload, start, end time.Time) (map[string]map[int64]sample, error) {
	namespaces, deployments := make([]string, 0, len(workloads)), make([]string, 0, len(workloads))
	wanted := make(map[string]bool, len(workloads))
	for _, w := range workloads {
		namespaces = append(namespaces, regexp.QuoteMeta(w.Namespace))
		deployments = append(deployments, regexp.QuoteMeta(w.Deployment))
		wanted[w.key()] = true
	}
	selector := fmt.Sprintf(`{namespace=~%q,deployment=~%q}`, strings.Join(namespaces, "|"), strings.Join(deployments, "|"))
	values := func(metric string) (map[string]map[int64]int64, error) {
		result, err := s.thanos.queryRange(ctx, fmt.Sprintf("max by (namespace, deployment) (%s%s)", metric, selector), start, end, Step)
		if err != nil {
			return nil, err
		}
		out := make(map[string]map[int64]int64, len(result))
		for _, r := range result {
			if key := r.labels["namespace"] + "/" + r.labels["deployment"]; wanted[key] {
				out[key] = r.values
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

// Summary returns the analysis of one workload, if Thanos had data for it.
func (s *Source) Summary(namespace, deployment string) *model.ScalingHistory {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if e := s.entries[namespace+"/"+deployment]; e != nil && len(e.sorted) > 0 {
		summary := e.summary
		return &summary
	}
	return nil
}

// ServeHTTP answers GET /api/history?namespace=..&deployment=.. with one
// workload's samples and events, from memory.
func (s *Source) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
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
	writeJSON(w, r, detail)
}

func writeJSON(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept-Encoding")
	var out io.Writer = w
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		out = gz
	}
	if err := json.NewEncoder(out).Encode(v); err != nil {
		log.Printf("history response: %v", err)
	}
}
