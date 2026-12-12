package report

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"monitor/internal/datafile"
)

func TestMergeReplacesAnsweredMetricsAndKeepsTheRest(t *testing.T) {
	s := newState()
	s.merge("2026-12-01", Values{Rows: {"ornek-skor": 10}, Spend: {"sohbet": 2}}, false)
	s.merge("2026-12-01", Values{Rows: {"metin-analiz": 4}}, false)
	day := s.Days["2026-12-01"]
	if len(day[Rows]) != 1 || day[Rows]["metin-analiz"] != 4 || day[Spend]["sohbet"] != 2 {
		t.Fatalf("day = %v", day)
	}
}

// At the end of Thanos' retention a closed day comes back smaller (part of its
// samples are gone): its Thanos figures keep the larger value, LiteLLM's are replaced.
func TestAClosedDaysThanosFiguresOnlyGrow(t *testing.T) {
	s := newState()
	s.merge("2026-11-01", Values{Rows: {"ornek-skor": 100, "metin-analiz": 7}, Spend: {"sohbet": 2}}, true)
	s.merge("2026-11-01", Values{Rows: {"ornek-skor": 12}, Spend: {"sohbet": 1.5}}, true)
	day := s.Days["2026-11-01"]
	if day[Rows]["ornek-skor"] != 100 || day[Rows]["metin-analiz"] != 7 || day[Spend]["sohbet"] != 1.5 {
		t.Fatalf("closed day = %v", day)
	}
	s.merge("2026-12-11", Values{Rows: {"ornek-skor": 100}}, false)
	s.merge("2026-12-11", Values{Rows: {"ornek-skor": 12}}, false)
	if got := s.Days["2026-12-11"][Rows]["ornek-skor"]; got != 12 {
		t.Fatalf("today = %v", got)
	}
}

func TestRollUpSumsOldDaysIntoMonthsAndPrunes(t *testing.T) {
	s := newState()
	s.merge("2026-09-01", Values{Rows: {"ornek-skor": 1}}, false)
	s.merge("2026-09-30", Values{Rows: {"ornek-skor": 2, "metin-analiz": 5}}, false)
	s.merge("2026-10-01", Values{Rows: {"ornek-skor": 3}}, false)
	s.Months["2023-11"] = monthRecord{Values: Values{Spend: {"sohbet": 1}}, Days: 30}
	s.Months["2023-12"] = monthRecord{Values: Values{Spend: {"sohbet": 1}}, Days: 31}
	keepFrom, firstMonth := windows(time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC))
	if keepFrom != "2026-10-01" || firstMonth != "2024-01" {
		t.Fatalf("windows = %s %s", keepFrom, firstMonth)
	}
	s.rollUp(keepFrom, firstMonth)
	if len(s.Days) != 1 || s.Days["2026-10-01"] == nil {
		t.Fatalf("days = %v", s.Days)
	}
	sep := s.Months["2026-09"]
	if sep.Days != 2 || sep.Values[Rows]["ornek-skor"] != 3 || sep.Values[Rows]["metin-analiz"] != 5 {
		t.Fatalf("September = %+v", sep)
	}
	if _, ok := s.Months["2023-12"]; ok {
		t.Fatal("a month older than 36 months was kept")
	}
}

func TestCleanBoundsKeysAndValues(t *testing.T) {
	keys := map[string]float64{"": 1, "a\nb": 1, " pad": 1, "neg": -1, "nan": math.NaN(), "inf": math.Inf(1), strings.Repeat("x", maxKeyLen+1): 1}
	for i := range maxKeys + 10 {
		keys[fmt.Sprintf("m%03d", i)] = float64(i)
	}
	got := clean(Values{Rows: keys, "unknown": {"a": 1}, Spend: {"": 1}})
	if len(got) != 1 || len(got[Rows]) != maxKeys {
		t.Fatalf("metrics %d, rows %d", len(got), len(got[Rows]))
	}
	if _, ok := got[Rows]["m009"]; ok {
		t.Fatal("a smallest key was kept instead of a largest")
	}
}

