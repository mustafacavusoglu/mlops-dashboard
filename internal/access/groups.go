package access

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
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
