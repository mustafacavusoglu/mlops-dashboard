// Package yamlsafe reads small YAML files that someone else wrote. A file is
// parsed into nodes and never expanded: anchors and aliases are refused (one
// anchor with many aliases makes a small file enormous once expanded), the
// number of nodes is bounded, and only one document is read. Keys are matched
// exactly as written, so a file cannot show one key to its reader and another
// to this program.
package yamlsafe

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

// Node is one value of the file: a mapping, a list or a scalar.
type Node = yaml.Node

// Parse returns the root value of the one document in data; nil for an empty file.
func Parse(data []byte, maxBytes, maxNodes int) (*Node, error) {
	if len(data) > maxBytes {
		return nil, fmt.Errorf("the file is larger than %d KiB", maxBytes>>10)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document Node
	switch err := decoder.Decode(&document); {
	case errors.Is(err, io.EOF):
		return nil, nil
	case err != nil:
		return nil, errors.New("not valid YAML")
	}
	var second Node
	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		return nil, errors.New(`only one YAML document is read: remove the "---" line and what follows it`)
	}
	left := maxNodes
	if err := check(&document, &left); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 {
		return nil, nil
	}
	return document.Content[0], nil
}

func check(n *Node, left *int) error {
	if *left--; *left < 0 {
		return errors.New("the file has too many entries")
	}
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return errors.New("anchors and aliases (&name, *name) are not read")
	}
	for _, child := range n.Content {
		if err := check(child, left); err != nil {
			return err
		}
	}
	return nil
}

// Map returns the entries of a mapping by key, exactly as the keys are
// written; nil when n is not a mapping. A key written twice is an error:
// YAML readers do not agree on which of the two counts. So is a key that is
// not plain text: a tagged key (!!binary aW5wdXREQg==) is another key to one
// reader and "inputDB" to the next, and a merge key (<<) brings in entries
// that are not written here.
func Map(n *Node) (map[string]*Node, error) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	entries := make(map[string]*Node, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || key.Style&yaml.TaggedStyle != 0 {
			return nil, errors.New("a key is not plain text (a tag, a merge key, a number or a list as a key is not read)")
		}
		if _, twice := entries[key.Value]; twice {
			return nil, fmt.Errorf("the key %.40q is written twice", key.Value)
		}
		entries[key.Value] = n.Content[i+1]
	}
	return entries, nil
}

// List returns the items of a list; ok is false when n is not one.
func List(n *Node) (items []*Node, ok bool) {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil, false
	}
	return n.Content, true
}

// Text returns a scalar as it is written in the file (2024, yes and 0x1F stay
// "2024", "yes" and "0x1F"); ok is false when n is not a scalar or is null.
func Text(n *Node) (value string, ok bool) {
	if n == nil || n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return "", false
	}
	return n.Value, true
}

// IsText reports whether a scalar is text to YAML as well: written in quotes,
// or not something YAML reads as a number, a boolean or null.
func IsText(n *Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Tag == "!!str"
}
