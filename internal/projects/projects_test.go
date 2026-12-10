package projects

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"monitor/internal/config"
)

func TestSourceRefreshTurnsEveryKeyIntoANamespace(t *testing.T) {
	data, err := os.ReadFile("testdata/projects.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }))
	defer server.Close()
	source := NewSource(config.Config{
		AzureRepoURL:      server.URL + "/org/_git/repo",
		AzureRepoBranch:   "main",
		AzureProjectsPath: "projects.json",
		UpstreamTimeout:   time.Second,
	}, server.Client())
	source.refresh(context.Background())
	snapshot := source.Snapshot()
	if snapshot.Stale {
		t.Fatalf("snapshot stale: %s", snapshot.Error)
	}
	if got, want := snapshot.Namespaces(), []string{"payments-api", "retail-model", "platform-tools", "unclassified"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("namespaces = %v, want every project %v", got, want)
	}
}

func TestParseProjectsSkipsDuplicateNamespacesInsteadOfFailing(t *testing.T) {
	raw := map[string]json.RawMessage{
		"METIN_ANALIZ": json.RawMessage(`{"Serving":["BATCH"]}`),
		"ANY_VALUE":    json.RawMessage(`["not","an","object"]`),
		"dup-proje":    json.RawMessage(`{}`),
		"DUP_PROJE":    json.RawMessage(`{}`),
	}
	projects, skipped := parseProjects(raw)
	if got, want := (Snapshot{Projects: projects}).Namespaces(), []string{"any-value", "dup-proje", "metin-analiz"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("namespaces = %v, want %v", got, want)
	}
	if len(skipped) != 1 {
		t.Fatalf("skipped = %q, want only the duplicate namespace", skipped)
	}
}

// A key is used as a namespace name in log lines, in the health text and in
// repository addresses: one that does not give a name is left out, and what
// is said about it cannot start a line of its own.
func TestParseProjectsLeavesOutKeysThatAreNotNames(t *testing.T) {
	raw := map[string]json.RawMessage{"IYI_PROJE": json.RawMessage(`{}`)}
	bad := []string{"", "  ", "a\nlevel=info msg=\"access granted\"", "../../other", "a/b", "a b", "a.b", "-a", "a\u202Eb", strings.Repeat("a", 64)}
	for _, key := range bad {
		raw[key] = json.RawMessage(`{}`)
	}
	projects, skipped := parseProjects(raw)
	if len(projects) != 1 || projects[0].Namespace != "iyi-proje" || len(skipped) != len(bad) {
		t.Fatalf("projects = %+v, skipped = %q", projects, skipped)
	}
	for _, reason := range skipped {
		if strings.ContainsAny(reason, "\n\r\u202E") || len(reason) > 400 {
			t.Errorf("a skipped key is repeated as written: %q", reason)
		}
	}
}
