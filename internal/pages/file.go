package pages

// pages.json: what it holds and the rules a strict read applies. Its schema
// is what 0.0.51 and 0.0.52 read; it must not gain a field (env.go keeps the
// other environments' links in files of their own).

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"monitor/internal/access"
	"monitor/internal/screens"
)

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
func (p Published) metrics() []string { return metricIDs(p.Widgets) }

// file is pages.json. Screens came in 0.0.47 and shares (share links, by the
// hex SHA-256 of the token) in 0.0.48; both may be absent, so the version
// stays 1. Legacy is read only: the "mail" object a build of 0.0.52 before
// mail.json kept here, moved to mail.json by Open (moveMail); a write never
// carries it.
type file struct {
	Version int                  `json:"version"`
	Pages   map[string]Page      `json:"pages"`
	Screens map[string]Published `json:"screens,omitempty"`
	Shares  map[string]Share     `json:"shares,omitempty"`
	Legacy  json.RawMessage      `json:"mail,omitempty"`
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
	if len(f.Shares) > maxShares {
		return f, fmt.Errorf("at most %d share links", maxShares)
	}
	for key, sh := range f.Shares {
		if !shareKey.MatchString(key) {
			return f, errors.New("a share link is not kept under a SHA-256 in hex")
		}
		if sh.Legacy != nil && sh.Targets == nil { // a 0.0.48 link: one target
			sh.Targets, sh.Legacy = []Target{*sh.Legacy}, nil
		}
		if sh.Layout == "" { // 0.0.48 links have none
			sh.Layout = layouts[0]
		}
		f.Shares[key] = sh
		if err := checkShare(sh); err != nil {
			return f, fmt.Errorf("share %s: %w", key[:shareIDLength], err)
		}
	}
	if f.Pages == nil {
		f.Pages = map[string]Page{}
	}
	if f.Screens == nil {
		f.Screens = map[string]Published{}
	}
	if f.Shares == nil {
		f.Shares = map[string]Share{}
	}
	return f, nil
}
