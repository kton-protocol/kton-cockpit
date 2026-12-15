package oxigraph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

const busyImage = "ghcr.io/oxigraph/oxigraph@sha256:0"

// busyDaemon is an Oxigraph stand-in that answers nothing until ready (a request before it is held until then, or
// until its client gives up), as a daemon replaying its write-ahead log does, and after it answers every request
// latency late, as a daemon busy with other callers' queries does: a ping, and the schema query of a store under
// Schema.
func busyDaemon(t *testing.T, ready time.Time, latency time.Duration) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(max(time.Until(ready), 0) + latency):
		case <-r.Context().Done():
			return
		}
		if r.URL.Path == "/query" {
			w.Header().Set("Content-Type", "text/csv")
			w.Write([]byte("s,any\r\n3,true\r\n"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// busySetup is an index directory (COCKPIT_INDEX_DIR) whose daemon.json names the container old on its store,
// in state, published at srv (nil: at a port nothing listens on), a fake engine holding it, and a configuration
// using that engine. Pings, the wait and the grace are short.
func busySetup(t *testing.T, state string, srv *httptest.Server) (dir, engine, fake, old string, cfg *config.Config) {
	t.Helper()
	dir = t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	for v, d := range map[*time.Duration]time.Duration{&pingTimeout: 100 * time.Millisecond, &busyPing: 300 * time.Millisecond,
		&startWait: 3 * time.Second, &stopGrace: time.Second, &busyCap: 6 * time.Second} {
		was := *v
		*v = d
		t.Cleanup(func() { *v = was })
	}
	url := "http://127.0.0.1:1"
	if srv != nil {
		url = srv.URL
	}
	old = containerPrefix + "old"
	engine, fake = fakeEngine(t, old+"\t"+state+"\t"+storeID(dir)+"\t")
	if err := os.WriteFile(filepath.Join(fake, "ports"), []byte(old+"\t"+strings.TrimPrefix(url, "http://")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeLock(t, dir, lock{Container: old, URL: url, Image: busyImage, Schema: Schema, Engine: engine, Restart: "no"})
	cfg = &config.Config{}
	cfg.Raw.Query.Image = "oci://" + busyImage
	cfg.Raw.Execution.Engine = engine
	return dir, engine, fake, old, cfg
}

// engineLog is every command the fake engine was given, one per line.
func engineLog(t *testing.T, fake string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(fake, "log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func commands(log []string, verb string) (n int) {
	for _, c := range log {
		if strings.HasPrefix(c, verb+" ") {
			n++
		}
	}
	return n
}

// cockpit-runtime, 15.12., ai1: under the queries of three extension hosts the daemon answered no ping within 2 s,
// so the next ask removed its container and started a new one, which replayed the store's 1.4 GB write-ahead log,
// was removed in turn two minutes later, and every ask timed out. A daemon whose container runs on the store but
// does not answer a ping is waited for (up to startWait), not removed, stopped or replaced, and is used once it
// answers.
func TestEnsure_ARunningButBusyDaemonIsWaitedForNotReplaced(t *testing.T) {
	srv := busyDaemon(t, time.Now().Add(time.Second), 200*time.Millisecond)
	_, _, fake, old, cfg := busySetup(t, "running", srv)
	d, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatalf("the busy daemon was not waited for: %v\n%s", err, strings.Join(engineLog(t, fake), "\n"))
	}
	if d.URL != srv.URL {
		t.Fatalf("Ensure returned %s, want the busy daemon at %s", d.URL, srv.URL)
	}
	log := engineLog(t, fake)
	for _, verb := range []string{"rm", "stop", "run"} {
		if n := commands(log, verb); n > 0 {
			t.Fatalf("the busy daemon was acted on (%s):\n%s", verb, strings.Join(log, "\n"))
		}
	}
	if got := fakeContainers(t, fake); !slices.Equal(got, []string{old}) {
		t.Fatalf("containers %v, want the busy daemon's alone", got)
	}
}

// A daemon whose container does not run (it exited, was killed for its memory) is not waited for: the start
// removes it at once and starts another, as before.
func TestEnsure_AStoppedDaemonIsReplacedAtOnce(t *testing.T) {
	dir, _, fake, old, cfg := busySetup(t, "exited", nil)
	srv := busyDaemon(t, time.Now(), 0)
	if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(srv.URL, "http://")), 0o644); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	d, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took >= startWait/2 {
		t.Fatalf("a stopped daemon was waited for: %s", took)
	}
	log := engineLog(t, fake)
	if commands(log, "stop") != 0 || slices.Contains(log, "port "+old+" 7878/tcp") || !slices.Contains(log, "rm -f "+old) ||
		commands(log, "run") != 1 {
		t.Fatalf("want the stopped container removed (not stopped, its port not read) and one daemon started:\n%s", strings.Join(log, "\n"))
	}
	if l, _ := readLock(dir); l.Container == old || d.URL != srv.URL {
		t.Fatalf("daemon.json still names %s, or Ensure returned %s", l.Container, d.URL)
	}
}

// A daemon whose container runs but does not answer within startWait is stopped with a grace (the engine's stop,
// not rm -f), then removed, and a new one started in its place.
func TestEnsure_ARunningDaemonThatNeverAnswersIsStoppedGracefullyThenReplaced(t *testing.T) {
	never := busyDaemon(t, time.Now().Add(time.Hour), 0)
	_, _, fake, old, cfg := busySetup(t, "running", never)
	srv := busyDaemon(t, time.Now(), 0)
	if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(srv.URL, "http://")), 0o644); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	d, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took < startWait {
		t.Fatalf("replaced after %s, before startWait (%s)", took, startWait)
	}
	log := engineLog(t, fake)
	stop, rm := slices.Index(log, "stop -t 1 "+old), slices.Index(log, "rm -f "+old)
	if stop < 0 || rm < stop || commands(log, "run") != 1 {
		t.Fatalf("want %s stopped with a grace, then removed, then one daemon started:\n%s", old, strings.Join(log, "\n"))
	}
	if d.URL != srv.URL || slices.Contains(fakeContainers(t, fake), old) {
		t.Fatalf("not replaced: Ensure returned %s, containers %v", d.URL, fakeContainers(t, fake))
	}
}

// Callers that come at once (several processes, extension hosts) take turns on the daemon lock: none decides on
// its own to clear the store while another waits for, or starts, the daemon. A busy daemon is waited for by all
// of them and replaced by none; where none runs, exactly one is started.
func TestEnsure_ConcurrentCallersWaitTogetherAndStartAtMostOne(t *testing.T) {
	ensureAll := func(t *testing.T, cfg *config.Config) {
		t.Helper()
		var wg sync.WaitGroup
		errs := make(chan error, 3)
		for range 3 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := Ensure(context.Background(), cfg)
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("busy", func(t *testing.T) {
		srv := busyDaemon(t, time.Now().Add(time.Second), 200*time.Millisecond)
		_, _, fake, _, cfg := busySetup(t, "running", srv)
		// A start would have somewhere to go: none may happen all the same.
		if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(srv.URL, "http://")), 0o644); err != nil {
			t.Fatal(err)
		}
		ensureAll(t, cfg)
		log := engineLog(t, fake)
		if commands(log, "rm")+commands(log, "stop")+commands(log, "run") > 0 {
			t.Fatalf("a caller replaced the busy daemon:\n%s", strings.Join(log, "\n"))
		}
	})
	t.Run("none", func(t *testing.T) {
		dir, _, fake, old, cfg := busySetup(t, "exited", nil)
		os.Remove(filepath.Join(dir, "daemon.json"))
		srv := busyDaemon(t, time.Now(), 0)
		if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(srv.URL, "http://")), 0o644); err != nil {
			t.Fatal(err)
		}
		ensureAll(t, cfg)
		log := engineLog(t, fake)
		if n := commands(log, "run"); n != 1 {
			t.Fatalf("%d daemons started, want one:\n%s", n, strings.Join(log, "\n"))
		}
		if got := fakeContainers(t, fake); slices.Contains(got, old) || len(got) != 1 {
			t.Fatalf("containers %v, want the one started", got)
		}
	})
}

