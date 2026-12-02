//go:build !linux && !darwin

package filestamp

import "io/fs"

func sysChangeTime(fs.FileInfo) int64 { return 0 }
