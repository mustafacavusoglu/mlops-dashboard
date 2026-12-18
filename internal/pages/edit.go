package pages

// The editors' writes of manager pages and published screens, behind
// Store.Handler (pages.go, which holds their method and same-origin guards).

import (
	"fmt"
	"log"
	"net/http"
	"slices"

	"monitor/internal/access"
	"monitor/internal/screens"
)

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
	err := s.publish(id, screen)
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

// publish saves (screen) or unpublishes (nil) the screen id.
func (s *Store) publish(id string, screen *Published) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exists := s.snapshot().Screens[id]
	if screen == nil && exists {
		// the other environments' links go first (dropScreenLinks)
		if err := s.dropScreenLinks(id); err != nil {
			return err
		}
	}
	return s.writePages(func(f *file) error {
		switch {
		case screen == nil && !exists:
			return errNotFound
		case screen == nil:
			delete(f.Screens, id)
			// it leaves its links (a screen published again under the id is
			// another screen); a link left with no page goes too
			stripTarget(f.Shares, Target{Kind: "screen", ID: id})
		case !exists && len(f.Screens) >= maxPublished:
			return errTooMany
		default:
			f.Screens[id] = *screen
		}
		return nil
	})
}
