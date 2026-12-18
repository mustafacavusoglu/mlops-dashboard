package cluster

import (
	"fmt"
	"net/http"
	"time"

	"monitor/internal/readonly"

	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

type Clients struct {
	Dynamic   dynamic.Interface
	Discovery discovery.DiscoveryInterface
	// APIHost and UserTransport reach the API server for a request made on a
	// user's behalf: the transport trusts the cluster CA and adds no
	// credentials, so the request carries only the user's own token.
	APIHost       string
	UserTransport http.RoundTripper
}

func NewClients() (Clients, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return Clients{}, fmt.Errorf("load in-cluster Kubernetes config: %w", err)
	}
	return clientsFor(cfg)
}

// clientsFor builds every Kubernetes client of the app on the read-only
// transport: list and watch are GET requests, and nothing else leaves them.
func clientsFor(cfg *rest.Config) (Clients, error) {
	clients, err := readers(cfg)
	if err != nil {
		return Clients{}, err
	}
	userTransport, err := rest.TransportFor(rest.AnonymousClientConfig(cfg))
	if err != nil {
		return Clients{}, fmt.Errorf("create Kubernetes transport: %w", err)
	}
	clients.APIHost, clients.UserTransport = cfg.Host, readonly.Transport(userTransport)
	return clients, nil
}

// discoveryTimeout bounds one question about the served resources; a list
// or watch has no such bound (a watch stays open).
const discoveryTimeout = 30 * time.Second

// readers are the dynamic and discovery clients of cfg, on the read-only transport.
func readers(cfg *rest.Config) (Clients, error) {
	cfg.Wrap(readonly.Transport)
	// under client-go's token wrapper: it sees the token it must keep out of an error
	cfg.Wrap(func(rt http.RoundTripper) http.RoundTripper { return quietErrors{rt} })
	dynamicClient, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("create Kubernetes dynamic client: %w", err)
	}
	discoveryConfig := rest.CopyConfig(cfg)
	discoveryConfig.Timeout = discoveryTimeout
	discoveryClient, err := discovery.NewDiscoveryClientForConfig(discoveryConfig)
	if err != nil {
		return Clients{}, fmt.Errorf("create Kubernetes discovery client: %w", err)
	}
	return Clients{Dynamic: dynamicClient, Discovery: discoveryClient}, nil
}
