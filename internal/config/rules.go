package config

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// repoNameLiteral is what may stand beside the placeholder in the repository name.
var repoNameLiteral = regexp.MustCompile(`^[A-Za-z0-9._-]*$`)

var (
	// branchName is a branch as it is written in the settings. It goes into a
	// request and a log line, so it holds nothing else: no space, no "..".
	branchName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._/-]{0,99}$`)
	screenName = regexp.MustCompile(`^[A-Za-z0-9._-][A-Za-z0-9 ._-]{0,39}$`)
	// a MIG profile as NVIDIA names it: 1g.20gb, 1c.3g.20gb, 1g.10gb+me (which
	// kube-state-metrics turns into 1g_10gb_me, read back as 1g.10gb.me)
	migProfile = regexp.MustCompile(`^([0-9]{1,2}c\.)?[0-9]{1,2}g\.[0-9]{1,4}gb([.+][a-z]{1,10})?$`)
	// embedOrigin is an https origin: lower-case DNS labels and an optional port, nothing else.
	embedOrigin = regexp.MustCompile(`^https://[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*(:[1-9][0-9]{0,4})?$`)
	// namespaceName is a Kubernetes namespace: a DNS label.
	namespaceName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// validEmbedOrigin: an https origin of ASCII DNS labels (an IDN as xn--) and,
// optionally, a port from 1 to 65535.
//
// A leading "*." (https://*.powerbi.com: every subdomain, as CSP frame-ancestors
// reads it) is allowed when at least two labels follow it, so a whole top-level
// domain (https://*.com) is never one, and those two are not a common public
// suffix (https://*.co.uk, https://*.github.io: every customer's site).
func validEmbedOrigin(origin string) bool {
	if rest, wild := strings.CutPrefix(origin, "https://*."); wild {
		host, _, _ := strings.Cut(rest, ":")
		return strings.Count(host, ".") >= 1 && !publicSuffix(host) && exactEmbedOrigin("https://"+rest)
	}
	return exactEmbedOrigin(origin)
}

// publicSuffix: a two-label host of the common public suffix forms, a country
// code under a generic second level (co.uk, com.tr) or a shared hosting domain.
// ponytail: not the Public Suffix List; the operator still names only domains
// the company controls or trusts. Use golang.org/x/net/publicsuffix if needed.
func publicSuffix(host string) bool {
	second, last, found := strings.Cut(host, ".")
	if !found || strings.Contains(last, ".") {
		return false
	}
	switch host {
	case "github.io", "gitlab.io", "azurewebsites.net", "cloudfront.net", "herokuapp.com", "appspot.com",
		"web.app", "firebaseapp.com", "netlify.app", "vercel.app", "pages.dev", "workers.dev":
		return true
	}
	switch second {
	case "co", "com", "org", "net", "gov", "edu", "ac", "gen", "biz", "ltd", "plc", "nic", "mil", "sch":
		return len(last) == 2
	}
	return false
}

// exactEmbedOrigin: an https origin without a wildcard.
func exactEmbedOrigin(origin string) bool {
	_, port, hasPort := strings.Cut(strings.TrimPrefix(origin, "https://"), ":")
	n, err := strconv.Atoi(port)
	return embedOrigin.MatchString(origin) && (!hasPort || err == nil && n <= 65535)
}

// ValidMIGProfile reports whether name can be a MIG profile name such as
// 1g.20gb: the rule for GPU_SHOWN_PROFILES, and for a profile name taken
// from a metric label before it is shown.
func ValidMIGProfile(name string) bool { return migProfile.MatchString(name) }

const (
	maxBranches = 10
	maxProfiles = 32
	// maxEmbedOrigins bounds EMBED_ALLOWED_ORIGINS
	maxEmbedOrigins = 10
	// minShareLinkKey is the shortest SHARE_LINK_KEY: about 190 bits in base64
	minShareLinkKey = 32
)

// valuesTemplateProblem says what is wrong with the template of the projects'
// repositories, or "". The Azure token is sent to these addresses, so they
// must be on the server of AZURE_REPO_URL; and a project chooses the
// repository name only, never the server, the organisation or one repository
// for all.
func valuesTemplateProblem(template, repoURL string) string {
	t, err := url.Parse(template)
	// no escape either: the placeholder is replaced in the address as it is written here
	if err != nil || t.Scheme != "https" || t.Host == "" || t.User != nil || strings.ContainsAny(template, `?#%\`) {
		return "must be an https Azure Repos repository URL without a user name, a query, a fragment, a % escape or a backslash"
	}
	if repo, err := url.Parse(repoURL); err != nil || !strings.EqualFold(t.Host, repo.Host) {
		return "must be on the same server as AZURE_REPO_URL"
	}
	before, name, found := strings.Cut(t.Path, "/_git/")
	literal := strings.NewReplacer("{project}", "", "{namespace}", "").Replace(name)
	switch {
	case !found || strings.ContainsAny(before, "{}"):
		return "must contain /_git/, with {project} or {namespace} only after it"
	case literal == name:
		return "must contain {project} or {namespace}"
	case !repoNameLiteral.MatchString(literal):
		return "must end in one repository name: {project} or {namespace}, with only letters, digits, '.', '_' and '-' beside it"
	}
	return ""
}
