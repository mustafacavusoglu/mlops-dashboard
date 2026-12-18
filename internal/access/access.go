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
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"monitor/internal/readonly"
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
