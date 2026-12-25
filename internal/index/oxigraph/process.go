package oxigraph

// process.go runs the index daemon as a process from the pinned Oxigraph binary (oxibin; MH 18.12.: "pinned Oxigraph
// from the release asset, else upstream, one compiled-in sha256 list; daemon as a process"), where the configuration
// names neither an image (query.image) nor a server (index.url). It is the same daemon: one per machine, the same
// index directory, store, lock (daemon.json), schema and life cycle (start, stop, flush, sweep, rebuild); only what
// runs it differs. The lock's engine is "process", its image the binary's id (oxibin.Pin.ID: version and sha256), so
// two configurations share the daemon exactly when they run the same bytes, and one that names query.image meets it
// as a daemon from another image (ErrMismatch), as two images did.
//
// What a container gave and a process does not: a memory ceiling. index.memory is recorded and scales the flush
// thresholds as before, but nothing holds the process to it (the engine's --timeout-s still bounds each query), and a
// raised index.memory restarts nothing. The process runs as the user who runs the cockpit, on loopback only.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

// processEngine is the lock's engine of a daemon run as a process.
const processEngine = "process"

// process says the daemon of the lock runs as a process from the pinned binary.
func (l lock) process() bool { return l.Engine == processEngine }

// started says whether l names a daemon a cockpit started, a container or a process: one a flush may restart. The
// idle flush asked for a container alone, so a process daemon's log was never flushed while idle, only by a build
// or a start everybody then waited for.
func (l lock) started() bool { return l.Container != "" || l.process() }

// wantedImage is what cfg's daemon runs: query.image (its digest reference), or, without one, the pinned binary of
// this platform (its id). "" where neither is: no image, and no binary pinned for this platform.
func wantedImage(cfg *config.Config) string {
	if img := cfg.Raw.Query.Image; img != "" {
		return strings.TrimPrefix(img, "oci://")
	}
	if p, err := oxibin.Here(); err == nil {
		return p.ID()
	}
	return ""
}

// binaryImage says image is a pinned binary's id rather than a container image.
func binaryImage(image string) bool {
	return slices.ContainsFunc(oxibin.All(), func(p oxibin.Pin) bool { return p.ID() == image })
}

// processServe is the command line the daemon's process runs: the store, loopback, and the engine's own query timeout
// at the ask's maximum, as the container's (serveCommand).
func processServe(store, bind string) []string {
	return []string{"serve", "--location", store, "--bind", bind, "--timeout-s", strconv.Itoa(int(MaxQueryTimeout / time.Second))}
}

// ProcessLog is the file in the index directory the daemon's process writes its output to.
const ProcessLog = "daemon.log"

// processLogMax is the size above which the log is started anew at the next start.
const processLogMax = 8 << 20

// installedBinary is the pinned binary of image, checked against its pin. It is refused when it is not installed (the
// refusal names `cockpit index install`) or is other bytes, and when image is another pin's than this platform's.
func installedBinary(image string) (string, error) {
	bin, p, err := oxibin.Installed()
	if err != nil {
		return "", fmt.Errorf("index.kind oxigraph with neither query.image nor index.url runs the pinned Oxigraph binary as a process: %w", err)
	}
	if p.ID() != image {
		return "", fmt.Errorf("%w (%s; the installed binary is %s): cockpit index stop, then the next query starts the right one", ErrMismatch, image, p.ID())
	}
	return bin, nil
}

