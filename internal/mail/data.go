package mail

import (
	"cmp"
	"slices"
	"time"

	"monitor/internal/insight"
	"monitor/internal/model"
	"monitor/internal/report"
)

// Data is what a mail is made of: the viewer's share of the server's
// in-memory sources, for one closed period. Every field may be empty; a
// section without data says so.
type Data struct {
	Window report.Window
	// Latency is each served LLM's p95 latency and time to first token, now (last hour).
	Latency []Latency
	// Profiles is the capacity and use of each GPU profile now.
	Profiles []Profile
	// Inventory counts the models and batch jobs by kind and how many are healthy.
	Inventory []Count
	Batch     BatchHealth
	// Problems counts open problems by kind; nil when MANAGER_SHOW_PROBLEMS is off.
	Problems []Count
	// NoCluster: the environment is metrics-only (0.0.55-console), so the
	// sections of cluster objects (inventory, job health, problems) have no data.
	NoCluster bool
}

type Latency struct {
	Model, Namespace string
	P95, FirstToken  float64
	HasP95, HasFirst bool
	Requests24h      float64
}

type Profile struct {
	Name                string
	Capacity, Requested float64
}

type Count struct {
	Label          string
	Total, Healthy int
}

// BatchHealth: the scheduled jobs, their runs in the period and the jobs
// whose last run failed.
type BatchHealth struct {
	Jobs, Suspended int
	Runs, Succeeded int
	Failed          []string // namespace/name, newest failure first; nil when MANAGER_SHOW_PROBLEMS is off
}

// Collect builds Data from the sources' viewer answers; snap and dash may be nil.
func Collect(w report.Window, snap *insight.Snapshot, dash *model.DashboardResponse, loc *time.Location) Data {
	d := Data{Window: w}
	if snap != nil {
		for _, u := range snap.Usage {
			l := Latency{Model: u.Model, Namespace: u.Namespace}
			if u.LatencyP95 != nil {
				l.P95, l.HasP95 = *u.LatencyP95, true
			}
			if u.FirstTokenP95 != nil {
				l.FirstToken, l.HasFirst = *u.FirstTokenP95, true
			}
			if u.Requests24h != nil {
				l.Requests24h = *u.Requests24h
			}
			if l.HasP95 || l.HasFirst {
				d.Latency = append(d.Latency, l)
			}
		}
		// the busiest first: their speed is what most users feel
		slices.SortStableFunc(d.Latency, func(a, b Latency) int { return cmp.Compare(b.Requests24h, a.Requests24h) })
		for _, p := range snap.GPU.Profiles {
			if p.Capacity != nil && *p.Capacity > 0 {
				requested := 0.0
				if p.Requested != nil {
					requested = *p.Requested
				}
				d.Profiles = append(d.Profiles, Profile{Name: p.Profile, Capacity: *p.Capacity, Requested: requested})
			}
		}
	}
	if dash == nil {
		return d
	}
	d.NoCluster = dash.Sources.Cluster.State == model.StateOff
	order := []string{model.TypeLLM, model.TypeML, model.TypeCustomServe, "other"}
	labels := map[string]string{model.TypeLLM: "Dil modeli (LLM)", model.TypeML: "Tahmin modeli (ML)", model.TypeCustomServe: "Özel servis", "other": "Diğer servis"}
	byType := map[string]*Count{}
	problems := map[string]int{}
	for _, m := range dash.Models {
		key := m.Type
		if labels[key] == "" {
			key = "other"
		}
		c := byType[key]
		if c == nil {
			c = &Count{Label: labels[key]}
			byType[key] = c
		}
		c.Total++
		if m.State == model.ModelReady && m.Rollout == nil {
			c.Healthy++
		} else {
			problems[c.Label]++
		}
	}
	for _, key := range order {
		if c := byType[key]; c != nil {
			d.Inventory = append(d.Inventory, *c)
		}
	}
	from, to := localDay(w.From, 0, loc), localDay(w.To, 1, loc)
	jobs := Count{Label: jobsLabel}
	type failure struct {
		name string
		at   time.Time
	}
	var failed []failure
	for _, cw := range dash.CronWorkflows {
		jobs.Total++
		if cw.Suspended {
			d.Batch.Suspended++
		}
		for _, run := range cw.History {
			if run.StartedAt == nil || run.StartedAt.Before(from) || !run.StartedAt.Before(to) {
				continue
			}
			switch run.Phase {
			case "Succeeded":
				d.Batch.Runs++
				d.Batch.Succeeded++
			case "Failed", "Error":
				d.Batch.Runs++
			}
		}
		if cw.LastRun != nil && (cw.LastRun.Phase == "Failed" || cw.LastRun.Phase == "Error") {
			at := time.Time{}
			if cw.LastRun.StartedAt != nil {
				at = *cw.LastRun.StartedAt
			}
			failed = append(failed, failure{cw.Namespace + "/" + cw.Name, at})
			problems[jobs.Label]++
		} else {
			jobs.Healthy++
		}
	}
	d.Batch.Jobs = jobs.Total
	slices.SortStableFunc(failed, func(a, b failure) int { return b.at.Compare(a.at) })
	for _, f := range failed {
		d.Batch.Failed = append(d.Batch.Failed, f.name)
	}
	if jobs.Total > 0 {
		d.Inventory = append(d.Inventory, jobs)
	}
	if !dash.ManagerProblems {
		d.Batch.Failed = nil // the manager view names no failed job
	} else {
		d.Problems = []Count{}
		for _, c := range d.Inventory {
			if n := problems[c.Label]; n > 0 {
				d.Problems = append(d.Problems, Count{Label: c.Label, Total: n})
			}
		}
	}
	return d
}

// jobsLabel names the batch jobs in the inventory.
const jobsLabel = "Zamanlanmış batch işi"

// localDay is the first instant of the report date plus add days, in loc:
// midnight, or where clocks go forward at midnight (America/Havana,
// America/Santiago, Asia/Beirut) and 00:00 does not exist, the change an hour
// later; time.Date alone would answer 23:00 of the day before. As
// internal/report's startOfDay.
func localDay(date string, add int, loc *time.Location) time.Time {
	t := day(date).AddDate(0, 0, add) // a date in UTC: no summer-time change
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	for start.Day() != t.Day() {
		start = start.Add(time.Hour)
	}
	return start
}
