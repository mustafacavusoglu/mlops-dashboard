package mail

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Turkish number and date forms, as the web UI writes them (tr-TR).

// group writes a whole number with "." between thousands: 1.234.567.
func group(n int64) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return sign + s
}

// decimal writes v with places decimals after a comma, trailing zeros dropped: 12,4.
func decimal(v float64, places int) string {
	scale := math.Pow(10, float64(places))
	v = math.Round(v*scale) / scale
	whole, frac := math.Modf(math.Abs(v))
	out := group(int64(whole))
	if v < 0 {
		out = "-" + out
	}
	if places > 0 {
		digits := strings.TrimRight(fmt.Sprintf("%0*d", places, int64(math.Round(frac*scale))), "0")
		if digits != "" {
			out += "," + digits
		}
	}
	return out
}

// number: a count as is, one decimal below 10.
func number(v float64) string {
	if math.Abs(v) < 10 {
		return decimal(v, 1)
	}
	return group(int64(math.Round(v)))
}

// words writes a count in words: 850, 48,2 bin, 12,4 milyon, 1,2 milyar.
func words(n float64) string {
	scaled := func(v float64) string {
		if v < 100 {
			return decimal(v, 1)
		}
		return decimal(v, 0)
	}
	switch {
	case n < 999.5:
		return group(int64(math.Round(n)))
	case n < 999_500: // 999,5 bin and up round to 1.000 bin: "1 milyon"
		return scaled(n/1e3) + " bin"
	case n < 999_500_000:
		return scaled(n/1e6) + " milyon"
	}
	return scaled(n/1e9) + " milyar"
}

// money writes US dollars: $1.234,56.
func money(usd float64) string {
	cents := int64(math.Round(usd * 100))
	return fmt.Sprintf("$%s,%02d", group(cents/100), cents%100)
}

// percent writes a share: %12, %4,5.
func percent(v float64) string { return "%" + number(v) }

// seconds writes a duration in seconds: 850 ms, 1,2 sn.
func seconds(s float64) string {
	if s < 1 {
		return group(int64(math.Round(s*1000))) + " ms"
	}
	return decimal(s, 1) + " sn"
}

var (
	months   = []string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}
	weekdays = []string{"Pazar", "Pazartesi", "Salı", "Çarşamba", "Perşembe", "Cuma", "Cumartesi"}
	shortDay = []string{"Paz", "Pzt", "Sal", "Çar", "Per", "Cum", "Cmt"}
)

// day parses a report date (2006-01-02); a bad one is the zero time.
func day(date string) time.Time {
	t, _ := time.Parse("2006-01-02", date)
	return t
}

// longDate: 14 Aralık 2026.
func longDate(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()-1], t.Year())
}

// span writes a date range: 8–14 Aralık 2026, 28 Kasım – 4 Aralık 2026, or one day.
func span(from, to time.Time) string {
	switch {
	case from.Equal(to):
		return longDate(to)
	case from.Year() != to.Year():
		return longDate(from) + " – " + longDate(to)
	case from.Month() != to.Month():
		return fmt.Sprintf("%d %s – %s", from.Day(), months[from.Month()-1], longDate(to))
	}
	return fmt.Sprintf("%d–%s", from.Day(), longDate(to))
}

// dayLabel: 14 Aralık Pazartesi.
func dayLabel(t time.Time) string {
	return fmt.Sprintf("%d %s %s", t.Day(), months[t.Month()-1], weekdays[t.Weekday()])
}

// stamp: 15 Aralık 2026, 08:30.
func stamp(t time.Time) string { return longDate(t) + ", " + t.Format("15:04") }

// maxName is how many characters of a model, job or namespace name a mail
// shows: one long word would widen it past 640 px in a client that cannot
// break it (the app shows the whole name).
const maxName = 60

// clip writes s on one line (control characters as spaces, no bidi control:
// a name cannot open a line of the text part) and shortens it to at most n
// characters, the last one "…".
func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return dropUnsafe(r)
	}, s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// clipNames clips the names in b's tiles, bars and tables' first column, and
// the lines of cards and share bars, which may name a model, job or kind.
func clipNames(b *block) {
	for i := range b.Tiles {
		b.Tiles[i].Label = clip(b.Tiles[i].Label, maxName)
	}
	for i := range b.Bars {
		b.Bars[i].Name, b.Bars[i].Sub = clip(b.Bars[i].Name, maxName), clip(b.Bars[i].Sub, maxName)
	}
	if b.Table != nil {
		for _, row := range b.Table.Rows {
			row[0] = clip(row[0], maxName)
		}
	}
	for i := range b.Cards {
		b.Cards[i].Text = clip(b.Cards[i].Text, maxName+40)
	}
	for i := range b.Ratios {
		b.Ratios[i].Label = clip(b.Ratios[i].Label, maxName+20)
	}
}

// dropUnsafe drops control characters but line breaks and tabs, and bidi
// controls (a right-to-left override shows "gnp.exe" as "exe.png").
func dropUnsafe(r rune) rune {
	if r != '\n' && r != '\r' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
		return -1
	}
	return r
}
