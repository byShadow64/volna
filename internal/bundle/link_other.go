//go:build !windows && !unix

package bundle

import "os"

// Unsupported staging filesystems cannot prove an exclusive link count.
func singleLink(*os.File) bool { return false }
