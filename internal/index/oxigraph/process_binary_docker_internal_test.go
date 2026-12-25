//go:build docker

package oxigraph

// The daemon as a process from the pinned binary (process.go), run for real. The binary must be on this machine, and
// is never downloaded here: KTON_TEST_OXIGRAPH names a copy (the release asset, or upstream's binary; CI fetches it with
// `go run ./cmd/oxipins fetch`, checked against the pins), else the one `cockpit index install` placed in this user's
// cache is taken. Without either these tests fail rather than skip, as the docker tests do without an engine: you
// asked for them. Each runs its own daemon on its own index directory (COCKPIT_INDEX_DIR), cache and port, never the
// machine's.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

// withBinary installs the pinned binary into a scratch cache from the copy on this machine (failing without one),
// points the index directory at a scratch one, and stops the test's daemon at the end.
func withBinary(t *testing.T) (dir string) {
	t.Helper()
	src := os.Getenv("KTON_TEST_OXIGRAPH")
	if src == "" {
		if bin, _, err := oxibin.Installed(); err == nil {
			src = bin
		}
	}
	if src == "" {
		t.Fatal("no Oxigraph binary on this machine: set KTON_TEST_OXIGRAPH (go run ./cmd/oxipins fetch -o DIR), or run cockpit index install")
	}
	scratchCache(t)
	if _, err := oxibin.Install(context.Background(), oxibin.Options{From: src}); err != nil {
		t.Fatalf("installing %s: %v", src, err)
	}
	dir = t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	t.Setenv(TestDaemonEnv, "1")
	t.Cleanup(func() {
		if l, ok := readLock(dir); ok && l.PID > 0 {
			stopPID(l.PID, 0)
		}
	})
	return dir
}

