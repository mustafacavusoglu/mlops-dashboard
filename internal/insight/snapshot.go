package insight

import (
	"sort"
	"strings"
	"time"

	"monitor/internal/config"
	"monitor/internal/thanos"
)

// Snapshot builds the payload from what the last refreshes read.
func (s *Source) Snapshot(now time.Time) Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := Snapshot{
		GeneratedAt:  now,
		Health:       s.health,
		Missing:      append(append([]string{}, s.instantMissing...), s.trendMissing...),
		GPU:          GPU{Namespaces: []Amount{}, MIG: []MIG{}, Profiles: []GpuProfile{}},
		Batch:        s.batch(),
		Usage:        []ModelUsage{},
		Availability: s.availability,
		Trends:       s.trends,
		Custom:       make(map[string]CustomResult, len(s.customNow)),
	}
	for id, result := range s.customNow {
		if result.Error == "" {
			result.Trend = s.customTrends[id]
		}
		snap.Custom[id] = result
	}
	if snap.Availability == nil {
		snap.Availability = []Availability{}
	}
	if snap.Trends == nil {
		snap.Trends = map[string][][2]float64{}
	}
	single := func(name string) *float64 {
		if series := s.instant[name]; len(series) > 0 {
			v := series[0].Points[0].V
			return &v
		}
		return nil
	}

	snap.GPU.Capacity, snap.GPU.Utilization, snap.GPU.Devices = single("gpuCapacity"), single("gpuUtilization"), single("gpuDevices")
	if snap.GPU.Devices != nil {
		snap.GPU.Idle = single("gpuIdle")
	}
	if series := s.instant["gpuRequested"]; len(series) > 0 {
		var total float64
		for _, r := range series {
			total += r.Points[0].V
			if ns := r.Labels["namespace"]; dnsLabel.MatchString(ns) {
				snap.GPU.Namespaces = append(snap.GPU.Namespaces, Amount{Name: ns, Value: r.Points[0].V})
			}
		}
		snap.GPU.Requested = &total
		sort.Slice(snap.GPU.Namespaces, func(i, j int) bool {
			a, b := snap.GPU.Namespaces[i], snap.GPU.Namespaces[j]
			return a.Value > b.Value || (a.Value == b.Value && a.Name < b.Name)
		})
		snap.GPU.Namespaces = snap.GPU.Namespaces[:min(len(snap.GPU.Namespaces), maxNamespaces)]
	}

	mig := map[string]*MIG{}
	migOf := func(r thanos.Series) *MIG {
		profile := r.Labels["resource"]
		if _, ok := migName(s.rules, profile); !ok {
			return &MIG{} // a profile that is not shown; the value goes nowhere
		}
		if mig[profile] == nil {
			mig[profile] = &MIG{Profile: profile}
		}
		return mig[profile]
	}
	for _, r := range s.instant["migCapacity"] {
		v := r.Points[0].V
		migOf(r).Capacity = &v
	}
	for _, r := range s.instant["migRequested"] {
		v := r.Points[0].V
		migOf(r).Requested = &v
	}
	for _, m := range mig {
		snap.GPU.MIG = append(snap.GPU.MIG, *m)
	}
	sort.Slice(snap.GPU.MIG, func(i, j int) bool { return snap.GPU.MIG[i].Profile < snap.GPU.MIG[j].Profile })
	snap.GPU.MIG = snap.GPU.MIG[:min(len(snap.GPU.MIG), maxMIG)]
	snap.GPU.Profiles = s.gpuProfiles(snap.GPU)

	usage := map[[3]string]*ModelUsage{}
	failed := map[[3]string]float64{}
	percent := map[string]bool{"kvCache": true, "prefixCacheHit": true} // reported 0-1
	for name, field := range map[string]func(*ModelUsage) **float64{
		"requests24h":    func(u *ModelUsage) **float64 { return &u.Requests24h },
		"requestRate":    func(u *ModelUsage) **float64 { return &u.RequestRate },
		"tokens24h":      func(u *ModelUsage) **float64 { return &u.Tokens24h },
		"outputRate":     func(u *ModelUsage) **float64 { return &u.OutputRate },
		"running":        func(u *ModelUsage) **float64 { return &u.Running },
		"waiting":        func(u *ModelUsage) **float64 { return &u.Waiting },
		"latencyP95":     func(u *ModelUsage) **float64 { return &u.LatencyP95 },
		"firstTokenP95":  func(u *ModelUsage) **float64 { return &u.FirstTokenP95 },
		"queueP95":       func(u *ModelUsage) **float64 { return &u.QueueP95 },
		"tokenGapP95":    func(u *ModelUsage) **float64 { return &u.TokenGapP95 },
		"kvCache":        func(u *ModelUsage) **float64 { return &u.KVCache },
		"prefixCacheHit": func(u *ModelUsage) **float64 { return &u.PrefixCacheHit },
		"preemptions24h": func(u *ModelUsage) **float64 { return &u.Preemptions24h },
		"failed24h":      nil, // becomes ErrorRate below
	} {
		for _, r := range s.instant[name] {
			key, ok := UsageKey(r.Labels)
			if !ok {
				continue
			}
			v := r.Points[0].V
			if field == nil {
				failed[key] = v
				continue
			}
			if usage[key] == nil {
				usage[key] = &ModelUsage{Namespace: key[0], Workload: key[1], Model: key[2]}
			}
			if percent[name] {
				v *= 100
			}
			*field(usage[key]) = &v
		}
	}
	for key, u := range usage {
		if u.Requests24h != nil && *u.Requests24h > 0 {
			rate := failed[key] / *u.Requests24h * 100
			u.ErrorRate = &rate
		}
	}
	for _, u := range usage {
		snap.Usage = append(snap.Usage, *u)
	}
	value := func(p *float64) float64 {
		if p == nil {
			return 0
		}
		return *p
	}
	sort.Slice(snap.Usage, func(i, j int) bool {
		a, b := snap.Usage[i], snap.Usage[j]
		if value(a.Requests24h) != value(b.Requests24h) {
			return value(a.Requests24h) > value(b.Requests24h)
		}
		return a.Namespace+"/"+a.Workload+"/"+a.Model < b.Namespace+"/"+b.Workload+"/"+b.Model
	})
	snap.Usage = snap.Usage[:min(len(snap.Usage), maxModels)]
	return snap
}

