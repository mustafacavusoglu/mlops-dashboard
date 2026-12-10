package serving

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/display"
	"monitor/internal/model"
	"monitor/internal/schedule"

	"github.com/robfig/cron/v3"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// KEDA's defaults when a ScaledObject leaves the bounds out.
const (
	kedaMinReplicas = 0
	kedaMaxReplicas = 100
)

// scaleGrace is how long after a cron target change replicas short of it are
// still a scale-up under way (image pull, model load), not a problem.
const scaleGrace = 10 * time.Minute

// ScaledObjects are written by anyone with a namespace, so what the dashboard
// computes and draws from one is bounded.
const (
	maxCronTriggers = 20     // each costs 338 schedule lookups per snapshot
	maxReplicas     = 10_000 // the UI draws an axis up to the largest count
)

func clampReplicas(n int64) int64 { return min(max(n, 0), maxReplicas) }

// KEDA's pause annotations: "paused" stops scaling where it is, "paused-replicas" holds a count.
const (
	pausedAnnotation         = "autoscaling.keda.sh/paused"
	pausedReplicasAnnotation = "autoscaling.keda.sh/paused-replicas"
)

// AttachScaling joins each KEDA ScaledObject to the model whose workload it
// scales: KServe names a RawDeployment predictor "<name>-predictor" and an
// LLMInferenceService workload "<name>-kserve"; the bare name and the model
// labels KServe puts on the ScaledObjects it creates also count.
func AttachScaling(models []model.Model, scaledObjects []*unstructured.Unstructured, now time.Time) {
	index := make(map[string]int, len(models)*3)
	for i, m := range models {
		for _, target := range []string{m.Name, m.Name + "-predictor", m.Name + "-kserve"} {
			index[cluster.Key(m.Namespace, target)] = i
		}
	}
	for _, so := range scaledObjects {
		target, _, _ := unstructured.NestedString(so.Object, "spec", "scaleTargetRef", "name")
		i, ok := index[cluster.Key(so.GetNamespace(), target)]
		labels := so.GetLabels()
		if !ok {
			i, ok = index[cluster.Key(so.GetNamespace(), labels[inferenceServiceLabel])]
		}
		if !ok && labels[partOfLabel] == llmPartOf {
			i, ok = index[cluster.Key(so.GetNamespace(), labels[appNameLabel])]
		}
		if ok {
			models[i].Scaling = scalingView(so, now)
			models[i].Scaling.Target = target
		}
	}
}

func scalingView(so *unstructured.Unstructured, now time.Time) *model.Scaling {
	s := &model.Scaling{Name: so.GetName(), MinReplicas: kedaMinReplicas, MaxReplicas: kedaMaxReplicas, Windows: []model.ScalingWindow{}}
	if n := cluster.NestedInt(so.Object, "spec", "minReplicaCount"); n != nil {
		s.MinReplicas = clampReplicas(*n)
	}
	if n := cluster.NestedInt(so.Object, "spec", "maxReplicaCount"); n != nil {
		s.MaxReplicas = clampReplicas(*n)
	}
	raw, _, _ := unstructured.NestedFieldNoCopy(so.Object, "spec", "triggers")
	items, _ := raw.([]any)
	var windows []window
	var problems []string
	for _, item := range items {
		trigger, _ := item.(map[string]any)
		kind, _, _ := unstructured.NestedString(trigger, "type")
		if kind != "cron" {
			s.OtherTriggers = append(s.OtherTriggers, kind)
			continue
		}
		if len(windows) == maxCronTriggers {
			problems = append(problems, fmt.Sprintf("more than %d cron triggers; the rest are not shown", maxCronTriggers))
			break
		}
		meta, _, _ := unstructured.NestedStringMap(trigger, "metadata")
		w, err := parseWindow(meta)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if s.Timezone == "" {
			s.Timezone = meta["timezone"]
		}
		s.Windows = append(s.Windows, model.ScalingWindow{Start: meta["start"], End: meta["end"], Timezone: meta["timezone"], DesiredReplicas: w.replicas})
		windows = append(windows, w)
	}
	s.Error = strings.Join(problems, "; ")

	location := time.UTC
	if loc, err := time.LoadLocation(s.Timezone); err == nil {
		location = loc
	}
	s.DesiredNow = desired(s, windows, now)
	s.Settling = desired(s, windows, now.Add(-scaleGrace)) != s.DesiredNow
	if kind, _, _ := unstructured.NestedString(so.Object, "spec", "scaleTargetRef", "kind"); kind != "Deployment" {
		s.TargetKind = kind // "" is KEDA's default, a Deployment
	}
	readHealth(s, so)
	if s.PausedReplicas != nil {
		s.DesiredNow = *s.PausedReplicas
	}
	// Week[d][h]: d = 0 is Monday, hours in the first cron trigger's timezone.
	local := now.In(location)
	monday := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location).AddDate(0, 0, -(int(local.Weekday())+6)%7)
	key, version := cluster.Key(so.GetNamespace(), so.GetName()), so.GetResourceVersion()
	weeks.Lock()
	defer weeks.Unlock()
	if cached, ok := weeks.m[key]; ok && version != "" && cached.version == version && cached.monday.Equal(monday) {
		s.Week = cached.week
		return s
	}
	s.Week = make([][]int64, 7)
	for d := range s.Week {
		s.Week[d] = make([]int64, 24)
		for h := range s.Week[d] {
			s.Week[d][h] = desired(s, windows, monday.AddDate(0, 0, d).Add(time.Duration(h)*time.Hour))
		}
	}
	if len(weeks.m) >= maxCachedWeeks {
		clear(weeks.m) // ponytail: drop all when full; evict the oldest if clusters ever hold this many ScaledObjects
	}
	weeks.m[key] = cachedWeek{version: version, monday: monday, week: s.Week}
	return s
}

