// Package access decides what a signed-in user may see, by the OpenShift
// groups the user is in:
//
//   - a viewer opens the app and sees the manager view;
//   - a manager sees what a viewer sees; the two differ only in which manager
//     pages the UI lists (internal/pages), which is not a data boundary;
//   - an editor also sees the MLOps view and the LiteLLM pages, and creates
//     and edits screens.
//
// Who is which is written in one small YAML file (see Policy), mounted from a
// ConfigMap and read again while the app runs.
//
// The login proxy has already signed the user in with OpenShift. It passes the
// user's access token (X-Forwarded-Access-Token), and OpenShift is asked with
// that token who the user is ("users/~"), which answers with the user's
// groups. The token is used for that one request and is never logged or kept.
package access

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"monitor/internal/readonly"
	"monitor/internal/webui"
	"monitor/internal/yamlsafe"
)

const (
	RoleEditor  = "editor"
	RoleManager = "manager"
	RoleViewer  = "viewer"

	// Everyone is the list entry that admits every signed-in user.
	Everyone = "*"

	tokenHeader = "X-Forwarded-Access-Token"
	userHeader  = "X-Forwarded-User"
	emailHeader = "X-Forwarded-Email"
	whoAmIPath  = "/apis/user.openshift.io/v1/users/~"

	cacheTTL    = time.Minute      // a change of group membership is seen within this
	failureTTL  = 10 * time.Second // a failed lookup is not repeated sooner, whoever asks
	maxCached   = 2000             // answers kept
	maxLookups  = 16               // questions put to OpenShift at the same time
	maxToken    = 4096
	maxUserName = 120
	maxGroups   = 100
	maxGroup    = 253
	maxKept     = 500 // group names kept per cached answer
	maxPolicy   = 64 << 10
	maxNodes    = 1000 // YAML values in the access file
	timeout     = 5 * time.Second
)

// Groups is one list of the policy: every signed-in user, or the members of
// the named groups. An empty list admits nobody.
type Groups struct {
	everyone bool
	names    map[string]bool
}

func newGroups(list []string) (Groups, error) {
	g := Groups{names: map[string]bool{}}
	if len(list) > maxGroups {
		return g, fmt.Errorf("at most %d groups", maxGroups)
	}
	for _, name := range list {
		name = strings.TrimSpace(name)
		switch {
		case name == Everyone:
			g.everyone = true
		case !ValidGroupName(name):
			return g, fmt.Errorf("group name %.40q is not valid", name)
		default:
			g.names[name] = true
		}
	}
	// "*" beside names would open the list to everyone while it reads as a short list
	if g.everyone && len(g.names) > 0 {
		return g, fmt.Errorf(`"*" (everyone) cannot be listed together with group names`)
	}
	return g, nil
}

// ValidGroupName reports whether name can be an OpenShift group name as
// written in a list: not empty, no spaces around it, at most 253 bytes, and no
// control or format character (an invisible one makes a name that matches no
// group, or reads as another). The screen file follows the same rule.
func ValidGroupName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && len(name) <= maxGroup &&
		!strings.ContainsFunc(name, func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) })
}

func (g Groups) admits(userGroups []string) bool {
	if g.everyone {
		return true
	}
	for _, name := range userGroups {
		if g.names[name] {
			return true
		}
	}
	return false
}

func (g Groups) String() string {
	if g.everyone {
		return "everyone"
	}
	names := make([]string, 0, len(g.names))
	for name := range g.names {
		names = append(names, name)
	}
	sort.Strings(names)
	return fmt.Sprintf("%q", names)
}

// Policy is the access file:
//
//	viewers:
//	  - risk ekibi
//	managers:
//	  - yonetim
//	editors:
//	  - mlops-team
//
// Each list holds OpenShift group names, written exactly as in OpenShift, or
// the single entry "*" for every signed-in user. managers may be left out. A
// user has the highest role a list gives them: editor, then manager, then
// viewer; nobody need be listed twice.
type Policy struct {
	viewers, managers, editors Groups
}

// starAlone lets "- *" be written without quotes: on its own, * starts a YAML
// alias. Only a list item that is nothing but the star, on one line, is
// taken: "- *x" and "- *#x" stay what YAML makes of them, an alias, which is
// refused.
var starAlone = regexp.MustCompile(`(?m)^([ \t]*-[ \t]+)\*([ \t]*(?:[ \t]#.*)?\r?)$`)

