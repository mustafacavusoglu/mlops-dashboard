package deploy

import (
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"monitor/internal/relay"
)

// The relay's limits fit a 500-namespace cluster (docs/relay.md, Yük): the
// app keeps 7 + 1 watch per watched namespace open, each on its own
// connection through the router, plus a few lists. The router's limits are
// above the relay's, so a cap shows up as the relay's logged 429, not as a
// silent reset. The second allowlist is the Route's, and the router writes
// the address it checks.
func TestRelayLimitsFitFiveHundredNamespaces(t *testing.T) {
	data, err := os.ReadFile("relay.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	value := func(pattern string) string {
		m := regexp.MustCompile(pattern).FindSubmatch(data)
		if m == nil {
			t.Fatalf("relay.example.yaml has no %s", pattern)
		}
		return string(m[1])
	}
	number := func(pattern string) int {
		n, err := strconv.Atoi(value(pattern))
		if err != nil {
			t.Fatalf("%s: %v", pattern, err)
		}
		return n
	}
	const watches = 7 + 500
	maxConcurrent := number(`name: RELAY_MAX_CONCURRENT\s+value: "(\d+)"`)
	maxLists := number(`name: RELAY_MAX_LISTS\s+value: "(\d+)"`)
	tcp := number(`rate-limit-connections\.concurrent-tcp: "(\d+)"`)
	rate := number(`rate-limit-connections\.rate-http: "(\d+)"`)
	if maxConcurrent != relay.DefaultMaxConcurrent || maxLists != relay.DefaultMaxConcurrentLists {
		t.Errorf("the file's RELAY_MAX_CONCURRENT %d and RELAY_MAX_LISTS %d are not the relay's defaults %d and %d",
			maxConcurrent, maxLists, relay.DefaultMaxConcurrent, relay.DefaultMaxConcurrentLists)
	}
	if maxConcurrent < watches+maxLists+100 || tcp < maxConcurrent+10 {
		t.Errorf("RELAY_MAX_CONCURRENT %d, concurrent-tcp %d: need room for %d watches and %d lists, and the router above the relay", maxConcurrent, tcp, watches, maxLists)
	}
	if rate < watches+100 {
		t.Errorf("rate-http %d: every watch reconnects within seconds after a relay or router restart (%d)", rate, watches)
	}
	timeout, err := time.ParseDuration(value(`haproxy\.router\.openshift\.io/timeout: (\S+)`))
	if err != nil || timeout <= 10*time.Minute || timeout >= relay.DefaultWatchTimeout {
		t.Errorf("Route timeout %s: above client-go's longest watch (10m), below the relay's watch deadline (%s)", timeout, relay.DefaultWatchTimeout)
	}

	allow := value(`haproxy\.router\.openshift\.io/ip_whitelist: "([^"]*)"`)
	if sources := value(`name: RELAY_ALLOWED_SOURCES\s+value: "([^"]*)"`); sources != allow {
		t.Errorf("RELAY_ALLOWED_SOURCES %q differs from the Route's ip_whitelist %q", sources, allow)
	}
	if _, err := relay.ParseSources(allow); err != nil {
		t.Error(err)
	}
	if value(`haproxy\.router\.openshift\.io/set-forwarded-headers: (\S+)`) != "replace" {
		t.Error("the Route must set-forwarded-headers: replace, so X-Forwarded-For is the router's")
	}
}
