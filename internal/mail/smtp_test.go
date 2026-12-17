package mail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"monitor/internal/config"
)

// fakeSMTP is a one-connection-at-a-time SMTP server that records what it
// was told and whether the connection was encrypted at that moment.
type fakeSMTP struct {
	ln          net.Listener
	tlsConfig   *tls.Config
	offerTLS    bool   // STARTTLS in EHLO
	implicitTLS bool   // TLS from the first byte
	auth        string // AUTH mechanisms offered, "" none
	rejectRcpt  string // a RCPT containing this gets 550

	mu          sync.Mutex
	connections int
	commands    []string
	authOverTLS []bool
	authData    []string
	data        []byte
}

func newFake(t *testing.T, options ...func(*fakeSMTP)) (*fakeSMTP, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "smtp.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln, tlsConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, offerTLS: true, auth: "PLAIN LOGIN"}
	for _, option := range options {
		option(f)
	}
	go f.serve()
	t.Cleanup(func() { ln.Close() })
	return f, pool
}

func (f *fakeSMTP) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		f.connections++
		f.mu.Unlock()
		f.handle(conn)
	}
}

func (f *fakeSMTP) record(cmd string) {
	f.mu.Lock()
	f.commands = append(f.commands, cmd)
	f.mu.Unlock()
}

func (f *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	encrypted := false
	if f.implicitTLS {
		tc := tls.Server(conn, f.tlsConfig)
		if tc.Handshake() != nil {
			return
		}
		conn, encrypted = tc, true
	}
	tp := textproto.NewConn(conn)
	reply := func(lines ...string) { tp.PrintfLine("%s", strings.Join(lines, "\r\n")) }
	reply("220 smtp.test ESMTP")
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb := strings.ToUpper(strings.Fields(line + " x")[0])
		f.record(verb)
		switch verb {
		case "EHLO", "HELO":
			lines := []string{"250-smtp.test"}
			if f.offerTLS && !encrypted {
				lines = append(lines, "250-STARTTLS")
			}
			if f.auth != "" {
				lines = append(lines, "250-AUTH "+f.auth)
			}
			reply(append(lines, "250 8BITMIME")...)
		case "STARTTLS":
			reply("220 go ahead")
			tc := tls.Server(conn, f.tlsConfig)
			if tc.Handshake() != nil {
				return
			}
			conn, encrypted = tc, true
			tp = textproto.NewConn(conn)
		case "AUTH":
			f.mu.Lock()
			f.authOverTLS = append(f.authOverTLS, encrypted)
			f.mu.Unlock()
			fields := strings.Fields(line)
			if len(fields) > 2 { // PLAIN with initial response
				data, _ := base64.StdEncoding.DecodeString(fields[2])
				f.mu.Lock()
				f.authData = append(f.authData, string(data))
				f.mu.Unlock()
			} else {
				for _, prompt := range []string{"VXNlcm5hbWU6", "UGFzc3dvcmQ6"} {
					reply("334 " + prompt)
					answer, _ := tp.ReadLine()
					data, _ := base64.StdEncoding.DecodeString(answer)
					f.mu.Lock()
					f.authData = append(f.authData, string(data))
					f.mu.Unlock()
				}
			}
			reply("235 ok")
		case "MAIL":
			reply("250 ok")
		case "RCPT":
			if f.rejectRcpt != "" && strings.Contains(line, f.rejectRcpt) {
				reply("550 5.1.1 " + strings.TrimPrefix(line, "RCPT TO:") + " no such user")
				continue
			}
			reply("250 ok")
		case "DATA":
			reply("354 go on")
			data, err := tp.ReadDotBytes()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.data = data
			f.mu.Unlock()
			reply("250 queued")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("500 what")
		}
	}
}

// hold locks the recorder for the rest of the test, so its fields can be read.
func (f *fakeSMTP) hold(t *testing.T) {
	f.mu.Lock()
	t.Cleanup(f.mu.Unlock)
}

func (f *fakeSMTP) sender(pool *x509.CertPool, change func(*config.Mail)) *Sender {
	host, port, _ := net.SplitHostPort(f.ln.Addr().String())
	n, _ := strconv.Atoi(port)
	cfg := config.Mail{Enabled: true, Host: host, Port: n, TLS: config.MailSTARTTLS, From: "rapor@sirket.example", AllowedDomains: []string{"sirket.example"}}
	if change != nil {
		change(&cfg)
	}
	return &Sender{cfg: cfg, roots: pool}
}

var testMessage = Message{Subject: "Haftalık Batch Raporu · 7–13 Aralık 2026", HTML: []byte("<p>Merhaba dünya</p>"), Text: "Merhaba dünya\nikinci satır"}

