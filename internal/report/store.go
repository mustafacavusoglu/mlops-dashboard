package report

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// This file holds the only write of the app: report.json in REPORT_DATA_DIR,
// the directory of its own volume. Nothing else is written, here or anywhere.

const (
	fileName = "report.json"
	// maxFile bounds report.json, read and written.
	maxFile = 16 << 20
	// maxMonths is the number of months kept, the current one included.
	maxMonths = 36
	// keptMonthsOfDays: days are kept for the current month and the two before it.
	keptMonthsOfDays = 3
)

// state is what the report knows: the days of the last months and the sums of
// the months before. It is also the file's shape (version 1).
type state struct {
	Version int                    `json:"version"`
	Days    map[string]Values      `json:"days"`   // "2026-12-10"
	Months  map[string]monthRecord `json:"months"` // "2026-09"
}

type monthRecord struct {
	Values Values `json:"values"`
	Days   int    `json:"days"` // days that had data
}

func newState() *state {
	return &state{Version: 1, Days: map[string]Values{}, Months: map[string]monthRecord{}}
}

// growing are the metrics read from Thanos with increase(). Near the end of
// Thanos' retention a closed day is read over part of its samples and comes
// back smaller than it was; so on a closed day these figures only grow.
var growing = []string{Rows, Requests, Tokens}

// merge puts what the sources answered for one day in place of what was
// stored for it, metric by metric: a metric no source answered for keeps the
// stored figures. On a closed day (before today) a growing metric keeps, key
// by key, the larger of the stored and the answered figure, and an average
// keeps the stored mean: how many samples a new read covers is not known.
func (s *state) merge(day string, fetched Values, closed bool) {
	for metric, keys := range clean(fetched) {
		if s.Days[day] == nil {
			s.Days[day] = Values{}
		}
		if closed && s.Days[day][metric] != nil && slices.Contains(averages, metric) {
			continue
		}
		if old := s.Days[day][metric]; closed && old != nil && slices.Contains(growing, metric) {
			for key, value := range old {
				keys[key] = max(keys[key], value)
			}
			keys = clean(Values{metric: keys})[metric] // the union may pass maxKeys
		}
		s.Days[day][metric] = keys
	}
}

// rollUp sums the days before keepFrom into their months and deletes them, and
// drops the months before firstMonth. A month keeps maxMonthKeys keys per metric.
func (s *state) rollUp(keepFrom, firstMonth string) {
	sums := map[string]Values{}
	counts := map[string]int{}
	for day, values := range s.Days {
		if day >= keepFrom {
			continue
		}
		month := day[:7]
		if sums[month] == nil {
			sums[month] = Values{}
		}
		sums[month].addAll(values)
		counts[month]++
		delete(s.Days, day)
	}
	for month, values := range sums {
		record := s.Months[month]
		if record.Values == nil {
			record.Values = Values{}
		}
		for metric, keys := range clean(values.finish()) {
			// a month keeps its maxMonthKeys largest; the rest is dropped (a month shows maxNamed)
			for _, n := range top(keys, len(keys))[min(len(keys), maxMonthKeys):] {
				delete(keys, n.Name)
			}
			record.Values[metric] = keys
		}
		record.Days = max(record.Days, counts[month])
		s.Months[month] = record
	}
	for month := range s.Months {
		if month < firstMonth {
			delete(s.Months, month)
		}
	}
}

// windows gives, for a local date, the first day whose figures are kept as
// days and the first month kept at all.
func windows(today time.Time) (keepFrom, firstMonth string) {
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	return first.AddDate(0, -(keptMonthsOfDays - 1), 0).Format(dateLayout), first.AddDate(0, -(maxMonths - 1), 0).Format(monthLayout)
}

const (
	dateLayout  = "2006-01-02"
	monthLayout = "2006-01"
)

