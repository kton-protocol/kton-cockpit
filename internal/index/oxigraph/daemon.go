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
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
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
	// A lock written by v0.5.17 also has "token" and "guarded"; they are ignored. Its daemon runs store
	// schema 2 and is refused like any other of another schema (ErrMismatch).
}

// startWait is how long a started daemon has to answer.
const startWait = 3 * time.Minute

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

func sameDir(a, b string) bool {
	resolve := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		return filepath.Clean(p)
	}
	return resolve(a) == resolve(b)
}

// containerName is per index directory, so a test's daemon never replaces the machine's.
func containerName(dir string) string {
	h := sha256.Sum256([]byte(dir))
	return "kton-cockpit-index-" + hex.EncodeToString(h[:6])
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

	image := strings.TrimPrefix(cfg.Raw.Query.Image, "oci://")
	if l, ok := readLock(dir); ok {
		d := &Daemon{URL: l.URL, Dir: dir, walBefore: walSize(filepath.Join(dir, "store"))}
		if d.ping(ctx) != nil && relocate(ctx, cfg, dir, &l) {
			d.URL = l.URL // the engine restarted it, perhaps on another port
		}
		if d.ping(ctx) == nil {
			if l.Image != image || l.Schema != Schema {
				return nil, fmt.Errorf("%w (%s, schema %d; this configuration wants %s, schema %d): "+
					"cockpit index stop, then the next query starts the right one", ErrMismatch, l.Image, l.Schema, image, Schema)
			}
			// A configuration that asks for more memory than the daemon was started with restarts
			// it on the same store; one that asks for less leaves it, so two configurations never
			// take turns restarting it.
			if want, _, _ := Wanted(cfg, dir); !config.MemoryAbove(want, l.MemoryOrDefault()) {
				migrateRestart(ctx, cfg, dir, &l)
				return d, d.schema(ctx, true)
			}
		}
	}
	return start(ctx, cfg, dir, image)
}

