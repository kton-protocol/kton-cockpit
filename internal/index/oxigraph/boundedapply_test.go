//go:build docker

package oxigraph_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// registryDump is what the store holds of the registries a query read, as sorted lines: every quad of every graph
// a registry holds or attests, and what urn:kton:index says of the registries and of those graphs (the stat
// aside, which follows the files and not the read). Two reads of the same registries write the same dump.
func registryDump(t *testing.T, d *oxigraph.Daemon) []string {
	t.Helper()
	ctx := context.Background()
	var out []string
	rows, err := d.IndexRows(ctx, `SELECT ?g ?s ?p ?o WHERE { GRAPH <urn:kton:index> { ?r ?hp ?g FILTER(?hp IN (<urn:kton:holds>, <urn:kton:attests>)) }
  GRAPH ?g { ?s ?p ?o } }`)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		out = append(out, "Q "+r["g"]+" "+r["s"]+" "+r["p"]+" "+r["o"])
	}
	rows, err = d.IndexRows(ctx, `SELECT DISTINCT ?s ?p ?o WHERE { GRAPH <urn:kton:index> {
  { ?s ?p ?o FILTER(STRSTARTS(STR(?s), "urn:kton:reg:") && ?p != <urn:kton:stat> && ?p != <urn:kton:readFor> && ?p != <urn:kton:dir>) }
  UNION { ?r ?hp ?s FILTER(?hp IN (<urn:kton:holds>, <urn:kton:attests>)) ?s ?p ?o } } }`)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		out = append(out, "I "+r["s"]+" "+r["p"]+" "+r["o"])
	}
	sort.Strings(out)
	return out
}

// markers are the progress markers of unfinished registry reads in the store.
func markers(t *testing.T, d *oxigraph.Daemon) []map[string]string {
	t.Helper()
	rows, err := d.IndexRows(context.Background(), `SELECT ?r ?o WHERE { GRAPH <urn:kton:index> { ?r <urn:kton:applied> ?o } }`)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func sameLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") == strings.Join(want, "\n") {
		return
	}
	have := map[string]bool{}
	for _, l := range got {
		have[l] = true
	}
	var missing, extra []string
	for _, l := range want {
		if !have[l] {
			missing = append(missing, l)
		}
		delete(have, l)
	}
	for l := range have {
		extra = append(extra, l)
	}
	t.Fatalf("%s: %d lines, want %d; missing %d (%.3q), extra %d (%.3q)", what, len(got), len(want), len(missing), missing, len(extra), extra)
}

// a repository whose plankton registry holds n activities (each with its two files).
func repoOf(t *testing.T, n int) (*testrepo.Repo, *config.Config, []string) {
	t.Helper()
	r := testrepo.New(t)
	cfg := indexed(t, r)
	var ids []string
	for i := range n {
		ids = append(ids, author(t, r, cfg, fmt.Sprintf("r%d", i)))
	}
	return r, cfg, ids
}

// SPEC §12.4 (cockpit-runtime 058fffc9, hub 08.12.): a registry larger than one step is read in several, and a
// read that stops after step k is resumed at step k by the next, not at the first record. What the store then
// holds is what one uninterrupted read writes, and no marker of the read is left.
func TestOxigraph_AReadStoppedAfterAStepResumesThere(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	_, cfg, ids := repoOf(t, 6)
	plankton := oxigraph.RegIRI(cfg.PlanktonDir)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	// One uninterrupted read first, at the default bound, for what the store must hold in the end and for how
	// many entries the registry's read writes.
	s0, e0, _ := oxigraph.ApplySteps()
	query(t, d, cfg, attributed)
	s1, e1, _ := oxigraph.ApplySteps()
	total := int(e1 - e0)
	if total < 6 || s1-s0 < 1 {
		t.Fatalf("one read wrote %d entries in %d steps; want at least the 6 records", total, s1-s0)
	}
	oneShot := registryDump(t, d)
	if err := d.Clear(ctx); err != nil {
		t.Fatal(err)
	}

	const per, stopAfter = 2, 2 // two entries a step; the read stops once two steps are written
	defer oxigraph.SetApplyStep(per, 1<<30)()
	killed := errors.New("killed after a step")
	steps := 0
	undo := oxigraph.SetApplyStepHook(func(reg string, written int) error {
		if reg != plankton {
			return nil
		}
		if steps++; steps == stopAfter {
			return killed
		}
		return nil
	})
	s0, e0, r0 := oxigraph.ApplySteps()
	if _, err := oxigraph.Query(ctx, d, cfg, keys(t, cfg), attributed); !errors.Is(err, killed) {
		t.Fatalf("want the read to stop after step %d, got %v", stopAfter, err)
	}
	undo()
	if m := markers(t, d); len(m) != stopAfter || m[0]["r"] != plankton {
		t.Fatalf("after %d steps: markers %v, want %d of the plankton registry", stopAfter, m, stopAfter)
	}

	s1, e1, r1 := oxigraph.ApplySteps()
	a := query(t, d, cfg, attributed)
	s2, e2, r2 := oxigraph.ApplySteps()
	if r2-r1 != 1 || r1 != r0 {
		t.Errorf("resumed reads: %d, want 1", r2-r1)
	}
	if got, want := int(e2-e1), total-per*stopAfter; got != want {
		t.Errorf("the resumed read wrote %d entries, want %d (the %d not written before; %d were)", got, want, want, e1-e0)
	}
	if got, want := int(s2-s1), (total-per*stopAfter+per-1)/per; got != want {
		t.Errorf("the resumed read wrote %d steps, want %d", got, want)
	}
	if int(s1-s0) != stopAfter {
		t.Errorf("the stopped read wrote %d steps, want %d", s1-s0, stopAfter)
	}
	for _, id := range ids {
		if !holds(a, "a", id) {
			t.Errorf("%s is not in the answer after the resumed read", id)
		}
	}
	if m := markers(t, d); len(m) != 0 {
		t.Errorf("markers left after the read was done: %v", m)
	}
	sameLines(t, "the store after a stopped and resumed read, against one uninterrupted read", registryDump(t, d), oneShot)
}

