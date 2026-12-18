package mail

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// plain is the text/plain part: the same blocks as lines.
func plain(v view) string {
	var b strings.Builder
	fmt.Fprintf(&b, "MLOps Monitoring · %s\n%s (%s)\n", v.Title, v.Dates, v.PeriodText)
	item := func(format string, args ...any) { fmt.Fprintf(&b, "- "+format+"\n", args...) }
	for _, blk := range slices.Concat(v.Rows...) { // a pair left then right
		fmt.Fprintf(&b, "\n%s\n%s\n", strings.ToUpperSpecial(unicode.TurkishCase, blk.Title), strings.Repeat("-", len([]rune(blk.Title))))
		if blk.Empty != "" {
			fmt.Fprintf(&b, "%s\n", blk.Empty)
			continue
		}
		for _, t := range blk.Tiles {
			line := strings.TrimSpace(t.Value + " " + t.Unit)
			if t.Change != nil {
				line += " (" + t.Note + " " + t.Change.Text + ")"
			} else if t.Note != "" {
				line += " (" + t.Note + ")"
			}
			item("%s: %s", t.Label, line)
		}
		for _, c := range blk.Cards {
			item("%s: %s", c.Value, c.Text)
		}
		if blk.Chart != nil {
			for _, s := range blk.Chart.Side {
				item("%s: %s", s.Label, s.Value)
			}
		}
		for _, r := range blk.Ratios {
			if r.Note != "" {
				item("%s: %s (%s)", r.Label, r.Value, r.Note)
			} else {
				item("%s: %s", r.Label, r.Value)
			}
		}
		for _, bar := range blk.Bars {
			name := bar.Name
			if bar.Sub != "" {
				name += " (" + bar.Sub + ")"
			}
			if bar.Extra != "" {
				item("%s: %s · %s", name, bar.Value, bar.Extra)
			} else {
				item("%s: %s", name, bar.Value)
			}
		}
		if blk.Table != nil {
			for _, row := range blk.Table.Rows {
				cells := slices.Clone(row)
				for i := 1; i < len(cells) && i < len(blk.Table.Head); i++ {
					cells[i] = blk.Table.Head[i] + " " + cells[i]
				}
				item("%s", strings.Join(cells, " · "))
			}
		}
		for _, n := range blk.Notes {
			fmt.Fprintf(&b, "%s\n", n)
		}
	}
	fmt.Fprintf(&b, "\n%s tarihinde hazırlandı. Bu e-posta MLOps Monitoring tarafından otomatik gönderilmiştir; yanıtlamayın.\n", v.Generated)
	return b.String()
}
