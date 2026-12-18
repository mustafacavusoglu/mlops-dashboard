package environments

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const secretToken = "eyJ-gizli-uzak-token"

// secretDir writes the files of the environments Secret as it is mounted.
func secretDir(t *testing.T, files map[string]string) string {
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// selfSigned is a PEM certificate for the CA bundle tests.
func selfSigned(t *testing.T) (string, *x509.Certificate) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "prod-ca"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), cert
}

var prodSpec = Spec{ID: "prod", Name: "Prod", APIURL: "https://api.prod.sirket.example:6443"}

func TestReadCredentials(t *testing.T) {
	caPEM, ca := selfSigned(t)
	dir := secretDir(t, map[string]string{"prod.token": secretToken + "\n", "prod.ca.crt": caPEM, "prod.litellm-key": " sk-uzak \n"})
	spec := prodSpec
	spec.LiteLLMURL = "https://litellm.apps.prod.sirket.example"
	creds, err := ReadCredentials(dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	if creds.TokenFile != filepath.Join(dir, "prod.token") || creds.CAFile != filepath.Join(dir, "prod.ca.crt") || creds.LiteLLMKey != "sk-uzak" {
		t.Fatalf("credentials = %+v", creds)
	}
	// the bundle is trusted in addition to the system roots
	if _, err := ca.Verify(x509.VerifyOptions{Roots: creds.Roots}); err != nil {
		t.Fatalf("the environment's CA is not trusted: %v", err)
	}
	// the CA bundle and the LiteLLM key are optional
	creds, err = ReadCredentials(secretDir(t, map[string]string{"prod.token": secretToken}), prodSpec)
	if err != nil || creds.CAFile != "" || creds.LiteLLMKey != "" || creds.Roots == nil {
		t.Fatalf("token only: %+v %v", creds, err)
	}
}

// Every refusal names the environment and the Secret key, never a value or a length.
func TestReadCredentialsRefusals(t *testing.T) {
	withLiteLLM := prodSpec
	withLiteLLM.LiteLLMURL = "https://litellm.apps.prod.sirket.example"
	cases := map[string]struct {
		dir  string
		spec Spec
		want string
	}{
		"no secrets dir":          {"", prodSpec, "ENVIRONMENT_SECRETS_DIR is not set"},
		"no token":                {secretDir(t, map[string]string{"other.token": secretToken}), prodSpec, "prod.token is missing"},
		"empty token":             {secretDir(t, map[string]string{"prod.token": " \n"}), prodSpec, "prod.token is missing, empty"},
		"huge token":              {secretDir(t, map[string]string{"prod.token": strings.Repeat("a", maxToken+1)}), prodSpec, "prod.token is missing, empty or unreadable"},
		"garbage CA":              {secretDir(t, map[string]string{"prod.token": secretToken, "prod.ca.crt": secretToken}), prodSpec, "holds no PEM certificate"},
		"LiteLLM without its key": {secretDir(t, map[string]string{"prod.token": secretToken}), withLiteLLM, "prod.litellm-key is missing"},
		"LiteLLM with empty key":  {secretDir(t, map[string]string{"prod.token": secretToken, "prod.litellm-key": "\n"}), withLiteLLM, "prod.litellm-key is missing"},
	}
	for name, c := range cases {
		_, err := ReadCredentials(c.dir, c.spec)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "prod") {
			t.Errorf("%s: error = %v, want %q", name, err, c.want)
			continue
		}
		if strings.Contains(err.Error(), secretToken) || strings.Contains(err.Error(), "aaaa") {
			t.Errorf("%s: the error quotes the secret: %v", name, err)
		}
	}
}
