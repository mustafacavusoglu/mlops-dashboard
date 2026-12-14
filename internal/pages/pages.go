// Package pages keeps what editors changed on the built-in manager pages (the
// widgets a page shows and the roles whose menu lists it) and the screens
// editors published from the app. Both are kept in pages.json in
// REPORT_DATA_DIR, the app's own volume; without that directory editing is
// off and every page is the built-in one.
//
// PUT and DELETE on /api/pages/<id> and /api/pages/screens/<id> are the app's
// only inbound writes. They change this file and nothing else: no request
// reaches the cluster or any other system through them. Which pages a role
// sees is how the UI is organised, not a data boundary: every manager page
// reads the same API routes, whose own role rules decide what is sent. The
// one exception is a custom metric: its results go to a manager or viewer
// only when a screen they can see shows it (Metrics).
package pages

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"monitor/internal/access"
	"monitor/internal/datafile"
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

// Page is one edited page. Widgets is nil when only the roles were changed:
// the page then shows its built-in widgets.
type Page struct {
	Widgets []screens.Widget `json:"widgets,omitempty"`
	Roles   []string         `json:"roles"`
}

// Published is a screen an editor published from the app: the shared
// screen's shape (internal/screens) and the roles whose members see it.
// A manager or viewer sees it when its audience is manager and their role is
// in Roles or one of their OpenShift groups is in Groups; editors see all.
type Published struct {
	screens.Screen
	Roles []string `json:"roles,omitempty"`
}

func (p Published) shownTo(role string, groups []string) bool {
	if role == access.RoleEditor {
		return true
	}
	if p.Audience != "manager" {
		return false
	}
	if slices.Contains(p.Roles, role) {
		return true
	}
	return slices.ContainsFunc(groups, func(g string) bool { return slices.Contains(p.Groups, g) })
}

// metrics are the custom metric ids the screen's metric cards show.
func (p Published) metrics() []string {
	var out []string
	for _, w := range p.Widgets {
		if id, ok := w.Options["metric"].(string); ok && w.Widget == "metric" {
			out = append(out, id)
		}
	}
	return out
}

// file is pages.json. Screens came in 0.0.47 and may be absent, so the
// version stays 1.
type file struct {
	Version int                  `json:"version"`
	Pages   map[string]Page      `json:"pages"`
	Screens map[string]Published `json:"screens,omitempty"`
}

// put is the body of PUT /api/pages/<id>; roles must be sent, [] included.
type put struct {
	Widgets []screens.Widget `json:"widgets"`
	Roles   *[]string        `json:"roles"`
}

func checkRoles(roles []string) error {
	for i, role := range roles {
		if !slices.Contains(shownTo, role) || slices.Contains(roles[:i], role) {
			return fmt.Errorf("roles: %.20q is not manager or viewer, or is listed twice", role)
		}
	}
	return nil
}

func check(p Page) error {
	if p.Roles == nil {
		return errors.New("roles must be given ([] for editors only)")
	}
	if err := checkRoles(p.Roles); err != nil {
		return err
	}
	if p.Widgets != nil {
		return screens.CheckWidgets(p.Widgets)
	}
	return nil
}

// checkPublished applies the shared file's screen rules, and: the id is no
// page name, it replaces no page, and only a manager screen names roles or groups.
func checkPublished(p Published) error {
	switch {
	case slices.Contains(ids, p.ID) || slices.Contains(reserved, p.ID):
		return fmt.Errorf("id %q is a page of the app", p.ID)
	case p.Replaces != "":
		return errors.New("a published screen replaces no page")
	case p.Audience != "manager" && (len(p.Roles) > 0 || len(p.Groups) > 0):
		return errors.New("only a manager screen can name roles or groups; an mlops screen is for editors")
	case slices.ContainsFunc(p.Groups, func(g string) bool { return strings.HasPrefix(g, "system:") }):
		// OpenShift's virtual groups (system:authenticated…) hold every signed-in user: use the roles instead
		return errors.New(`a "system:" group holds every signed-in user; choose the roles instead`)
	}
	if err := checkRoles(p.Roles); err != nil {
		return err
	}
	return screens.CheckScreen(p.Screen)
}

// decode reads pages.json strictly: one bad entry refuses the whole file.
func decode(data []byte) (file, error) {
	var f file
	if err := screens.Strict(data, &f); err != nil {
		return f, err
	}
	if f.Version != 1 {
		return f, fmt.Errorf("version must be 1, got %d", f.Version)
	}
	for id, page := range f.Pages {
		if !slices.Contains(ids, id) {
			return f, fmt.Errorf("unknown page %.40q", id)
		}
		if err := check(page); err != nil {
			return f, fmt.Errorf("page %s: %w", id, err)
		}
	}
	if len(f.Screens) > maxPublished {
		return f, fmt.Errorf("at most %d published screens", maxPublished)
	}
	for id, screen := range f.Screens {
		if screen.ID != id {
			return f, fmt.Errorf("screen %.40q holds the id %.40q", id, screen.ID)
		}
		if err := checkPublished(screen); err != nil {
			return f, fmt.Errorf("screen %s: %w", id, err)
		}
	}
	if f.Pages == nil {
		f.Pages = map[string]Page{}
	}
	if f.Screens == nil {
		f.Screens = map[string]Published{}
	}
	return f, nil
}

// Store holds the edited pages in memory and in dir/pages.json.
type Store struct {
	dir      string
	editable bool // set once by Open

	mu   sync.Mutex   // one write at a time, held across the file write
	read sync.RWMutex // guards data only, so readers never wait for a disk write
	data file         // its maps are replaced on a write, never changed
}