// ParsePolicy reads the access file. It is strict, because what it reads
// must be what a person reading the file sees: the keys "viewers" and
// "editors", and "managers" if wanted, each a list of text entries, in one
// document.
func ParsePolicy(data []byte) (Policy, error) {
	root, err := yamlsafe.Parse(starAlone.ReplaceAll(data, []byte(`${1}"*"${2}`)), maxPolicy, maxNodes)
	if err != nil {
		return Policy{}, err
	}
	file, err := yamlsafe.Map(root)
	if err != nil {
		return Policy{}, err
	}
	lists := map[string][]string{}
	for key, value := range file {
		if key != "viewers" && key != "managers" && key != "editors" {
			return Policy{}, fmt.Errorf(`unknown key %.40q: only "viewers", "managers" and "editors" (lower case) are read`, key)
		}
		items, ok := yamlsafe.List(value)
		if !ok {
			return Policy{}, fmt.Errorf(`%s must be a list ("- name" lines, or [] for nobody)`, key)
		}
		lists[key] = []string{}
		for _, item := range items {
			if !yamlsafe.IsText(item) {
				// YAML reads a bare 123, 0x1F, true or ~ as something other than text
				name, _ := yamlsafe.Text(item)
				return Policy{}, fmt.Errorf("%s: the entry %.40q is not read as text; write the group name in quotes", key, name)
			}
			lists[key] = append(lists[key], item.Value)
		}
	}
	if lists["viewers"] == nil || lists["editors"] == nil {
		return Policy{}, fmt.Errorf(`both "viewers" and "editors" must be listed (an empty list is written "[]")`)
	}
	viewers, err := newGroups(lists["viewers"])
	if err != nil {
		return Policy{}, fmt.Errorf("viewers: %w", err)
	}
	managers, err := newGroups(lists["managers"]) // absent: nobody
	if err != nil {
		return Policy{}, fmt.Errorf("managers: %w", err)
	}
	editors, err := newGroups(lists["editors"])
	if err != nil {
		return Policy{}, fmt.Errorf("editors: %w", err)
	}
	return Policy{viewers: viewers, managers: managers, editors: editors}, nil
}

func (p Policy) String() string {
	return fmt.Sprintf("viewers %s, managers %s, editors %s", p.viewers, p.managers, p.editors)
}

// Checker answers, for the user behind a request, whether they may open the
// app and whether they are an editor. A nil Checker admits nobody.
type Checker struct {
	url   string
	http  *http.Client
	slots chan struct{}

	mu      sync.Mutex
	policy  Policy
	version int    // counts policy changes, so an answer made under an old policy is not kept
	source  []byte // the access file as last read, to notice a change
	cache   map[[sha256.Size]byte]answer
	pending map[[sha256.Size]byte]chan struct{} // lookups under way, so one token is asked about once
}

// rights is what one user may do. viewer means "may open the app": it is set
// for managers and editors too. An editor may also do what a manager may.
// expired: the groups could not be read because the user's token is missing
// or no longer accepted; signing in again gives what they are due.
// unknown: OpenShift could not be asked just now; asking again later may.
// groups: the user's groups from the same lookup, bounded; nil when there was
// no lookup or it failed. The slice is never changed after it is stored.
type rights struct {
	viewer, manager, editor, expired, unknown bool
	groups                                    []string
}

type answer struct {
	rights
	expires time.Time
}

var errExpired = fmt.Errorf("HTTP 401")

// New returns a Checker. transport reaches the API server and trusts its CA
// but carries no credentials of its own: OpenShift is asked with the token of
// the user the question is about.
func New(apiHost string, transport http.RoundTripper, policy Policy) *Checker {
	return &Checker{
		url: strings.TrimRight(apiHost, "/") + whoAmIPath,
		// the token goes to the API server and nowhere it might point to
		http:    &http.Client{Timeout: timeout, Transport: readonly.Transport(transport), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		slots:   make(chan struct{}, maxLookups),
		policy:  policy,
		cache:   make(map[[sha256.Size]byte]answer),
		pending: make(map[[sha256.Size]byte]chan struct{}),
	}
}

// FromFile returns a Checker for the access file at path. An unreadable or
// invalid file is an error: the app must not start without knowing who may
// see it.
func FromFile(apiHost string, transport http.RoundTripper, path string) (*Checker, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the access file: %w", err)
	}
	policy, err := ParsePolicy(data)
	if err != nil {
		return nil, fmt.Errorf("access file %s: %w", path, err)
	}
	c := New(apiHost, transport, policy)
	c.source = data
	log.Printf("access: %s", policy)
	return c, nil
}

// Watch reads the access file again every interval, so a change to the
// ConfigMap takes effect without a restart. A file that became invalid is
// reported and the last valid policy stays.
func (c *Checker) Watch(ctx context.Context, path string, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.reload(path)
		}
	}
}

