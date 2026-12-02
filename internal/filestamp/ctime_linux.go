//go:build linux

package filestamp

import (
	"io/fs"
	"syscall"
)

func sysChangeTime(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int64(st.Ctim.Sec)*1e9 + int64(st.Ctim.Nsec) //nolint:unconvert // int32 on some platforms
	}
	return 0
}
