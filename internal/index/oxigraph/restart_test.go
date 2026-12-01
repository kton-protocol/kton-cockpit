//go:build docker

package oxigraph_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// The daemon runs with --restart unless-stopped, so the engine brings it back after a crash or a
// reboot; the next cockpit finds it at the port the engine chose anew and uses it, on its store,
// rather than starting another.
func TestOxigraph_ADaemonTheEngineRestartedIsFoundAgain(t *testing.T) {
	ctx := context.Background()
	t.Setenv(oxigraph.TestDaemonEnv, "") // this test is about the production restart policy
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	f := author(t, r, cfg, "one")
	const attributed = `SELECT ?a WHERE { ?a <http://www.w3.org/ns/prov#wasAttributedTo> ?k }`
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("want a lock")
	}
	inspect := func(format string) string {
		t.Helper()
		out, err := exec.Command("docker", "inspect", "--format", format, l.Container).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	if p := inspect("{{.HostConfig.RestartPolicy.Name}}"); p != "unless-stopped" {
		t.Fatalf("want restart policy unless-stopped, got %q", p)
	}
	id := inspect("{{.Id}}")

	// What the engine does after a crash: the same container, started again, its port chosen anew.
	if out, err := exec.Command("docker", "restart", l.Container).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	d2, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := inspect("{{.Id}}"); got != id {
		t.Fatal("want the restarted container used, not a new one")
	}
	if _, l2, _ := oxigraph.Running(ctx); l2 == nil || l2.URL != d2.URL {
		t.Fatalf("want the lock to name where it answers now (%s): %+v", d2.URL, l2)
	}
	if a := query(t, d2, cfg, attributed); !holds(a, "a", f) || !a.Kept {
		t.Fatalf("want f without reading in again: %+v", a)
	}
}

// The daemon is stopped with rm -f, which leaves its write-ahead log unflushed, and the next start would
// replay all of it before answering. A start on a store whose log is above the threshold flushes it first;
// one on a store without new data does not.
func TestOxigraph_AStartFlushesALargeWriteAheadLog(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	defer oxigraph.SetWALThreshold(1 << 10)()
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	store := filepath.Join(dir, "store")
	if err := oxigraph.Stop(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if n := oxigraph.WALSize(store); n <= 1<<10 {
		t.Fatalf("want a write-ahead log above the threshold after the build, got %d bytes", n)
	}
	before := oxigraph.OptimizeRuns()
	d, err = oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := oxigraph.OptimizeRuns() - before; got != 1 {
		t.Fatalf("want the start to optimize once, ran %d", got)
	}
	if n := oxigraph.WALSize(store); n > 1<<10 {
		t.Fatalf("want the log flushed below the threshold, got %d bytes", n)
	}
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f still there after the flush: %+v", a)
	}
	// Nothing new was written: the next start has nothing to flush. An idle open writes a little log of
	// its own (sometimes above 1 KiB: cockpit-runtime saw 1 failure in 3), so this half measures against
	// 1 MiB, far above what an idle open writes and far below the real threshold.
	if err := oxigraph.Stop(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	defer oxigraph.SetWALThreshold(1 << 20)()
	if n := oxigraph.WALSize(store); n > 1<<20 {
		t.Fatalf("an idle serve wrote %d bytes of log; the threshold for this half is too low", n)
	}
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if got := oxigraph.OptimizeRuns() - before; got != 1 {
		t.Fatalf("want no second optimize, ran %d in all", got)
	}
}

// An optimize cut off by its timeout leaves no container behind holding the store, and the daemon starts
// anyway, replaying the log as before (kton-review and cockpit-runtime F2 on #282).
func TestOxigraph_AnOptimizeThatTimesOutLeavesNoContainer(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	defer oxigraph.SetWALThreshold(1 << 10)()
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	if err := oxigraph.Stop(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	// A command that outlives the timeout: the image's own server, which never exits by itself. A
	// timeout then kills only the engine's client, and the container goes on holding the store.
	defer oxigraph.SetOptimizeCommand("serve", "--location", "/data", "--bind", "127.0.0.1:7878")()
	defer oxigraph.SetOptimizeWait(3 * time.Second)()
	if d, err = oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatalf("the daemon must start even when its optimize times out: %v", err)
	}
	out, err := exec.Command(cfg.Raw.Execution.EngineOrDefault(), "ps", "-a", "--filter",
		"name=^"+oxigraph.OptimizeContainer(dir)+"$", "--format", "{{.Names}}").Output()
	if err != nil {
		t.Fatal(err)
	}
	if left := strings.TrimSpace(string(out)); left != "" {
		t.Fatalf("an optimize container is left behind holding the store: %s", left)
	}
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f still there after a cut-off optimize: %+v", a)
	}
}

// The daemons these tests start are never brought back by the engine and carry the test label, so a killed
// run leaves nothing in a restart loop and the next run can find what it left.
func TestOxigraph_ATestDaemonIsLabelledAndNotRestarted(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	cfg := indexed(t, testrepo.New(t))
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("want a lock")
	}
	out, err := exec.Command("docker", "inspect", "--format", `{{.HostConfig.RestartPolicy.Name}} {{index .Config.Labels "kton.test"}}`, l.Container).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "no 1" {
		t.Errorf("restart policy and label: %q, want \"no 1\"", got)
	}
}
