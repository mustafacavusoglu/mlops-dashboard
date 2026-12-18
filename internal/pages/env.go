package pages

// Environments (0.0.53): one OpenShift cluster each, seen read-only. The
// pages, screens, share links and mail of every environment are kept here,
// but a share link is pinned to the environment it was made in, and a mail
// schedule names one. The default environment's links stay in pages.json,
// exactly as 0.0.52 keeps them; another environment's links are kept in
// envs/<id>/shares.json, a file 0.0.52 never reads: after a rollback they
// simply answer 404, and pages.json is still what 0.0.51 and 0.0.52 read.

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"monitor/internal/datafile"
	"monitor/internal/mail"
	"monitor/internal/screens"
)

// envSharesFile is a remote environment's links, in REPORT_DATA_DIR/envs/<id>.
const envSharesFile = "shares.json"

// Env is an environment as the pages need it: its id, name, and whether only
// editors may see it (no link and no mail is made for such an environment).
type Env struct {
	ID          string
	Name        string
	EditorsOnly bool
}

// envLinks are one remote environment's links (envs/<id>/shares.json).
type envLinks struct {
	writable bool             // the file can be written; set once by UseEnvironments
	shares   map[string]Share // replaced on a write, never changed; guarded by Store.read
}

// envFile is envs/<id>/shares.json: the share records of pages.json, nothing else.
type envFile struct {
	Version int              `json:"version"`
	Shares  map[string]Share `json:"shares"`
}

// decodeEnv reads envs/<id>/shares.json strictly: one bad link refuses the
// file. Unlike pages.json it has no 0.0.48 links to take in.
func decodeEnv(data []byte) (map[string]Share, error) {
	var f envFile
	if err := screens.Strict(data, &f); err != nil {
		return nil, err
	}
	if f.Version != 1 {
		return nil, fmt.Errorf("version must be 1, got %d", f.Version)
	}
	if len(f.Shares) > maxShares {
		return nil, fmt.Errorf("at most %d share links", maxShares)
	}
	for key, sh := range f.Shares {
		if !shareKey.MatchString(key) {
			return nil, errors.New("a share link is not kept under a SHA-256 in hex")
		}
		if err := checkShare(sh); err != nil {
			return nil, fmt.Errorf("share %s: %w", key[:shareIDLength], err)
		}
	}
	if f.Shares == nil {
		f.Shares = map[string]Share{}
	}
	return f.Shares, nil
}

// UseEnvironments names the environments (config order, the default one
// included) and the default one, whose links pages.json keeps, and reads the
// links of the others. Call it once, after Open and before serving. The links
// of an environment no longer listed (its envs/<id> directory is still there)
// are read too: they answer 404, but editors see them in the list and can
// revoke them before the id is listed again, perhaps for another cluster.
func (s *Store) UseEnvironments(envs []Env, defaultID string) {
	s.envs, s.defaultEnv = slices.Clone(envs), defaultID
	remote := map[string]*envLinks{}
	now := time.Now()
	for _, env := range envs {
		if env.ID != defaultID {
			remote[env.ID] = s.loadLinks(env.ID, now)
		}
	}
	s.unlisted = nil
	for _, id := range s.envDirs() {
		if _, listed := remote[id]; !listed && id != defaultID {
			s.unlisted = append(s.unlisted, id)
			remote[id] = s.loadLinks(id, now)
		}
	}
	s.read.Lock()
	s.remote = remote
	s.read.Unlock()
}

// loadLinks reads envs/<id>/shares.json, without its expired links.
func (s *Store) loadLinks(id string, now time.Time) *envLinks {
	links := &envLinks{shares: map[string]Share{}}
	if s.dir == "" {
		return links
	}
	dir, err := datafile.EnvDir(s.dir, id)
	if err == nil {
		links.writable, err = datafile.Load(dir, envSharesFile, maxFile, now, func(data []byte) error {
			shares, err := decodeEnv(data)
			if err == nil {
				maps.DeleteFunc(shares, func(_ string, sh Share) bool { return sh.expired(now) })
				links.shares = shares
			}
			return err
		})
	}
	if err != nil {
		log.Printf("pages: environment %q: %v", id, err)
	}
	return links
}

// envDirs are the names of the directories under envs/ that can be an
// environment's (sorted; a symbolic link or another name is none).
func (s *Store) envDirs() []string {
	if s.dir == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, "envs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("pages: environments' links: %v", err)
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() && mail.EnvironmentID.MatchString(entry.Name()) {
			out = append(out, entry.Name())
		}
	}
	return out
}

// env is the environment id, or false when it is not listed (UseEnvironments).
// Without environments only the default one ("") exists.
func (s *Store) env(id string) (Env, bool) {
	if len(s.envs) == 0 {
		return Env{ID: id}, id == s.defaultEnv
	}
	i := slices.IndexFunc(s.envs, func(e Env) bool { return e.ID == id })
	if i < 0 {
		return Env{}, false
	}
	return s.envs[i], true
}

// shareable reports whether links and mail may carry env's viewer data: it is
// listed and not for editors only.
func (s *Store) shareable(id string) bool {
	env, ok := s.env(id)
	return ok && !env.EditorsOnly
}

// queryEnv is the env query parameter of r, the default environment when it is
// absent or empty (as internal/environments reads it); false for an unknown id
// or a repeated parameter.
func (s *Store) queryEnv(r *http.Request) (string, bool) {
	values := r.URL.Query()["env"]
	switch {
	case len(values) > 1:
		return "", false
	case len(values) == 0 || values[0] == "":
		return s.defaultEnv, true
	}
	_, ok := s.env(values[0])
	return values[0], ok
}

