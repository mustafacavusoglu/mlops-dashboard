package config

import (
	"strings"
	"testing"
)

// EMBED_ALLOWED_ORIGINS goes into a Content-Security-Policy header word for
// word, so anything but an exact lower-case https origin is refused: no
// scheme games, no userinfo, no path, no wildcard, no lookalike host, no
// separators that would add a source or a directive.
func TestEmbedOriginsRefuseEverythingButAnHTTPSOriginOrASubdomainWildcard(t *testing.T) {
	for _, bad := range []string{
		"http://app.powerbi.com", "HTTPS://app.powerbi.com", "https:/app.powerbi.com", "https:///app.powerbi.com", "//app.powerbi.com", "app.powerbi.com",
		"https://*", "*", "https://*.com", "https://*.*.powerbi.com", "https://app.*.powerbi.com", "http://*.powerbi.com", "https://*powerbi.com", "https://*.powerbi.com.", "https://*..powerbi.com", "https://*.powerbi.com/x", "https:", "https://", "https://.", "https://app.powerbi.com.", "https://.app.powerbi.com", "https://app..powerbi.com",
		"https://-app.powerbi.com", "https://app-.powerbi.com", "https://app_1.powerbi.com", "https://" + strings.Repeat("a", 64) + ".com",
		"https://user@app.powerbi.com", "https://user:pw@app.powerbi.com", "https://app.powerbi.com@evil.example", "https://app.powerbi.com:443@evil.example",
		"https://app.powerbi.com/", "https://app.powerbi.com/x", "https://app.powerbi.com?x", "https://app.powerbi.com#x", "https://app.powerbi.com\\",
		"https://app.powerbi.com:", "https://app.powerbi.com:0", "https://app.powerbi.com:08", "https://app.powerbi.com:443:1", "https://app.powerbi.com:x",
		"https://[::1]", "https://[::1]:443", "https://аpp.powerbi.com", "https://app.powerbi.com​", "https://app.powerbi.com。", "https://ａpp.powerbi.com",
		"https://app.powerbi.com https://evil.example", "https://app.powerbi.com\thttps://evil.example", "https://app.powerbi.com\nhttps://evil.example",
		"https://app.powerbi.com;script-src *", "https://app.powerbi.com; script-src 'unsafe-inline'", "https://app.powerbi.com 'unsafe-inline'", "'self'", "'none'", "*",
		"https://app.powerbi.com%20https://evil.example", "https://app.powerbi.com%3bscript-src%20*", "data:", "blob:", "javascript:alert(1)",
		"https://app.powerbi.com, https://evil.example, " + strings.Repeat("https://a.example,", 9), // 11 after the split
	} {
		setEnv(t, map[string]string{"SHARE_LINKS": "on", "EMBED_ALLOWED_ORIGINS": bad})
		if _, err := Load(); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	// exact origins pass, trimmed, in the order given, ten at most
	ten := make([]string, 10)
	for i := range ten {
		ten[i] = "https://a" + strings.Repeat("b", i) + ".example"
	}
	setEnv(t, map[string]string{"SHARE_LINKS": "on", "EMBED_ALLOWED_ORIGINS": " " + strings.Join(ten, " ,") + " ,,"})
	cfg, err := Load()
	if err != nil || strings.Join(cfg.EmbedAllowedOrigins, " ") != strings.Join(ten, " ") {
		t.Errorf("ten origins: %v %v", cfg.EmbedAllowedOrigins, err)
	}
	// the origins mean nothing without SHARE_LINKS=on, but they are still checked
	setEnv(t, map[string]string{"SHARE_LINKS": "off", "EMBED_ALLOWED_ORIGINS": "https://app.powerbi.com/"})
	if _, err := Load(); err == nil {
		t.Errorf("a bad origin was accepted with links off")
	}
	for _, bad := range []string{"ON", "On", "true", "1", "yes", "on ", "on,off", "on\n"} {
		setEnv(t, map[string]string{"SHARE_LINKS": bad, "EMBED_ALLOWED_ORIGINS": ""})
		cfg, err := Load()
		if (bad == "on " || bad == "on\n") != (err == nil) {
			t.Errorf("SHARE_LINKS=%q: %v (trimmed values pass, nothing else)", bad, err)
		}
		if err == nil && !cfg.ShareLinks {
			t.Errorf("SHARE_LINKS=%q: off", bad)
		}
	}
}

// A subdomain wildcard as CSP frame-ancestors reads it: allowed with at least two labels after it.
func TestEmbedOriginsTakeASubdomainWildcard(t *testing.T) {
	setEnv(t, map[string]string{"SHARE_LINKS": "on", "EMBED_ALLOWED_ORIGINS": "https://*.powerbi.com, https://*.analysis.windows.net:443"})
	cfg, err := Load()
	if err != nil || strings.Join(cfg.EmbedAllowedOrigins, " ") != "https://*.powerbi.com https://*.analysis.windows.net:443" {
		t.Fatalf("%q, %v", cfg.EmbedAllowedOrigins, err)
	}
}
