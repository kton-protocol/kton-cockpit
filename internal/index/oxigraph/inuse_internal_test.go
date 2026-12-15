package oxigraph

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// runsOfDaemons counts the daemons the fake engine was asked to start (not the one-off optimize).
func runsOfDaemons(log []string) (n int) {
	for _, c := range log {
		if strings.HasPrefix(c, "run -d ") {
			n++
		}
	}
	return n
}

// inUse holds dir's busy.lock shared, as a request to the daemon in flight does, until the returned func.
func inUse(t *testing.T, dir string) func() {
	t.Helper()
	unlock, err := flock.Shared(busyLock(dir))
	if err != nil {
		t.Fatal(err)
	}
	return unlock
}

// cockpit-runtime, 15.12., ai1: no daemon that answers is replaced under the queries it serves. A configuration
// asking for more memory than the daemon runs with restarts it only when nothing uses it; while a request is in
// flight it is kept, and used, and the raise waits.
func TestEnsure_AMemoryRaiseNeverRestartsADaemonInUse(t *testing.T) {
	for _, used := range []bool{true, false} {
		t.Run(map[bool]string{true: "in use", false: "unused"}[used], func(t *testing.T) {
			srv := busyDaemon(t, time.Now(), 0)
			dir, _, fake, _, cfg := busySetup(t, "running", srv)
			cfg.Raw.Index.Memory = "8g" // the lock says the default
			fresh := busyDaemon(t, time.Now(), 0)
			if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(fresh.URL, "http://")), 0o644); err != nil {
				t.Fatal(err)
			}
			if used {
				defer inUse(t, dir)()
			}
			d, err := Ensure(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			log := engineLog(t, fake)
			restarted := runsOfDaemons(log) > 0
			if restarted == used || (d.URL == srv.URL) != used {
				t.Fatalf("in use %v: restarted %v, Ensure returned %s (running %s):\n%s", used, restarted, d.URL, srv.URL, strings.Join(log, "\n"))
			}
			if used && commands(log, "rm")+commands(log, "stop") > 0 {
				t.Fatalf("the daemon in use was acted on:\n%s", strings.Join(log, "\n"))
			}
		})
	}
}

// A flush (before a build, between a build's steps, a sweep's) restarts the daemon. While a request is in flight
// it does not: under 1.5 times its threshold it is put off (the idle flush or a later build does it), and above
// it waits for the requests in flight to end, then flushes, so nothing in flight is cut off or dropped.
func TestFlush_NeverRestartsUnderARequestInFlight(t *testing.T) {
	defer func(was int64) { flushThreshold = was }(flushThreshold)
	flushThreshold = 1 << 10
	defer func(was time.Duration) { flushWait = was }(flushWait)
	flushWait = 5 * time.Second
	for _, c := range []struct {
		name    string
		wal     int64
		flushed bool
	}{
		{"under the ceiling", 1400, false},
		{"over the ceiling", 4 << 10, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := busyDaemon(t, time.Now(), 0)
			dir, _, fake, _, _ := busySetup(t, "running", srv)
			if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(srv.URL, "http://")), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "store", "000001.log"), make([]byte, c.wal), 0o644); err != nil {
				t.Fatal(err)
			}
			release := inUse(t, dir)
			ended := make(chan time.Time, 1)
			go func() {
				time.Sleep(700 * time.Millisecond) // the request in flight ends
				ended <- time.Now()
				release()
			}()
			d := &Daemon{URL: srv.URL, Dir: dir}
			f := d.flushIfLarge(context.Background(), -1)
			at := time.Now()
			end := <-ended
			log := engineLog(t, fake)
			if (f != nil) != c.flushed || (runsOfDaemons(log) > 0) != c.flushed {
				t.Fatalf("flushed %v, want %v:\n%s", f != nil, c.flushed, strings.Join(log, "\n"))
			}
			if c.flushed && at.Before(end) {
				t.Fatalf("restarted at %s, before the request in flight ended at %s", at, end)
			}
			if !c.flushed && at.After(end) {
				t.Fatalf("a flush put off waited for the request in flight (returned %s after it ended)", at.Sub(end))
			}
		})
	}
}

// Asks that come together for the same view take turns on its build lock: the second waits for the first's build
// (and then finds the view kept), or returns when its context ends.
func TestLockViewBuild_OneBuildOfAViewAtATime(t *testing.T) {
	d := &Daemon{Dir: t.TempDir()}
	unlock, err := d.lockViewBuild(context.Background(), "v1")
	if err != nil {
		t.Fatal(err)
	}
	other, err := d.lockViewBuild(context.Background(), "v2")
	if err != nil {
		t.Fatal(err)
	}
	other()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := d.lockViewBuild(ctx, "v1"); err == nil {
		t.Fatal("a second build of the view did not wait for the first")
	}
	got := make(chan error, 1)
	go func() {
		u, err := d.lockViewBuild(context.Background(), "v1")
		if err == nil {
			u()
		}
		got <- err
	}()
	time.Sleep(200 * time.Millisecond)
	unlock()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting build never got the lock")
	}
}

// kton-review N2 on #689: a restart holds busy.lock exclusively through its optimize (a minute or two). A request
// whose context ends meanwhile returns then, with its context's error, instead of waiting for the restart.
func TestBusy_ARequestWaitsForARestartOnlyWhileItsContextLasts(t *testing.T) {
	d := &Daemon{Dir: t.TempDir()}
	restart, err := flock.Lock(busyLock(d.Dir))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := d.busy(ctx); err == nil {
		t.Fatal("a request went in flight while a restart held busy.lock")
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("its context ended at 200ms, it returned after %s", took)
	}
	restart()
	done, err := d.busy(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	done()
}

// kton-review N1 on #689: a request the daemon dropped waits for the daemon lock (the restart) out of flight. A
// restart holds the daemon lock and waits for busy.lock: were the request to hold busy.lock while it waited, each
// would wait for the other up to flushWait. The request is sent again once the restart is done, where the daemon
// answers now.
func TestDo_ADroppedRequestWaitsForTheRestartOutOfFlight(t *testing.T) {
	dir := t.TempDir()
	srv := busyDaemon(t, time.Now(), 0)
	writeLock(t, dir, lock{Container: containerPrefix + "x", URL: srv.URL, Image: "img", Schema: Schema})
	restart, err := flock.Lock(filepath.Join(dir, "daemon.lock")) // a restart in progress
	if err != nil {
		t.Fatal(err)
	}
	d := &Daemon{URL: "http://127.0.0.1:1", Dir: dir} // where it answered before the restart: refused
	got := make(chan error, 1)
	go func() {
		_, err := d.request(context.Background(), "/query", "text/csv", "query", "SELECT * WHERE { ?s ?p ?o }")
		got <- err
	}()
	time.Sleep(300 * time.Millisecond) // the request was refused and waits for the restart
	unlock, held, err := flock.TryLock(busyLock(dir))
	if err != nil {
		t.Fatal(err)
	}
	if held {
		restart()
		t.Fatal("the dropped request holds busy.lock while it waits for the restart: the restart could never claim it")
	}
	unlock()
	restart()
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("the request was not sent again after the restart: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request never came back")
	}
}
