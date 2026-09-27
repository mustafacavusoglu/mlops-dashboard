package projects

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestSelectBATCHNamespacesFromProjectFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/projects.json")
	if err != nil {
		t.Fatal(err)
	}
	var projects map[string]json.RawMessage
	if err := json.Unmarshal(data, &projects); err != nil {
		t.Fatal(err)
	}

	got, err := selectBATCHNamespaces(projects)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"payments-batch", "retail-batch"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selected namespaces = %v, want %v", got, want)
	}
}

func TestSelectBATCHNamespacesRejectsMalformedServing(t *testing.T) {
	projects := map[string]json.RawMessage{
		"broken": json.RawMessage(`{"serving":"BATCH"}`),
	}
	if _, err := selectBATCHNamespaces(projects); err == nil {
		t.Fatal("expected malformed serving value to be rejected")
	}
}
