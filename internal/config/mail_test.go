package config

import (
	"strings"
	"testing"
)

var mailOn = map[string]string{
	"MAIL_ENABLED":         "on",
	"SMTP_HOST":            "smtp.sirket.example",
	"SMTP_FROM":            "rapor@sirket.example",
	"MAIL_ALLOWED_DOMAINS": "sirket.example, grup.sirket.example",
}

func with(overrides map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range mailOn {
		out[k] = v
	}
	for k, v := range overrides {
		out[k] = v
	}
	return out
}

func TestMailOffByDefault(t *testing.T) {
	// off: the other keys are not read, a broken one does not stop the start
	setEnv(t, map[string]string{"SMTP_HOST": "bad host", "SMTP_TLS": "none"})
	cfg, err := Load()
	if err != nil || cfg.Mail.Enabled {
		t.Fatalf("mail %+v, err %v", cfg.Mail, err)
	}
}

func TestMailSettings(t *testing.T) {
	setEnv(t, with(nil))
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.Mail
	if !m.Enabled || m.Port != 587 || m.TLS != MailSTARTTLS || m.AllowPlain || len(m.AllowedDomains) != 2 || m.Username != "" {
		t.Fatalf("%+v", m)
	}
	setEnv(t, with(map[string]string{"SMTP_TLS": "tls", "SMTP_PORT": "465", "SMTP_USERNAME": "rapor", "SMTP_PASSWORD": "gizli-parola"}))
	if cfg, err = Load(); err != nil || cfg.Mail.Port != 465 || cfg.Mail.TLS != MailTLS || cfg.Mail.Password != "gizli-parola" {
		t.Fatalf("%+v %v", cfg.Mail, err)
	}
	// none only with SMTP_ALLOW_PLAIN=on
	setEnv(t, with(map[string]string{"SMTP_TLS": "none", "SMTP_ALLOW_PLAIN": "on", "SMTP_PORT": "25"}))
	if cfg, err = Load(); err != nil || cfg.Mail.TLS != MailPlain || !cfg.Mail.AllowPlain {
		t.Fatalf("%+v %v", cfg.Mail, err)
	}
}

func TestMailSettingsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"plain without allow":  {map[string]string{"SMTP_TLS": "none"}, "SMTP_ALLOW_PLAIN=on"},
		"plain allow off":      {map[string]string{"SMTP_TLS": "none", "SMTP_ALLOW_PLAIN": "off"}, "SMTP_ALLOW_PLAIN=on"},
		"unknown tls":          {map[string]string{"SMTP_TLS": "ssl"}, "SMTP_TLS must be"},
		"no domains":           {map[string]string{"MAIL_ALLOWED_DOMAINS": ""}, "MAIL_ALLOWED_DOMAINS is required"},
		"wildcard domain":      {map[string]string{"MAIL_ALLOWED_DOMAINS": "*.sirket.example"}, "MAIL_ALLOWED_DOMAINS takes"},
		"domain with at":       {map[string]string{"MAIL_ALLOWED_DOMAINS": "@sirket.example"}, "MAIL_ALLOWED_DOMAINS takes"},
		"upper-case domain":    {map[string]string{"MAIL_ALLOWED_DOMAINS": "Sirket.example"}, "MAIL_ALLOWED_DOMAINS takes"},
		"single label domain":  {map[string]string{"MAIL_ALLOWED_DOMAINS": "localhost"}, "MAIL_ALLOWED_DOMAINS takes"},
		"no host":              {map[string]string{"SMTP_HOST": ""}, "SMTP_HOST"},
		"host with port":       {map[string]string{"SMTP_HOST": "smtp.sirket.example:25"}, "SMTP_HOST"},
		"host with scheme":     {map[string]string{"SMTP_HOST": "smtp://smtp.sirket.example"}, "SMTP_HOST"},
		"host with line break": {map[string]string{"SMTP_HOST": "smtp.sirket.example\r\nRCPT"}, "SMTP_HOST"},
		"bad port":             {map[string]string{"SMTP_PORT": "70000"}, "SMTP_PORT"},
		"from with name":       {map[string]string{"SMTP_FROM": "Rapor <rapor@sirket.example>"}, "SMTP_FROM"},
		"from with crlf":       {map[string]string{"SMTP_FROM": "rapor@sirket.example\r\nBcc: x@dis.example"}, "SMTP_FROM"},
		"from two addresses":   {map[string]string{"SMTP_FROM": "a@sirket.example,b@sirket.example"}, "SMTP_FROM"},
		"no from":              {map[string]string{"SMTP_FROM": ""}, "SMTP_FROM"},
		"from percent hack":    {map[string]string{"SMTP_FROM": "rapor%dis.example@sirket.example"}, "SMTP_FROM"},
		"from bang path":       {map[string]string{"SMTP_FROM": "dis.example!rapor@sirket.example"}, "SMTP_FROM"},
		"from kelvin sign":     {map[string]string{"SMTP_FROM": "Krapor@sirket.example"}, "SMTP_FROM"},
		"user without pass":    {map[string]string{"SMTP_USERNAME": "rapor"}, "together"},
		"bad enabled":          {map[string]string{"MAIL_ENABLED": "yes"}, "MAIL_ENABLED"},
		"bad allow plain":      {map[string]string{"SMTP_ALLOW_PLAIN": "1"}, "SMTP_ALLOW_PLAIN"},
	} {
		setEnv(t, with(c.env))
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

// the password is never in a startup error
func TestMailPasswordNotInErrors(t *testing.T) {
	setEnv(t, with(map[string]string{"SMTP_PASSWORD": "gizli-parola-123", "SMTP_TLS": "none"}))
	_, err := Load()
	if err == nil || strings.Contains(err.Error(), "gizli-parola-123") {
		t.Fatalf("err %v", err)
	}
}
