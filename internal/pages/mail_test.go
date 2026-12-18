package pages

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/access"
	"monitor/internal/config"
	"monitor/internal/mail"
	"monitor/internal/report"
)

// fakeSend records deliveries; fail makes them fail.
type fakeSend struct {
	mu    sync.Mutex
	sent  [][]string
	fail  bool
	calls int
}

func (f *fakeSend) send(ctx context.Context, to []string, msg mail.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail || ctx.Err() != nil {
		return errors.New("dial tcp: connection refused")
	}
	if len(msg.HTML) == 0 || msg.Subject == "" {
		return errors.New("empty message")
	}
	f.sent = append(f.sent, to)
	return nil
}

func mailStore(t *testing.T, dir string) (*Store, *fakeSend) {
	t.Helper()
	s := Open(dir)
	f := &fakeSend{}
	s.UseMail(&mail.Service{
		Config:   config.Mail{Enabled: true, From: "rapor@sirket.example", AllowedDomains: []string{"sirket.example"}},
		Location: time.UTC, Send: f.send,
		Collect: func(env string, days int, now time.Time) mail.Data {
			return mail.Data{Window: report.Window{From: "2026-12-07", To: "2026-12-13", Current: report.Totals{report.Rows: 1000}}}
		},
	})
	return s, f
}

func mailRequest(method, path, role, body string) *http.Request {
	r := httptest.NewRequest(method, "https://izleme.example"+path, strings.NewReader(body))
	r.Header.Set("Test-Role", role)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set(csrfHeader, "1")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Origin", "https://izleme.example")
	r.Header.Set("X-Forwarded-User", "ayse")
	return r
}

func serveMail(s *Store, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.MailHandler(roleOf).ServeHTTP(rec, r)
	return rec
}

const (
	goodTemplate = `{"title":"Günlük özet","period":"1d","sections":[{"kind":"summary"},{"kind":"llm-models","limit":3}]}`
	goodSchedule = `{"template":"gunluk","frequency":"daily","time":"08:30","recipients":["Ayse@Sirket.example","mehmet@sirket.example"],"enabled":true,"subject":"Günlük rapor"}`
)

func TestMailOffIs404(t *testing.T) {
	s := Open(t.TempDir())
	for _, r := range []*http.Request{
		mailRequest(http.MethodGet, "/api/mail", access.RoleEditor, ""),
		mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate),
		mailRequest(http.MethodGet, "/api/mail/templates/haftalik-llm/preview", access.RoleEditor, ""),
		mailRequest(http.MethodPost, "/api/mail/schedules/x/send", access.RoleEditor, ""),
	} {
		if rec := serveMail(s, r); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", r.Method, r.URL.Path, rec.Code)
		}
	}
	done := make(chan struct{})
	go func() { s.RunMail(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the scheduler runs with mail off")
	}
}

func TestMailEditorsOnly(t *testing.T) {
	s, f := mailStore(t, t.TempDir())
	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/mail", ""},
		{http.MethodPut, "/api/mail/templates/gunluk", goodTemplate},
		{http.MethodDelete, "/api/mail/templates/gunluk", ""},
		{http.MethodGet, "/api/mail/templates/haftalik-llm/preview", ""},
		{http.MethodPut, "/api/mail/schedules/sabah", goodSchedule},
		{http.MethodDelete, "/api/mail/schedules/sabah", ""},
		{http.MethodPost, "/api/mail/schedules/sabah/send", ""},
	}
	for _, role := range []string{access.RoleViewer, access.RoleManager, ""} {
		for _, route := range routes {
			if rec := serveMail(s, mailRequest(route.method, route.path, role, route.body)); rec.Code != http.StatusForbidden {
				t.Errorf("%q %s %s: %d", role, route.method, route.path, rec.Code)
			}
		}
	}
	if f.calls != 0 {
		t.Error("a non-editor sent mail")
	}
	// wrong methods and paths
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/mail"}, {http.MethodGet, "/api/mail/templates/gunluk"}, {http.MethodPost, "/api/mail/templates/gunluk"},
		{http.MethodGet, "/api/mail/schedules/sabah/send"}, {http.MethodPut, "/api/mail/templates/gunluk/preview"},
	} {
		if rec := serveMail(s, mailRequest(c.method, c.path, access.RoleEditor, "")); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: %d", c.method, c.path, rec.Code)
		}
	}
	for _, path := range []string{"/api/mail/x", "/api/mail/templates", "/api/mail/templates/a/b/c", "/api/mail/schedules/a/preview", "/api/mailx"} {
		if rec := serveMail(s, mailRequest(http.MethodGet, path, access.RoleEditor, "")); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
	}
}