// The daemon killed between the two loads of a step (its holds written, its quads not) stays down, is started
// by the next query through the cockpit's start path, and that query resumes the read at the step the kill
// interrupted: the steps written before are not written again, and the store holds what one read writes.
func TestOxigraph_ADaemonKilledInAReadIsStartedAgainAndTheReadResumes(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	_, cfg, ids := repoOf(t, 5)
	plankton := oxigraph.RegIRI(cfg.PlanktonDir)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	_, e0, _ := oxigraph.ApplySteps()
	query(t, d, cfg, attributed)
	_, e1, _ := oxigraph.ApplySteps()
	total := int(e1 - e0)
	oneShot := registryDump(t, d)
	if err := d.Clear(ctx); err != nil {
		t.Fatal(err)
	}

	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("want a lock")
	}
	const per, killAt = 2, 3 // the kill lands between the holds and the quads of the third step
	defer oxigraph.SetApplyStep(per, 1<<30)()
	calls := 0
	undo := oxigraph.SetApplyHook(func(reg string) {
		if reg != plankton {
			return
		}
		if calls++; calls == killAt {
			if out, err := exec.Command("docker", "kill", l.Container).CombinedOutput(); err != nil {
				t.Errorf("docker kill: %v\n%s", err, out)
			}
		}
	})
	if _, err := oxigraph.Query(ctx, d, cfg, keys(t, cfg), attributed); err == nil {
		t.Fatal("want the read to fail with its daemon killed")
	}
	undo()
	// Not brought back by the engine: a killed daemon stays down until a cockpit starts it.
	time.Sleep(2 * time.Second)
	out, err := exec.Command("docker", "inspect", "--format", "{{.State.Status}} {{.RestartCount}} {{.HostConfig.RestartPolicy.Name}}", l.Container).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "exited 0 no" {
		t.Fatalf("the killed daemon: %q, want \"exited 0 no\"", got)
	}

	d2, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, e1, r1 := oxigraph.ApplySteps()
	a := query(t, d2, cfg, attributed)
	_, e2, r2 := oxigraph.ApplySteps()
	if r2-r1 != 1 {
		t.Errorf("resumed reads: %d, want 1", r2-r1)
	}
	if got, want := int(e2-e1), total-per*(killAt-1); got != want {
		t.Errorf("after the kill the read wrote %d entries, want %d: the steps before the kill are not written again", got, want)
	}
	for _, id := range ids {
		if !holds(a, "a", id) {
			t.Errorf("%s is not in the answer after the resumed read", id)
		}
	}
	if m := markers(t, d2); len(m) != 0 {
		t.Errorf("markers left after the read was done: %v", m)
	}
	sameLines(t, "the store after a kill and a resumed read, against one uninterrupted read", registryDump(t, d2), oneShot)
}

