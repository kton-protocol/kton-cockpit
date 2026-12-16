package oxigraph

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// engine is a daemon that answers every query after took, counting them.
func engine(t *testing.T, took time.Duration) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		select {
		case <-time.After(took):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/sparql-results+json")
		_, _ = w.Write([]byte(`{"head":{"vars":[]},"boolean":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

// holdBusy is another process's flush or restart: busy.lock held exclusively for d.
func holdBusy(t *testing.T, dir string, d time.Duration) {
	t.Helper()
	unlock, err := flock.Lock(busyLock(dir))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(d, unlock)
}

var askForm = url.Values{"query": {"ASK {}"}}

// A window's poll on ai1 (16.12.) waited behind another process's flush and was told "the query ran longer than its
// timeout" while the engine sat idle. The wait for busy.lock is not the query's: a query that waits 600 ms for it and
// is then answered in 600 ms is answered within its 1 s timeout, though the two together are longer.
func TestQuery_AWaitForAnothersFlushIsNotTheQuerysTimeout(t *testing.T) {
	srv, n := engine(t, 600*time.Millisecond)
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	holdBusy(t, d.Dir, 600*time.Millisecond)
	t.Setenv("COCKPIT_TRACE", "")
	var traced strings.Builder
	tr := trace.Slow("ask", &traced, 0)
	began := time.Now()
	body, err := d.query(trace.With(context.Background(), tr), askForm, time.Second)
	if err != nil {
		t.Fatalf("a query that waited for another's flush was refused: %v", err)
	}
	if took := time.Since(began); took < time.Second {
		t.Fatalf("the query did not wait for busy.lock (it took %s)", took)
	}
	if n.Load() != 1 || len(body) == 0 {
		t.Fatalf("the engine was asked %d times, answered %q", n.Load(), body)
	}
	// A slow ask's line names the wait as its own phase.
	tr.End()
	if !strings.Contains(traced.String(), "wait for the index (a flush or restart) 0.") {
		t.Errorf("the trace does not name the wait for busy.lock: %q", traced.String())
	}
}

// A wait for busy.lock longer than the query's timeout is the index being busy: refused as such (index.busy), not as
// a query that ran too long, and the query is not sent.
func TestQuery_AnIndexBusyLongerThanTheTimeoutIsSaidSo(t *testing.T) {
	srv, n := engine(t, 0)
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	holdBusy(t, d.Dir, 3*time.Second)
	began := time.Now()
	_, err := d.query(context.Background(), askForm, 500*time.Millisecond)
	if !errors.Is(err, ErrBusy) || errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v, want ErrBusy and not ErrTimeout", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("the wait for the index was not bounded by the timeout: %s", took)
	}
	if n.Load() != 0 {
		t.Fatalf("a query refused as the index busy was sent %d times", n.Load())
	}
}

// The timeout still ends a query the engine takes too long for: ErrTimeout, as before, and the wait before it does not
// turn it into ErrBusy.
func TestQuery_AQueryTheEngineTakesTooLongForIsATimeout(t *testing.T) {
	srv, _ := engine(t, 1500*time.Millisecond)
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	holdBusy(t, d.Dir, 200*time.Millisecond)
	began := time.Now()
	_, err := d.query(context.Background(), askForm, 500*time.Millisecond)
	if !errors.Is(err, ErrTimeout) || errors.Is(err, ErrBusy) {
		t.Fatalf("got %v, want ErrTimeout", err)
	}
	if took := time.Since(began); took > 1200*time.Millisecond {
		t.Fatalf("the timeout did not end the query: %s", took)
	}
}

// The caller's own context still ends a wait for busy.lock: its error, neither ErrBusy nor ErrTimeout.
func TestQuery_TheCallersContextEndsTheWait(t *testing.T) {
	srv, _ := engine(t, 0)
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	holdBusy(t, d.Dir, 3*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := d.query(ctx, askForm, 2*time.Second)
	if err == nil || errors.Is(err, ErrBusy) || errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v, want the caller's context's error", err)
	}
}

// A query the daemon dropped for a restart waits for the restart and is sent again (afterRestart): that wait is not
// the query's either. The restart takes longer than the timeout; the query sent again is answered.
func TestQuery_AWaitForARestartIsNotTheQuerysTimeout(t *testing.T) {
	srv, n := engine(t, 0)
	dir := t.TempDir()
	writeLock(t, dir, lock{Container: containerPrefix + "x", URL: srv.URL, Image: "img", Schema: Schema})
	restart, err := flock.Lock(filepath.Join(dir, "daemon.lock"))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(800*time.Millisecond, restart)
	d := &Daemon{URL: "http://127.0.0.1:1", Dir: dir} // where it answered before the restart: refused
	if _, err := d.query(context.Background(), askForm, 500*time.Millisecond); err != nil {
		t.Fatalf("a query that waited for a restart was refused: %v", err)
	}
	if n.Load() != 1 {
		t.Fatalf("the query was sent again %d times, want once", n.Load())
	}
}

// The daemon is started with the engine's own query timeout at the ask's maximum: a query the cockpit cut off does not
// run on in the engine past it.
func TestServe_TheDaemonCarriesTheQueryTimeout(t *testing.T) {
	args := containerArgs(true, "n", t.TempDir(), "512m", append([]string{"img"}, serveCommand...)...)
	for i, a := range args {
		if a == "--timeout-s" && i+1 < len(args) && args[i+1] == strconv.Itoa(int(MaxQueryTimeout/time.Second)) {
			return
		}
	}
	t.Fatalf("the daemon's arguments carry no --timeout-s of the ask's maximum: %v", args)
}
