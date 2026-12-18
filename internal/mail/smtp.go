package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"monitor/internal/config"
)

// Bounds of one delivery: the TCP connect, and the whole conversation.
const (
	dialTimeout = 10 * time.Second
	sendTimeout = 45 * time.Second // within the HTTP server's WriteTimeout (60s) for a send by hand
)

// Sender delivers mail to SMTP_HOST:SMTP_PORT and nowhere else. It is the
// app's only network client that is not HTTP (deploy/install_test.go holds
// it so): TLS 1.2 or later with the server's certificate checked against the
// system pool for SMTP_HOST, AUTH only over TLS (unless SMTP_ALLOW_PLAIN),
// every recipient checked against MAIL_ALLOWED_DOMAINS again before sending.
type Sender struct {
	cfg   config.Mail
	roots *x509.CertPool // nil: the system pool (tests set their own)
}

func NewSender(cfg config.Mail) *Sender { return &Sender{cfg: cfg} }

func (s *Sender) tlsConfig() *tls.Config {
	return &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12, RootCAs: s.roots}
}

// Send delivers msg to every address of to in one SMTP transaction.
func (s *Sender) Send(ctx context.Context, to []string, msg Message) error {
	if len(to) == 0 || len(to) > MaxRecipients {
		return errors.New("no recipients, or too many")
	}
	for _, address := range to {
		if err := CheckRecipient(address, s.cfg.AllowedDomains); err != nil {
			return fmt.Errorf("recipient refused: %w", err)
		}
	}
	data, err := compose(s.cfg.From, to, msg, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	// a cancelled context ends the conversation at once
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	// every reply is read through limitReplies, above TLS: net/smtp's own
	// StartTLS would read the replies after it unbounded, so STARTTLS is done
	// here and net/smtp sees a *tls.Conn never (encrypted tells login instead)
	encrypted := s.cfg.TLS == config.MailTLS
	var plain net.Conn = conn
	if encrypted {
		plain = tls.Client(conn, s.tlsConfig())
	}
	client, err := smtp.NewClient(limitReplies(plain, plain), s.cfg.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.Hello("mlops-monitor"); err != nil {
		return err
	}
	if s.cfg.TLS == config.MailSTARTTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("the SMTP server does not offer STARTTLS (SMTP_TLS=starttls)")
		}
		id, err := client.Text.Cmd("STARTTLS")
		if err != nil {
			return err
		}
		client.Text.StartResponse(id)
		_, _, err = client.Text.ReadResponse(220)
		client.Text.EndResponse(id)
		if err != nil {
			return err
		}
		tc := tls.Client(conn, s.tlsConfig())
		if err := tc.HandshakeContext(ctx); err != nil {
			return err
		}
		// a new client on the encrypted connection; net/smtp reads a greeting
		// first, which STARTTLS does not send, so it is given one
		greeting := io.MultiReader(strings.NewReader("220 "+s.cfg.Host+"\r\n"), tc)
		if client, err = smtp.NewClient(limitReplies(tc, greeting), s.cfg.Host); err != nil {
			return err
		}
		if err := client.Hello("mlops-monitor"); err != nil {
			return err
		}
		encrypted = true
	}
	if s.cfg.Username != "" {
		if !encrypted && !s.cfg.AllowPlain {
			return errors.New("refusing SMTP AUTH over an unencrypted connection")
		}
		ok, mechanisms := client.Extension("AUTH")
		if !ok {
			return errors.New("the SMTP server offers no AUTH, but SMTP_USERNAME is set")
		}
		auth := &login{username: s.cfg.Username, password: s.cfg.Password, host: s.cfg.Host, allowPlain: s.cfg.AllowPlain, encrypted: encrypted}
		auth.plain = slices.Contains(strings.Fields(strings.ToUpper(mechanisms)), "PLAIN")
		if err := client.Auth(auth); err != nil {
			return errors.New("SMTP AUTH failed") // the server's text may repeat the user name
		}
	}
	if err := client.Mail(s.cfg.From); err != nil {
		return err
	}
	for _, address := range to {
		if err := client.Rcpt(address); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	// the server took the mail with its reply to the DATA's end: a QUIT that
	// fails after it is no failed send, which a retry would send again
	_ = client.Quit()
	return nil
}

// login is SMTP AUTH PLAIN (when offered) or LOGIN (Exchange and Microsoft
// 365 often offer only LOGIN). Like smtp.PlainAuth it refuses to send the
// password unencrypted, unless SMTP_ALLOW_PLAIN, or to another server.
type login struct {
	username, password, host string
	allowPlain, plain        bool
	encrypted                bool // the sender's TLS (net/smtp never sees a *tls.Conn)
	step                     int
}

func (a *login) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !a.encrypted && !a.allowPlain {
		return "", nil, errors.New("unencrypted connection")
	}
	if server.Name != a.host {
		return "", nil, errors.New("wrong host name")
	}
	if a.plain {
		return "PLAIN", []byte("\x00" + a.username + "\x00" + a.password), nil
	}
	return "LOGIN", nil, nil
}

