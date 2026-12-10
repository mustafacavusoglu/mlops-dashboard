// Package display holds the one rule for a name that a project team wrote
// (in values.yaml or in a CronWorkflow spec) and that the dashboard shows.
package display

import (
	"strings"
	"unicode"
)

// MaxName is the length in bytes of the longest name shown: that of a
// Kubernetes object, and more than any server, database or table name needs.
const MaxName = 253

// Showable reports whether a value can be shown exactly as the job gets it:
// at most max bytes, no space at either end, and made of visible characters
// only. Those are printable ASCII and the Latin letters with their accents
// (ç, ğ, ı, İ, ö, ş, ü). Control and format characters, line breaks, blank
// and invisible letters of other scripts and combining marks can make one
// name read as another, or forge a line where the value is logged.
func Showable(value string, max int) bool {
	visible := func(r rune) bool { return r >= 0x20 && r <= 0x7E || r < 0x250 && unicode.IsLetter(r) }
	return len(value) <= max && value == strings.TrimSpace(value) && !strings.ContainsFunc(value, func(r rune) bool { return !visible(r) })
}