func TestMailWritesNeedSameOrigin(t *testing.T) {
	s, f := mailStore(t, t.TempDir())
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, goodSchedule)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	attacks := map[string]func(*http.Request){
		"no header":    func(r *http.Request) { r.Header.Del(csrfHeader) },
		"cross site":   func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"other origin": func(r *http.Request) { r.Header.Set("Origin", "https://kotu.example") },
	}
	for name, attack := range attacks {
		for _, c := range []struct{ method, path, body string }{
			{http.MethodPut, "/api/mail/templates/baska", goodTemplate},
			{http.MethodDelete, "/api/mail/templates/gunluk", ""},
			{http.MethodPut, "/api/mail/schedules/baska", goodSchedule},
			{http.MethodDelete, "/api/mail/schedules/sabah", ""},
			{http.MethodPost, "/api/mail/schedules/sabah/send", ""},
		} {
			r := mailRequest(c.method, c.path, access.RoleEditor, c.body)
			attack(r)
			if rec := serveMail(s, r); rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s %s answered %d", name, c.method, c.path, rec.Code)
			}
		}
	}
	// JSON only
	r := mailRequest(http.MethodPut, "/api/mail/templates/baska", access.RoleEditor, goodTemplate)
	r.Header.Set("Content-Type", "text/plain")
	if rec := serveMail(s, r); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: %d", rec.Code)
	}
	if f.calls != 0 {
		t.Error("mail sent by a refused request")
	}
}

func getMail(t *testing.T, s *Store) (out struct {
	Enabled        bool            `json:"enabled"`
	From           string          `json:"from"`
	AllowedDomains []string        `json:"allowedDomains"`
	Timezone       string          `json:"timezone"`
	Templates      []mail.Template `json:"templates"`
	Schedules      []mail.Schedule `json:"schedules"`
}) {
	t.Helper()
	rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail", access.RoleEditor, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "username") {
		t.Error("SMTP credentials in the answer")
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMailStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, _ := mailStore(t, dir)
	put := func(path, body string, want int) {
		t.Helper()
		if rec := serveMail(s, mailRequest(http.MethodPut, path, access.RoleEditor, body)); rec.Code != want {
			t.Fatalf("PUT %s: %d %s, want %d", path, rec.Code, rec.Body, want)
		}
	}
	del := func(path string, want int) {
		t.Helper()
		if rec := serveMail(s, mailRequest(http.MethodDelete, path, access.RoleEditor, "")); rec.Code != want {
			t.Fatalf("DELETE %s: %d %s, want %d", path, rec.Code, rec.Body, want)
		}
	}
	// a schedule needs its template
	put("/api/mail/schedules/sabah", goodSchedule, http.StatusBadRequest)
	put("/api/mail/templates/gunluk", goodTemplate, http.StatusNoContent)
	put("/api/mail/schedules/sabah", goodSchedule, http.StatusNoContent)
	// built-ins are read-only
	put("/api/mail/templates/haftalik-llm", goodTemplate, http.StatusConflict)
	del("/api/mail/templates/haftalik-batch", http.StatusConflict)
	// a template in use stays
	del("/api/mail/templates/gunluk", http.StatusConflict)
	// refused bodies
	for name, body := range map[string]string{
		"outside domain":   strings.Replace(goodSchedule, "mehmet@sirket.example", "mehmet@dis.example", 1),
		"subdomain":        strings.Replace(goodSchedule, "mehmet@sirket.example", "mehmet@alt.sirket.example", 1),
		"crlf subject":     strings.Replace(goodSchedule, "Günlük rapor", `Rapor\r\nBcc: x@dis.example`, 1),
		"crlf recipient":   strings.Replace(goodSchedule, "mehmet@sirket.example", `mehmet@sirket.example\r\nRCPT TO:<x@dis.example>`, 1),
		"server field":     strings.Replace(goodSchedule, `"enabled":true`, `"enabled":true,"lastSent":"2026-12-01T00:00:00Z"`, 1),
		"unknown template": strings.Replace(goodSchedule, `"gunluk"`, `"yok"`, 1),
	} {
		if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/baska", access.RoleEditor, body)); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		} else if strings.Contains(rec.Body.String(), "dis.example") {
			t.Errorf("%s: the error repeats an address: %s", name, rec.Body)
		}
	}
	put("/api/mail/templates/Bad_ID", goodTemplate, http.StatusNotFound)

	got := getMail(t, Open(dir).withMail(s.mail))
	if !got.Enabled || got.From != "rapor@sirket.example" || got.Timezone != "UTC" || len(got.Templates) != len(mail.BuiltinIDs)+1 || len(got.Schedules) != 1 {
		t.Fatalf("%+v", got)
	}
	if !got.Templates[0].Builtin || got.Templates[len(mail.BuiltinIDs)].ID != "gunluk" || got.Templates[len(mail.BuiltinIDs)].Builtin {
		t.Errorf("templates %+v", got.Templates)
	}
	sc := got.Schedules[0]
	if sc.ID != "sabah" || sc.Recipients[0] != "ayse@sirket.example" || sc.UpdatedAt == nil || sc.LastSent != nil {
		t.Errorf("schedule %+v", sc)
	}
	del("/api/mail/schedules/sabah", http.StatusNoContent)
	del("/api/mail/schedules/sabah", http.StatusNotFound)
	del("/api/mail/templates/gunluk", http.StatusNoContent)
	if got := getMail(t, Open(dir).withMail(s.mail)); len(got.Templates) != len(mail.BuiltinIDs) || len(got.Schedules) != 0 {
		t.Errorf("after delete %+v", got)
	}
	// limits
	for i := range mail.MaxTemplates {
		put("/api/mail/templates/t"+string(rune('a'+i/26))+string(rune('a'+i%26)), goodTemplate, http.StatusNoContent)
	}
	put("/api/mail/templates/bir-fazla", goodTemplate, http.StatusConflict)
}

