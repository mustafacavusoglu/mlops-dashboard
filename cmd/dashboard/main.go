package main

import (
	"context"
	"errors"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"monitor/internal/access"
	"monitor/internal/azure"
	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/dashboard"
	"monitor/internal/history"
	"monitor/internal/insight"
	"monitor/internal/litellm"
	"monitor/internal/mail"
	"monitor/internal/model"
	"monitor/internal/pages"
	"monitor/internal/projects"
	"monitor/internal/readonly"
	"monitor/internal/registry"
	"monitor/internal/report"
	"monitor/internal/screens"
	"monitor/internal/thanos"
	"monitor/internal/values"
	"monitor/internal/webui"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func main() {
	// "probe" is the container probe. Its name changes with what the Template
	// relies on the image to enforce: an image that does not know this name
	// fails the probe, so a Template that leaves access control to the app
	// never runs an older image that would let everyone in.
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		os.Exit(healthcheck())
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if strings.HasPrefix(cfg.LiteLLMURL, "http://") {
		log.Printf("warning: LITELLM_URL is not https; the LiteLLM key is sent in clear text inside the cluster network")
	}
	clients, err := cluster.NewClients()
	if err != nil {
		log.Fatal(err)
	}

	projectSource := projects.NewSource(cfg, nil)
	// Shared screen definitions: a JSON file next to the project list (off when the path is empty).
	screenSource := screens.NewSource(azure.New(cfg, nil).File, cfg.AzureScreensPath, cfg.ProjectRefreshInterval, cfg.CustomMetrics)
	res := cfg.Resources
	// Everything is watched cluster-wide with one informer per resource; only
	// pods are watched per namespace, where CronWorkflows (last-run pods) and
	// InferenceServices (serving pods) run.
	clusterWatcher := cluster.NewWatcher("cluster", clients,
		[]schema.GroupVersionResource{res.CronWorkflows, res.Workflows, res.InferenceServices, res.ServingRuntimes, res.LLMInferenceServices, res.ScaledObjects, cluster.Namespaces},
		cluster.AllNamespaces)
	podWatcher := cluster.NewWatcher("pods", clients,
		[]schema.GroupVersionResource{cluster.Pods},
		func() []string {
			var namespaces []string
			objects := clusterWatcher.Snapshot().Objects
			for _, gvr := range []schema.GroupVersionResource{res.CronWorkflows, res.InferenceServices, res.LLMInferenceServices} {
				for _, object := range objects[gvr] {
					namespaces = append(namespaces, object.GetNamespace())
				}
			}
			return namespaces
		})
	imageChecker := registry.NewChecker(cfg.NexusManifestURLTemplate, cfg.RegistryCheckMethod, cfg.ImageCacheTTL, cfg.RegistryCheckConcurrency, cfg.UpstreamTimeout)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go projectSource.Run(ctx)
	go screenSource.Run(ctx)
	go clusterWatcher.Run(ctx)
	go podWatcher.Run(ctx)

	// Scaling history from Thanos: the Deployments KEDA ScaledObjects scale.
	var historySource *history.Source
	if cfg.ThanosURL != "" {
		historySource = history.NewSource(cfg.ThanosURL, func() []history.Workload {
			var workloads []history.Workload
			for _, so := range clusterWatcher.Snapshot().Objects[res.ScaledObjects] {
				target, _, _ := unstructured.NestedString(so.Object, "spec", "scaleTargetRef", "name")
				// Only Deployments have kube_deployment_* metrics (kind "" is KEDA's default, a Deployment).
				kind, _, _ := unstructured.NestedString(so.Object, "spec", "scaleTargetRef", "kind")
				if target != "" && (kind == "" || kind == "Deployment") {
					workloads = append(workloads, history.Workload{Namespace: so.GetNamespace(), Deployment: target})
				}
			}
			return workloads
		})
		go historySource.Run(ctx)
	}

	// One mux per app under /api; a new app adds its own route here.
	api := http.NewServeMux()
	sources := dashboard.Sources{
		Projects: projectSource.Snapshot,
		Cluster:  clusterWatcher.Snapshot,
		Pods:     podWatcher.Snapshot,
		Images:   imageChecker,
	}
	if historySource != nil {
		sources.History = historySource
	}
	// Who may open the app and who is an editor, by OpenShift group: read from
	// the access file, and read again while running.
	roles, err := access.FromFile(clients.APIHost, clients.UserTransport, cfg.AccessFile)
	if err != nil {
		log.Fatal(err)
	}
	go roles.Watch(ctx, cfg.AccessFile, 30*time.Second)
	// Team, environments and batch deploys of each project, from its own
	// values.yaml on this environment's branch and on the other environments'.
	if cfg.AzureValuesRepoURLTemplate != "" {
		valuesSource := values.NewSource(azure.New(cfg, nil).FileOf, cfg.AzureValuesRepoURLTemplate, cfg.AzureValuesPath,
			cfg.AzureValuesBranch, cfg.AzureValuesOtherBranches,
			cfg.ProjectRefreshInterval, func() []model.Project { return projectSource.Snapshot().Projects })
		go valuesSource.Run(ctx)
		sources.Values = valuesSource
	}
	// a viewer gets the manager view's share of each answer, an editor all of it
	sources.Editor = roles.Editor
	dashboardHandler := dashboard.NewHandler(sources, cfg)
	api.Handle("/api/dashboard", dashboardHandler)
	// what a share link reads: the viewer answers, nothing else (internal/pages)
	shareViews := pages.Views{Dashboard: func(ctx context.Context) any { return dashboardHandler.Viewer(ctx) }}
	// keys, teams and users of the gateway are for editors only
	api.Handle("/api/litellm", roles.RequireEditor(litellm.NewHandler(cfg.LiteLLMURL, cfg.LiteLLMMasterKey, cfg.UpstreamTimeout)))
	// The manager pages as editors changed them and the screens they published,
	// kept in pages.json next to report.json. PUT and DELETE on /api/pages/<id>
	// and /api/pages/screens/<id> are the only routes that accept anything but
	// GET: editors only, same-origin only (see internal/pages).
	pageStore := pages.Open(cfg.ReportDataDir)
	pageStore.ShareLinks = cfg.ShareLinks
	pageStore.UseShareKey(cfg.ShareLinkKey) // links can be shown again; empty: once
	if cfg.ShareLinks {
		// whether the Secret was found, never its value: a mistyped Secret otherwise passes silently
		log.Printf("share links: on, links can be shown again: %t", cfg.ShareLinkKey != "")
	}
	api.Handle("/api/pages", pageStore.Handler(roles.Role, roles.Groups, screenSource.Snapshot))
	api.Handle("/api/pages/", pageStore.Handler(roles.Role, roles.Groups, screenSource.Snapshot))
	// the custom metrics of the published screens a manager or viewer sees
	publishedMetrics := func(r *http.Request) map[string]bool { return pageStore.Metrics(roles.Role(r), roles.Groups(r)) }
	// a screen limited to some groups is sent to their members (and editors) only
	api.Handle("/api/screens", screenSource.Handler(roles.Editor, roles.Groups, publishedMetrics))
	// Manager-view and custom-metric figures from Thanos, read on a fixed cadence
	// and served from memory. Without THANOS_URL the route is absent (404), which
	// the UI reads as "Thanos off".
	var insightSource *insight.Source
	if cfg.ThanosURL != "" {
		insightSource = insight.NewSource(thanos.New(cfg.ThanosURL, cfg.UpstreamTimeout), cfg.Serving,
			func() []insight.Workload {
				// KServe names a model's Deployment "<name>-predictor", an LLMInferenceService's "<name>-kserve".
				objects := clusterWatcher.Snapshot().Objects
				var workloads []insight.Workload
				for _, isvc := range objects[res.InferenceServices] {
					workloads = append(workloads, insight.Workload{Namespace: isvc.GetNamespace(), Deployment: isvc.GetName() + "-predictor"})
				}
				for _, llmisvc := range objects[res.LLMInferenceServices] {
					workloads = append(workloads, insight.Workload{Namespace: llmisvc.GetNamespace(), Deployment: llmisvc.GetName() + "-kserve"})
				}
				return workloads
			},
			func() []insight.CustomMetric {
				// queries come only from the shared screens file, never from a request
				metrics := screenSource.Snapshot().Metrics
				custom := make([]insight.CustomMetric, 0, len(metrics))
				for _, m := range metrics {
					custom = append(custom, insight.CustomMetric{ID: m.ID, Query: m.Query, Label: m.Label, Trend: m.View == "trend"})
				}
				return custom
			})
		go insightSource.Run(ctx)
		shareViews.Insight = func(metrics map[string]bool) any { return insightSource.Viewer(metrics) }
		api.Handle("/api/insight", insightSource.Handler(roles.Editor, func(r *http.Request) map[string]bool {
			shown := screenSource.ManagerMetrics(roles.Groups(r))
			maps.Copy(shown, publishedMetrics(r))
			return shown
		}))
	}
	// The period report (sums per day and month, viewers too), read every 15
	// minutes and served from memory. Without either source the route is absent
	// (404), which the UI reads as "report off".
	var reportSource *report.Source
	if cfg.ThanosURL != "" || cfg.LiteLLMURL != "" {
		var thanosClient *thanos.Client
		var litellmClient *litellm.Client
		if cfg.ThanosURL != "" {
			// its own limit, like the scaling history: days of increase() take longer than UPSTREAM_TIMEOUT allows
			thanosClient = thanos.New(cfg.ThanosURL, max(cfg.UpstreamTimeout, report.QueryTimeout))
		}
		if cfg.LiteLLMURL != "" {
			litellmClient = litellm.NewClient(cfg.LiteLLMURL, cfg.LiteLLMMasterKey, cfg.UpstreamTimeout)
		}
		reportSource = report.NewSource(thanosClient, litellmClient, cfg.Serving, cfg.ReportTimezone, cfg.ReportDataDir)
		go reportSource.Run(ctx)
		api.Handle("/api/report", reportSource)
		shareViews.Report = func() any { return reportSource.Current() }
	}
	// Scheduled report e-mail (MAIL_ENABLED): templates and schedules in
	// mail.json (read by UseMail, before the server starts), routes under
	// /api/mail (editors), one scheduler goroutine. Off, the routes answer 404,
	// nothing is scheduled and mail.json is left as it is. A mail holds what
	// a viewer sees: the same viewer answers the share links read.
	if cfg.Mail.Enabled {
		sender := mail.NewSender(cfg.Mail)
		pageStore.UseMail(&mail.Service{Config: cfg.Mail, Location: cfg.ReportTimezone, Send: sender.Send,
			Collect: func(days int, now time.Time) mail.Data {
				// without a report the mail still names its days
				yesterday := now.In(cfg.ReportTimezone).AddDate(0, 0, -1)
				window := report.Window{From: yesterday.AddDate(0, 0, 1-days).Format(time.DateOnly), To: yesterday.Format(time.DateOnly)}
				if reportSource != nil {
					window = reportSource.Window(now, days)
				}
				var snap *insight.Snapshot
				if insightSource != nil {
					viewer := insightSource.Viewer(nil)
					snap = &viewer
				}
				dash := dashboardHandler.Viewer(context.Background())
				return mail.Collect(window, snap, &dash, cfg.ReportTimezone)
			}})
		go pageStore.RunMail(ctx)
		// the address mail goes to and the domains it may go to; never the user or password
		log.Printf("mail: on, SMTP %s:%d (%s), %d recipient domains, SMTP AUTH: %t", cfg.Mail.Host, cfg.Mail.Port, cfg.Mail.TLS, len(cfg.Mail.AllowedDomains), cfg.Mail.Username != "")
	}
	api.Handle("/api/mail", pageStore.MailHandler(roles.Role))
	api.Handle("/api/mail/", pageStore.MailHandler(roles.Role))
	if historySource != nil {
		// minute-by-minute replica history is part of the MLOps view
		api.Handle("/api/history", roles.RequireEditor(historySource))
	}
	// Every API route is behind the guard: a user in neither setting gets
	// nothing. Only /api/me is outside, so such a user can be told why, and
	// the share links' routes (/api/share/meta, /dashboard, /insight and
	// /report, the token in the X-Share-Token header, never in the path),
	// which answer whoever holds a valid link (and 404 to everyone with
	// SHARE_LINKS off); the login proxy lets only these through without login
	// (deploy/openshift.yaml, --skip-auth-regex).
	guarded := http.NewServeMux()
	guarded.Handle("/api/me", roles.Me())
	guarded.Handle("/api/share/", pageStore.Public(screenSource.Snapshot, shareViews))
	guarded.Handle("/api/", roles.Guard(api))
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           webui.New(guarded, cfg.WebDir, cfg.ShareLinks, cfg.EmbedAllowedOrigins),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second, // only a page edit, a share link or a mail template or schedule has a body, at most 64 KiB
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("HTTP shutdown: %v", err)
		}
	}()

	log.Printf("dashboard listening on %s", cfg.HTTPAddr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// healthcheck is the container probe ("/monitor probe"): the server
// listens on loopback only, behind the login proxy, so the kubelet cannot
// reach /healthz itself and the image has no shell or curl.
func healthcheck() int {
	_, port, err := net.SplitHostPort(os.Getenv("HTTP_ADDR"))
	if err != nil {
		log.Printf("healthcheck: HTTP_ADDR: %v", err)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: readonly.Transport(nil)}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz")
	if err != nil {
		log.Printf("healthcheck: %v", err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("healthcheck: HTTP %d", resp.StatusCode)
		return 1
	}
	return 0
}
