//go:build unix

package mcpbin

import "syscall"

// A regular file can be replaced by a FIFO between Stat and OpenFile.
const contractNonblock = syscall.O_NONBLOCK
