package oxigraph

// The daemon as a process from the pinned binary (process.go). The tests that run the binary need it on this machine,
// and never download it: KTON_TEST_OXIGRAPH names a copy (upstream's oxigraph_v0.5.11_<platform>, or the cockpit
// release's asset), else the one `cockpit index install` placed in this user's cache is taken. Without either they
// skip, so the default test run needs no network. Each runs its own daemon on its own index directory
// (COCKPIT_INDEX_DIR), cache and port, never the machine's.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

// scratchCache points the user cache directory at a directory of the test's.
func scratchCache(t *testing.T) {
	t.Helper()
	c := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", c)
	t.Setenv("LocalAppData", c)
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		t.Setenv("HOME", c)
	}
}

// processConfig is a configuration whose daemon runs as a process: index.kind oxigraph, no image, no URL, and an
// engine that is not there, so nothing asks a container engine.
func processConfig(root string) *config.Config {
	cfg := &config.Config{RepoRoot: root}
	cfg.Raw.Index.Kind = "oxigraph"
	cfg.Raw.Execution.Engine = "kton-no-such-engine"
	return cfg
}

// withBinary installs the pinned binary into a scratch cache from the copy on this machine (skipping without one),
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
		t.Skip("no Oxigraph binary on this machine: set KTON_TEST_OXIGRAPH, or run cockpit index install")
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

// The process runs the store on loopback with the engine's query timeout at the ask's maximum, as the container does.
func TestProcessDaemon_ServeArgsCarryTheQueryTimeout(t *testing.T) {
	args := processServe("/s", "127.0.0.1:1")
	want := []string{"serve", "--location", "/s", "--bind", "127.0.0.1:1", "--timeout-s", strconv.Itoa(int(MaxQueryTimeout / time.Second))}
	if !slices.Equal(args, want) {
		t.Fatalf("%v, want %v", args, want)
	}
}

// Without query.image the daemon is the pinned binary of this platform; with it, the image: two daemons, so two
// configurations that differ there do not share one (ErrMismatch), as two images did not.
func TestProcessDaemon_TheBinaryIsTheDaemonsImage(t *testing.T) {
	p, err := oxibin.Here()
	if err != nil {
		t.Skip(err)
	}
	cfg := processConfig(t.TempDir())
	if got := wantedImage(cfg); got != p.ID() || !binaryImage(got) {
		t.Fatalf("without query.image: %q, want %q", got, p.ID())
	}
	cfg.Raw.Query.Image = "oci://" + busyImage
	if got := wantedImage(cfg); got != busyImage || binaryImage(got) {
		t.Fatalf("with query.image: %q", got)
	}
}

// A configuration whose daemon runs as a process, on a machine without the binary, is refused at the start, naming
// `cockpit index install`; nothing is fetched and nothing started.
func TestProcessDaemon_AMissingBinaryIsRefusedNamingInstall(t *testing.T) {
	if _, err := oxibin.Here(); err != nil {
		t.Skip(err)
	}
	scratchCache(t)
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	_, err := Ensure(context.Background(), processConfig(t.TempDir()))
	if !errors.Is(err, oxibin.ErrNotInstalled) || !strings.Contains(err.Error(), "cockpit index install") {
		t.Fatalf("want a refusal naming cockpit index install, got %v", err)
	}
	if _, ok := readLock(dir); ok {
		t.Fatal("a daemon.json was written")
	}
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
		t.Skip("the store wrote no write-ahead log to flush")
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

// inG counts the quads of <urn:g>.
func inG(t *testing.T, d *Daemon) string {
	t.Helper()
	body, err := d.request(context.Background(), "/query", "text/csv", "query", `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <urn:g> { ?s ?p ?o } }`)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.SplitN(string(body), "\n", 2)[1])
}

// A pid daemon.json names may be another process's by now (a reboot, a reused pid): it is not stopped unless its
// command line serves this store.
func TestProcessDaemon_AReusedPidIsNotStopped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot read another process's command line")
	}
	other := exec.Command("sleep", "300")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- other.Wait() }()
	t.Cleanup(func() { other.Process.Kill() })
	dir := t.TempDir()
	b, _ := json.Marshal(lock{URL: "http://127.0.0.1:1", Engine: processEngine, PID: other.Process.Pid, Binary: "/nowhere/oxigraph"})
	if err := os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := clearProcess(dir); err != nil {
		t.Fatalf("clearProcess: %v", err)
	}
	select {
	case err := <-ended:
		t.Fatalf("the process %d (sleep 300, not an Oxigraph on this store) was stopped: %v", other.Process.Pid, err)
	case <-time.After(time.Second):
	}
}

// Whether a live pid is the daemon of a store: its command line serves that store as --location, exactly (another
// store whose path begins the same is not it); where the command line cannot be read (Windows), only while the lock's
// daemon answers, so a stale lock's pid after a reboot is left alone.
func TestProcessDaemon_WhichPidServesTheStore(t *testing.T) {
	never := func() bool { t.Fatal("asked the daemon although the command line was read"); return false }
	store := "/c/kton-cockpit/index/store"
	for _, c := range []struct {
		args string
		want bool
	}{
		{" /x/oxigraph serve --location /c/kton-cockpit/index/store --bind 127.0.0.1:1 --timeout-s 120 ", true},
		{" /x/oxigraph serve --location /c/kton-cockpit/index/store2 --bind 127.0.0.1:1 ", false},
		{" /x/oxigraph serve --location /c/kton-cockpit/index/store/sub --bind 127.0.0.1:1 ", false},
		{" /x/oxigraph optimize --location /c/kton-cockpit/index/store ", false},
		{" sleep 300 ", false},
		{"", false},
	} {
		if got := serves(c.args, true, store, never); got != c.want {
			t.Errorf("%q: %v, want %v", c.args, got, c.want)
		}
	}
	if serves("", false, store, func() bool { return false }) {
		t.Error("an unreadable command line and a daemon that does not answer: taken for the daemon")
	}
	if !serves("", false, store, func() bool { return true }) {
		t.Error("an unreadable command line and a daemon that answers: not taken for the daemon")
	}
}

// A pin of another platform is not this platform's binary: a lock naming it is refused, not run.
func TestProcessDaemon_AnotherPlatformsPinIsRefused(t *testing.T) {
	here, err := oxibin.Here()
	if err != nil {
		t.Skip(err)
	}
	src := os.Getenv("KTON_TEST_OXIGRAPH")
	if src == "" {
		t.Skip("no Oxigraph binary on this machine: set KTON_TEST_OXIGRAPH")
	}
	scratchCache(t)
	if _, err := oxibin.Install(context.Background(), oxibin.Options{From: src}); err != nil {
		t.Fatal(err)
	}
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
