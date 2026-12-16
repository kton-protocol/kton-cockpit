package oxigraph

// containers.go: every container of the cockpit's for an index on this engine's host, what each is, and removing
// the leftovers (`cockpit index ls`, `cockpit index prune`; MH 16.12.). Nothing stops a daemon nobody uses: a
// scratch index directory (COCKPIT_INDEX_DIR), a deleted HOME or a killed test keeps its container until someone
// removes it by hand. Which container belongs to what is read from what the cockpit leaves anyway: the container's
// store label and /data mount, the index directory's store.id and daemon.json, and busy.lock's time (touched at the
// end of every request, idleflush.go).
//
// The containers are derived state: removing one loses nothing, the next query that needs its store starts another.
// Prune removes containers only, never an index directory, and only by their full name, never by the engine's
// own prune.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// startingMargin is how much longer than startWait a container a start created, which daemon.json does not name yet,
// is taken to be starting (its schema check, writing daemon.json) rather than left by a start that died.
const startingMargin = 5 * time.Minute

// IdleAfter is how long a running daemon may go unused before `index ls` calls it idle.
const IdleAfter = time.Hour

// The verdicts of a container (Container.Verdict). The three leftover ones are what prune removes; idle ones go only
// with prune's --idle.
const (
	VerdictCurrent       = "current"
	VerdictStarting      = "starting"
	VerdictOptimize      = "optimize"
	VerdictStopped       = "stopped"
	VerdictUnknown       = "unknown: its index directory cannot be read"
	VerdictDirGone       = "leftover: dir gone"
	VerdictStoreIDDiffer = "leftover: store.id differs"
	VerdictNamesAnother  = "leftover: daemon.json names another"
)

// Container is one container of the cockpit's for an index, as `cockpit index ls` lists it.
type Container struct {
	Name  string `json:"name"`
	State string `json:"state"` // as the engine says it: running, exited, created, ...
	// Since is when the engine last started it.
	Since time.Time `json:"since,omitzero"`
	// Store is its kton.index.store label: the id of the store it was started on; empty for an older cockpit's.
	Store string `json:"store,omitempty"`
	// Test says it was started by a go test (the kton.test label).
	Test bool `json:"test"`
	// Dir is the index directory: its /data mount's source less /store; empty when it mounts nothing there.
	Dir       string `json:"dir,omitempty"`
	DirExists bool   `json:"dirExists"`
	// StoreIDMatches says the directory's store.id names the store its label does (an unlabelled one: true).
	StoreIDMatches bool `json:"storeIdMatches"`
	// DaemonJSON is the container the directory's daemon.json names, empty when there is none.
	DaemonJSON      string `json:"daemonJson,omitempty"`
	DaemonJSONNames bool   `json:"daemonJsonNamesIt"`
	// LastUse is the later of busy.lock's time (the end of the last request) and Since.
	LastUse time.Time `json:"lastUse,omitzero"`
	// Own says Dir is the index directory of this cockpit (Dir(), however spelled).
	Own      bool   `json:"own"`
	Verdict  string `json:"verdict"`
	Leftover bool   `json:"leftover"`
	// IdleHours is how long it has gone unused, in whole hours, for a running one.
	IdleHours int `json:"idleHours,omitempty"`
}

// DirPath is the index directory Dir names, without making it.
func DirPath() (string, error) {
	if d := os.Getenv("COCKPIT_INDEX_DIR"); d != "" {
		return d, nil
	}
	return machineDir()
}

// inspectFormat is what Containers asks the engine of each container, one tab-separated line.
const inspectFormat = "{{.Name}}\t{{.State.Status}}\t{{.State.StartedAt}}\t{{index .Config.Labels \"" + StoreLabel + "\"}}\t" +
	"{{index .Config.Labels \"kton.test\"}}\t{{range .Mounts}}{{if eq .Destination \"/data\"}}{{.Source}}{{end}}{{end}}"