// links are env's links (nil for an environment that has none).
func (s *Store) links(env string) map[string]Share {
	if env == s.defaultEnv {
		return s.snapshot().Shares
	}
	s.read.RLock()
	defer s.read.RUnlock()
	if links := s.remote[env]; links != nil {
		return links.shares
	}
	return nil
}

// envIDs are the environments that have links: the default one first, the
// other listed ones, then those no longer listed.
func (s *Store) envIDs() []string {
	ids := []string{s.defaultEnv}
	for _, e := range s.envs {
		if e.ID != s.defaultEnv {
			ids = append(ids, e.ID)
		}
	}
	return append(ids, s.unlisted...)
}

// allLinks calls fn for every link of every environment (envIDs), the
// default one first, until fn returns false.
func (s *Store) allLinks(fn func(env, key string, sh Share) bool) {
	for _, env := range s.envIDs() {
		for key, sh := range s.links(env) {
			if !fn(env, key, sh) {
				return
			}
		}
	}
}

// linkByKey is the link kept under key (a token's hash) and its environment.
func (s *Store) linkByKey(key string) (string, Share, bool) {
	for _, env := range s.envIDs() {
		if sh, found := s.links(env)[key]; found {
			return env, sh, true
		}
	}
	return "", Share{}, false
}

// findLink is the environment and key of the link whose short id is id.
func (s *Store) findLink(id string) (env, key string, sh Share, found bool) {
	s.allLinks(func(e, k string, link Share) bool {
		if k[:shareIDLength] == id {
			env, key, sh, found = e, k, link, true
		}
		return !found
	})
	return env, key, sh, found
}

// writeLinks applies change to a copy of env's links and saves them (s.mu
// held): in pages.json for the default environment, else in envs/<id>/shares.json.
func (s *Store) writeLinks(env string, change func(links map[string]Share) error) error {
	if env == s.defaultEnv {
		return s.writePages(func(f *file) error { return change(f.Shares) })
	}
	s.read.RLock()
	cur := s.remote[env]
	s.read.RUnlock()
	if cur == nil {
		return errNoShare
	}
	if !cur.writable {
		return errEnvFile
	}
	next := maps.Clone(cur.shares)
	if err := change(next); err != nil {
		return err
	}
	dir, err := datafile.EnvDir(s.dir, env)
	if err == nil {
		err = s.save(dir, envSharesFile, envFile{Version: 1, Shares: next})
	}
	if err != nil {
		return err
	}
	s.read.Lock()
	s.remote[env] = &envLinks{writable: true, shares: next}
	s.read.Unlock()
	return nil
}

// dropScreenLinks takes the unpublished screen id out of the remote
// environments' links (s.mu held), deleting a link left with no page; the
// default environment's links change with pages.json (writeScreen). They go
// first: a failure leaves the screen published, never a link that would open
// a screen published again under the id. That holds for environments no
// longer listed, for files no environment holds (dropUnlisted), and for one
// whose file could not be read, whose links would come back with it.
func (s *Store) dropScreenLinks(id string) error {
	gone := Target{Kind: "screen", ID: id}
	for _, env := range s.envIDs()[1:] {
		s.read.RLock()
		cur := s.remote[env]
		s.read.RUnlock()
		if cur != nil && !cur.writable {
			return errEnvFile
		}
		if !shown(s.links(env), gone) {
			continue
		}
		if err := s.writeLinks(env, func(links map[string]Share) error { stripTarget(links, gone); return nil }); err != nil {
			return err
		}
	}
	return s.dropUnlisted(gone)
}

// dropUnlisted takes gone out of the links files under envs/ that no remote
// environment holds in memory (s.mu held): the default one's, kept from a
// time it was remote, or every one without UseEnvironments. Read again
// later, their links must not open a screen published again under the id.
func (s *Store) dropUnlisted(gone Target) error {
	for _, id := range s.envDirs() {
		s.read.RLock()
		held := s.remote[id] != nil
		s.read.RUnlock()
		if held {
			continue
		}
		dir, err := datafile.EnvDir(s.dir, id)
		if err != nil {
			return err
		}
		var links map[string]Share
		writable, err := datafile.Load(dir, envSharesFile, maxFile, time.Now(), func(data []byte) (err error) {
			links, err = decodeEnv(data)
			return err
		})
		switch {
		case !writable:
			return cmp.Or(err, errEnvFile)
		case !shown(links, gone): // none, set aside as invalid, or not showing it
			continue
		}
		stripTarget(links, gone)
		if err := s.save(dir, envSharesFile, envFile{Version: 1, Shares: links}); err != nil {
			return err
		}
	}
	return nil
}

// stripTarget takes gone out of every link, deleting a link left with none.
func stripTarget(links map[string]Share, gone Target) {
	for key, sh := range links {
		if slices.Contains(sh.Targets, gone) {
			sh.Targets = slices.DeleteFunc(slices.Clone(sh.Targets), func(t Target) bool { return t == gone })
			links[key] = sh
		}
	}
	maps.DeleteFunc(links, func(_ string, sh Share) bool { return len(sh.Targets) == 0 })
}

// shown reports whether a link among links shows t.
func shown(links map[string]Share, t Target) bool {
	for _, sh := range links {
		if slices.Contains(sh.Targets, t) {
			return true
		}
	}
	return false
}