// cockpit-runtime, 15.12., the same window: not load, one extension host's four startup asks. One heavy ask kept
// the warm daemon busy past the next ask's 2 s ping, which replaced it (asks hung 135-147 s, the 1.48 GB log
// replayed by each new container). Here the daemon serves one request at a time, as one held by a long query
// does: while one ask's query runs, a second Ensure's ping is not answered in time, and the daemon, whose
// container runs, is waited for and used, never stopped, removed or replaced.
func TestEnsure_ADaemonHeldByOneLongQueryIsNotReplacedByTheNextAsk(t *testing.T) {
	var one sync.Mutex // the daemon answers one request at a time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one.Lock()
		defer one.Unlock()
		if r.URL.Query().Get("long") != "" {
			time.Sleep(1500 * time.Millisecond)
			return
		}
		if r.URL.Path == "/query" {
			w.Header().Set("Content-Type", "text/csv")
			w.Write([]byte("s,any\r\n3,true\r\n"))
		}
	}))
	t.Cleanup(srv.Close)
	_, _, fake, old, cfg := busySetup(t, "running", srv)
	if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(srv.URL, "http://")), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	held := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(held)
		resp, err := http.Get(first.URL + "/query?long=1")
		if err == nil {
			resp.Body.Close()
		}
		done <- err
	}()
	<-held
	time.Sleep(100 * time.Millisecond) // the long query holds the daemon
	if err := (&Daemon{URL: srv.URL}).ping(context.Background()); err == nil {
		t.Fatal("the stand-in answered a ping while held: the test shows nothing")
	}
	second, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	log := engineLog(t, fake)
	if second.URL != srv.URL || commands(log, "rm")+commands(log, "stop")+commands(log, "run") > 0 {
		t.Fatalf("the daemon held by a long query was replaced (Ensure returned %s):\n%s", second.URL, strings.Join(log, "\n"))
	}
	if got := fakeContainers(t, fake); !slices.Equal(got, []string{old}) {
		t.Fatalf("containers %v, want the held daemon's alone", got)
	}
}