func (c *Checker) reload(path string) {
	data, err := os.ReadFile(path)
	c.mu.Lock()
	same := err == nil && string(data) == string(c.source)
	c.mu.Unlock()
	if same {
		return
	}
	if err != nil {
		log.Printf("access: the access file cannot be read, keeping the current policy: %v", err)
		return
	}
	policy, err := ParsePolicy(data)
	c.mu.Lock()
	c.source = data // an invalid file is reported once, not on every tick
	if err == nil {
		c.policy = policy
		c.version++
		clear(c.cache) // answers given under the old policy
	}
	c.mu.Unlock()
	if err != nil {
		log.Printf("access: the changed access file is not valid, keeping the current policy: %v", err)
		return
	}
	log.Printf("access: policy changed: %s", policy)
}

// of returns the rights of the user behind r. Without a usable token, or
// when OpenShift cannot be asked, the user has only what "*" gives everyone.
func (c *Checker) of(r *http.Request) rights {
	if c == nil {
		return rights{}
	}
	c.mu.Lock()
	policy, version := c.policy, c.version
	c.mu.Unlock()
	open := rights{viewer: policy.viewers.everyone || policy.managers.everyone || policy.editors.everyone,
		manager: policy.managers.everyone, editor: policy.editors.everyone}
	if open.editor {
		return open // nothing depends on the user's groups
	}
	token := r.Header.Get(tokenHeader)
	if token == "" || len(token) > maxToken {
		// a login made before the proxy passed tokens has none: signing in again gets one
		open.expired = true
		return open
	}
	key := sha256.Sum256([]byte(token))
	for {
		c.mu.Lock()
		if cached, found := c.cache[key]; found && time.Now().Before(cached.expires) {
			c.mu.Unlock()
			return cached.rights
		}
		wait, running := c.pending[key]
		if !running {
			c.pending[key] = make(chan struct{})
			c.mu.Unlock()
			break
		}
		c.mu.Unlock()
		select { // someone is already asking about this token: take their answer
		case <-wait:
		case <-r.Context().Done():
			open.unknown = true
			return open
		}
	}
	// whatever happens below, those waiting for this answer are let go
	defer func() {
		c.mu.Lock()
		close(c.pending[key])
		delete(c.pending, key)
		c.mu.Unlock()
	}()

	result, ttl := open, failureTTL
	groups, err := c.groups(r)
	switch {
	case err == errExpired:
		result.expired = true
	case err != nil:
		result.unknown = true
		log.Printf("access: cannot read the user's groups: %v", err) // never the token
	default:
		editor, manager := policy.editors.admits(groups), policy.managers.admits(groups)
		result, ttl = rights{viewer: editor || manager || policy.viewers.admits(groups), manager: manager, editor: editor, groups: keep(groups)}, cacheTTL
	}
	c.mu.Lock()
	if c.version != version {
		// the policy changed while OpenShift was being asked: this answer stands
		// for this request only, and the next one is judged by the new policy
		c.mu.Unlock()
		return result
	}
	if len(c.cache) >= maxCached {
		// make room without forgetting everyone: the expired first, then a quarter of the rest
		now := time.Now()
		for k, cached := range c.cache {
			if now.After(cached.expires) || len(c.cache) > maxCached*3/4 {
				delete(c.cache, k)
			}
		}
	}
	c.cache[key] = answer{rights: result, expires: time.Now().Add(ttl)}
	c.mu.Unlock()
	return result
}

// keep bounds the groups stored with a cached answer, so the cache cannot
// grow without limit whatever OpenShift sends.
func keep(groups []string) []string {
	kept := make([]string, 0, min(len(groups), maxKept))
	for _, name := range groups {
		if len(kept) == maxKept {
			break
		}
		if len(name) <= maxGroup {
			kept = append(kept, name)
		}
	}
	return kept
}

// groups asks OpenShift who the token's user is; the answer carries every
// group the user is in (the Group objects and the ones the login adds). The
// token must belong to the user the proxy signed in: a token of someone else,
// put into the header by the client, is refused.
func (c *Checker) groups(r *http.Request) ([]string, error) {
	// The answer serves every request that waits for it, so it must not end
	// because the request that happened to start it was abandoned.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), timeout)
	defer cancel()
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return nil, fmt.Errorf("too many lookups at once")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.Header.Get(tokenHeader))
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("connection failed") // the transport error may quote the request
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errExpired // the token is no longer valid
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var user struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Groups []string `json:"groups"`
	}
	if err := json.Unmarshal(body, &user); err != nil || user.Metadata.Name == "" {
		return nil, fmt.Errorf("unexpected response")
	}
	if !sameUser(user.Metadata.Name, r.Header.Get(emailHeader)) {
		return nil, fmt.Errorf("the token does not belong to the signed-in user (X-Forwarded-Email)")
	}
	return user.Groups, nil
}

// sameUser reports whether name (from OpenShift, for the token) is the user
// the proxy signed in. The proxy passes that user's name as X-Forwarded-Email,
// with "@cluster.local" added when the name has no "@".
func sameUser(name, email string) bool {
	return email != "" && (email == name || (!strings.Contains(name, "@") && email == name+"@cluster.local"))
}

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
