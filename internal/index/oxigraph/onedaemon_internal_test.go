package oxigraph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeEngine is a container engine that keeps its containers in a file, one per line (name, state, store label,
// /data source, tab-separated), logs every command, and cannot remove the containers named in "stuck". It
// answers ps, inspect, rm, update, stats (the CPU share the file "cpu" gives a container: name and percent,
// tab-separated; none, and stats fails) and stop (the container is then "exited"). With a file "serve" (an address) it
// also answers run, creating a running container on the store it mounts, published at that address, and port, for a
// container it created that way (or one the file "ports" names: name and address, tab-separated); without, run and
// port are logged and fail.
func fakeEngine(t *testing.T, containers ...string) (engine, state string) {
	t.Helper()
	state = t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "containers"), []byte(strings.Join(containers, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
S="` + state + `"
echo "$*" >> "$S/log"
cmd="$1"; shift
case "$cmd" in
ps) cut -f1 "$S/containers" | grep . ; exit 0 ;;
inspect)
  fmt="$2"; shift 2; rc=0
  for n in "$@"; do
    line=$(grep "^$n	" "$S/containers") || { rc=1; continue; }
    case "$fmt" in
    *State.Status*) echo "/$line" ;;
    *) echo "id-$n" ;;
    esac
  done
  exit $rc ;;
rm)
  [ "$1" = "-f" ] && shift
  for n in "$@"; do
    if grep -qx "$n" "$S/stuck" 2>/dev/null; then echo "cannot remove $n" >&2; exit 1; fi
    grep -v "^$n	" "$S/containers" > "$S/c.tmp"; mv "$S/c.tmp" "$S/containers"
  done ;;
update) ;;
stats)
  for n in "$@"; do :; done
  line=$(grep "^$n	" "$S/cpu" 2>/dev/null | tail -n 1)
  [ -n "$line" ] || exit 1
  echo "${line#*	}" ;;
stop)
  [ "$1" = "-t" ] && shift 2
  for n in "$@"; do
    awk -F'\t' -v OFS='\t' -v n="$n" '$1 == n { $2 = "exited" } { print }' "$S/containers" > "$S/c.tmp"; mv "$S/c.tmp" "$S/containers"
  done ;;
run)
  [ -f "$S/serve" ] || exit 1
  name=; label=; vol=
  while [ $# -gt 0 ]; do
    case "$1" in
    --name) name=$2; shift ;;
    --label) case "$2" in kton.index.store=*) label=${2#kton.index.store=} ;; esac; shift ;;
    --volume) vol=${2%:/data}; shift ;;
    esac
    shift
  done
  printf '%s\trunning\t%s\t%s\n' "$name" "$label" "$vol" >> "$S/containers"
  printf '%s\t%s\n' "$name" "$(cat "$S/serve")" >> "$S/ports" ;;
port)
  line=$(grep "^$1	" "$S/ports" 2>/dev/null | tail -n 1)
  [ -n "$line" ] || exit 1
  grep -q "^$1	running	" "$S/containers" || exit 1
  echo "${line#*	}" ;;
