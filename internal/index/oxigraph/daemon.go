// Package oxigraph is the index kind "oxigraph" (ADR-012): one long-running Oxigraph per machine,
// started by the first cockpit that needs it, holding the RDF projection SPARQL queries run on.
//
// The daemon is derived state. Its store lives under the user cache directory, everything in it is
// rebuilt from the registries through the kernel's projections, and deleting it changes no answer:
// the next query projects again.
//
// This file is the daemon's life cycle, which needs no kernel; store.go is what goes into it.
package oxigraph

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/kton-protocol/kton-cockpit/internal/flock"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

// Schema is the layout of what the cockpit writes into the store (graph names, what urn:kton:index
// says). A daemon started under another schema is not used, and a store written under another is
// emptied before use: its graphs would be read wrongly. 2: records stored once (ADR-012 phase 3). 3: scope
// graphs shared by identity, the attestation digests per registry, scope and key (ADR-025 D2).
const Schema = 3

// Daemon is a reachable Oxigraph.
type Daemon struct {
	URL string // the SPARQL server root, e.g. http://127.0.0.1:40123
	// Dir is the index directory (lock, store), empty for one given by index.url.
	Dir string
	// walBefore is the store's write-ahead log when this handle was opened (Ensure, once per ask): what the asks
	// before this one left. A build flushes only that (flushBeforeBuild), never what its own ask wrote.
	walBefore int64
}

// lock is what a started daemon leaves in the index directory, so the next cockpit finds it and
// can tell whether it is one it may use.
type lock struct {
	Container string `json:"container"`
	URL       string `json:"url"`
	Image     string `json:"image"`
	Schema    int    `json:"schema"`
	// Memory is the limit it was started with; empty in a lock written before it was recorded.
	Memory string `json:"memory,omitempty"`
	// MemoryFrom says where that limit came from: the index directory's memory file, the starting
	// repository's index.memory, or the default.
	MemoryFrom string `json:"memoryFrom,omitempty"`
	// Engine is the container engine that started it, so a restart that flushes its store (flush.go) uses
	// the same; empty in a lock written before it was recorded (then the default engine).
	Engine string `json:"engine,omitempty"`
	// Restart is the engine's restart policy the container runs under: "no" since the cockpit starts it itself
	// (cockpit-runtime 058fffc9). Empty in a lock written before, whose container may run unless-stopped:
	// Ensure changes it to "no" in place (migrateRestart).
	Restart string `json:"restart,omitempty"`
	// PID and Binary are the process and the binary of a daemon run as a process (Engine "process", process.go);
	// empty for a container.
	PID    int    `json:"pid,omitempty"`
	Binary string `json:"binary,omitempty"`
	// A lock written by v0.5.17 also has "token" and "guarded"; they are ignored. Its daemon runs store
	// schema 2 and is refused like any other of another schema (ErrMismatch).
}

// startWait is how long a started daemon has to answer; a variable so a test can lower it.
var startWait = 3 * time.Minute

// walThreshold is how much write-ahead log a store may hold when the daemon starts on it. The daemon is
// stopped with `rm -f` and oxigraph ignores SIGTERM, so the log of a large build is never flushed, and
// the next start replays all of it before the daemon answers (20k claims: 1.16 GB of log, 58-68 s). One
// `optimize` on the stopped store flushes it first (37 s, once; the start after it takes 0.9 s).
// A variable so a test can lower it.
var walThreshold int64 = 256 << 20

// optimizeRuns counts the optimizes started, for a test.
var optimizeRuns atomic.Int64

// optimizeWait is the longest an optimize of a stopped store may take before the start goes on without it.
var optimizeWait = 10 * time.Minute

// optimizeCommand is what the one-off container runs on the stopped store; a test swaps in one that
// outlives optimizeWait, to see the container removed after a timeout.
var optimizeCommand = []string{"optimize", "--location", "/data"}

// MaxQueryTimeout is the longest a free query may run (an ask's timeoutSeconds at most, SPEC §9.9). The daemon is
// started with it as its own query timeout (--timeout-s, oxigraph 0.5.11): a query whose request the cockpit cut off
// at its own timeout otherwise ran on to its end in the engine (measured: 92 % CPU for 170 s after the client was
// gone, three of them 283 %), so a poller's dropped queries piled up there. A running daemon keeps the arguments it
// was started with; the next start (a flush's restart, a stop and start) takes the flag.
const MaxQueryTimeout = 120 * time.Second

// serveCommand is what the daemon's container runs; a test swaps in one that never answers, to see the container
// of a start that failed removed.
var serveCommand = []string{"serve", "--location", "/data", "--bind", "0.0.0.0:7878",
	"--timeout-s", strconv.Itoa(int(MaxQueryTimeout / time.Second))}

// MemoryFile is the floor every start of the daemon in an index directory takes: one line, a limit in
// the engine's notation (4g, 512m). A repository's index.memory above it still raises it.
const MemoryFile = "memory"

// Wanted is the memory a start of the daemon in dir asks for under cfg, where it comes from, and what
// is wrong with the directory's memory file, if anything (then the file is not used).
func Wanted(cfg *config.Config, dir string) (limit, from, problem string) {
	limit, from = cfg.Raw.Index.MemoryOrDefault(), "default"
	if cfg.Raw.Index.Memory != "" {
		from = "repository"
	}
	b, err := os.ReadFile(filepath.Join(dir, MemoryFile))
	if errors.Is(err, os.ErrNotExist) {
		return limit, from, ""
	}
	path := filepath.Join(dir, MemoryFile)
	if err != nil {
		return limit, from, fmt.Sprintf("%s cannot be read (%v): not used", path, err)
	}
	floor := strings.TrimSpace(string(b))
	if _, ok := config.MemoryBytes(floor); !ok {
		return limit, from, fmt.Sprintf("%s says %q, which is no limit (like 4g or 512m): not used", path, floor)
	}
	if !config.MemoryAbove(limit, floor) {
		return floor, path, ""
	}
	return limit, from, ""
}

