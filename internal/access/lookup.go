package access

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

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
