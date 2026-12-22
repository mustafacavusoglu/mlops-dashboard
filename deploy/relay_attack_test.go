package deploy

import (
	"net"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Finding: the router fails OPEN on a bad allowlist. openshift/router's
// parseIPList (pkg/router/template/template_helper.go) drops every token of
// haproxy.router.openshift.io/ip_whitelist that is not an IP or a CIDR with
// a V(0) log line, returns "" when the value has leading or trailing
// whitespace, and when nothing survives the template emits no `acl
// allowlist` and no `tcp-request content reject`: the Route is reachable
// from every address. "10.20.30.0/27,10.20.31.5" (a comma), a hostname, a
// /33, or a trailing newline in RELAY_ALLOW therefore opens the relay to
// anyone who can reach the Route, with only the bearer token left in front
// of the API server. SETUP.md 8.13 says the placeholder lets nobody in (true)
// but not that an invalid value lets everybody in, and the sed step applies
// RELAY_ALLOW without checking it. The example value must follow the
// router's rules exactly, and 8.13 must say so and check RELAY_ALLOW before
// `oc apply` (the outside-the-list curl in c) is the only net today, and it
// is waived when the operator's machine is behind the same NAT).
func TestAllowlistIsValidForTheRouterAndSetupWarnsThatABadOneFailsOpen(t *testing.T) {
	data, err := os.ReadFile("relay.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*haproxy\.router\.openshift\.io/ip_whitelist:\s*"([^"]*)"`).FindSubmatch(data)
	if m == nil {
		t.Fatal("no ip_whitelist annotation")
	}
	value := string(m[1])
	if strings.TrimSpace(value) != value {
		t.Errorf("ip_whitelist %q has leading or trailing whitespace: the router discards the whole list and opens the Route", value)
	}
	for _, token := range strings.Fields(value) {
		if net.ParseIP(token) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(token); err != nil {
			t.Errorf("ip_whitelist token %q is neither an IP nor a CIDR: the router drops it; if none is left the Route is open to all", token)
		}
	}

	setup, err := os.ReadFile("../SETUP.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(setup), "**8.13.")
	if !found {
		t.Fatal("SETUP.md has no 8.13")
	}
	section, _, _ = strings.Cut(section, "**e) Köprüyü kaldırma")
	warns := false
	for _, line := range strings.Split(section, "\n") {
		if (strings.Contains(line, "ip_whitelist") || strings.Contains(line, "izin listesi")) && strings.Contains(line, "geçersiz") {
			warns = true
		}
	}
	if !warns {
		t.Error("SETUP.md 8.13 does not say that an invalid or padded ip_whitelist value (comma, hostname, bad CIDR, trailing newline) makes the router ignore the list and open the Route to every address, nor does it check RELAY_ALLOW before oc apply")
	}
}