// SharedMemory is what the daemon of the machine's index directory runs with and where that came from,
// and what is wrong with the directory's memory file; running is "" when no daemon was started there.
func SharedMemory(cfg *config.Config) (running, from, problem string) {
	dir, err := Dir()
	if err != nil {
		return "", "", err.Error()
	}
	_, _, problem = Wanted(cfg, dir)
	if l, ok := readLock(dir); ok {
		running, from = l.MemoryOrDefault(), l.MemoryFrom
	}
	return running, from, problem
}

// ErrMismatch says a running daemon was started from another image or schema. It is not used, and
// a caller answers without it.
var ErrMismatch = errors.New("the running index daemon was started from another image or store schema")

// Dir is the machine's index directory: <UserCacheDir>/kton-cockpit/index. COCKPIT_INDEX_DIR moves
// it, for tests that must not meet the machine's own daemon.
func Dir() (string, error) {
	if d := os.Getenv("COCKPIT_INDEX_DIR"); d != "" {
		return d, os.MkdirAll(d, 0o755)
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(root, "kton-cockpit", "index")
	return d, os.MkdirAll(d, 0o755)
}

// SharedIndex says whether cfg's index is the machine's shared daemon: the index directory is the
// machine's (however it is named: COCKPIT_INDEX_DIR may name the same directory), or index.url is the
// address that directory's daemon runs at (kton-review S1 on #215). A directory shared on purpose under
// another name is not the machine's, and not bound by its limit.
func SharedIndex(cfg *config.Config) bool {
	def, err := machineDir()
	if err != nil {
		return false
	}
	if u := cfg.Raw.Index.URL; u != "" {
		l, ok := readLock(def)
		return ok && strings.TrimSuffix(l.URL, "/") == strings.TrimSuffix(u, "/")
	}
	dir, err := Dir()
	return err == nil && sameDir(dir, def)
}

// machineDir is the machine's index directory, whatever COCKPIT_INDEX_DIR says.
func machineDir() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "kton-cockpit", "index"), nil
}

func sameDir(a, b string) bool { return canonicalPath(a) == canonicalPath(b) }

// canonicalPath is p absolute, its symbolic links resolved and cleaned: one spelling of a directory, however
// COCKPIT_INDEX_DIR, HOME or XDG_CACHE_HOME name it.
func canonicalPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return filepath.Clean(p)
}

// containerPrefix begins the name of every container the cockpit starts for an index (the daemon, and its
// store's optimize).
const containerPrefix = "kton-cockpit-index-"

// StoreIDFile is the file in an index directory that names its store: a random id, written once, the first time a
// container is named or created for it.
const StoreIDFile = "store.id"

// storeID is the id of dir's store (StoreIDFile), written when there is none yet. Not of its path: a cockpit named
// its containers after the index directory as it was spelled to it, so two spellings of one directory named two
// containers (a flush removed its own and left the daemon of the other holding the store), and one spelling seen
// by two windows as two directories named one container, which a flush in one window removed and started on its
// own store (cockpit-runtime a3acfc71 and 5187594d: one build's computed name on one person's store, then on
// another's). Where the directory cannot be written, the id is its canonical path.
func storeID(dir string) string {
	p := filepath.Join(dir, StoreIDFile)
	here := canonicalPath(dir)
	// store.id is "<id>\t<the canonical path it was minted at>"; an id alone is one written before it said where.
	readAt := func(file string) (id, at string) {
		b, _ := os.ReadFile(file)
		// Split at the tab only: the path may hold spaces (a home like "/Users/John Smith").
		id, at, _ = strings.Cut(strings.TrimRight(string(b), "\r\n"), "\t")
		return strings.TrimSpace(id), at
	}
	id, at := readAt(p)
	if id != "" {
		// A copy (cp -a, a backup put back beside it, a cache copied for another HOME) carries the id of the
		// directory it was copied from; while that one is still there with the same id, the copy gets its own,
		// so clearing the copy never removes the original's daemon. A directory that moved, or one seen under
		// another spelling, keeps its id.
		if other, _ := readAt(filepath.Join(at, StoreIDFile)); at == "" || at == here || other != id {
			return id
		}
	}
	var r [16]byte
	if _, err := rand.Read(r[:]); err == nil {
		// Whole or not at all: written aside and linked in, so two starting at once agree on the one linked
		// first. A copy's inherited id is replaced (renamed over) instead.
		if tmp, err := os.CreateTemp(dir, ".store.id-*"); err == nil {
			_, werr := tmp.WriteString(hex.EncodeToString(r[:]) + "\t" + here + "\n")
			tmp.Close()
			if werr == nil {
				if id != "" {
					_ = os.Rename(tmp.Name(), p)
				} else {
					_ = os.Link(tmp.Name(), p)
				}
			}
			os.Remove(tmp.Name())
		}
	}
	if id, _ := readAt(p); id != "" {
		return id
	}
	return "path:" + here
}

// containerName is per store (storeID), so a test's daemon never replaces the machine's, two spellings of one
// index directory name one container, and two stores never share a name. Which container to stop is never this
// name alone: it is every container on the store (containersOn), the one daemon.json names among them.
func containerName(dir string) string {
	h := sha256.Sum256([]byte(storeID(dir)))
	return containerPrefix + hex.EncodeToString(h[:6])
}

// StoreLabel is the label every container the cockpit starts for an index carries: its store's id (storeID), so
// it is found by its store whatever its name, and never taken for another store's (containersOn).
const StoreLabel = "kton.index.store"

