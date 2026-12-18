package pages

// Release-gate attacks on the header-token design of 0.0.48: the token is
// read from exactly one X-Share-Token header, under any spelling of the
// header name, and from nowhere else; every answer of the share routes is
// uncacheable, varies on the header, and never echoes the token or its hash.

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"monitor/internal/webui"
)

func TestHeaderNameSpellingsAndCarriersOfTheToken(t *testing.T) {
	s, _ := openShares(t)
	tok := create(t, s, `{"target":{"kind":"page","id":"exec"}}`).Token
	handler := s.Public(shared, only(views))
	ask := func(mutate func(r *http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/share/meta", nil)
		mutate(r)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	unknown := ask(func(r *http.Request) { r.Header.Set(webui.ShareHeader, strings.Repeat("z", 43)) })
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("control: %d", unknown.Code)
	}
	// the header name is case-insensitive on the wire (HTTP/2 sends it lower-case)
	for _, name := range []string{"x-share-token", "X-SHARE-TOKEN", "X-Share-Token"} {
		if rec := ask(func(r *http.Request) { r.Header[http.CanonicalHeaderKey(name)] = []string{tok} }); rec.Code != http.StatusOK {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// a non-canonical map key (as a Go client can set) is not the header
	if rec := ask(func(r *http.Request) { r.Header["x-share-token"] = []string{tok} }); rec.Code != http.StatusNotFound {
		t.Errorf("raw map key: %d, want the unknown-token 404", rec.Code)
	}
	// only one header: two of them, even both right, is none
	twice := ask(func(r *http.Request) { r.Header[webui.ShareHeader] = []string{tok, tok} })
	if twice.Code != http.StatusNotFound || twice.Body.String() != unknown.Body.String() {
		t.Errorf("two headers: %d %s", twice.Code, twice.Body)
	}
	// nowhere else: query, cookie, bearer, basic, a look-alike header name
	for name, mutate := range map[string]func(*http.Request){
		"query":           func(r *http.Request) { r.URL.RawQuery = "token=" + tok },
		"cookie":          func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "X-Share-Token", Value: tok}) },
		"bearer":          func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) },
		"share-token":     func(r *http.Request) { r.Header.Set("Share-Token", tok) },
		"x-share-token-x": func(r *http.Request) { r.Header.Set("X-Share-Token-X", tok) },
		"x_share_token":   func(r *http.Request) { r.Header.Set("X_Share_Token", tok) },
		"fragment":        func(r *http.Request) { r.URL.Fragment = tok },
		"60 KiB value":    func(r *http.Request) { r.Header.Set(webui.ShareHeader, strings.Repeat(tok, 1400)) },
		"empty value":     func(r *http.Request) { r.Header.Set(webui.ShareHeader, "") },
	} {
		rec := ask(mutate)
		if rec.Code != http.StatusNotFound || rec.Body.String() != unknown.Body.String() {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// HEAD and OPTIONS (a CORS preflight) and POST are refused, with Allow: GET only
	for _, method := range []string{http.MethodHead, http.MethodOptions, http.MethodPost} {
		rec := ask(func(r *http.Request) { r.Method = method; r.Header.Set(webui.ShareHeader, tok) })
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodGet || strings.Contains(rec.Body.String(), tok) {
			t.Errorf("%s: %d %v %s", method, rec.Code, rec.Header(), rec.Body)
		}
	}
}

// Every answer of the share routes, working or not, is private to the
// token: no-store, Vary: X-Share-Token, and the token and its hash appear
// in no header and no body (a cache or an embedding page could keep them).
func TestEveryShareAnswerIsPrivateAndNeverEchoesTheToken(t *testing.T) {
	s, _ := openShares(t)
	made := create(t, s, `{"target":{"kind":"page","id":"exec"},"label":"Power BI"}`)
	for _, token := range []string{made.Token, strings.Repeat("q", 43), "", "bad"} {
		for _, part := range []string{"meta", "dashboard", "insight", "report", "", "x", "meta/"} {
			rec := public(s, views, http.MethodGet, part, token)
			h := rec.Header()
			if h.Get("Cache-Control") != "no-store" || !slices.Contains(h.Values("Vary"), webui.ShareHeader) {
				t.Errorf("%q %q: %v", part, token, h)
			}
			if token != "" {
				for name, values := range h {
					if strings.Contains(strings.Join(values, " "), token) || strings.Contains(strings.Join(values, " "), hash(token)) {
						t.Errorf("%q: header %s carries the token", part, name)
					}
				}
			}
			if body := rec.Body.String(); strings.Contains(body, made.Token) || strings.Contains(body, hash(made.Token)) || strings.Contains(body, made.ID) || strings.Contains(body, "Power BI") || strings.Contains(body, "ayse") {
				t.Errorf("%q %q: body tells about the link: %s", part, token, body)
			}
		}
	}
}
