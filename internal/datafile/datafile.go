// Package datafile holds the app's only file writes: whole JSON files in
// REPORT_DATA_DIR, the directory of its own volume (report.json, pages.json
// and mail.json; a remote environment's report.json and shares.json in
// envs/<id>, EnvDir). Nothing else is written, here or anywhere.
package datafile

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// KeptBadFiles is how many <name>.bad-* files are kept, newest first.
const KeptBadFiles = 3

// Load reads dir/name and hands its content to decode. A missing file is an
// empty start (decode is not called). Leftover temporary files of an
// interrupted Save are removed first. A file decode refuses is not used and
// never overwritten: it is renamed to <name>.bad-<unix> (of such files the
// KeptBadFiles newest are kept) and an error says so. writable is false when
// the file is still in the way (it could not be read or set aside): then
// nothing should be written until the next start.
func Load(dir, name string, maxSize int, now time.Time, decode func([]byte) error) (writable bool, err error) {
	temps, _ := filepath.Glob(filepath.Join(dir, "."+name+"-*.tmp"))
	for _, temp := range temps {
		if removeErr := os.Remove(temp); removeErr != nil {
			log.Printf("%s: %v", name, removeErr)
		}
	}
	path := filepath.Join(dir, name)
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(maxSize)+1))
	file.Close()
	if err != nil {
		return false, err
	}
	if len(data) > maxSize {
		err = fmt.Errorf("larger than %d bytes", maxSize)
	} else {
		err = decode(data)
	}
	if err == nil {
		return true, nil
	}
	log.Printf("%s: %s is not valid (%v); starting empty", name, path, err)
	bad := path + ".bad-" + strconv.FormatInt(now.Unix(), 10)
	if renameErr := os.Rename(path, bad); renameErr != nil {
		return false, fmt.Errorf("invalid file, and setting it aside failed: %w", renameErr)
	}
	old, _ := filepath.Glob(path + ".bad-*")
	slices.SortFunc(old, func(a, b string) int { return cmp.Compare(badTime(b), badTime(a)) })
	for _, stale := range old[min(len(old), KeptBadFiles):] {
		if removeErr := os.Remove(stale); removeErr != nil {
			log.Printf("%s: %v", name, removeErr)
		}
	}
	return true, fmt.Errorf("invalid file, set aside as %s: %w", filepath.Base(bad), err)
}

// badTime is the unix time in a <name>.bad-<unix> file name (0 if none).
func badTime(name string) int64 {
	n, _ := strconv.ParseInt(name[strings.LastIndex(name, "-")+1:], 10, 64)
	return n
}

// envID is the id rule of an environment (internal/environments): no dot,
// no slash, so EnvDir stays one level under dir/envs.
var envID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,19}$`)

// EnvDir is dir/envs/<id>, the data directory of a remote environment,
// created 0700 (with dir/envs) when missing. A path there that is not a
// directory, a symbolic link included, is an error: nothing is written through it.
func EnvDir(dir, id string) (string, error) {
	if dir == "" || !envID.MatchString(id) {
		return "", fmt.Errorf("environment id %.40q is not valid", id)
	}
	path := dir
	for _, part := range []string{"envs", id} {
		path = filepath.Join(path, part)
		if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		if info, err := os.Lstat(path); err != nil || !info.IsDir() {
			return "", fmt.Errorf("%s is not a directory", path)
		}
	}
	return path, nil
}

// Restore puts back dir/name when it is missing and its newest set-aside
// copy (<name>.bad-<unix>) is one decode accepts: a file a newer build wrote,
// set aside by an older one after a rollback, comes back on the roll forward.
// It reports whether it renamed one; an older set-aside copy is never tried.
func Restore(dir, name string, maxSize int, decode func([]byte) error) (bool, error) {
	path := filepath.Join(dir, name)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	bad, _ := filepath.Glob(path + ".bad-*")
	if len(bad) == 0 {
		return false, nil
	}
	newest := slices.MaxFunc(bad, func(a, b string) int { return cmp.Compare(badTime(a), badTime(b)) })
	file, err := os.Open(newest)
	if err != nil {
		return false, err
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(maxSize)+1))
	file.Close()
	if err != nil || len(data) > maxSize || decode(data) != nil {
		return false, err // still refused: it stays set aside
	}
	if err := os.Rename(newest, path); err != nil {
		return false, err
	}
	return true, nil
}

// Save writes data as dir/name: a temporary file in the same directory
// (0600, created by os.CreateTemp), synced, then renamed over the old one, so
// a crash leaves the old file or the new one, never half of one.
func Save(dir, name string, maxSize int, data []byte) error {
	if len(data) > maxSize {
		return fmt.Errorf("%s would be %d bytes, more than %d", name, len(data), maxSize)
	}
	temp, err := os.CreateTemp(dir, "."+name+"-*.tmp")
	if err != nil {
		return err
	}
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(temp.Name())
	}
	return err
}