// containerArgs is the one place a container of the index is created: `run`, detached (the daemon) or removed
// when it ends (a one-off on the stopped store), under name, with --restart no (the engine never brings one
// back: cockpit-runtime 058fffc9 and a3acfc71), the store label, no capabilities, the user who owns
// the cache, the memory ceiling and dir's store mounted at /data. extra comes before the image.
func containerArgs(detach bool, name, dir, memory string, extra ...string) []string {
	mode := "--rm"
	if detach {
		mode = "-d"
	}
	store := filepath.Join(dir, "store")
	args := []string{"run", mode, "--name", name, "--restart", "no", "--label", StoreLabel + "=" + storeID(dir)}
	if os.Getenv(TestDaemonEnv) != "" { // a test's container: findable by its label
		args = append(args, "--label", TestLabel)
	}
	args = append(args, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--memory", memory,
		"--volume", store+":/data")
	return append(args, extra...)
}

// onStore is a container of the cockpit's on a store, and its state as the engine says it (running,
// restarting, exited, created, ...).
type onStore struct{ Name, State string }

// containersOn lists every container of the cockpit on dir's store: named like one (containerPrefix), and
// carrying the store's label (its id), or, carrying none (an older cockpit's, named after the spelling of the
// directory it was given), mounting the store at /data. One labelled with another store's id is never on this
// one, whatever its mount's path says.
func containersOn(ctx context.Context, engine, dir string) ([]onStore, error) {
	out, err := exec.CommandContext(ctx, engine, "ps", "-a", "--filter", "name="+containerPrefix, "--format", "{{.Names}}").Output()
	if err != nil {
		return nil, fmt.Errorf("listing the index containers: %w", err)
	}
	var names []string
	for _, n := range strings.Fields(string(out)) {
		if strings.HasPrefix(n, containerPrefix) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	// One gone between the list and this is left out; the others are read all the same.
	out, _ = exec.CommandContext(ctx, engine, append([]string{"inspect", "--format",
		"{{.Name}}\t{{.State.Status}}\t{{index .Config.Labels \"" + StoreLabel + "\"}}\t{{range .Mounts}}{{if eq .Destination \"/data\"}}{{.Source}}{{end}}{{end}}"},
		names...)...).Output()
	store, id := canonicalPath(filepath.Join(dir, "store")), storeID(dir)
	var on []onStore
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		label := f[2]
		if label == "<no value>" {
			label = ""
		}
		if label == id || (label == "" && f[3] != "" && canonicalPath(f[3]) == store) {
			on = append(on, onStore{Name: strings.TrimPrefix(f[0], "/"), State: f[1]})
		}
	}
	return on, nil
}

// errNotStopped says a container on the store could not be removed, so nothing that needs the store closed (an
// optimize, a new daemon) is started on it.
var errNotStopped = errors.New("a container on the index store could not be removed")

// clearStore removes every container on dir's store (containersOn: the one daemon.json names, an older cockpit's,
// another spelling's, a leftover in a restart loop) and confirms none is left. When one is, it says which
// (errNotStopped); a daemon it could not remove goes on serving. A container is removed only when it is on this
// store, never by a name alone: the name daemon.json records, or the one this cockpit computes, may be another
// store's container (cockpit-runtime 5187594d). Once none is left, the query slots' deadlines are emptied. It runs
// under the daemon lock.
func clearStore(ctx context.Context, engine, dir string) error {
	on, err := containersOn(ctx, engine, dir)
	if err != nil {
		return fmt.Errorf("%w: %v", errNotStopped, err)
	}
	for _, c := range on {
		_ = exec.CommandContext(ctx, engine, "rm", "-f", c.Name).Run()
	}
	if on, err = containersOn(ctx, engine, dir); err != nil {
		return fmt.Errorf("%w: %v", errNotStopped, err)
	}
	var left []string
	for _, c := range on {
		left = append(left, c.Name)
	}
	if len(left) > 0 {
		return fmt.Errorf("%w: %s still there", errNotStopped, strings.Join(left, ", "))
	}
	// No daemon on the store: no query is at its engine, so no slot waits for one (queryslots.go).
	clearSlotDeadlines(dir)
	return nil
}

// leftoversRemoved counts the containers removeLeftovers removed, for a test.
var leftoversRemoved atomic.Int64

// removeLeftovers removes the containers on dir's store that are not the daemon daemon.json names (keep): one a
// failed start or flush left (an older cockpit's, created --restart unless-stopped, loops on the store's lock
// while the daemon holds it: cockpit-runtime a3acfc71), or one that exited. It is called where keep answered, and
// while keep runs on the store it holds the store's lock, so no other container on it can serve: each goes,
// whatever its state (a looping one is "running" for a moment between its restarts). When keep is not seen
// running on the store, only the containers that do not run go. Only containers on this exact store, never
// another's. It runs under the daemon lock.
// It reports whether keep is on the store at all.
func removeLeftovers(ctx context.Context, engine, dir, keep string) (keepOn bool) {
	on, err := containersOn(ctx, engine, dir)
	if err != nil {
		return false
	}
	keepRuns := slices.Contains(on, onStore{Name: keep, State: "running"})
	keepOn = slices.ContainsFunc(on, func(c onStore) bool { return c.Name == keep })
	for _, c := range on {
		if c.Name == keep || (c.State == "running" && !keepRuns) {
			continue
		}
		if exec.CommandContext(ctx, engine, "rm", "-f", c.Name).Run() == nil {
			leftoversRemoved.Add(1)
			fmt.Fprintf(os.Stderr, "cockpit: removed %s, left on the index store (%s)\n", c.Name, c.State)
		}
	}
	return keepOn
}

