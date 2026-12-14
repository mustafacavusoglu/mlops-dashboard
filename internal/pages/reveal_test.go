package pages

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testKey  = "Ornek0Anahtar1Ornek2Anahtar3Ornek4Anahtar5" // 43 characters, as the Template makes it
	otherKey = "Baska0Anahtar1Baska2Anahtar3Baska4Anahtar5"
)

// openSealed is a store with links on and SHARE_LINK_KEY set to key.
func openSealed(t *testing.T, dir, key string) *Store {
	t.Helper()
	s := Open(dir)
	s.ShareLinks = true
	s.UseShareKey(key)
	return s
}

func revealLink(s *Store, id, role string) (*http.Request, func() (int, string)) {
	r := write(http.MethodGet, "shares/"+id+"/link", role, "")
	r.Header.Del("Content-Type")
	return r, func() (int, string) {
		rec := serve(s, r)
		return rec.Code, rec.Body.String()
	}
}

// showable is the "showable" of each listed link, by id.
func showable(t *testing.T, s *Store) map[string]bool {
	t.Helper()
	var list []struct {
		ID       string `json:"id"`
		Showable bool   `json:"showable"`
	}
	rec := serve(s, write(http.MethodGet, "shares", "editor", ""))
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || strings.Contains(rec.Body.String(), "sealed") {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	out := map[string]bool{}
	for _, l := range list {
		out[l.ID] = l.Showable
	}
	return out
}

func TestSealOpensForItsOwnEntryOnly(t *testing.T) {
	s := &Store{}
	s.UseShareKey(testKey)
	tokA, keyA := newToken()
	tokB, keyB := newToken()
	a, b := Share{Sealed: s.seal(keyA, tokA)}, Share{Sealed: s.seal(keyB, tokB)}
	if got, ok := s.unseal(keyA, a); !ok || got != tokA || len(a.Sealed) != sealedLength || strings.Contains(a.Sealed, tokA) {
		t.Fatalf("round trip: %q %v (%d)", got, ok, len(a.Sealed))
	}
	if again := s.seal(keyA, tokA); again == a.Sealed {
		t.Error("the nonce is not random")
	}
	// a ciphertext moved to another entry does not open there
	if _, ok := s.unseal(keyA, b); ok {
		t.Error("B's ciphertext opened under A's hash")
	}
	if _, ok := s.unseal(keyB, a); ok {
		t.Error("A's ciphertext opened under B's hash")
	}
	// another key, no key, nothing sealed, a damaged ciphertext
	other := &Store{}
	other.UseShareKey(otherKey)
	flipped := []byte(a.Sealed)
	flipped[20] ^= 1
	for name, ok := range map[string]bool{
		"another key": func() bool { _, ok := other.unseal(keyA, a); return ok }(),
		"no key":      func() bool { _, ok := (&Store{}).unseal(keyA, a); return ok }(),
		"unsealed":    func() bool { _, ok := s.unseal(keyA, Share{}); return ok }(),
		"damaged":     func() bool { _, ok := s.unseal(keyA, Share{Sealed: string(flipped)}); return ok }(),
		"not base64":  func() bool { _, ok := s.unseal(keyA, Share{Sealed: "!!"}); return ok }(),
	} {
		if ok {
			t.Errorf("%s opened", name)
		}
	}
	if (&Store{}).seal(keyA, tokA) != "" {
		t.Error("sealed without a key")
	}
}

func TestALinkIsShownAgainWithTheKey(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	dir := t.TempDir()
	s := openSealed(t, dir, testKey)
	link := create(t, s, `{"targets":[{"kind":"page","id":"exec"}],"label":"Power BI"}`)
	file, _ := os.ReadFile(filepath.Join(dir, fileName))
	if strings.Contains(string(file), link.Token) || !strings.Contains(string(file), `"sealed":"`) {
		t.Fatalf("file = %s", file)
	}
	if got := showable(t, s); !got[link.ID] {
		t.Fatalf("showable = %v", got)
	}
	r, ask := revealLink(s, link.ID, "editor")
	rec := serve(s, r)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"url":"/share#`+link.Token+`"}`+"\n" ||
		rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("reveal = %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	if code, _ := ask(); code != http.StatusOK {
		t.Fatalf("second reveal = %d", code)
	}
	// it survives a restart
	if code, body := func() (int, string) {
		_, ask := revealLink(openSealed(t, dir, testKey), link.ID, "editor")
		return ask()
	}(); code != http.StatusOK || !strings.Contains(body, link.Token) {
		t.Fatalf("after reopening: %d %s", code, body)
	}
	got := buf.String()
	if strings.Count(got, `user "ayse" showed share link `+link.ID+" again") != 3 || strings.Contains(got, link.Token) || strings.Contains(got, testKey) {
		t.Fatalf("log = %s", got)
	}
	var answer map[string]any
	pagesReq := write(http.MethodGet, "", "editor", "")
	pagesReq.URL.Path = "/api/pages"
	if json.Unmarshal(serve(s, pagesReq).Body.Bytes(), &answer); answer["shareShowable"] != true {
		t.Errorf("/api/pages = %v", answer)
	}
}

func TestRevealIsForEditorsFromTheAppOnly(t *testing.T) {
	s := openSealed(t, t.TempDir(), testKey)
	link := create(t, s, `{"targets":[{"kind":"page","id":"exec"}]}`)
	cases := map[string]func(*http.Request){
		"manager":            func(r *http.Request) { r.Header.Set("Test-Role", "manager") },
		"viewer":             func(r *http.Request) { r.Header.Set("Test-Role", "viewer") },
		"no role":            func(r *http.Request) { r.Header.Set("Test-Role", "") },
		"cross-site":         func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"same-site":          func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"other origin":       func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"no csrf header":     func(r *http.Request) { r.Header.Del(csrfHeader) },
		"top-level navigate": func(r *http.Request) { r.Header.Del(csrfHeader); r.Header.Set("Sec-Fetch-Site", "none") },
	}
	for name, change := range cases {
		r, _ := revealLink(s, link.ID, "editor")
		change(r)
		if rec := serve(s, r); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), link.Token) || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		r := write(method, "shares/"+link.ID+"/link", "editor", "")
		if rec := serve(s, r); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
			t.Errorf("%s = %d", method, rec.Code)
		}
	}
	// unknown, malformed, the full hash, the token: one 404
	for _, id := range []string{"000000000000", "ABCDEF012345", hash(link.Token), link.Token, "", "../" + link.ID} {
		if _, ask := revealLink(s, id, "editor"); func() bool {
			code, body := ask()
			return code != http.StatusNotFound || strings.Contains(body, link.Token)
		}() {
			t.Errorf("id %q was not a 404", id)
		}
	}
	// links off: 404 like every share route
	s.ShareLinks = false
	if _, ask := revealLink(s, link.ID, "editor"); func() bool { code, _ := ask(); return code != http.StatusNotFound }() {
		t.Error("reveal with links off")
	}
}

// A rotated key makes old links non-showable; they keep working by hash.
// Without a key nothing is sealed and nothing is shown again.
func TestWithoutTheRightKeyALinkWorksButIsNotShown(t *testing.T) {
	dir := t.TempDir()
	sealed := create(t, openSealed(t, dir, testKey), `{"targets":[{"kind":"page","id":"exec"}]}`)

	rotated := openSealed(t, dir, otherKey)
	fresh := create(t, rotated, `{"targets":[{"kind":"page","id":"exec-usage"}]}`)
	if got := showable(t, rotated); got[sealed.ID] || !got[fresh.ID] {
		t.Fatalf("after rotation: %v", got)
	}
	if _, ask := revealLink(rotated, sealed.ID, "editor"); func() bool { code, _ := ask(); return code != http.StatusNotFound }() {
		t.Error("an old link was shown under a new key")
	}
	if rec := public(rotated, views, http.MethodGet, "meta", sealed.Token); rec.Code != http.StatusOK {
		t.Errorf("the old link stopped working: %d", rec.Code)
	}

	keyless := Open(dir)
	keyless.ShareLinks = true
	plain := create(t, keyless, `{"targets":[{"kind":"page","id":"exec-capacity"}]}`)
	if got := showable(t, keyless); got[sealed.ID] || got[fresh.ID] || got[plain.ID] {
		t.Fatalf("without a key: %v", got)
	}
	var answer map[string]any
	pagesReq := write(http.MethodGet, "", "editor", "")
	pagesReq.URL.Path = "/api/pages"
	if json.Unmarshal(serve(keyless, pagesReq).Body.Bytes(), &answer); answer["shareShowable"] != false {
		t.Errorf("/api/pages = %v", answer)
	}
	// the keyless link is kept unsealed; the sealed ones keep their seal
	data, _ := os.ReadFile(filepath.Join(dir, fileName))
	f, err := decode(data)
	if err != nil || f.Shares[hash(plain.Token)].Sealed != "" || f.Shares[hash(sealed.Token)].Sealed == "" {
		t.Fatalf("file = %s (%v)", data, err)
	}
	if rec := public(keyless, views, http.MethodGet, "meta", plain.Token); rec.Code != http.StatusOK {
		t.Errorf("an unsealed link does not work: %d", rec.Code)
	}
}

// A 0.0.48 file (no sealed field) is read under a key: its links work and
// are not showable; a bad sealed field refuses the file like any bad entry.
func TestLegacyLinksUnderAKey(t *testing.T) {
	dir := t.TempDir()
	token, key := newToken()
	old := `{"version":1,"pages":{},"shares":{"` + key + `":{"target":{"kind":"page","id":"exec-usage"},"createdBy":"ayse","createdAt":"2026-12-01T10:00:00Z"}}}`
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st := openSealed(t, dir, testKey)
	if got := showable(t, st); len(got) != 1 || got[key[:shareIDLength]] {
		t.Fatalf("legacy: %v", got)
	}
	if rec := public(st, views, http.MethodGet, "meta", token); rec.Code != http.StatusOK {
		t.Fatalf("legacy link: %d", rec.Code)
	}
	for _, sealed := range []string{"kisa", strings.Repeat("!", sealedLength)} {
		bad := strings.Replace(old, `"createdBy"`, `"sealed":"`+sealed+`","createdBy"`, 1)
		if _, err := decode([]byte(bad)); err == nil || strings.Contains(err.Error(), sealed) {
			t.Errorf("sealed %q: %v", sealed, err)
		}
	}
}
