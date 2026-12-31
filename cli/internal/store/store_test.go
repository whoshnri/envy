package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/whoshnri/envy/cli/internal/dotenv"
	"github.com/whoshnri/envy/cli/internal/flock"
)

var opt = Options{LockTimeout: 10 * time.Second}

func write(t *testing.T, path, s string, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), perm); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func edit(k, v string, m dotenv.Mode) []dotenv.Edit {
	return []dotenv.Edit{{Key: k, Value: []byte(v), Mode: m}}
}

func TestApplySetAndReplace(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	write(t, p, "A=1\n", 0o640)

	if _, err := Apply(p, edit("A", "2", dotenv.ReplaceOnly), opt); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(p, edit("B", "3", dotenv.Upsert), opt); err != nil {
		t.Fatal(err)
	}
	if got := read(t, p); got != "A=2\nB=3\n" {
		t.Fatalf("got %q", got)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("perm = %v, want 0640", fi.Mode().Perm())
	}
	assertClean(t, dir, ".env")
}

func TestReplaceMissingLeavesFileUntouched(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	write(t, p, "A=1\n", 0o600)
	before, _ := os.Stat(p)

	_, err := Apply(p, edit("NOPE", "x", dotenv.ReplaceOnly), opt)
	if !errors.Is(err, ErrMissing) {
		t.Fatalf("err = %v", err)
	}
	after, _ := os.Stat(p)
	if !os.SameFile(before, after) || read(t, p) != "A=1\n" {
		t.Fatal("file was modified")
	}
	assertClean(t, dir, ".env")
}

func TestSetCreatesFileWithPrivatePerms(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	if _, err := Apply(p, edit("A", "1", dotenv.Upsert), opt); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 || read(t, p) != "A=1\n" {
		t.Fatalf("perm=%v content=%q", fi.Mode().Perm(), read(t, p))
	}
}

func TestSymlinkIsFollowed(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.env")
	link := filepath.Join(dir, ".env")
	write(t, real, "A=1\n", 0o600)
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if _, err := Apply(link, edit("A", "2", dotenv.Upsert), opt); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink was replaced by a regular file")
	}
	if got := read(t, real); got != "A=2\n" {
		t.Fatalf("got %q", got)
	}
}

func TestConcurrentWritersLoseNothing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	write(t, p, "", 0o600)

	const n = 40
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := Apply(p, edit(fmt.Sprintf("K%02d", i), "v", dotenv.Upsert), opt)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	keys, err := Keys(p)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(keys)
	if len(keys) != n {
		t.Fatalf("got %d keys, want %d: lost updates", len(keys), n)
	}
	assertClean(t, dir, ".env")
}

func TestLockTimeout(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	write(t, p, "A=1\n", 0o600)
	release, err := flock.Acquire(p+".envy.lock", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = Apply(p, edit("A", "2", dotenv.Upsert), Options{LockTimeout: 100 * time.Millisecond})
	if !errors.Is(err, flock.ErrTimeout) {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckUnchangedDetectsExternalWrite(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	write(t, p, "A=1\n", 0o600)
	before, _ := os.Stat(p)
	write(t, p, "A=1\nB=from-editor\n", 0o600)
	if err := checkUnchanged(p, before); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
}

// assertClean checks no temp or lock files were left behind.
func assertClean(t *testing.T, dir string, want ...string) {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, want) {
		t.Fatalf("directory contains %v, want %v", names, want)
	}
}
