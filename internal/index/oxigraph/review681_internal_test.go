package oxigraph

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// kton-review F1 on #681: while one caller waits for a busy daemon under the daemon lock (up to startWait, past it
// up to busyCap: 3 and 15 min), a second caller whose context ends returns then: it does not sit in the lock until
// the first one's wait is over.
func TestReview681_AQueuedCallerReturnsWhenItsContextEnds(t *testing.T) {
	srv := busyDaemon(t, time.Now().Add(2500*time.Millisecond), 0)
	_, _, _, _, cfg := busySetup(t, "running", srv)
	first := make(chan error, 1)
	go func() {
		_, err := Ensure(context.Background(), cfg)
		first <- err
	}()
	time.Sleep(200 * time.Millisecond) // the first holds the lock and waits
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err := Ensure(ctx, cfg)
	took := time.Since(began)
	if err == nil {
		t.Fatalf("the second caller got the daemon before its context ended")
	}
	if took > time.Second {
		t.Errorf("the second caller's context ended at 300ms, it returned after %s (it waited in the daemon lock for the first one's wait)", took.Round(10*time.Millisecond))
	}
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

// kton-review N1 on #681: a caller whose context ends while it waits for a busy daemon returns its error and leaves
// the daemon alone: no stop, no rm, no run (the kill loop was exactly an ask that gave up replacing the daemon).
func TestReview681_ACallerThatGivesUpLeavesTheBusyDaemonAlone(t *testing.T) {
	srv := busyDaemon(t, time.Now().Add(2500*time.Millisecond), 0)
	_, _, fake, _, cfg := busySetup(t, "running", srv)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := Ensure(ctx, cfg); err == nil {
		t.Fatal("Ensure answered before the daemon did")
	}
	time.Sleep(200 * time.Millisecond)
	log := engineLog(t, fake)
	if n := commands(log, "stop") + commands(log, "rm") + commands(log, "run"); n > 0 {
		t.Fatalf("a caller that gave up acted on the busy daemon:\n%s", strings.Join(log, "\n"))
	}
}

// kton-review N2 on #681: a daemon the engine restarted on another port (daemon.json still names the old address)
// is found where the engine publishes it and used, not stopped and replaced; daemon.json records the new address.
func TestReview681_ADaemonOnANewPortIsFoundNotReplaced(t *testing.T) {
	srv := busyDaemon(t, time.Now(), 0)
	dir, _, fake, old, cfg := busySetup(t, "running", nil) // daemon.json: a port nothing listens on
	if err := os.WriteFile(filepath.Join(fake, "ports"), []byte(old+"\t"+strings.TrimPrefix(srv.URL, "http://")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if d.URL != srv.URL {
		t.Fatalf("Ensure returned %s, want the daemon at its new address %s", d.URL, srv.URL)
	}
	log := engineLog(t, fake)
	if n := commands(log, "stop") + commands(log, "rm") + commands(log, "run"); n > 0 {
		t.Fatalf("the daemon on its new port was acted on:\n%s", strings.Join(log, "\n"))
	}
	if l, ok := readLock(dir); !ok || l.URL != srv.URL {
		t.Fatalf("daemon.json says %q, want %s", l.URL, srv.URL)
	}
}