*) exit 1 ;;
esac
`
	engine = filepath.Join(state, "engine")
	if err := os.WriteFile(engine, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return engine, state
}

func fakeContainers(t *testing.T, state string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "containers"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Split(l, "\t"); f[0] != "" {
			names = append(names, f[0])
		}
	}
	slices.Sort(names)
	return names
}

// oldName is the name a cockpit before this fix gave the daemon of dir: of the spelling it was given.
func oldName(dir string) string {
	h := sha256.Sum256([]byte(dir))
	return containerPrefix + hex.EncodeToString(h[:6])
}

// twoSpellings is an index directory and a second spelling of it (a symbolic link), as two cockpits given different
// HOME, XDG_CACHE_HOME or COCKPIT_INDEX_DIR spell one directory.
func twoSpellings(t *testing.T) (dir, alias string) {
	t.Helper()
	dir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	alias = filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	return dir, alias
}

// The daemon daemon.json names was started by a cockpit that spelled the index directory another way, so its
// name is not the one this cockpit computes (cockpit-runtime a3acfc71: the daemon daemon.json names kept the
// store while a flush started a second container beside it). Every container on the store is found
// by its mount or its label and removed, the one daemon.json names among them; another store's is not touched.
func TestClearStore_RemovesTheDaemonOfAnotherSpellingAndNoOtherStoresContainer(t *testing.T) {
	dir, alias := twoSpellings(t)
	other := t.TempDir()
	engine, state := fakeEngine(t,
		oldName(alias)+"\trunning\t\t"+filepath.Join(alias, "store"),
		containerPrefix+"labelled\texited\t"+storeID(dir)+"\t/somewhere/else",
		containerPrefix+"other\trunning\t\t"+filepath.Join(other, "store"),
		"unrelated\trunning\t\t"+filepath.Join(dir, "store"))
	writeLock(t, dir, lock{Container: oldName(alias), URL: "http://127.0.0.1:1", Image: "img", Schema: Schema})
	if err := clearStore(context.Background(), engine, dir); err != nil {
		t.Fatal(err)
	}
	if got, want := fakeContainers(t, state), []string{containerPrefix + "other", "unrelated"}; !slices.Equal(got, want) {
		t.Fatalf("containers left: %v, want %v", got, want)
	}
}

// A daemon on the store that cannot be removed is not optimized under or started beside: run refuses with
// errNotStopped, starts no container, and leaves daemon.json naming the daemon, which goes on serving.
func TestRun_RefusesWhenADaemonOnTheStoreCannotBeRemoved(t *testing.T) {
	dir, alias := twoSpellings(t)
	stuck := oldName(alias)
	engine, state := fakeEngine(t, stuck+"\trunning\t\t"+filepath.Join(alias, "store"))
	if err := os.WriteFile(filepath.Join(state, "stuck"), []byte(stuck+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeLock(t, dir, lock{Container: stuck, URL: "http://127.0.0.1:1", Image: "img", Schema: Schema})
	before := optimizeRuns.Load()
	_, err := run(context.Background(), engine, dir, "img", "1g", "", "", -1)
	if !errors.Is(err, errNotStopped) {
		t.Fatalf("run beside a daemon it cannot remove: %v, want errNotStopped", err)
	}
	if n := optimizeRuns.Load() - before; n != 0 {
		t.Fatalf("optimized %d times beside a running daemon", n)
	}
	log, _ := os.ReadFile(filepath.Join(state, "log"))
	for _, l := range strings.Split(string(log), "\n") {
		if strings.HasPrefix(l, "run ") {
			t.Fatalf("a container was started beside the daemon: %s", l)
		}
	}
	if l, ok := readLock(dir); !ok || l.Container != stuck {
		t.Fatalf("daemon.json after the refusal: %+v, want it to name %s", l, stuck)
	}
}

// The containers an older cockpit left on the store beside its daemon (a failed flush's, looping on the store's
// lock and caught "running" between two restarts, or one that exited) go when a cockpit finds that daemon
// (migrateRestart); the daemon itself and another store's stay. Once: the lock then says restart no.
func TestMigrateRestart_RemovesTheLeftoversOfAnOldDaemonOnce(t *testing.T) {
	dir, alias := twoSpellings(t)
	daemon := oldName(dir)
	engine, state := fakeEngine(t,
		daemon+"\trunning\t\t"+filepath.Join(dir, "store"),
		oldName(alias)+"\trestarting\t\t"+filepath.Join(alias, "store"),
		containerPrefix+"exited\texited\t\t"+filepath.Join(dir, "store"),
		containerPrefix+"between\trunning\t\t"+filepath.Join(dir, "store"),
		containerPrefix+"elsewhere\texited\t\t"+filepath.Join(t.TempDir(), "store"))
	l := lock{Container: daemon, URL: "http://127.0.0.1:1", Image: "img", Schema: Schema}
	writeLock(t, dir, l)
	before := leftoversRemoved.Load()
	migrateRestart(context.Background(), engine, dir, &l)
	want := []string{containerPrefix + "elsewhere", daemon}
	slices.Sort(want)
	if got := fakeContainers(t, state); !slices.Equal(got, want) {
		t.Fatalf("containers left: %v, want %v", got, want)
	}
	if n := leftoversRemoved.Load() - before; n != 3 {
		t.Fatalf("removed %d leftovers, want 3", n)
	}
	if l2, _ := readLock(dir); l2.Restart != "no" {
		t.Fatalf("the lock after the migration: %+v, want restart no", l2)
	}
	log, _ := os.ReadFile(filepath.Join(state, "log"))
	if !strings.Contains(string(log), "update --restart no "+daemon) {
		t.Fatalf("the daemon was not changed to restart no: %s", log)
	}
	// A lock that records another policy than no (an older or hand-written one) is migrated too.
	l3 := lock{Container: daemon, URL: "http://127.0.0.1:1", Image: "img", Schema: Schema, Restart: "unless-stopped"}
	runs := restartMigrations.Load()
	migrateRestart(context.Background(), engine, dir, &l3)
	if restartMigrations.Load()-runs != 1 || l3.Restart != "no" {
		t.Fatalf("a lock saying unless-stopped was not migrated: %+v", l3)
	}
}

// Every container the cockpit creates for an index runs with --restart no and the store's label: the one place
// that builds a `run` is containerArgs, and no other function of the package names "run" or "--restart" but the
// update of migrateRestart (cockpit-runtime a3acfc71: a container left with unless-stopped looped on the store).
func TestContainerArgs_EveryContainerRunsWithRestartNo(t *testing.T) {
	dir := t.TempDir()
	for _, detach := range []bool{true, false} {
		a := containerArgs(detach, "n", dir, "1g", "img")
		i := slices.Index(a, "--restart")
		if a[0] != "run" || i < 0 || a[i+1] != "no" || !slices.Contains(a, StoreLabel+"="+storeID(dir)) {
			t.Fatalf("containerArgs(%v): %v", detach, a)
		}
	}
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				v, _ := strconv.Unquote(lit.Value)
				switch {
				case v == "run" && fn.Name.Name != "containerArgs",
					v == "--restart" && fn.Name.Name != "containerArgs" && fn.Name.Name != "migrateRestart",
					strings.Contains(v, "unless-stopped"):
					t.Errorf("%s: %s names %q outside containerArgs", fset.Position(lit.Pos()), fn.Name.Name, v)
				}
				return true
			})
		}
	}
}

// Two spellings of one directory name one container, and one spelling that names two stores (as two windows each
// see their own directory under it) names two (cockpit-runtime 5187594d: the 07.12. build gave two people's
// stores one name).
func TestContainerName_IsOneStoresOwn(t *testing.T) {
	dir, alias := twoSpellings(t)
	if containerName(dir) != containerName(alias) {
		t.Fatalf("%s and %s name %s and %s", dir, alias, containerName(dir), containerName(alias))
	}
	other := t.TempDir()
	first := containerName(alias)
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, alias); err != nil {
		t.Fatal(err)
	}
	second := containerName(alias)
	if second == first || storeID(other) == storeID(dir) {
		t.Fatalf("one spelling over two stores names one container: %s", first)
	}
	// One path, two stores (as a path two windows each mount their own directory at, no link to resolve): the
	// store at the path now is another one, and so is its name.
	if err := os.RemoveAll(other); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if again := containerName(other); again == second || again == first {
		t.Fatalf("one path over two stores names one container: %s", again)
	}
}

// Every container a start creates (the optimize one-off and the daemon) is named and labelled after its own
// store: two stores share no name, and each label is its store's id.
func TestRun_EveryContainerItCreatesIsNamedAndLabelledForItsStore(t *testing.T) {
	names := map[string]string{}
	for _, store := range []string{"a", "b"} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
			t.Fatal(err)
		}
		// A log above the threshold, so the start optimizes first.
		if err := os.WriteFile(filepath.Join(dir, "store", "000001.log"), make([]byte, 4096), 0o644); err != nil {
			t.Fatal(err)
		}
		engine, state := fakeEngine(t)
		_, _ = run(context.Background(), engine, dir, "img", "1g", "", "", 1024)
		log, _ := os.ReadFile(filepath.Join(state, "log"))
		created := 0
		for _, l := range strings.Split(string(log), "\n") {
			f := strings.Fields(l)
			if len(f) == 0 || f[0] != "run" {
				continue
			}
			created++
			name := f[slices.Index(f, "--name")+1]
			if !slices.Contains(f, StoreLabel+"="+storeID(dir)) {
				t.Errorf("store %s: %s is not labelled with its store's id: %s", store, name, l)
			}
			if was, ok := names[name]; ok {
				t.Errorf("stores %s and %s share the name %s", was, store, name)
			}
			names[name] = store
		}
		if created != 2 {
			t.Fatalf("store %s: want the optimize and the daemon created, got %d runs:\n%s", store, created, log)
		}
	}
}

// A container of another store is never removed, changed or used, even under the name daemon.json records or the
// one this cockpit computes (cockpit-runtime 5187594d: the 07.12. build removed the container kept on one person's
// store and started one of that name on another's). A start refused because the name is taken leaves it too.
func TestClearStore_NeverTouchesAnotherStoresContainerOfTheSameName(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	name := containerName(dir)
	for _, c := range []string{
		name + "\trunning\t" + storeID(other) + "\t" + filepath.Join(dir, "store"), // labelled for the other store
		containerPrefix + "old\trestarting\t\t" + filepath.Join(other, "store"),    // unlabelled, on the other store
	} {
		engine, state := fakeEngine(t, c)
		writeLock(t, dir, lock{Container: strings.Split(c, "\t")[0], URL: "http://127.0.0.1:1", Image: "img", Schema: Schema})
		if err := clearStore(context.Background(), engine, dir); err != nil {
			t.Fatal(err)
		}
		_, _ = run(context.Background(), engine, dir, "img", "1g", "", "", 1<<40)
		l, _ := readLock(dir)
		migrateRestart(context.Background(), engine, dir, &l)
		awaitRunning(context.Background(), engine, dir, &l)
		stopGracefully(engine, dir, l.Container)
		if got := fakeContainers(t, state); len(got) != 1 {
			t.Fatalf("another store's container was removed: %v", got)
		}
		log, _ := os.ReadFile(filepath.Join(state, "log"))
		for _, cmd := range strings.Split(string(log), "\n") {
			if strings.HasPrefix(cmd, "rm ") || strings.HasPrefix(cmd, "update ") || strings.HasPrefix(cmd, "port ") ||
				strings.HasPrefix(cmd, "stop ") {
				t.Fatalf("another store's container was acted on: %s", cmd)
			}
		}
	}
}

func writeLock(t *testing.T, dir string, l lock) {
	t.Helper()
	b, _ := json.Marshal(l)
	if err := os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A copied index directory (cp -a, a backup put back beside it, a cache copied for another HOME) carries its
// original's store.id; while the original is still there with it, the copy gets its own id, so clearing the copy
// never removes the original's daemon (kton-review on #483, F1). A directory that moved keeps its id.
func TestStoreID_ACopyBesideItsOriginalGetsItsOwnAndAMovedOneKeepsIts(t *testing.T) {
	a := t.TempDir()
	if err := os.MkdirAll(filepath.Join(a, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	id := storeID(a)
	b := t.TempDir()
	if err := os.MkdirAll(filepath.Join(b, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(a, StoreIDFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, StoreIDFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	engine, state := fakeEngine(t, containerName(a)+"\trunning\t"+id+"\t"+filepath.Join(a, "store"))
	if err := clearStore(context.Background(), engine, b); err != nil {
		t.Fatal(err)
	}
	if got := fakeContainers(t, state); len(got) != 1 {
		t.Fatalf("clearing the copy touched the original's daemon: %v", got)
	}
	if storeID(b) == id || containerName(b) == containerName(a) {
		t.Fatalf("the copy kept its original's id %s", id)
	}
	if storeID(a) != id {
		t.Fatal("the original's id changed")
	}

	// Moved: the original is gone, so the directory at its new place keeps the id it carries.
	c := t.TempDir()
	if err := os.WriteFile(filepath.Join(c, StoreIDFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(a, StoreIDFile)); err != nil {
		t.Fatal(err)
	}
	if storeID(c) != id {
		t.Fatalf("a moved directory got a new id instead of %s", id)
	}
}

// The same for an index directory whose path holds a space (a home like "/Users/John Smith"): store.id's path is
// read whole, so a copy of it still gets its own id (kton-review on #483).
func TestStoreID_ACopyOfADirectoryWhosePathHasASpaceGetsItsOwn(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "John Smith", "index")
	b := filepath.Join(root, "copy", "index")
	for _, d := range []string{a, b} {
		if err := os.MkdirAll(filepath.Join(d, "store"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	id := storeID(a)
	raw, err := os.ReadFile(filepath.Join(a, StoreIDFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, StoreIDFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if storeID(b) == id {
		t.Fatal("a copy under a path with a space keeps its original's id")
	}
	if storeID(a) != id {
		t.Fatal("the original's id changed")
	}
}