// A daemon past startWait that still works (a replay of a large log, or a heavy query, longer than the wait) is not
// stopped: the pinned image ignores SIGTERM, so stopping it only started the same replay again in the next one,
// every startWait. It is waited for while its container uses CPU, up to busyCap. One that runs, does not answer
// and does not work is stopped at startWait, and one that works but has not answered by busyCap is stopped then.
func TestEnsure_ADaemonStillWorkingPastStartWaitIsWaitedForUpToTheCap(t *testing.T) {
	for _, c := range []struct {
		name         string
		cpu          string
		ready        time.Duration // after which the daemon answers
		replaced     bool
		atLeast, max float64 // how long Ensure took, in startWaits
	}{
		{"working, answers after startWait", "57.30%", 4500 * time.Millisecond, false, 1, 2.5},
		{"idle, never answers", "0.10%", time.Hour, true, 1, 1.9},
		{"working, never answers", "99.00%", time.Hour, true, 2, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			busy := busyDaemon(t, time.Now().Add(c.ready), 0)
			_, _, fake, old, cfg := busySetup(t, "running", busy)
			if err := os.WriteFile(filepath.Join(fake, "cpu"), []byte(old+"\t"+c.cpu+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			fresh := busyDaemon(t, time.Now(), 0)
			if err := os.WriteFile(filepath.Join(fake, "serve"), []byte(strings.TrimPrefix(fresh.URL, "http://")), 0o644); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			d, err := Ensure(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			took := time.Since(began)
			log := engineLog(t, fake)
			stopped := slices.Contains(log, "stop -t 1 "+old)
			if stopped != c.replaced || (d.URL == busy.URL) == c.replaced {
				t.Fatalf("stopped %v, Ensure returned %s (busy %s), want replaced %v:\n%s", stopped, d.URL, busy.URL, c.replaced, strings.Join(log, "\n"))
			}
			if lo, hi := time.Duration(c.atLeast*float64(startWait)), time.Duration(c.max*float64(startWait)); took < lo || took > hi {
				t.Fatalf("took %s, want between %s and %s", took, lo, hi)
			}
		})
	}
}