// weeks keeps each ScaledObject's week of hourly targets until the object or
// the week changes. The grid is the costly part of a snapshot (168 hours x
// triggers x two schedule lookups) and is the same in every snapshot, so
// without this the cost of each one grows with every tenant's triggers.
var weeks = struct {
	sync.Mutex
	m map[string]cachedWeek
}{m: map[string]cachedWeek{}}

type cachedWeek struct {
	version string // resourceVersion; objects without one (tests) are never reused
	monday  time.Time
	week    [][]int64 // shared by snapshots, never changed
}

const maxCachedWeeks = 5000

const (
	maxWindowText   = 100 // bytes of a cron trigger's start, end or replica count that are shown
	maxTimezoneText = 64
)

// readHealth copies what KEDA reports about the ScaledObject: its Ready,
// Active, Fallback and Paused conditions and the pause annotations.
func readHealth(s *model.Scaling, so *unstructured.Unstructured) {
	annotations := so.GetAnnotations()
	if value, ok := annotations[pausedReplicasAnnotation]; ok {
		s.Paused = true
		if n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil {
			n = clampReplicas(n)
			s.PausedReplicas = &n
		}
	}
	if value, ok := annotations[pausedAnnotation]; ok {
		// as KEDA: any value that is not a false boolean pauses
		if paused, err := strconv.ParseBool(value); err != nil || paused {
			s.Paused = true
		}
	}
	raw, _, _ := unstructured.NestedFieldNoCopy(so.Object, "status", "conditions")
	items, _ := raw.([]any)
	for _, item := range items {
		condition, _ := item.(map[string]any)
		status, known := condition["status"] == "True", condition["status"] == "True" || condition["status"] == "False"
		reason, _, _ := unstructured.NestedString(condition, "reason")
		message, _, _ := unstructured.NestedString(condition, "message")
		detail := strings.Trim(reason+": "+message, ": ")
		switch condition["type"] {
		case "Ready":
			if known {
				s.Ready = &status
			}
			if known && !status {
				s.Message = detail
			}
		case "Active":
			if known {
				s.Active = &status
			}
		case "Fallback":
			if s.Fallback = status; status && s.Message == "" {
				s.Message = detail
			}
		case "Paused":
			s.Paused = s.Paused || status
		}
	}
}

type window struct {
	start, end cron.Schedule
	replicas   int64
}

func parseWindow(meta map[string]string) (window, error) {
	// the trigger is the namespace owner's text, shown to every viewer and in the error below
	if !display.Showable(meta["start"], maxWindowText) || !display.Showable(meta["end"], maxWindowText) || !display.Showable(meta["timezone"], maxTimezoneText) || !display.Showable(meta["desiredReplicas"], maxWindowText) {
		return window{}, errors.New("a cron trigger cannot be shown: its start, end, timezone or desiredReplicas is too long or has a character that is not shown")
	}
	prefix := ""
	if tz := meta["timezone"]; tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return window{}, fmt.Errorf("timezone %q: %v", tz, err)
		}
		prefix = "CRON_TZ=" + tz + " "
	}
	start, err := schedule.Parse(prefix + meta["start"])
	if err != nil {
		return window{}, fmt.Errorf("start %q: %v", meta["start"], err)
	}
	end, err := schedule.Parse(prefix + meta["end"])
	if err != nil {
		return window{}, fmt.Errorf("end %q: %v", meta["end"], err)
	}
	replicas, err := strconv.ParseInt(strings.TrimSpace(meta["desiredReplicas"]), 10, 64)
	if err != nil {
		return window{}, fmt.Errorf("desiredReplicas %q: %v", meta["desiredReplicas"], err)
	}
	return window{start: start, end: end, replicas: clampReplicas(replicas)}, nil
}

// desired is the replica count KEDA aims for at t: the largest desiredReplicas
// of the active cron windows, kept within min/max. A window is active, as in
// KEDA's cron scaler, when its next end comes before its next start.
func desired(s *model.Scaling, windows []window, t time.Time) int64 {
	n := s.MinReplicas
	for _, w := range windows {
		if w.end.Next(t).Before(w.start.Next(t)) && w.replicas > n {
			n = w.replicas
		}
	}
	return min(n, s.MaxReplicas)
}
