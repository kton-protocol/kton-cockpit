package oxigraph

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// kton-review #689 at 40315e3d: a dropped request whose context ends while it waits to re-take busy.lock after
// the restart (another restart holds it) fails with its context's error; it does not panic.
func TestReview689_ARequestCutOffWhileRetakingBusyFailsWithoutPanic(t *testing.T) {
	dir := t.TempDir()
	srv := busyDaemon(t, time.Now(), 0)
	writeLock(t, dir, lock{Container: containerPrefix + "x", URL: srv.URL, Image: "img", Schema: Schema})
	restart, err := flock.Lock(filepath.Join(dir, "daemon.lock"))
	if err != nil {
		t.Fatal(err)
	}
	d := &Daemon{URL: "http://127.0.0.1:1", Dir: dir}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	type outcome struct {
		err   error
		panic any
	}
	got := make(chan outcome, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				got <- outcome{panic: p}
			}
		}()
		_, err := d.request(ctx, "/query", "text/csv", "query", "SELECT * WHERE { ?s ?p ?o }")
		got <- outcome{err: err}
	}()
	time.Sleep(300 * time.Millisecond)         // dropped, out of flight, waiting for the restart
	busyHeld, err := flock.Lock(busyLock(dir)) // the next restart's optimize holds busy.lock
	if err != nil {
		t.Fatal(err)
	}
	restart()
	defer busyHeld()
	select {
	case r := <-got:
		if r.panic != nil {
			t.Fatalf("the request panicked: %v", r.panic)
		}
		if r.err == nil {
			t.Fatal("want the context's error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the request never came back")
	}
}