// runProcess (re)starts the daemon of dir on its store as a process of bin, as run does with a container: whatever
// serves the store goes first (the process daemon.json names, and any container of the cockpit's on it where a
// container engine answers), and nothing is started while one is left (errNotStopped); a write-ahead log above
// flushAbove is flushed first (the binary's optimize); the new daemon listens on 127.0.0.1:hostPort ("" for a free
// port). daemon.json is written only for one that answers; one that does not is stopped. It runs under the daemon lock.
func runProcess(ctx context.Context, engine, dir, bin, image, memory, memoryFrom, hostPort string, flushAbove int64) (*Daemon, error) {
	store := filepath.Join(dir, "store")
	if err := os.MkdirAll(store, 0o755); err != nil {
		return nil, err
	}
	if err := clearProcess(dir); err != nil {
		return nil, err
	}
	// A container that served this store before (the configuration named query.image then) holds its lock: it goes,
	// where an engine is there to ask. Without one, no container of this machine can be on it.
	if _, err := exec.LookPath(engine); err == nil {
		if on, err := containersOn(ctx, engine, dir); err == nil && len(on) > 0 {
			if err := clearStore(ctx, engine, dir); err != nil {
				return nil, err
			}
		}
	}
	clearSlotDeadlines(dir)
	optimizeProcess(ctx, bin, store, flushAbove)
	port := hostPort
	if port == "" {
		var err error
		if port, err = freePort(); err != nil {
			return nil, fmt.Errorf("finding a port for the index daemon: %w", err)
		}
	}
	logPath := filepath.Join(dir, ProcessLog)
	if fi, err := os.Stat(logPath); err == nil && fi.Size() > processLogMax {
		_ = os.Remove(logPath)
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(logf, "%s cockpit (pid %d) starts %s on 127.0.0.1:%s\n", time.Now().UTC().Format(time.RFC3339), os.Getpid(), image, port)
	// Not bound to ctx: the daemon outlives the command that starts it, in a session of its own.
	cmd := exec.Command(bin, processServe(canonicalPath(store), "127.0.0.1:"+port)...)
	cmd.Stdout, cmd.Stderr = logf, logf
	detachProcess(cmd)
	err = cmd.Start()
	logf.Close()
	if err != nil {
		return nil, fmt.Errorf("starting the index daemon (%s): %w", bin, err)
	}
	pid := cmd.Process.Pid
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }() // reaped while this process lives; it is left running when this one ends
	failed := func(err error) (*Daemon, error) {
		stopPID(pid, 0)
		return nil, err
	}
	d := &Daemon{URL: "http://127.0.0.1:" + port, Dir: dir, walBefore: walSize(store)}
	deadline := time.Now().Add(startWait)
	for {
		err := d.ping(ctx)
		if err == nil {
			break
		}
		select {
		case werr := <-exited:
			return nil, fmt.Errorf("the index daemon (%s) ended at start (%v); its output is in %s:\n%s", bin, werr, logPath, logTail(logPath))
		default:
		}
		if ctx.Err() != nil {
			return failed(ctx.Err())
		}
		if time.Now().After(deadline) {
			return failed(fmt.Errorf("the index daemon did not answer within %s, and was stopped (the next query starts it again): %w", startWait, err))
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := d.schema(ctx, true); err != nil {
		return failed(err)
	}
	b, _ := json.MarshalIndent(lock{URL: d.URL, Image: image, Schema: Schema, Memory: memory, MemoryFrom: memoryFrom, Engine: processEngine,
		Restart: "no", PID: pid, Binary: bin}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "daemon.json"), b, 0o644); err != nil {
		return failed(err)
	}
	return d, nil
}

// freePort is a port on loopback nothing listens on now.
func freePort() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	_, port, err := net.SplitHostPort(l.Addr().String())
	return port, err
}

// logTail is the end of the daemon's log, for a refusal.
func logTail(path string) string {
	b, _ := os.ReadFile(path)
	if len(b) > 2000 {
		b = b[len(b)-2000:]
	}
	return strings.TrimSpace(string(b))
}

// servesStore says the process l names is a running Oxigraph that serves the store of dir. A pid daemon.json names
// may be another process's by now (a reboot, a reused pid), so a live pid is not enough: its command line must be
// `serve` with `--location <dir's store>`. Where the platform does not say what a process runs (Windows), the pid is
// taken for the daemon only while l's URL answers, so the daemon that wrote the lock is alive now; otherwise the lock
// is stale and the pid is left alone.
func servesStore(l lock, dir string) bool {
	if l.PID <= 0 || !pidAlive(l.PID) {
		return false
	}
	args, ok := processArgs(l.PID)
	return serves(args, ok, canonicalPath(filepath.Join(dir, "store")), func() bool {
		return (&Daemon{URL: l.URL}).ping(context.Background()) == nil
	})
}

// serves is servesStore's decision for a live process whose command line is args (ok: the platform could read it):
// `serve` with the store as its --location, exactly; where it could not be read, only while the lock's daemon
// answers.
func serves(args string, ok bool, store string, answers func() bool) bool {
	if !ok {
		return answers()
	}
	return strings.Contains(args, " serve ") && strings.Contains(args, " --location "+store+" ")
}

// stopPID ends pid: asked to stop, given grace, then killed. It waits up to a minute for it to be gone and reports
// whether it is.
func stopPID(pid int, grace time.Duration) bool {
	if grace > 0 {
		_ = signalStop(pid)
		for deadline := time.Now().Add(grace); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if !pidAlive(pid) || !stillOxigraph(pid) {
				return true
			}
		}
	}
	_ = killPID(pid)
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if !pidAlive(pid) || !stillOxigraph(pid) {
			return true
		}
	}
	return false
}

// stillOxigraph says pid still runs a serve command (a zombie, or a pid taken since by another program, does not).
func stillOxigraph(pid int) bool {
	args, ok := processArgs(pid)
	return !ok || strings.Contains(args, " serve ")
}

