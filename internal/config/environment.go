package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Defaults of the local environment's id and name: a ConfigMap made for an
// older Template has neither key.
const (
	DefaultEnvironmentID   = "local"
	DefaultEnvironmentName = "Bu küme"
)

// environmentID is an environment id: it goes into a query parameter, a
// directory name (REPORT_DATA_DIR/envs/<id>) and a log line.
var environmentID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,19}$`)

// ValidEnvironmentID reports whether id can name an environment.
func ValidEnvironmentID(id string) bool { return environmentID.MatchString(id) }

// ValidEnvironmentName: 1 to 40 printable characters (letters of any
// language, digits, spaces and punctuation), no space at either end. It is
// shown to every viewer and written into file names of exports.
func ValidEnvironmentName(name string) bool {
	if !utf8.ValidString(name) || name != strings.TrimSpace(name) {
		return false
	}
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= 40 && strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

// ValidBranch reports whether name can be a values.yaml branch: the rule of
// AZURE_VALUES_BRANCH, also for an environment's valuesBranch.
func ValidBranch(name string) bool {
	return branchName.MatchString(name) && !strings.Contains(name, "..") && !strings.Contains(name, "//")
}

// loadEnvironment reads the local environment's id and name and where the
// other environments are listed (internal/environments reads that file).
// All four keys are optional.
func loadEnvironment(e *env, cfg *Config) {
	cfg.EnvironmentID = strings.TrimSpace(os.Getenv("ENVIRONMENT_ID"))
	if cfg.EnvironmentID == "" {
		cfg.EnvironmentID = DefaultEnvironmentID
	}
	if !ValidEnvironmentID(cfg.EnvironmentID) {
		e.fail("ENVIRONMENT_ID must be 1 to 20 lower-case letters, digits or '-' (not first), got %.30q", cfg.EnvironmentID)
	}
	cfg.EnvironmentName = strings.TrimSpace(os.Getenv("ENVIRONMENT_NAME"))
	if cfg.EnvironmentName == "" {
		cfg.EnvironmentName = DefaultEnvironmentName
	}
	if !ValidEnvironmentName(cfg.EnvironmentName) {
		e.fail("ENVIRONMENT_NAME must be 1 to 40 printable characters, got %.50q", cfg.EnvironmentName)
	}
	for key, value := range map[string]*string{"ENVIRONMENTS_FILE": &cfg.EnvironmentsFile, "ENVIRONMENT_SECRETS_DIR": &cfg.EnvironmentSecretsDir} {
		*value = strings.TrimSpace(os.Getenv(key))
		if path := *value; path != "" && (!filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/") {
			e.fail("%s must be a clean absolute path, got %.110q", key, path)
		}
	}
}
