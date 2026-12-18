package datafile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// EnvDir makes dir/envs/<id> 0700 for a valid id only, and writes through no
// symbolic link or file in its place.
func TestEnvDir(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"", "..", "../x", "a/b", "Prod", "-x", "a.b", "abcdefghijklmnopqrstu"} {
		if _, err := EnvDir(dir, id); err == nil {
			t.Errorf("id %q accepted", id)
		}
	}
	if _, err := EnvDir("", "prod"); err == nil {
		t.Error("no data dir accepted")
	}
	path, err := EnvDir(dir, "prod")
	if err != nil || path != filepath.Join(dir, "envs", "prod") {
		t.Fatalf("%q %v", path, err)
	}
	for _, p := range []string{path, filepath.Dir(path)} {
		if info, err := os.Lstat(p); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", p, info.Mode(), err)
		}
	}
	if again, err := EnvDir(dir, "prod"); err != nil || again != path {
		t.Errorf("second call: %q %v", again, err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "envs", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "envs", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"link", "file"} {
		if _, err := EnvDir(dir, id); err == nil {
			t.Errorf("%s accepted", id)
		}
	}
}

// Restore renames back the newest set-aside copy when the file is missing
// and decode accepts it; never an older copy, never over an existing file.
func TestRestore(t *testing.T) {
	ok := func(data []byte) error {
		if string(data) != "good" {
			return errors.New("bad")
		}
		return nil
	}
	put := func(dir, name, data string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if restored, err := Restore(dir, "x.json", 10, ok); restored || err != nil {
		t.Errorf("nothing set aside: %t %v", restored, err)
	}
	put(dir, "x.json.bad-9", "good")
	put(dir, "x.json.bad-10", "bad")
	if restored, err := Restore(dir, "x.json", 10, ok); restored || err != nil {
		t.Errorf("newest is bad: %t %v", restored, err)
	}
	put(dir, "x.json.bad-11", "good")
	put(dir, "x.json.bad-12", "goodgoodgood") // too large
	if restored, _ := Restore(dir, "x.json", 10, ok); restored {
		t.Error("a file over the limit was restored")
	}
	os.Remove(filepath.Join(dir, "x.json.bad-12"))
	if restored, err := Restore(dir, "x.json", 10, ok); !restored || err != nil {
		t.Fatalf("not restored: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "x.json")); string(data) != "good" {
		t.Errorf("x.json = %q", data)
	}
	put(dir, "x.json.bad-13", "good")
	if restored, _ := Restore(dir, "x.json", 10, ok); restored {
		t.Error("restored over an existing file")
	}
}
