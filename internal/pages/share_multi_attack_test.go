package pages

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Adversarial checks for multi-page links (0.0.49): a page that is gone is
// skipped without leaking its metrics, every dead state is the one 404, the
// file of 0.0.48 is read but not widened, and no target can be smuggled in.

// A link's dead page leaves nothing behind: its metric is not in the insight
// union, its title not in meta, and the live pages keep their order.
func TestADeadPageLeaksNoMetricAndKeepsTheOrder(t *testing.T) {
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/a", "editor", screen("a", "manager", `"viewer"`, "", "gizli-metrik")))
	serve(s, write(http.MethodPut, "screens/b", "editor", screen("b", "manager", `"viewer"`, "", "gizli-metrik")))
	serve(s, write(http.MethodPut, "screens/c", "editor", screen("c", "manager", `"viewer"`, "", "gpu-by-team")))
	link := create(t, s, `{"targets":[{"kind":"screen","id":"a"},{"kind":"screen","id":"b"},{"kind":"page","id":"exec"},{"kind":"screen","id":"c"}],"layout":"stacked"}`)
	// b becomes an MLOps screen (kept in the link, no longer shown); a is unpublished (removed from the link)
	serve(s, write(http.MethodPut, "screens/b", "editor", screen("b", "mlops", "", "", "gizli-metrik")))
	serve(s, write(http.MethodDelete, "screens/a", "editor", ""))
	targets, metrics := metaPages(t, s, link.Token)
	if !reflect.DeepEqual(targets, []Target{{"page", "exec"}, {"screen", "c"}}) || !reflect.DeepEqual(metrics, [][]string{{}, {"gpu-by-team"}}) {
		t.Fatalf("pages %v, metrics %v", targets, metrics)
	}
	meta := public(s, views, http.MethodGet, "meta", link.Token).Body.String()
	if strings.Contains(meta, "gizli-metrik") || !strings.Contains(meta, `"layout":"stacked"`) {
		t.Errorf("meta = %s", meta)
	}
	if got := strings.TrimSpace(public(s, views, http.MethodGet, "insight", link.Token).Body.String()); got != `{"metrics":{"gpu-by-team":true},"view":"insight-viewer"}` {
		t.Errorf("insight = %s", got)
	}
	// the editors' list keeps b (dead but kept) and has lost a
	list := serve(s, write(http.MethodGet, "shares", "editor", "")).Body.String()
	if !strings.Contains(list, `"targets":[{"kind":"screen","id":"b"},{"kind":"page","id":"exec"},{"kind":"screen","id":"c"}]`) {
		t.Errorf("list = %s", list)
	}
}

// Every way a link can be dead answers byte for byte like an unknown token, on
// every route: all pages unpublished, all turned MLOps, a 0.0.48 link to a
// screen that is not in the file, and a link of ten screens that all went.
func TestEveryDeadMultiPageLinkIsTheSame404(t *testing.T) {
	s, dir := openShares(t)
	for _, id := range []string{"x", "y"} {
		serve(s, write(http.MethodPut, "screens/"+id, "editor", screen(id, "manager", `"viewer"`, "", "gpu-by-team")))
	}
	turned := create(t, s, `{"targets":[{"kind":"screen","id":"x"},{"kind":"screen","id":"y"}]}`)
	for _, id := range []string{"x", "y"} {
		serve(s, write(http.MethodPut, "screens/"+id, "editor", screen(id, "mlops", "", "", "gpu-by-team")))
	}
	ten := []string{}
	for i := range 10 {
		id := "s" + string(rune('a'+i))
		serve(s, write(http.MethodPut, "screens/"+id, "editor", screen(id, "manager", `"viewer"`, "", "gpu-by-team")))
		ten = append(ten, `{"kind":"screen","id":"`+id+`"}`)
	}
	gone := create(t, s, `{"targets":[`+strings.Join(ten, ",")+`]}`)
	for i := range 10 {
		serve(s, write(http.MethodDelete, "screens/s"+string(rune('a'+i)), "editor", ""))
	}
	// a 0.0.48 entry whose screen is not in the file at all
	orphanToken, orphanKey := newToken()
	f := s.snapshot()
	data, _ := json.Marshal(f)
	old := strings.Replace(string(data), `"shares":{`, `"shares":{"`+orphanKey+`":{"target":{"kind":"screen","id":"yok"},"createdBy":"ayse","createdAt":"2026-12-01T10:00:00Z"},`, 1)
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s = Open(dir)
	s.ShareLinks = true
	if _, found := s.snapshot().Shares[orphanKey]; !found {
		t.Fatalf("the 0.0.48 file was refused")
	}
	unknown, _ := newToken()
	for name, token := range map[string]string{"turned": turned.Token, "all gone": gone.Token, "orphan": orphanToken} {
		for _, part := range []string{"meta", "dashboard", "insight", "report"} {
			want, got := public(s, views, http.MethodGet, part, unknown), public(s, views, http.MethodGet, part, token)
			if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() || !reflect.DeepEqual(got.Header(), want.Header()) {
				t.Errorf("%s %s: %d %v %s", name, part, got.Code, got.Header(), got.Body)
			}
		}
	}
	if _, found := s.snapshot().Shares[hash(gone.Token)]; found {
		t.Error("a link whose ten screens all went is still in the file")
	}
}

