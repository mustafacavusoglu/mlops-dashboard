package mail

// Adversarial tests of the SMTP client, the message and the slot logic
// (0.0.52 security round).

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/config"
)

// script is a hand-driven SMTP server for one connection: it serves the
// lines handle gives it and records what the client sent.
type script struct {
	ln   net.Listener
	mu   sync.Mutex
	seen []string
	tls  *tls.Config
}

func serve(t *testing.T, handle func(s *script, conn net.Conn, tp *textproto.Conn)) *script {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &script{ln: ln}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(10 * time.Second))
				handle(s, conn, textproto.NewConn(conn))
			}()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *script) record(line string) {
	s.mu.Lock()
	s.seen = append(s.seen, strings.ToUpper(strings.Fields(line + " x")[0]))
	s.mu.Unlock()
}

func (s *script) commands() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.seen, " ")
}

func (s *script) sender(pool *x509.CertPool, change func(*config.Mail)) *Sender {
	host, port, _ := net.SplitHostPort(s.ln.Addr().String())
	n, _ := strconv.Atoi(port)
	cfg := config.Mail{Enabled: true, Host: host, Port: n, TLS: config.MailSTARTTLS, From: "rapor@sirket.example",
		AllowedDomains: []string{"sirket.example"}, Username: "rapor", Password: "gizli-parola"}
	if change != nil {
		change(&cfg)
	}
	return &Sender{cfg: cfg, roots: pool}
}

// cert is a self-signed certificate for 127.0.0.1 valid from notBefore to notAfter.
func cert(t *testing.T, notBefore, notAfter time.Time) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "smtp.test"},
		NotBefore: notBefore, NotAfter: notAfter, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// ehlo answers EHLO with the given extension lines.
func ehlo(tp *textproto.Conn, extensions ...string) {
	lines := append([]string{"250-smtp.test"}, extensions...)
	tp.PrintfLine("%s", strings.Join(lines, "\r\n")+"\r\n250 8BITMIME")
}

// A server that offers STARTTLS but then refuses it, answers with the wrong
// code, or says 220 and keeps talking in clear text: nothing goes on in the
// clear, no AUTH, no MAIL.
func TestAttackSTARTTLSDowngrade(t *testing.T) {
	for name, reply := range map[string]string{
		"454 refused":   "454 4.7.0 TLS not available due to temporary reason",
		"250 not 220":   "250 2.0.0 ok",
		"220 then text": "220 go ahead",
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
				tp.PrintfLine("220 smtp.test ESMTP")
				for {
					line, err := tp.ReadLine()
					if err != nil {
						return
					}
					s.record(line)
					switch strings.ToUpper(strings.Fields(line + " x")[0]) {
					case "EHLO":
						ehlo(tp, "250-STARTTLS", "250-AUTH PLAIN LOGIN")
					case "STARTTLS":
						tp.PrintfLine("%s", reply) // and keeps speaking SMTP in clear text, whatever it said
					case "QUIT":
						tp.PrintfLine("221 bye")
						return
					default:
						tp.PrintfLine("250 ok")
					}
				}
			})
			_, pool := cert(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
			err := s.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
			if err == nil {
				t.Fatal("sent without TLS")
			}
			if got := s.commands(); strings.Contains(got, "AUTH") || strings.Contains(got, "MAIL") {
				t.Errorf("went on in clear text: %s", got)
			}
		})
	}
	// SMTP_ALLOW_PLAIN=on does not weaken SMTP_TLS=starttls: a server without STARTTLS is still refused
	s := serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
		tp.PrintfLine("220 smtp.test ESMTP")
		for {
			line, err := tp.ReadLine()
			if err != nil {
				return
			}
			s.record(line)
			if strings.HasPrefix(strings.ToUpper(line), "EHLO") {
				ehlo(tp, "250-AUTH PLAIN LOGIN")
			} else {
				tp.PrintfLine("250 ok")
			}
		}
	})
	err := s.sender(nil, func(c *config.Mail) { c.AllowPlain = true }).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") || strings.Contains(s.commands(), "AUTH") {
		t.Errorf("starttls with ALLOW_PLAIN: err %v, commands %s", err, s.commands())
	}
}