func (a *login) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if a.plain {
		return nil, errors.New("unexpected server challenge")
	}
	// LOGIN asks "Username:" then "Password:"
	a.step++
	switch a.step {
	case 1:
		return []byte(a.username), nil
	case 2:
		return []byte(a.password), nil
	}
	return nil, errors.New("unexpected server challenge")
}

// Bounds of one SMTP reply, so a server cannot make the sender buffer without end.
const (
	maxReplyLine     = 4096
	maxContinuations = 100
)

var errReplyTooLong = errors.New("SMTP reply too long")

// replyLimit is the connection the SMTP client reads: a reply line longer
// than maxReplyLine bytes, or a reply of more than maxContinuations
// continuation lines ("250-..."), fails the read.
type replyLimit struct {
	net.Conn
	r          io.Reader
	line, cont int  // bytes in the current line; lines of the current reply so far
	dash       bool // the current line's fourth byte is '-'
	code, open [3]byte
	opened     bool // open holds the code of the reply's first line
	err        error
}

func limitReplies(conn net.Conn, r io.Reader) *replyLimit { return &replyLimit{Conn: conn, r: r} }

func (c *replyLimit) Read(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	n, err := c.r.Read(p)
	for _, b := range p[:n] {
		if b == '\n' {
			if !c.opened {
				c.open, c.opened = c.code, true
			}
			// textproto reads a reply until a line "<first line's code><space>": a line with
			// another code, or too short to have one, does not end it, so it counts here too
			if !c.dash && c.line > 3 && c.code == c.open {
				c.cont, c.opened = 0, false
			} else {
				c.cont++
			}
			c.line, c.dash = 0, false
			if c.cont > maxContinuations {
				c.err = errReplyTooLong
				return 0, c.err
			}
			continue
		}
		if c.line < 3 {
			c.code[c.line] = b
		}
		if c.line == 3 {
			c.dash = b == '-'
		}
		c.line++
		if c.line > maxReplyLine {
			c.err = errReplyTooLong
			return 0, c.err
		}
	}
	return n, err
}

// compose writes the message: headers, then multipart/alternative with a
// text/plain and a text/html part, both UTF-8 and quoted-printable. Every
// header value is a checked address or Q-encoded text without control
// characters, so no header can be added through the subject or an address.
func compose(from string, to []string, msg Message, now time.Time) ([]byte, error) {
	if !config.BareAddress(from) {
		return nil, errors.New("bad sender address")
	}
	for _, address := range to {
		if !config.BareAddress(address) {
			return nil, errors.New("bad recipient address")
		}
	}
	if !Text(msg.Subject, 1, 4*MaxSubject) {
		return nil, errors.New("bad subject")
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	_, domain, _ := strings.Cut(from, "@")
	var b bytes.Buffer
	parts := multipart.NewWriter(&b)
	header := func(name, value string) { fmt.Fprintf(&b, "%s: %s\r\n", name, value) }
	header("From", (&mail.Address{Name: "MLOps Monitoring", Address: from}).String())
	header("To", strings.Join(to, ",\r\n "))
	// one encoded word per line (RFC 2047: at most 75 characters each), so
	// no line passes RFC 5322's 998 bytes
	subject := mime.QEncoding.Encode("utf-8", msg.Subject)
	if subject != msg.Subject {
		subject = strings.ReplaceAll(subject, "?= =?", "?=\r\n =?")
	}
	header("Subject", subject)
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", "<"+hex.EncodeToString(id)+"@"+domain+">")
	header("MIME-Version", "1.0")
	header("Auto-Submitted", "auto-generated")
	header("X-Auto-Response-Suppress", "All")
	header("Content-Type", `multipart/alternative; boundary="`+parts.Boundary()+`"`)
	b.WriteString("\r\n")
	for _, part := range []struct {
		media string
		body  []byte
	}{{"text/plain", []byte(strings.ReplaceAll(msg.Text, "\n", "\r\n"))}, {"text/html", msg.HTML}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.media + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write(part.body); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
