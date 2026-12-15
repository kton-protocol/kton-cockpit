package flock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// A lock file may be removed by whoever holds it exclusively (a view's readers' lock goes with the view). Whoever
// waited on it meanwhile would then hold a lock on a file no path names, which nobody else sees: so a lock, once
// taken, is kept only while its file is still the one at the path; otherwise it is let go and taken again on the
// file there now. Removing a lock file is therefore safe only while holding it exclusively, and then a file that
// does not exist is one nobody holds.

// Lock holds an exclusive lock on path until the returned function is called. Two cockpits
// starting the daemon, or reading one registry into it, take turns.
func Lock(path string) (func(), error) {
	unlock, _, err := take(path, true, true)
	return unlock, err
}

// Shared holds a shared lock on path until the returned function is called: any number of holders at once,
// none while somebody holds it with Lock or TryLock. A query holds its view's this way, so a view is dropped
// only when no query reads it.
func Shared(path string) (func(), error) {
	unlock, _, err := take(path, false, true)
	return unlock, err
}

// TryLock takes the lock on path if no one holds it, without waiting: held is true when another
// process holds it. A build's marker uses it to tell a running build from one that was killed.
func TryLock(path string) (unlock func(), held bool, err error) {
	return take(path, true, false)
}

// TryShared takes a shared lock on path if no one holds it exclusively, without waiting: held is true when
// someone does. A request to the index daemon uses it to wait for a restart only while its context lasts.
func TryShared(path string) (unlock func(), held bool, err error) {
	return take(path, false, false)
}

func take(path string, exclusive, wait bool) (func(), bool, error) {
	for {
		f, err := open(path)
		if err != nil {
			return nil, false, err
		}
		held, err := lockFile(f, exclusive, wait)
		if err != nil || held {
			f.Close()
			return nil, held, err
		}
		same, err := stillAt(f, path)
		if err != nil {
			unlockFile(f)
			f.Close()
			return nil, false, err
		}
		if same {
			return func() { unlockFile(f); f.Close() }, false, nil
		}
		unlockFile(f) // removed while this waited: take the one at the path now
		f.Close()
	}
}

// stillAt says whether f is the file at path.
func stillAt(f *os.File, path string) (bool, error) {
	a, err := f.Stat()
	if err != nil {
		return false, err
	}
	b, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return os.SameFile(a, b), nil
}

// open opens the lock file, making its folder. Another user's lock file this one may not write is
// opened read-only: an exclusive lock does not need a writable handle, so two users of one checkout
// still take the same lock (kton-review X1 on #183).
func open(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// O_NOFOLLOW: a symlink planted at the lock's name is not followed to create or open another file
	// (kton-review N5 on #183).
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|oNoFollow, 0o666)
	if errors.Is(err, fs.ErrPermission) {
		return os.OpenFile(path, os.O_RDONLY|oNoFollow, 0)
	}
	return f, err
}

// InCheckout is the lock file name for the checkout at root: .kton/local/<name>.lock, the checkout's
// own and never shared, so every process writing to the checkout takes the same file, whatever its
// TMPDIR (kton-review X1 on #183).
func InCheckout(root, name string) string {
	return filepath.Join(root, ".kton", "local", name+".lock")
}
