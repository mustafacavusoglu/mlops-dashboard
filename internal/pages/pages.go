// Package pages keeps what editors changed on the built-in manager pages:
// the widgets a page shows and the roles whose menu lists it. It is kept in
// pages.json in REPORT_DATA_DIR, the app's own volume; without that directory
// editing is off and every page is the built-in one.
//
// PUT and DELETE on /api/pages/<id> are the app's only inbound writes. They
// change this file and nothing else: no request reaches the cluster or any
// other system through them. Which pages a role sees is how the UI is
// organised, not a data boundary: every manager page reads the same API
// routes, whose own role rules decide what is sent.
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

// shownTo are the roles a page can be listed for; editors see every page.
var shownTo = []string{access.RoleManager, access.RoleViewer}

// Page is one edited page. Widgets is nil when only the roles were changed:
// the page then shows its built-in widgets.
type Page struct {
	Widgets []screens.Widget `json:"widgets,omitempty"`
	Roles   []string         `json:"roles"`
}

type file struct {
	Version int             `json:"version"`
	Pages   map[string]Page `json:"pages"`
}

// put is the body of PUT /api/pages/<id>; roles must be sent, [] included.
type put struct {
	Widgets []screens.Widget `json:"widgets"`
	Roles   *[]string        `json:"roles"`
}

func check(p Page) error {
	if p.Roles == nil {
		return errors.New("roles must be given ([] for editors only)")
	}
	for i, role := range p.Roles {
		if !slices.Contains(shownTo, role) || slices.Contains(p.Roles[:i], role) {
			return fmt.Errorf("roles: %.20q is not manager or viewer, or is listed twice", role)
		}
	}
	if p.Widgets != nil {
		return screens.CheckWidgets(p.Widgets)
	}
	return nil
}

// decode reads pages.json strictly: one bad entry refuses the whole file.
func decode(data []byte) (map[string]Page, error) {
	var f file
	if err := screens.Strict(data, &f); err != nil {
		return nil, err
	}
	if f.Version != 1 {
		return nil, fmt.Errorf("version must be 1, got %d", f.Version)
	}
	for id, page := range f.Pages {
		if !slices.Contains(ids, id) {
			return nil, fmt.Errorf("unknown page %.40q", id)
		}
		if err := check(page); err != nil {
			return nil, fmt.Errorf("page %s: %w", id, err)
		}
	}
	if f.Pages == nil {
		f.Pages = map[string]Page{}
	}
	return f.Pages, nil
}

// Store holds the edited pages in memory and in dir/pages.json.
type Store struct {
	dir      string
	editable bool // set once by Open

	mu    sync.Mutex      // one write at a time, held across the file write
	read  sync.RWMutex    // guards pages only, so readers never wait for a disk write
	pages map[string]Page // replaced on a write, never changed
}

// Open reads dir/pages.json. An empty dir turns editing off. A file that is
// not valid is set aside as pages.json.bad-<unix> and every page starts as
// the built-in one; a file that cannot be read or set aside turns editing off
// until the next start, so it is never overwritten.
func Open(dir string) *Store {
	s := &Store{dir: dir, pages: map[string]Page{}}
	if dir == "" {
		return s
	}
	writable, err := datafile.Load(dir, fileName, maxFile, time.Now(), func(data []byte) error {
		pages, err := decode(data)
		if err == nil {
			s.pages = pages
		}
		return err
	})
	if err != nil {
		log.Printf("pages: %v", err)
	}
	s.editable = writable
	return s
}

// answer is GET /api/pages for a role. An editor gets every page with its
// roles; anyone else only the pages listed for their role, without roles.
func (s *Store) answer(role string) map[string]any {
	s.read.RLock()
	pages := s.pages
	s.read.RUnlock()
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
	return map[string]any{"editable": s.editable, "pages": out}
}

var errTooLarge = errors.New("too large")

// write puts page in place of id's (nil: back to the built-in page), in the
// file first and then in memory.
func (s *Store) write(id string, page *Page) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.pages)
	if page == nil {
		delete(next, id)
	} else {
		next[id] = *page
	}
	data, err := json.Marshal(file{Version: 1, Pages: next})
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
	s.pages = next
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

// Handler answers GET /api/pages and PUT and DELETE /api/pages/<id>. role
// gives the role of the user behind a request (access.Checker.Role).
func (s *Store) Handler(role func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/pages" {
			if webui.GetOnly(w, r) {
				webui.WriteJSON(w, r, s.answer(role(r)))
			}
			return
		}
		id, found := strings.CutPrefix(r.URL.Path, "/api/pages/")
		if !found {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPut && r.Method != http.MethodDelete {
			w.Header().Set("Allow", "PUT, DELETE")
			fail(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if role(r) != access.RoleEditor {
			fail(w, http.StatusForbidden, "Sayfaları yalnızca editörler düzenleyebilir.")
			return
		}
		if !sameOrigin(r) {
			fail(w, http.StatusForbidden, "İstek uygulamanın kendi sayfasından gelmedi.")
			return
		}
		if !slices.Contains(ids, id) {
			fail(w, http.StatusNotFound, "Böyle bir yönetici sayfası yok.")
			return
		}
		if !s.editable {
			fail(w, http.StatusConflict, "Düzenleme kapalı: rapor diski (REPORT_DATA_DIR) yok ya da okunamadı.")
			return
		}
		var page *Page
		if r.Method == http.MethodPut {
			if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
				fail(w, http.StatusUnsupportedMediaType, "Content-Type application/json olmalı.")
				return
			}
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					fail(w, http.StatusRequestEntityTooLarge, "İstek gövdesi çok büyük.")
				} else {
					fail(w, http.StatusBadRequest, "İstek gövdesi okunamadı.")
				}
				return
			}
			var body put
			err = screens.Strict(data, &body)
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
		if err := s.write(id, page); err != nil {
			if errors.Is(err, errTooLarge) {
				fail(w, http.StatusRequestEntityTooLarge, "Sayfa ayarları dosyası sınırı aşıyor.")
				return
			}
			log.Printf("pages: write %s: %v", id, err)
			fail(w, http.StatusInternalServerError, "Kaydedilemedi.")
			return
		}
		// the audit line: who, which page, what; never the body
		if page == nil {
			log.Printf("pages: audit: user %q reset page %s to the built-in one", access.User(r), id)
		} else {
			log.Printf("pages: audit: user %q saved page %s (%d widgets, roles %q)", access.User(r), id, len(page.Widgets), page.Roles)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
