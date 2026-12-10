// Package readonly holds the app to reading. The app must change nothing, in
// the cluster or in any system it talks to; this makes that a property of the
// running program instead of a habit of its code.
package readonly

import (
	"fmt"
	"net/http"
)

// Transport passes GET and HEAD requests to next (nil: the default transport)
// and refuses every other method before anything is sent. Every client of the
// app is built on it: Azure Repos, the registry, Thanos, LiteLLM, the
// OpenShift user lookup and the Kubernetes clients, whose list and watch
// calls are GET requests. A call that would create, change or delete
// something therefore fails here, whoever writes it and however.
func Transport(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return transport{next}
}

type transport struct{ next http.RoundTripper }

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	// an empty method is GET to net/http
	if req.Method != "" && req.Method != http.MethodGet && req.Method != http.MethodHead {
		return nil, fmt.Errorf("readonly: %q request refused: the app only reads", req.Method)
	}
	return t.next.RoundTrip(req)
}
