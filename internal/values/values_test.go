package values

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"monitor/internal/display"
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

func TestParseKeepsTheProjectAndEveryDeploy(t *testing.T) {
	file, err := Parse([]byte(example))
	if err != nil || len(file.Deploys) != 3 {
		t.Fatalf("file = %+v, %v", file, err)
	}
	if file.Team != "ORNEK" || file.Name != "ornek-skor" || file.Description != "Ornek Skor Modeli | svc_ornek" {
		t.Fatalf("project = %q %q %q", file.Team, file.Name, file.Description)
	}
	first := file.Deploys[0]
	if first.ImageID != "a1b2c3d4e5" || first.ExperimentID != "12ab" || first.RunID != "1" || first.Limit != "50000" || first.Enabled == nil || !*first.Enabled || first.Cron != "10 5 10 * *" ||
		*first.Input != (model.TableRef{Server: "sqlprod01.ic.example", Database: "OrnekAnaliz", Schema: "dbo", Table: "ORNEK_GIRDI_TABLOSU"}) ||
		*first.Output != (model.TableRef{Server: "sqldw02.ic.example", Database: "ornek_skor_stg", Schema: "ORN", Table: "ORNEK_SKOR"}) {
		t.Fatalf("first = %+v in %+v out %+v", first, first.Input, first.Output)
	}
	// a table named by a number is still a name; the schedule is normalised; no output is no output
	if second := file.Deploys[1]; second.Input.Table != "2024" || second.Cron != "0 6 * * 1" || second.Output != nil || second.Enabled != nil {
		t.Fatalf("second = %+v in %+v", second, second.Input)
	}
	// an entry without tables is still an entry: the environment counts it
	if third := file.Deploys[2]; third.ImageID != "tablosuz" || third.Input != nil || third.Output != nil {
		t.Fatalf("third = %+v", third)
	}
	// users, e-mail addresses and the rest of the file are not kept
	if text := fmt.Sprintf("%+v", file); strings.Contains(text, "KULLANICI") || strings.Contains(text, "biri@example.com") {
		t.Fatalf("kept more than it reads: %s", text)
	}

	for name, text := range map[string]string{
		"no project": "other: 1\n",
		"empty":      "",
		"no deploys": "project:\n  team: ORNEK\n",
	} {
		if file, err := Parse([]byte(text)); len(file.Deploys) != 0 || err != nil {
			t.Errorf("%s: %+v, %v", name, file, err)
		}
	}
	// only a YAML boolean is one; "false" in quotes is text, which a template takes for true
	file, err = Parse([]byte("project:\n  batchDeploys:\n    - {enabled: false}\n    - {enabled: \"false\"}\n    - {enabled: TRUE}\n"))
	if err != nil || *file.Deploys[0].Enabled || file.Deploys[1].Enabled != nil || !*file.Deploys[2].Enabled {
		t.Fatalf("enabled: %+v, %v", file.Deploys, err)
	}
	// project text that cannot be shown as it is, is left empty; the file is still read
	file, err = Parse([]byte("project:\n  team: \"ORNEK\\u202e\"\n  name: [a]\n  description: |\n    iki\n    satir\n  batchDeploys:\n    - {imageId: v1}\n"))
	if err != nil || file.Team != "" || file.Name != "" || file.Description != "" || len(file.Deploys) != 1 {
		t.Fatalf("project text: %+v, %v", file, err)
	}
	if file, _ := Parse([]byte("project:\n  team: 017\n")); file.Team != "" {
		t.Fatalf("a team the chart reads as 15 was shown as %q", file.Team)
	}
	// a value is never left out silently: a file with a value of batchDeploys that cannot be shown as it is,
	// of the wrong shape, or with more entries than are kept, is refused as a whole
	entry := "    - inputDB:\n        table: t\n"
	for name, text := range map[string]string{
		"line break":         "project:\n  batchDeploys:\n    - inputDB:\n        server: \"a\\nb\"\n        table: T\n",
		"too long":           "project:\n  batchDeploys:\n    - inputDB:\n        table: " + strings.Repeat("x", display.MaxName+1) + "\n",
		"space at the ends":  "project:\n  batchDeploys:\n    - inputDB:\n        table: \"  T  \"\n",
		"list as a name":     "project:\n  batchDeploys:\n    - inputDB:\n        table: [a]\n",
		"mapping as a name":  "project:\n  batchDeploys:\n    - outputDB:\n        server: {a: b}\n        table: T\n",
		"list as image id":   "project:\n  batchDeploys:\n    - imageId: [v1]\n",
		"list as limit":      "project:\n  batchDeploys:\n    - limit: [1]\n",
		"too many entries":   "project:\n  batchDeploys:\n" + strings.Repeat(entry, maxDeploys+1),
		"deploys not a list": "project:\n  batchDeploys: nope\n",
		"deploys a mapping":  "project:\n  batchDeploys:\n    a: {imageId: v1}\n",
		"project not a map":  "project: [a]\n",
		"entry not a map":    "project:\n  batchDeploys:\n    - just text\n",
		"empty entry":        "project:\n  batchDeploys:\n    -\n",
		"table as a list":    "project:\n  batchDeploys:\n    - inputDB: [a, b]\n",
		"large number":       "project:\n  batchDeploys:\n    - limit: 12345678\n",
		"fraction":           "project:\n  batchDeploys:\n    - limit: 0.5\n",
	} {
		if file, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s was read: %d deploys", name, len(file.Deploys))
		}
	}
	if file, err := Parse([]byte("project:\n  batchDeploys:\n" + strings.Repeat(entry, maxDeploys))); err != nil || len(file.Deploys) != maxDeploys {
		t.Errorf("%d entries: %d deploys, %v", maxDeploys, len(file.Deploys), err)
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
		if deploys, err := parseDeploys([]byte(text)); err == nil {
			t.Errorf("%s was read: %d deploys", name, len(deploys))
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _ = parseDeploys([]byte("x: &x " + big + "\ny: [" + strings.Repeat("*x,", 10000) + "]\n"))
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 16<<20 {
		t.Errorf("an alias fan-out allocated %d MiB", grew>>20)
	}

	// keys are read as the chart reads them: another case or a look-alike letter is another key
	deploys, err := parseDeploys([]byte("project:\n  batchDeploys:\n    - inputDB:\n        table: GERCEK\n        schema: dbo\n        ſchema: sahte\n        Table: SAHTE\n      inputdb:\n        table: SAHTE\n      INPUTDB:\n        table: SAHTE\n"))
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
		if deploys, err := parseDeploys([]byte(text)); err == nil {
			t.Errorf("%s was read: %+v", name, deploys)
		}
	}
	// in quotes, the same names are names; a plain number that prints as it is written is one too
	deploys, err = parseDeploys([]byte(deploy("imageId: \"0123\"\n      cronExpression: 0 6 * * 1\n      inputDB: {server: \"yes\", database: \"1e3\", schema: '017', table: 2024}")))
	if err != nil || len(deploys) != 1 || deploys[0].ImageID != "0123" || deploys[0].Cron != "0 6 * * 1" ||
		*deploys[0].Input != (model.TableRef{Server: "yes", Database: "1e3", Schema: "017", Table: "2024"}) {
		t.Fatalf("quoted: %+v, %v", deploys, err)
	}

	// only visible characters are shown, and a name that has another one is not shown without it: the file
	// is refused. No control, format, blank or combining character, no letter of another script that looks
	// like nothing or like a Latin one. Turkish letters are letters.
	for _, hidden := range []rune{0x202E, 0x200B, 0x2028, 0x2029, 0x2066, 0xFEFF, 0x3164, 0xFFA0, 0x115F, 0x034F, 0xFE0F, 0x0338, 0x2800, 0x00A0, 0x00AD, 0xFF41, 0x0430} {
		if deploys, err := parseDeploys([]byte("project:\n  batchDeploys:\n    - inputDB:\n        server: \"sql" + string(hidden) + "prod\"\n        table: T\n")); err == nil {
			t.Errorf("%U was read: %+v", hidden, deploys)
		}
	}
	deploys, err = parseDeploys([]byte(deploy("inputDB: {server: 'SQLPROD01\\ANALIZ,1433', database: \"Müşteri Şube\", schema: \"[dbo]\", table: \"İL_ÇIĞ_ğüışöç\"}")))
	if err != nil || len(deploys) != 1 || *deploys[0].Input != (model.TableRef{Server: `SQLPROD01\ANALIZ,1433`, Database: "Müşteri Şube", Schema: "[dbo]", Table: "İL_ÇIĞ_ğüışöç"}) {
		t.Fatalf("Turkish and SQL Server names: %+v, %v", deploys, err)
	}
	// what the page shows is text: markup stays markup-looking text, nothing here interprets it
	deploys, _ = parseDeploys([]byte("project:\n  batchDeploys:\n    - inputDB:\n        table: \"<img src=x onerror=alert(1)>\"\n"))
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

// parseDeploys is Parse for a test that looks at the deploys only.
func parseDeploys(data []byte) ([]model.BatchDeploy, error) {
	file, err := Parse(data)
	return file.Deploys, err
}

const template = "https://dev.azure.com/ORG/PROJECT/_git/{namespace}"

func source(projects []model.Project, fetch Fetch, others ...string) *Source {
	return NewSource(fetch, template, "/Projects/MainProject/values.yaml", "UAT", others, time.Minute, func() []model.Project { return projects })
}

func describe(s *Source, namespace string) model.Project {
	project := model.Project{Namespace: namespace}
	s.Describe(&project)
	return project
}

// Every project is read on the own branch and on the other environments'
// branches. A project missing on another branch is not deployed there, which
// is no error; the team comes from the own environment.
func TestSourceReadsEveryEnvironmentOfEveryProject(t *testing.T) {
	projects := []model.Project{{Key: "ORNEK_SKOR", Namespace: "ornek-skor"}, {Key: "YOK", Namespace: "yok"}, {Key: "BOZUK", Namespace: "bozuk"}}
	fail := false
	var asked []string
	s := source(projects, func(_ context.Context, branch, repoURL, path string) ([]byte, bool, error) {
		asked = append(asked, branch+" "+repoURL+path)
		switch {
		case strings.HasSuffix(repoURL, "/ornek-skor") && branch == "UAT" && fail:
			return nil, false, errors.New("HTTP 500")
		case strings.HasSuffix(repoURL, "/ornek-skor") && branch == "PROD2":
			return nil, false, nil // not deployed there
		case strings.HasSuffix(repoURL, "/ornek-skor"):
			return []byte(example), true, nil
		case strings.HasSuffix(repoURL, "/bozuk") && branch == "UAT":
			return []byte("project: [\n"), true, nil
		}
		return nil, false, nil // no such repository, branch or file
	}, "PROD", "PROD2", "UAT")
	if before := describe(s, "ornek-skor"); len(before.Environments) != 3 || before.Environments[0].State != model.EnvUnknown {
		t.Fatalf("before the first read: %+v", before.Environments)
	}
	s.refresh(context.Background())

	if len(asked) != 9 || asked[0] != "UAT https://dev.azure.com/ORG/PROJECT/_git/ornek-skor/Projects/MainProject/values.yaml" || !strings.HasPrefix(asked[1], "PROD ") {
		t.Fatalf("asked = %v", asked)
	}
	if health := s.Health(); health.State != model.StateReady || !strings.Contains(health.Error, "1 of 9") || !strings.Contains(health.Error, "bozuk UAT") {
		t.Fatalf("health = %+v", health)
	}
	project := describe(s, "ornek-skor")
	if project.Team != "ORNEK" || project.Name != "ornek-skor" || project.Description == "" || s.Team("ornek-skor") != "ORNEK" {
		t.Fatalf("project = %+v", project)
	}
	got := []string{}
	for _, env := range project.Environments {
		got = append(got, fmt.Sprintf("%s own=%v %s %d", env.Name, env.Own, env.State, env.DeployCount))
	}
	if want := "UAT own=true present 3, PROD own=false present 3, PROD2 own=false absent 0"; strings.Join(got, ", ") != want {
		t.Fatalf("environments = %s, want %s", strings.Join(got, ", "), want)
	}
	if deploys := project.Environments[0].Deploys; len(deploys) != 3 || deploys[0].Output.Table != "ORNEK_SKOR" {
		t.Fatalf("deploys = %+v", deploys)
	}
	// the caller may add to the deploys it gets; what is kept does not change
	project.Environments[0].Deploys[0].Image = &model.ImageResult{Status: model.ImageExist}
	if describe(s, "ornek-skor").Environments[0].Deploys[0].Image != nil {
		t.Fatal("Describe hands out the kept deploys")
	}
	if bozuk := describe(s, "bozuk"); bozuk.Environments[0].State != model.EnvError || bozuk.Environments[1].State != model.EnvAbsent || bozuk.Team != "" {
		t.Fatalf("bozuk = %+v", bozuk)
	}
	if other := describe(s, "baska"); other.Environments[0].State != model.EnvUnknown || s.Team("baska") != "" {
		t.Fatalf("a namespace outside the list = %+v", other)
	}

	// a file that cannot be read keeps what was read last, and says so
	fail = true
	s.refresh(context.Background())
	if env := describe(s, "ornek-skor").Environments[0]; env.State != model.EnvPresent || !env.Stale || env.DeployCount != 3 {
		t.Fatalf("after a failed read: %+v", env)
	}
	// ... but not for ever
	s.mu.Lock()
	old := s.reads["ornek-skor"]["UAT"]
	old.at = old.at.Add(-maxStale - time.Minute)
	s.reads["ornek-skor"]["UAT"] = old
	s.mu.Unlock()
	s.refresh(context.Background())
	if project := describe(s, "ornek-skor"); project.Environments[0].State != model.EnvError || project.Team != "" {
		t.Fatalf("a reading older than %s is still shown: %+v", maxStale, project)
	}
}

func TestHealthNamesWhatWentWrong(t *testing.T) {
	projects := []model.Project{{Key: "A", Namespace: "a"}, {Key: "kotu/anahtar", Namespace: "b"}}
	// every repository answers "not found" on the own branch: that is a wrong address or token, not two projects without a file
	none := source(projects, func(context.Context, string, string, string) ([]byte, bool, error) { return nil, false, nil }, "PROD")
	none.refresh(context.Background())
	if health := none.Health(); health.State != model.StateDegraded || !strings.Contains(health.Error, "AZURE_VALUES_REPO_URL_TEMPLATE") {
		t.Fatalf("all missing: %+v", health)
	}
	// a key that cannot be a repository name is never asked for
	var asked []string
	byKey := NewSource(func(_ context.Context, _, repoURL, _ string) ([]byte, bool, error) {
		asked = append(asked, repoURL)
		return []byte(example), true, nil
	}, "https://dev.azure.com/ORG/PROJECT/_git/{project}", "/v.yaml", "UAT", nil, time.Minute, func() []model.Project { return projects })
	byKey.refresh(context.Background())
	if len(asked) != 1 || asked[0] != "https://dev.azure.com/ORG/PROJECT/_git/A" {
		t.Fatalf("asked = %q", asked)
	}
	if health := byKey.Health(); health.State != model.StateReady || !strings.Contains(health.Error, "1 of 2 files could not be read: b UAT") {
		t.Fatalf("bad key: %+v", health)
	}
}