// removeOnStore removes the container called name when it is on dir's store, and only then; ctx may be done
// (an optimize cut off by its timeout), so the removal has its own.
func removeOnStore(engine, dir, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	on, _ := containersOn(ctx, engine, dir)
	if slices.ContainsFunc(on, func(c onStore) bool { return c.Name == name }) {
		_ = exec.CommandContext(ctx, engine, "rm", "-f", name).Run()
	}
}

// Ensure returns the daemon for cfg: the one index.url names, or the machine's, started if it is
// not running.
func Ensure(ctx context.Context, cfg *config.Config) (*Daemon, error) {
	if u := cfg.Raw.Index.URL; u != "" {
		d := &Daemon{URL: strings.TrimSuffix(u, "/")}
		// The bookkeeping a started daemon keeps beside its store (which view is built under which key,
		// the locks that let two cockpits take turns) is kept for this URL too, in a directory of its
		// own. Without it every query rebuilt the view: 25-37 s per ask where the engine answers in
		// 2 ms (qm-dev-provenance, 20.11.). A kept view is trusted only once the store confirms it
		// (viewIs), so a store that changed under another writer is rebuilt as before.
		if dir, err := Dir(); err == nil {
			h := sha256.Sum256([]byte(d.URL))
			d.Dir = filepath.Join(dir, "url-"+hex.EncodeToString(h[:8]))
		}
		if err := d.ping(ctx); err != nil {
			return nil, fmt.Errorf("index.url %s: %w", u, err)
		}
		// Not ours to empty: a store there under another schema is refused, not wiped.
		return d, d.schema(ctx, false)
	}
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	// What this start asks the daemon is made under the lock, and never waits for it again (flush.go).
	ctx, unlock, _, err := lockDaemon(ctx, dir, false)
	if err != nil {
		return nil, err
	}
	defer unlock()

	image := wantedImage(cfg)
	if l, ok := readLock(dir); ok {
		d := &Daemon{URL: l.URL, Dir: dir, walBefore: walSize(filepath.Join(dir, "store"))}
		up := d.ping(ctx) == nil
		if !up {
			// A daemon that runs but does not answer within a ping is busy (three extension hosts' queries) or
			// still replaying its write-ahead log: it is waited for, not replaced. Replacing it killed it mid-replay,
			// and the next one replayed the same log again, every couple of minutes, while every ask timed out
			// (cockpit-runtime, 15.12., ai1: 1.4 GB of log). Only one that does not run, or that has not answered
			// within startWait, is replaced; one that runs is stopped with a grace first.
			engine := cfg.Raw.Execution.EngineOrDefault()
			if l.Engine != "" {
				engine = l.Engine
			}
			var answered, running bool
			if l.process() {
				answered, running = awaitProcess(ctx, dir, &l)
			} else {
				answered, running = awaitRunning(ctx, engine, dir, &l)
			}
			if err := ctx.Err(); err != nil {
				return nil, err // a caller that gave up never stops the daemon it waited for
			}
			switch {
			case answered:
				d.URL, up = l.URL, true
			case running && l.process():
				stopProcessGracefully(dir, &l)
			case running:
				stopGracefully(engine, dir, l.Container)
			}
		}
		if up {
			if l.Image != image || l.Schema != Schema {
				return nil, fmt.Errorf("%w (%s, schema %d; this configuration wants %s, schema %d): "+
					"cockpit index stop, then the next query starts the right one", ErrMismatch, l.Image, l.Schema, image, Schema)
			}
			// A configuration that asks for more memory than the daemon was started with restarts
			// it on the same store; one that asks for less leaves it, so two configurations never
			// take turns restarting it.
			// Only while nothing uses it (claimIdle, held through the restart): a daemon serving other queries is
			// kept, and the raise waits for a start when it is unused (cockpit-runtime, 15.12.: no daemon that
			// answers is replaced under the asks it serves).
			// A process has no memory ceiling to raise (process.go): it is never restarted for one.
			want, from, _ := Wanted(cfg, dir)
			if l.process() || !config.MemoryAbove(want, l.MemoryOrDefault()) {
				migrateRestart(ctx, cfg.Raw.Execution.EngineOrDefault(), dir, &l)
				return d, d.schema(ctx, true)
			}
			idle, ok := d.claimIdle(ctx)
			if !ok {
				deferredOnce(fmt.Sprintf("cockpit: the index daemon runs with %s and %s asks for %s; other queries use it, so it is "+
					"restarted with %s once it is unused (or `cockpit index stop` now)\n", l.MemoryOrDefault(), from, want, want))
				migrateRestart(ctx, cfg.Raw.Execution.EngineOrDefault(), dir, &l)
				return d, d.schema(ctx, true)
			}
			defer idle()
		}
	}
	return start(ctx, cfg, dir, image)
}

// busyPing bounds each ping of a daemon whose container runs but did not answer the first one: it may be busy with
// other callers' queries, so it gets longer than pingTimeout to say it is there. A variable so a test can lower it.
var busyPing = 30 * time.Second

// busyCap is how long a daemon whose container runs and works (working) is waited for in all, past startWait. A
// variable so a test can lower it.
var busyCap = 15 * time.Minute

// busyCPU is the CPU share, in percent, above which a container that does not answer is taken to be at work.
const busyCPU = 5.0

// working says the container called name uses CPU now (the engine's `stats`): a daemon replaying its write-ahead
// log or running a heavy query does; one that hangs does not. The write-ahead log's size is no signal: it does not
// change while it is replayed, nor while a query reads. Anything the engine cannot say counts as not working.
func working(ctx context.Context, engine, name string) bool {
	out, err := exec.CommandContext(ctx, engine, "stats", "--no-stream", "--format", "{{.CPUPerc}}", name).Output()
	if err != nil {
		return false
	}
	p, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(string(out)), "%"), 64)
	return err == nil && p > busyCPU
}