func TestDecodeRefusesOnlyAFileItCannotRead(t *testing.T) {
	good := `{"version":1,"days":{"2026-12-10":{"rows":{"ornek-skor":3}}},"months":{"2026-09":{"values":{"spend":{"sohbet":1.5}},"days":30}}}`
	if _, err := decode([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"not JSON":       `{"version":1,"days":`,
		"wrong shape":    `{"version":1,"days":[],"months":{}}`,
		"version":        `{"version":2,"days":{},"months":{}}`,
		"trailing value": `{"version":1,"days":{},"months":{}} {}`,
		"too large":      strings.Repeat(" ", maxFile+1),
	} {
		if _, err := decode([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// One bad entry is dropped; the rest of the file is kept.
func TestDecodeDropsBadEntriesAndKeepsTheRest(t *testing.T) {
	s, err := decode([]byte(`{"version":1,"extra":1,
		"days":{"2026-13-10":{"rows":{"a":1}},"2026-12-10":{"rows":{"a\u0000":1,"ornek-skor":3},"cost":{"a":1},"spend":{"sohbet":-1}}},
		"months":{"2026-9":{"values":{},"days":1},"2026-08":{"values":{},"days":40},
			"2026-09":{"values":{"spend":{"sohbet":1.5,"":2}},"days":30},
			"2026-10":{"values":{"gpuAllocation":{"mean":1,"days":1.5},"rows":{"ornek-skor":4}},"days":31}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Days) != 1 || len(s.Days["2026-12-10"]) != 1 || s.Days["2026-12-10"][Rows]["ornek-skor"] != 3 || len(s.Days["2026-12-10"][Rows]) != 1 {
		t.Fatalf("days = %v", s.Days)
	}
	if len(s.Months) != 2 || s.Months["2026-09"].Values[Spend]["sohbet"] != 1.5 || len(s.Months["2026-09"].Values[Spend]) != 1 ||
		s.Months["2026-10"].Values[GPUAllocation] != nil || s.Months["2026-10"].Values[Rows]["ornek-skor"] != 4 {
		t.Fatalf("months = %v", s.Months)
	}
}

func TestACorruptFileIsSetAsideNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fileName)
	for _, at := range []string{"1", "5", "10"} {
		if err := os.WriteFile(path+".bad-"+at, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"days":{"surprise`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, writable, err := load(dir, time.Unix(1700000000, 0))
	if err == nil || !writable || len(s.Days) != 0 {
		t.Fatalf("load = %v %v %v", s, writable, err)
	}
	bad, _ := filepath.Glob(path + ".bad-*")
	slices.Sort(bad)
	if len(bad) != datafile.KeptBadFiles || !strings.HasSuffix(bad[0], ".bad-10") || !strings.HasSuffix(bad[1], ".bad-1700000000") || !strings.HasSuffix(bad[2], ".bad-5") {
		t.Fatalf("set-aside files = %v", bad)
	}
	if data, _ := os.ReadFile(bad[1]); !strings.Contains(string(data), "surprise") {
		t.Fatal("the corrupt file's content was lost")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("report.json is still in place")
	}
}

func TestLoadRemovesLeftoverTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".report.json-123.tmp", "other.tmp"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := load(dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != "other.tmp" {
		t.Fatalf("left = %v", entries)
	}
}

func TestRollUpKeepsTheLargestKeysOfAMonth(t *testing.T) {
	s := newState()
	keys := map[string]float64{}
	for i := range maxMonthKeys + 20 {
		keys[fmt.Sprintf("m%03d", i)] = float64(i + 1)
	}
	s.merge("2026-09-01", Values{Rows: keys}, true)
	s.rollUp(windows(time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)))
	rows := s.Months["2026-09"].Values[Rows]
	if len(rows) != maxMonthKeys || rows["m119"] != 120 || rows["m019"] != 0 {
		t.Fatalf("September rows: %d", len(rows))
	}
}

func TestSaveWritesOwnerOnlyAndLoadsBack(t *testing.T) {
	dir := t.TempDir()
	s := newState()
	s.merge("2026-12-10", Values{Tokens: {"ornek/sohbet/model-a": 42}}, false)
	data := []byte(`{"version":1,"days":{"2026-12-10":{"tokens":{"ornek/sohbet/model-a":42}}},"months":{}}`)
	if err := save(dir, data); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, fileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
	loaded, writable, err := load(dir, time.Now())
	if err != nil || !writable || loaded.Days["2026-12-10"][Tokens]["ornek/sohbet/model-a"] != 42 {
		t.Fatalf("load = %v %v %v", loaded, writable, err)
	}
	if err := save(dir, make([]byte, maxFile+1)); err == nil {
		t.Fatal("a file over the bound was written")
	}
}

// GPU figures are daily means: a closed day keeps the stored mean, a month is
// the mean of its days and remembers how many, and a stored file holds means only.
func TestAveragesAreMeansOfDays(t *testing.T) {
	s := newState()
	s.merge("2026-09-01", Values{GPUUtilization: {meanKey: 40}}, true)
	s.merge("2026-09-01", Values{GPUUtilization: {meanKey: 90}}, true)
	s.merge("2026-09-02", Values{GPUUtilization: {meanKey: 60}, GPUAllocation: {meanKey: 75}}, true)
	s.merge("2026-09-03", Values{Rows: {"ornek-skor": 1}}, true)
	s.merge("2026-12-11", Values{GPUUtilization: {meanKey: 10}}, false)
	s.merge("2026-12-11", Values{GPUUtilization: {meanKey: 20}}, false)
	if got := s.Days["2026-12-11"][GPUUtilization][meanKey]; got != 20 {
		t.Fatalf("today = %v", got)
	}
	s.rollUp(windows(time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)))
	sep := s.Months["2026-09"]
	if sep.Days != 3 || sep.Values[GPUUtilization][meanKey] != 50 || sep.Values[GPUUtilization][daysKey] != 2 ||
		sep.Values[GPUAllocation][meanKey] != 75 || sep.Values[GPUAllocation][daysKey] != 1 {
		t.Fatalf("September = %+v", sep)
	}
	for name, bad := range map[string]string{
		"no mean":       `{"version":1,"days":{"2026-12-10":{"gpuUtilization":{"x":1}}},"months":{}}`,
		"model key":     `{"version":1,"days":{"2026-12-10":{"gpuUtilization":{"mean":1,"ornek":2}}},"months":{}}`,
		"bad day count": `{"version":1,"days":{},"months":{"2026-09":{"values":{"gpuAllocation":{"mean":1,"days":1.5}},"days":3}}}`,
	} {
		if s, err := decode([]byte(bad)); err != nil || len(s.Days) != 0 || (len(s.Months) == 1 && len(s.Months["2026-09"].Values) != 0) {
			t.Errorf("%s was kept: %v %v", name, s, err)
		}
	}
	if _, err := decode([]byte(`{"version":1,"days":{"2026-12-10":{"gpuUtilization":{"mean":41.5}}},"months":{"2026-09":{"values":{"gpuUtilization":{"mean":50,"days":2}},"days":3}}}`)); err != nil {
		t.Fatal(err)
	}
}
