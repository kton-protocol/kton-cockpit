//go:build !windows

package flock_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// A lock file removed by its exclusive holder while another waited on it: the waiter ends up holding the file at
// the path, not the removed one, so a later TryLock sees it held (kton-review's nit on #329: readers' lock files go
// with their view).
func TestFlock_AWaiterOnARemovedLockFileHoldsTheOneAtThePath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "readers", "v.lock")
	unlock, err := flock.Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan func())
	go func() {
		u, err := flock.Shared(p)
		if err != nil {
			t.Error(err)
		}
		got <- u
	}()
	time.Sleep(200 * time.Millisecond) // the waiter has opened the file and waits on it
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	unlock()
	var waiter func()
	select {
	case waiter = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter never got the lock")
	}
	defer waiter()
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the waiter holds no file at the path: %v", err)
	}
	u, held, err := flock.TryLock(p)
	if err != nil {
		t.Fatal(err)
	}
	if !held {
		u()
		t.Fatal("a drop took the lock while the waiter holds it: the waiter holds the removed file")
	}
}

// Every way of locking takes the file again when the one it opened is gone by the time it holds it.
func TestFlock_EveryLockHoldsTheFileAtThePath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	for name, take := range map[string]func() (func(), error){
		"Lock":   func() (func(), error) { return flock.Lock(p) },
		"Shared": func() (func(), error) { return flock.Shared(p) },
		"TryLock": func() (func(), error) {
			u, held, err := flock.TryLock(p)
			if held {
				t.Fatal("TryLock: held by nobody")
			}
			return u, err
		},
	} {
		u, err := take()
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s: no file at the path: %v", name, err)
		}
		_ = os.Remove(p)
		u()
	}
}

// A lock file removed and written anew while a waiter waits on it: the waiter ends on the new file, which a later
// drop sees held (kton-review N1 on #343; the removed-file case alone passes through the not-exist branch).
func TestFlock_AWaiterOnAReplacedLockFileHoldsTheNewOne(t *testing.T) {
	p := filepath.Join(t.TempDir(), "readers", "v.lock")
	unlock, err := flock.Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan func())
	go func() {
		u, err := flock.Shared(p)
		if err != nil {
			t.Error(err)
		}
		got <- u
	}()
	time.Sleep(200 * time.Millisecond) // the waiter has opened the file and waits on it
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o644); err != nil { // a new file at the path; nobody holds it
		t.Fatal(err)
	}
	unlock()
	var waiter func()
	select {
	case waiter = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter never got the lock")
	}
	defer waiter()
	u, held, err := flock.TryLock(p)
	if err != nil {
		t.Fatal(err)
	}
	if !held {
		u()
		t.Fatal("a drop took the lock while the waiter holds it: the waiter holds the replaced file")
	}
}

// TryShared takes a shared lock beside other shared holders, and does not wait while someone holds it exclusively.
func TestFlock_TrySharedIsRefusedOnlyByAnExclusiveHolder(t *testing.T) {
	p := filepath.Join(t.TempDir(), "busy.lock")
	a, err := flock.Shared(p)
	if err != nil {
		t.Fatal(err)
	}
	b, held, err := flock.TryShared(p)
	if err != nil || held {
		t.Fatalf("a second shared holder was refused: held %v, %v", held, err)
	}
	b()
	a()
	x, err := flock.Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	defer x()
	if u, held, err := flock.TryShared(p); err != nil || !held {
		if u != nil {
			u()
		}
		t.Fatalf("a shared lock was taken while held exclusively: held %v, %v", held, err)
	}
}
