// Command relay is the temporary read-only API bridge (internal/relay): it
// runs in a remote cluster, behind a reencrypt Route, and forwards the app's
// list and watch requests to that cluster's API server until the API port
// (6443) is reachable directly. Remove it then (SETUP.md, Adım 8).
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"monitor/internal/relay"
)

// Fixed by deploy/relay.example.yaml: nothing here is a setting.
const (
	addr     = ":8443"
	certFile = "/etc/relay/tls/tls.crt" // the service serving certificate
	keyFile  = "/etc/relay/tls/tls.key"
	upstream = "https://kubernetes.default.svc"
	// caFile is the cluster CA from the kube-root-ca.crt ConfigMap: the pod
	// mounts this CA and no ServiceAccount token.
	caFile = "/etc/relay/kube-ca/ca.crt"
)

func main() {
	resources, err := relay.ResourcesFromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	maxConcurrent, err := positiveEnv("RELAY_MAX_CONCURRENT", relay.DefaultMaxConcurrent)
	if err != nil {
		log.Fatal(err)
	}
	maxLists, err := positiveEnv("RELAY_MAX_LISTS", relay.DefaultMaxConcurrentLists)
	if err != nil {
		log.Fatal(err)
	}
	// required: the second, fail-closed source check behind the Route's ip_whitelist
	sources, err := relay.ParseSources(os.Getenv("RELAY_ALLOWED_SOURCES"))
	if err != nil {
		log.Fatal(err)
	}
	roots, err := clusterCA(caFile)
	if err != nil {
		log.Fatal(err)
	}
	target, _ := url.Parse(upstream)
	handler := relay.New(relay.Config{
		Upstream:           target,
		Transport:          relay.UpstreamTransport(roots),
		Rules:              relay.NewRules(resources),
		MaxConcurrent:      maxConcurrent,
		MaxConcurrentLists: maxLists,
		AllowedSources:     sources,
	})
	server := &http.Server{
		Addr:    addr,
		Handler: handler,
		// No ReadTimeout or WriteTimeout: a watch streams for minutes, and a
		// read deadline would cancel its context. Requests have no body; the
		// handler bounds every request with its own deadline.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	for _, r := range resources {
		log.Printf("relay allows %s/%s/%s", r.Group, r.Version, r.Resource)
	}
	log.Printf("relay allows sources %v (the router's X-Forwarded-For)", sources)
	log.Printf("relay listening on %s, forwarding to %s, at most %d requests (%d lists) at once", addr, upstream, maxConcurrent, maxLists)
	if err := server.ListenAndServeTLS(certFile, keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// clusterCA is a pool of the certificates in file and no others.
func clusterCA(file string) (*x509.CertPool, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("cluster CA: %w", err)
	}
	defer f.Close()
	pem, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("cluster CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("cluster CA %s holds no PEM certificate", file)
	}
	return roots, nil
}

func positiveEnv(key string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 4096 {
		return 0, fmt.Errorf("%s must be a number from 1 to 4096, got %.20q", key, value)
	}
	return n, nil
}
