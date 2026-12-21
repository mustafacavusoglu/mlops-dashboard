package environments

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"monitor/internal/cluster"
	"monitor/internal/datafile"
	"monitor/internal/thanos"
)

// Start reads the environments file and the token Secret, then builds and
// starts every environment: the local one first (the default), then the
// file's, in its order. Every configuration error is found before anything
// starts, and stops the start. local are the clients of the cluster the pod runs in.
func Start(ctx context.Context, shared Shared, local cluster.Clients) (*Set, error) {
	cfg := shared.Config
	remotes, err := ReadFile(cfg.EnvironmentsFile, cfg)
	if err != nil {
		return nil, err
	}
	reaches := make([]reach, len(remotes))
	extraCA := make([]bool, len(remotes))
	for i, spec := range remotes {
		if reaches[i], extraCA[i], err = remoteReach(spec, cfg.EnvironmentSecretsDir, cfg.ReportDataDir); err != nil {
			return nil, err
		}
	}

	localSpec := Local(cfg)
	if strings.HasPrefix(localSpec.LiteLLMURL, "http://") {
		log.Printf("warning: LITELLM_URL is not https; the LiteLLM key is sent in clear text inside the cluster network")
	}
	localReach := reach{clients: local, litellmKey: cfg.LiteLLMMasterKey, dataDir: cfg.ReportDataDir}
	if cfg.ThanosURL != "" {
		localReach.thanos = func(timeout time.Duration) *thanos.Client { return thanos.New(cfg.ThanosURL, timeout) }
	}
	set := &Set{editor: shared.Editor, location: cfg.ReportTimezone, list: []*Environment{start(ctx, shared, localSpec, localReach)}}
	log.Print(describe(localSpec, false, cfg.AzureValuesRepoURLTemplate != ""))
	for i, spec := range remotes {
		set.list = append(set.list, start(ctx, shared, spec, reaches[i]))
		log.Print(describe(spec, extraCA[i], cfg.AzureValuesRepoURLTemplate != ""))
	}
	return set, nil
}

// remoteReach reads a remote environment's credentials and makes its
// clients; with a report and REPORT_DATA_DIR set, its data directory
// (REPORT_DATA_DIR/envs/<id>, 0700) is made too.
func remoteReach(spec Spec, secretsDir, dataDir string) (reach, bool, error) {
	creds, err := ReadCredentials(secretsDir, spec)
	if err != nil {
		return reach{}, false, err
	}
	r := reach{litellmKey: creds.LiteLLMKey, roots: creds.Roots, prefix: spec.ID + " "}
	// a metrics-only environment has no Kubernetes client at all: nothing dials its API server
	if !spec.MetricsOnly {
		if r.clients, err = cluster.NewRemoteClients(spec.APIURL, creds.TokenFile, creds.Roots); err != nil {
			return reach{}, false, fmt.Errorf("environment %s: %w", spec.ID, err)
		}
	}
	if spec.ThanosURL != "" {
		// the same token as the API server's: the reader ServiceAccount is bound to cluster-monitoring-view
		r.thanos = func(timeout time.Duration) *thanos.Client {
			return thanos.NewWith(spec.ThanosURL, timeout, creds.TokenFile, creds.Roots).Named(spec.ID)
		}
	}
	if dataDir != "" && (spec.ThanosURL != "" || spec.LiteLLMURL != "") {
		if r.dataDir, err = datafile.EnvDir(dataDir, spec.ID); err != nil {
			return reach{}, false, fmt.Errorf("environment %s: report directory: %w", spec.ID, err)
		}
	}
	return r, creds.CAFile != "", nil
}

// describe is an environment's startup line: where it is read and what is
// on, never a token, a key or their length.
func describe(spec Spec, extraCA, valuesOn bool) string {
	on := func(set bool) string {
		if set {
			return "on"
		}
		return "off"
	}
	where := "in-cluster"
	switch {
	case spec.MetricsOnly:
		where = "off (metrics only)"
	case spec.APIURL != "":
		where = spec.APIURL
	}
	line := fmt.Sprintf("environment %s: kubernetes %s, thanos %s, litellm %s", spec.ID, where, on(spec.ThanosURL != ""), on(spec.LiteLLMURL != ""))
	if valuesOn && !spec.MetricsOnly {
		line += ", values branch " + spec.ValuesBranch
	} else {
		line += ", values off"
	}
	if extraCA {
		line += ", extra CA"
	}
	if spec.EditorsOnly {
		line += ", editors only"
	}
	return line
}
