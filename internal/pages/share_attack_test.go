package pages

// Adversarial tests for share links (0.0.48), written for the security
// review before the company's SDLC testing. Each test encodes an attack and
// must keep passing.

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Every variant of a working token - truncated, extended, case-flipped,
// re-encoded, the stored hash, the short id, padded with spaces or a scheme -
// gets a 404 that is byte for byte the one an unknown token gets: same
// status, same headers, same body. So does every variant, the real token
// included, put in the path instead of the X-Share-Token header.
func TestTokenVariantsGetTheSame404AsAnUnknownToken(t *testing.T) {
	s, _ := openShares(t)
	tok := create(t, s, `{"target":{"kind":"page","id":"exec"}}`).Token
	raw, _ := base64.RawURLEncoding.DecodeString(tok)
	flip := func(i int) string {
		b := []byte(tok)
		switch {
		case b[i] >= 'a' && b[i] <= 'z':
			b[i] -= 'a' - 'A'
		case b[i] >= 'A' && b[i] <= 'Z':
			b[i] += 'a' - 'A'
		default:
			b[i] = 'A'
		}
		return string(b)
	}
	// base64url malleability: the last character carries 2 data bits and 4
	// spare bits; another last character can decode to the same 32 bytes
	same := ""
	for _, c := range "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_" {
		cand := tok[:42] + string(c)
		if cand == tok {
			continue
		}
		if b, err := base64.RawURLEncoding.DecodeString(cand); err == nil && bytes.Equal(b, raw) {
			same = cand
			break
		}
	}
	if same == "" {
		t.Fatal("no malleable sibling found; base64url should always have one")
	}
	expiredTok, expiredKey := newToken()
	past := time.Now().Add(-time.Second)
	s.snapshot().Shares[expiredKey] = Share{Targets: []Target{{Kind: "page", ID: "exec"}}, CreatedBy: "ayse", CreatedAt: past, ExpiresAt: &past}
	unknown, _ := newToken()

	variants := map[string]string{
		"case flip first":        flip(0),
		"case flip middle":       flip(21),
		"case flip last":         flip(42),
		"all upper":              strings.ToUpper(tok),
		"all lower":              strings.ToLower(tok),
		"same bytes, other last": same,
		"truncated by one":       tok[:42],
		"extended by one":        tok + "A",
		"padded":                 tok + "=",
		"double padded":          tok + "==",
		"std base64":             strings.NewReplacer("-", "+", "_", "/").Replace(tok) + "=",
		"hex of the bytes":       hex.EncodeToString(raw),
		"the sha-256":            hash(tok),
		"the short id":           hash(tok)[:12],
		"trailing dot":           tok + ".",
		"trailing slash":         tok + "/",
		"percent space":          tok[:42] + "%20",
		"cyrillic lookalike":     strings.Replace(tok, tok[5:6], "а", 1),
		"dot segment":            "../share/" + tok,
		"double slash":           "/" + tok,
		"query is no token":      "?token=" + tok,
		"leading space":          " " + tok,
		"trailing space":         tok + " ",
		"trailing tab":           tok + "\t",
		"bearer":                 "Bearer " + tok,
		"two, comma-joined":      tok + "," + tok,
		"two, space-joined":      tok + ", " + tok,
		"quoted":                 `"` + tok + `"`,
		"nul":                    tok[:42] + "\x00",
		"expired":                expiredTok,
		"unknown":                unknown,
	}
	// the control: a token that was never issued
	want := public(s, views, http.MethodGet, "meta", unknown)
	if want.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", want.Code)
	}
	if ok := public(s, views, http.MethodGet, "meta", tok); ok.Code != http.StatusOK {
		t.Fatalf("the real token: %d %s", ok.Code, ok.Body)
	}
	if strings.ToUpper(tok) == tok || strings.ToLower(tok) == tok {
		t.Skip("token without mixed case; rerun") // ~1 in 2^43, keeps the test honest
	}
	same404 := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != want.Code || rec.Body.String() != want.Body.String() || !reflect.DeepEqual(rec.Header(), want.Header()) {
			t.Errorf("%s: %d %v %s", name, rec.Code, rec.Header(), rec.Body)
		}
	}
	variants["the real token"] = tok
	for name, v := range variants {
		for _, part := range []string{"meta", "dashboard", "insight", "report"} {
			if name != "the real token" {
				same404(name+" in the header, "+part, public(s, views, http.MethodGet, part, v))
			}
			if strings.ContainsAny(v, " \t\x00\"") {
				continue // no request line can hold it in a path
			}
			// the old /api/share/<token>[/part] form, and the token after the part
			same404(name+" in the path, "+part, public(s, views, http.MethodGet, v+"/"+part, ""))
			same404(name+" after the part, "+part, public(s, views, http.MethodGet, part+"/"+v, ""))
		}
		if !strings.ContainsAny(v, " \t\x00\"") {
			same404(name+" as the path", public(s, views, http.MethodGet, v, ""))
		}
	}
}