// stopGrace is how long a running daemon that never answered within startWait is given to stop before the engine
// kills it. The pinned image's oxigraph, the container's first process, ignores SIGTERM (`docker stop -t 20` took
// 20 s and ended in 137), so the grace flushes nothing today; the start after it flushes a large log
// (optimizeStore). It is kept short for that reason, and is there for an image that does stop on SIGTERM.
var stopGrace = 10 * time.Second

// awaitRunning waits for the daemon daemon.json names when its ping failed: when its container runs on dir's store
// it is busy, or still replaying its write-ahead log, and is given until startWait to answer, polled with a growing
// pause and pings of up to busyPing, at the address the engine publishes it at now (the engine may have restarted
// it on another port: one started before --restart no, or by hand; daemon.json then records the new address).
// answered says it answered (l.URL is where); running says its container was running on the store when the wait
// began and was still running when it ended. A container that does not run, or stops while waited for, is neither.
// Past startWait it is waited for on while it works (working: it uses CPU), up to busyCap; one that runs but does
// not work and does not answer is given up at startWait.
// It runs under the daemon lock, so every other caller of Ensure waits for this wait instead of deciding for
// itself. Only the container on this store: its name may be another store's container by now (cockpit-runtime
// 5187594d).
func awaitRunning(ctx context.Context, engine, dir string, l *lock) (answered, running bool) {
	runs := func() bool {
		on, _ := containersOn(ctx, engine, dir)
		return l.Container != "" && slices.Contains(on, onStore{Name: l.Container, State: "running"})
	}
	if !runs() {
		return false, false
	}
	d := &Daemon{URL: l.URL, Dir: dir}
	if out, err := exec.CommandContext(ctx, engine, "port", l.Container, "7878/tcp").Output(); err == nil {
		if addr := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]); addr != "" {
			d.URL = "http://" + addr
		}
	}
	fmt.Fprintf(os.Stderr, "cockpit: the index daemon runs but does not answer yet (busy, or replaying its write-ahead log); waiting up to %s\n", startWait)
	began := time.Now()
	deadline := began.Add(startWait)
	for pause := 200 * time.Millisecond; ; pause = min(2*pause, 5*time.Second) {
		// The last ping, at the deadline, still gets pingTimeout.
		if d.pingWithin(ctx, min(busyPing, max(time.Until(deadline), pingTimeout))) == nil {
			break
		}
		left := time.Until(deadline)
		if left <= 0 && time.Since(began) < busyCap && working(ctx, engine, l.Container) {
			// Past startWait but still at work (a replay of a large log, one heavy query): stopping it now would only
			// start the same replay again in the next one. Looked at again in a few seconds, up to busyCap.
			deadline, left = time.Now().Add(5*time.Second), 5*time.Second
		}
		if left <= 0 {
			return false, runs()
		}
		select {
		case <-ctx.Done():
			return false, true
		case <-time.After(min(pause, left)):
		}
		if !runs() {
			return false, false
		}
	}
	fmt.Fprintf(os.Stderr, "cockpit: the index daemon answered after %s\n", time.Since(began).Round(time.Second))
	if d.URL != l.URL {
		l.URL = d.URL
		b, _ := json.MarshalIndent(l, "", "  ")
		_ = os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644)
	}
	return true, true
}

// stopGracefully stops the container called name, when it is on dir's store, with stopGrace before the engine
// kills it, rather than removing it at once; the start that follows removes it (clearStore).
func stopGracefully(engine, dir, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), stopGrace+time.Minute)
	defer cancel()
	on, _ := containersOn(ctx, engine, dir)
	if !slices.ContainsFunc(on, func(c onStore) bool { return c.Name == name }) {
		return
	}
	fmt.Fprintf(os.Stderr, "cockpit: the index daemon did not answer within %s; stopping it (%s grace) and starting it again\n", startWait, stopGrace)
	_ = exec.CommandContext(ctx, engine, "stop", "-t", strconv.Itoa(int(stopGrace/time.Second)), name).Run()
}

// waitUp polls ping until it answers or within has passed.
func (d *Daemon) waitUp(ctx context.Context, within, every time.Duration) bool {
	for deadline := time.Now().Add(within); d.ping(ctx) != nil; time.Sleep(every) {
		if time.Now().After(deadline) {
			return false
		}
	}
	return true
}

// Running returns the machine's daemon if one is up, without starting one.
func Running(ctx context.Context) (*Daemon, *lock, error) {
	dir, err := Dir()
	if err != nil {
		return nil, nil, err
	}
	l, ok := readLock(dir)
	if !ok {
		return nil, nil, nil
	}
	d := &Daemon{URL: l.URL, Dir: dir, walBefore: walSize(filepath.Join(dir, "store"))}
	if d.ping(ctx) != nil {
		return nil, &l, nil
	}
	return d, &l, nil
}

// Up returns the daemon cfg would use if it answers now, never starting, restarting or writing to
// one: index.url's, or the machine's when it runs the image and schema this configuration wants.
// Nil when there is none; a reader then has no view to read, which is what it would have had.
func Up(ctx context.Context, cfg *config.Config) *Daemon {
	if u := cfg.Raw.Index.URL; u != "" {
		d := &Daemon{URL: strings.TrimSuffix(u, "/")}
		if dir, err := Dir(); err == nil {
			h := sha256.Sum256([]byte(d.URL))
			d.Dir = filepath.Join(dir, "url-"+hex.EncodeToString(h[:8]))
		}
		if d.ping(ctx) != nil {
			return nil
		}
		return d
	}
	d, l, err := Running(ctx)
	if err != nil || d == nil || l == nil {
		return nil
	}
	if l.Image != wantedImage(cfg) || l.Schema != Schema {
		return nil
	}
	return d
}