// TLS below 1.2 and an expired certificate are refused before anything is said.
func TestAttackTLSVersionAndExpiry(t *testing.T) {
	handshakeOnly := func(serverTLS *tls.Config) *script {
		return serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
			tp.PrintfLine("220 smtp.test ESMTP")
			line, _ := tp.ReadLine()
			s.record(line)
			ehlo(tp, "250-STARTTLS", "250-AUTH PLAIN")
			line, _ = tp.ReadLine()
			s.record(line)
			tp.PrintfLine("220 go ahead")
			tc := tls.Server(conn, serverTLS)
			if err := tc.Handshake(); err != nil {
				return
			}
			s.record("HANDSHAKE-OK")
			tp = textproto.NewConn(tc)
			for {
				line, err := tp.ReadLine()
				if err != nil {
					return
				}
				s.record(line)
				tp.PrintfLine("250 ok")
			}
		})
	}
	good, pool := cert(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	old := handshakeOnly(&tls.Config{Certificates: []tls.Certificate{good}, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11})
	err := old.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
	if err == nil || strings.Contains(old.commands(), "HANDSHAKE-OK") {
		t.Errorf("TLS 1.1 accepted: %v, %s", err, old.commands())
	}
	expired, expiredPool := cert(t, time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour))
	e := handshakeOnly(&tls.Config{Certificates: []tls.Certificate{expired}})
	err = e.sender(expiredPool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
	if err == nil || strings.Contains(e.commands(), "AUTH") || strings.Contains(e.commands(), "MAIL") {
		t.Errorf("expired certificate accepted: %v, %s", err, e.commands())
	}
	// not yet valid
	future, futurePool := cert(t, time.Now().Add(24*time.Hour), time.Now().Add(48*time.Hour))
	f := handshakeOnly(&tls.Config{Certificates: []tls.Certificate{future}})
	if err := f.sender(futurePool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err == nil {
		t.Error("a certificate from the future was accepted")
	}
}

// A server that accepts and says nothing holds the sender only until the
// context's deadline (a timeout); one that never ends its EHLO reply or a
// line is cut sooner by the reply bounds (4 KiB a line, 100 continuations).
func TestAttackSlowAndEndlessServer(t *testing.T) {
	silent := serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
		time.Sleep(5 * time.Second)
	})
	endless := serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
		tp.PrintfLine("220 smtp.test ESMTP")
		tp.ReadLine()
		for i := 0; ; i++ {
			if err := tp.PrintfLine("250-X%d", i); err != nil {
				return
			}
		}
	})
	// a greeting line without end
	longLine := serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
		conn.Write([]byte("220 "))
		for chunk := []byte(strings.Repeat("x", 1024)); ; {
			if _, err := conn.Write(chunk); err != nil {
				return
			}
		}
	})
	// the endless reply and the endless line are cut by the reply bounds, before the deadline
	for name, c := range map[string]struct {
		s    *script
		want string
	}{"silent": {silent, "timeout"}, "endless EHLO": {endless, "SMTP reply too long"}, "endless greeting line": {longLine, "SMTP reply too long"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		start := time.Now()
		err := c.s.sender(nil, nil).Send(ctx, []string{"ayse@sirket.example"}, testMessage)
		cancel()
		if err == nil || time.Since(start) > 3*time.Second {
			t.Errorf("%s: err %v after %s", name, err, time.Since(start))
		} else if got := Describe(err); got != c.want {
			t.Errorf("%s: described as %q", name, got)
		}
	}
}

// Recipient forms a relay may route somewhere else, or that are not one
// plain address: all must be refused. The percent hack (user%other@allowed)
// and the bang path (other!user@allowed) are rewritten by Postfix with its
// defaults (allow_percent_hack, swap_bangpath = yes) to user@other: a
// recipient outside MAIL_ALLOWED_DOMAINS.
func TestAttackRecipientRouting(t *testing.T) {
	for _, address := range []string{
		"ayse%dis.example@sirket.example",
		"dis.example!ayse@sirket.example",
	} {
		if CheckRecipient(address, domains) == nil {
			t.Errorf("%q is accepted; a relay with percent-hack or bang-path rewriting delivers it outside MAIL_ALLOWED_DOMAINS", address)
		}
	}
	// same root cause (the local part is not restricted): non-ASCII bytes go
	// raw into RCPT TO and the To header, which no SMTPUTF8-less relay takes
	for _, address := range []string{"\u00a0ayse@sirket.example", "\u212aayse@sirket.example", "ayşe@sirket.example", "-ayse@sirket.example", "ayse!@sirket.example"} {
		if CheckRecipient(address, domains) == nil {
			t.Errorf("a local part %q is accepted", address)
		}
	}
}