func TestSMTPStartTLSThenAuth(t *testing.T) {
	f, pool := newFake(t)
	s := f.sender(pool, func(c *config.Mail) { c.Username, c.Password = "rapor", "gizli" })
	if err := s.Send(context.Background(), []string{"ayse@sirket.example", "mehmet@sirket.example"}, testMessage); err != nil {
		t.Fatal(err)
	}
	f.hold(t)
	if got := strings.Join(f.commands, " "); got != "EHLO STARTTLS EHLO AUTH MAIL RCPT RCPT DATA QUIT" {
		t.Errorf("commands %s", got)
	}
	if len(f.authOverTLS) != 1 || !f.authOverTLS[0] || f.authData[0] != "\x00rapor\x00gizli" {
		t.Errorf("auth over TLS %v, data %q", f.authOverTLS, f.authData)
	}
}

func TestSMTPAuthLogin(t *testing.T) {
	f, pool := newFake(t, func(f *fakeSMTP) { f.auth = "LOGIN XOAUTH2" }) // what Microsoft 365 offers
	s := f.sender(pool, func(c *config.Mail) { c.Username, c.Password = "rapor", "gizli" })
	if err := s.Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err != nil {
		t.Fatal(err)
	}
	f.hold(t)
	if strings.Join(f.authData, ",") != "rapor,gizli" || !f.authOverTLS[0] {
		t.Errorf("LOGIN data %q", f.authData)
	}
}

func TestSMTPStartTLSRequired(t *testing.T) {
	f, pool := newFake(t, func(f *fakeSMTP) { f.offerTLS = false })
	s := f.sender(pool, func(c *config.Mail) { c.Username, c.Password = "rapor", "gizli" })
	err := s.Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err %v", err)
	}
	f.hold(t)
	if got := strings.Join(f.commands, " "); got != "EHLO QUIT" && got != "EHLO" {
		t.Errorf("went on without TLS: %s", got)
	}
	if len(f.authData) > 0 {
		t.Error("credentials sent in clear text")
	}
}

// the server's certificate is checked: one the system pool does not know is refused before AUTH
func TestSMTPVerifiesCertificate(t *testing.T) {
	f, _ := newFake(t)
	s := f.sender(nil, func(c *config.Mail) { c.Username, c.Password = "rapor", "gizli" })
	if err := s.Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err == nil {
		t.Fatal("an unknown certificate was accepted")
	}
	f.mu.Lock()
	if len(f.authData) > 0 || strings.Contains(strings.Join(f.commands, " "), "MAIL") {
		t.Errorf("went on after a bad certificate: %v", f.commands)
	}
	f.mu.Unlock()
	// and the name must be SMTP_HOST's
	f2, pool := newFake(t)
	s = f2.sender(pool, func(c *config.Mail) { c.Host = "localhost" })
	if err := s.Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err == nil {
		t.Error("a certificate for another name was accepted")
	}
}

func TestSMTPImplicitTLS(t *testing.T) {
	f, pool := newFake(t, func(f *fakeSMTP) { f.implicitTLS = true })
	s := f.sender(pool, func(c *config.Mail) { c.TLS = config.MailTLS; c.Username, c.Password = "rapor", "gizli" })
	if err := s.Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err != nil {
		t.Fatal(err)
	}
	f.hold(t)
	if !f.authOverTLS[0] || strings.Contains(strings.Join(f.commands, " "), "STARTTLS") {
		t.Errorf("commands %v", f.commands)
	}
}

func TestSMTPPlain(t *testing.T) {
	f, pool := newFake(t, func(f *fakeSMTP) { f.offerTLS = false })
	// without SMTP_ALLOW_PLAIN no AUTH goes over a clear connection (config refuses it anyway)
	s := f.sender(pool, func(c *config.Mail) { c.TLS = config.MailPlain; c.Username, c.Password = "rapor", "gizli" })
	err := s.Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
	f.mu.Lock()
	clear := len(f.authData) > 0
	f.mu.Unlock()
	if err == nil || clear {
		t.Fatalf("AUTH in clear text: %v %q", err, f.authData)
	}
	s = f.sender(pool, func(c *config.Mail) {
		c.TLS = config.MailPlain
		c.AllowPlain = true
		c.Username, c.Password = "rapor", "gizli"
	})
	if err := s.Send(context.Background(), []string{"ayse@sirket.example"}, testMessage); err != nil {
		t.Fatal(err)
	}
	f.hold(t)
	if len(f.authOverTLS) != 1 || f.authOverTLS[0] {
		t.Errorf("auth %v", f.authOverTLS)
	}
}

