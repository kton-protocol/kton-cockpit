//go:build windows

package flock

import (
	"os"

	"golang.org/x/sys/windows"
)

// Windows has no O_NOFOLLOW.
const oNoFollow = 0

// lockFile takes the lock on f: exclusive or shared, waiting for it or not. held is true when it did not wait and
// another holder has it.
func lockFile(f *os.File, exclusive, wait bool) (held bool, err error) {
	var how uint32
	if exclusive {
		how |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if !wait {
		how |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	if err := windows.LockFileEx(windows.Handle(f.Fd()), how, 0, 1, 0, new(windows.Overlapped)); err != nil {
		if !wait && err == windows.ERROR_LOCK_VIOLATION {
			return true, nil
		}
		return false, err
	}
	return false, nil
}

func unlockFile(f *os.File) {
	windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}
