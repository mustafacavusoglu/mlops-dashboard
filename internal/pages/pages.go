// Package pages keeps what editors changed on the built-in manager pages (the
// widgets a page shows and the roles whose menu lists it) and the screens
// editors published from the app. Both are kept in pages.json in
// REPORT_DATA_DIR, the app's own volume; without that directory editing is
// off and every page is the built-in one. The report e-mail templates and
// schedules (mail.go) are kept beside it in mail.json: a file of their own,
// so a mail entry this build refuses sets aside mail.json only, and pages.json
// stays what 0.0.51 reads. Share links of an environment other than the
// default one are kept in envs/<id>/shares.json (env.go), for the same reason.
//
// PUT and DELETE on /api/pages/<id> and /api/pages/screens/<id> (and the
// /api/mail writes) are the app's only inbound writes. They change these files
// and nothing else: no request
// reaches the cluster or any other system through them. Which pages a role
// sees is how the UI is organised, not a data boundary: every manager page
// reads the same API routes, whose own role rules decide what is sent. The
// one exception is a custom metric: its results go to a manager or viewer
// only when a screen they can see shows it (Metrics).
package pages

import (
	"crypto/cipher"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"monitor/internal/access"
	"monitor/internal/datafile"
	"monitor/internal/mail"
	"monitor/internal/screens"
	"monitor/internal/webui"
)

const (
	fileName = "pages.json"
	maxFile  = 256 << 10
	maxBody  = 64 << 10
	// csrfHeader must be sent with every write, with the value "1". A page of
	// another site cannot add it without a CORS preflight, which this server
	// never answers.
	csrfHeader = "X-MLOps-Monitor"
)

// ids are the built-in manager pages (web/src/exec/screens.ts).
var ids = []string{"exec", "exec-usage", "exec-capacity", "exec-inventory", "exec-teams"}

// reserved are the other page names of the web UI's route (web/src/lib/pages.ts):
// a published screen cannot take one, nor a manager page's id.
var reserved = []string{"overview", "llm", "ml", "custom", "batch", "projects", "litellm", "litellm-keys", "litellm-models",
	"litellm-teams", "litellm-users", "litellm-tags", "exec-reliability", "exec-batch", "exec-model", "screen"}

// maxPublished is as many screens as the shared file may hold.
const maxPublished = 50

// shownTo are the roles a page can be listed for; editors see every page.
var shownTo = []string{access.RoleManager, access.RoleViewer}

// Store holds the edited pages in memory and in dir/pages.json.
type Store struct {
	dir      string
	editable bool // set once by Open
	// ShareLinks turns share links on (SHARE_LINKS); set it before serving.
	// Off, every share route answers 404 and /api/pages does not offer them.
	ShareLinks bool
	// aead seals new links' tokens so editors can show them again (UseShareKey); nil: off.
	aead cipher.AEAD
	// mail makes and sends report e-mail (UseMail); nil: MAIL_ENABLED off,
	// every /api/mail route is 404 and RunMail returns at once.
	mail         *mail.Service
	mailEditable bool       // mail.json can be written; set once by UseMail
	mailMu       sync.Mutex // guards the two maps below
	// manual is when each schedule was last sent by hand in the last minute
	// (one per schedule, maxManual in all; older entries are dropped);
	// tries counts the failed attempts of each schedule's current slot.
	manual map[string]time.Time
	tries  map[string]attempt

	// envs are the environments in config order and defaultEnv the default
	// one's id (UseEnvironments; set once before serving). Without them there
	// is one environment, "".
	envs       []Env
	defaultEnv string
	unlisted   []string // envs/<id> directories of environments no longer listed, sorted

	// ponytail: one write lock for every file, so a page write waits for a
	// mail write; writes are rare and small.
	mu       sync.Mutex           // one write at a time, any file, held across the file write
	read     sync.RWMutex         // guards data, mailBook and remote only, so readers never wait for a disk write
	data     file                 // pages.json; its maps are replaced on a write, never changed
	mailBook mail.Book            // mail.json; likewise
	remote   map[string]*envLinks // the other environments' links by id; an entry is replaced on a write
}

