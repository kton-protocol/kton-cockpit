package oxigraph

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

func withSlots(t *testing.T, n int) {
	t.Helper()
	was := querySlots
	querySlots = n
	t.Cleanup(func() { querySlots = was })
}

// holdSlots holds every one of n query slots of dir, as n queries of other processes would, for d.
func holdSlots(t *testing.T, dir string, n int, d time.Duration) {
	t.Helper()
	for i := range n {
		unlock, err := flock.Lock(QuerySlotFile(dir, i))
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(d, unlock)
	}
}

// With N slots, N queries hold them and the N+1th waits; when one is let go, the waiting one takes it. A write
// (/update, /store) takes no slot, and neither does a request under the daemon lock.
func TestQuerySlots_TheNPlusOnethWaitsUntilOneIsLetGo(t *testing.T) {
	withSlots(t, 3)
	d := &Daemon{URL: "http://127.0.0.1:1", Dir: t.TempDir()}
	var held []func()
	for range 3 {
		release, err := d.querySlot(context.Background(), "/query")
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, release)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := d.querySlot(ctx, "/query"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a fourth query got a slot while three held all of them (err %v)", err)
	}
	for _, path := range []string{"/update", "/store"} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		release, err := d.querySlot(ctx, path)
		cancel()
		if err != nil || release != nil {
			t.Fatalf("a request to %s took or waited for a query slot: %v", path, err)
		}
	}
	under := context.WithValue(context.Background(), underDaemonLock{}, true)
	if release, err := d.querySlot(under, "/query"); err != nil || release != nil {
		t.Fatalf("a query under the daemon lock took or waited for a slot: %v", err)
	}
	got := make(chan error, 1)
	go func() {
		release, err := d.querySlot(context.Background(), "/query")
		if err == nil {
			release()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("the fourth query did not wait (err %v)", err)
	case <-time.After(100 * time.Millisecond):
	}
	held[1]()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the fourth query did not take the slot let go")
	}
	held[0]()
	held[2]()
}

// Queries from many goroutines (as from many processes: each takes its slot by its own lock file) are never more than
// the slots at the engine at once, and every one is answered.
func TestQuerySlots_NeverMoreQueriesAtTheEngineThanSlots(t *testing.T) {
	withSlots(t, 2)
	var now, most atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := now.Add(1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		time.Sleep(60 * time.Millisecond)
		now.Add(-1)
		w.Header().Set("Content-Type", "application/sparql-results+json")
		_, _ = w.Write([]byte(`{"head":{"vars":[]},"boolean":true}`))
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := d.query(context.Background(), askForm, 10*time.Second); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if m := most.Load(); m > 2 || m < 1 {
		t.Fatalf("%d queries were at the engine at once, with 2 slots", m)
	}
}

// The wait for a slot is not the query's: a query that waits 600 ms for one and is then answered in 600 ms is
// answered within its 1 s timeout, and a slow ask's trace names the wait.
func TestQuery_AWaitForASlotIsNotTheQuerysTimeout(t *testing.T) {
	withSlots(t, 2)
	srv, n := engine(t, 600*time.Millisecond)
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	holdSlots(t, d.Dir, 2, 600*time.Millisecond)
	t.Setenv("COCKPIT_TRACE", "")
	var traced strings.Builder
	tr := trace.Slow("ask", &traced, 0)
	began := time.Now()
	if _, err := d.query(trace.With(context.Background(), tr), askForm, time.Second); err != nil {
		t.Fatalf("a query that waited for a slot was refused: %v", err)
	}
	if took := time.Since(began); took < 1200*time.Millisecond {
		t.Fatalf("the query did not wait for a slot (it took %s)", took)
	}
	if n.Load() != 1 {
		t.Fatalf("the engine was asked %d times", n.Load())
	}
	tr.End()
	if !strings.Contains(traced.String(), "wait for a query slot") {
		t.Errorf("the trace does not name the wait for a slot: %q", traced.String())
	}
}

// Every slot held longer than the query's timeout is the index being busy: ErrBusy, not ErrTimeout, and the query is
// not sent.
func TestQuery_EverySlotHeldLongerThanTheTimeoutIsBusy(t *testing.T) {
	withSlots(t, 2)
	srv, n := engine(t, 0)
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	holdSlots(t, d.Dir, 2, 3*time.Second)
	began := time.Now()
	_, err := d.query(context.Background(), askForm, 500*time.Millisecond)
	if !errors.Is(err, ErrBusy) || errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v, want ErrBusy", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("the wait for a slot was not bounded by the timeout: %s", took)
	}
	if n.Load() != 0 {
		t.Fatalf("a query refused for want of a slot was sent %d times", n.Load())
	}
	// The slot of a refused query is not kept: once the others are let go, the next query is answered.
	time.Sleep(3 * time.Second)
	if _, err := d.query(context.Background(), askForm, 500*time.Millisecond); err != nil {
		t.Fatalf("after the slots were let go: %v", err)
	}
}