// clearProcess stops the process daemon.json names when it serves dir's store, and refuses (errNotStopped) when it
// cannot be stopped. A process of another store, or one that is gone, is left alone. It runs under the daemon lock.
func clearProcess(dir string) error {
	l, ok := readLock(dir)
	if !ok || !l.process() || !servesStore(l, dir) {
		return nil
	}
	if !stopPID(l.PID, stopGrace) {
		return fmt.Errorf("%w: the process %d still runs", errNotStopped, l.PID)
	}
	return nil
}

// awaitProcess is awaitRunning for a daemon that runs as a process: when it serves dir's store but did not answer, it
// is busy or still replaying its write-ahead log, and is given until startWait to answer. answered says it answered;
// running says it served the store when the wait began and still did when it ended.
func awaitProcess(ctx context.Context, dir string, l *lock) (answered, running bool) {
	if !servesStore(*l, dir) {
		return false, false
	}
	d := &Daemon{URL: l.URL, Dir: dir}
	fmt.Fprintf(os.Stderr, "cockpit: the index daemon runs but does not answer yet (busy, or replaying its write-ahead log); waiting up to %s\n", startWait)
	began := time.Now()
	deadline := began.Add(startWait)
	for pause := 200 * time.Millisecond; ; pause = min(2*pause, 5*time.Second) {
		if d.pingWithin(ctx, min(busyPing, max(time.Until(deadline), pingTimeout))) == nil {
			fmt.Fprintf(os.Stderr, "cockpit: the index daemon answered after %s\n", time.Since(began).Round(time.Second))
			return true, true
		}
		left := time.Until(deadline)
		if left <= 0 {
			return false, servesStore(*l, dir)
		}
		select {
		case <-ctx.Done():
			return false, true
		case <-time.After(min(pause, left)):
		}
		if !servesStore(*l, dir) {
			return false, false
		}
	}
}

// stopProcessGracefully stops the daemon's process, when it serves dir's store, with stopGrace before it is killed.
func stopProcessGracefully(dir string, l *lock) {
	if !servesStore(*l, dir) {
		return
	}
	fmt.Fprintf(os.Stderr, "cockpit: the index daemon did not answer within %s; stopping it (%s grace) and starting it again\n", startWait, stopGrace)
	stopPID(l.PID, stopGrace)
}

// optimizeProcess is optimizeStore for the process daemon: the binary's optimize on the stopped store, when its
// write-ahead log is above above, bounded by optimizeWait. A failure is reported in one line and the daemon starts
// on the store as it is.
func optimizeProcess(ctx context.Context, bin, store string, above int64) {
	wal := walSize(store)
	if wal <= above {
		return
	}
	optimizeRuns.Add(1)
	fmt.Fprintf(os.Stderr, "cockpit: flushing %.1f GB of the index store's write-ahead log before start…\n", float64(wal)/(1<<30))
	began := time.Now()
	ctx, cancel := context.WithTimeout(ctx, optimizeWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "optimize", "--location", store).CombinedOutput()
	dir := filepath.Dir(store)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cockpit: flushing the index store before start failed (%v: %s); starting it as it is\n", err, strings.TrimSpace(string(out)))
		appendFlushLog(dir, fmt.Sprintf("%s flush at start failed (pid %d): %.2f GB of write-ahead log left, started as it is: %v\n",
			time.Now().UTC().Format(time.RFC3339), os.Getpid(), float64(wal)/(1<<30), err))
		return
	}
	fmt.Fprintf(os.Stderr, "cockpit: flushed the index store's write-ahead log in %s\n", time.Since(began).Round(time.Second))
	appendFlushLog(dir, fmt.Sprintf("%s flush at start (pid %d): flushed %.2f GB of write-ahead log in %.0f s, as a process\n",
		time.Now().UTC().Format(time.RFC3339), os.Getpid(), float64(wal)/(1<<30), time.Since(began).Seconds()))
}

// restartOn starts the daemon of dir again on its store as the lock says it ran (a flush's restart): a container
// from its image, or a process from the installed binary, which must still be the lock's.
func restartOn(ctx context.Context, engine, dir string, l lock, hostPort string, above int64) (*Daemon, error) {
	if !l.process() {
		return run(ctx, engine, dir, l.Image, l.MemoryOrDefault(), l.MemoryFrom, hostPort, above)
	}
	bin, err := installedBinary(l.Image)
	if err != nil {
		return nil, err
	}
	return runProcess(ctx, config.Execution{}.EngineOrDefault(), dir, bin, l.Image, l.MemoryOrDefault(), l.MemoryFrom, hostPort, above)
}

// errNoEngine is a configuration whose daemon has nothing to run: no image, and no binary pinned for this platform.
var errNoEngine = errors.New("no Oxigraph to start")
