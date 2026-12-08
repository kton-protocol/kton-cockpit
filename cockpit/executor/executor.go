// Package executor is where a published command runs (ADR-011, ADR-008 E4): a port with a registry,
// like cockpit/backend. The core decides WHAT runs and records it; an executor only runs it.
//
// The reference implementation ships with the cockpit: executor/container (docker or podman, the
// pinned container of ADR-003). An extension brings its own the same way a backend does — improve
// brings its run server — and is chosen by execution.executor in cockpit.config.json.
//
// The snapshot diff that finds what a run wrote stays in the core. It is the core's own evidence of
// what changed, not something an executor reports about itself.
//
// Everything here uses only public types, so a module outside this repository can implement it.
package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// Default is the executor used when the configuration names none.
const Default = "container"

// Step is one command to run, complete in itself: an executor needs nothing else from the cockpit.
type Step struct {
	// Root is the repository root, absolute. The command runs with it as its working directory.
	Root string
	// Image is what to run in, exactly as the foton will record it (oci://…@sha256:…).
	Image string
	// Engine selects the runtime within an executor (container: "docker" or "podman"). An executor
	// that has no such notion ignores it.
	Engine string
	// Network allows the command to reach the network. Off, it must not.
	Network bool
	// Hide are repository-relative directories the command must find empty, and whose changes must
	// not reach the repository: the cockpit's own trust base (keys, binaries, registries, .git).
	Hide []string
	// HideFiles are repository-relative files the command must find empty (cockpit.config.json).
	HideFiles []string
	// ReadOnly are host files or directories the command sees read-only at a path of its own, and
	// nothing it records: a licence a tool needs at run time (ADR-014). An executor that cannot
	// mount them refuses the step.
	ReadOnly []Mount
	// NoEntrypoint runs Cmd's shell directly instead of through the image's own entrypoint: a tool
	// shim runs its own command line, and an entrypoint that wraps the tool (improve's tool images
	// call nmfe themselves) would stand in front of it.
	NoEntrypoint bool
	// Paths are what the step declares, repository-relative: its input files, and, ending in "/", the
	// directories it works and writes in (its base, its output directories). An executor that does
	// not run in the repository itself places only these (host, ADR-028); one that mounts the
	// repository (container) ignores them.
	Paths []string
	// Cmd is the command line, run by a POSIX shell.
	Cmd string
	// Options is the configuration's execution.options block as written: the executor's own
	// settings, which the core does not read (a run server's address, whether it is offline).
	Options json.RawMessage
}

// Result is what one run produced.
type Result struct {
	Stdout string
	Stderr string
	// StdoutTruncated and StderrTruncated say the stream passed OutputLimit and Stdout or Stderr
	// holds only its first OutputLimit bytes. An executor reads past the limit and discards, so the
	// command never blocks on a full pipe.
	StdoutTruncated, StderrTruncated bool
	// Image is the reference the run actually used. The core pins this same value into the foton,
	// so what ran and what is recorded cannot diverge.
	Image string
	// Removed are the repository-relative paths the command deleted, for an executor that does not
	// run in the repository itself and so cannot leave the deletion where the core's diff would see
	// it. Only what the command deleted belongs here, never what was not copied back.
	Removed []string
}

// OutputLimit is how many bytes of each of stdout and stderr a run hands back. Generous for a status
// line, far too small to be a way of moving a file's contents into the answer, or of filling the
// memory of the process that runs the command.
const OutputLimit = 64 << 10

// Bounded returns the result with each stream cut to OutputLimit and flagged when it was. The core
// applies it to every executor, so one that did not cap while reading still cannot widen the answer.
func (r Result) Bounded() Result {
	if len(r.Stdout) > OutputLimit {
		r.Stdout, r.StdoutTruncated = r.Stdout[:OutputLimit], true
	}
	if len(r.Stderr) > OutputLimit {
		r.Stderr, r.StderrTruncated = r.Stderr[:OutputLimit], true
	}
	return r
}

// Capture is an io.Writer that keeps the first OutputLimit bytes and discards the rest. It never
// fails or short-writes: a command is not wrong for printing a lot, and a short write would make
// io.Copy abort the stream, or the child block on a pipe nobody drains.
type Capture struct {
	buf       bytes.Buffer
	truncated bool
}

func (c *Capture) Write(p []byte) (int, error) {
	n := len(p)
	room := OutputLimit - c.buf.Len()
	if len(p) > room {
		c.truncated = true
		p = p[:room]
	}
	c.buf.Write(p)
	return n, nil
}

// String is what was kept.
func (c *Capture) String() string { return c.buf.String() }

// Truncated reports that more than OutputLimit bytes were written.
func (c *Capture) Truncated() bool { return c.truncated }

// A Validator checks an executor's options block when the configuration is loaded, so a bad block
// is refused before anything runs. Optional.
type Validator interface {
	Validate(options json.RawMessage) error
}

// Executor runs steps. A non-zero exit is an error: a run that failed produced nothing to record.
type Executor interface {
	Run(ctx context.Context, s Step) (Result, error)
}

// An ImageFree executor runs a step without an image (ADR-028): naming it in execution.executor
// turns execution on by itself, and the configuration then names no image, since the record would
// name one nothing ran in. What it ran in is its Result.Image. Optional.
type ImageFree interface {
	NeedsNoImage() bool
}

// NeedsNoImage reports whether the executor registered under name runs without an image. An
// executor that is not registered, or does not say so, needs one.
func NeedsNoImage(name string) bool {
	e, ok := Lookup(name)
	if !ok {
		return false
	}
	f, ok := e.(ImageFree)
	return ok && f.NeedsNoImage()
}

// HostPrefix starts the reference of a run on a machine rather than in an image, host:<hostname>
// (ADR-028): it names where a command ran and pins nothing that could be started again.
const HostPrefix = "host:"

var (
	mu       sync.RWMutex
	registry = map[string]Executor{}
)

// Register makes an executor available under a name. It is meant to be called from an init
// function, and it panics on a second registration of the same name.
func Register(name string, e Executor) {
	mu.Lock()
	defer mu.Unlock()
	if name == "" {
		panic("executor: Register with an empty name")
	}
	if _, dup := registry[name]; dup {
		panic(fmt.Sprintf("executor: %q registered twice", name))
	}
	registry[name] = e
}

// Lookup returns the executor registered under name; the empty name is Default.
func Lookup(name string) (Executor, bool) {
	if name == "" {
		name = Default
	}
	mu.RLock()
	defer mu.RUnlock()
	e, ok := registry[name]
	return e, ok
}

// Names lists the registered executors, sorted.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	return slices.Sorted(maps.Keys(registry))
}

// Mount is a host path and where the command sees it.
type Mount struct {
	Host, At string
}