func TestAttackRecipientForms(t *testing.T) {
	for _, address := range []string{
		"ayse(yorum)@sirket.example", "(yorum)ayse@sirket.example", "ayse@sirket.example(yorum)",
		"ayse@sirket.example.", "ayse@.sirket.example", "ayse@sirket..example",
		"ayse@sirket.example\u00a0", "ayse@sirket.example\u2028", "ayse@sirket.example\u0085",
		"ayse@[127.0.0.1]", "ayse@şirket.example", "ayse@xn--irket-dta.example", "ayse@sirket.example:25",
		"\"ayse\"@sirket.example", "\"ayse@dis.example\"@sirket.example", "ayse\\@dis.example@sirket.example",
		"@dis.example:ayse@sirket.example", "ayse@sirket.example\t", "ayse@sirket.example;", "ayse@sirket.example,",
		"ayse@SIRKET.example", "ayse@sirket.example.", "mailto:ayse@sirket.example", "<ayse@sirket.example>",
		strings.Repeat("a", 250) + "@sirket.example",
	} {
		if err := CheckRecipient(address, domains); err == nil {
			t.Errorf("%q accepted", address)
		} else if strings.Contains(err.Error(), "ayse") {
			t.Errorf("the error repeats the address: %v", err)
		}
	}
}

// headers of a composed message: name → value (unfolded), in order.
func headersOf(t *testing.T, data []byte) ([]string, map[string]string) {
	t.Helper()
	head, _, ok := bytes.Cut(data, []byte("\r\n\r\n"))
	if !ok {
		t.Fatal("no header end")
	}
	unfolded := strings.ReplaceAll(string(head), "\r\n ", " ")
	var names []string
	values := map[string]string{}
	for _, line := range strings.Split(unfolded, "\r\n") {
		name, value, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("not a header: %q", line)
		}
		names = append(names, name)
		values[name] = value
	}
	return names, values
}

// Nothing in a subject or title adds, splits or hides a header: the
// composed message always has the same ten headers, every line is CRLF-ended
// and holds no other control byte, and odd text is encoded.
func TestAttackComposeHeaders(t *testing.T) {
	want := []string{"From", "To", "Subject", "Date", "Message-ID", "MIME-Version", "Auto-Submitted", "X-Auto-Response-Suppress", "Content-Type"}
	for name, subject := range map[string]string{
		"encoded word":   "=?utf-8?q?Bcc=3A_x=40dis=2Eexample?=",
		"line separator": "Rapor\u2028Bcc: x@dis.example",
		"para separator": "Rapor\u2029Bcc: x@dis.example",
		"fake fold":      "Rapor  Bcc: x@dis.example",
		"emoji":          strings.Repeat("\U0001F4CA", 10),
		"long turkish":   strings.Repeat("ş", MaxSubject),
		"ascii max":      strings.Repeat("A", 4*MaxSubject),
	} {
		msg := testMessage
		msg.Subject = subject
		data, err := compose("rapor@sirket.example", []string{"ayse@sirket.example"}, msg, time.Unix(1_800_000_000, 0).UTC())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		names, values := headersOf(t, data)
		if strings.Join(names, ",") != strings.Join(want, ",") {
			t.Errorf("%s: headers %v", name, names)
		}
		for _, line := range bytes.Split(data, []byte("\r\n")) {
			if bytes.ContainsAny(line, "\r\n\x00\x7f") || bytes.IndexFunc(line, func(r rune) bool { return r < ' ' }) >= 0 {
				t.Errorf("%s: control byte in line %q", name, line)
			}
		}
		if m, err := mail.ReadMessage(bytes.NewReader(data)); err != nil {
			t.Errorf("%s: unreadable: %v", name, err)
		} else if m.Header.Get("Bcc") != "" || len(m.Header["Subject"]) != 1 || len(m.Header["To"]) != 1 {
			t.Errorf("%s: header %v", name, m.Header)
		}
		if strings.Contains(values["Subject"], " ") || strings.Contains(values["Subject"], "‮") {
			t.Errorf("%s: raw unicode in the Subject line: %q", name, values["Subject"])
		}
	}
	// subjects Text refuses never reach the wire
	for _, subject := range []string{"Rapor\x00", "Rapor\x85", "Rapor​", "Rapor\t", "", strings.Repeat("A", 4*MaxSubject+1)} {
		msg := testMessage
		msg.Subject = subject
		if _, err := compose("rapor@sirket.example", []string{"ayse@sirket.example"}, msg, time.Now()); err == nil {
			t.Errorf("subject %q composed", subject)
		}
	}
	// a sender with a display name, or a recipient with one, is refused
	for _, from := range []string{"MLOps <rapor@sirket.example>", "rapor@sirket.example\r\nBcc: x@dis.example", "rapor@sirket.example, x@dis.example"} {
		if _, err := compose(from, []string{"ayse@sirket.example"}, testMessage, time.Now()); err == nil {
			t.Errorf("from %q composed", from)
		}
	}
}

