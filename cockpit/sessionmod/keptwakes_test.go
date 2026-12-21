//go:build unix

package sessionmod

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// keepMany has `writers` goroutines keep `each` wakes apiece for session a while rewrite runs over and over until
// they are done; it returns the texts kept.
func keepMany(t *testing.T, h *Host, writers, each int, rewrite func()) map[string]bool {
	t.Helper()
	var wg sync.WaitGroup
	var done atomic.Bool
	kept := map[string]bool{}
	for w := range writers {
		for i := range each {
			kept[fmt.Sprintf("w%d-%d", w, i)] = true
		}
	}
	errs := make(chan error, writers)
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				if err := h.keepPending("a", Pending{Text: fmt.Sprintf("w%d-%d", w, i), Why: whyBusy, At: now()}); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for !done.Load() {
			rewrite()
		}
	}()
	wg.Wait()
	done.Store(true)
	<-stopped
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	return kept
}

// seenOnce fails for a kept text missing from got or seen twice.
func seenOnce(t *testing.T, kept map[string]bool, got []Pending) {
	t.Helper()
	n := map[string]int{}
	for _, p := range got {
		n[p.Text]++
	}
	lost := 0
	for k := range kept {
		switch n[k] {
		case 0:
			lost++
		case 1:
		default:
			t.Errorf("wake %s seen %d times", k, n[k])
		}
	}
	if lost > 0 {
		t.Fatalf("%d of %d kept wakes lost", lost, len(kept))
	}
}

// SPEC §12.9: kept wakes are never lost. Wakes kept while take removes them over and over are each taken once or
// still kept, none lost. Without the lock a round loses wakes about two times in three (a take's window between
// its read and its remove is short), so five rounds.
func TestKeptWakesAreNotLostToATake(t *testing.T) {
	h := host(t, fake{})
	for range 5 {
		var taken []Pending // only the rewriting goroutine appends, and keepMany waits for it
		kept := keepMany(t, h, 32, 300, func() { taken = append(taken, h.take("a")...) })
		seenOnce(t, kept, append(taken, h.take("a")...))
	}
}

// SPEC §12.9: kept wakes are never lost. Wakes kept while setAbout rewrites the kept wakes over and over (a rule's
// look joined by later calls) all stay kept.
func TestKeptWakesAreNotLostToSetAbout(t *testing.T) {
	h := host(t, fake{})
	if err := h.keepPending("a", Pending{Text: "look", Why: whyRule, At: now(), ID: "L"}); err != nil {
		t.Fatal(err)
	}
	i := 0
	kept := keepMany(t, h, 8, 150, func() {
		i++
		if err := h.setAbout("a", "L", Newest{Subject: fmt.Sprint(i)}); err != nil {
			t.Error(err)
		}
	})
	p := h.pending("a")
	if len(p) == 0 || p[0].ID != "L" {
		t.Fatalf("the look is gone: %+v", p)
	}
	seenOnce(t, kept, p[1:])
}

// TestKeptWakesLockHolder is not a test: run as a subprocess with KTON_TEST_HOLD_LOCK, it holds that lock file
// until its stdin closes.
func TestKeptWakesLockHolder(t *testing.T) {
	path := os.Getenv("KTON_TEST_HOLD_LOCK")
	if path == "" {
		return // only a helper process for TestAKeptWakeWaitsForAnotherProcesssLock; CI allows no skips
	}
	unlock, err := lockFile(path)
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	fmt.Println("held")
	bufio.NewReader(os.Stdin).ReadString('\n') // until the test closes stdin
	unlock()
	os.Exit(0)
}

// SPEC §12.9: the lock holds across processes: a wake kept while another process holds the session's kept-wakes
// lock waits for it, then is kept.
func TestAKeptWakeWaitsForAnotherProcesssLock(t *testing.T) {
	h := host(t, fake{})
	if err := os.MkdirAll(filepath.Join(h.Home, "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	holder := exec.Command(os.Args[0], "-test.run=^TestKeptWakesLockHolder$")
	holder.Env = append(os.Environ(), "KTON_TEST_HOLD_LOCK="+h.pendingPath("a")+".lock")
	in, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); holder.Process.Kill(); holder.Wait() })
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("the holder said %q, %v", line, err)
	}
	kept := make(chan error, 1)
	go func() { kept <- h.keepPending("a", Pending{Text: "x", Why: whyBusy, At: now()}) }()
	select {
	case err := <-kept:
		t.Fatalf("kept while another process held the lock (%v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	in.Close() // the holder lets go
	select {
	case err := <-kept:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting after the holder let go")
	}
	if p := h.pending("a"); len(p) != 1 || p[0].Text != "x" {
		t.Fatalf("kept wakes %+v", p)
	}
}

// SPEC §12.9: a wake kept while a flush waits for the prompt (flush --settle, up to 10 s) goes with the wakes that
// flush delivers. The flush delivers what its take removed, not what it read before waiting: that read missed the
// later wake, and the take removed it unseen.
func TestAWakeKeptWhileAFlushSettlesIsDeliveredWithIt(t *testing.T) {
	h := drawingHost(t, "1")
	h.Adapter = draws{h.Adapter.(drawing)}
	spawns(h)
	if err := h.keepPending("a", Pending{Text: "first", Why: whyRule, At: now(), ID: "w-1"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Start("a", false); err != nil {
		t.Fatal(err)
	}
	pane, pid, up := h.pane("a")
	if !up {
		t.Fatal("not running after start")
	}
	hook(t, h, pid, pane, "SessionStart")
	var once sync.Once
	h.sleep = func(s float64) {
		once.Do(func() { // the flush waits for the prompt: another wake is kept meanwhile
			if err := h.keepPending("a", Pending{Text: "second", Why: whyRule, At: now(), ID: "w-2"}); err != nil {
				t.Error(err)
			}
		})
		time.Sleep(time.Duration(s * float64(time.Second)))
	}
	if r, err := h.flush("a", true); err != nil || r != "arrived" {
		t.Fatalf("flush --settle = %q, %v", r, err)
	}
	for _, id := range []string{"w-1", "w-2"} {
		if w := wakeState(t, h, id); w.State != "delivered" || w.How != "typed" {
			t.Fatalf("wake %s: %+v, want delivered, typed", id, w)
		}
	}
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("still kept: %+v", p)
	}
}
