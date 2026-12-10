package azure

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"monitor/internal/config"
)

// A redirect is not followed: the token must not go where a redirect points
// (Go keeps Authorization towards the same host, also over plain http), and
// what stands there must not be read as the file.
func TestRedirectIsNotFollowed(t *testing.T) {
	elsewhere := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere++
		if r.Header.Get("Authorization") != "" {
			t.Error("the token was sent to the redirect target")
		}
		_, _ = w.Write([]byte("project: {}\n"))
	}))
	defer target.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// same host name, plain http, another port: the case in which Go would keep the header
		http.Redirect(w, r, target.URL+"/x", http.StatusFound)
	}))
	defer server.Close()

	given := server.Client()
	client := New(config.Config{AzureRepoURL: server.URL + "/org/_git/repo", AzureRepoBranch: "main", AzureToken: "pat-secret", UpstreamTimeout: time.Second}, given)
	if data, err := client.File(context.Background(), "/a.json"); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("File = %q, %v", data, err)
	}
	data, found, err := client.FileOf(context.Background(), "main", server.URL+"/org/_git/other", "/values.yaml")
	if err == nil || found || data != nil {
		t.Fatalf("FileOf = %q, %v, %v", data, found, err)
	}
	if elsewhere != 0 {
		t.Fatalf("the redirect target was asked %d times", elsewhere)
	}
	if given.CheckRedirect != nil {
		t.Error("the caller's client was changed")
	}
}

func TestItemURLKeepsTheRepositoryInOneSegment(t *testing.T) {
	got, err := itemURL("https://dev.azure.com/ORG/PROJECT/_git/repo", "Projects/MainProject/values.yaml", "main")
	if err != nil || !strings.HasPrefix(got, "https://dev.azure.com/ORG/PROJECT/_apis/git/repositories/repo/items?") || !strings.Contains(got, "path=%2FProjects%2FMainProject%2Fvalues.yaml") {
		t.Fatal(got, err)
	}
	for _, repoURL := range []string{
		"http://dev.azure.com/ORG/PROJECT/_git/repo",
		"https://dev.azure.com/ORG/PROJECT/_git/",
		"https://dev.azure.com/ORG/PROJECT/_git/..",
		"https://dev.azure.com/ORG/PROJECT/_git/.",
		`https://dev.azure.com/ORG/PROJECT/_git/..\..\OtherCollection`,
		"https://dev.azure.com/ORG/PROJECT/_git/..%5C..%5COtherCollection",
		"https://dev.azure.com/ORG/PROJECT/_git/repo?x=1",
		"https://dev.azure.com/ORG/PROJECT/_git/repo#x",
		"https://dev.azure.com/ORG/PROJECT/repo",
	} {
		if got, err := itemURL(repoURL, "/a", "main"); err == nil {
			t.Errorf("%s became %s", repoURL, got)
		}
	}
	// a further path segment after the repository never becomes part of the repository
	if got, _ := itemURL("https://dev.azure.com/ORG/PROJECT/_git/other/evil", "/a", "main"); strings.Contains(got, "evil") {
		t.Errorf("a second segment was kept: %s", got)
	}
}

// The client azure.New builds sends nothing but GET and HEAD.
func TestTheAzureClientRefusesAPost(t *testing.T) {
	var seen atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { seen.Add(1) }))
	defer server.Close()
	client := New(config.Config{AzureRepoURL: server.URL + "/org/_git/repo", AzureRepoBranch: "main", UpstreamTimeout: time.Second}, nil).http
	req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	if resp, err := client.Do(req); err == nil || !strings.Contains(err.Error(), "the app only reads") {
		if resp != nil {
			resp.Body.Close()
		}
		t.Fatalf("POST: %v", err)
	}
	if seen.Load() != 0 {
		t.Fatalf("the server saw %d requests", seen.Load())
	}
}