// decode reads a stored file. Only a file that is not JSON of this shape, has
// another version, is too large or has data after the value is refused. An
// entry that is not allowed (a bad date or month, an unknown metric, a bad key,
// value or day count) is dropped with one log line per kind of problem, never
// its value; the rest is kept.
func decode(data []byte) (*state, error) {
	if len(data) > maxFile {
		return nil, fmt.Errorf("larger than %d MiB", maxFile>>20)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	s := &state{}
	if err := decoder.Decode(s); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("data after the JSON value")
	}
	if s.Version != 1 {
		return nil, fmt.Errorf("version %d", s.Version)
	}
	dropped := map[string]int{}
	days, months := map[string]Values{}, map[string]monthRecord{}
	for day, values := range s.Days {
		if t, err := time.Parse(dateLayout, day); err != nil || t.Format(dateLayout) != day {
			dropped["a day with a bad date"]++
			continue
		}
		if values = sanitize(values, dropped); len(values) > 0 {
			days[day] = values
		}
	}
	for month, record := range s.Months {
		if t, err := time.Parse(monthLayout, month); err != nil || t.Format(monthLayout) != month {
			dropped["a month with a bad name"]++
			continue
		}
		if record.Days < 0 || record.Days > 31 {
			dropped["a month with a bad day count"]++
			continue
		}
		record.Values = sanitize(record.Values, dropped)
		months[month] = record
	}
	// the newest maxMonths months are kept
	names := slices.Sorted(maps.Keys(months))
	for _, month := range names[:max(0, len(names)-maxMonths)] {
		delete(months, month)
		dropped["a month beyond the kept months"]++
	}
	for _, kind := range slices.Sorted(maps.Keys(dropped)) {
		log.Printf("report: dropped from the stored file: %s (%d)", kind, dropped[kind])
	}
	s.Days, s.Months = days, months
	return s, nil
}

// keptBadFiles is how many report.json.bad-* files are kept, newest first.
const keptBadFiles = 3

// load reads dir/report.json. A missing file is an empty start. Leftover
// temporary files of an interrupted save are removed first. A file decode
// refuses is not used and never overwritten: it is renamed to
// report.json.bad-<unix> (of such files the keptBadFiles newest are kept)
// and the report starts empty. writable is false when the file is still in
// the way (it could not be read or set aside): then nothing is written until
// the next start.
func load(dir string, now time.Time) (s *state, writable bool, err error) {
	temps, _ := filepath.Glob(filepath.Join(dir, "."+fileName+"-*.tmp"))
	for _, name := range temps {
		if removeErr := os.Remove(name); removeErr != nil {
			log.Printf("report: %v", removeErr)
		}
	}
	path := filepath.Join(dir, fileName)
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return newState(), true, nil
	}
	if err != nil {
		return newState(), false, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFile+1))
	file.Close()
	if err != nil {
		return newState(), false, err
	}
	if s, err = decode(data); err == nil {
		return s, true, nil
	}
	log.Printf("report: %s is not a valid report file (%v); starting empty", path, err)
	bad := path + ".bad-" + strconv.FormatInt(now.Unix(), 10)
	if renameErr := os.Rename(path, bad); renameErr != nil {
		return newState(), false, fmt.Errorf("invalid file, and setting it aside failed: %w", renameErr)
	}
	old, _ := filepath.Glob(path + ".bad-*")
	slices.SortFunc(old, func(a, b string) int { return cmp.Compare(badTime(b), badTime(a)) })
	for _, name := range old[min(len(old), keptBadFiles):] {
		if removeErr := os.Remove(name); removeErr != nil {
			log.Printf("report: %v", removeErr)
		}
	}
	return newState(), true, fmt.Errorf("invalid file, set aside as %s: %w", filepath.Base(bad), err)
}

// badTime is the unix time in a report.json.bad-<unix> name (0 if none).
func badTime(name string) int64 {
	n, _ := strconv.ParseInt(name[strings.LastIndex(name, "-")+1:], 10, 64)
	return n
}

// save writes data as dir/report.json: a temporary file in the same directory
// (0600, created by os.CreateTemp), synced, then renamed over the old one, so
// a crash leaves the old file or the new one, never half of one.
func save(dir string, data []byte) error {
	if len(data) > maxFile {
		return fmt.Errorf("report is %d bytes, more than %d MiB", len(data), maxFile>>20)
	}
	temp, err := os.CreateTemp(dir, "."+fileName+"-*.tmp")
	if err != nil {
		return err
	}
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp.Name(), filepath.Join(dir, fileName))
	}
	if err != nil {
		_ = os.Remove(temp.Name())
	}
	return err
}
