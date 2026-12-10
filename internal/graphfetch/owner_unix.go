//go:build unix

package graphfetch

import (
	"os"
	"syscall"
)

// openFlags: the copy is opened without following a link, and a FIFO put in
// its place does not block the open.
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// ownedByOther tells a file or folder that belongs to another user.
func ownedByOther(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) != os.Geteuid()
}
