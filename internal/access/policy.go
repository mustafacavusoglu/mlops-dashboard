package access

import (
	"fmt"
	"regexp"

	"monitor/internal/yamlsafe"
)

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
