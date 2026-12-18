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
	"syscall"
	"time"
	_ "time/tzdata"

	"monitor/internal/access"
	"monitor/internal/azure"
	"monitor/internal/cluster"
	"monitor/internal/config"
	"monitor/internal/environments"
	"monitor/internal/mail"
	"monitor/internal/pages"
	"monitor/internal/projects"
	"monitor/internal/readonly"
	"monitor/internal/registry"
	"monitor/internal/screens"
	"monitor/internal/webui"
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
	clients, err := cluster.NewClients()
	if err != nil {
		log.Fatal(err)
	}

	projectSource := projects.NewSource(cfg, nil)
	// Shared screen definitions: a JSON file next to the project list (off when the path is empty).
	screenSource := screens.NewSource(azure.New(cfg, nil).File, cfg.AzureScreensPath, cfg.ProjectRefreshInterval, cfg.CustomMetrics)
	imageChecker := registry.NewChecker(cfg.NexusManifestURLTemplate, cfg.RegistryCheckMethod, cfg.ImageCacheTTL, cfg.RegistryCheckConcurrency, cfg.UpstreamTimeout)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go projectSource.Run(ctx)
	go screenSource.Run(ctx)

	// Who may open the app and who is an editor, by OpenShift group: read from
	// the access file, and read again while running. Users are always looked
	// up on the local cluster, whichever environment they look at.
	roles, err := access.FromFile(clients.APIHost, clients.UserTransport, cfg.AccessFile)
	if err != nil {
		log.Fatal(err)
	}
	go roles.Watch(ctx, cfg.AccessFile, 30*time.Second)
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
	// the custom metrics of the published screens a manager or viewer sees
	publishedMetrics := func(r *http.Request) map[string]bool { return pageStore.Metrics(roles.Role(r), roles.Groups(r)) }

	// Every environment (the local cluster, and those of ENVIRONMENTS_FILE):
	// its watchers, Thanos, LiteLLM, values.yaml branch and period report
	// (internal/environments). Its routes take ?env=<id>; without it, the local one.
	envs, err := environments.Start(ctx, environments.Shared{
		Config: cfg, Projects: projectSource.Snapshot, Screens: screenSource.Snapshot, Images: imageChecker,
		Values: azure.New(cfg, nil).FileOf, Editor: roles.Editor,
		ViewerMetrics: func(r *http.Request) map[string]bool {
			shown := screenSource.ManagerMetrics(roles.Groups(r))
			maps.Copy(shown, publishedMetrics(r))
			return shown
		},
	}, clients)
	if err != nil {
		log.Fatal(err)
	}
	pageStore.UseEnvironments(envs.Pages())

	// One mux per app under /api; a new app adds its own route here. Without
	// Thanos (or without Thanos and LiteLLM, for the report) an environment's
	// route answers 404, which the UI reads as "off".
	api := http.NewServeMux()
	api.Handle("/api/environments", envs)
	api.Handle("/api/dashboard", envs.Handler(environments.Dashboard))
	api.Handle("/api/insight", envs.Handler(environments.Insight))
	// the period report holds sums only: viewers too
	api.Handle("/api/report", envs.Handler(environments.Report))
	// minute-by-minute replica history is part of the MLOps view
	api.Handle("/api/history", roles.RequireEditor(envs.Handler(environments.History)))
	// keys, teams and users of the gateway are for editors only
	api.Handle("/api/litellm", roles.RequireEditor(envs.Handler(environments.LiteLLM)))
	api.Handle("/api/pages", pageStore.Handler(roles.Role, roles.Groups, screenSource.Snapshot))
	api.Handle("/api/pages/", pageStore.Handler(roles.Role, roles.Groups, screenSource.Snapshot))
	// a screen limited to some groups is sent to their members (and editors) only
	api.Handle("/api/screens", screenSource.Handler(roles.Editor, roles.Groups, publishedMetrics))
	// Scheduled report e-mail (MAIL_ENABLED): templates and schedules in
	// mail.json (read by UseMail, before the server starts), routes under
	// /api/mail (editors), one scheduler goroutine. Off, the routes answer 404,
	// nothing is scheduled and mail.json is left as it is. A mail holds what
	// a viewer sees of its schedule's environment: the same viewer answers the
	// share links read.
	if cfg.Mail.Enabled {
		sender := mail.NewSender(cfg.Mail)
		pageStore.UseMail(&mail.Service{Config: cfg.Mail, Location: cfg.ReportTimezone, Send: sender.Send, Collect: envs.MailData, Preview: envs.PreviewData})
		go pageStore.RunMail(ctx)
		// the address mail goes to and the domains it may go to; never the user or password
		log.Printf("mail: on, SMTP %s:%d (%s), %d recipient domains, SMTP AUTH: %t", cfg.Mail.Host, cfg.Mail.Port, cfg.Mail.TLS, len(cfg.Mail.AllowedDomains), cfg.Mail.Username != "")
	}
	api.Handle("/api/mail", pageStore.MailHandler(roles.Role))
	api.Handle("/api/mail/", pageStore.MailHandler(roles.Role))
	// Every API route is behind the guard: a user in neither setting gets
	// nothing. Only /api/me is outside, so such a user can be told why, and
	// the share links' routes (/api/share/meta, /dashboard, /insight and
	// /report, the token in the X-Share-Token header, never in the path),
	// which answer whoever holds a valid link (and 404 to everyone with
	// SHARE_LINKS off); the login proxy lets only these through without login
	// (deploy/openshift.yaml, --skip-auth-regex).
	guarded := http.NewServeMux()
	guarded.Handle("/api/me", roles.Me())
	// a link answers with the viewer data of the environment it was made for
	guarded.Handle("/api/share/", pageStore.Public(screenSource.Snapshot, envs.ShareViews))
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
