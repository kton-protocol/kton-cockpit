package oxigraph

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// A request the daemon dropped is sent once more, with its body, unless it was made under the daemon lock (it
// would wait for itself) or its own deadline passed.
func TestAfterRestart_ResendsADroppedRequestButNotOneUnderTheLock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close() // a daemon that is gone: every request fails at the connection
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	send := func(ctx context.Context) (*http.Request, error) {
		req, err := d.newRequest(ctx, http.MethodPost, "/update", "application/sparql-update", strings.NewReader("INSERT DATA {}"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Do(req)
		if err == nil {
			t.Fatal("want the request to fail")
		}
		return req, err
	}
	req, err := send(context.Background())
	again := d.afterRestart(req, err)
	if again == nil {
		t.Fatal("want a dropped request sent once more")
	}
	if b, _ := io.ReadAll(again.Body); string(b) != "INSERT DATA {}" {
		t.Fatalf("want its body again, got %q", b)
	}
	locked, unlock, _, lerr := lockDaemon(context.Background(), d.Dir, false)
	if lerr != nil {
		t.Fatal(lerr)
	}
	defer unlock()
	if req, err := send(locked); d.afterRestart(req, err) != nil {
		t.Fatal("want a request made under the daemon lock not sent again")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if req, err := send(cancelled); d.afterRestart(req, err) != nil {
		t.Fatal("want a request whose context ended not sent again")
	}
}

// A write the daemon may have applied before it went is not sent again: a second MOVE empties its target, a
// second DROP ALL empties the store under the epoch it set (kton-review F1 on #346). A query is.
func TestAfterRestart_AWriteDroppedAfterSendingIsNotSentAgain(t *testing.T) {
	var mu sync.Mutex
	got := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		got[r.URL.Path]++
		first := got[r.URL.Path] == 1
		mu.Unlock()
		if first { // applied, then the container goes
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	ctx := context.Background()
	if _, err := d.post(ctx, "/update", "", url.Values{"update": {"MOVE SILENT <urn:g> TO <urn:t>"}}); !errors.Is(err, errDropped) {
		t.Fatalf("want the dropped update to fail as dropped (its build is done again), got %v", err)
	}
	if _, err := d.post(ctx, "/query", "text/csv", url.Values{"query": {"ASK {}"}}); err != nil {
		t.Fatalf("want the dropped query sent again and answered: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got["/update"] != 1 || got["/query"] != 2 {
		t.Fatalf("want the update run once and the query twice, got %v", got)
	}
}

// A query's rows stream, and a flush's restart can kill the daemon between the first and the last of them: the
// answer cut off is a dropped query, sent again once the restart is done, not an error for the ask (finding 27 of
// the lanes measurement: "unexpected EOF" failed the first asks of a join round). A write cut off so is dropped.
func TestDo_AnAnswerCutOffIsSentAgain(t *testing.T) {
	var mu sync.Mutex
	got := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		got[r.URL.Path]++
		first := got[r.URL.Path] == 1
		mu.Unlock()
		if first { // the head and some rows, then the container goes
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("a\nrow1\n"))
			w.(http.Flusher).Flush()
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		w.Write([]byte("a\nrow1\nrow2\n"))
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	ctx := context.Background()
	rows, err := d.selectCSV(ctx, url.Values{"query": {"SELECT ?a {}"}})
	if err != nil || len(rows) != 2 {
		t.Fatalf("want the query sent again and answered whole, got %v, %v", rows, err)
	}
	if _, err := d.post(ctx, "/update", "", url.Values{"update": {"MOVE SILENT <urn:g> TO <urn:t>"}}); !errors.Is(err, errDropped) {
		t.Fatalf("want the update cut off to fail as dropped, got %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got["/query"] != 2 || got["/update"] != 1 {
		t.Fatalf("want the query sent twice and the update once, got %v", got)
	}
}

// A write dropped while a flush restarts the daemon fails only once the restart is done: the build that is done
// again from the start would otherwise meet the daemon still away, and spend its tries on it.
func TestDo_ADroppedWriteWaitsForTheRestart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	_, unlock, _, err := lockDaemon(context.Background(), d.Dir, false) // the flush's restart
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := d.post(context.Background(), "/update", "", url.Values{"update": {"INSERT DATA {}"}})
		done <- err
	}()
	select {
	case err := <-done:
		unlock()
		t.Fatalf("want the dropped write to wait for the restart, it returned %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	if err := <-done; !errors.Is(err, errDropped) {
		t.Fatalf("want it dropped after the restart, got %v", err)
	}
}

// The log a daemon flushes above follows its memory limit: the threshold at 2g and below, twice it at 4g.
func TestFlushAbove_FollowsTheMemoryLimit(t *testing.T) {
	for _, c := range []struct {
		memory string
		want   int64
	}{{"2g", flushThreshold}, {"512m", flushThreshold}, {"", flushThreshold}, {"bogus", flushThreshold},
		{"4g", 2 * flushThreshold}, {"6g", 3 * flushThreshold}, {"4096m", 2 * flushThreshold}} {
		if got := flushAbove(c.memory); got != c.want {
			t.Errorf("flushAbove(%q) = %d, want %d", c.memory, got, c.want)
		}
	}
}

// The flush at start replays the log in the daemon's memory while that holds it, and in twice the log and 256 MiB
// when it does not: a 0.67 GB log was killed at 768m and flushed at 1g (cockpit-runtime 058fffc9).
func TestOptimizeMemory_ALogTheDaemonCannotReplayGetsMore(t *testing.T) {
	for _, c := range []struct {
		memory string
		wal    int64
		want   string
	}{
		{"2g", 100 << 20, "2g"},
		{"4g", 1536 << 20, "4g"},   // the hub's round: 1.5 GB of log in a 4g daemon
		{"1g", 384 << 20, "1g"},    // exactly 2 x 384 MiB + 256 MiB
		{"1g", 385 << 20, "1026m"}, // a little more
		{"1g", 670 << 20, "1596m"}, // the persona window's loop
		{"not a limit", 1 << 20, "258m"},
	} {
		if got := optimizeMemory(c.memory, c.wal); got != c.want {
			t.Errorf("optimizeMemory(%s, %d MiB) = %s, want %s", c.memory, c.wal>>20, got, c.want)
		}
	}
}