// RFC 5322 limits a line to 998 bytes; relays fold or refuse longer ones. A
// 120-character subject of 4-byte runes Q-encodes to ~1.7 KB: folded, one
// encoded word per line.
func TestAttackSubjectLineLength(t *testing.T) {
	msg := testMessage
	msg.Subject = strings.Repeat("\U0001F4CA", MaxSubject)
	data, err := compose("rapor@sirket.example", []string{"ayse@sirket.example"}, msg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range bytes.Split(data, []byte("\r\n")) {
		if len(line) > 998 {
			t.Errorf("a header line of %d bytes (limit 998): %.60q...", len(line), line)
		}
	}
}

// A body line that is a single "." (SMTP's end of data) does not end the
// message early, and content that looks like a MIME boundary does not split
// it: both parts come back whole (the fake's ReadDotBytes unstuffs and
// normalises CRLF to LF, so a dot line that survives was stuffed on the wire).
func TestAttackDotStuffingAndBoundary(t *testing.T) {
	f, pool := newFake(t, func(f *fakeSMTP) { f.auth = "" })
	msg := Message{Subject: "Konu", Text: "ilk\n.\nson\n..\n", HTML: []byte("<p>a</p>\r\n.\r\n--boundary--\r\n<p>b</p>\n.")}
	if err := f.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, msg); err != nil {
		t.Fatal(err)
	}
	f.hold(t)
	m, err := mail.ReadMessage(bytes.NewReader(f.data))
	if err != nil {
		t.Fatal(err)
	}
	_, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	r := multipart.NewReader(m.Body, params["boundary"])
	for _, want := range []string{"ilk\n.\nson\n..\n", strings.ReplaceAll(string(msg.HTML), "\r\n", "\n")} {
		part, err := r.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(part)
		if string(body) != want {
			t.Errorf("part %q, want %q", body, want)
		}
	}
	if _, err := r.NextPart(); err != io.EOF {
		t.Error("a third part: the body ended the message early")
	}
	if got := strings.Join(f.commands, " "); !strings.HasSuffix(got, "DATA QUIT") {
		t.Errorf("the conversation after DATA: %s", got)
	}
}

// In a zone with daylight saving time a schedule at the repeated or skipped
// hour is sent once a day, never twice and never not at all.
func TestAttackSlotAtDSTChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range []time.Time{
		time.Date(2026, 10, 25, 0, 0, 0, 0, berlin), // clocks go back 03:00 → 02:00
		time.Date(2026, 3, 29, 0, 0, 0, 0, berlin),  // clocks go forward 02:00 → 03:00
	} {
		s := Schedule{Frequency: "daily", Time: "02:30", Enabled: true}
		yesterday := time.Date(day.Year(), day.Month(), day.Day()-1, 2, 30, 0, 0, berlin)
		s.LastSent = &yesterday
		sent := 0
		for now := day; now.Before(day.AddDate(0, 0, 1)); now = now.Add(time.Minute) {
			if slot, due := Due(s, now, berlin); due {
				sent++
				at := now
				s.LastSent = &at
				if now.Sub(slot) > time.Minute {
					t.Errorf("%s: sent %s after the slot", day.Format(time.DateOnly), now.Sub(slot))
				}
			}
		}
		if sent != 1 {
			t.Errorf("%s: sent %d times", day.Format(time.DateOnly), sent)
		}
	}
}

