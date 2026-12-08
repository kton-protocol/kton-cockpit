//go:build docker

package oxigraph

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

const oneDaemonImage = "ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767"

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// startedTheOldWay starts a daemon on the store of startedAs as v0.5.24 and the 07.12. builds did (cockpit-runtime
// a3acfc71): named after that spelling of the directory, --restart unless-stopped, no store label, and a
// daemon.json without "restart". It holds a little data, written so its write-ahead log is above 1 KiB. The test
// label is only so that a killed run's container is found (testdaemon); the code under test does not look at it.
func startedTheOldWay(t *testing.T, startedAs string) (name string, d *Daemon) {
	t.Helper()
	name = oldName(startedAs)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	store := filepath.Join(startedAs, "store")
	docker(t, "run", "-d", "--name", name, "--restart", "unless-stopped", "--label", TestLabel,
		"--publish", "127.0.0.1::7878", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--cap-drop=ALL", "--security-opt=no-new-privileges", "--memory", "512m",
		"--volume", store+":/data", oneDaemonImage, "serve", "--location", "/data", "--bind", "0.0.0.0:7878")
	addr := strings.SplitN(docker(t, "port", name, "7878/tcp"), "\n", 2)[0]
	d = &Daemon{URL: "http://" + addr, Dir: startedAs}
	if !d.waitUp(context.Background(), time.Minute, 200*time.Millisecond) {
		t.Fatal("the old daemon did not answer")
	}
	ctx := context.WithValue(context.Background(), underDaemonLock{}, true)
	if err := d.schema(ctx, true); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&sb, "<urn:s%d> <urn:p> \"value %d\" <urn:g> .\n", i, i)
	}
	if err := d.load(ctx, "application/n-quads", sb.String()); err != nil {
		t.Fatal(err)
	}
	// As v0.5.24 wrote it: no "restart".
	b, _ := json.MarshalIndent(map[string]any{"container": name, "url": d.URL, "image": oneDaemonImage, "schema": Schema,
		"memory": "512m", "memoryFrom": "default", "engine": "docker"}, "", "  ")
	if err := os.WriteFile(filepath.Join(startedAs, "daemon.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return name, d
}

func exists(name string) bool { return exec.Command("docker", "inspect", name).Run() == nil }

// quads counts what the store holds.
func quads(t *testing.T, d *Daemon) string {
	t.Helper()
	body, err := d.request(context.Background(), "/query", "text/csv", "query", `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <urn:g> { ?s ?p ?o } }`)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.SplitN(string(body), "\n", 2)[1])
}

// onlyOne says the store has exactly one container, the one daemon.json names, running with --restart no.
func onlyOne(t *testing.T, dir string) lock {
	t.Helper()
	on, err := containersOn(context.Background(), "docker", dir)
	if err != nil {
		t.Fatal(err)
	}
	l, ok := readLock(dir)
	if !ok || len(on) != 1 || on[0].Name != l.Container || on[0].State != "running" {
		t.Fatalf("want one running container on the store, the one daemon.json names: %+v, lock %+v", on, l)
	}
	if p := docker(t, "inspect", "--format", "{{.HostConfig.RestartPolicy.Name}}", l.Container); p != "no" || l.Restart != "no" {
		t.Fatalf("restart policy %q, lock %q: want no", p, l.Restart)
	}
	return l
}

