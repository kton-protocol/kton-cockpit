//go:build linux || openbsd || solaris || illumos

package binaries

import (
	"os"
	"syscall"
)

const haveCtime = true

// ctimeOf is the file's status-change time in nanoseconds, from the stat already made.
func ctimeOf(fi os.FileInfo) (int64, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	sec, nsec := st.Ctim.Unix()
	return sec*1e9 + nsec, true
}