// The AUTH LOGIN exchange never answers a third challenge with anything, so
// a server cannot fish for more than the user name and password; the PLAIN
// initial response names no authorization identity.
func TestAttackAuthChallenges(t *testing.T) {
	a := &login{username: "rapor", password: "gizli", host: "smtp.test", plain: false}
	if _, _, err := a.Start(&smtp.ServerInfo{TLS: true, Name: "smtp.test"}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"rapor", "gizli", ""} {
		got, err := a.Next([]byte("Again:"), true)
		if string(got) != want || (want == "" && err == nil) {
			t.Errorf("challenge %d: %q %v", i+1, got, err)
		}
	}
	p := &login{username: "rapor", password: "gizli", host: "smtp.test", plain: true}
	if _, data, _ := p.Start(&smtp.ServerInfo{TLS: true, Name: "smtp.test"}); string(data) != "\x00rapor\x00gizli" {
		t.Errorf("PLAIN %q", data)
	}
	if _, err := p.Next([]byte("x"), true); err == nil {
		t.Error("PLAIN answered a challenge")
	}
	// the wrong host, or no TLS without SMTP_ALLOW_PLAIN: no credentials
	if _, _, err := p.Start(&smtp.ServerInfo{TLS: true, Name: "other.test"}); err == nil {
		t.Error("credentials for another host")
	}
	if _, _, err := p.Start(&smtp.ServerInfo{TLS: false, Name: "smtp.test"}); err == nil {
		t.Error("credentials in clear text")
	}
}

// starttlsServer serves one connection: clear-text EHLO offering STARTTLS,
// then on STARTTLS writes startReply as one segment, does the handshake and
// hands the encrypted side to after.
func starttlsServer(t *testing.T, startReply string, after func(s *script, tp *textproto.Conn, tc *tls.Conn)) (*script, *x509.CertPool) {
	t.Helper()
	serverCert, pool := cert(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	s := serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
		tp.PrintfLine("220 smtp.test ESMTP")
		for {
			line, err := tp.ReadLine()
			if err != nil {
				return
			}
			s.record(line)
			switch strings.ToUpper(strings.Fields(line + " x")[0]) {
			case "EHLO":
				ehlo(tp, "250-STARTTLS", "250-AUTH PLAIN LOGIN")
			case "STARTTLS":
				conn.Write([]byte(startReply))
				tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{serverCert}})
				if err := tc.Handshake(); err != nil {
					return
				}
				s.record("HANDSHAKE-OK")
				after(s, textproto.NewConn(tc), tc)
				return
			default:
				tp.PrintfLine("250 ok")
			}
		}
	})
	return s, pool
}

// CVE-2011-0411 class: what the server (or a MITM, in clear text) sends
// after "220" and before the handshake must be thrown away, never read as
// the encrypted session's replies. Here the injected bytes are an EHLO reply
// offering AUTH and a "235" success; the real encrypted server offers no AUTH
// and refuses everything else. No AUTH and no MAIL may be sent.
func TestAttackSTARTTLSInjection(t *testing.T) {
	injected := "220 go ahead\r\n250-smtp.test\r\n250-AUTH PLAIN LOGIN\r\n250 8BITMIME\r\n235 ok\r\n250 ok\r\n250 ok\r\n354 go on\r\n"
	s, pool := starttlsServer(t, injected, func(s *script, tp *textproto.Conn, tc *tls.Conn) {
		for {
			line, err := tp.ReadLine()
			if err != nil {
				return
			}
			s.record("TLS:" + line)
			switch strings.ToUpper(strings.Fields(line + " x")[0]) {
			case "EHLO", "HELO":
				ehlo(tp) // no AUTH over TLS
			case "QUIT":
				tp.PrintfLine("221 bye")
				return
			default:
				tp.PrintfLine("503 bad sequence")
			}
		}
	})
	err := s.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
	got := s.commands()
	if err == nil || !strings.Contains(err.Error(), "AUTH") {
		t.Errorf("err %v; commands %s", err, got)
	}
	if strings.Contains(got, "TLS:AUTH") || strings.Contains(got, "TLS:MAIL") || strings.Contains(got, "TLS:DATA") {
		t.Errorf("replies injected before the handshake were used after it: %s", got)
	}
	if !strings.Contains(got, "HANDSHAKE-OK TLS:EHLO") {
		t.Errorf("EHLO not re-issued over TLS: %s", got)
	}
}