// Nothing but a well-formed list of known targets goes in: no eleventh page,
// no duplicate hidden by case or kind games, no unknown kind, no id that is not
// a page or a screen id, no second value for the list.
func TestTargetListSmuggling(t *testing.T) {
	s, _ := openShares(t)
	serve(s, write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")))
	serve(s, write(http.MethodPut, "screens/grup", "editor", screen("grup", "manager", `"manager"`, `"finans"`, "gpu-by-team")))
	for body, want := range map[string]int{
		`{"targets":[{"kind":"page","id":"exec"},{"kind":"page","id":"Exec"}]}`:        http.StatusBadRequest,
		`{"targets":[{"kind":"Page","id":"exec"}]}`:                                    http.StatusBadRequest,
		`{"targets":[{"kind":"screen","id":"ekran"},{"kind":"screen","id":"ekran "}]}`: http.StatusBadRequest,
		`{"targets":[{"kind":"screen","id":"../ekran"}]}`:                              http.StatusBadRequest,
		`{"targets":[{"kind":"screen","id":""}]}`:                                      http.StatusBadRequest,
		`{"targets":[{"kind":"page","id":"screen"}]}`:                                  http.StatusBadRequest,
		`{"targets":[{"kind":"page","id":"overview"}]}`:                                http.StatusBadRequest,
		`{"targets":[{"kind":"page","id":"exec","extra":1}]}`:                          http.StatusBadRequest,
		// a key given twice: encoding/json keeps the last value (known, see the review); no second parser reads the body
		`{"targets":[{"kind":"page","id":"exec"}],"targets":[{"kind":"screen","id":"ekran"}]}`: http.StatusCreated,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":"stacked","layout":"tabs"}`:         http.StatusCreated,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":null}`:                              http.StatusCreated,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":""}`:                                http.StatusCreated,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":" tabs"}`:                           http.StatusBadRequest,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":"stacked\u0000"}`:                   http.StatusBadRequest,
		`{"targets":[{"kind":"page","id":"exec"}],"layout":["tabs"]}`:                          http.StatusBadRequest,
		`{"targets":{"kind":"page","id":"exec"}}`:                                              http.StatusBadRequest,
		`{"targets":"exec"}`:                                                                                    http.StatusBadRequest,
		`{"target":[{"kind":"page","id":"exec"}]}`:                                                              http.StatusBadRequest,
		`{"target":null,"targets":[{"kind":"page","id":"exec"}]}`:                                               http.StatusCreated,
		`{"targets":[{"kind":"page","id":"exec"},{"kind":"screen","id":"exec"}]}`:                               http.StatusNotFound,
		`{"targets":[{"kind":"page","id":"exec"},{"kind":"screen","id":"grup"}]}`:                               http.StatusCreated, // a group-restricted manager screen: shareable, see the review
		`{"targets":[` + strings.Repeat(`{"kind":"page","id":"exec"},`, 2000) + `{"kind":"page","id":"exec"}]}`: http.StatusBadRequest,
	} {
		if rec := serve(s, write(http.MethodPost, "shares", "editor", body)); rec.Code != want {
			t.Errorf("%.100s = %d %s, want %d", body, rec.Code, rec.Body, want)
		}
	}
	// the created ones: "layout":null and "" became tabs in the file, the twice-given key kept its last value
	for _, sh := range s.snapshot().Shares {
		if sh.Layout != "tabs" || sh.Legacy != nil {
			t.Errorf("stored %+v", sh)
		}
	}
	list := serve(s, write(http.MethodGet, "shares", "editor", "")).Body.String()
	if !strings.Contains(list, `"targets":[{"kind":"screen","id":"ekran"}]`) || strings.Contains(list, `"layout":"stacked"`) {
		t.Errorf("list = %s", list)
	}
}

// The 0.0.48 file: an entry may carry a layout next to its one target, but
// never an empty or a second list, and the file is written back in one shape.
func TestLegacyEntriesAreNotWidened(t *testing.T) {
	_, key := newToken()
	entry := func(fields string) []byte {
		return []byte(`{"version":1,"pages":{},"shares":{"` + key + `":{` + fields + `"createdBy":"ayse","createdAt":"2026-12-01T10:00:00Z"}}}`)
	}
	for fields, ok := range map[string]bool{
		`"target":{"kind":"page","id":"exec"},`:                    true,
		`"target":{"kind":"page","id":"exec"},"layout":"stacked",`: true,
		`"target":{"kind":"page","id":"exec"},"targets":[],`:       false,
		`"target":{"kind":"page","id":"exec"},"targets":null,`:     true, // null is no list: the one target counts
		`"target":null,"targets":[{"kind":"page","id":"exec"}],`:   true,
		`"targets":[],`:   false,
		`"targets":null,`: false,
		`"target":{"kind":"page","id":"exec"},"target":{"kind":"page","id":"exec-usage"},`:                  true, // last value wins (encoding/json)
		`"targets":[{"kind":"page","id":"exec"},{"kind":"page","id":"exec"}],`:                              false,
		`"targets":[` + strings.Repeat(`{"kind":"page","id":"exec"},`, 10) + `{"kind":"screen","id":"x"}],`: false,
		`"targets":[{"kind":"screen","id":"x"}],"layout":"grid",`:                                           false,
	} {
		f, err := decode(entry(fields))
		if (err == nil) != ok {
			t.Errorf("%s: %v", fields, err)
		}
		if err == nil {
			sh := f.Shares[key]
			if sh.Legacy != nil || len(sh.Targets) != 1 || sh.Layout == "" {
				t.Errorf("%s: decoded as %+v", fields, sh)
			}
			out, _ := json.Marshal(sh)
			if strings.Contains(string(out), `"target":`) {
				t.Errorf("%s: written back with a legacy field: %s", fields, out)
			}
		}
	}
}
