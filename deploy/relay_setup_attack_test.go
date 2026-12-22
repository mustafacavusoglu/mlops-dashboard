package deploy

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"monitor/internal/relay"
)

// Adversarial review of the relay's second allowlist layer (SETUP.md 8.13,
// docs/relay.md, docs/guvenlik-incelemesi.md R8). These tests fail until the
// findings they describe are fixed.

func setup813(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../SETUP.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "**8.13.")
	if !found {
		t.Fatal("SETUP.md has no 8.13")
	}
	section, _, _ = strings.Cut(section, "**e) Köprüyü kaldırma")
	return section
}

// Finding: the RELAY_ALLOW check in SETUP 8.13 a) says "geçerli" for tokens
// the router drops. Its IPv6 pattern ([0-9A-Fa-f]{0,4}(:[0-9A-Fa-f]{0,4}){2,7})
// accepts anything with two to seven colons: "1:2:3", ":::", "1::2::3". The
// router's parseIPList (net.ParseIP, net.ParseCIDR) drops each of them; alone,
// nothing survives and the Route is written without an allowlist (open to
// all), while the relay refuses RELAY_ALLOWED_SOURCES and does not start. The
// check exists to stop exactly this before `oc apply`; it must refuse every
// token net.ParseIP and net.ParseCIDR refuse.
func TestSetupAllowlistCheckRefusesWhatTheRouterDrops(t *testing.T) {
	section := setup813(t)
	var script []string
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "ip4='") || strings.HasPrefix(line, "ip6='") || strings.HasPrefix(line, `if [ "$(printf '%s' "$RELAY_ALLOW"`) {
			script = append(script, line)
		}
	}
	if len(script) != 3 {
		t.Fatalf("SETUP.md 8.13 a): found %d of the 3 check lines (ip4=, ip6=, if ...)", len(script))
	}
	routerKeeps := func(token string) bool {
		if net.ParseIP(token) != nil {
			return true
		}
		_, _, err := net.ParseCIDR(token)
		return err == nil
	}
	for _, value := range []string{"1:2:3", ":::", "1::2::3", "10.20.30.0/27 1:2:3", "2001:db8::1 10.20.30.0/27", "::1", "10.20.30.0/27 10.20.31.5"} {
		valid := strings.TrimSpace(value) == value && !strings.Contains(value, "  ")
		for _, token := range strings.Fields(value) {
			valid = valid && routerKeeps(token)
		}
		cmd := exec.Command("sh", "-c", strings.Join(script, "\n"))
		cmd.Env = append(os.Environ(), "RELAY_ALLOW="+value)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v\n%s", value, err, out)
		}
		if said := strings.Contains(string(out), "geçerli:"); said != valid {
			t.Errorf("RELAY_ALLOW=%q: the check says %q; the router %s", value, strings.TrimSpace(string(out)), map[bool]string{true: "keeps every token", false: "drops a token (if none is left the Route is open to all)"}[valid])
		}
	}
}

// Finding: SETUP 8.13 b) tells the operator to expect the log line
// `relay allows sources [10.20.30.0/27 10.20.31.5]`, but cmd/relay prints the
// parsed prefixes with %v: a bare address becomes "10.20.31.5/32". The line in
// the guide never appears as written.
func TestSetupExpectedSourcesLogLineIsWhatTheRelayPrints(t *testing.T) {
	section := setup813(t)
	m := regexp.MustCompile(`RELAY_ALLOW="([^"]+)"`).FindStringSubmatch(section)
	if m == nil {
		t.Fatal("SETUP.md 8.13 a) sets no RELAY_ALLOW example")
	}
	sources, err := relay.ParseSources(m[1])
	if err != nil {
		t.Fatal(err)
	}
	printed := fmt.Sprintf("relay allows sources %v (the router's X-Forwarded-For)", sources) // as cmd/relay/main.go
	if !strings.Contains(section, printed) {
		t.Errorf("SETUP.md 8.13 b) does not show the line the relay prints for RELAY_ALLOW=%q:\n  %s", m[1], printed)
	}
}

// Finding: the docs say the relay's RELAY_ALLOWED_SOURCES check also closes a
// second, allowlist-less Route that someone with `create routes` in mlops-apps
// opens to the relay's Service (SETUP 8.13 "Başka Route", docs/relay.md
// "İzin listesi iki katmanlıdır", guvenlik-incelemesi R8). It does not: the
// forwarded-header policy is per Route (openshift/router
// haproxy-config.template, backend section: the annotation wins over
// ROUTER_SET_FORWARDED_HEADERS). A Route annotated
// `haproxy.router.openshift.io/set-forwarded-headers: if-none` gets `option
// forwardfor if-none`, and `never` gets nothing: the client's own
// X-Forwarded-For reaches the relay unchanged, and a forged allowed address
// passes the check. The second layer closes a second Route only when that
// Route's policy is append or replace. The docs must say so (and the
// verification step should list every Route to the relay's Service), instead
// of claiming the case is closed.
func TestDocsDoNotClaimTheRelayClosesAnyRouteRegardlessOfItsForwardedHeaderPolicy(t *testing.T) {
	for file, marker := range map[string]string{
		"../SETUP.md":                    "**Başka Route.**",
		"../docs/relay.md":               "ikinci bir Route",
		"../docs/guvenlik-incelemesi.md": "ikinci bir Route",
	} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.Contains(line, marker) {
				continue
			}
			found = true
			if !strings.Contains(line, "if-none") && !strings.Contains(line, "never") {
				t.Errorf("%s: the paragraph with %q claims the relay closes a second Route without saying that a Route with set-forwarded-headers: if-none or never passes a forged X-Forwarded-For through", file, marker)
			}
		}
		if !found {
			t.Errorf("%s: no paragraph with %q", file, marker)
		}
	}
}
