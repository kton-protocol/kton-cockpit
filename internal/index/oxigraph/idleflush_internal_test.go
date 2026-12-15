package oxigraph

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What busy.lock costs one request: open, a shared lock, the time touched, closed. A warm ask makes two requests.
func BenchmarkBusy(b *testing.B) {
	d := &Daemon{Dir: b.TempDir()}
	ctx := context.Background()
	for b.Loop() {
		done, _ := d.busy(ctx)
		done()
	}
}

// A waiter that finds the log flushed by someone else says so, with the log it began with, instead of a bare 0
// bytes (cockpit-runtime e06d9c27: "nothing flushed: the write-ahead log is 0 bytes" while the store had held
// 1.5 GB when the build ended).
func TestFlushWhenIdle_SaysTheLogWasFlushedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "store")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(store, 0o755))
	wal := filepath.Join(store, "000001.log")
	must(os.WriteFile(wal, make([]byte, 4096), 0o644))
	must(os.WriteFile(filepath.Join(dir, "daemon.json"), []byte(`{"container":"c","url":"http://127.0.0.1:1"}`), 0o644))
	must(os.WriteFile(busyLock(dir), nil, 0o644)) // a request just ended: not idle
	defer func(t int64, a, e, g time.Duration) {
		flushThreshold, idleAfter, idleEvery, idleGiveUp = t, a, e, g
	}(flushThreshold, idleAfter, idleEvery, idleGiveUp)
	flushThreshold, idleAfter, idleEvery, idleGiveUp = 1024, time.Hour, 10*time.Millisecond, time.Minute

	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = os.Truncate(wal, 0) // another process's flush
	}()
	if f, err := FlushWhenIdle(context.Background(), dir); f != nil || err != nil {
		t.Fatalf("want nothing flushed by the waiter: %+v, %v", f, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, FlushLog))
	if !strings.Contains(string(b), "0 bytes, below the threshold: flushed meanwhile") || !strings.Contains(string(b), "when the wait began") {
		t.Fatalf("want the waiter to say the log was flushed meanwhile, got %q", b)
	}
}

// A log that was below the threshold from the start is not called flushed.
func TestFlushWhenIdle_ALogBelowTheThresholdIsNotCalledFlushed(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "daemon.json"), []byte(`{"container":"c","url":"http://127.0.0.1:1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = FlushWhenIdle(context.Background(), dir)
	b, _ := os.ReadFile(filepath.Join(dir, FlushLog))
	if !strings.Contains(string(b), "below the threshold") || strings.Contains(string(b), "meanwhile") {
		t.Fatalf("got %q", b)
	}
}
