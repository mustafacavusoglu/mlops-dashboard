package config

import (
	"strings"
	"testing"
)

// The subdomain wildcard of EMBED_ALLOWED_ORIGINS (0.0.49) goes into the CSP
// frame-ancestors directive as one source token: only "*." as the first
// label, two or more labels after it, nothing that could end the token or the
// directive, and a port that is one real port.
func TestEmbedWildcardCannotInjectCSPTokens(t *testing.T) {
	for _, bad := range []string{
		"https://*.com", "https://*.xn--p1ai", "https://*.localhost", "https://*.", "https://*", "https://*.a", "https://*..a.com",
		"https://*.a.com;", "https://*.a.com; script-src *", "https://*.a.com 'self'", "https://*.a.com https://b.com", "https://*.a.com\thttps://b.com",
		"https://*.a.com%20'self'", "https://*.a.com*", "https://*.a.*.com", "https://*.*", "https://**.a.com", "https://*a.com",
		"https://*.A.com", "https://*.ä.com", "https://*.a.com.", "https://*.a_b.com", "https://*.-a.com", "https://*.a-.com",
		"https://*.a.com:", "https://*.a.com:0", "https://*.a.com:65536", "https://*.a.com:443:443", "https://*.a.com:443/", "https://*.a.com:*",
		"https://*.a.com:443;", "https://*.a.com/", "https://*.a.com?x", "https://*.a.com#x", "https://*.a.com\\", "https://user@*.a.com", "https://*.a.com@evil.example",
		"http://*.a.com", "HTTPS://*.a.com", "wss://*.a.com", "*.a.com", "//*.a.com", "https://*." + strings.Repeat("a", 64) + ".com",
	} {
		if validEmbedOrigin(bad) {
			t.Errorf("%q was accepted", bad)
		}
		setEnv(t, map[string]string{"SHARE_LINKS": "on", "EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com," + bad})
		if _, err := Load(); err == nil {
			t.Errorf("Load took %q", bad)
		}
	}
	for _, good := range []string{"https://*.powerbi.com", "https://*.a.b.c.example", "https://*.a.com:65535", "https://*.xn--80asehdb.xn--p1ai"} {
		if !validEmbedOrigin(good) {
			t.Errorf("%q was refused", good)
		}
	}
	// the list splits on commas only, so what Load keeps is each value as given
	setEnv(t, map[string]string{"SHARE_LINKS": "on", "EMBED_ALLOWED_ORIGINS": " https://*.powerbi.com ,https://bi.example:8443, "})
	cfg, err := Load()
	if err != nil || strings.Join(cfg.EmbedAllowedOrigins, "|") != "https://*.powerbi.com|https://bi.example:8443" {
		t.Fatalf("%q, %v", cfg.EmbedAllowedOrigins, err)
	}
	// a two-label public suffix of the common forms is every customer's site, not
	// one company's: refused (this was a known gap of the 0.0.49 review, now closed)
	for _, suffix := range []string{"https://*.co.uk", "https://*.com.tr", "https://*.org.uk:443", "https://*.ac.jp", "https://*.github.io",
		"https://*.azurewebsites.net", "https://*.cloudfront.net", "https://*.herokuapp.com", "https://*.appspot.com", "https://*.web.app",
		"https://*.firebaseapp.com", "https://*.netlify.app", "https://*.vercel.app", "https://*.pages.dev", "https://*.workers.dev", "https://*.gitlab.io"} {
		if validEmbedOrigin(suffix) {
			t.Errorf("%q was accepted", suffix)
		}
	}
	// one level under such a suffix is one site, and an exact origin is never a wildcard
	for _, good := range []string{"https://*.example.co.uk", "https://*.firma.com.tr", "https://*.team.github.io", "https://*.co.com", "https://*.com.example",
		"https://*.powerbi.com", "https://co.uk", "https://github.io"} {
		if !validEmbedOrigin(good) {
			t.Errorf("%q was refused", good)
		}
	}
}
