package pages

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"monitor/internal/datafile"
	"monitor/internal/mail"
	"monitor/internal/screens"
)

// Reading mail.json at start: the file, its strict decode and the one-time
// move of an old pages.json "mail" key into it.

// mailFile is the mail book's file in REPORT_DATA_DIR.
const mailFile = "mail.json"

// openMail reads dir/mail.json (see datafile.Load): strictly, every rule of
// mail.Book.Check. Writes to it stay off while it cannot be read or set aside.
// Only UseMail calls it: with mail off, mail.json is never read, cleaned or
// set aside, so a rollback to a build with mail off keeps it as it is.
func (s *Store) openMail() {
	if s.dir == "" {
		return
	}
	// a mail.json an older build set aside (an environment, a width or the wide
	// layout, after a rollback to 0.0.52) comes back when this build reads it (datafile.Restore)
	restored, err := datafile.Restore(s.dir, mailFile, maxFile, func(data []byte) error {
		_, _, err := decodeBook(data)
		return err
	})
	if err != nil {
		log.Printf("mail: restoring a set-aside %s: %v", mailFile, err)
	} else if restored {
		log.Printf("mail: %s was missing; restored its newest set-aside copy, which this build reads", mailFile)
	}
	writable, err := datafile.Load(s.dir, mailFile, maxFile, time.Now(), func(data []byte) error {
		b, moved, err := decodeBook(data)
		if err == nil {
			for _, m := range moved {
				log.Printf("mail: %s", m)
			}
			s.read.Lock()
			s.mailBook = b
			s.read.Unlock()
		}
		return err
	})
	if err != nil {
		log.Printf("mail: %v", err)
	}
	s.mailEditable = writable
}

// decodeBook reads mail.json strictly, every rule of mail.Book.Check, once a
// template on a newer built-in's id is moved aside (moved, mail.Book.Unshadow).
// A schedule's or a section's environment is checked for its form only: one no
// longer listed stops the schedules that would show it (deliver), not the file.
func decodeBook(data []byte) (b mail.Book, moved []string, err error) {
	if err := screens.Strict(data, &b); err != nil {
		return b, nil, err
	}
	moved = b.Unshadow()
	return b, moved, b.Check()
}

// moveMail moves the "mail" object a build of 0.0.52 before mail.json kept in
// pages.json (dev and test installs only; 0.0.52 was released with mail.json)
// into mail.json, as it is: a bad one is then set aside as mail.json, never
// as pages.json. A mail.json already there wins (a move whose pages.json write
// failed). Then pages.json is written without it; on a failure it keeps it
// until the next start.
func (s *Store) moveMail(legacy json.RawMessage) {
	_, err := os.Stat(filepath.Join(s.dir, mailFile))
	switch {
	case err == nil:
		log.Printf("mail: pages.json and %s both hold mail; %s is kept", mailFile, mailFile)
	case errors.Is(err, os.ErrNotExist):
		err = nil
		if string(legacy) != "null" {
			err = datafile.Save(s.dir, mailFile, maxFile, legacy)
		}
	}
	if err == nil {
		err = s.write(func(*file) error { return nil })
	}
	if err != nil {
		log.Printf("mail: moving the mail of pages.json to %s: %v", mailFile, err)
		return
	}
	log.Printf("mail: moved the mail templates and schedules from pages.json to %s", mailFile)
}