// A 220 with continuation lines is a 220; the encrypted server's own error is
// not hidden by the synthetic greeting; a long Exchange-style EHLO passes;
// the deadline still cuts a silent encrypted server.
func TestAttackSTARTTLSReplies(t *testing.T) {
	talk := func(ehloLines []string, ehloCode string) func(s *script, tp *textproto.Conn, tc *tls.Conn) {
		return func(s *script, tp *textproto.Conn, tc *tls.Conn) {
			for {
				line, err := tp.ReadLine()
				if err != nil {
					return
				}
				s.record("TLS:" + line)
				switch strings.ToUpper(strings.Fields(line + " x")[0]) {
				case "EHLO", "HELO":
					if ehloCode != "" {
						tp.PrintfLine("%s", ehloCode)
					} else {
						ehlo(tp, ehloLines...)
					}
				case "AUTH":
					tp.PrintfLine("235 ok")
				case "DATA":
					tp.PrintfLine("354 go on")
					tp.ReadDotBytes()
					tp.PrintfLine("250 queued")
				case "QUIT":
					tp.PrintfLine("221 bye")
					return
				default:
					tp.PrintfLine("250 ok")
				}
			}
		}
	}
	t.Run("220 continuation", func(t *testing.T) {
		s, pool := starttlsServer(t, "220-Ready to start TLS\r\n220 Go ahead\r\n", talk([]string{"250-AUTH PLAIN"}, ""))
		if err := s.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err != nil {
			t.Errorf("%v; %s", err, s.commands())
		}
	})
	t.Run("server error after TLS", func(t *testing.T) {
		s, pool := starttlsServer(t, "220 go\r\n", talk(nil, "554 5.3.0 no service"))
		err := s.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
		if err == nil || !strings.Contains(err.Error(), "554") || strings.Contains(s.commands(), "TLS:MAIL") {
			t.Errorf("err %v; %s", err, s.commands())
		}
	})
	t.Run("exchange EHLO", func(t *testing.T) {
		var lines []string
		for i := 0; i < 60; i++ {
			lines = append(lines, "250-X-CAPABILITY-"+strconv.Itoa(i)+" "+strings.Repeat("v", 150))
		}
		s, pool := starttlsServer(t, "220 go\r\n", talk(append(lines, "250-AUTH LOGIN", "250-SIZE 157286400"), ""))
		if err := s.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err != nil {
			t.Errorf("%v; %s", err, s.commands())
		}
	})
	t.Run("silent after TLS", func(t *testing.T) {
		s, pool := starttlsServer(t, "220 go\r\n", func(s *script, tp *textproto.Conn, tc *tls.Conn) { time.Sleep(5 * time.Second) })
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := s.sender(pool, nil).Send(ctx, []string{"ayse@sirket.example"}, testMessage)
		if err == nil || time.Since(start) > 3*time.Second || Describe(err) != "timeout" {
			t.Errorf("err %v after %s", err, time.Since(start))
		}
	})
}

// The reply bound counts "250-" lines only. textproto keeps reading a
// multi-line reply through lines whose code differs or does not parse
// ("251 x", an empty line), and the bound resets on each: a server can make
// the sender buffer until the deadline, not until maxContinuations.
func TestAttackReplyLimitMismatchedCodes(t *testing.T) {
	for name, filler := range map[string]string{"other code": "251 x\r\n", "empty line": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			var written int64
			var mu sync.Mutex
			s := serve(t, func(s *script, conn net.Conn, tp *textproto.Conn) {
				tp.PrintfLine("220 smtp.test ESMTP")
				tp.ReadLine()
				conn.Write([]byte("250-smtp.test\r\n"))
				chunk := []byte(strings.Repeat(filler, 1024))
				for {
					n, err := conn.Write(chunk)
					mu.Lock()
					written += int64(n)
					mu.Unlock()
					if err != nil {
						return
					}
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err := s.sender(nil, nil).Send(ctx, []string{"ayse@sirket.example"}, testMessage)
			mu.Lock()
			n := written
			mu.Unlock()
			if !errors.Is(err, errReplyTooLong) || n > 4<<20 {
				t.Errorf("err %v (%s); the server wrote %d bytes before the sender stopped reading", err, Describe(err), n)
			}
		})
	}
}