// Open reads dir/pages.json. An empty dir turns editing off. A file that is
// not valid is set aside as pages.json.bad-<unix> and every page starts as
// the built-in one; a file that cannot be read or set aside turns editing off
// until the next start, so it is never overwritten. Expired share links are
// dropped; the file loses them on its next write. mail.json is read the same
// way on its own, by UseMail (openMail), and only with mail on: either file
// can be set aside or turn its own writes off without the other.
func Open(dir string) *Store {
	s := &Store{dir: dir, data: file{Version: 1, Pages: map[string]Page{}, Screens: map[string]Published{}, Shares: map[string]Share{}}}
	if dir == "" {
		return s
	}
	var legacy json.RawMessage
	writable, err := datafile.Load(dir, fileName, maxFile, time.Now(), func(data []byte) error {
		f, err := decode(data)
		if err == nil {
			now := time.Now()
			maps.DeleteFunc(f.Shares, func(_ string, sh Share) bool { return sh.expired(now) })
			legacy, f.Legacy = f.Legacy, nil
			s.data = f
		}
		return err
	})
	if err != nil {
		log.Printf("pages: %v", err)
	}
	s.editable = writable
	if writable && legacy != nil {
		s.moveMail(legacy)
	}
	return s
}

func (s *Store) snapshot() file {
	s.read.RLock()
	defer s.read.RUnlock()
	return s.data
}

// visible are the published screens a user sees, by id. A manager or viewer
// gets them without roles and groups.
func (s *Store) visible(role string, groups []string) []Published {
	out := []Published{} // [] not null in JSON
	for _, screen := range s.snapshot().Screens {
		if !screen.shownTo(role, groups) {
			continue
		}
		if role != access.RoleEditor {
			screen.Roles, screen.Groups = nil, nil
		}
		out = append(out, screen)
	}
	slices.SortFunc(out, func(a, b Published) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Metrics are the ids of the custom metrics that the published screens a
// manager or viewer sees show: their results may be sent to them.
func (s *Store) Metrics(role string, groups []string) map[string]bool {
	out := map[string]bool{}
	for _, screen := range s.visible(role, groups) {
		for _, id := range screen.metrics() {
			out[id] = true
		}
	}
	return out
}

// answer is GET /api/pages for a user. An editor gets every page with its
// roles; anyone else only the pages listed for their role, without roles.
// Published screens follow Published.shownTo.
func (s *Store) answer(role string, groups []string) map[string]any {
	pages := s.snapshot().Pages
	out := map[string]any{}
	for _, id := range ids {
		page, edited := pages[id]
		if !edited {
			page = Page{Roles: shownTo}
		}
		switch {
		case role == access.RoleEditor:
			out[id] = page
		case role != "" && slices.Contains(page.Roles, role):
			out[id] = struct {
				Widgets []screens.Widget `json:"widgets,omitempty"`
			}{page.Widgets}
		}
	}
	answer := map[string]any{"editable": s.editable, "pages": out, "screens": s.visible(role, groups)}
	if s.ShareLinks && role == access.RoleEditor {
		answer["shareLinks"] = true // editors make the links
		answer["shareShowable"] = s.aead != nil
	}
	return answer
}

var (
	errTooLarge = errors.New("too large")
	errTooMany  = errors.New("too many screens")
	errNotFound = errors.New("not found")
	errNoShare  = errors.New("no such share link")
	errShares   = errors.New("too many share links")
	errEnvFile  = errors.New("the environment's links file cannot be written")
)

// write applies change to a copy of the data, then saves it in the file first
// and in memory after.
func (s *Store) write(change func(f *file) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writePages(change)
}

// writePages is write with s.mu held.
func (s *Store) writePages(change func(f *file) error) error {
	cur := s.snapshot()
	next := file{Version: 1, Pages: maps.Clone(cur.Pages), Screens: maps.Clone(cur.Screens), Shares: maps.Clone(cur.Shares)}
	if err := change(&next); err != nil {
		return err
	}
	if err := s.save(s.dir, fileName, next); err != nil {
		return err
	}
	s.read.Lock()
	s.data = next
	s.read.Unlock()
	return nil
}

// save writes v as dir/name (s.mu held): at most maxFile bytes.
func (s *Store) save(dir, name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > maxFile {
		return errTooLarge
	}
	return datafile.Save(dir, name, maxFile, data)
}

// Handler answers GET /api/pages and PUT and DELETE on /api/pages/<id> and
// /api/pages/screens/<id>. role and groups give the role and OpenShift groups
// of the user behind a request (access.Checker.Role and Groups); shared gives
// the shared screens file, whose screen ids a published one cannot take and
// whose metrics are the only ones it can show.
func (s *Store) Handler(role func(*http.Request) string, groups func(*http.Request) []string, shared func() screens.Snapshot) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/pages" {
			if webui.GetOnly(w, r) {
				webui.WriteJSON(w, r, s.answer(role(r), groups(r)))
			}
			return
		}
		id, found := strings.CutPrefix(r.URL.Path, "/api/pages/")
		if !found {
			http.NotFound(w, r)
			return
		}
		if id == "shares" || strings.HasPrefix(id, "shares/") {
			s.shares(w, r, role, strings.TrimPrefix(strings.TrimPrefix(id, "shares"), "/"))
			return
		}
		screenID, isScreen := strings.CutPrefix(id, "screens/")
		if r.Method != http.MethodPut && r.Method != http.MethodDelete {
			w.Header().Set("Allow", "PUT, DELETE")
			fail(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if role(r) != access.RoleEditor {
			fail(w, http.StatusForbidden, "Sayfaları ve ekranları yalnızca editörler düzenleyebilir.")
			return
		}
		if !sameOrigin(r) {
			fail(w, http.StatusForbidden, "İstek uygulamanın kendi sayfasından gelmedi.")
			return
		}
		if !isScreen && !slices.Contains(ids, id) {
			fail(w, http.StatusNotFound, "Böyle bir yönetici sayfası yok.")
			return
		}
		if !s.editable {
			fail(w, http.StatusConflict, "Düzenleme kapalı: rapor diski (REPORT_DATA_DIR) yok ya da okunamadı.")
			return
		}
		var data []byte
		if r.Method == http.MethodPut {
			var ok bool
			if data, ok = readBody(w, r); !ok {
				return
			}
		}
		if isScreen {
			s.writeScreen(w, r, screenID, data, shared())
		} else {
			s.writePage(w, r, id, data)
		}
	})
}

