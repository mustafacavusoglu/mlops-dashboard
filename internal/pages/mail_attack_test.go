package pages

// Adversarial tests of the /api/mail routes and the scheduler (0.0.52
// security round): a tampered pages.json, the preview under the app's own
// header wrapper, a disk that cannot be written, concurrency, request tricks
// and what the logs, the file and the answers may never hold.

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/access"
	"monitor/internal/config"
	"monitor/internal/mail"
	"monitor/internal/report"
	"monitor/internal/webui"
)

// A mail.json edited by hand to send to an address outside
// MAIL_ALLOWED_DOMAINS loads (the domain rule is the sender's), but the
// real sender refuses it before dialling; the log names no address.
func TestAttackTamperedFileRecipientsRechecked(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	file := fmt.Sprintf(`{"templates":{},"schedules":{"kacak":{"template":"haftalik-batch","frequency":"daily","time":%q,"recipients":["x@dis.example"],"enabled":true}}}`,
		now.Add(-time.Minute).Format("15:04"))
	if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var dials int
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dials++
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	n, _ := strconv.Atoi(port)
	cfg := config.Mail{Enabled: true, Host: "127.0.0.1", Port: n, TLS: config.MailSTARTTLS, From: "rapor@sirket.example", AllowedDomains: []string{"sirket.example"}}
	s := Open(dir)
	s.UseMail(&mail.Service{Config: cfg, Location: time.UTC, Send: mail.NewSender(cfg).Send,
		Collect: func(string, int, time.Time) mail.Data {
			return mail.Data{Window: report.Window{From: "2026-12-07", To: "2026-12-13"}}
		}})
	logs := captureLog(t, func() {
		for i := range 4 {
			s.tick(context.Background(), now.Add(time.Duration(i)*time.Minute))
		}
	})
	if got := getMail(t, s); len(got.Schedules) != 1 || got.Schedules[0].LastError != mail.Failure || got.Schedules[0].LastSent != nil {
		t.Errorf("schedules %+v", got.Schedules)
	}
	if dials != 0 {
		t.Errorf("dialled SMTP %d times for a recipient outside MAIL_ALLOWED_DOMAINS", dials)
	}
	if strings.Count(logs, "failed") != mail.MaxAttempts {
		t.Errorf("attempts:\n%s", logs)
	}
	if strings.Contains(logs, "dis.example") || strings.Contains(logs, "@") {
		t.Errorf("the log names an address:\n%s", logs)
	}
}

// A template title is data in the mail, never markup; the preview keeps its
// own headers when served through the app's header wrapper (which sets
// frame-ancestors 'none' and X-Frame-Options DENY for everything else).
func TestAttackPreviewEscapesTitleThroughWebUI(t *testing.T) {
	s, _ := mailStore(t, t.TempDir())
	title := `</title><script>alert(1)</script><img src=x onerror=alert(2)>"onmouseover="y`
	body, _ := json.Marshal(map[string]any{"title": title, "period": "7d", "sections": []map[string]any{{"kind": "summary"}, {"kind": "inventory"}}})
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/kotu", access.RoleEditor, string(body))); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	app := webui.New(s.MailHandler(roleOf), t.TempDir(), false, nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, mailRequest(http.MethodGet, "/api/mail/templates/kotu/preview", access.RoleEditor, ""))
	h := rec.Header()
	if rec.Code != http.StatusOK || h.Get("Content-Security-Policy") != previewPolicy || h.Get("X-Frame-Options") != "SAMEORIGIN" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" || len(h.Values("Content-Security-Policy")) != 1 {
		t.Errorf("%d %v", rec.Code, h)
	}
	page := rec.Body.String()
	for _, banned := range []string{"<script", "<img", "</title><"} {
		if strings.Contains(page, banned) {
			t.Errorf("the preview holds %q", banned)
		}
	}
	// the title is there, twice (header and <title>), exactly as escaped text
	if escaped := html.EscapeString(title); strings.Count(page, escaped) != 2 {
		t.Errorf("the escaped title appears %d times", strings.Count(page, escaped))
	}
	// every other answer keeps the app's headers
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, mailRequest(http.MethodGet, "/api/mail", access.RoleEditor, ""))
	if h := rec.Header(); h.Get("X-Frame-Options") != "DENY" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("GET /api/mail headers %v", h)
	}
}