// Containers lists every container of the cockpit's for an index on engine's host (named with containerPrefix, the
// whole prefix), each with its verdict at now; own is this cockpit's index directory ("" for none). It reads only:
// it creates, changes and removes nothing, in the engine or in any index directory.
func Containers(ctx context.Context, engine, own string, now time.Time) ([]Container, error) {
	out, err := exec.CommandContext(ctx, engine, "ps", "-a", "--filter", "name="+containerPrefix, "--format", "{{.Names}}").Output()
	if err != nil {
		return nil, fmt.Errorf("listing the index containers: %w", err)
	}
	var names []string
	for _, n := range strings.Fields(string(out)) {
		if strings.HasPrefix(n, containerPrefix) { // the engine's filter matches anywhere in the name
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return []Container{}, nil
	}
	// One gone between the list and this is left out; the others are read all the same.
	out, _ = exec.CommandContext(ctx, engine, append([]string{"inspect", "--format", inspectFormat}, names...)...).Output()
	list := []Container{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 6 || !strings.HasPrefix(strings.TrimPrefix(f[0], "/"), containerPrefix) {
			continue
		}
		list = append(list, classify(f, own, now))
	}
	return list, nil
}

// noValue is what the engine's template says of a label a container does not carry.
func noValue(s string) string {
	if s == "<no value>" {
		return ""
	}
	return s
}

// classify is one container from its inspect line (name, state, started, store label, test label, /data source).
func classify(f []string, own string, now time.Time) Container {
	c := Container{Name: strings.TrimPrefix(f[0], "/"), State: f[1], Store: noValue(f[3]), Test: noValue(f[4]) == "1"}
	if t, err := time.Parse(time.RFC3339Nano, f[2]); err == nil && t.Year() > 1 {
		c.Since = t
	}
	if src := f[5]; src != "" {
		c.Dir = filepath.Dir(filepath.Clean(src))
	}
	c.Own = c.Dir != "" && own != "" && sameDir(c.Dir, own)
	c.LastUse = c.Since
	c.Verdict, c.Leftover = verdict(&c, now)
	return c
}

// verdict reads c's index directory into c and says what c is. A directory that cannot be read is no leftover: only
// one that is not there, or that says the container is not its daemon, is.
func verdict(c *Container, now time.Time) (string, bool) {
	if c.Dir == "" {
		return VerdictDirGone, true
	}
	if _, err := os.Stat(c.Dir); errors.Is(err, fs.ErrNotExist) {
		return VerdictDirGone, true
	} else if err != nil {
		return VerdictUnknown, false
	}
	c.DirExists = true
	if fi, err := os.Stat(busyLock(c.Dir)); err == nil && fi.ModTime().After(c.LastUse) {
		c.LastUse = fi.ModTime()
	}
	b, err := os.ReadFile(filepath.Join(c.Dir, StoreIDFile))
	var id string
	switch {
	case err == nil:
		id, _, _ = strings.Cut(strings.TrimRight(string(b), "\r\n"), "\t")
		id = strings.TrimSpace(id)
	case errors.Is(err, fs.ErrNotExist):
		id = "path:" + canonicalPath(c.Dir) // what storeID names a store whose directory it could not write
	default:
		return VerdictUnknown, false
	}
	c.StoreIDMatches = c.Store == "" || c.Store == id
	b, err = os.ReadFile(filepath.Join(c.Dir, "daemon.json"))
	if err == nil {
		var l lock
		if json.Unmarshal(b, &l) == nil {
			c.DaemonJSON = l.Container
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return VerdictUnknown, false
	}
	c.DaemonJSONNames = c.DaemonJSON == c.Name
	running := c.State == "running"
	switch {
	case !c.StoreIDMatches:
		return VerdictStoreIDDiffer, true
	case running && strings.HasSuffix(c.Name, "-optimize"):
		return VerdictOptimize, false // a start's one-off on the stopped store; removed when it ends (--rm)
	case !c.DaemonJSONNames && running && c.Store != "" && c.Name == nameFor(c.Store) && now.Sub(c.Since) < startWait+startingMargin:
		// A start writes daemon.json only once its daemon answers, within startWait; one past that died before.
		return VerdictStarting, false
	case !c.DaemonJSONNames:
		return VerdictNamesAnother, true
	case !running:
		return VerdictStopped, false
	}
	if idle := now.Sub(c.LastUse); !c.LastUse.IsZero() && idle >= IdleAfter {
		c.IdleHours = int(idle / time.Hour)
		return fmt.Sprintf("idle %dh", c.IdleHours), false
	}
	return VerdictCurrent, false
}

// nameFor is the name containerName gives the daemon of the store with id.
func nameFor(id string) string {
	h := sha256.Sum256([]byte(id))
	return containerPrefix + hex.EncodeToString(h[:6])
}

// Pruned is what prune did with one container.
type Pruned struct {
	Container
	// Why is the reason it was chosen: its leftover verdict, or "idle <N>h" (--idle).
	Why string `json:"why"`
	// Removed says it was removed; false for a dry run and for one skipped (Skipped says why).
	Removed bool   `json:"removed"`
	Skipped string `json:"skipped,omitempty"`
}

// Prune removes, with the engine's `rm -f` by name, the containers Containers calls leftovers and, when idle is
// above 0, the running ones unused for at least idle, but never one whose index directory is own unless it is a
// leftover. before is called with each before it is acted on. A dry run removes nothing. A container whose index
// directory is there is removed only while its daemon lock is free (no start or flush on it), after its verdict is
// read again under it; an idle one only while no request is in flight (busy.lock), and its daemon.json, which names
// it, goes with it as `cockpit index stop` does. No index directory is removed.
func Prune(ctx context.Context, engine, own string, idle time.Duration, dryRun bool, before func(Pruned)) ([]Pruned, error) {
	now := time.Now()
	list, err := Containers(ctx, engine, own, now)
	if err != nil {
		return nil, err
	}
	out := []Pruned{}
	for _, c := range list {
		p := Pruned{Container: c, Why: chosen(c, idle)}
		if p.Why == "" {
			continue
		}
		if before != nil {
			before(p)
		}
		if !dryRun {
			p.Removed, p.Skipped = remove(ctx, engine, own, idle, c)
		}
		out = append(out, p)
	}
	return out, nil
}

// chosen is why prune takes c, "" when it does not.
func chosen(c Container, idle time.Duration) string {
	if c.Leftover {
		return c.Verdict
	}
	if idle > 0 && !c.Own && c.State == "running" && c.DaemonJSONNames && !c.LastUse.IsZero() && time.Since(c.LastUse) >= idle {
		return fmt.Sprintf("idle %dh", int(time.Since(c.LastUse)/time.Hour))
	}
	return ""
}

// remove removes c, re-reading its verdict under its directory's locks when it has one.
func remove(ctx context.Context, engine, own string, idle time.Duration, c Container) (bool, string) {
	if c.DirExists {
		unlock, held, err := flock.TryLock(filepath.Join(c.Dir, "daemon.lock"))
		if err != nil {
			return false, fmt.Sprintf("its daemon lock cannot be taken: %v", err)
		}
		if held {
			return false, "a start or flush holds its daemon lock"
		}
		defer unlock()
		if !c.Leftover {
			done, held, err := flock.TryLock(busyLock(c.Dir))
			if err != nil || held {
				return false, "a request to it is in flight"
			}
			defer done()
		}
		// Read again under the lock: a start may have written daemon.json since.
		f := []string{c.Name, c.State, c.Since.Format(time.RFC3339Nano), c.Store, "", filepath.Join(c.Dir, "store")}
		if again := classify(f, own, time.Now()); chosen(again, idle) == "" {
			return false, "no longer a leftover: " + again.Verdict
		}
	}
	if out, err := exec.CommandContext(ctx, engine, "rm", "-f", c.Name).CombinedOutput(); err != nil {
		return false, fmt.Sprintf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	if !c.Leftover && c.DirExists {
		if l, ok := readLock(c.Dir); ok && l.Container == c.Name {
			_ = os.Remove(filepath.Join(c.Dir, "daemon.json"))
		}
	}
	return true, ""
}
