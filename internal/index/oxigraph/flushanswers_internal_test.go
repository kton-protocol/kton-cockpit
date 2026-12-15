//go:build docker

package oxigraph

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Large answers in flight while a flush is due (finding 27 of the lanes measurement: the first asks of a join round
// failed with the daemon killed under them; cockpit-runtime, 15.12.: four asks each restarted under the others).
// With the log above 1.5 times the threshold the flush waits for them: it restarts the daemon only after the last
// of them ended, every answer is whole, and none is dropped or sent again.
func TestOxigraph_LargeAnswersDuringAFlushAreAnswered(t *testing.T) {
	t.Setenv(TestDaemonEnv, "1")
	ctx := context.Background()
	dir := t.TempDir()
	img := "ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767"
	d, err := run(ctx, "docker", dir, img, "2g", "", "", 1<<40)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", containerName(dir)).Run() })
	var sb strings.Builder
	const quads = 200000
	for i := range quads {
		fmt.Fprintf(&sb, "<urn:s%d> <urn:p> \"value %d, padded so that an answer takes a while to stream\" <urn:g%d> .\n", i, i, i%50)
	}
	if err := d.load(ctx, "application/n-quads", sb.String()); err != nil {
		t.Fatal(err)
	}
	if walSize(dir+"/store") == 0 {
		t.Fatal("want a write-ahead log to flush")
	}
	var mu sync.Mutex
	var failures []string
	var lastEnd time.Time
	var restartAt time.Time
	defer func() { restartHook = nil }()
	restartHook = func() { restartAt = time.Now() }
	// When an answer is read, while its request is still in flight (rows are parsed after); not the restart's own.
	defer func() { requestHook = nil }()
	requestHook = func(req *http.Request, _ time.Time) {
		mu.Lock()
		defer mu.Unlock()
		if now := time.Now(); req.URL.Path == "/query" && req.Context().Value(underDaemonLock{}) == nil && now.After(lastEnd) {
			lastEnd = now
		}
	}
	resentBefore := resent.Load()
	var answered atomic.Int64
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, err := d.selectCSV(ctx, url.Values{"query": {"SELECT ?s WHERE { GRAPH ?g { ?s <urn:p> ?o } }"}})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				failures = append(failures, "query: "+err.Error())
			case len(rows) != quads:
				failures = append(failures, fmt.Sprintf("query: %d rows, want %d", len(rows), quads))
			default:
				answered.Add(1)
			}
		}()
	}
	time.Sleep(100 * time.Millisecond) // the queries are in flight
	was := flushThreshold
	flushThreshold = 0 // every log is above 1.5 times it
	f := d.flushIfLarge(ctx, -1)
	flushThreshold = was
	wg.Wait()
	if f == nil {
		t.Fatal("want a flush once the answers in flight ended")
	}
	if restartAt.Before(lastEnd) {
		t.Errorf("the restart began %s before the last answer in flight ended", lastEnd.Sub(restartAt))
	}
	if n := resent.Load() - resentBefore; n > 0 {
		t.Errorf("%d requests were dropped by the restart and sent again", n)
	}
	t.Logf("flush %.1fs; %d queries answered", f.Seconds, answered.Load())
	for _, s := range failures {
		t.Error(s)
	}
}
