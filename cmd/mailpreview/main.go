// Command mailpreview renders one mail template with the fixed sample data
// (mail.Sample) for as many days as the template's period,
// for the web demo's preview of a custom template (web/vite.config.ts). It is
// a development tool: it is not built into the image (the Dockerfile builds
// ./cmd/dashboard only), and it opens no file and no network connection.
//
//	go run ./cmd/mailpreview < template.json > mail.html
//
// Input: one template JSON on stdin, at most 64 KiB, decoded strictly (an
// unknown field is refused) and checked as the server checks a saved one
// (sections may be "width": "half" or, with "layout": "wide", "third", and
// name an "environment").
// The sample has two environments (mail.SampleSources): "prod2", "Prod2 (UAT)",
// the default and the schedule's, and "prod", "Prod", with other figures; a
// section naming another id shows no data, as the server shows none of an
// environment it does not list. A template with a section on "@default" (the
// default environment) is drawn as scheduled on "prod" (mail.SampleSourcesFor),
// so it shows Prod beside Prod2 (UAT).
// Output: the mail's HTML on stdout, exit 0. Invalid input: a message on
// stderr, exit 2; a rendering failure: exit 1.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"monitor/internal/mail"
)

const maxInput = 64 << 10

func main() { os.Exit(run(os.Stdin, os.Stdout, os.Stderr)) }

func run(in io.Reader, out, errs io.Writer) int {
	t, err := read(in)
	if err != nil {
		fmt.Fprintln(errs, "mailpreview: invalid template:", err)
		return 2
	}
	// as many days as the template covers
	msg, err := mail.RenderSources(t, mail.SampleSourcesFor(t), "", mail.SampleTime())
	if err == nil {
		_, err = out.Write(msg.HTML)
	}
	if err != nil {
		fmt.Fprintln(errs, "mailpreview:", err)
		return 1
	}
	return 0
}

// read decodes and checks one template; id and builtin, as the server's
// answers carry them, are taken and ignored.
func read(in io.Reader) (mail.Template, error) {
	data, err := io.ReadAll(io.LimitReader(in, maxInput+1))
	if err != nil {
		return mail.Template{}, err
	}
	if len(data) > maxInput {
		return mail.Template{}, errors.New("larger than 64 KiB")
	}
	var t mail.Template
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&t); err != nil {
		return mail.Template{}, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return mail.Template{}, errors.New("unexpected data after the template")
	}
	t.ID, t.Builtin = "", false
	return t, mail.CheckTemplate(t)
}
