//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package flock

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// acquire uses flock(2) on a sidecar file. The kernel drops the lock if the
// process dies, so a crash can never leave the env file permanently locked.
//
// The lock file is removed on release so it doesn't litter the project. To do
// that safely, after locking we check the path still points at the inode we
// hold; if another process unlinked it in between, we retry on the new file.
func acquire(path string, deadline time.Time) (func(), error) {
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, err
		}
		for {
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if err == nil {
				break
			}
			if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
				f.Close()
				return nil, err
			}
			if time.Now().After(deadline) {
				f.Close()
				return nil, ErrTimeout
			}
			time.Sleep(pollInterval)
		}
		held, err1 := f.Stat()
		cur, err2 := os.Stat(path)
		if err1 == nil && err2 == nil && os.SameFile(held, cur) {
			return func() {
				os.Remove(path) // unlink while still holding the lock
				f.Close()       // closing releases the flock
			}, nil
		}
		f.Close()
	}
}
