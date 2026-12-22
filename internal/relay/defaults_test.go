package relay

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The relay's default versions are the app's (deploy/install.example.yaml),
// and its resources are exactly those the remote reader may list and watch
// (deploy/remote-reader.example.yaml).
func TestDefaultsMatchTheApp(t *testing.T) {
	install, err := os.ReadFile("../../deploy/install.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range DefaultResources() {
		line := regexp.MustCompile(`(?m)^\s+` + r.Key + `: "([^"]*)"$`).FindSubmatch(install)
		if want := r.Group + "/" + r.Version + "/" + r.Resource; line == nil || string(line[1]) != want {
			t.Errorf("%s: install.example.yaml has %q, the relay %q", r.Key, line, want)
		}
	}
	reader, err := os.ReadFile("../../deploy/remote-reader.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var granted []string
	for _, rule := range regexp.MustCompile(`apiGroups: \[([^\]]*)\]\s+resources: \[([^\]]*)\]`).FindAllSubmatch(reader, -1) {
		group := string(rule[1])
		if group == `""` {
			group = ""
		}
		for _, resource := range regexp.MustCompile(`[a-z]+`).FindAll(rule[2], -1) {
			granted = append(granted, group+"/"+string(resource))
		}
	}
	relayed := []string{"/namespaces", "/pods"}
	for _, r := range DefaultResources() {
		relayed = append(relayed, r.Group+"/"+r.Resource)
	}
	slices.Sort(granted)
	slices.Sort(relayed)
	if !slices.Equal(granted, relayed) {
		t.Errorf("the reader may read %q, the relay forwards %q", granted, relayed)
	}
}