// A flush between steps (and so every flush: they restart through the same run) on a daemon an older cockpit
// started, under either spelling of the directory, stops that daemon before the optimize: the optimize flushes
// (it would fail on the store's lock beside a running daemon), and afterwards the store has one container, the
// one daemon.json names, restart no, its data there (cockpit-runtime a3acfc71: the flush stopped a name it
// computed, left kton-cockpit-index-894d0d30eacd serving and kton-cockpit-index-9cefba17a46b looping beside it).
func TestOxigraph_AFlushStopsTheDaemonAnOlderCockpitStartedUnderAnotherSpelling(t *testing.T) {
	t.Setenv(TestDaemonEnv, "1")
	defer func(was func(string) int64) { stepFlushAt = was }(stepFlushAt)
	stepFlushAt = func(string) int64 { return 1 << 10 }
	for _, startedByAlias := range []bool{true, false} {
		t.Run(fmt.Sprintf("startedByAlias=%v", startedByAlias), func(t *testing.T) {
			dir, alias := twoSpellings(t)
			startedAs, flushedAs := dir, alias
			if startedByAlias {
				startedAs, flushedAs = alias, dir
			}
			old, d := startedTheOldWay(t, startedAs)
			oldID := docker(t, "inspect", "--format", "{{.Id}}", old)
			want := quads(t, d)
			t.Cleanup(func() { _ = clearStore(context.Background(), "docker", dir) })
			if n := walSize(filepath.Join(dir, "store")); n <= 1<<10 {
				t.Fatalf("want a log above 1 KiB, got %d", n)
			}
			flog := filepath.Join(dir, FlushLog)
			_ = os.Remove(flog)
			f := (&Daemon{URL: d.URL, Dir: flushedAs}).flushBetweenSteps(context.Background())
			if f == nil {
				t.Fatal("want a flush")
			}
			if id, err := exec.Command("docker", "inspect", "--format", "{{.Id}}", old).Output(); err == nil && strings.TrimSpace(string(id)) == oldID {
				t.Fatalf("the old daemon %s is still there", old)
			}
			b, _ := os.ReadFile(flog)
			if !strings.Contains(string(b), "flush at start (") || strings.Contains(string(b), "failed") {
				t.Fatalf("want the optimize to have flushed on the stopped store: %s", b)
			}
			l := onlyOne(t, dir)
			if got := quads(t, &Daemon{URL: l.URL, Dir: dir}); got != want {
				t.Fatalf("the store holds %s quads after the flush, want %s", got, want)
			}
		})
	}
}

// A cockpit that finds a daemon an older cockpit started changes it to --restart no in place and removes what
// that cockpit left on the store beside it: a container in a restart loop on the store's lock, as ai1's
// kton-cockpit-index-9cefba17a46b (cockpit-runtime a3acfc71). The daemon goes on serving, the same container.
func TestOxigraph_EnsureChangesAnOldDaemonAndRemovesTheContainerLoopingBesideIt(t *testing.T) {
	t.Setenv(TestDaemonEnv, "1")
	dir, alias := twoSpellings(t)
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	old, d := startedTheOldWay(t, dir)
	id := docker(t, "inspect", "--format", "{{.Id}}", old)
	// What the 07.12. build's failed flush left: a daemon of the other spelling, unless-stopped, on the store
	// the old one holds, so it exits on /data/LOCK and the engine starts it again, over and over.
	loop := oldName(alias)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", loop).Run() })
	docker(t, "run", "-d", "--name", loop, "--restart", "unless-stopped", "--label", TestLabel, "--memory", "256m",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--volume", filepath.Join(alias, "store")+":/data", oneDaemonImage, "serve", "--location", "/data", "--bind", "0.0.0.0:7878")
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(500 * time.Millisecond) {
		if docker(t, "inspect", "--format", "{{.State.Status}}", loop) == "restarting" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the second container never restart-looped")
		}
	}
	cfg := &config.Config{}
	cfg.Raw.Query.Image = "oci://" + oneDaemonImage
	cfg.Raw.Index.Memory = "512m"
	got, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != d.URL || docker(t, "inspect", "--format", "{{.Id}}", old) != id {
		t.Fatalf("want the old daemon used as it is: %s", got.URL)
	}
	if exists(loop) {
		t.Fatalf("the looping container %s is still there", loop)
	}
	onlyOne(t, dir)
	t.Cleanup(func() { _ = clearStore(context.Background(), "docker", dir) })
}

