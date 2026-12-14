package pages

// Adversarial tests for showing a share link again (0.0.49), written for the
// security review. Each test encodes an attack and must keep passing.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// A sealed value that opens under the key but is not this entry's own token
// is not shown (decrypt, then verify the hash): another link's token sealed
// under this hash, 43 bytes that are no token, nothing, the hash itself. Nor
// is a ciphertext cut short, cut to its parts or extended by a byte.
func TestASealedValueThatOpensButIsNotTheTokenIsNotShown(t *testing.T) {
	s := &Store{}
	s.UseShareKey(testKey)
	tokA, keyA := newToken()
	tokB, _ := newToken()
	for name, sealed := range map[string]string{
		"another token under this hash": s.seal(keyA, tokB),
		"not a token":                   s.seal(keyA, strings.Repeat("x", 43)),
		"nothing":                       s.seal(keyA, ""),
		"the hash itself":               s.seal(keyA, keyA),
	} {
		if got, ok := s.unseal(keyA, Share{Sealed: sealed}); ok || got != "" {
			t.Errorf("%s opened: %q", name, got)
		}
	}
	good := s.seal(keyA, tokA)
	raw, err := base64.StdEncoding.DecodeString(good)
	if err != nil || len(raw) != 12+43+16 {
		t.Fatalf("sealed = %d bytes, %v", len(raw), err)
	}
	for name, bad := range map[string][]byte{
		"empty":      nil,
		"nonce only": raw[:12],
		"no tag":     raw[:len(raw)-16],
		"no nonce":   raw[12:],
		"tag only":   raw[len(raw)-16:],
		"extended":   append(slices.Clone(raw), 0),
		"zero nonce": append(make([]byte, 12), raw[12:]...),
	} {
		if _, ok := s.unseal(keyA, Share{Sealed: base64.StdEncoding.EncodeToString(bad)}); ok {
			t.Errorf("%s opened", name)
		}
	}
	// the hash is bound as it is written: an upper-case spelling of the same hash does not open
	if _, ok := s.unseal(strings.ToUpper(keyA), Share{Sealed: good}); ok {
		t.Error("the upper-case hash opened")
	}
}

