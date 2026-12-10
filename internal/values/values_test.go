package values

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"monitor/internal/model"
)

// A values.yaml in the shape project teams write it. Every name is made up.
const example = `project:
  name: ornek-skor
  team: ORNEK
  user: svc_ornek
  description: Ornek Skor Modeli | svc_ornek
  enableCI: true
  authUsers:
  - KULLANICI1
  - KULLANICI2
  batchDeploys:
    - imageId: a1b2c3d4e5
      experimentId: 12ab
      runId: 1
      limit: 50000
      enabled: true
      cronExpression: 10 5 10 * *
      extraEmails:
        - biri@example.com

      inputDB:
        server: sqlprod01.ic.example
        database: OrnekAnaliz
        table: ORNEK_GIRDI_TABLOSU
        schema: dbo
      outputDB:
        server: sqldw02.ic.example
        database: ornek_skor_stg
        table: "ORNEK_SKOR"
        schema: "ORN"
    - imageId: v2
      cronExpression: "0  6 * * 1"
      inputDB:
        server: sqlprod01.ic.example
        database: Baska
        table: 2024
    - imageId: tablosuz
      cronExpression: 0 1 * * *
`

func TestParseKeepsOnlyTheTables(t *testing.T) {
	deploys, err := Parse([]byte(example))
	if err != nil || len(deploys) != 2 {
		t.Fatalf("deploys = %+v, %v", deploys, err)
	}
	first := deploys[0]
	if first.ImageID != "a1b2c3d4e5" || first.Cron != "10 5 10 * *" ||
		*first.Input != (model.TableRef{Server: "sqlprod01.ic.example", Database: "OrnekAnaliz", Schema: "dbo", Table: "ORNEK_GIRDI_TABLOSU"}) ||
		*first.Output != (model.TableRef{Server: "sqldw02.ic.example", Database: "ornek_skor_stg", Schema: "ORN", Table: "ORNEK_SKOR"}) {
		t.Fatalf("first = %+v in %+v out %+v", first, first.Input, first.Output)
	}
	// a table named by a number is still a name; the schedule is normalised; no output is no output
	if second := deploys[1]; second.Input.Table != "2024" || second.Cron != "0 6 * * 1" || second.Output != nil {
		t.Fatalf("second = %+v in %+v", second, second.Input)
	}

	for name, text := range map[string]string{
		"no project":         "other: 1\n",
		"deploys not a list": "project:\n  batchDeploys: nope\n",
		"project not a map":  "project: [a]\n",
		"empty":              "",
	} {
		if deploys, err := Parse([]byte(text)); len(deploys) != 0 || err != nil {
			t.Errorf("%s: %v, %v", name, deploys, err)
		}
	}
	// an entry of the wrong shape shows nothing (a template cannot read a table from it either)
	deploys, err = Parse([]byte("project:\n  batchDeploys:\n    - just text\n    - inputDB: [a, b]\n    - inputDB: {table: T}\n"))
	if err != nil || len(deploys) != 1 || deploys[0].Input.Table != "T" {
		t.Fatalf("wrong shapes: %+v, %v", deploys, err)
	}
	// a table is never left out silently: a file with a name that cannot be shown as it is, or with more
	// entries than are kept, is refused as a whole and reported as a project that could not be read
	entry := "    - inputDB:\n        table: t\n"
	for name, text := range map[string]string{
		"line break":        "project:\n  batchDeploys:\n    - inputDB:\n        server: \"a\\nb\"\n        table: T\n",
		"too long":          "project:\n  batchDeploys:\n    - inputDB:\n        table: " + strings.Repeat("x", maxText+1) + "\n",
		"space at the ends": "project:\n  batchDeploys:\n    - inputDB:\n        table: \"  T  \"\n",
		"list as a name":    "project:\n  batchDeploys:\n    - inputDB:\n        table: [a]\n",
		"mapping as a name": "project:\n  batchDeploys:\n    - outputDB:\n        server: {a: b}\n        table: T\n",
		"list as image id":  "project:\n  batchDeploys:\n    - imageId: [v1]\n      inputDB: {table: T}\n",
		"too many entries":  "project:\n  batchDeploys:\n" + strings.Repeat(entry, maxDeploys+1),
	} {
		if deploys, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s was read: %d deploys", name, len(deploys))
		}
	}
	if deploys, err := Parse([]byte("project:\n  batchDeploys:\n" + strings.Repeat(entry, maxDeploys))); err != nil || len(deploys) != maxDeploys {
		t.Errorf("%d entries: %d deploys, %v", maxDeploys, len(deploys), err)
	}
}

