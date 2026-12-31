//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package flock

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// staleAfter bounds how long a lock file left by a crashed process can block
// others. Operations take milliseconds, so this is very conservative.
const staleAfter = 30 * time.Second

// acquire falls back to O_EXCL creation on platforms without flock(2)
// (notably Windows).
func acquire(path string, deadline time.Time) (func(), error) {
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) > staleAfter {
			os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, ErrTimeout
		}
		time.Sleep(pollInterval)
	}
}
