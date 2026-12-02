//go:build darwin

package filestamp

import (
	"io/fs"
	"syscall"
)

func sysChangeTime(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int64(st.Ctimespec.Sec)*1e9 + int64(st.Ctimespec.Nsec) //nolint:unconvert // int32 on some platforms
	}
	return 0
}
