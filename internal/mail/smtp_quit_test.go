package mail

import (
	"context"
	"net"
	"net/textproto"
	"strings"
	"testing"

	"monitor/internal/config"
)

// A server that took the mail (250 after DATA) and then hangs up on QUIT, or
// answers it with an error: the mail went out, so Send reports no failure
// (the scheduler would send it again up to MaxAttempts times). A refused DATA
// is still a failure.
func TestSendAfterAcceptedDataIgnoresQuit(t *testing.T) {
	for name, c := range map[string]struct {
		dataReply, quitReply string
		wantErr              bool
	}{
		"hang up on QUIT":  {"250 queued", "", false},
		"QUIT error":       {"250 queued", "421 closing", false},
		"DATA refused 554": {"554 5.7.1 refused", "221 bye", true},
		"DATA later 451":   {"451 4.3.0 try later", "221 bye", true},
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
						ehlo(tp)
					case "DATA":
						tp.PrintfLine("354 go on")
						if _, err := tp.ReadDotBytes(); err != nil {
							return
						}
						tp.PrintfLine("%s", c.dataReply)
					case "QUIT":
						if c.quitReply != "" {
							tp.PrintfLine("%s", c.quitReply)
						}
						return
					default:
						tp.PrintfLine("250 ok")
					}
				}
			})
			plain := func(m *config.Mail) { m.TLS, m.Username, m.Password = config.MailPlain, "", "" }
			err := s.sender(nil, plain).Send(context.Background(), []string{"ayse@sirket.example"}, testMessage)
			if (err != nil) != c.wantErr {
				t.Errorf("err %v, want an error %v (commands %s)", err, c.wantErr, s.commands())
			}
		})
	}
}
