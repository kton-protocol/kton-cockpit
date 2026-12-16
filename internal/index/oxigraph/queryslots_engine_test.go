package oxigraph

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// kton-review F1 on #752: a query the cockpit gives up on is still evaluated by the engine (oxigraph runs it to its
// own --timeout-s), so its slot is not let go when the caller is answered: with 2 slots, two queries given up on
// after 200 ms and two more after them are never more than 2 at the engine at once.
func TestQuerySlots_AQueryGivenUpOnStillCountsAtTheEngine(t *testing.T) {
	withSlots(t, 2)
	var now, most atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := now.Add(1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		time.Sleep(1500 * time.Millisecond)
		now.Add(-1)
		w.Header().Set("Content-Type", "application/sparql-results+json")
		_, _ = w.Write([]byte(`{"head":{"vars":[]},"boolean":true}`))
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = d.query(context.Background(), askForm, 200*time.Millisecond) }()
	}
	wg.Wait()
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = d.query(context.Background(), askForm, 3*time.Second) }()
	}
	wg.Wait()
	if m := most.Load(); m > 2 {
		t.Fatalf("%d queries were at the engine at once with 2 slots", m)
	}
}

// The caller of a query given up on is answered at once (ErrTimeout for a spent timeout, its own context's error for
// a context that ended), not when the engine is done; the slot is let go when the engine answers.
func TestQuerySlots_TheCallerIsAnsweredAtOnceAndTheSlotGoesWithTheEngine(t *testing.T) {
	withSlots(t, 1)
	srv, _ := engine(t, 800*time.Millisecond)
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	began := time.Now()
	if _, err := d.query(context.Background(), askForm, 100*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v, want ErrTimeout", err)
	}
	if took := time.Since(began); took > 500*time.Millisecond {
		t.Fatalf("the caller waited for the engine: %s", took)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := d.querySlot(ctx, "/query"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the slot of the query given up on was free while the engine still evaluated it (err %v)", err)
	}
	// The caller's own context ending is the same: answered at once with its error, the slot kept.
	time.Sleep(900 * time.Millisecond) // the first one answered: its slot is free
	cctx, ccancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, ccancel)
	began = time.Now()
	if _, err := d.query(cctx, askForm, 5*time.Second); !errors.Is(err, context.Canceled) || errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v, want the caller's context.Canceled", err)
	}
	if took := time.Since(began); took > 500*time.Millisecond {
		t.Fatalf("a cancelled caller waited for the engine: %s", took)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel2()
	if _, err := d.querySlot(ctx2, "/query"); err == nil {
		t.Fatal("a cancelled caller's slot was let go while the engine evaluated its query")
	}
	release, err := d.querySlot(context.Background(), "/query") // waits for the engine's answer
	if err != nil {
		t.Fatal(err)
	}
	release()
}

// An engine that never answers holds an abandoned query's slot at most abandonedWait.
func TestQuerySlots_AnEngineThatNeverAnswersHoldsTheSlotOnlySoLong(t *testing.T) {
	withSlots(t, 1)
	was := abandonedWait
	abandonedWait = 600 * time.Millisecond
	t.Cleanup(func() { abandonedWait = was })
	// It reads the query, so the server sees the client go, and then never answers.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	began := time.Now()
	if _, err := d.query(context.Background(), askForm, 100*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v, want ErrTimeout", err)
	}
	release, err := d.querySlot(context.Background(), "/query")
	if err != nil {
		t.Fatal(err)
	}
	release()
	if took := time.Since(began); took < 500*time.Millisecond || took > 3*time.Second {
		t.Fatalf("the slot was let go after %s, want about abandonedWait (600ms)", took)
	}
}
