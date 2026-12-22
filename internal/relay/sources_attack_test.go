package relay

import (
	"net/http"
	"testing"
)

// Adversarial review of the source check (docs/guvenlik-incelemesi.md R8).
// This test fails until the finding it describes is fixed.

// Finding: ParseSources unmaps a bare IPv4-mapped address ("::ffff:1.2.3.4"
// becomes 1.2.3.4/32, TestParseSources) but keeps an IPv4-mapped prefix
// ("::ffff:203.0.113.0/120") in the IPv6 family, while allowedSource unmaps
// every address before the match. netip.Prefix.Contains never matches an
// IPv4 address against an IPv6 prefix, so such an entry is accepted, logged
// as allowed, and matches nothing: the relay starts and refuses everyone,
// with no hint why. The router, by contrast, keeps the same token
// (net.ParseCIDR accepts it). ParseSources must either unmap the prefix
// (::ffff:a.b.c.d/N -> a.b.c.d/(N-96)) or refuse it at start-up.
func TestMappedIPv4PrefixEitherMatchesOrIsRefused(t *testing.T) {
	sources, err := ParseSources("::ffff:203.0.113.0/120")
	if err != nil {
		return // refused at start-up: fine
	}
	up := newUpstream(t, nil)
	h, _ := newRelay(t, up, func(c *Config) { c.AllowedSources = sources })
	for _, from := range []string{"203.0.113.10", "::ffff:203.0.113.10"} {
		rec := serve(h, http.MethodGet, "/version", http.Header{"Authorization": {testToken}, "X-Forwarded-For": {from}})
		if rec.Code != http.StatusOK {
			t.Errorf("sources %v accepted at start-up, yet %s gets %d: the entry can match nothing", sources, from, rec.Code)
		}
	}
}
