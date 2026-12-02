package binaries_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A union read opens the sources' clones in place, and a pull resets them (rewriting their store files):
// the pull waits for a read that is open, and a read waits for a pull under way (kton-review F2 on #328).
func TestFederation_APullAndAUnionReadTakeTurns(t *testing.T) {
	ctx := context.Background()
	_, ours, _, _ := pair(t, "")
	const wait = 300 * time.Millisecond

	// A read is open: the pull's lock waits until it is done.
	inside, release := make(chan struct{}), make(chan struct{})
	reset := binaries.SetUnionOpening(func() { close(inside); <-release })
	read := make(chan error, 1)
	go func() { _, err := binaries.OpenUnion(ctx, ours); read <- err }()
	<-inside
	pulled := make(chan func(), 1)
	go func() {
		unlock, err := binaries.LockSources(ours)
		if err != nil {
			t.Error(err)
			unlock = func() {}
		}
		pulled <- unlock
	}()
	select {
	case <-pulled:
		t.Fatal("a pull went ahead while a read had the sources open")
	case <-time.After(wait):
	}
	close(release)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	(<-pulled)()
	reset()

	// A pull is under way: a read waits until it is done.
	unlock, err := binaries.LockSources(ours)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, err := binaries.OpenUnion(ctx, ours); read <- err }()
	select {
	case <-read:
		t.Fatal("a read went ahead while a pull held the sources")
	case <-time.After(wait):
	}
	unlock()
	if err := <-read; err != nil {
		t.Fatal(err)
	}
}

// UnionResolves opens the sources' clones in place too: while it reads them, a pull waits (kton-review,
// follow-up on #328). Without the shared hold the hook never runs and the test fails.
func TestFederation_APullWaitsForUnionResolves(t *testing.T) {
	ctx := context.Background()
	_, ours, _, _ := pair(t, "")
	if _, err := binaries.Inputs(ctx, ours); err != nil {
		t.Fatal(err)
	}
	inside, release := make(chan struct{}), make(chan struct{})
	binaries.SourcesHeld = func() { close(inside); <-release }
	defer func() { binaries.SourcesHeld = nil }()
	done := make(chan error, 1)
	go func() {
		_, err := binaries.New(ours).UnionResolves(ctx, "sha256:"+strings.Repeat("0", 64))
		done <- err
	}()
	select {
	case <-inside:
	case <-time.After(30 * time.Second):
		t.Fatal("UnionResolves never held the sources")
	}
	binaries.SourcesHeld = nil
	pulled := make(chan func(), 1)
	go func() {
		unlock, err := binaries.LockSources(ours)
		if err != nil {
			t.Error(err)
			unlock = func() {}
		}
		pulled <- unlock
	}()
	select {
	case <-pulled:
		t.Fatal("a pull went ahead while UnionResolves had the sources open")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	(<-pulled)()
}
