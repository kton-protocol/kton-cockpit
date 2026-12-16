package oxigraph

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// lsEngine is a fake container engine for `index ls`/`prune`: containers holds one line per container, name, state,
// started, store label, test label and /data source, tab-separated; ps lists them, inspect prints a line as
// inspectFormat would, rm removes them. Every command goes to log.
func lsEngine(t *testing.T, lines ...string) (engine, state string) {
	t.Helper()
	state = t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "containers"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
S="` + state + `"
echo "$*" >> "$S/log"
cmd="$1"; shift
case "$cmd" in
ps) cut -f1 "$S/containers" | grep . ; exit 0 ;;
inspect)
  shift 2; rc=0
  for n in "$@"; do
    line=$(grep "^$n	" "$S/containers") || { rc=1; continue; }
    echo "/$line"
  done
  exit $rc ;;
rm)
  [ "$1" = "-f" ] && shift
  for n in "$@"; do
    grep -v "^$n	" "$S/containers" > "$S/c.tmp"; mv "$S/c.tmp" "$S/containers"
  done ;;
*) exit 1 ;;
esac
`
	engine = filepath.Join(state, "engine")
	if err := os.WriteFile(engine, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return engine, state
}

// lsDir is an index directory whose store.id says id, whose daemon.json names daemon ("" for none), and whose busy.lock
// was last touched at used (zero for none).
func lsDir(t *testing.T, root, name, id, daemon string, used time.Time) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StoreIDFile), []byte(id+"\t"+canonicalPath(dir)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if daemon != "" {
		writeLock(t, dir, lock{Container: daemon, URL: "http://127.0.0.1:1", Image: "img", Schema: Schema})
	}
	if !used.IsZero() {
		if err := os.WriteFile(busyLock(dir), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(busyLock(dir), used, used); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func row(name, state string, started time.Time, label, test, dir string) string {
	src := ""
	if dir != "" {
		src = filepath.Join(dir, "store")
	}
	if label == "" {
		label = "<no value>"
	}
	if test == "" {
		test = "<no value>"
	}
	return strings.Join([]string{name, state, started.UTC().Format(time.RFC3339Nano), label, test, src}, "\t")
}

type lsFixture struct {
	engine, state, own string
	dirs               map[string]string
	want               map[string]string // container -> verdict
}

// fixture is one container of each kind on one fake engine.
func fixture(t *testing.T) lsFixture {
	t.Helper()
	root := t.TempDir()
	now := time.Now()
	f := lsFixture{dirs: map[string]string{}, want: map[string]string{}}
	var lines []string
	add := func(name, verdict, line string) {
		lines = append(lines, line)
		f.want[name] = verdict
	}
	// A daemon in use: daemon.json names it, a request ended a minute ago.
	cur := lsDir(t, root, "cur", "idcur", nameFor("idcur"), now.Add(-time.Minute))
	add(nameFor("idcur"), VerdictCurrent, row(nameFor("idcur"), "running", now.Add(-2*time.Hour), "idcur", "", cur))
	// Its store's optimize, running now.
	add(nameFor("idcur")+"-optimize", VerdictOptimize, row(nameFor("idcur")+"-optimize", "running", now, "idcur", "", cur))
	// A test's daemon whose directory is gone.
	add(containerPrefix+"gone00000000", VerdictDirGone, row(containerPrefix+"gone00000000", "running", now.Add(-50*time.Hour), "idgone", "1", filepath.Join(root, "gone")))
	// One that mounts no store at all.
	add(containerPrefix+"nomount00000", VerdictDirGone, row(containerPrefix+"nomount00000", "exited", now, "idx", "", ""))
	// A directory whose store.id was minted anew: the container of the old id is not its daemon.
	differs := lsDir(t, root, "differs", "idnew", nameFor("idnew"), time.Time{})
	add(nameFor("idold"), VerdictStoreIDDiffer, row(nameFor("idold"), "running", now.Add(-40*time.Hour), "idold", "", differs))
	// A directory whose daemon.json names another container than this one (same store id).
	another := lsDir(t, root, "another", "idanother", nameFor("idanother"), now)
	add(containerPrefix+"another00000", VerdictNamesAnother, row(containerPrefix+"another00000", "exited", now.Add(-time.Hour), "idanother", "", another))
	// A start under way: the container a start names for the store, running, daemon.json not written yet.
	starting := lsDir(t, root, "starting", "idstarting", "", time.Time{})
	add(nameFor("idstarting"), VerdictStarting, row(nameFor("idstarting"), "running", now.Add(-10*time.Second), "idstarting", "", starting))
	// The same, long past any start's wait: a start that died.
	died := lsDir(t, root, "died", "iddied", "", time.Time{})
	add(nameFor("iddied"), VerdictNamesAnother, row(nameFor("iddied"), "running", now.Add(-5*time.Hour), "iddied", "", died))
	// A daemon nobody asked for 100 hours.
	idle := lsDir(t, root, "idle", "ididle", nameFor("ididle"), now.Add(-100*time.Hour))
	add(nameFor("ididle"), "idle 100h", row(nameFor("ididle"), "running", now.Add(-200*time.Hour), "ididle", "", idle))
	// A daemon that stopped; daemon.json still names it.
	stopped := lsDir(t, root, "stopped", "idstopped", nameFor("idstopped"), time.Time{})
	add(nameFor("idstopped"), VerdictStopped, row(nameFor("idstopped"), "exited", now.Add(-3*time.Hour), "idstopped", "", stopped))
	// This cockpit's own directory: its daemon idle 100 hours, and an older cockpit's container on it, unlabelled.
	own := lsDir(t, root, "own", "idown", nameFor("idown"), now.Add(-100*time.Hour))
	add(nameFor("idown"), "idle 100h", row(nameFor("idown"), "running", now.Add(-200*time.Hour), "idown", "", own))
	add(containerPrefix+"ownold000000", VerdictNamesAnother, row(containerPrefix+"ownold000000", "exited", now.Add(-300*time.Hour), "", "", own))
	// A directory this user cannot read: never a leftover.
	if os.Getuid() != 0 {
		locked := filepath.Join(root, "locked")
		hidden := lsDir(t, locked, "hidden", "idhidden", nameFor("idhidden"), time.Time{})
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(locked, 0o755) })
		add(nameFor("idhidden"), VerdictUnknown, row(nameFor("idhidden"), "running", now.Add(-500*time.Hour), "idhidden", "", hidden))
	}
	// Not the cockpit's: the engine's name filter matches anywhere in the name.
	lines = append(lines, row("x"+containerPrefix+"000000000000", "exited", now, "", "", filepath.Join(root, "gone")))
	f.engine, f.state = lsEngine(t, lines...)
	f.own = own
	for k, v := range map[string]string{"cur": cur, "idle": idle, "own": own, "another": another, "differs": differs} {
		f.dirs[k] = v
	}
	return f
}

func engineCommands(t *testing.T, state string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(state, "log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func removed(t *testing.T, state string) []string {
	t.Helper()
	var out []string
	for _, c := range engineCommands(t, state) {
		if n, ok := strings.CutPrefix(c, "rm -f "); ok {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// `cockpit index ls`: every container named with the whole prefix, its index directory from its /data mount, and a
// verdict from that directory's store.id, daemon.json and busy.lock. It only reads: the engine is asked ps and
// inspect, nothing else.
func TestIndexLs_TheVerdictOfEachContainer(t *testing.T) {
	f := fixture(t)
	list, err := Containers(context.Background(), f.engine, f.own, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range list {
		got[c.Name] = c.Verdict
	}
	for name, want := range f.want {
		if got[name] != want {
			t.Errorf("%s: verdict %q, want %q", name, got[name], want)
		}
	}
	if len(got) != len(f.want) {
		t.Errorf("listed %d containers, want %d (one not named with the prefix listed?): %v", len(got), len(f.want), got)
	}
	by := map[string]Container{}
	for _, c := range list {
		by[c.Name] = c
	}
	cur := by[nameFor("idcur")]
	if cur.Dir != f.dirs["cur"] || !cur.DirExists || !cur.StoreIDMatches || !cur.DaemonJSONNames || cur.Own || cur.Leftover || cur.Test {
		t.Errorf("the current daemon read wrongly: %+v", cur)
	}
	if fi, _ := os.Stat(busyLock(f.dirs["cur"])); !cur.LastUse.Equal(fi.ModTime()) {
		t.Errorf("last use %s, want busy.lock's time %s", cur.LastUse, fi.ModTime())
	}
	if g := by[containerPrefix+"gone00000000"]; !g.Test || g.DirExists || !g.Leftover {
		t.Errorf("the test daemon whose directory is gone read wrongly: %+v", g)
	}
	if d := by[nameFor("idold")]; d.StoreIDMatches || !d.Leftover {
		t.Errorf("the container of an old store id read wrongly: %+v", d)
	}
	if o := by[nameFor("idown")]; !o.Own || o.IdleHours != 100 {
		t.Errorf("this cockpit's daemon read wrongly: %+v", o)
	}
	for _, c := range engineCommands(t, f.state) {
		if !strings.HasPrefix(c, "ps ") && !strings.HasPrefix(c, "inspect ") {
			t.Errorf("ls asked the engine %q", c)
		}
	}
	b, _ := json.Marshal(cur)
	for _, field := range []string{`"verdict":"current"`, `"dirExists":true`, `"storeIdMatches":true`, `"daemonJsonNamesIt":true`, `"lastUse":`, `"test":false`} {
		if !strings.Contains(string(b), field) {
			t.Errorf("ls --json lacks %s: %s", field, b)
		}
	}
}

// `cockpit index prune` removes the leftovers, by name, and nothing else: not the daemon in use, not a start under
// way or its optimize, not an idle or stopped daemon, not one whose directory it cannot read, not a container whose
// name only contains the prefix, and no index directory. A leftover on this cockpit's own directory goes too.
func TestIndexPrune_RemovesOnlyTheLeftovers(t *testing.T) {
	f := fixture(t)
	var announced []string
	done, err := Prune(context.Background(), f.engine, f.own, 0, false, func(p Pruned) {
		if len(removed(t, f.state)) != len(announced) {
			t.Errorf("%s was acted on before it was announced", p.Name)
		}
		announced = append(announced, p.Name)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{containerPrefix + "another00000", containerPrefix + "gone00000000", containerPrefix + "nomount00000",
		containerPrefix + "ownold000000", nameFor("iddied"), nameFor("idold")}
	slices.Sort(want)
	if got := removed(t, f.state); !slices.Equal(got, want) {
		t.Fatalf("removed %v, want the leftovers %v", got, want)
	}
	slices.Sort(announced)
	if !slices.Equal(announced, want) {
		t.Errorf("announced %v, want %v", announced, want)
	}
	for _, p := range done {
		if !p.Removed || p.Skipped != "" || !strings.HasPrefix(p.Why, "leftover: ") {
			t.Errorf("%s: %+v", p.Name, p)
		}
	}
	for name, dir := range f.dirs {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("the index directory %s went: %v", name, err)
		}
	}
	if _, ok := readLock(f.dirs["another"]); !ok {
		t.Error("a leftover's prune removed the daemon.json of its directory's own daemon")
	}
}

// --idle also removes a running daemon unused that long, with the daemon.json that names it (as `index stop` does),
// but never this cockpit's own.
func TestIndexPrune_IdleRemovesUnusedDaemonsButNeverTheOwn(t *testing.T) {
	f := fixture(t)
	if _, err := Prune(context.Background(), f.engine, f.own, 72*time.Hour, false, nil); err != nil {
		t.Fatal(err)
	}
	got := removed(t, f.state)
	if !slices.Contains(got, nameFor("ididle")) {
		t.Errorf("the daemon idle 100h was not removed under --idle 72h: %v", got)
	}
	if slices.Contains(got, nameFor("idown")) {
		t.Errorf("this cockpit's own idle daemon was removed: %v", got)
	}
	if slices.Contains(got, nameFor("idcur")) || slices.Contains(got, nameFor("idstopped")) {
		t.Errorf("a daemon in use or a stopped one was removed: %v", got)
	}
	if _, ok := readLock(f.dirs["idle"]); ok {
		t.Error("the idle daemon's daemon.json stayed after it was removed")
	}
	if _, ok := readLock(f.dirs["own"]); !ok {
		t.Error("this cockpit's daemon.json went")
	}
}

// --dry-run lists what prune would remove and removes nothing.
func TestIndexPrune_ADryRunActsOnNothing(t *testing.T) {
	f := fixture(t)
	before, _ := os.ReadFile(filepath.Join(f.state, "containers"))
	done, err := Prune(context.Background(), f.engine, f.own, 72*time.Hour, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 7 {
		t.Errorf("a dry run listed %d containers, want the six leftovers and the idle one", len(done))
	}
	for _, p := range done {
		if p.Removed {
			t.Errorf("a dry run says it removed %s", p.Name)
		}
	}
	if got := removed(t, f.state); len(got) != 0 {
		t.Fatalf("a dry run removed %v", got)
	}
	if after, _ := os.ReadFile(filepath.Join(f.state, "containers")); string(after) != string(before) {
		t.Fatal("a dry run changed the engine's containers")
	}
	if _, ok := readLock(f.dirs["idle"]); !ok {
		t.Error("a dry run removed a daemon.json")
	}
}

// A leftover whose directory is there is removed only while that directory's daemon lock is free: a start or flush
// holding it may be about to make it the daemon.
func TestIndexPrune_LeavesAContainerWhoseDaemonLockIsHeld(t *testing.T) {
	f := fixture(t)
	unlock, err := flock.Lock(filepath.Join(f.dirs["another"], "daemon.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	done, err := Prune(context.Background(), f.engine, f.own, 0, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(removed(t, f.state), containerPrefix+"another00000") {
		t.Fatal("a container was removed while its directory's daemon lock was held")
	}
	for _, p := range done {
		if p.Name == containerPrefix+"another00000" && (p.Removed || p.Skipped == "") {
			t.Errorf("its result does not say it was left: %+v", p)
		}
	}
}
