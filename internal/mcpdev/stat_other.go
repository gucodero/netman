//go:build !darwin && !linux

package mcpdev

import "io/fs"

// Without native identity fields, compare contents on every catalog read.
func fileIdentity(fs.FileInfo) (inode uint64, ctime int64, available bool) {
	return 0, 0, false
}
