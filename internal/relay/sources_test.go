package relay

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// The relay serves only the sources of RELAY_ALLOWED_SOURCES, read from the
// last X-Forwarded-For value: the router's, with set-forwarded-headers:
// replace its only one. A client cannot add its way in: only the last value
// counts. Missing, garbled, outside: 403, and nothing goes upstream.
// /healthz (the kubelet's probe, which has no such header) stays open.
func TestOnlyAllowedSourcesAreServed(t *testing.T) {
	cases := []struct {
		name   string
		header []string // X-Forwarded-For lines; nil: none
		want   int
	}{
		{"the router's value", []string{"203.0.113.10"}, http.StatusOK},
		{"inside a CIDR", []string{"198.51.100.77"}, http.StatusOK},
		{"IPv4 in IPv6", []string{"::ffff:203.0.113.10"}, http.StatusOK},
		{"IPv6 CIDR", []string{"2001:db8::5"}, http.StatusOK},
		{"spoofed first, router's last", []string{"6.6.6.6, 7.7.7.7, 203.0.113.10"}, http.StatusOK},
		{"spoofed line, router's line last", []string{"6.6.6.6", "203.0.113.10"}, http.StatusOK},
		{"allowed spoofed first, outsider last", []string{"203.0.113.10, 6.6.6.6"}, http.StatusForbidden},
		{"allowed spoofed line, outsider line last", []string{"203.0.113.10", "6.6.6.6"}, http.StatusForbidden},
		{"no header", nil, http.StatusForbidden},
		{"empty", []string{""}, http.StatusForbidden},
		{"trailing comma", []string{"203.0.113.10,"}, http.StatusForbidden},
		{"with a port", []string{"203.0.113.10:443"}, http.StatusForbidden},
		{"a name", []string{"app.example"}, http.StatusForbidden},
		{"a zone", []string{"fe80::1%eth0"}, http.StatusForbidden},
		{"a CIDR", []string{"203.0.113.0/24"}, http.StatusForbidden},
		{"outside", []string{"203.0.113.11"}, http.StatusForbidden},
	}
	up := newUpstream(t, nil)
	sources, err := ParseSources("203.0.113.10 198.51.100.64/27\t2001:db8::/64")
	if err != nil {
		t.Fatal(err)
	}
	h, _ := newRelay(t, up, func(c *Config) { c.AllowedSources = sources })
	forwarded := 0
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/namespaces", nil)
		req.Header = bearer()
		if tc.header != nil {
			req.Header["X-Forwarded-For"] = tc.header
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %q: %d, want %d", tc.name, tc.header, rec.Code, tc.want)
		}
		if tc.want == http.StatusOK {
			forwarded++
		}
	}
	if len(up.requests()) != forwarded {
		t.Errorf("upstream saw %d requests, want %d (only allowed sources)", len(up.requests()), forwarded)
	}
	// POST from an outsider: refused for its source first
	if rec := serve(h, http.MethodPost, "/api/v1/namespaces", http.Header{"X-Forwarded-For": {"6.6.6.6"}}); rec.Code != http.StatusForbidden {
		t.Errorf("outsider POST: %d", rec.Code)
	}
	// the probe needs no header
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/healthz without X-Forwarded-For: %d", rec.Code)
	}
	// no allowed source configured: nothing is served (fail closed)
	closed, _ := newRelay(t, up, func(c *Config) { c.AllowedSources = nil })
	if rec := serve(closed, http.MethodGet, "/version", bearer()); rec.Code != http.StatusForbidden {
		t.Errorf("no allowed sources: %d, want 403", rec.Code)
	}
}

func TestParseSources(t *testing.T) {
	good := map[string][]netip.Prefix{
		"10.20.30.0/27 10.20.31.5":   {netip.MustParsePrefix("10.20.30.0/27"), netip.MustParsePrefix("10.20.31.5/32")},
		" 10.20.30.5/27\n":           {netip.MustParsePrefix("10.20.30.0/27")},
		"2001:db8::1 ::ffff:1.2.3.4": {netip.MustParsePrefix("2001:db8::1/128"), netip.MustParsePrefix("1.2.3.4/32")},
		"::ffff:203.0.113.7/120":     {netip.MustParsePrefix("203.0.113.0/24")},
		"10.0.0.0/8 2001:db8::/32":   {netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8::/32")},
	}
	for value, want := range good {
		got, err := ParseSources(value)
		if err != nil || len(got) != len(want) {
			t.Errorf("%q: %v %v", value, got, err)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%q: %v, want %v", value, got, want)
			}
		}
	}
	for _, value := range []string{"", "  ", "10.20.30.0/27,10.20.31.5", "app.example", "10.20.30.0/33", "300.1.1.1",
		"0.0.0.0/0", "::/0", "fe80::1%eth0", "10.20.30.0/27 x",
		// too wide: IPv4 shorter than /8, IPv6 shorter than /32, mapped shorter than /96+8
		"10.0.0.0/7", "0.0.0.0/1", "2001:db8::/31", "::/1", "::ffff:0.0.0.0/96", "::ffff:10.0.0.0/103", "::ffff:0:0/95"} {
		if got, err := ParseSources(value); err == nil {
			t.Errorf("%q: accepted as %v", value, got)
		}
	}
}
