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

func TestParseProjectImageIDsReadsEveryBatchDeploy(t *testing.T) {
	values := []byte(`project:
  batchDeploys:
    - imageId: a1b2c3d4e5f6g7h
    - imageId: image-2
`)

	got, err := parseProjectImageIDs(values)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a1b2c3d4e5f6g7h", "image-2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("image IDs = %v, want %v", got, want)
	}
}
