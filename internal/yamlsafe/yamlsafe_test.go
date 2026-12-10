package yamlsafe

import (
	"runtime"
	"strings"
	"testing"
)

func TestParseRefusesWhatWouldGrowOrMislead(t *testing.T) {
	big := strings.Repeat("x", 200<<10)
	for name, text := range map[string]string{
		"alias fan-out":   "x: &x " + big + "\ny: [" + strings.Repeat("*x,", 1000) + "]\n",
		"billion laughs":  "a: &a [x,x]\nb: &b [*a,*a]\nc: [*b,*b]\n",
		"anchor alone":    "a: &a 1\n",
		"second document": "a: 1\n---\na: 2\n",
		"too many nodes":  "a: [" + strings.Repeat("1,", 5000) + "]\n",
		"broken":          "a: [\n",
	} {
		if node, err := Parse([]byte(text), 1<<20, 1000); err == nil {
			t.Errorf("%s was read: %v", name, node)
		}
	}
	if _, err := Parse([]byte(big), 100<<10, 1000); err == nil {
		t.Error("a file over the size limit was read")
	}
	if node, err := Parse([]byte("  \n# only a comment\n"), 1<<10, 10); node != nil || err != nil {
		t.Errorf("empty file = %v, %v", node, err)
	}

	// the refusal costs no memory to speak of: nothing is expanded
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, _ = Parse([]byte("x: &x "+big+"\ny: ["+strings.Repeat("*x,", 20000)+"]\n"), 1<<20, 100000)
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 32<<20 {
		t.Errorf("parsing an alias fan-out allocated %d MiB", grew>>20)
	}
}

func TestKeysAndScalarsAreReadAsWritten(t *testing.T) {
	root, err := Parse([]byte("inputDB: real\ninputdb: fake\nlist: [yes, 0x1F, \"yes\", 2024, null]\nmap: {a: 1}\n"), 1<<10, 100)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := Map(root)
	if err != nil || len(entries) != 4 {
		t.Fatalf("entries = %v", entries)
	}
	if v, _ := Text(entries["inputDB"]); v != "real" { // the other case is another key, not a replacement
		t.Errorf("inputDB = %q", v)
	}
	items, ok := List(entries["list"])
	if !ok || len(items) != 5 {
		t.Fatalf("list = %v", items)
	}
	for i, want := range []struct {
		value        string
		ok, isString bool
	}{{"yes", true, true}, {"0x1F", true, false}, {"yes", true, true}, {"2024", true, false}, {"", false, false}} {
		if v, ok := Text(items[i]); v != want.value || ok != want.ok || IsText(items[i]) != want.isString {
			t.Errorf("item %d = %q, %v, text %v", i, v, ok, IsText(items[i]))
		}
	}
	if _, ok := List(entries["map"]); ok {
		t.Error("a mapping was read as a list")
	}
	if _, err := Map(mustParse(t, "a: 1\na: 2\n")); err == nil {
		t.Error("a key written twice was accepted")
	}
	for _, text := range []string{"!!binary aW5wdXREQg==: 1\n", "!!str a: 1\n", "<<: {a: 1}\n", "1: a\n", "~: a\n", "[a]: 1\n", "? {a: 1}\n: 2\n"} {
		if entries, err := Map(mustParse(t, text)); err == nil {
			t.Errorf("the key of %q was read: %v", text, entries)
		}
	}
	// written with quotes or escapes, a key is still the text it stands for
	if _, err := Map(mustParse(t, "inputDB: 1\n\"input\\x44B\": 2\n")); err == nil {
		t.Error("the same key, written with an escape the second time, was accepted")
	}
	if entries, err := Map(entries["list"]); entries != nil || err != nil {
		t.Errorf("a list read as a mapping: %v, %v", entries, err)
	}
}

func mustParse(t *testing.T, text string) *Node {
	t.Helper()
	node, err := Parse([]byte(text), 1<<10, 100)
	if err != nil {
		t.Fatal(err)
	}
	return node
}
