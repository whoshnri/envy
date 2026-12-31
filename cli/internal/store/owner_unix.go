//go:build unix

package store

import (
	"io/fs"
	"os"
	"syscall"
)

// preserveOwner keeps the original uid/gid when envy runs as a different
// user (e.g. root). Best effort: an unprivileged chown failing is fine.
func preserveOwner(f *os.File, before fs.FileInfo) {
	if before == nil {
		return
	}
	if st, ok := before.Sys().(*syscall.Stat_t); ok {
		f.Chown(int(st.Uid), int(st.Gid))
	}
}