// The process daemon starts at the first Ensure, answers, is stopped by Stop (its store stays), and the next Ensure
// starts another on the same store, which still holds what the first was given.
func TestProcessDaemon_StartsStopsAndStartsAgainOnItsStore(t *testing.T) {
	dir := withBinary(t)
	ctx := context.Background()
	cfg := processConfig(t.TempDir())
	d, err := Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	l, ok := readLock(dir)
	if !ok || !l.process() || l.PID <= 0 || l.Container != "" || !servesStore(l, dir) || !binaryImage(l.Image) {
		t.Fatalf("lock %+v", l)
	}
	if err := d.load(context.WithValue(ctx, underDaemonLock{}, true), "application/n-quads", "<urn:s> <urn:p> \"kept\" <urn:g> .\n"); err != nil {
		t.Fatal(err)
	}
	if err := Stop(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if servesStore(l, dir) || d.ping(ctx) == nil {
		t.Fatalf("the process %d still serves after Stop", l.PID)
	}
	if _, ok := readLock(dir); ok {
		t.Fatal("daemon.json stays after Stop")
	}
	d2, err := Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	l2, _ := readLock(dir)
	if l2.PID == l.PID {
		t.Fatalf("the same process %d", l.PID)
	}
	body, err := d2.request(ctx, "/query", "text/csv", "query", `ASK { GRAPH <urn:g> { <urn:s> <urn:p> "kept" } }`)
	if err != nil || !strings.Contains(string(body), "true") {
		t.Fatalf("the store did not keep what it held: %s %v", body, err)
	}
}

// Two configurations (two repositories) that both run the pinned binary share the one daemon of the index directory.
func TestProcessDaemon_OneDaemonForTwoConfigurations(t *testing.T) {
	dir := withBinary(t)
	ctx := context.Background()
	a, err := Ensure(ctx, processConfig(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	la, _ := readLock(dir)
	b, err := Ensure(ctx, processConfig(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	lb, _ := readLock(dir)
	if a.URL != b.URL || la.PID != lb.PID {
		t.Fatalf("two daemons: %s (pid %d) and %s (pid %d)", a.URL, la.PID, b.URL, lb.PID)
	}
	// One that names an image meets it as a daemon from another image.
	other := processConfig(t.TempDir())
	other.Raw.Query.Image = "oci://" + busyImage
	if _, err := Ensure(ctx, other); !errors.Is(err, ErrMismatch) {
		t.Fatalf("a configuration with query.image: %v", err)
	}
	if Up(ctx, other) != nil || Up(ctx, processConfig(t.TempDir())) == nil {
		t.Fatal("Up does not tell the binary's daemon from an image's")
	}
}

// A flush restarts the process daemon on its store and port, flushed, as it does a container.
func TestProcessDaemon_AFlushRestartsItOnItsStore(t *testing.T) {
	dir := withBinary(t)
	ctx := context.Background()
	d, err := Ensure(ctx, processConfig(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := readLock(dir)
	var sb strings.Builder
	for i := range 2000 {
		sb.WriteString("<urn:s" + strconv.Itoa(i) + "> <urn:p> \"v\" <urn:g> .\n")
	}
	if err := d.load(context.WithValue(ctx, underDaemonLock{}, true), "application/n-quads", sb.String()); err != nil {
		t.Fatal(err)
	}
	if walSize(filepath.Join(dir, "store")) == 0 {
		t.Fatal("the store wrote no write-ahead log to flush")
	}
	runs := flushRuns.Load()
	f := d.flushWhen(ctx, -1, 0, func(string) int64 { return 0 })
	if f == nil || flushRuns.Load() != runs+1 {
		t.Fatal("no flush")
	}
	after, _ := readLock(dir)
	if after.PID == before.PID || after.URL != before.URL || !after.process() || servesStore(before, dir) {
		t.Fatalf("before %+v, after %+v", before, after)
	}
	if got := inG(t, d); got != "2000" {
		t.Fatalf("after the flush the store holds %s quads", got)
	}
}

// A process daemon whose index sits idle with its log above the threshold is flushed without an ask, on its store.
func TestProcessDaemon_AnIdleOneIsFlushedWithoutAnAsk(t *testing.T) {
	dir := withBinary(t)
	ctx := context.Background()
	d, err := Ensure(ctx, processConfig(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := readLock(dir)
	if err := d.load(context.WithValue(ctx, underDaemonLock{}, true), "application/n-quads", "<urn:s> <urn:p> \"v\" <urn:g> .\n"); err != nil {
		t.Fatal(err)
	}
	defer func(n int64, a, e, g time.Duration) {
		flushThreshold, idleAfter, idleEvery, idleGiveUp = n, a, e, g
	}(flushThreshold, idleAfter, idleEvery, idleGiveUp)
	flushThreshold, idleAfter, idleEvery, idleGiveUp = 1, 200*time.Millisecond, 50*time.Millisecond, 30*time.Second
	f, err := FlushWhenIdle(ctx, dir)
	said, _ := os.ReadFile(filepath.Join(dir, FlushLog))
	if err != nil || f == nil || f.WAL <= 0 {
		t.Fatalf("want the idle daemon flushed: %+v, %v; flush.log: %s", f, err, said)
	}
	after, _ := readLock(dir)
	if after.PID == before.PID || !after.process() || servesStore(before, dir) {
		t.Fatalf("before %+v, after %+v", before, after)
	}
	if got := inG(t, d); got != "1" {
		t.Fatalf("after the flush the store holds %s quads", got)
	}
}

// inG counts the quads of <urn:g>.
func inG(t *testing.T, d *Daemon) string {
	t.Helper()
	body, err := d.request(context.Background(), "/query", "text/csv", "query", `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <urn:g> { ?s ?p ?o } }`)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.SplitN(string(body), "\n", 2)[1])
}

// A pin of another platform is not this platform's binary: a lock naming it is refused, not run.
func TestProcessDaemon_AnotherPlatformsPinIsRefused(t *testing.T) {
	here, err := oxibin.Here()
	if err != nil {
		t.Skip(err)
	}
	withBinary(t)
	for _, p := range oxibin.All() {
		if p.ID() == here.ID() {
			continue
		}
		if _, err := installedBinary(p.ID()); !errors.Is(err, ErrMismatch) {
			t.Errorf("%s/%s's pin: %v", p.OS, p.Arch, err)
		}
	}
	if _, err := installedBinary(here.ID()); err != nil {
		t.Fatal(err)
	}
}
