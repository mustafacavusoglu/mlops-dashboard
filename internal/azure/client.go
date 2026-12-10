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
// default one with the upstream timeout.
func New(cfg config.Config, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.UpstreamTimeout}
	}
	return &Client{
		repoURL:   cfg.AzureRepoURL,
		branch:    cfg.AzureRepoBranch,
		token:     cfg.AzureToken,
		tokenFile: cfg.AzureTokenFile,
		timeout:   cfg.UpstreamTimeout,
		http:      httpClient,
	}
}

// File returns the content of one file of the repository's branch.
func (c *Client) File(ctx context.Context, filePath string) ([]byte, error) {
	requestURL, err := itemURL(c.repoURL, filePath, c.branch)
	if err != nil {
		return nil, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create Azure Repos request: %w", err)
	}
	req.Header.Set("Accept", "application/octet-stream")
	if err := c.authorize(req); err != nil {
		return nil, err
	}

	resp, err := c.http.Do(req)
	if err != nil {
		// the transport error names the full URL: log it, do not return it
		log.Printf("azure repos %s: %v", filePath, err)
		return nil, fmt.Errorf("fetch %s from Azure Repos: connection failed", filePath)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s from Azure Repos: HTTP %d", filePath, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("read %s from Azure Repos: %w", filePath, err)
	}
	if len(body) > maxFileSize {
		return nil, fmt.Errorf("%s exceeds %d bytes", filePath, maxFileSize)
	}
	return body, nil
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
	if repository == "" || strings.Contains(repository, "/") {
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