// Open reads dir/pages.json. An empty dir turns editing off. A file that is
// not valid is set aside as pages.json.bad-<unix> and every page starts as
// the built-in one; a file that cannot be read or set aside turns editing off
// until the next start, so it is never overwritten.
func Open(dir string) *Store {
	s := &Store{dir: dir, data: file{Version: 1, Pages: map[string]Page{}, Screens: map[string]Published{}}}
	if dir == "" {
		return s
	}
	writable, err := datafile.Load(dir, fileName, maxFile, time.Now(), func(data []byte) error {
		f, err := decode(data)
		if err == nil {
			s.data = f
		}
		return err
	})
	if err != nil {
		log.Printf("pages: %v", err)
	}
	s.editable = writable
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
	return map[string]any{"editable": s.editable, "pages": out, "screens": s.visible(role, groups)}
}

var (
	errTooLarge = errors.New("too large")
	errTooMany  = errors.New("too many screens")
	errNotFound = errors.New("not found")
)

// write applies change to a copy of the data, then saves it in the file first
// and in memory after.
func (s *Store) write(change func(f *file) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.snapshot()
	next := file{Version: 1, Pages: maps.Clone(cur.Pages), Screens: maps.Clone(cur.Screens)}
	if err := change(&next); err != nil {
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if len(data) > maxFile {
		return errTooLarge
	}
	if err := datafile.Save(s.dir, fileName, maxFile, data); err != nil {
		return err
	}
	s.read.Lock()
	s.data = next
	s.read.Unlock()
	return nil
}

func fail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// sameOrigin reports whether a write comes from the app's own page: it
// carries csrfHeader, and the browser's Sec-Fetch-Site and Origin, when sent,
// name this site.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get(csrfHeader) != "1" {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.Host != r.Host {
			return false
		}
	}
	return true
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

// readBody reads a PUT body: JSON, at most maxBody bytes.
func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "Content-Type application/json olmalı.")
		return nil, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(w, http.StatusRequestEntityTooLarge, "İstek gövdesi çok büyük.")
		} else {
			fail(w, http.StatusBadRequest, "İstek gövdesi okunamadı.")
		}
		return nil, false
	}
	return data, true
}

// saved answers a write: 204, or why it failed.
func saved(w http.ResponseWriter, what string, err error) bool {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
		return true
	case errors.Is(err, errTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "Sayfa ayarları dosyası sınırı aşıyor.")
	case errors.Is(err, errTooMany):
		fail(w, http.StatusConflict, fmt.Sprintf("En çok %d ekran yayınlanabilir.", maxPublished))
	case errors.Is(err, errNotFound):
		fail(w, http.StatusNotFound, "Böyle bir yayınlanmış ekran yok.")
	default:
		log.Printf("pages: write %s: %v", what, err)
		fail(w, http.StatusInternalServerError, "Kaydedilemedi.")
	}
	return false
}

// writePage saves (data) or resets (nil) a manager page.
func (s *Store) writePage(w http.ResponseWriter, r *http.Request, id string, data []byte) {
	var page *Page
	if data != nil {
		var body put
		err := screens.Strict(data, &body)
		if err == nil {
			page = &Page{Widgets: body.Widgets}
			if body.Roles != nil {
				page.Roles = *body.Roles
			}
			err = check(*page)
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "Sayfa geçersiz: "+err.Error())
			return
		}
	}
	err := s.write(func(f *file) error {
		if page == nil {
			delete(f.Pages, id)
		} else {
			f.Pages[id] = *page
		}
		return nil
	})
	if !saved(w, id, err) {
		return
	}
	// the audit line: who, which page, what; never the body
	if page == nil {
		log.Printf("pages: audit: user %q reset page %s to the built-in one", access.User(r), id)
	} else {
		log.Printf("pages: audit: user %q saved page %s (%d widgets, roles %q)", access.User(r), id, len(page.Widgets), page.Roles)
	}
}

// writeScreen publishes (data) or unpublishes (nil) a screen.
func (s *Store) writeScreen(w http.ResponseWriter, r *http.Request, id string, data []byte, shared screens.Snapshot) {
	var screen *Published
	if data != nil {
		screen = &Published{}
		err := screens.Strict(data, screen)
		if err == nil && screen.ID != id {
			err = fmt.Errorf("id %.40q is not the one in the address", screen.ID)
		}
		if err == nil {
			err = checkPublished(*screen)
		}
		if err == nil && slices.ContainsFunc(shared.Screens, func(x screens.Screen) bool { return x.ID == id }) {
			err = fmt.Errorf("id %q is a screen of the shared file", id)
		}
		for _, metric := range screen.metrics() {
			if err == nil && !slices.ContainsFunc(shared.Metrics, func(m screens.Metric) bool { return m.ID == metric }) {
				err = fmt.Errorf("metric %.40q is not in the shared file", metric)
			}
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "Ekran geçersiz: "+err.Error())
			return
		}
	}
	err := s.write(func(f *file) error {
		_, exists := f.Screens[id]
		switch {
		case screen == nil && !exists:
			return errNotFound
		case screen == nil:
			delete(f.Screens, id)
		case !exists && len(f.Screens) >= maxPublished:
			return errTooMany
		default:
			f.Screens[id] = *screen
		}
		return nil
	})
	if !saved(w, "screen "+id, err) {
		return
	}
	// the audit line: who, which screen, what; never the body
	if screen == nil {
		log.Printf("pages: audit: user %q unpublished screen %s", access.User(r), id)
	} else {
		log.Printf("pages: audit: user %q published screen %s (%d widgets, roles %q, %d groups)", access.User(r), id, len(screen.Widgets), screen.Roles, len(screen.Groups))
	}
}