// The file is written by a project team: it must not be able to take the
// dashboard down, nor to show a table other than the one the job uses.
func TestParseReadsTheFileAsAStrangersFile(t *testing.T) {
	big := strings.Repeat("x", 200<<10)
	for name, text := range map[string]string{
		"alias fan-out":   "x: &x " + big + "\nproject:\n  batchDeploys: [" + strings.Repeat("*x,", 1000) + "]\n",
		"billion laughs":  "a: &a [x,x]\nb: &b [*a,*a]\nproject: [*b,*b]\n",
		"too large":       "project:\n  note: " + strings.Repeat("x", maxFile) + "\n",
		"too many values": "project:\n  list: [" + strings.Repeat("1,", maxNodes) + "]\n",
		"second document": "project: {}\n---\nproject: {}\n",
		"broken":          "project: [\n",
		// which of two equal keys counts differs between YAML readers
		"key twice":       "project:\n  batchDeploys:\n    - inputDB: {table: GERCEK}\n      inputDB: {table: SAHTE}\n",
		"key twice below": "project:\n  batchDeploys:\n    - inputDB: {table: GERCEK, table: SAHTE}\n",
	} {
		if deploys, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s was read: %d deploys", name, len(deploys))
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _ = Parse([]byte("x: &x " + big + "\ny: [" + strings.Repeat("*x,", 10000) + "]\n"))
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 16<<20 {
		t.Errorf("an alias fan-out allocated %d MiB", grew>>20)
	}

	// keys are read as the chart reads them: another case or a look-alike letter is another key
	deploys, err := Parse([]byte("project:\n  batchDeploys:\n    - inputDB:\n        table: GERCEK\n        schema: dbo\n        ſchema: sahte\n        Table: SAHTE\n      inputdb:\n        table: SAHTE\n      INPUTDB:\n        table: SAHTE\n"))
	if err != nil || len(deploys) != 1 || *deploys[0].Input != (model.TableRef{Schema: "dbo", Table: "GERCEK"}) {
		t.Fatalf("look-alike keys: %+v, %v", deploys, err)
	}

	// The chart reads the file with a YAML 1.1 reader. A file that shows one thing here and
	// gives the job another is refused, whether by accident (a name YAML takes for a number or
	// for yes/no) or on purpose (a key given by a tag, entries brought in by a merge key).
	deploy := func(body string) string { return "project:\n  batchDeploys:\n    - " + body + "\n" }
	for name, text := range map[string]string{
		"hex":            deploy("inputDB: {table: 0x1F}"),
		"octal":          deploy("inputDB: {table: 017}"),
		"yes":            deploy("inputDB: {server: yes, table: T}"),
		"on":             deploy("inputDB: {schema: on, table: T}"),
		"exponent":       deploy("inputDB: {database: 1e3, table: T}"),
		"underscore":     deploy("inputDB: {table: 2024_01}"),
		"large integer":  deploy("inputDB: {table: 12345678901234567890123}"),
		"infinity":       deploy("inputDB: {table: .inf}"),
		"octal id":       deploy("imageId: 0123\n      inputDB: {table: T}"),
		"tagged value":   deploy("inputDB: {table: !!binary R0VSQ0VL}"),
		"tagged key":     deploy("inputDB: {server: sahte-db, table: SAHTE}\n      !!binary aW5wdXREQg==: {server: gercek-db, table: GERCEK}"),
		"merge key":      deploy("inputDB: {table: GORUNEN}\n      <<: {outputDB: {server: prod, table: GIZLI}}"),
		"merge in table": deploy("inputDB:\n        table: GORUNEN\n        <<: {table: GIZLI}"),
	} {
		if deploys, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s was read: %+v", name, deploys)
		}
	}
	// in quotes, the same names are names; a plain number that prints as it is written is one too
	deploys, err = Parse([]byte(deploy("imageId: \"0123\"\n      cronExpression: 0 6 * * 1\n      inputDB: {server: \"yes\", database: \"1e3\", schema: '017', table: 2024}")))
	if err != nil || len(deploys) != 1 || deploys[0].ImageID != "0123" || deploys[0].Cron != "0 6 * * 1" ||
		*deploys[0].Input != (model.TableRef{Server: "yes", Database: "1e3", Schema: "017", Table: "2024"}) {
		t.Fatalf("quoted: %+v, %v", deploys, err)
	}

	// only visible characters are shown, and a name that has another one is not shown without it: the file
	// is refused. No control, format, blank or combining character, no letter of another script that looks
	// like nothing or like a Latin one. Turkish letters are letters.
	for _, hidden := range []rune{0x202E, 0x200B, 0x2028, 0x2029, 0x2066, 0xFEFF, 0x3164, 0xFFA0, 0x115F, 0x034F, 0xFE0F, 0x0338, 0x2800, 0x00A0, 0x00AD, 0xFF41, 0x0430} {
		if deploys, err := Parse([]byte("project:\n  batchDeploys:\n    - inputDB:\n        server: \"sql" + string(hidden) + "prod\"\n        table: T\n")); err == nil {
			t.Errorf("%U was read: %+v", hidden, deploys)
		}
	}
	deploys, err = Parse([]byte(deploy("inputDB: {server: 'SQLPROD01\\ANALIZ,1433', database: \"Müşteri Şube\", schema: \"[dbo]\", table: \"İL_ÇIĞ_ğüışöç\"}")))
	if err != nil || len(deploys) != 1 || *deploys[0].Input != (model.TableRef{Server: `SQLPROD01\ANALIZ,1433`, Database: "Müşteri Şube", Schema: "[dbo]", Table: "İL_ÇIĞ_ğüışöç"}) {
		t.Fatalf("Turkish and SQL Server names: %+v, %v", deploys, err)
	}
	// what the page shows is text: markup stays markup-looking text, nothing here interprets it
	deploys, _ = Parse([]byte("project:\n  batchDeploys:\n    - inputDB:\n        table: \"<img src=x onerror=alert(1)>\"\n"))
	if len(deploys) != 1 || deploys[0].Input.Table != "<img src=x onerror=alert(1)>" {
		t.Fatalf("markup: %+v", deploys)
	}
}