// Expiry is checked against a clock the test controls: a link lives until
// the instant it expires, not through it; a link without expiry never ends;
// an offset is kept as UTC.
func TestExpiryBoundaryWithAControlledClock(t *testing.T) {
	s, _ := openShares(t)
	exp := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	dated := create(t, s, `{"target":{"kind":"page","id":"exec"},"expiresAt":"2027-01-01T03:00:00+03:00"}`)
	forever := create(t, s, `{"target":{"kind":"page","id":"exec-usage"}}`)
	if list := serve(s, write(http.MethodGet, "shares", "editor", "")).Body.String(); !strings.Contains(list, `"expiresAt":"2027-01-01T00:00:00Z"`) {
		t.Fatalf("the offset was not turned into UTC: %s", list)
	}
	for now, alive := range map[time.Time]bool{
		exp.Add(-365 * 24 * time.Hour): true,
		exp.Add(-time.Second):          true,
		exp.Add(-time.Nanosecond):      true,
		exp:                            false,
		exp.Add(time.Nanosecond):       false,
		exp.Add(24 * time.Hour):        false,
	} {
		if _, _, _, found := s.lookup(dated.Token, now, shared()); found != alive {
			t.Errorf("at %s: alive %v, want %v", now.Format(time.RFC3339Nano), found, alive)
		}
		if _, _, _, found := s.lookup(forever.Token, now.AddDate(100, 0, 0), shared()); !found {
			t.Errorf("a link without expiry ended at %s", now.AddDate(100, 0, 0))
		}
	}
	// the 7/30/90-day choices, as the UI sends them, are kept to the second
	now := time.Now().UTC()
	for _, days := range []int{7, 30, 90} {
		at := now.Add(time.Duration(days) * 24 * time.Hour).Truncate(time.Second)
		link := create(t, s, `{"target":{"kind":"page","id":"exec"},"expiresAt":"`+at.Format(time.RFC3339)+`"}`)
		if _, _, _, found := s.lookup(link.Token, at.Add(-time.Second), shared()); !found {
			t.Errorf("%d days: dead a second early", days)
		}
		if _, _, _, found := s.lookup(link.Token, at, shared()); found {
			t.Errorf("%d days: alive at expiry", days)
		}
	}
	// expiresAt equal to "now" (to the second) or earlier is refused; the far edge is two years
	if rec := serve(s, write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"},"expiresAt":"`+now.Truncate(time.Second).Format(time.RFC3339)+`"}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("expiry now = %d", rec.Code)
	}
	if rec := serve(s, write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"},"expiresAt":"`+now.AddDate(2, 0, 0).Add(time.Minute).Format(time.RFC3339)+`"}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("two years and a minute = %d", rec.Code)
	}
	if rec := serve(s, write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"},"expiresAt":"`+now.AddDate(2, 0, 0).Add(-time.Minute).Format(time.RFC3339)+`"}`)); rec.Code != http.StatusCreated {
		t.Errorf("two years less a minute = %d %s", rec.Code, rec.Body)
	}
}

