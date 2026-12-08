package mcpdev

import (
	"io/fs"
	"syscall"
)

func fileIdentity(info fs.FileInfo) (inode uint64, ctime int64, available bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return uint64(stat.Ino), stat.Ctimespec.Nano(), true
}