// batch joins the batch metrics by namespace, sorted, bounded.
func (s *Source) batch() []BatchMetrics {
	byNamespace := map[string]*BatchMetrics{}
	for _, f := range batchFields {
		for _, r := range s.instant[f.name] {
			ns := r.Labels["model_name"]
			if !dnsLabel.MatchString(ns) {
				continue
			}
			if byNamespace[ns] == nil {
				byNamespace[ns] = &BatchMetrics{Namespace: ns}
			}
			v := r.Points[0].V
			*f.field(byNamespace[ns]) = &v
		}
	}
	out := make([]BatchMetrics, 0, len(byNamespace))
	for _, b := range byNamespace {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Namespace < out[j].Namespace })
	return out[:min(len(out), maxBatchJobs)]
}

// migName gives the name a MIG resource is shown under, and whether it is shown.
// kube-state-metrics writes the resource label sanitised ("1g.20gb" becomes
// "1g_20gb"). With GPU_SHOWN_PROFILES set, only those profiles are shown, under
// their configured names. Without it every profile is shown, and the name is
// guessed by turning "_" back into "." (an approximation: "1g_10gb_me" becomes
// "1g.10gb.me"). The label comes from Thanos, where any workload that may
// publish metrics can write one, and it reaches every viewer: a name that is
// not a plain profile name is not shown at all.
func migName(rules config.ServingRules, label string) (string, bool) {
	if len(rules.GPUShownProfiles) == 0 {
		prefix := ksmResource(rules.MIGResourcePrefix)
		name := strings.ReplaceAll(strings.TrimPrefix(label, prefix), "_", ".")
		return name, strings.HasPrefix(label, prefix) && config.ValidMIGProfile(name)
	}
	for _, p := range rules.GPUShownProfiles {
		if label == ksmResource(rules.MIGResourcePrefix+p) {
			return p, true
		}
	}
	return "", false
}

// amounts turns requests by namespace into a list, largest first, bounded.
func amounts(byNamespace map[string]float64) []Amount {
	out := make([]Amount, 0, len(byNamespace))
	for name, v := range byNamespace {
		out = append(out, Amount{Name: name, Value: v})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Value > out[j].Value || (out[i].Value == out[j].Value && out[i].Name < out[j].Name)
	})
	return out[:min(len(out), maxNamespaces)]
}

// gpuProfiles builds the per-profile list: the whole GPU first (when the
// cluster has any), then the MIG profiles by name. The totals count every
// namespace; only the namespace list drops names that are not valid.
func (s *Source) gpuProfiles(gpu GPU) []GpuProfile {
	out := []GpuProfile{}
	if whole := s.instant["gpuRequested"]; gpu.Capacity != nil || len(whole) > 0 {
		byNamespace := map[string]float64{}
		for _, r := range whole {
			if ns := r.Labels["namespace"]; dnsLabel.MatchString(ns) {
				byNamespace[ns] += r.Points[0].V
			}
		}
		out = append(out, GpuProfile{Profile: s.rules.GPUFullName, Whole: true, Capacity: gpu.Capacity, Requested: gpu.Requested, Namespaces: amounts(byNamespace)})
	}

	profiles := map[string]*GpuProfile{}
	byProfile := map[string]map[string]float64{}
	profileOf := func(r thanos.Series) *GpuProfile {
		name, ok := migName(s.rules, r.Labels["resource"])
		if !ok {
			return nil
		}
		if profiles[name] == nil {
			profiles[name] = &GpuProfile{Profile: name}
			byProfile[name] = map[string]float64{}
		}
		return profiles[name]
	}
	for _, r := range s.instant["migCapacity"] {
		if p := profileOf(r); p != nil {
			v := r.Points[0].V
			p.Capacity = &v
		}
	}
	for _, r := range s.instant["migRequestedNS"] {
		p := profileOf(r)
		if p == nil {
			continue
		}
		v := r.Points[0].V
		if p.Requested == nil {
			p.Requested = new(float64)
		}
		*p.Requested += v
		if ns := r.Labels["namespace"]; dnsLabel.MatchString(ns) {
			byProfile[p.Profile][ns] += v
		}
	}
	migs := make([]GpuProfile, 0, len(profiles))
	for name, p := range profiles {
		p.Namespaces = amounts(byProfile[name])
		migs = append(migs, *p)
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].Profile < migs[j].Profile })
	return append(out, migs[:min(len(migs), maxMIG)]...)
}
