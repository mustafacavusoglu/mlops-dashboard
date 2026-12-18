package cluster

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"k8s.io/client-go/rest"
)

// maxCABundle bounds a CA bundle file read into memory.
const maxCABundle = 1 << 20

// TrustedRoots are the system's root certificates plus those of the PEM
// bundle in caFile ("" adds none). A file that holds no certificate is an
// error: a typo there would otherwise surface only as "unknown authority".
func TrustedRoots(caFile string) (*x509.CertPool, error) {
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if caFile == "" {
		return roots, nil
	}
	file, err := os.Open(caFile)
	if err != nil {
		return nil, fmt.Errorf("CA bundle: %w", err)
	}
	defer file.Close()
	pem, err := io.ReadAll(io.LimitReader(file, maxCABundle+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("CA bundle: %w", err)
	case len(pem) > maxCABundle:
		return nil, fmt.Errorf("CA bundle %s is larger than %d KiB", caFile, maxCABundle>>10)
	case !roots.AppendCertsFromPEM(pem):
		return nil, fmt.Errorf("CA bundle %s holds no PEM certificate", caFile)
	}
	return roots, nil
}

// NewRemoteClients are the read-only clients of another cluster's API server
// at apiURL (https), authorized by the ServiceAccount token in tokenFile
// (client-go reads it again when it changes) and trusting roots. Nothing
// leaves for any other address: a redirect elsewhere is refused before the
// token is sent (pinned). There is no user transport: users are always
// looked up on the local cluster.
func NewRemoteClients(apiURL, tokenFile string, roots *x509.CertPool) (Clients, error) {
	target, err := url.Parse(apiURL)
	if err != nil || target.Scheme != "https" || target.Host == "" || target.User != nil {
		return Clients{}, fmt.Errorf("the API address must be https://host[:port]")
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return readers(&rest.Config{Host: apiURL, BearerTokenFile: tokenFile, Transport: pinned{next: base, host: target.Host}})
}

// pinned sends https requests to one host and refuses every other before it
// leaves. It sits under client-go's bearer-token wrapper, which adds the
// token to every request it is given, a followed redirect's too.
type pinned struct {
	next http.RoundTripper
	host string
}

func (p pinned) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, p.host) {
		return nil, fmt.Errorf("request to %s refused: this client sends its token to %s only", req.URL.Host, p.host)
	}
	return p.next.RoundTrip(req)
}
