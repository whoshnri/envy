//go:build !unix

package store

import (
	"io/fs"
	"os"
)

func preserveOwner(*os.File, fs.FileInfo) {}