// The token is in the create answer and nowhere else: not in the file, not
// in any log line (audit, errors), not in the list, not in a public answer,
// not in an error body that echoes the request.
func TestTokenAppearsNowhereButTheCreateAnswer(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	s, dir := openShares(t)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")))
	link := create(t, s, `{"target":{"kind":"screen","id":"ekran"}}`)
	tok := link.Token
	bodies := map[string]string{}
	add := func(name string, rec *httptest.ResponseRecorder) {
		bodies[name] = rec.Body.String() + " " + rec.Header().Get("Location")
	}
	add("list", serve(s, write(http.MethodGet, "shares", "editor", "")))
	pagesReq := httptest.NewRequest(http.MethodGet, "/api/pages", nil)
	pagesReq.Header.Set("Test-Role", "editor")
	add("pages", serve(s, pagesReq))
	for _, part := range []string{"meta", "dashboard", "insight", "report", "pages", "", "meta/", "dashboard/x"} {
		add("public "+part, public(s, views, http.MethodGet, part, tok))
		add("public in the path "+part, public(s, views, http.MethodGet, tok+"/"+part, ""))
	}
	add("public post", public(s, views, http.MethodPost, "meta", tok))
	add("public off", public(&Store{data: s.snapshot()}, views, http.MethodGet, "meta", tok))
	// request bodies and ids that carry the token must not be echoed
	add("unknown field", serve(s, write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"},"token":"`+tok+`"}`)))
	add("bad kind", serve(s, write(http.MethodPost, "shares", "editor", `{"target":{"kind":"`+tok+`","id":"exec"}}`)))
	add("bad id", serve(s, write(http.MethodPost, "shares", "editor", `{"target":{"kind":"screen","id":"`+tok+`"}}`)))
	add("not json", serve(s, write(http.MethodPost, "shares", "editor", tok)))
	add("delete by token", serve(s, write(http.MethodDelete, "shares/"+tok, "editor", "")))
	add("delete by hash", serve(s, write(http.MethodDelete, "shares/"+hash(tok), "editor", "")))
	add("get by token", serve(s, write(http.MethodGet, "shares/"+tok, "editor", "")))
	add("viewer list", serve(s, write(http.MethodGet, "shares", "viewer", "")))
	// a user name that is the token (a forged header) is not logged either
	forged := write(http.MethodPost, "shares", "editor", `{"target":{"kind":"page","id":"exec"}}`)
	forged.Header.Set("X-Forwarded-User", tok+"\x07") // refused as a name, kept as ""
	add("forged user", serve(s, forged))
	add("unpublish", serve(s, write(http.MethodDelete, "screens/ekran", "editor", "")))
	add("revoke", serve(s, write(http.MethodDelete, "shares/"+link.ID, "editor", "")))
	for name, body := range bodies {
		if strings.Contains(body, tok) {
			t.Errorf("%s answers with the token: %s", name, body)
		}
	}
	if file, _ := os.ReadFile(filepath.Join(dir, fileName)); strings.Contains(string(file), tok) {
		t.Errorf("the file holds the token")
	}
	if got := buf.String(); strings.Contains(got, tok) {
		t.Errorf("a log line holds the token:\n%s", got)
	}
}

// A published screen that is limited to some OpenShift groups (and to no
// role) is not sent to a viewer outside those groups by /api/pages, yet a
// link to it opens for whoever holds the link. User decision 2 (any manager
// dashboard can be shared) makes that intended; this test keeps it visible.
func TestALinkToAGroupLimitedScreenOpensForWhoeverHoldsIt(t *testing.T) {
	s, _ := openShares(t)
	if rec := serve(s, write(http.MethodPut, "screens/gizli", "editor", screen("gizli", "manager", "", `"gizli-grup"`, "gpu-by-team"))); rec.Code != http.StatusNoContent {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	if ids, _ := seen(t, s, "viewer", ""); len(ids) != 0 {
		t.Fatalf("a viewer outside the group sees %v", ids)
	}
	link := create(t, s, `{"target":{"kind":"screen","id":"gizli"}}`)
	rec := public(s, views, http.MethodGet, "meta", link.Token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title":"Ekran gizli"`) {
		t.Fatalf("group-limited screen by link: %d %s", rec.Code, rec.Body)
	}
	// the groups themselves are not told
	if strings.Contains(rec.Body.String(), "gizli-grup") || strings.Contains(rec.Body.String(), `"groups"`) {
		t.Errorf("the link tells the groups: %s", rec.Body)
	}
	// a built-in page editors hid from managers and viewers (roles []) is shown by its link too
	serve(s, write(http.MethodPut, "exec-teams", "editor", `{"roles":[]}`))
	page := create(t, s, `{"target":{"kind":"page","id":"exec-teams"}}`)
	if rec := public(s, views, http.MethodGet, "meta", page.Token); rec.Code != http.StatusOK {
		t.Errorf("hidden page by link: %d", rec.Code)
	}
}

// Changing a shared screen changes what the link shows at once: made an MLOps
// screen it answers 404, made a manager screen again it answers; unpublished
// the link is gone for good (TestALinkThatShowsNothingIsOneAndTheSame404).
func TestALinkFollowsItsScreen(t *testing.T) {
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")))
	link := create(t, s, `{"target":{"kind":"screen","id":"ekran"}}`)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "mlops", "", "", "gpu-by-team")))
	if rec := public(s, views, http.MethodGet, "meta", link.Token); rec.Code != http.StatusNotFound {
		t.Errorf("mlops screen by link: %d", rec.Code)
	}
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", "", "", "gizli-metrik")))
	rec := public(s, views, http.MethodGet, "insight", link.Token)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"metrics":{"gizli-metrik":true},"view":"insight-viewer"}` {
		t.Errorf("manager screen again: %d %s", rec.Code, rec.Body)
	}
	// a link is not made for a screen that was never published, nor for a shared-file screen id
	for _, body := range []string{`{"target":{"kind":"screen","id":"rag-ekibi"}}`, `{"target":{"kind":"screen","id":"EKRAN"}}`, `{"target":{"kind":"screen","id":"ekran "}}`} {
		if rec := serve(s, write(http.MethodPost, "shares", "editor", body)); rec.Code == http.StatusCreated {
			t.Errorf("%s was shared", body)
		}
	}
}

// A restart reads the file: valid links answer, expired ones are dropped as
// it opens (and from the file at the next write); a file at the limit still loads.
func TestRestartKeepsValidLinksAndExpiredOnesStayDead(t *testing.T) {
	s, dir := openShares(t)
	live := create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	f := s.snapshot()
	past := time.Now().Add(-time.Hour)
	var expired []string
	for len(f.Shares) < maxShares {
		tok, key := newToken()
		f.Shares[key] = Share{Targets: []Target{{Kind: "page", ID: "exec"}}, CreatedBy: "ayse", CreatedAt: past, ExpiresAt: &past}
		expired = append(expired, tok)
	}
	data, _ := json.Marshal(f)
	if err := os.WriteFile(filepath.Join(dir, fileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	s = Open(dir)
	s.ShareLinks = true
	if !s.editable || len(s.snapshot().Shares) != 1 {
		t.Fatalf("after restart: editable %v, %d links", s.editable, len(s.snapshot().Shares))
	}
	if rec := public(s, views, http.MethodGet, "meta", live.Token); rec.Code != http.StatusOK {
		t.Errorf("live link after restart: %d", rec.Code)
	}
	for _, tok := range expired[:3] {
		if rec := public(s, views, http.MethodGet, "meta", tok); rec.Code != http.StatusNotFound {
			t.Errorf("expired link after restart: %d", rec.Code)
		}
	}
	// the file was at the limit, but all expired: a new link has room
	create(t, s, `{"target":{"kind":"page","id":"exec"}}`)
	if n := len(s.snapshot().Shares); n != 2 {
		t.Errorf("%d links after the expired ones were dropped, want 2", n)
	}
	// a file over the limit, or with a link whose target is not a manager page id, is set aside
	for name, shares := range map[string]string{
		"reserved page": `{"` + hash("x") + `":{"target":{"kind":"page","id":"litellm-keys"},"createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`,
		"screen id bad": `{"` + hash("x") + `":{"target":{"kind":"screen","id":"../../etc"},"createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`,
		"upper hash":    `{"` + strings.ToUpper(hash("x")) + `":{"target":{"kind":"page","id":"exec"},"createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`,
		"control label": `{"` + hash("x") + `":{"target":{"kind":"page","id":"exec"},"label":"a\u0000b","createdBy":"a","createdAt":"2026-12-01T10:00:00Z"}}`,
		"long user":     `{"` + hash("x") + `":{"target":{"kind":"page","id":"exec"},"createdBy":"` + strings.Repeat("u", 121) + `","createdAt":"2026-12-01T10:00:00Z"}}`,
	} {
		if _, err := decode([]byte(`{"version":1,"pages":{},"shares":` + shares + `}`)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Writes need every guard at once; a GET of the list needs the editor role
// and nothing else (its answer holds no token, and no other site can read
// it: no CORS headers are ever sent).
func TestCreateAndDeleteNeedEveryGuardAtOnce(t *testing.T) {
	s, _ := openShares(t)
	body := `{"target":{"kind":"page","id":"exec"}}`
	link := create(t, s, body)
	cases := map[string]func(*http.Request){
		"editor via header only, cross-site": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"no Sec-Fetch-Site, other origin":    func(r *http.Request) { r.Header.Del("Sec-Fetch-Site"); r.Header.Set("Origin", "https://evil.example") },
		"origin with port":                   func(r *http.Request) { r.Header.Set("Origin", "https://izleme.example:8443") },
		"origin subdomain":                   func(r *http.Request) { r.Header.Set("Origin", "https://izleme.example.evil.example") },
		"host differs from origin":           func(r *http.Request) { r.Host = "izleme.example.evil" },
		"csrf header empty":                  func(r *http.Request) { r.Header.Set(csrfHeader, "") },
		"csrf header 1 twice":                func(r *http.Request) { r.Header.Set(csrfHeader, "1, 1") },
		"json with charset and params ok but role manager": func(r *http.Request) {
			r.Header.Set("Content-Type", "application/json; charset=utf-8")
			r.Header.Set("Test-Role", "manager")
		},
	}
	for name, change := range cases {
		for _, r := range []*http.Request{write(http.MethodPost, "shares", "editor", body), write(http.MethodDelete, "shares/"+link.ID, "editor", "")} {
			change(r)
			if rec := serve(s, r); rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s = %d %s", name, r.Method, rec.Code, rec.Body)
			}
		}
	}
	// method override tricks do not turn a GET into a write
	for _, h := range []string{"X-HTTP-Method-Override", "X-Method-Override", "_method"} {
		r := write(http.MethodGet, "shares/"+link.ID, "editor", "")
		r.Header.Set(h, "DELETE")
		if rec := serve(s, r); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", h, rec.Code)
		}
	}
	if rec := public(s, views, http.MethodGet, "meta", link.Token); rec.Code != http.StatusOK {
		t.Errorf("the link was revoked by a refused request: %d", rec.Code)
	}
	// a multipart or urlencoded body (what a cross-site form can send) is refused before it is read
	for _, ct := range []string{"multipart/form-data; boundary=x", "application/x-www-form-urlencoded", "text/plain", "application/json+evil", ""} {
		r := write(http.MethodPost, "shares", "editor", body)
		r.Header.Set("Content-Type", ct)
		if rec := serve(s, r); rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("content-type %q = %d", ct, rec.Code)
		}
	}
}