// shares answers the editors' routes of share links: GET /api/pages/shares
// (the list), POST /api/pages/shares (a new link, its token in the answer),
// GET /api/pages/shares/<id>/link (a sealed link shown again, reveal) and
// DELETE /api/pages/shares/<id> (revoke); share_edit.go has their work.
// Writes have the guards of every other write; every route is 404 when links are off.
func (s *Store) shares(w http.ResponseWriter, r *http.Request, role func(*http.Request) string, id string) {
	if !s.ShareLinks {
		http.NotFound(w, r)
		return
	}
	id, reveal := strings.CutSuffix(id, "/link")
	allowed := []string{http.MethodGet, http.MethodPost}
	switch {
	case reveal:
		allowed = []string{http.MethodGet}
	case id != "":
		allowed = []string{http.MethodDelete}
	}
	if !slices.Contains(allowed, r.Method) {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if role(r) != access.RoleEditor {
		fail(w, http.StatusForbidden, "Paylaşım bağlantılarını yalnızca editörler yönetebilir.")
		return
	}
	if r.Method == http.MethodGet && !reveal {
		webui.WriteJSON(w, r, s.listShares(time.Now()))
		return
	}
	// the reveal is a GET but answers a secret: it takes the writes' guards
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "İstek uygulamanın kendi sayfasından gelmedi.")
		return
	}
	user := access.User(r)
	if !screens.Text(user, 0, maxUser) {
		user = "" // it is kept in the file, whose check would refuse it
	}
	switch {
	case reveal:
		// nothing is stored, so the audit line names whoever asked, quoted (control characters escaped)
		s.reveal(w, access.User(r), id)
	case !s.editable:
		fail(w, http.StatusConflict, "Düzenleme kapalı: rapor diski (REPORT_DATA_DIR) yok ya da okunamadı.")
	case r.Method == http.MethodDelete:
		s.revoke(w, user, id)
	default:
		s.createShare(w, r, user)
	}
}