func TestRepoURLTakesOnlyAPlainName(t *testing.T) {
	const template = "https://dev.azure.com/ORG/PROJECT/_git/{namespace}"
	if got, ok := RepoURL(template, model.Project{Key: "ORNEK_SKOR", Namespace: "ornek-skor"}); !ok || got != "https://dev.azure.com/ORG/PROJECT/_git/ornek-skor" {
		t.Fatal(got, ok)
	}
	if got, ok := RepoURL("https://dev.azure.com/ORG/PROJECT/_git/{project}-values", model.Project{Key: "ORNEK_SKOR", Namespace: "x"}); !ok || got != "https://dev.azure.com/ORG/PROJECT/_git/ORNEK_SKOR-values" {
		t.Fatal(got, ok)
	}
	for _, key := range []string{"../../other/_git/x?y#z", "other/evil", `..\..\OtherColl`, "a b", "a;b", "a@b", "a:b", "a%2Fb", "%2e%2e", "..", ".", ".git", "", "a\nb", "ａ", strings.Repeat("a", 129)} {
		if got, ok := RepoURL("https://dev.azure.com/ORG/PROJECT/_git/{project}", model.Project{Key: key, Namespace: "n"}); ok {
			t.Errorf("key %q became %s", key, got)
		}
		// a key that is not used by the template does not matter
		if _, ok := RepoURL(template, model.Project{Key: key, Namespace: "n"}); !ok {
			t.Errorf("key %q stopped a template without {project}", key)
		}
	}
}

