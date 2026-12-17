package config

import (
	"net"
	"net/mail"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// hostName is a DNS name: letters, digits and hyphens in dot-separated labels.
var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

// mailDomain is a recipient domain as MAIL_ALLOWED_DOMAINS takes it: lower
// case, at least two labels.
var mailDomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

const maxMailDomains = 20

// loadMail reads MAIL_ENABLED and, when it is on, the SMTP keys. Every key is
// optional for a ConfigMap of an older Template: absent, mail is off.
func loadMail(e *env) Mail {
	var m Mail
	switch value := strings.TrimSpace(os.Getenv("MAIL_ENABLED")); value {
	case "on":
		m.Enabled = true
	case "", "off":
		return m
	default:
		e.fail("MAIL_ENABLED must be on or off, got %.20q", value)
		return m
	}
	m.Host = strings.TrimSpace(os.Getenv("SMTP_HOST"))
	if m.Host == "" || len(m.Host) > 253 || (!hostName.MatchString(m.Host) && net.ParseIP(m.Host) == nil) {
		e.fail("SMTP_HOST must be the SMTP server's host name or IP address (no port, no scheme), got %.110q", m.Host)
	}
	m.Port = 587
	if value := strings.TrimSpace(os.Getenv("SMTP_PORT")); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 65535 {
			e.fail("SMTP_PORT must be a port from 1 to 65535, got %.20q", value)
		}
		m.Port = n
	}
	switch value := strings.TrimSpace(os.Getenv("SMTP_ALLOW_PLAIN")); value {
	case "on":
		m.AllowPlain = true
	case "", "off":
	default:
		e.fail("SMTP_ALLOW_PLAIN must be on or off, got %.20q", value)
	}
	m.TLS = strings.TrimSpace(os.Getenv("SMTP_TLS"))
	if m.TLS == "" {
		m.TLS = MailSTARTTLS
	}
	switch m.TLS {
	case MailSTARTTLS, MailTLS:
	case MailPlain:
		if !m.AllowPlain {
			e.fail("SMTP_TLS=none sends report mail (and any SMTP password) unencrypted; it needs SMTP_ALLOW_PLAIN=on, for an in-cluster relay only")
		}
	default:
		e.fail("SMTP_TLS must be starttls, tls or none, got %.20q", m.TLS)
	}
	m.From = strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if !BareAddress(m.From) {
		e.fail("SMTP_FROM must be one bare e-mail address such as rapor@sirket.example, got %.110q", m.From)
	}
	m.AllowedDomains = optionalList("MAIL_ALLOWED_DOMAINS")
	if len(m.AllowedDomains) == 0 {
		e.fail("MAIL_ALLOWED_DOMAINS is required with MAIL_ENABLED=on: the recipient domains report mail may go to, e.g. sirket.example")
	}
	if len(m.AllowedDomains) > maxMailDomains {
		e.fail("MAIL_ALLOWED_DOMAINS names at most %d domains", maxMailDomains)
	}
	for _, domain := range m.AllowedDomains {
		if !mailDomain.MatchString(domain) || len(domain) > 253 {
			e.fail("MAIL_ALLOWED_DOMAINS takes lower-case domain names such as sirket.example (no @, no wildcard), got %.110q", domain)
		}
	}
	// never in an error: only whether they are given together
	m.Username = strings.TrimSpace(os.Getenv("SMTP_USERNAME"))
	m.Password = os.Getenv("SMTP_PASSWORD")
	if (m.Username == "") != (m.Password == "") {
		e.fail("SMTP_USERNAME and SMTP_PASSWORD must be given together (keys username and password of the mail Secret)")
	}
	if strings.ContainsAny(m.Username+m.Password, "\r\n\x00") {
		e.fail("SMTP_USERNAME and SMTP_PASSWORD must not hold line breaks")
	}
	return m
}

// localPart is the local part BareAddress takes (after lower-casing): no
// "%" or "!" a relay may route by, no quotes, nothing but ASCII.
var localPart = regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]*$`)

// BareAddress reports whether s is one plain address (local@domain) that
// net/mail reads back as itself: no display name, no comment, no line break,
// and a plain local part (localPart).
func BareAddress(s string) bool {
	if s == "" || len(s) > 254 || strings.ContainsAny(s, "\r\n<>\",; ") {
		return false
	}
	// ASCII first: strings.ToLower makes the Kelvin sign a "k"
	local, _, _ := strings.Cut(s, "@")
	if strings.ContainsFunc(s, func(r rune) bool { return r > '~' }) || !localPart.MatchString(strings.ToLower(local)) {
		return false
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Name == "" && addr.Address == s && strings.Count(s, "@") == 1
}
