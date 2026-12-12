//go:build unix

package bundle

import (
	"os"
	"syscall"
)

func singleLink(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode().IsRegular() && info.Sys().(*syscall.Stat_t).Nlink == 1
}