func source(t *testing.T, projects []model.Project, file File) *Source {
	t.Helper()
	return NewSource(file, "https://dev.azure.com/ORG/PROJECT/_git/{namespace}", "/Projects/MainProject/values.yaml", time.Minute, func() []model.Project { return projects })
}

func TestSourceReadsEachProjectAndJoinsByImage(t *testing.T) {
	projects := []model.Project{{Key: "ORNEK_SKOR", Namespace: "ornek-skor"}, {Key: "YOK", Namespace: "yok"}, {Key: "BOZUK", Namespace: "bozuk"}}
	fail := false
	var asked []string
	source := source(t, projects, func(_ context.Context, repoURL, path string) ([]byte, bool, error) {
		asked = append(asked, repoURL+path)
		switch {
		case strings.HasSuffix(repoURL, "/ornek-skor") && fail:
			return nil, false, errors.New("HTTP 500")
		case strings.HasSuffix(repoURL, "/ornek-skor"):
			return []byte(example), true, nil
		case strings.HasSuffix(repoURL, "/bozuk"):
			return []byte("project: [\n"), true, nil
		}
		return nil, false, nil // no such repository or file
	})
	source.refresh(context.Background())

	if len(asked) != 3 || asked[0] != "https://dev.azure.com/ORG/PROJECT/_git/ornek-skor/Projects/MainProject/values.yaml" {
		t.Fatalf("asked = %v", asked)
	}
	if health := source.Health(); health.State != model.StateReady || !strings.Contains(health.Error, "1 of 3") || !strings.Contains(health.Error, "bozuk") {
		t.Fatalf("health = %+v", health)
	}
	views := []model.CronWorkflow{
		{Namespace: "ornek-skor", Name: "aylik", Images: []model.ImageResult{{ImageID: "a1b2c3d4e5"}}}, // by image id
		{Namespace: "ornek-skor", Name: "haftalik", Schedules: []string{"0 6 * * 1"}},                  // by schedule
		{Namespace: "ornek-skor", Name: "baska", Images: []model.ImageResult{{ImageID: "x"}}},          // no match
		{Namespace: "yok", Name: "tek"},
		{Namespace: "baska-proje", Name: "aylik", Images: []model.ImageResult{{ImageID: "a1b2c3d4e5"}}, Schedules: []string{"10 5 10 * *"}}, // another namespace
	}
	source.Attach(views)
	if d := views[0].Data; len(d) != 1 || d[0].Output.Table != "ORNEK_SKOR" || d[0].Input.Server != "sqlprod01.ic.example" || d[0].Match != model.MatchImage || d[0].Stale {
		t.Fatalf("by image: %+v", d)
	}
	if d := views[1].Data; len(d) != 1 || d[0].Input.Database != "Baska" || d[0].Match != model.MatchSchedule {
		t.Fatalf("by schedule: %+v", d)
	}
	if len(views[2].Data) != 0 || len(views[3].Data) != 0 || len(views[4].Data) != 0 {
		t.Fatalf("no match %+v, no file %+v, another namespace %+v", views[2].Data, views[3].Data, views[4].Data)
	}

	// a project that cannot be read keeps what was read last, and says so
	fail = true
	source.refresh(context.Background())
	views[0].Data = nil
	source.Attach(views[:1])
	if d := views[0].Data; len(d) != 1 || !d[0].Stale {
		t.Fatalf("after a failed read: %+v", d)
	}
	// ... but not for ever
	source.mu.Lock()
	old := source.reads["ornek-skor"]
	old.at = old.at.Add(-maxStale - time.Minute)
	source.reads["ornek-skor"] = old
	source.mu.Unlock()
	source.refresh(context.Background())
	views[0].Data = nil
	source.Attach(views[:1])
	if len(views[0].Data) != 0 {
		t.Fatalf("a reading older than %s is still shown: %+v", maxStale, views[0].Data)
	}
}

