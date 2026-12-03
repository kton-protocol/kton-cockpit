//go:build !windows

package flock

import (
	"os"
	"syscall"
)

const oNoFollow = syscall.O_NOFOLLOW

// lockFile takes the lock on f: exclusive or shared, waiting for it or not. held is true when it did not wait and
// another holder has it.
func lockFile(f *os.File, exclusive, wait bool) (held bool, err error) {
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	if !wait {
		how |= syscall.LOCK_NB
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		if !wait && err == syscall.EWOULDBLOCK {
			return true, nil
		}
		return false, err
	}
	return false, nil
}

func unlockFile(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
