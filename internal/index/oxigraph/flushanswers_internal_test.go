//go:build docker

package oxigraph

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Large answers and writes in flight while a flush restarts the daemon (finding 27 of the lanes measurement: the
// first asks of a join round failed with the daemon killed under them). Every query is answered: one whose rows
// were cut off is sent again after the restart. A write either lands or fails as dropped, and only once the
// restart is done; nothing else reaches the caller.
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
	var stop atomic.Bool
	var mu sync.Mutex
	var failures []string
	fail := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		failures = append(failures, s)
	}
	var answered, dropped atomic.Int64
	var dropTimes []time.Time
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; !stop.Load(); i++ {
				if w%4 == 3 {
					_, err := d.post(ctx, "/update", "", url.Values{"update": {fmt.Sprintf("INSERT DATA { GRAPH <urn:w%d> { <urn:a%d> <urn:b> <urn:c> } }", w, i)}})
					switch {
					case errors.Is(err, errDropped):
						mu.Lock()
						dropTimes = append(dropTimes, time.Now())
						mu.Unlock()
						dropped.Add(1)
					case err != nil:
						fail("write: " + err.Error())
					}
					continue
				}
				rows, err := d.selectCSV(ctx, url.Values{"query": {"SELECT ?s WHERE { GRAPH ?g { ?s <urn:p> ?o } }"}})
				switch {
				case err != nil:
					fail("query: " + err.Error())
				case len(rows) != quads:
					fail(fmt.Sprintf("query: %d rows, want %d", len(rows), quads))
				default:
					answered.Add(1)
				}
			}
		}()
	}
	time.Sleep(2 * time.Second)
	was := flushThreshold
	flushThreshold = 0
	f := d.flushIfLarge(ctx, -1)
	flushDone := time.Now()
	flushThreshold = was
	time.Sleep(2 * time.Second)
	stop.Store(true)
	wg.Wait()
	if f == nil {
		t.Fatal("want a flush")
	}
	for _, at := range dropTimes { // the lock goes a moment before flushIfLarge returns
		if at.Before(flushDone.Add(-time.Second)) {
			t.Errorf("a dropped write failed %s before the restart was done", flushDone.Sub(at))
			break
		}
	}
	t.Logf("flush %.1fs; %d queries answered, %d writes dropped, %d requests sent again", f.Seconds, answered.Load(), dropped.Load(), resent.Load())
	for i, s := range failures {
		if i == 5 {
			t.Errorf("... %d failures in all", len(failures))
			break
		}
		t.Error(s)
	}
}
