package config

import (
	"strings"
	"testing"
)

func TestEnvironmentKeysAreOptionalWithDefaults(t *testing.T) {
	setEnv(t, map[string]string{"ENVIRONMENT_ID": "", "ENVIRONMENT_NAME": "", "ENVIRONMENTS_FILE": "", "ENVIRONMENT_SECRETS_DIR": ""})
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EnvironmentID != "local" || cfg.EnvironmentName != "Bu küme" || cfg.EnvironmentsFile != "" || cfg.EnvironmentSecretsDir != "" {
		t.Fatalf("defaults = %q %q %q %q", cfg.EnvironmentID, cfg.EnvironmentName, cfg.EnvironmentsFile, cfg.EnvironmentSecretsDir)
	}
	setEnv(t, map[string]string{"ENVIRONMENT_ID": "prod2", "ENVIRONMENT_NAME": " Prod2 (UAT) ",
		"ENVIRONMENTS_FILE": "/etc/mlops/environments/environments.yaml", "ENVIRONMENT_SECRETS_DIR": "/etc/mlops/environment-secrets"})
	if cfg, err = Load(); err != nil {
		t.Fatal(err)
	}
	if cfg.EnvironmentID != "prod2" || cfg.EnvironmentName != "Prod2 (UAT)" || cfg.EnvironmentsFile != "/etc/mlops/environments/environments.yaml" || cfg.EnvironmentSecretsDir != "/etc/mlops/environment-secrets" {
		t.Fatalf("values = %q %q %q %q", cfg.EnvironmentID, cfg.EnvironmentName, cfg.EnvironmentsFile, cfg.EnvironmentSecretsDir)
	}
}

func TestEnvironmentKeysAreValidated(t *testing.T) {
	for key, value := range map[string]string{
		"ENVIRONMENT_ID":          "Prod",
		"ENVIRONMENT_NAME":        strings.Repeat("x", 41),
		"ENVIRONMENTS_FILE":       "etc/environments.yaml",
		"ENVIRONMENT_SECRETS_DIR": "/etc/../secrets",
	} {
		setEnv(t, map[string]string{key: value})
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%q: error = %v", key, value, err)
		}
		t.Setenv(key, "")
	}
}

func TestEnvironmentIDAndNameRules(t *testing.T) {
	for id, want := range map[string]bool{
		"local": true, "prod2": true, "a": true, "a-b-c": true, strings.Repeat("a", 20): true,
		"": false, "-a": false, "Prod": false, "a_b": false, "a.b": false, "a/b": false, strings.Repeat("a", 21): false, "çevre": false,
	} {
		if ValidEnvironmentID(id) != want {
			t.Errorf("ValidEnvironmentID(%q) = %t", id, !want)
		}
	}
	for name, want := range map[string]bool{
		"Prod": true, "Prod2 (UAT)": true, "Bu küme": true, "Üretim – İstanbul": true, strings.Repeat("ş", 40): true,
		"": false, " Prod": false, "Prod ": false, "a\nb": false, "a\tb": false, "a​b": false, strings.Repeat("ş", 41): false, "\xff": false,
	} {
		if ValidEnvironmentName(name) != want {
			t.Errorf("ValidEnvironmentName(%q) = %t", name, !want)
		}
	}
}