func TestSMTPMessageStructure(t *testing.T) {
	f, pool := newFake(t, func(f *fakeSMTP) { f.auth = "" })
	if err := f.sender(pool, nil).Send(context.Background(), []string{"ayse@sirket.example", "mehmet@sirket.example"}, testMessage); err != nil {
		t.Fatal(err)
	}
	f.hold(t)
	for _, line := range strings.SplitAfter(string(f.data), "\n") {
		if len(line) > 998 {
			t.Errorf("a line of %d bytes", len(line))
		}
	}
	// (ReadDotBytes gave the lines with LF endings)
	m, err := mail.ReadMessage(strings.NewReader(string(f.data)))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	to, _ := m.Header.AddressList("To")
	from, _ := m.Header.AddressList("From")
	if subject != testMessage.Subject || len(to) != 2 || from[0].Address != "rapor@sirket.example" || m.Header.Get("Auto-Submitted") != "auto-generated" || m.Header.Get("Bcc") != "" {
		t.Errorf("headers %v", m.Header)
	}
	media, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || media != "multipart/alternative" {
		t.Fatalf("%s %v", media, err)
	}
	r := multipart.NewReader(m.Body, params["boundary"])
	for _, want := range []struct{ media, body string }{{"text/plain", "Merhaba dünya\nikinci satır"}, {"text/html", "<p>Merhaba dünya</p>"}} {
		part, err := r.NextPart() // decodes quoted-printable
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(part)
		if ct := part.Header.Get("Content-Type"); ct != want.media+"; charset=utf-8" || string(body) != want.body {
			t.Errorf("part %s: %q", ct, body)
		}
	}
	if _, err := r.NextPart(); err != io.EOF {
		t.Error("more than two parts")
	}
}

// No CR or LF reaches the conversation or a header: such a subject or
// address is refused before anything is dialled.
func TestSMTPRefusesInjection(t *testing.T) {
	f, pool := newFake(t)
	s := f.sender(pool, nil)
	for name, c := range map[string]struct {
		to      []string
		subject string
	}{
		"subject CRLF":     {[]string{"ayse@sirket.example"}, "Rapor\r\nBcc: x@dis.example"},
		"subject LF":       {[]string{"ayse@sirket.example"}, "Rapor\nBcc: x@dis.example"},
		"recipient CRLF":   {[]string{"ayse@sirket.example\r\nRCPT TO:<x@dis.example>"}, "Rapor"},
		"recipient name":   {[]string{"Ayse <ayse@sirket.example>"}, "Rapor"},
		"outside domain":   {[]string{"ayse@sirket.example", "x@dis.example"}, "Rapor"},
		"subdomain":        {[]string{"x@alt.sirket.example"}, "Rapor"},
		"no recipients":    {nil, "Rapor"},
		"empty subject":    {[]string{"ayse@sirket.example"}, ""},
		"recipient commas": {[]string{"ayse@sirket.example,x@dis.example"}, "Rapor"},
	} {
		msg := testMessage
		msg.Subject = c.subject
		if err := s.Send(context.Background(), c.to, msg); err == nil {
			t.Errorf("%s: sent", name)
		}
	}
	f.hold(t)
	if f.connections != 0 {
		t.Errorf("%d connections made for refused mail", f.connections)
	}
}

// A refused recipient's reply may repeat the address: it is logged by code only.
func TestDescribeHidesAddresses(t *testing.T) {
	f, pool := newFake(t, func(f *fakeSMTP) { f.auth = "" }, func(f *fakeSMTP) { f.rejectRcpt = "mehmet" })
	err := f.sender(pool, nil).Send(context.Background(), []string{"mehmet@sirket.example"}, testMessage)
	if err == nil {
		t.Fatal("sent")
	}
	if got := Describe(err); got != "SMTP reply 550" {
		t.Errorf("describe %q", got)
	}
}

// the only place that dials is Sender.Send, and only SMTP_HOST:SMTP_PORT
func TestSMTPDialsOnlyItsServer(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	n, _ := strconv.Atoi(port)
	accepted := make(chan struct{}, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			accepted <- struct{}{}
			bufio.NewReader(c).ReadByte()
			c.Close()
		}
	}()
	s := NewSender(config.Mail{Host: "127.0.0.1", Port: n, TLS: config.MailSTARTTLS, From: "rapor@sirket.example", AllowedDomains: []string{"sirket.example"}})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.Send(ctx, []string{"ayse@sirket.example"}, testMessage)
	select {
	case <-accepted:
	default:
		t.Error("did not dial SMTP_HOST:SMTP_PORT")
	}
}
