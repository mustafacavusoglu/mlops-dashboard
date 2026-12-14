package deploy

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The login proxy's skip rules (skipAuth, held to the template by
// TestOnlyShareLinksPassTheLoginProxyWithoutLogin) are tried here against a
// large list of attack paths, matched the way openshift/oauth-proxy 4.4 does
// (oauthproxy.go IsWhitelistedPath: Go regexp on req.URL.Path, the decoded
// path without the query, case-sensitive). Every path that passes must be
// one of the five exact share paths or one asset file name, with no dot
// segment, so the app behind the proxy can only answer it with a share
// handler or a static file, and no path that passes can carry a token.
func TestSkipAuthRulesSurviveAnAttackList(t *testing.T) {
	rules := make([]*regexp.Regexp, len(skipAuth))
	for i, rule := range skipAuth {
		if !strings.HasPrefix(rule, "^/") || !strings.HasSuffix(rule, "$") || strings.Contains(rule, ".*") || strings.Contains(rule, ".+") || strings.Contains(rule, "(?i)") {
			t.Errorf("rule %q is not anchored to one exact path shape", rule)
		}
		rules[i] = regexp.MustCompile(rule)
	}
	skips := func(raw string) (bool, string) {
		u, err := url.Parse(raw)
		if err != nil {
			return false, ""
		}
		for _, rule := range rules {
			if rule.MatchString(u.Path) {
				return true, u.Path
			}
		}
		return false, u.Path
	}
	dotSegment := func(p string) bool {
		return slices.ContainsFunc(strings.Split(p, "/"), func(seg string) bool { return seg == "." || seg == ".." })
	}
	tok := strings.Repeat("aZ0_-", 8) + "abc"
	sharePaths := []string{"/share", "/api/share/meta", "/api/share/dashboard", "/api/share/insight", "/api/share/report"}
	guarded := []string{"/", "/exec", "/screen/x", "/api", "/api/", "/api/me", "/api/pages", "/api/pages/", "/api/pages/shares", "/api/pages/shares/0123456789ab",
		"/api/pages/screens/x", "/api/dashboard", "/api/insight", "/api/report", "/api/litellm", "/api/history", "/api/screens", "/healthz", "/index.html", "/oauth/start", "/oauth/callback"}
	tricks := []string{
		"", "/", "/.", "/..", "/../", "/../..", "/x", "/dashboard/", "/dashboard/x", "/DASHBOARD", "/Dashboard", "x", ".", "..", "/%2e%2e", "%2F..", "%2f..%2f..",
		"%00", "%0a", "%20", "%09", "%2e", "%2F", "%252F", ";x", ";/../api/pages", "?x=/api/pages", "?/../", "#x", "/./", "/%2e/", "​", "。", "/..;/", "/..%2f",
	}
	// 1. every guarded route, as is and dressed up with every trick, stays guarded;
	// what passes is exactly a share path or an asset, and holds no token
	var seen []string
	prefixes := append([]string{"/share/" + tok, "/api/share/" + tok, "/api/share/meta", "/api/share/meta/" + tok, "/assets/a.js"}, sharePaths...)
	for _, route := range guarded {
		for _, trick := range append(tricks, "/share/"+tok, "/api/share/"+tok, "/share", "/api/share/meta", "/api/share/dashboard", "/assets/a.js",
			"/../share", "/../api/share/meta", "/../share/"+tok, "/../api/share/"+tok, "/../assets/a.js") {
			candidates := []string{route + trick, trick + route}
			for _, prefix := range prefixes {
				candidates = append(candidates, prefix+route, prefix+trick)
			}
			for _, raw := range candidates {
				if ok, decoded := skips(raw); ok {
					if !slices.Contains(sharePaths, decoded) && !strings.HasPrefix(path.Clean(decoded), "/assets/") || dotSegment(decoded) || strings.Contains(decoded, tok) {
						seen = append(seen, raw+" -> "+decoded)
					}
				}
			}
		}
	}
	if len(seen) > 0 {
		t.Errorf("these pass the proxy and are not a share or asset path:\n%s", strings.Join(seen, "\n"))
	}
	// 2. the share paths are exact: no token, no extra segment, no other case, nothing after /share/
	for _, bad := range []string{
		"/share/", "/share/" + tok, "/share/" + tok[:42], "/share/" + tok + "/", "/share/x", "/share/meta", "/share/.", "/share/..", "/share/%2e", "/share/%2F", "/share//",
		"/share/" + tok + "/dashboard", "/share%2F" + tok, "/share%2f", "/share%00", "/share%20", "/share.", "/share.html", "/sharex", "/Share", "/SHARE", "//share", "/./share", "/x/share",
		"/api/share", "/api/share/", "/api/share/" + tok, "/api/share/" + tok + "/dashboard", "/api/share/" + tok + "/insight", "/api/share/" + tok + "/report",
		"/api/share/meta/", "/api/share/meta/x", "/api/share/meta/" + tok, "/api/share/meta/..", "/api/share/meta%2F" + tok, "/api/share/meta%2F..%2F..%2Fpages",
		"/api/share/metax", "/api/share/Meta", "/api/share/META", "/api/share/dashboards", "/api/share/dashboard/", "/api/share/dashboard/report", "/api/share//meta",
		"/api/share/./meta", "/api/share/pages", "/api/share/shares", "/api/share/me", "/api/share/meta%00", "/api/share/meta%20", "/api/share/meta;x", "/api/sharex/meta",
		"/api/share/" + strings.Repeat("%61", 43),
	} {
		if ok, decoded := skips(bad); ok {
			t.Errorf("%s passes (decoded %s)", bad, decoded)
		}
	}
	// the proxy matches the path without the query: a query passes with the path,
	// which the app answers like the bare path (it reads no token from a query)
	for _, raw := range []string{"/share?x", "/share?theme=dark", "/api/share/meta?x"} {
		if ok, decoded := skips(raw); !ok || !slices.Contains(sharePaths, decoded) {
			t.Errorf("%s: skip %v, decoded %s", raw, ok, decoded)
		}
	}
	// 3. assets: one file name under /assets, no directory, no dot file, no traversal
	for _, bad := range []string{"", ".", "..", ".hidden", "../index.html", "a/b.js", "a%2Fb.js", "..%2F..%2Fetc%2Fpasswd", "a.js/", "a.js/../../api/pages", "a.js%00", "ä.js", "a b.js", "a.js;x"} {
		if ok, _ := skips("/assets/" + bad); ok {
			t.Errorf("/assets/%s passes", bad)
		}
	}
	for _, good := range []string{"index-D6scyW2l.js", "index-DFt-9oa8.css", "index-D6scyW2l.js.gz", "exportPage-3RU3N9z_.js", "_a.js", "-a.js", "a..js"} {
		if ok, _ := skips("/assets/" + good); !ok {
			t.Errorf("/assets/%s is guarded: the share page cannot load it", good)
		}
	}
	// 4. the proxy matches the decoded path: an encoded share path passes, and the app decodes it to the same exact path
	for _, raw := range []string{"/api/share/%6deta", "/api/share/dashboar%64", "/%73hare"} {
		if ok, decoded := skips(raw); !ok || !slices.Contains(sharePaths, decoded) {
			t.Errorf("%s: skip %v, decoded %s", raw, ok, decoded)
		}
	}
}