// withMail is UseMail for a store opened again in a test.
func (s *Store) withMail(m *mail.Service) *Store { s.UseMail(m); return s }

// examplePages is a pages.json with an edited manager page.
const examplePages = `{"version":1,"pages":{"exec":{"roles":["manager"],"widgets":[{"widget":"period-summary"}]}}}`

// setAside lists the <name>.bad-* files in dir.
func setAside(dir, name string) []string {
	matches, _ := filepath.Glob(filepath.Join(dir, name+".bad-*"))
	return matches
}

// A mail.json with a bad entry is set aside on its own: mail starts empty
// and can be written again, pages.json is not touched.
func TestMailBadFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	bad := `{"templates":{"x":{"title":"a","period":"5d","sections":[{"kind":"summary"}]}},"schedules":{}}`
	for name, data := range map[string]string{fileName: examplePages, mailFile: bad} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var s *Store
	logs := captureLog(t, func() { s, _ = mailStore(t, dir) })
	if got := getMail(t, s); len(got.Templates) != len(mail.BuiltinIDs) || !s.editable || !s.mailEditable {
		t.Errorf("%+v editable %t, mail %t", got, s.editable, s.mailEditable)
	}
	if got := setAside(dir, mailFile); len(got) != 1 || !strings.Contains(logs, "mail.json") {
		t.Errorf("set aside: %q, log:\n%s", got, logs)
	}
	if got := setAside(dir, fileName); len(got) != 0 || len(s.snapshot().Pages["exec"].Widgets) != 1 {
		t.Errorf("pages.json set aside %q, pages %+v", got, s.snapshot().Pages)
	}
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate)); rec.Code != http.StatusNoContent {
		t.Errorf("PUT after a bad mail.json: %d %s", rec.Code, rec.Body)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, fileName)); string(data) != examplePages {
		t.Errorf("a mail write changed pages.json: %s", data)
	}
}