const (
	// TestDaemonEnv, set in a test binary, makes the daemons it starts labelled TestLabel, so the orphans of a
	// killed test run can be found and removed (kunden found three from 25.11. in a restart loop, from before
	// every daemon ran with --restart no). Production never sets it.
	TestDaemonEnv = "KTON_TEST_DAEMON"
	TestLabel     = "kton.test=1"
)

// start starts the daemon of dir: from query.image in a container, or, without one, as a process from the pinned
// binary (process.go), which must be installed.
func start(ctx context.Context, cfg *config.Config, dir, image string) (*Daemon, error) {
	if image == "" {
		_, err := oxibin.Here()
		return nil, fmt.Errorf("%w: no query.image, no index.url, and %v", errNoEngine, err)
	}
	memory, memoryFrom, _ := Wanted(cfg, dir)
	if binaryImage(image) {
		bin, err := installedBinary(image)
		if err != nil {
			return nil, err
		}
		return runProcess(ctx, cfg.Raw.Execution.EngineOrDefault(), dir, bin, image, memory, memoryFrom, "", walThreshold)
	}
	return run(ctx, cfg.Raw.Execution.EngineOrDefault(), dir, image, memory, memoryFrom, "", walThreshold)
}

// run (re)starts the daemon of dir on its store: every container on the store goes (clearStore: the one
// daemon.json names, and any other) and none may be left, a write-ahead log above flushAbove is flushed first, and
// the new one listens on hostPort ("" for one the engine picks). When a container on the store cannot be removed,
// nothing is started or optimized on it (errNotStopped). When the new daemon does not come up, the container this
// start created is removed, and daemon.json is written only for one that answers. It runs under the daemon lock.
func run(ctx context.Context, engine, dir, image, memory, memoryFrom, hostPort string, flushAbove int64) (*Daemon, error) {
	store := filepath.Join(dir, "store")
	if err := os.MkdirAll(store, 0o755); err != nil {
		return nil, err
	}
	if err := clearStore(ctx, engine, dir); err != nil {
		return nil, err
	}
	name := containerName(dir)
	// The token file a v0.5.17 cockpit mounted into its daemon, removed only now that the daemon is gone.
	_ = os.Remove(filepath.Join(dir, "token"))
	optimizeStore(ctx, engine, image, store, name+"-optimize", memory, flushAbove)
	// Loopback only, no capabilities, as the user who owns the cache, with a memory ceiling so one
	// unbounded query cannot take the machine down. The engine does not bring it back (--restart no, containerArgs): a
	// daemon killed for its memory, restarted by the engine, replays its whole write-ahead log inside the
	// same limit and is killed again, in a loop no cockpit sees (cockpit-runtime 058fffc9: a 1g window's
	// index, die 137 and start, over and over). The next query that needs it starts it here instead, which
	// flushes a large log first (optimizeStore) and resumes a registry read where it stopped (applystep.go).
	args := containerArgs(true, name, dir, memory, append([]string{"--publish", "127.0.0.1:" + hostPort + ":7878", image}, serveCommand...)...)
	// Whatever fails from here removes the container this start created (a refused `run` may leave one created),
	// so none is left on the store to loop or to hold its lock (cockpit-runtime a3acfc71): by the id the engine
	// gave it, or, without one, by its name only if it is on this store (a `run` refused because the name is taken
	// must not remove the container that has it).
	var id string
	failed := func(err error) (*Daemon, error) {
		if id != "" {
			_ = exec.Command(engine, "rm", "-f", id).Run()
		} else {
			removeOnStore(engine, dir, name)
		}
		return nil, err
	}
	out, err := exec.CommandContext(ctx, engine, args...).Output()
	if f := strings.Fields(string(out)); len(f) > 0 && len(f[len(f)-1]) == 64 {
		id = f[len(f)-1]
	}
	if err != nil {
		var ee *exec.ExitError
		var stderr []byte
		if errors.As(err, &ee) {
			stderr = ee.Stderr
		}
		return failed(fmt.Errorf("starting the index daemon: %v\n%s", err, bytes.TrimSpace(stderr)))
	}
	out, err = exec.CommandContext(ctx, engine, "port", name, "7878/tcp").Output()
	if err != nil {
		return failed(fmt.Errorf("reading the index daemon's port: %w", err))
	}
	addr := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	d := &Daemon{URL: "http://" + addr, Dir: dir, walBefore: walSize(store)}
	// A daemon opening a large store takes a while before it answers (userinterface, 21.11.: past 30 s for
	// a window federating twelve registries); a query waits for it rather than fail.
	deadline := time.Now().Add(startWait)
	for {
		if err := d.ping(ctx); err == nil {
			break
		} else if time.Now().After(deadline) {
			return failed(fmt.Errorf("the index daemon did not answer within %s, and was removed (the next query starts it again): %w", startWait, err))
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := d.schema(ctx, true); err != nil {
		return failed(err)
	}
	b, _ := json.MarshalIndent(lock{Container: name, URL: d.URL, Image: image, Schema: Schema, Memory: memory, MemoryFrom: memoryFrom, Engine: engine, Restart: "no"}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644); err != nil {
		return failed(err)
	}
	return d, nil
}

// restartMigrations counts the containers migrateRestart changed to --restart no, for a test.
var restartMigrations atomic.Int64

// migrateRestart changes the restart policy of a daemon started before it was "no" (its lock does not say, or
// says another) to "no", in place: the running daemon and its store stay as they are, and from then on a daemon
// that dies stays down until the next query starts it (run). The engine's `update --restart` does it; where it
// cannot (an engine without it), the daemon keeps its old policy until `cockpit index stop`, and the lock says
// "unchanged", so it is tried once. The same once, the containers an older cockpit left on the store beside it
// (removeLeftovers) go: such a daemon's failed flush left one looping on the store's lock (cockpit-runtime
// a3acfc71). It runs under the daemon lock, wherever a cockpit finds the daemon running (Ensure, a flush).
func migrateRestart(ctx context.Context, engine, dir string, l *lock) {
	if l.Restart == "no" || l.Restart == "unchanged" || l.Container == "" {
		return
	}
	if l.Engine != "" {
		engine = l.Engine
	}
	if !removeLeftovers(ctx, engine, dir, l.Container) {
		// The container daemon.json names is not on this store (its name taken since by another store's): not
		// changed, and the next start or flush, which removes only what is on this store, replaces it.
		return
	}
	l.Restart = "no"
	if out, err := exec.CommandContext(ctx, engine, "update", "--restart", "no", l.Container).CombinedOutput(); err != nil {
		l.Restart = "unchanged"
		fmt.Fprintf(os.Stderr, "cockpit: the index daemon still restarts by itself (%v: %s); `cockpit index stop` once, and the next query starts it without\n",
			err, strings.TrimSpace(string(out)))
	} else {
		restartMigrations.Add(1)
	}
	b, _ := json.MarshalIndent(l, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644)
}

// walSize is the total size of the write-ahead logs (RocksDB's *.log files at the store's root).
func walSize(store string) int64 {
	logs, _ := filepath.Glob(filepath.Join(store, "*.log"))
	var n int64
	for _, f := range logs {
		if fi, err := os.Stat(f); err == nil {
			n += fi.Size()
		}
	}
	return n
}

// optimizeStore flushes a stopped store's write-ahead log into its tables when the log is larger than above, so the
// daemon does not replay it at start. It runs only on the start path (a start, or a flush's restart), under the
// daemon lock and after the container of this store was removed, so nothing holds the store. A failure costs only what the start
// would have cost anyway: it is reported in one line and the daemon starts on the store as it is.
func optimizeStore(ctx context.Context, engine, image, store, name, memory string, above int64) {
	wal := walSize(store)
	if wal <= above {
		return
	}
	optimizeRuns.Add(1)
	limit := optimizeMemory(memory, wal)
	// A named container, so that one left behind (a timeout kills only the engine's CLI, not the
	// container, which goes on holding the store's lock) is removed before serve opens the store
	// (cockpit-runtime F2 on #282).
	remove := func() { removeOnStore(engine, filepath.Dir(store), name) }
	remove()
	if limit != memory {
		fmt.Fprintf(os.Stderr, "cockpit: flushing %.1f GB of the index store's write-ahead log before start, in %s (the daemon's %s cannot replay it)…\n", float64(wal)/(1<<30), limit, memory)
	} else {
		fmt.Fprintf(os.Stderr, "cockpit: flushing %.1f GB of the index store's write-ahead log before start…\n", float64(wal)/(1<<30))
	}
	began := time.Now()
	ctx, cancel := context.WithTimeout(ctx, optimizeWait)
	defer cancel()
	// The same memory as the daemon: a replay of several GB, unbounded, would take it from every lane
	// on a shared host (cockpit-runtime F1 on #282). Unless the log is too large to replay in it: then the
	// optimize is killed for its memory as the daemon would be, the daemon starts on the log as it is and is
	// killed replaying it, and every query after does the same (cockpit-runtime 058fffc9).
	args := containerArgs(false, name, filepath.Dir(store), limit, append([]string{"--network", "none", image}, optimizeCommand...)...)
	out, err := exec.CommandContext(ctx, engine, args...).CombinedOutput()
	if err != nil {
		remove()
		fmt.Fprintf(os.Stderr, "cockpit: flushing the index store before start failed (%v: %s); starting it as it is\n",
			err, strings.TrimSpace(string(out)))
		appendFlushLog(filepath.Dir(store), fmt.Sprintf("%s flush at start failed (pid %d): %.2f GB of write-ahead log left, started as it is: %v\n",
			time.Now().UTC().Format(time.RFC3339), os.Getpid(), float64(wal)/(1<<30), err))
		return
	}
	fmt.Fprintf(os.Stderr, "cockpit: flushed the index store's write-ahead log in %s\n", time.Since(began).Round(time.Second))
	appendFlushLog(filepath.Dir(store), fmt.Sprintf("%s flush at start (pid %d): flushed %.2f GB of write-ahead log in %.0f s, in %s\n",
		time.Now().UTC().Format(time.RFC3339), os.Getpid(), float64(wal)/(1<<30), time.Since(began).Seconds(), limit))
}

// optimizeMemory is the memory the optimize of a log of wal bytes runs in: the daemon's, unless replaying the log
// needs more. Replaying holds about the log in memory, and somewhat more (a 0.67 GB log: killed at 768m, done at
// 1g), so a log above half the daemon's memory less 256 MiB gets twice itself and 256 MiB, once, for the seconds
// the optimize takes; the daemon then starts in its own memory on a store with no log to replay.
func optimizeMemory(memory string, wal int64) string {
	need := 2*wal + 256<<20
	if n, ok := config.MemoryBytes(memory); ok && n >= need {
		return memory
	}
	return strconv.FormatInt((need+1<<20-1)>>20, 10) + "m"
}

// Stop stops the machine's daemon. Its store stays; the next start serves it again.
func Stop(ctx context.Context, cfg *config.Config) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	unlock, err := flock.Lock(filepath.Join(dir, "daemon.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	engine := cfg.Raw.Execution.EngineOrDefault()
	if l, ok := readLock(dir); ok && l.process() {
		// A process daemon: its process goes (process.go). No container serves the store while it runs.
		if err := clearProcess(dir); err != nil {
			return fmt.Errorf("stopping the index daemon: %w", err)
		}
		clearSlotDeadlines(dir)
		if err := os.Remove(filepath.Join(dir, "daemon.json")); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	} else if ok && l.Engine != "" {
		engine = l.Engine
	}
	// Every container on the store, the one daemon.json names first: not a name computed from how this cockpit
	// spells the directory, which may differ from the starter's (cockpit-runtime a3acfc71).
	if err := clearStore(ctx, engine, dir); err != nil {
		return fmt.Errorf("stopping the index daemon: %w", err)
	}
	if err := os.Remove(filepath.Join(dir, "daemon.json")); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// MemoryOrDefault is the limit the daemon was started with; a lock that does not say was written
// when every daemon started with the default.
func (l lock) MemoryOrDefault() string {
	if l.Memory == "" {
		return config.Index{}.MemoryOrDefault()
	}
	return l.Memory
}

func readLock(dir string) (lock, bool) {
	var l lock
	b, err := os.ReadFile(filepath.Join(dir, "daemon.json"))
	if err != nil || json.Unmarshal(b, &l) != nil || l.URL == "" {
		return l, false
	}
	return l, true
}

// schema makes sure the store is written under Schema. A store under another one (the views of
// schema 1, say) is emptied when wipe allows, and refused otherwise; an empty store is marked.
func (d *Daemon) schema(ctx context.Context, wipe bool) error {
	body, err := d.request(ctx, "/query", "text/csv", "query",
		`SELECT ?s (EXISTS { GRAPH ?g { ?a ?b ?c } } AS ?any) WHERE { OPTIONAL { GRAPH <urn:kton:index> { <urn:kton:index> <urn:kton:schema> ?s } } }`)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	var have, any string
	if len(lines) == 2 {
		f := strings.Split(strings.TrimSpace(lines[1]), ",")
		have, any = f[0], f[len(f)-1]
	}
	if have == fmt.Sprint(Schema) {
		return nil
	}
	if any == "true" {
		if !wipe {
			return fmt.Errorf("%w: the store at %s was written under schema %q", ErrMismatch, d.URL, have)
		}
		if _, err := d.request(ctx, "/update", "", "update", "DROP ALL ;\n"+newEpoch()); err != nil {
			return err
		}
	}
	// A store being started under this schema holds nothing a kept dataset names.
	d.forgetDatasets()
	_, err = d.request(ctx, "/update", "", "update",
		fmt.Sprintf(`INSERT DATA { GRAPH <urn:kton:index> { <urn:kton:index> <urn:kton:schema> "%d" } }`, Schema))
	return err
}

// Registries counts the registry directories the store holds records of.
func (d *Daemon) Registries(ctx context.Context) (int, error) {
	q := `SELECT (COUNT(DISTINCT ?r) AS ?n) WHERE { GRAPH <urn:kton:index> { ?r <urn:kton:position> ?p } }`
	body, err := d.request(ctx, "/query", "text/csv", "query", q)
	if err != nil {
		return 0, err
	}
	var n int
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) == 2 {
		fmt.Sscanf(strings.TrimSpace(lines[1]), "%d", &n)
	}
	return n, nil
}

// Clear empties the store. Nothing in it is authoritative: every registry is read again, at the
// next query that reads it.
func (d *Daemon) Clear(ctx context.Context) error {
	d.forgetDatasets()
	// The new epoch in the same update as the emptying (epoch.go): a query that read the store before cannot
	// mark anything current in it after.
	if _, err := d.request(ctx, "/update", "", "update", "DROP ALL ;\n"+newEpoch()); err != nil {
		return err
	}
	return d.schema(ctx, true)
}

// newRequest is the one place a request to the daemon is made.
func (d *Daemon) newRequest(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, d.URL+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

func (d *Daemon) request(ctx context.Context, path, accept, field, value string) ([]byte, error) {
	return d.post(ctx, path, accept, url.Values{field: {value}})
}

// client bounds every request: a query that runs away is cut off, never waited for.
var client = &http.Client{Timeout: 2 * time.Minute}

// pingTimeout bounds a ping: one that finds nothing fails fast. A daemon whose container runs gets busyPing
// (awaitRunning). A variable so a test can lower it.
var pingTimeout = 2 * time.Second

func (d *Daemon) ping(ctx context.Context) error { return d.pingWithin(ctx, pingTimeout) }

func (d *Daemon) pingWithin(ctx context.Context, timeout time.Duration) error {
	req, err := d.newRequest(ctx, http.MethodGet, "/", "", nil)
	if err != nil {
		return err
	}
	c := &http.Client{Timeout: timeout}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	// Anything below 500 shows a server is there, except a refusal: a daemon a v0.5.17 cockpit started on an
	// image that wanted its token answers 401 or 403 to every request now, so it counts as not up and is
	// started again on its store (cockpit-runtime N1 on #335).
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%s answers %s", d.URL, resp.Status)
	}
	return nil
}

// MemoryInUse is how much of its memory limit the daemon of cfg's index directory uses now, in percent,
// and the limit it was started with; ok is false where there is no daemon of ours to ask (index.url, or
// none started).
func MemoryInUse(ctx context.Context, cfg *config.Config) (percent float64, limit string, ok bool) {
	if cfg.Raw.Index.URL != "" {
		return 0, "", false
	}
	dir, err := Dir()
	if err != nil {
		return 0, "", false
	}
	l, found := readLock(dir)
	if !found || l.Container == "" {
		return 0, "", false
	}
	out, err := exec.CommandContext(ctx, cfg.Raw.Execution.EngineOrDefault(), "stats", "--no-stream", "--format", "{{.MemPerc}}", l.Container).Output()
	if err != nil {
		return 0, "", false
	}
	p, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(string(out)), "%"), 64)
	if err != nil {
		return 0, "", false
	}
	return p, l.MemoryOrDefault(), true
}
