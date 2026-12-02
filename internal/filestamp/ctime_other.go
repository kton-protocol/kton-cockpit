//go:build !linux && !darwin

package filestamp

import "io/fs"

func changeTime(fs.FileInfo) int64 { return 0 }
