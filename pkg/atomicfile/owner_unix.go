//go:build !windows

package atomicfile

import (
	"io/fs"
	"os"
	"syscall"
)

func links(info fs.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}

// keepOwner gives the new file the old one's owner and group; only root
// can (sudo cpictl …: a file of another user or group).
func keepOwner(name string, info fs.FileInfo) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 {
		return
	}
	_ = os.Lchown(name, int(st.Uid), int(st.Gid))
}
