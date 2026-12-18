package environments

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"monitor/internal/cluster"
)

// Credentials are what a remote environment is reached with, from the
// Secret mounted at ENVIRONMENT_SECRETS_DIR: <id>.token (required), <id>.ca.crt
// and <id>.litellm-key (optional). None of them is ever logged, not even its
// length, or put into an error.
type Credentials struct {
	// TokenFile holds the ServiceAccount token sent to the environment's API
	// server and Thanos; it is read again while running (a rotated token).
	TokenFile string
	// Roots are the system's roots plus <id>.ca.crt, for the API server, Thanos and LiteLLM.
	Roots *x509.CertPool
	// CAFile is set when <id>.ca.crt exists (for the startup line only).
	CAFile     string
	LiteLLMKey string
}

const (
	maxToken = 16 << 10
	maxKey   = 4 << 10
)

// ReadCredentials reads spec's keys from dir. A missing or empty token, a CA
// bundle without a certificate or a LiteLLM address without a key is an error.
func ReadCredentials(dir string, spec Spec) (Credentials, error) {
	if dir == "" {
		return Credentials{}, fmt.Errorf("environment %s: ENVIRONMENT_SECRETS_DIR is not set, so its token cannot be read", spec.ID)
	}
	creds := Credentials{TokenFile: filepath.Join(dir, spec.ID+".token")}
	token, found, err := readSmall(creds.TokenFile, maxToken)
	if err != nil || !found || len(bytes.TrimSpace(token)) == 0 {
		return Credentials{}, fmt.Errorf("environment %s: the key %s.token is missing, empty or unreadable in the environments Secret (ENVIRONMENTS_SECRET_NAME)%s", spec.ID, spec.ID, reason(err))
	}
	clear(token)
	caFile := filepath.Join(dir, spec.ID+".ca.crt")
	if _, err := os.Stat(caFile); err == nil {
		creds.CAFile = caFile
	} else if !errors.Is(err, os.ErrNotExist) {
		return Credentials{}, fmt.Errorf("environment %s: %s.ca.crt: %w", spec.ID, spec.ID, err)
	}
	if creds.Roots, err = cluster.TrustedRoots(creds.CAFile); err != nil {
		return Credentials{}, fmt.Errorf("environment %s: %w", spec.ID, err)
	}
	key, found, err := readSmall(filepath.Join(dir, spec.ID+".litellm-key"), maxKey)
	key = bytes.TrimSpace(key)
	switch {
	case err != nil:
		return Credentials{}, fmt.Errorf("environment %s: the key %s.litellm-key is unreadable%s", spec.ID, spec.ID, reason(err))
	case spec.LiteLLMURL != "" && (!found || len(key) == 0):
		return Credentials{}, fmt.Errorf("environment %s: litellmURL is set, but the key %s.litellm-key is missing or empty in the environments Secret", spec.ID, spec.ID)
	case spec.LiteLLMURL != "":
		creds.LiteLLMKey = string(key)
	}
	return creds, nil
}

// reason is why a secret file could not be read, without its content.
func reason(err error) string {
	var pathErr *os.PathError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &pathErr):
		return ": " + pathErr.Err.Error()
	}
	return ": " + err.Error()
}

// readSmall reads a file of at most limit bytes; found is false when it does not exist.
func readSmall(path string, limit int) (data []byte, found bool, err error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	data, err = io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err == nil && len(data) > limit {
		err = errors.New("larger than the limit")
	}
	return data, true, err
}
