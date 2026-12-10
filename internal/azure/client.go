// Package azure reads single files from an Azure Repos Git repository
// (read-only, one branch). The project list and the shared screen definitions
// both live there.
package azure

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"monitor/internal/config"
	"monitor/internal/readonly"
)

const maxFileSize = 4 << 20

type Client struct {
	repoURL   string
	branch    string
	token     string
	tokenFile string
	timeout   time.Duration
	http      *http.Client
}

// New returns a client for the configured repository. A nil httpClient gets a
// default one with the upstream timeout; a given one is copied, not changed.
func New(cfg config.Config, httpClient *http.Client) *Client {
	client := http.Client{Timeout: cfg.UpstreamTimeout}
	if httpClient != nil {
		client = *httpClient
	}
	// The items API answers directly. A redirect is never followed: Go would
	// send the token again to the same host over plain http, and would take
	// another host's answer for the file.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Transport = readonly.Transport(client.Transport)
	return &Client{
		repoURL:   cfg.AzureRepoURL,
		branch:    cfg.AzureRepoBranch,
		token:     cfg.AzureToken,
		tokenFile: cfg.AzureTokenFile,
		timeout:   cfg.UpstreamTimeout,
		http:      &client,
	}
}

// File returns the content of one file of the repository's branch.
func (c *Client) File(ctx context.Context, filePath string) ([]byte, error) {
	data, _, err := c.fetch(ctx, c.repoURL, c.branch, filePath)
	return data, err
}

// FileOf returns one file of another repository of the same Azure DevOps
// server, read with the same token. found is false, with no error, when the
// repository or the file does not exist.
func (c *Client) FileOf(branch string) func(ctx context.Context, repoURL, filePath string) (data []byte, found bool, err error) {
	return func(ctx context.Context, repoURL, filePath string) ([]byte, bool, error) {
		data, status, err := c.fetch(ctx, repoURL, branch, filePath)
		if status == http.StatusNotFound {
			return nil, false, nil
		}
		return data, err == nil, err
	}
}

// fetch reads one file and also returns the HTTP status (0 when there was none).
func (c *Client) fetch(ctx context.Context, repoURL, branch, filePath string) ([]byte, int, error) {
	requestURL, err := itemURL(repoURL, filePath, branch)
	if err != nil {
		return nil, 0, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create Azure Repos request: %w", err)
	}
	req.Header.Set("Accept", "application/octet-stream")
	if err := c.authorize(req); err != nil {
		return nil, 0, err
	}

	resp, err := c.http.Do(req)
	if err != nil {
		// the transport error names the full URL: log it, do not return it
		log.Printf("azure repos %s: %v", filePath, err)
		return nil, 0, fmt.Errorf("fetch %s from Azure Repos: connection failed", filePath)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("fetch %s from Azure Repos: HTTP %d", filePath, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFileSize+1))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read %s from Azure Repos: %w", filePath, err)
	}
	if len(body) > maxFileSize {
		return nil, resp.StatusCode, fmt.Errorf("%s exceeds %d bytes", filePath, maxFileSize)
	}
	return body, resp.StatusCode, nil
}

func (c *Client) authorize(req *http.Request) error {
	if c.token == "" && c.tokenFile == "" {
		return nil
	}
	token := c.token
	if token == "" {
		var err error
		token, err = readSecretFile(c.tokenFile)
		if err != nil {
			return err
		}
	}
	req.SetBasicAuth("", token)
	return nil
}

func readSecretFile(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read Azure token file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", fmt.Errorf("Azure token file is empty")
	}
	return token, nil
}

func itemURL(repoURL, filePath, branch string) (string, error) {
	repo, err := url.Parse(repoURL)
	if err != nil || repo.Scheme != "https" || repo.Host == "" || repo.RawQuery != "" || repo.Fragment != "" {
		return "", fmt.Errorf("AZURE_REPO_URL must be an HTTPS Azure Repos repository URL")
	}
	segments := strings.Split(strings.Trim(repo.Path, "/"), "/")
	gitIndex := -1
	for i, segment := range segments {
		if segment == "_git" {
			gitIndex = i
			break
		}
	}
	if gitIndex < 1 || gitIndex+1 >= len(segments) {
		return "", fmt.Errorf("AZURE_REPO_URL must contain /_git/{repository}")
	}
	repository := segments[gitIndex+1]
	// a repository name is one path segment and never a step up
	if repository == "" || repository == "." || repository == ".." || strings.ContainsAny(repository, `/\`) {
		return "", fmt.Errorf("invalid repository name in AZURE_REPO_URL")
	}
	prefix := strings.Join(segments[:gitIndex], "/")
	endpoint := &url.URL{Scheme: repo.Scheme, Host: repo.Host}
	endpoint.Path = path.Join("/", prefix, "_apis/git/repositories", repository, "items")
	query := endpoint.Query()
	filePath = "/" + strings.TrimLeft(strings.TrimSpace(filePath), "/")
	query.Set("path", filePath)
	query.Set("versionDescriptor.version", branch)
	query.Set("versionDescriptor.versionType", "branch")
	query.Set("download", "true")
	query.Set("api-version", "7.1")
	endpoint.RawQuery = query.Encode()
	return endpoint.String(), nil
}