// A daemon runs with --restart no: one that dies is not started again by the engine (which would replay its whole
// write-ahead log inside the same memory limit, and be killed again: cockpit-runtime 058fffc9), and a daemon a
// cockpit before this one started with unless-stopped is changed to no in place, once, at the next Ensure.
func TestOxigraph_ADaemonIsNotRestartedByTheEngineAndAnOldOneIsChanged(t *testing.T) {
	ctx := context.Background()
	t.Setenv(oxigraph.TestDaemonEnv, "") // the production policy, not a test daemon's
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	cfg := indexed(t, testrepo.New(t))
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("want a lock")
	}
	policy := func() string {
		t.Helper()
		out, err := exec.Command("docker", "inspect", "--format", "{{.HostConfig.RestartPolicy.Name}}", l.Container).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	if p := policy(); p != "no" {
		t.Fatalf("restart policy %q, want no", p)
	}
	if l.Restart != "no" {
		t.Fatalf("the lock says restart %q, want no", l.Restart)
	}

	// A daemon as an older cockpit left it: unless-stopped, and a lock that does not say.
	if out, err := exec.Command("docker", "update", "--restart", "unless-stopped", l.Container).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lockFile := filepath.Join(dir, "daemon.json")
	b, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(b), `"restart": "no"`, `"restart": ""`, 1)
	if old == string(b) {
		t.Fatalf("the lock has no restart to take out: %s", b)
	}
	if err := os.WriteFile(lockFile, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	before := oxigraph.RestartMigrations()
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if p := policy(); p != "no" {
		t.Fatalf("an old daemon's restart policy after Ensure: %q, want no", p)
	}
	if _, l2, _ := oxigraph.Running(ctx); l2 == nil || l2.Restart != "no" || l2.Container != l.Container {
		t.Fatalf("the lock after the change: %+v, want the same container, restart no", l2)
	}
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if got := oxigraph.RestartMigrations() - before; got != 1 {
		t.Fatalf("changed %d times, want once", got)
	}
}

// A daemon is started on a store whose write-ahead log is larger than its memory can replay (a daemon killed in a
// large read leaves one): the flush at start runs in memory enough for the log, so it flushes, and the daemon
// starts in its own memory on a store with nothing to replay (cockpit-runtime 058fffc9: a 1g window's index,
// whose flush was killed as the daemon was).
func TestOxigraph_AStartFlushesALogLargerThanTheDaemonsMemory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	cfg := indexed(t, testrepo.New(t))
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	// About 35 MB of quads, in loads of 1 MB, leave well over 128 MB of log.
	for c := range 35 {
		var b bytes.Buffer
		for i := 0; b.Len() < 1<<20; i++ {
			fmt.Fprintf(&b, "<http://example.org/s%d_%d> <http://example.org/p%d> \"a value long enough to weigh %d %d\" <http://example.org/g%d> .\n", c, i, i%50, c, i, i%1000)
		}
		resp, err := http.Post(d.URL+"/store", "application/n-quads", &b)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("loading: %s", resp.Status)
		}
	}
	store := filepath.Join(dir, "store")
	if err := oxigraph.Stop(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	wal := oxigraph.WALSize(store)
	if wal < 128<<20 {
		t.Fatalf("a log of %d MB; want more than the 128m the daemon gets", wal>>20)
	}
	defer oxigraph.SetWALThreshold(1 << 20)() // the log is below the 256 MiB a start flushes above
	cfg.Raw.Index.Memory = "128m"
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatalf("the daemon must start on a log larger than its memory: %v", err)
	}
	log, _ := os.ReadFile(filepath.Join(dir, "flush.log"))
	if !strings.Contains(string(log), "flush at start (pid") || strings.Contains(string(log), "failed") {
		t.Fatalf("want the flush at start done, flush.log:\n%s", log)
	}
	if n := oxigraph.WALSize(store); n > 1<<20 {
		t.Fatalf("want the log flushed, %d bytes left", n)
	}
	if _, l, _ := oxigraph.Running(ctx); l == nil || l.Memory != "128m" {
		t.Fatalf("want the daemon running in its own 128m: %+v", l)
	}
}

// A step is bounded by the bytes of its quads too: under a bound smaller than any record, every record is a step
// of its own, and the read is whole.
func TestOxigraph_AStepIsBoundedByBytesToo(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	_, cfg, ids := repoOf(t, 3)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	defer oxigraph.SetApplyStep(1<<30, 1)()
	s0, e0, _ := oxigraph.ApplySteps()
	a := query(t, d, cfg, attributed)
	s1, e1, _ := oxigraph.ApplySteps()
	if e1-e0 < 3 || s1-s0 != e1-e0 {
		t.Fatalf("%d entries in %d steps; want one step per entry, at least 3", e1-e0, s1-s0)
	}
	for _, id := range ids {
		if !holds(a, "a", id) {
			t.Errorf("%s is not in the answer", id)
		}
	}
}