// The "mail" object a build of 0.0.52 before mail.json kept in pages.json is
// moved into mail.json once, never set aside with pages.json; pages.json is
// written without it (what 0.0.51 reads). A bad one is set aside as mail.json;
// a mail.json already there wins.
func TestMailMovesOutOfPagesJSON(t *testing.T) {
	good := `{"templates":{"gunluk":` + goodTemplate + `},"schedules":{}}`
	unknownView := `{"templates":{"yeni":{"title":"a","period":"7d","sections":[{"kind":"batch-daily","view":"sparkline"}]}},"schedules":{}}`
	there := `{"templates":{"var":` + goodTemplate + `},"schedules":{}}`
	for name, c := range map[string]struct {
		legacy, mailJSON string
		templates        []string
		badMail          int
	}{
		"moved":          {good, "", []string{"gunluk"}, 0},
		"bad view":       {unknownView, "", nil, 1},
		"mail.json wins": {good, there, []string{"var"}, 0},
		"null":           {"null", "", nil, 0},
	} {
		dir := t.TempDir()
		legacy := strings.TrimSuffix(examplePages, "}") + `,"mail":` + c.legacy + "}"
		if err := os.WriteFile(filepath.Join(dir, fileName), []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		if c.mailJSON != "" {
			if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(c.mailJSON), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var s *Store
		captureLog(t, func() { s, _ = mailStore(t, dir) })
		for range 2 { // and again: nothing left to move
			var custom []string
			for _, tpl := range getMail(t, s).Templates {
				if !tpl.Builtin {
					custom = append(custom, tpl.ID)
				}
			}
			if fmt.Sprint(custom) != fmt.Sprint(c.templates) || !s.editable || !s.mailEditable {
				t.Errorf("%s: templates %q, editable %t, mail %t", name, custom, s.editable, s.mailEditable)
			}
			if len(setAside(dir, fileName)) != 0 || len(setAside(dir, mailFile)) != c.badMail || len(s.snapshot().Pages["exec"].Widgets) != 1 {
				t.Errorf("%s: set aside %q %q, pages %+v", name, setAside(dir, fileName), setAside(dir, mailFile), s.snapshot().Pages)
			}
			data, _ := os.ReadFile(filepath.Join(dir, fileName))
			if strings.Contains(string(data), `"mail"`) {
				t.Errorf("%s: pages.json still holds mail: %s", name, data)
			}
			captureLog(t, func() { s = Open(dir).withMail(s.mail) })
		}
	}
}

func TestMailPreviewHeaders(t *testing.T) {
	s, _ := mailStore(t, t.TempDir())
	rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/haftalik-batch/preview", access.RoleEditor, ""))
	h := rec.Header()
	if rec.Code != http.StatusOK || h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Cache-Control") != "no-store" || h.Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("%d %v", rec.Code, h)
	}
	csp := h.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "style-src 'unsafe-inline'", "frame-ancestors 'self'", "sandbox"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
	if strings.Contains(csp, "script-src") || !strings.Contains(rec.Body.String(), "Haftalık Batch Raporu") {
		t.Errorf("CSP %q, body %.200s", csp, rec.Body)
	}
	if rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/yok/preview", access.RoleEditor, "")); rec.Code != http.StatusNotFound {
		t.Errorf("unknown template: %d", rec.Code)
	}
}

// captureLog collects the log output of fn.
func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	fn()
	return buf.String()
}

func TestMailSendNowAndAudit(t *testing.T) {
	s, f := mailStore(t, t.TempDir())
	logs := captureLog(t, func() {
		serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
		serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, goodSchedule))
		if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, "")); rec.Code != http.StatusAccepted {
			t.Fatalf("send: %d %s", rec.Code, rec.Body)
		}
		// once a minute per schedule
		if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, "")); rec.Code != http.StatusTooManyRequests {
			t.Errorf("second send: %d", rec.Code)
		}
		if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/yok/send", access.RoleEditor, "")); rec.Code != http.StatusNotFound {
			t.Errorf("unknown schedule: %d", rec.Code)
		}
	})
	if len(f.sent) != 1 || len(f.sent[0]) != 2 {
		t.Fatalf("sent %v", f.sent)
	}
	if got := getMail(t, s).Schedules[0]; got.LastSent == nil || got.LastError != "" {
		t.Errorf("not recorded: %+v", got)
	}
	for _, want := range []string{`user "ayse" saved template gunluk`, `user "ayse" saved schedule sabah`, "2 recipients", `sent schedule sabah (template gunluk) by user "ayse" to 2 recipients`} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
	for _, secret := range []string{"sirket.example", "Günlük rapor", "@"} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log holds %q:\n%s", secret, logs)
		}
	}
	// a failure: generic text to the editor and in lastError, no detail
	s.mailMu.Lock()
	s.manual = map[string]time.Time{}
	s.mailMu.Unlock()
	f.fail = true
	rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, ""))
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "refused") {
		t.Errorf("failed send: %d %s", rec.Code, rec.Body)
	}
	if got := getMail(t, s).Schedules[0]; got.LastError != mail.Failure {
		t.Errorf("lastError %q", got.LastError)
	}
}

