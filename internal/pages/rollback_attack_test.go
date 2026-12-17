package pages

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"monitor/internal/access"
	"monitor/internal/screens"
)

// What 0.0.51 reads from pages.json, as its decoder does: the file struct of
// 0.0.51 (no "mail" key) read strictly, and every widget option name one of
// the five 0.0.51 knew (internal/screens optionNames at fdd787f). A file this
// refuses is set aside by 0.0.51 at start: every edited page, published
// screen and share link is gone after a rollback.
func readableBy0051(data []byte) error {
	var f struct {
		Version int                  `json:"version"`
		Pages   map[string]Page      `json:"pages"`
		Screens map[string]Published `json:"screens,omitempty"`
		Shares  map[string]Share     `json:"shares,omitempty"`
	}
	if err := screens.Strict(data, &f); err != nil {
		return err
	}
	known := map[string]bool{"type": true, "limit": true, "range": true, "metric": true, "view": true}
	check := func(what string, widgets []screens.Widget) error {
		for i, w := range widgets {
			for name := range w.Options {
				if !known[name] {
					return fmt.Errorf("%s: widget %d: option name %q (0.0.51 refuses it and sets pages.json aside)", what, i+1, name)
				}
			}
		}
		return nil
	}
	for id, p := range f.Pages {
		if err := check("page "+id, p.Widgets); err != nil {
			return err
		}
	}
	for id, p := range f.Screens {
		if err := check("screen "+id, p.Widgets); err != nil {
			return err
		}
	}
	return nil
}

// A pages.json this build writes must stay readable by 0.0.51 (the reason
// mail went to its own file). The mail paths keep it so, and so do the period
// cards: their chart type is saved as "view" and the period-metric card's
// measure as "metric", names 0.0.51 knows (internal/screens optionNames;
// 0.0.51 reads "metric" for the widget "metric" only), so a manager page or a
// published screen with a saved chart choice survives a rollback.
func TestAttackRollbackTo0051ReadsPagesJSON(t *testing.T) {
	dir := t.TempDir()
	s, _ := mailStore(t, dir)
	path := filepath.Join(dir, fileName)
	read := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	// mail writes and a plain page write: no "mail" key, 0.0.51 reads it
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	if rec := serve(s, write(http.MethodPut, "exec", access.RoleEditor, body)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	if err := readableBy0051(read()); err != nil {
		t.Errorf("after a mail and a page write: %v", err)
	}
	// the legacy key moved out, mail off (no UseMail): still no "mail" key
	legacy := strings.TrimSuffix(examplePages, "}") + `,"mail":{"templates":{"gunluk":` + goodTemplate + `},"schedules":{}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	captureLog(t, func() { s = Open(dir) })
	if err := readableBy0051(read()); err != nil || strings.Contains(string(read()), `"mail"`) {
		t.Errorf("after the move with mail off: %v, file %s", err, read())
	}
	// period cards with a saved chart choice, on a manager page and on a
	// published screen, as the 0.0.52 editor saves them: 0.0.51 reads them
	cards := `[{"widget":"period-trend","options":{"view":"line"}},` +
		`{"widget":"period-metric","width":"half","options":{"metric":"requests","view":"columns"}}]`
	if rec := serve(s, write(http.MethodPut, "exec-usage", access.RoleEditor, `{"widgets":`+cards+`,"roles":["manager"]}`)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT period cards: %d %s", rec.Code, rec.Body)
	}
	published := `{"id":"donem","title":"Dönem","audience":"manager","roles":["viewer"],"groups":[],"widgets":` + cards + `}`
	if rec := serve(s, write(http.MethodPut, "screens/donem", access.RoleEditor, published)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT screen: %d %s", rec.Code, rec.Body)
	}
	data := string(read())
	if !strings.Contains(data, `"view":"columns"`) || !strings.Contains(data, `"metric":"requests"`) || !strings.Contains(data, `"donem"`) {
		t.Fatalf("the cards were not saved: %s", data)
	}
	if err := readableBy0051(read()); err != nil {
		t.Errorf("a rollback to 0.0.51 wipes pages.json: %v", err)
	}
}

// With mail off (no MAIL_ENABLED), mail.json is not read, cleaned or set
// aside (UseMail reads it): a mail.json of a later build with a new field
// keeps its templates and schedules after a rollback to a build with mail off.
func TestAttackMailOffLeavesMailJSONAlone(t *testing.T) {
	dir := t.TempDir()
	future := `{"templates":{"gunluk":` + goodTemplate + `},"schedules":{},"signature":"0.0.53"}`
	if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	captureLog(t, func() { Open(dir) }) // no UseMail: mail is off
	data, err := os.ReadFile(filepath.Join(dir, mailFile))
	if err != nil || string(data) != future {
		t.Errorf("mail off, yet mail.json was touched: %v; set aside: %q", err, setAside(dir, mailFile))
	}
}