// due schedule body: daily at now+2 minutes, so its first slot is after UpdatedAt.
func dueSchedule(now time.Time) string {
	return strings.Replace(goodSchedule, `"time":"08:30"`, `"time":"`+now.Add(2*time.Minute).Format("15:04")+`"`, 1)
}

// When mail.json cannot be written (full or read-only disk), a slot that
// went out is still remembered in memory: one send, not one every minute.
func TestAttackUnwritableDiskNoRepeatStorm(t *testing.T) {
	dir := t.TempDir()
	s, f := mailStore(t, dir)
	now := time.Now().UTC()
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, dueSchedule(now))); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	logs := captureLog(t, func() {
		for i := range 6 {
			s.tick(context.Background(), now.Add(time.Duration(3+i)*time.Minute))
		}
	})
	if f.calls != 1 || len(f.sent) != 1 {
		t.Errorf("sent %d times while the file could not be written:\n%s", f.calls, logs)
	}
	// and a send by hand is still limited to one a minute
	first := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, ""))
	second := serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, ""))
	if first.Code != http.StatusAccepted || second.Code != http.StatusTooManyRequests || f.calls != 2 {
		t.Errorf("by hand: %d then %d, %d sends", first.Code, second.Code, f.calls)
	}
}

// Sends by hand, the scheduler's ticks (one goroutine, as in production),
// edits, deletes and reads at once (run with -race): at most one send by
// hand and one by schedule per schedule.
func TestAttackConcurrentSendTickAndEdits(t *testing.T) {
	s, f := mailStore(t, t.TempDir())
	now := time.Now().UTC()
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	const n = 8
	for i := range n {
		if rec := serveMail(s, mailRequest(http.MethodPut, fmt.Sprintf("/api/mail/schedules/s%d", i), access.RoleEditor, dueSchedule(now))); rec.Code != http.StatusNoContent {
			t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
		}
	}
	var wg sync.WaitGroup
	run := func(fn func()) {
		wg.Add(1)
		go func() { defer wg.Done(); fn() }()
	}
	captureLog(t, func() {
		run(func() {
			for i := range n {
				s.tick(context.Background(), now.Add(time.Duration(3+i)*time.Minute))
			}
		})
		for i := range n {
			id := fmt.Sprintf("s%d", i)
			run(func() {
				serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/"+id+"/send", access.RoleEditor, ""))
			})
			run(func() {
				serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/"+id+"/send", access.RoleEditor, ""))
			})
			run(func() {
				serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/"+id, access.RoleEditor, dueSchedule(now)))
			})
			run(func() { serveMail(s, mailRequest(http.MethodGet, "/api/mail", access.RoleEditor, "")) })
			run(func() {
				serveMail(s, mailRequest(http.MethodGet, "/api/mail/templates/gunluk/preview", access.RoleEditor, ""))
			})
			if i%2 == 1 {
				run(func() { serveMail(s, mailRequest(http.MethodDelete, "/api/mail/schedules/"+id, access.RoleEditor, "")) })
			}
		}
		wg.Wait()
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	// at most: one by hand, one by schedule, and one more by schedule for each odd id deleted and made again
	if f.calls < n/2 || f.calls > 2*n+n/2 {
		t.Errorf("%d sends", f.calls)
	}
	for _, to := range f.sent {
		if len(to) != 2 {
			t.Errorf("sent to %v", to)
		}
	}
}

// The SMTP user name and password are never in mail.json, pages.json, an
// answer, a preview or a log line.
func TestAttackCredentialsNeverLeave(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	f := &fakeSend{}
	s.UseMail(&mail.Service{
		Config:   config.Mail{Enabled: true, Host: "smtp.sirket.example", From: "rapor@sirket.example", AllowedDomains: []string{"sirket.example"}, Username: "rapor-kullanici", Password: "cok-gizli-parola"},
		Location: time.UTC, Send: f.send,
		Collect: func(string, int, time.Time) mail.Data {
			return mail.Data{Window: report.Window{From: "2026-12-07", To: "2026-12-13", Current: report.Totals{report.Rows: 10}}}
		},
	})
	var answers []string
	logs := captureLog(t, func() {
		for _, r := range []*http.Request{
			mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate),
			mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, goodSchedule),
			mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, ""),
			mailRequest(http.MethodGet, "/api/mail/templates/gunluk/preview", access.RoleEditor, ""),
			mailRequest(http.MethodGet, "/api/mail", access.RoleEditor, ""),
		} {
			answers = append(answers, serveMail(s, r).Body.String())
		}
		f.fail = true
		s.mailMu.Lock()
		s.manual = map[string]time.Time{}
		s.mailMu.Unlock()
		answers = append(answers, serveMail(s, mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, "")).Body.String())
	})
	stored, err := os.ReadFile(filepath.Join(dir, mailFile))
	if err != nil {
		t.Fatal(err)
	}
	pagesFile, _ := os.ReadFile(filepath.Join(dir, fileName)) // none: mail writes leave it alone
	for where, text := range map[string]string{"mail.json": string(stored), "pages.json": string(pagesFile), "answers": strings.Join(answers, "\n"), "log": logs} {
		for _, secret := range []string{"cok-gizli-parola", "rapor-kullanici", "smtp.sirket.example"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds %q", where, secret)
			}
		}
	}
	if strings.Contains(string(stored), "ayse@sirket.example") == false {
		t.Error("the recipients are not in the file (test setup)")
	}
}