func TestAttachIsBoundedAndSaysWhenItGuesses(t *testing.T) {
	projects := []model.Project{{Key: "P", Namespace: "p"}}
	// 50 deploys with one image id and one schedule: without a bound, each of them lands on every job
	many := "project:\n  batchDeploys:\n" + strings.Repeat("    - imageId: latest\n      cronExpression: 0 1 * * *\n      outputDB: {table: T}\n", maxDeploys)
	crowd := source(t, projects, func(context.Context, string, string) ([]byte, bool, error) { return []byte(many), true, nil })
	crowd.refresh(context.Background())
	views := make([]model.CronWorkflow, 200)
	for i := range views {
		views[i] = model.CronWorkflow{Namespace: "p", Images: []model.ImageResult{{ImageID: "latest"}}, Schedules: []string{"0 1 * * *"}}
	}
	crowd.Attach(views)
	for _, view := range views {
		if len(view.Data) != maxPerJob {
			t.Fatalf("a job got %d deploys", len(view.Data))
		}
	}

	// one image on two schedules: the schedule tells the deploys apart
	two := "project:\n  batchDeploys:\n    - {imageId: v1, cronExpression: 0 1 * * *, outputDB: {table: GUNLUK}}\n    - {imageId: v1, cronExpression: 0 2 * * 1, outputDB: {table: HAFTALIK}}\n"
	pair := source(t, projects, func(context.Context, string, string) ([]byte, bool, error) { return []byte(two), true, nil })
	pair.refresh(context.Background())
	jobs := []model.CronWorkflow{
		{Namespace: "p", Name: "haftalik", Images: []model.ImageResult{{ImageID: "v1"}}, Schedules: []string{"0 2 * * 1"}},
		{Namespace: "p", Name: "elle", Images: []model.ImageResult{{ImageID: "v1"}}, Schedules: []string{"5 5 * * *"}},
	}
	pair.Attach(jobs)
	if d := jobs[0].Data; len(d) != 1 || d[0].Output.Table != "HAFTALIK" || d[0].Match != model.MatchImage {
		t.Fatalf("image and schedule: %+v", d)
	}
	if d := jobs[1].Data; len(d) != 2 || d[0].Match != model.MatchImage {
		t.Fatalf("image only: %+v", d)
	}

	// one deploy and one CronWorkflow with nothing in common: attached, and marked as a guess
	single := source(t, projects, func(context.Context, string, string) ([]byte, bool, error) {
		return []byte("project:\n  batchDeploys:\n    - imageId: eski\n      outputDB:\n        table: T\n"), true, nil
	})
	single.refresh(context.Background())
	one := []model.CronWorkflow{{Namespace: "p", Name: "tek", Images: []model.ImageResult{{ImageID: "yeni"}}}}
	single.Attach(one)
	if d := one[0].Data; len(d) != 1 || d[0].Output.Table != "T" || d[0].Match != model.MatchOnly {
		t.Fatalf("single: %+v", d)
	}
}

func TestHealthNamesWhatWentWrong(t *testing.T) {
	projects := []model.Project{{Key: "A", Namespace: "a"}, {Key: "kotu/anahtar", Namespace: "b"}}
	// every repository answers "not found": that is a wrong address or token, not two projects without a file
	none := source(t, projects, func(context.Context, string, string) ([]byte, bool, error) { return nil, false, nil })
	none.refresh(context.Background())
	if health := none.Health(); health.State != model.StateDegraded || !strings.Contains(health.Error, "AZURE_VALUES_REPO_URL_TEMPLATE") {
		t.Fatalf("all missing: %+v", health)
	}
	// a key that cannot be a repository name is never asked for
	var asked []string
	byKey := NewSource(func(_ context.Context, repoURL, _ string) ([]byte, bool, error) {
		asked = append(asked, repoURL)
		return []byte(example), true, nil
	}, "https://dev.azure.com/ORG/PROJECT/_git/{project}", "/v.yaml", time.Minute, func() []model.Project { return projects })
	byKey.refresh(context.Background())
	if len(asked) != 1 || asked[0] != "https://dev.azure.com/ORG/PROJECT/_git/A" {
		t.Fatalf("asked = %q", asked)
	}
	if health := byKey.Health(); health.State != model.StateReady || !strings.Contains(health.Error, "1 of 2 projects could not be read: b") {
		t.Fatalf("bad key: %+v", health)
	}
}
