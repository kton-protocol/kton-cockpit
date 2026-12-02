//go:build !(linux || openbsd || solaris || illumos || darwin || freebsd || netbsd)

package binaries

import "os"

// No ctime here (Windows, among others): ReadStat is the kernel's full position (stat.go, fullStat).
const haveCtime = false

func ctimeOf(os.FileInfo) (int64, bool) { return 0, false }