// A scheduled send that fails with an SMTP reply naming the address is
// logged by its code only; three attempts, then the slot is given up.
func TestAttackScheduledFailureLogsNoAddress(t *testing.T) {
	s, _ := mailStore(t, t.TempDir())
	s.mail.Send = func(context.Context, []string, mail.Message) error {
		return &textproto.Error{Code: 550, Msg: "5.1.1 <ayse@sirket.example>: Recipient address rejected: User unknown"}
	}
	now := time.Now().UTC()
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, dueSchedule(now)))
	logs := captureLog(t, func() {
		for i := range 6 {
			s.tick(context.Background(), now.Add(time.Duration(3+i)*time.Minute))
		}
	})
	if strings.Count(logs, "SMTP reply 550") != mail.MaxAttempts || strings.Contains(logs, "@") || strings.Contains(logs, "User unknown") {
		t.Errorf("log:\n%s", logs)
	}
	if got := getMail(t, s).Schedules[0]; got.LastError != mail.Failure || got.LastSent != nil {
		t.Errorf("schedule %+v", got)
	}
}

// Request tricks: method override headers and query strings, an Origin with
// another port or "null", HEAD and OPTIONS, an encoded slash in the id.
func TestAttackRequestTricks(t *testing.T) {
	s, f := mailStore(t, t.TempDir())
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/templates/gunluk", access.RoleEditor, goodTemplate))
	serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/sabah", access.RoleEditor, goodSchedule))
	override := func(method, path, value string) *http.Request {
		r := mailRequest(method, path, access.RoleEditor, "")
		r.Header.Set("X-HTTP-Method-Override", value)
		r.Header.Set("X-Method-Override", value)
		return r
	}
	origin := func(value string) *http.Request {
		r := mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", access.RoleEditor, "")
		r.Header.Set("Origin", value)
		return r
	}
	for name, c := range map[string]struct {
		r    *http.Request
		want int
	}{
		"override GET→DELETE":  {override(http.MethodGet, "/api/mail/schedules/sabah", http.MethodDelete), http.StatusMethodNotAllowed},
		"override GET→POST":    {override(http.MethodGet, "/api/mail/schedules/sabah/send", http.MethodPost), http.StatusMethodNotAllowed},
		"query _method":        {mailRequest(http.MethodGet, "/api/mail/schedules/sabah/send?_method=POST", access.RoleEditor, ""), http.StatusMethodNotAllowed},
		"HEAD":                 {mailRequest(http.MethodHead, "/api/mail", access.RoleEditor, ""), http.StatusMethodNotAllowed},
		"OPTIONS":              {mailRequest(http.MethodOptions, "/api/mail/schedules/sabah/send", access.RoleEditor, ""), http.StatusMethodNotAllowed},
		"origin other port":    {origin("https://izleme.example:8443"), http.StatusForbidden},
		"origin null":          {origin("null"), http.StatusForbidden},
		"origin http":          {origin("http://izleme.example"), http.StatusAccepted}, // host matches; the proxy only serves https
		"encoded slash":        {mailRequest(http.MethodGet, "/api/mail/templates/a%2Fb/preview", access.RoleEditor, ""), http.StatusNotFound},
		"dots":                 {mailRequest(http.MethodGet, "/api/mail/templates/../haftalik-llm/preview", access.RoleEditor, ""), http.StatusNotFound},
		"viewer preview":       {mailRequest(http.MethodGet, "/api/mail/templates/haftalik-llm/preview", access.RoleViewer, ""), http.StatusForbidden},
		"no role send":         {mailRequest(http.MethodPost, "/api/mail/schedules/sabah/send", "", ""), http.StatusForbidden},
		"manager delete":       {mailRequest(http.MethodDelete, "/api/mail/schedules/sabah", access.RoleManager, ""), http.StatusForbidden},
		"template id too long": {mailRequest(http.MethodPut, "/api/mail/templates/"+strings.Repeat("a", 41), access.RoleEditor, goodTemplate), http.StatusNotFound},
		"upper-case id":        {mailRequest(http.MethodPut, "/api/mail/templates/Gunluk", access.RoleEditor, goodTemplate), http.StatusNotFound},
	} {
		if rec := serveMail(s, c.r); rec.Code != c.want {
			t.Errorf("%s: %d %s, want %d", name, rec.Code, rec.Body, c.want)
		}
	}
	if f.calls != 1 {
		t.Errorf("%d sends; only the same-host http Origin may send", f.calls)
	}
	// a body over 64 KiB is refused
	big := strings.Replace(goodSchedule, `"Günlük rapor"`, `"`+strings.Repeat("a", maxBody)+`"`, 1)
	if rec := serveMail(s, mailRequest(http.MethodPut, "/api/mail/schedules/buyuk", access.RoleEditor, big)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("big body: %d", rec.Code)
	}
}