// At most maxManual sends by hand a minute across all schedules; entries
// older than a minute are dropped from the map; the send outlives the request.
func TestMailSendNowGlobalCap(t *testing.T) {
	s, f := mailStore(t, t.TempDir())
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, goodSchedule))
	fill := func(age time.Duration) {
		s.mailMu.Lock()
		for i := range maxManual {
			s.manual[fmt.Sprintf("diger-%d", i)] = time.Now().Add(-age)
		}
		s.manual["eski"] = time.Now().Add(-2 * manualGap)
		s.mailMu.Unlock()
	}
	captureLog(t, func() {
		fill(0)
		if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, "")); rec.Code != http.StatusTooManyRequests {
			t.Errorf("send over the global cap: %d", rec.Code)
		}
		s.mailMu.Lock()
		if _, stale := s.manual["eski"]; stale || len(s.manual) != maxManual {
			t.Errorf("not pruned: %d entries", len(s.manual))
		}
		s.mailMu.Unlock()
		fill(manualGap)
		// and a client that went away does not stop the send
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if rec := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, "").WithContext(ctx)); rec.Code != http.StatusAccepted {
			t.Errorf("send after a minute, client gone: %d", rec.Code)
		}
	})
	if f.calls != 1 {
		t.Errorf("%d sends", f.calls)
	}
}

func TestSchedulerSlotsAndRetries(t *testing.T) {
	s, f := mailStore(t, t.TempDir())
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, goodSchedule))
	// saved now (UpdatedAt): the first slot after it is tomorrow 08:30 UTC
	now := time.Now().UTC()
	slot := time.Date(now.Year(), now.Month(), now.Day()+1, 8, 30, 0, 0, time.UTC)
	ctx := context.Background()
	s.tick(ctx, slot.Add(-time.Minute))
	if f.calls != 0 {
		t.Fatal("sent before its time")
	}
	// fails three times, then waits for the next slot
	f.fail = true
	for i := range 5 {
		s.tick(ctx, slot.Add(time.Duration(i)*time.Minute))
	}
	if f.calls != mail.MaxAttempts {
		t.Fatalf("%d attempts, want %d", f.calls, mail.MaxAttempts)
	}
	// the next day it goes, once
	f.fail = false
	next := slot.AddDate(0, 0, 1)
	for i := range 3 {
		s.tick(ctx, next.Add(time.Duration(i)*time.Minute))
	}
	if f.calls != mail.MaxAttempts+1 || len(f.sent) != 1 {
		t.Fatalf("calls %d, sent %d", f.calls, len(f.sent))
	}
	// a restart (memory gone) does not send the slot again: lastSent is in the file
	s.mailMu.Lock()
	s.tries = map[string]attempt{}
	s.mailMu.Unlock()
	s.tick(ctx, next.Add(10*time.Minute))
	if len(f.sent) != 1 {
		t.Error("sent twice in a slot after a restart")
	}
	// missed by more than 6 hours: skipped
	later := next.AddDate(0, 0, 1).Add(7 * time.Hour)
	s.tick(ctx, later)
	if len(f.sent) != 1 {
		t.Error("an old missed slot was sent")
	}
}

// Views and metric sections are stored and previewed; a value outside the lists is refused.
func TestMailTemplateViews(t *testing.T) {
	s, _ := mailStore(t, t.TempDir())
	views := `{"title":"Görünümler","period":"7d","sections":[{"kind":"metric","metric":"rows","view":"total"},` +
		`{"kind":"metric","metric":"rows","view":"models-table","limit":3},{"kind":"batch-daily","view":"table"}]}`
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gorunum", access.RoleEditor, views)); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	rec := serveMail(s, mailRequest(http.MethodGet, "/api/mail", access.RoleEditor, ""))
	if !strings.Contains(rec.Body.String(), `{"kind":"metric","limit":3,"view":"models-table","metric":"rows"}`) {
		t.Errorf("GET: %s", rec.Body)
	}
	rec = serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/gorunum/preview", access.RoleEditor, ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Tahmin edilen satır · dönem toplamı") {
		t.Errorf("preview: %d %s", rec.Code, rec.Body)
	}
	for _, section := range []string{`{"kind":"metric","metric":"gpuUtilization","view":"models"}`, `{"kind":"summary","view":"table"}`,
		`{"kind":"metric","metric":"x","view":"total"}`, `{"kind":"batch-daily","view":"line"}`, `{"kind":"metric","metric":"rows","view":"total","color":"red"}`} {
		body := `{"title":"a","period":"7d","sections":[` + section + `]}`
		if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/kotu", access.RoleEditor, body)); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", section, rec.Code)
		}
	}
}