// relocate finds a daemon the engine restarted (a container started before its restart policy was "no", or one
// someone restarted by hand) at the port it has now, which the engine chose anew, and records it in the lock. It
// reports whether the daemon answers there.
func relocate(ctx context.Context, cfg *config.Config, dir string, l *lock) bool {
	out, err := exec.CommandContext(ctx, cfg.Raw.Execution.EngineOrDefault(), "port", l.Container, "7878/tcp").Output()
	if err != nil {
		return false
	}
	addr := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if addr == "" {
		return false
	}
	// Just restarted, it may not answer yet: a few seconds, not start's 30.
	d := &Daemon{URL: "http://" + addr, Dir: dir}
	if !d.waitUp(ctx, 5*time.Second, 200*time.Millisecond) {
		return false
	}
	if d.URL == l.URL {
		return true
	}
	l.URL = d.URL
	b, _ := json.MarshalIndent(l, "", "  ")
	return os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644) == nil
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
	if l.Image != strings.TrimPrefix(cfg.Raw.Query.Image, "oci://") || l.Schema != Schema {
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

func start(ctx context.Context, cfg *config.Config, dir, image string) (*Daemon, error) {
	if image == "" {
		return nil, fmt.Errorf("no Oxigraph image to start (query.image), and no index.url")
	}
	memory, memoryFrom, _ := Wanted(cfg, dir)
	return run(ctx, cfg.Raw.Execution.EngineOrDefault(), dir, image, memory, memoryFrom, "", walThreshold)
}

// run (re)starts the daemon of dir on its store: whatever container of it there is goes, a write-ahead log
// above flushAbove is flushed first, and the new one listens on hostPort ("" for one the engine picks). It
// runs under the daemon lock.
func run(ctx context.Context, engine, dir, image, memory, memoryFrom, hostPort string, flushAbove int64) (*Daemon, error) {
	store := filepath.Join(dir, "store")
	if err := os.MkdirAll(store, 0o755); err != nil {
		return nil, err
	}
	name := containerName(dir)
	_ = exec.CommandContext(ctx, engine, "rm", "-f", name).Run() // a stopped one of ours
	// The token file a v0.5.17 cockpit mounted into its daemon, removed only now that the daemon is gone.
	_ = os.Remove(filepath.Join(dir, "token"))
	optimizeStore(ctx, engine, image, store, name+"-optimize", memory, flushAbove)
	// Loopback only, no capabilities, as the user who owns the cache, with a memory ceiling so one
	// unbounded query cannot take the machine down. The engine does not bring it back (--restart no): a
	// daemon killed for its memory, restarted by the engine, replays its whole write-ahead log inside the
	// same limit and is killed again, in a loop no cockpit sees (cockpit-runtime 058fffc9: a 1g window's
	// index, die 137 and start, over and over). The next query that needs it starts it here instead, which
	// flushes a large log first (optimizeStore) and resumes a registry read where it stopped (applystep.go).
	const restart = "no"
	var labels []string
	if os.Getenv(TestDaemonEnv) != "" { // a test's daemon: findable by its label
		labels = []string{"--label", TestLabel}
	}
	args := []string{"run", "-d", "--name", name, "--restart", restart}
	args = append(args, labels...)
	args = append(args, "--publish", "127.0.0.1:"+hostPort+":7878",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--memory", memory,
		"--volume", store+":/data",
		image, "serve", "--location", "/data", "--bind", "0.0.0.0:7878")
	if out, err := exec.CommandContext(ctx, engine, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("starting the index daemon: %v\n%s", err, bytes.TrimSpace(out))
	}
	out, err := exec.CommandContext(ctx, engine, "port", name, "7878/tcp").Output()
	if err != nil {
		return nil, fmt.Errorf("reading the index daemon's port: %w", err)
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
			return nil, fmt.Errorf("the index daemon did not answer within %s (it may still be opening a large store: it keeps starting, and the next query finds it): %w", startWait, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := d.schema(ctx, true); err != nil {
		return nil, err
	}
	b, _ := json.MarshalIndent(lock{Container: name, URL: d.URL, Image: image, Schema: Schema, Memory: memory, MemoryFrom: memoryFrom, Engine: engine, Restart: restart}, "", "  ")
	return d, os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644)
}

// restartMigrations counts the containers migrateRestart changed to --restart no, for a test.
var restartMigrations atomic.Int64

// migrateRestart changes the restart policy of a daemon started before it was "no" (its lock does not say) to
// "no", in place: the running daemon and its store stay as they are, and from then on a daemon that dies stays
// down until the next query starts it (run). The engine's `update --restart` does it; where it cannot (an engine
// without it), the daemon keeps its old policy until `cockpit index stop`, and the lock says so, so it is tried
// once. It runs under the daemon lock.
func migrateRestart(ctx context.Context, cfg *config.Config, dir string, l *lock) {
	if l.Restart != "" || l.Container == "" {
		return
	}
	engine := l.Engine
	if engine == "" {
		engine = cfg.Raw.Execution.EngineOrDefault()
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
	remove := func() { _ = exec.Command(engine, "rm", "-f", name).Run() }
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
	args := []string{"run", "--rm", "--name", name,
		"--memory", limit, "--network", "none",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--volume", store + ":/data", image}
	out, err := exec.CommandContext(ctx, engine, append(args, optimizeCommand...)...).CombinedOutput()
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
	out, err := exec.CommandContext(ctx, cfg.Raw.Execution.EngineOrDefault(), "rm", "-f", containerName(dir)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("stopping the index daemon: %v\n%s", err, bytes.TrimSpace(out))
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

func (d *Daemon) ping(ctx context.Context) error {
	req, err := d.newRequest(ctx, http.MethodGet, "/", "", nil)
	if err != nil {
		return err
	}
	c := &http.Client{Timeout: 2 * time.Second}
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
