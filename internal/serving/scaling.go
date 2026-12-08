package serving

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/model"

	"github.com/robfig/cron/v3"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// KEDA's defaults when a ScaledObject leaves the bounds out.
const (
	kedaMinReplicas = 0
	kedaMaxReplicas = 100
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// AttachScaling joins each KEDA ScaledObject to the model whose workload it
// scales: KServe names a RawDeployment predictor "<name>-predictor" and an
// LLMInferenceService workload "<name>-kserve"; the bare name and the
// serving.kserve.io/inferenceservice label also count.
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
		if !ok {
			i, ok = index[cluster.Key(so.GetNamespace(), so.GetLabels()[inferenceServiceLabel])]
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
		s.MinReplicas = *n
	}
	if n := cluster.NestedInt(so.Object, "spec", "maxReplicaCount"); n != nil {
		s.MaxReplicas = *n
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
	// Week[d][h]: d = 0 is Monday, hours in the first cron trigger's timezone.
	local := now.In(location)
	monday := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location).AddDate(0, 0, -(int(local.Weekday())+6)%7)
	s.Week = make([][]int64, 7)
	for d := range s.Week {
		s.Week[d] = make([]int64, 24)
		for h := range s.Week[d] {
			s.Week[d][h] = desired(s, windows, monday.AddDate(0, 0, d).Add(time.Duration(h)*time.Hour))
		}
	}
	return s
}

type window struct {
	start, end cron.Schedule
	replicas   int64
}

func parseWindow(meta map[string]string) (window, error) {
	prefix := ""
	if tz := meta["timezone"]; tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return window{}, fmt.Errorf("timezone %q: %v", tz, err)
		}
		prefix = "CRON_TZ=" + tz + " "
	}
	start, err := cronParser.Parse(prefix + meta["start"])
	if err != nil {
		return window{}, fmt.Errorf("start %q: %v", meta["start"], err)
	}
	end, err := cronParser.Parse(prefix + meta["end"])
	if err != nil {
		return window{}, fmt.Errorf("end %q: %v", meta["end"], err)
	}
	replicas, err := strconv.ParseInt(strings.TrimSpace(meta["desiredReplicas"]), 10, 64)
	if err != nil {
		return window{}, fmt.Errorf("desiredReplicas %q: %v", meta["desiredReplicas"], err)
	}
	return window{start: start, end: end, replicas: replicas}, nil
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
