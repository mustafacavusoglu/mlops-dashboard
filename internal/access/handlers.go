package access

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"monitor/internal/webui"
)

// Role is the highest role of the user behind r (editor, manager, viewer), or
// "" when they may not open the app.
func (c *Checker) Role(r *http.Request) string {
	switch got := c.of(r); {
	case got.editor:
		return RoleEditor
	case got.manager:
		return RoleManager
	case got.viewer:
		return RoleViewer
	}
	return ""
}

// Editor reports whether the user behind r is an editor.
func (c *Checker) Editor(r *http.Request) bool { return c.of(r).editor }

// Groups returns the OpenShift groups of the user behind r, from the same
// cached answer as Role (no second question to OpenShift). It is nil when the
// groups are not known: no token, a failed lookup, or a policy that admits
// everyone as editors, where no lookup is made.
func (c *Checker) Groups(r *http.Request) []string { return slices.Clone(c.of(r).groups) }

func refuse(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// Guard lets only viewers, managers and editors reach next. It wraps the whole API, so
// no endpoint answers a user who is in neither list.
func (c *Checker) Guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !c.of(r).viewer {
			refuse(w, "Bu uygulamayı görme yetkiniz yok.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireEditor lets only editors reach next.
func (c *Checker) RequireEditor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !c.of(r).editor {
			refuse(w, "Bu sayfa yalnızca editör yetkisi olanlara açıktır.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Me answers GET /api/me: who the proxy says the user is, and their role. The
// UI shows or hides pages by it; what a role must not read is refused by
// Guard and RequireEditor on the server, not by the UI. It is the one route
// outside Guard, so a user without a role learns why: "signin" says signing
// in again will help, "retry" that OpenShift could not be asked just now.
func (c *Checker) Me() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !webui.GetOnly(w, r) {
			return
		}
		got := c.of(r)
		webui.WriteJSON(w, r, map[string]any{"user": User(r), "role": c.Role(r), "signin": got.expired, "retry": got.unknown})
	})
}

// User is the user name the login proxy passed (X-Forwarded-User), bounded
// and made valid UTF-8. It names the user in /api/me and in the audit log of
// page edits; it decides nothing.
func User(r *http.Request) string {
	user := r.Header.Get(userHeader)
	if len(user) > maxUserName {
		user = user[:maxUserName]
	}
	return strings.ToValidUTF8(user, "")
}
