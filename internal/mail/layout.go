package mail

import "slices"

// The mail's layout: the blocks in rows, so a mail is no longer than it must be.
//   - A run of two or more metric sections of the total view (of any
//     environments) becomes ONE block: their tiles in one row (up to four a
//     row, six in the wide layout), across the mail.
//   - Consecutive sections of the same width fill rows: two halves or, in the
//     wide layout, three thirds side by side (cells of one table, so Outlook's
//     Word engine keeps them). A row that cannot be filled takes the widest
//     width that fills it: two thirds left over are two halves; one third or
//     one half left over is drawn across the mail.
//   - A day chart of more than maxNarrowDays columns is never narrower than
//     half the wide mail: in the standard layout it is drawn across, a third
//     of it in the wide layout counts as a half.

// row is one line of the mail: one block across it, or two or three side by side.
type row []block

// maxNarrowDays: a day chart of more days has too thin bars in about 300 px.
const maxNarrowDays = 7

// Kinds of total a metric block of the total view shows; runs of them merge.
const (
	sumTotal  = "sum"
	meanTotal = "mean" // a GPU average
)

// layout merges runs of totals and fills the rows, in reading order: a row
// is left to right, which is also the order of the text part.
func layout(blocks []block, wide bool) []row {
	var rows []row
	merged := mergeTotals(blocks)
	for i := 0; i < len(merged); {
		n := fill(merged[i], wide)
		end := i + 1
		for end < len(merged) && fill(merged[end], wide) == n {
			end++
		}
		for chunk := range slices.Chunk(merged[i:end], n) {
			r := slices.Clone(chunk)
			for k := range r {
				r[k].Half, r[k].Wide = len(r) > 1, wide && len(r) == 1
			}
			rows = append(rows, r)
		}
		i = end
	}
	return rows
}

// fill is how many blocks like b fill a row: 1 (across), 2 (halves) or 3 (thirds).
func fill(b block, wide bool) int {
	n := b.want
	if !wide {
		n = min(n, 2) // CheckTemplate refuses a third in the standard layout
	}
	narrow := b.Chart == nil || len(b.Chart.Columns) <= maxNarrowDays
	switch {
	case n == 3 && !narrow:
		n = 2
	case n == 2 && !wide && !narrow:
		n = 1
	}
	return max(n, 1)
}

// mergeTotals puts each run of two or more total blocks, of any environments,
// into one block of their tiles, across the mail; a single total stays as it is.
func mergeTotals(blocks []block) []block {
	var out []block
	for i := 0; i < len(blocks); {
		end := i
		for end < len(blocks) && blocks[end].total != "" {
			end++
		}
		if end-i < 2 {
			out = append(out, blocks[i])
			i++
			continue
		}
		out = append(out, merge(blocks[i:end]))
		i = end
	}
	return out
}

// merge is one block of run's tiles, titled after what they are; coloured as
// they are when all are of one colour, plain otherwise. Of more than one
// environment it is mixed: each tile, not the title, names its own (render.go).
func merge(run []block) block {
	b := block{Title: "Dönem toplamları", Color: run[0].Color, env: run[0].env}
	kinds := map[string]bool{}
	for _, r := range run {
		for _, t := range r.Tiles {
			t.env = r.env
			b.Tiles = append(b.Tiles, t)
		}
		kinds[r.total] = true
		if r.Color != b.Color {
			b.Color = plainColors
		}
		b.mixed = b.mixed || r.env != b.env
	}
	switch {
	case kinds[sumTotal] && kinds[meanTotal]:
		b.Title = "Dönem toplamları ve ortalamaları"
	case kinds[meanTotal]:
		b.Title = "Dönem ortalamaları"
	}
	return b
}

// tileRows are a grid's rows: as few as hold four tiles a row (six across
// the wide mail), the tiles spread evenly (5: 3 and 2, 6: 3 and 3, 7: 4 and
// 3, 9: 3, 3 and 3; wide 7: 4 and 3, 8: 4 and 4).
func tileRows(tiles []tile, wide bool) [][]tile {
	per := map[bool]int{false: 4, true: 6}[wide]
	n := max(len(tiles), 1)
	lines := (n + per - 1) / per
	return slices.Collect(slices.Chunk(tiles, (n+lines-1)/lines))
}

// cardRows: highlights two a row across the mail, one a row in half of it.
func cardRows(cards []card, half bool) [][]card {
	if half {
		return slices.Collect(slices.Chunk(cards, 1))
	}
	return slices.Collect(slices.Chunk(cards, 2))
}
