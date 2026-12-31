// Package flock provides a cross-process exclusive lock keyed on a path.
package flock

import (
	"errors"
	"time"
)

// ErrTimeout is returned when the lock could not be acquired in time.
var ErrTimeout = errors.New("timed out waiting for lock")

const pollInterval = 20 * time.Millisecond

// Acquire takes an exclusive lock on lockPath, waiting up to timeout.
// The returned release func must be called exactly once.
func Acquire(lockPath string, timeout time.Duration) (release func(), err error) {
	return acquire(lockPath, time.Now().Add(timeout))
}
