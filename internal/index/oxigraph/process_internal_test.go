package oxigraph

// The daemon as a process from the pinned binary (process.go), what needs no binary. The tests that run the binary
// are in process_binary_docker_internal_test.go (-tags docker).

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

// The idle flush takes a process daemon for a daemon of this index, as it does a container: its lock names no
// container, and a waiter that asked for one ended with "no daemon of this index", so the log was kept.
func TestProcessDaemon_TheIdleFlushKnowsIt(t *testing.T) {
	defer func(n int64, w func(string, string)) { flushThreshold, idleWaiter = n, w }(flushThreshold, idleWaiter)
	flushThreshold = 1024
	waits := 0
	idleWaiter = func(string, string) { waits++ }
	for _, c := range []struct {
		name string
		l    lock
		want bool
	}{
		{"a process", lock{URL: "http://127.0.0.1:1", Engine: processEngine, PID: 1}, true},
		{"a container", lock{URL: "http://127.0.0.1:1", Engine: "docker", Container: "c"}, true},
		{"neither", lock{URL: "http://127.0.0.1:1"}, false},
	} {
		dir := t.TempDir()
		store := filepath.Join(dir, "store")
		if err := os.MkdirAll(store, 0o755); err != nil {
			t.Fatal(err)
		}
		wal := filepath.Join(store, "000001.log")
		if err := os.WriteFile(wal, make([]byte, 4096), 0o644); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(c.l)
		if err := os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		waits = 0
		(&Daemon{Dir: dir}).startIdleFlush("")
		if (waits == 1) != c.want {
			t.Errorf("%s: the end of a build started %d waits, want one: %v", c.name, waits, c.want)
		}
		if err := os.Truncate(wal, 0); err != nil { // so the waiter ends at its first look
			t.Fatal(err)
		}
		_, _ = FlushWhenIdle(context.Background(), dir)
		said, _ := os.ReadFile(filepath.Join(dir, FlushLog))
		if strings.Contains(string(said), "no daemon of this index") == c.want {
			t.Errorf("%s: flush.log says %q", c.name, said)
		}
	}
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