// A stored template whose view a newer version wrote (or this version does
// not know) is one bad template; it must not set aside pages.json, which holds
// the manager pages' cards, the published screens and the share links (their
// tokens would stop working at once, Power BI embeds included). Mail lives in
// mail.json: that file alone is set aside, and mail starts empty. (0.0.52 views
// review: in pages.json, one unknown view emptied everything.)
func TestAttackUnknownViewDoesNotSetAsideTheWholeFile(t *testing.T) {
	s, dir := openShares(t)
	for _, r := range []*http.Request{
		write(http.MethodPut, "exec", "editor", `{"roles":["manager"],"widgets":[{"widget":"period-summary"}]}`),
		write(http.MethodPut, "screens/ekran", "editor", screen("ekran", "manager", `"viewer"`, "", "gpu-by-team")),
	} {
		if rec := serve(s, r); rec.Code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", r.URL.Path, rec.Code, rec.Body)
		}
	}
	link := create(t, s, `{"targets":[{"kind":"page","id":"exec"},{"kind":"screen","id":"ekran"}]}`)
	before, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	book := `{"templates":{"yeni":{"title":"Yeni sürümün şablonu","period":"7d","sections":[{"kind":"batch-daily","view":"sparkline"}]}},"schedules":{}}`
	if err := os.WriteFile(filepath.Join(dir, mailFile), []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	captureLog(t, func() { s, _ = mailStore(t, dir) })
	s.ShareLinks = true
	if got := setAside(dir, fileName); len(got) != 0 {
		t.Errorf("one unknown view set aside pages.json: %q", got)
	}
	if got := setAside(dir, mailFile); len(got) != 1 {
		t.Errorf("mail.json is not set aside: %q", got)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, fileName)); string(after) != string(before) {
		t.Errorf("pages.json changed:\n%s\n%s", before, after)
	}
	f := s.snapshot()
	if page, ok := f.Pages["exec"]; !ok || len(page.Widgets) != 1 || len(f.Screens) != 1 || len(f.Shares) != 1 || !s.editable {
		t.Errorf("pages, screens or shares are gone with the template: %+v", f)
	}
	if rec := public(s, views, http.MethodGet, "meta", link.Token); rec.Code != http.StatusOK {
		t.Errorf("the share link stopped working: %d", rec.Code)
	}
	if got := getMail(t, s); len(got.Templates) != len(mail.BuiltinIDs) || !s.mailEditable {
		t.Errorf("mail after the bad file: %+v, editable %t", got.Templates, s.mailEditable)
	}
}