// Every link that cannot be shown again gets a 404 that is byte for byte the
// one an unknown id gets (status, headers, body), and writes no audit line:
// expired, made without the key, sealed under another key, tampered in
// memory, and ids of other shapes. No answer, log line or file ever holds a
// token in clear, the key or the key AES uses.
func TestRevealAnswersOneAndTheSame404(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	dir := t.TempDir()
	keyless := Open(dir)
	keyless.ShareLinks = true
	plain := create(t, keyless, `{"targets":[{"kind":"page","id":"exec"}]}`)
	other := create(t, openSealed(t, dir, otherKey), `{"targets":[{"kind":"page","id":"exec-usage"}]}`)
	s := openSealed(t, dir, testKey)
	good := create(t, s, `{"targets":[{"kind":"page","id":"exec-capacity"}]}`)
	tampered := create(t, s, `{"targets":[{"kind":"page","id":"exec-teams"}]}`)
	// an expired sealed link still in memory, and a sealed value with one base64 character changed
	expiredToken, expiredKey := newToken()
	past := time.Now().Add(-time.Hour).UTC()
	s.read.Lock()
	s.data.Shares[expiredKey] = Share{Targets: []Target{{Kind: "page", ID: "exec"}}, Layout: "tabs", CreatedAt: past.Add(-time.Hour), ExpiresAt: &past, Sealed: s.seal(expiredKey, expiredToken)}
	sh := s.data.Shares[hash(tampered.Token)]
	flipped := []byte(sh.Sealed)
	if flipped[20] == 'A' {
		flipped[20] = 'B'
	} else {
		flipped[20] = 'A'
	}
	sh.Sealed = string(flipped)
	s.data.Shares[hash(tampered.Token)] = sh
	s.read.Unlock()

	_, ask := revealLink(s, "000000000000", "editor")
	baseRec := serve(s, func() *http.Request { r, _ := revealLink(s, "000000000000", "editor"); return r }())
	if code, _ := ask(); code != http.StatusNotFound || baseRec.Code != http.StatusNotFound {
		t.Fatalf("unknown id = %d", baseRec.Code)
	}
	tokens := []string{plain.Token, other.Token, good.Token, tampered.Token, expiredToken}
	cases := map[string]string{
		"made without the key":     plain.ID,
		"sealed under other key":   other.ID,
		"expired":                  expiredKey[:shareIDLength],
		"tampered":                 tampered.ID,
		"upper-case id":            strings.ToUpper(good.ID),
		"id with a trailing slash": good.ID + "/",
		"11 digits":                good.ID[:11],
		"13 digits":                good.ID + "0",
		"empty":                    "",
		"full hash":                hash(good.Token),
		"the token":                good.Token,
	}
	for name, id := range cases {
		r, _ := revealLink(s, id, "editor")
		rec := serve(s, r)
		if rec.Code != baseRec.Code || rec.Body.String() != baseRec.Body.String() || !reflect.DeepEqual(rec.Header(), baseRec.Header()) {
			t.Errorf("%s: %d %v %s differs from the unknown id's %d %v %s", name, rec.Code, rec.Header(), rec.Body, baseRec.Code, baseRec.Header(), baseRec.Body)
		}
		for _, token := range tokens {
			if strings.Contains(rec.Body.String(), token) {
				t.Errorf("%s: the answer holds a token", name)
			}
		}
	}
	if strings.Contains(buf.String(), "showed share link") {
		t.Errorf("a refused reveal wrote an audit line: %s", buf.String())
	}
	// the good one is shown, once per ask, and the list says which is showable
	if _, ask := revealLink(s, good.ID, "editor"); func() bool {
		code, body := ask()
		return code != http.StatusOK || body != `{"url":"/share#`+good.Token+`"}`+"\n"
	}() {
		t.Error("the good link was not shown")
	}
	if got := showable(t, s); !got[good.ID] || got[plain.ID] || got[other.ID] || got[tampered.ID] || got[expiredKey[:shareIDLength]] {
		t.Errorf("showable = %v", got)
	}
	// still working by hash, all of them but the expired one
	for _, token := range []string{plain.Token, other.Token, good.Token, tampered.Token} {
		if rec := public(s, views, http.MethodGet, "meta", token); rec.Code != http.StatusOK {
			t.Errorf("a link stopped working: %d", rec.Code)
		}
	}
	if rec := public(s, views, http.MethodGet, "meta", expiredToken); rec.Code != http.StatusNotFound {
		t.Errorf("the expired link works: %d", rec.Code)
	}
	// neither the key nor the AES key it derives is anywhere: file, list, log
	derived := sha256.Sum256([]byte(testKey))
	file, _ := os.ReadFile(filepath.Join(dir, fileName))
	list := serve(s, write(http.MethodGet, "shares", "editor", "")).Body.String()
	for _, secret := range []string{testKey, otherKey, hex.EncodeToString(derived[:]), base64.StdEncoding.EncodeToString(derived[:])} {
		for where, text := range map[string]string{"file": string(file), "list": list, "log": buf.String()} {
			if strings.Contains(text, secret) {
				t.Errorf("the %s holds a key", where)
			}
		}
	}
	for _, token := range tokens {
		if strings.Contains(string(file), token) || strings.Contains(list, token) || strings.Contains(buf.String(), token) {
			t.Error("a token in clear in the file, the list or the log")
		}
	}
}

// Two links' sealed values swapped in pages.json by someone with the volume
// but not the key: after a restart neither is shown, both still work by
// hash, the list says neither is showable, and a new link is sealed as before.
func TestSwappedSealedValuesInTheFileAreNotShown(t *testing.T) {
	dir := t.TempDir()
	s := openSealed(t, dir, testKey)
	a := create(t, s, `{"targets":[{"kind":"page","id":"exec"}]}`)
	b := create(t, s, `{"targets":[{"kind":"page","id":"exec-usage"}]}`)
	path := filepath.Join(dir, fileName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := decode(data)
	if err != nil {
		t.Fatal(err)
	}
	ka, kb := hash(a.Token), hash(b.Token)
	sa, sb := f.Shares[ka], f.Shares[kb]
	sa.Sealed, sb.Sealed = sb.Sealed, sa.Sealed
	f.Shares[ka], f.Shares[kb] = sa, sb
	out, _ := json.Marshal(f)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	s = openSealed(t, dir, testKey)
	if got := showable(t, s); got[a.ID] || got[b.ID] {
		t.Fatalf("a swapped link is showable: %v", got)
	}
	for _, link := range []created{a, b} {
		if _, ask := revealLink(s, link.ID, "editor"); func() bool {
			code, body := ask()
			return code != http.StatusNotFound || strings.Contains(body, a.Token) || strings.Contains(body, b.Token)
		}() {
			t.Errorf("swapped link %s was shown", link.ID)
		}
		if rec := public(s, views, http.MethodGet, "meta", link.Token); rec.Code != http.StatusOK {
			t.Errorf("swapped link %s stopped working: %d", link.ID, rec.Code)
		}
	}
	c := create(t, s, `{"targets":[{"kind":"page","id":"exec-capacity"}]}`)
	if got := showable(t, s); !got[c.ID] {
		t.Errorf("a new link is not showable: %v", got)
	}
}
