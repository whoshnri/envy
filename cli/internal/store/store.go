// Package store applies edits to an env file on disk safely:
// locked against other envy processes, written atomically, and aborted if
// anything else modified the file mid-operation.
package store

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/whoshnri/envy/cli/internal/dotenv"
	"github.com/whoshnri/envy/cli/internal/flock"
)

var (
	ErrMissing  = errors.New("key not found")
	ErrConflict = errors.New("file was modified by another process during the operation; nothing was written")
)

type Options struct {
	LockTimeout time.Duration
}

// Apply applies all edits as one transaction: either every edit lands or the
// file is left untouched (e.g. when any ReplaceOnly key is missing).
func Apply(path string, edits []dotenv.Edit, opt Options) ([]dotenv.Result, error) {
	target := resolve(path)
	release, err := flock.Acquire(target+".envy.lock", opt.LockTimeout)
	if err != nil {
		return nil, err
	}
	defer release()

	var (
		src    io.Reader = bytes.NewReader(nil)
		before fs.FileInfo
		perm   fs.FileMode = 0o600
	)
	f, err := os.Open(target)
	switch {
	case err == nil:
		defer f.Close()
		if before, err = f.Stat(); err != nil {
			return nil, err
		}
		if !before.Mode().IsRegular() {
			return nil, errors.New(target + " is not a regular file")
		}
		perm, src = before.Mode().Perm(), f
	case errors.Is(err, fs.ErrNotExist):
		// set on a missing file creates it
	default:
		return nil, err
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".envy-*.tmp")
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		return nil, err
	}
	preserveOwner(tmp, before)

	res, err := dotenv.Rewrite(src, tmp, edits)
	if err != nil {
		return nil, err
	}
	for _, r := range res {
		if r.Outcome == dotenv.Missing {
			return res, ErrMissing
		}
	}
	if err := tmp.Sync(); err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := checkUnchanged(target, before); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return nil, err
	}
	committed = true
	syncDir(dir)
	return res, nil
}

// Keys lists key names. No lock is needed: writers replace the file with an
// atomic rename, so a reader always sees one complete version.
func Keys(path string) ([]string, error) {
	f, err := os.Open(resolve(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return dotenv.Keys(f)
}

// Lookup returns key's raw value (see dotenv.Lookup). Like Keys, it needs no
// lock. Callers must not print the result and should clear it when done.
func Lookup(path, key string) (raw []byte, found bool, err error) {
	f, err := os.Open(resolve(path))
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	return dotenv.Lookup(f, key)
}

// SameFile reports whether two paths refer to the same file after following
// symlinks. Missing files compare by cleaned path.
func SameFile(a, b string) bool {
	ra, rb := resolve(a), resolve(b)
	if ra == rb {
		return true
	}
	fa, errA := os.Stat(ra)
	fb, errB := os.Stat(rb)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// resolve follows symlinks so that the rename replaces the real file rather
// than clobbering the link with a regular file.
func resolve(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	return filepath.Clean(path)
}

// checkUnchanged catches writers that don't use envy's lock (editors, other
// tools) between our read and our rename.
func checkUnchanged(path string, before fs.FileInfo) error {
	now, err := os.Stat(path)
	if before == nil {
		if err == nil {
			return ErrConflict
		}
		return nil
	}
	if err != nil || !os.SameFile(before, now) ||
		!now.ModTime().Equal(before.ModTime()) || now.Size() != before.Size() {
		return ErrConflict
	}
	return nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync() // best effort; makes the rename durable on most filesystems
		d.Close()
	}
}