// A flush whose new daemon does not come up removes the container it started, so none is left on the store, and
// daemon.json is not rewritten to name it; the next start serves the store as it was. An optimize that fails
// does not stop the start: the daemon starts on the store as it is, the one container on it.
func TestOxigraph_AFlushThatFailsLeavesNoContainer(t *testing.T) {
	t.Setenv(TestDaemonEnv, "1")
	defer func(was func(string) int64) { stepFlushAt = was }(stepFlushAt)
	stepFlushAt = func(string) int64 { return 1 << 10 }
	dir, _ := twoSpellings(t)
	_, d := startedTheOldWay(t, dir)
	want := quads(t, d)
	t.Cleanup(func() { _ = clearStore(context.Background(), "docker", dir) })

	defer func(was []string, wait time.Duration) { serveCommand, startWait = was, wait }(serveCommand, startWait)
	serveCommand, startWait = []string{"--version"}, 5*time.Second // exits at once, never answers
	if f := d.flushBetweenSteps(context.Background()); f != nil {
		t.Fatalf("a flush whose daemon never came up reports %+v", f)
	}
	if on, err := containersOn(context.Background(), "docker", dir); err != nil || len(on) != 0 {
		t.Fatalf("containers left on the store after a failed flush: %+v %v", on, err)
	}
	serveCommand, startWait = []string{"serve", "--location", "/data", "--bind", "0.0.0.0:7878"}, time.Minute

	defer func(was []string) { optimizeCommand = was }(optimizeCommand)
	optimizeCommand = []string{"no-such-command"}
	if _, err := run(context.Background(), "docker", dir, oneDaemonImage, "512m", "", "", 1<<10); err != nil {
		t.Fatal(err)
	}
	l := onlyOne(t, dir)
	if got := quads(t, &Daemon{URL: l.URL, Dir: dir}); got != want {
		t.Fatalf("the store holds %s quads, want %s", got, want)
	}
}

// Two stores, each with a daemon the cockpit started: their containers (and their optimizes) never share a name,
// and a flush of one store's daemon leaves the other's as it was (cockpit-runtime 5187594d: a flush in Wolfgang's
// window removed the container kept on Gregor's store, whose name its build computed too).
func TestOxigraph_AFlushOfOneStoreLeavesAnotherStoresDaemon(t *testing.T) {
	t.Setenv(TestDaemonEnv, "1")
	defer func(was func(string) int64) { stepFlushAt = was }(stepFlushAt)
	stepFlushAt = func(string) int64 { return 1 << 10 }
	ctx := context.Background()
	a, b := t.TempDir(), t.TempDir()
	da, err := run(ctx, "docker", a, oneDaemonImage, "512m", "", "", 1<<40)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clearStore(context.Background(), "docker", a) })
	db, err := run(ctx, "docker", b, oneDaemonImage, "512m", "", "", 1<<40)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clearStore(context.Background(), "docker", b) })
	la, lb := onlyOne(t, a), onlyOne(t, b)
	if la.Container == lb.Container || la.Container+"-optimize" == lb.Container+"-optimize" {
		t.Fatalf("two stores share the name %s", la.Container)
	}
	idA := docker(t, "inspect", "--format", "{{.Id}}", la.Container)
	var sb strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&sb, "<urn:s%d> <urn:p> \"value %d\" <urn:g> .\n", i, i)
	}
	if err := db.load(context.WithValue(ctx, underDaemonLock{}, true), "application/n-quads", sb.String()); err != nil {
		t.Fatal(err)
	}
	if f := db.flushBetweenSteps(ctx); f == nil {
		t.Fatal("want store b flushed")
	}
	if got := docker(t, "inspect", "--format", "{{.Id}} {{.State.Status}}", la.Container); got != idA+" running" {
		t.Fatalf("store a's daemon after store b's flush: %s, want %s running", got, idA)
	}
	if da.ping(ctx) != nil {
		t.Fatal("store a's daemon does not answer after store b's flush")
	}
	onlyOne(t, b)
}
