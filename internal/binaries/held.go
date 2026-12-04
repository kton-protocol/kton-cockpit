package binaries

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"
)

// memory keeps the opened union for as long as the process runs: the MCP server answers many calls
// and, without it, opens every registry again for each one.
//
// Noticing a change (ADR-012, "Open"): before every answer it stamps the registries the union is
// built from — every file's path, size and modification time, read with stat and never opened, so
// nothing here learns the store's layout (SPEC §12.3). An unchanged stamp means the held union is
// still what the registries say. A write in this process, a pull, a check-in elsewhere all change a
// file, so none of them needs to tell the index anything.
//
// A changed stamp where only the nekton registries moved is brought up to date by the kernel's
// Registry.Refresh, which reads what was appended since and answers exactly as a fresh open of the
// same bytes would (kton v0.5.4). Anything else — a plankton registry that moved (plankton has no
// Refresh), a nekton registry that appeared or went away, a store rewritten before the point the
// union read it to (registry.ErrNeedsReopen), any other error — opens the union again, from the
// substrate, exactly as "none" does.
//
// Refresh changes the held union in place and is not safe against readers of it, so every answer
// reads the held union under its entry's read lock (memReader) and a refresh takes it alone.
//
// It holds no trust: a tier is applied from the calling repository's configuration at answer
// time, so a configuration change needs nothing from here.
type memory struct {
	mu   sync.Mutex
	held map[string]*heldEntry // by repository and federation sources
}

type heldEntry struct {
	// rw is held shared by every answer reading union and alone by a refresh of it.
	rw sync.RWMutex
	// The fields below change only under rw held alone.
	stamp  string // of every registry the union was opened from, as it was before it was read
	pstamp string // of the plankton registries alone
	ndirs  []string
	union  *Union
	opened time.Time
	// retired: replaced by a union opened again. Whoever holds it reads it to the end of the answer;
	// nobody refreshes it.
	retired atomic.Bool
}

// mem is the process's one memory index.
var mem = &memory{held: map[string]*heldEntry{}}

// heldOpens and heldRefreshes count the unions the memory index opened and refreshed (for tests).
var heldOpens, heldRefreshes atomic.Int64

// memOpener is the Opener for one call. It remembers which held union it answered with, so the answer
// can say so, and holds that union's read lock while one of the call's answers reads it (hold).
type memOpener struct {
	m      *memory
	mu     sync.Mutex
	used   *heldEntry
	kept   bool
	depth  int        // answers in progress (hold)
	locked *heldEntry // the entry whose read lock they hold
}

func (o *memOpener) Open(ctx context.Context, cfg *config.Config) (*Union, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	// The lock an answer already holds is let go first: the same goroutine taking a read lock it holds
	// waits behind a refresh waiting for it.
	if o.locked != nil {
		o.locked.rw.RUnlock()
		o.locked = nil
	}
	e, kept, err := o.m.open(ctx, cfg)
	if err != nil {
		return nil, err
	}
	o.used, o.kept = e, kept
	if o.depth > 0 {
		o.locked = e
	} else {
		e.rw.RUnlock() // read outside an answer (not through memReader): nothing to hold it for
	}
	return e.union, nil
}

// hold marks an answer in progress until the returned function is called: the union this call
// opened is read-locked for it, so no refresh changes it underneath. The first answer of a call
// takes the lock in Open.
func (o *memOpener) hold() func() {
	o.mu.Lock()
	o.depth++
	if o.depth == 1 && o.used != nil && o.locked == nil {
		o.used.rw.RLock()
		o.locked = o.used
	}
	o.mu.Unlock()
	return func() {
		o.mu.Lock()
		o.depth--
		if o.depth == 0 && o.locked != nil {
			o.locked.rw.RUnlock()
			o.locked = nil
		}
		o.mu.Unlock()
	}
}

// open answers the held union for cfg, read-locked, and whether it was kept unchanged.
func (m *memory) open(ctx context.Context, cfg *config.Config) (*heldEntry, bool, error) {
	inputs, err := Inputs(ctx, cfg)
	if err != nil {
		return nil, false, err
	}
	pstamp, err := stampOf(inputs, true, false)
	if err != nil {
		return nil, false, err
	}
	nstamp, err := stampOf(inputs, false, true)
	if err != nil {
		return nil, false, err
	}
	stamp := pstamp + " " + nstamp
	srcs, _ := json.Marshal(cfg.Raw.Federation.Sources)
	key := cfg.RepoRoot + "\x00" + string(srcs)

	for {
		m.mu.Lock()
		e := m.held[key]
		m.mu.Unlock()
		if e == nil {
			break
		}
		e.rw.RLock()
		if !e.retired.Load() && e.stamp == stamp {
			return e, true, nil
		}
		e.rw.RUnlock()

		e.rw.Lock()
		if e.retired.Load() {
			e.rw.Unlock()
			continue // another call replaced it meanwhile
		}
		if e.stamp != stamp && !e.refresh(cfg, inputs, stamp, pstamp) {
			e.retired.Store(true)
			m.mu.Lock()
			if m.held[key] == e {
				delete(m.held, key)
			}
			m.mu.Unlock()
			e.rw.Unlock()
			break
		}
		e.rw.Unlock()
		e.rw.RLock()
		if e.retired.Load() {
			e.rw.RUnlock()
			continue
		}
		return e, false, nil
	}

	u, err := OpenUnion(ctx, cfg)
	if err != nil {
		m.mu.Lock()
		delete(m.held, key)
		m.mu.Unlock()
		return nil, false, err
	}
	heldOpens.Add(1)
	// The union is held under the stamp taken BEFORE opening. A write landing in between then
	// leaves a stamp older than what was opened, and the next call reads again; holding the later
	// stamp could keep a union that misses that write. Opening a registry can itself write to it
	// (the kernel persists its numbering), which costs one more read, never a stale answer.
	e := &heldEntry{stamp: stamp, pstamp: pstamp, ndirs: nektonDirs(inputs), union: u, opened: time.Now().UTC()}
	e.rw.RLock()
	m.mu.Lock()
	if old := m.held[key]; old != nil {
		// Another call opened one too; this one is newer. The other stays readable for whoever holds
		// it and is never refreshed.
		old.retired.Store(true)
	}
	m.held[key] = e
	m.mu.Unlock()
	return e, false, nil
}

// refresh brings e's union up to the registries as stamped, with e.rw held alone, when only its
// nekton registries moved and the kernel can read what was appended to them. It says whether it did:
// false leaves the union as it was, for the caller to open again.
func (e *heldEntry) refresh(cfg *config.Config, inputs []Input, stamp, pstamp string) bool {
	if e.pstamp != pstamp || !slices.Equal(e.ndirs, nektonDirs(inputs)) {
		return false
	}
	federated := len(cfg.Raw.Federation.Sources) > 0
	if federated {
		// As OpenUnion: a pull, which resets a clone and rewrites its store files, waits.
		unlock, err := readSources(cfg)
		if err != nil {
			return false
		}
		defer unlock()
	}
	n := e.union.Nekton
	if _, err := n.Refresh(); err != nil {
		// registry.ErrNeedsReopen: a store changed before the point it was read to. Any other error is
		// answered as an open would answer it.
		return false
	}
	// What OpenUnion refuses, a refreshed union refuses too: the open again names the source.
	if federated && whole(nil, n, func() (raw []nregistry.Record) {
		for _, d := range e.ndirs {
			if r, err := OpenNektonSource(d); err == nil {
				raw = append(raw, r.RawRecords()...)
			}
		}
		return raw
	}) != nil {
		return false
	}
	heldRefreshes.Add(1)
	e.stamp = stamp
	return true
}

// nektonDirs are the nekton registries of inputs that exist: those a union is opened over.
func nektonDirs(inputs []Input) []string {
	var out []string
	for _, in := range inputs {
		if Exists(in.NektonDir) {
			out = append(out, in.NektonDir)
		}
	}
	return out
}

// ForgetHeld drops every union held for the repository at root.
func ForgetHeld(root string) {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	for k := range mem.held {
		if strings.HasPrefix(k, root+"\x00") {
			delete(mem.held, k)
		}
	}
}

// Answered says where an answer came from (ADR-012: an answer states whether it came from a derived
// index). It is nil for "none", whose answers are read from the registries and say nothing new.
type Answered struct {
	Kind string `json:"kind"`
	// Kept is true when the union was the one held from an earlier call, unchanged since then. A union
	// refreshed for this call is not kept; Opened stays when it was opened.
	Kept   bool   `json:"kept"`
	Opened string `json:"opened,omitempty"`
	// Refused names the shared scope graphs of the oxigraph index this answer's view did not adopt, because a
	// signer in them is not one of the configuration's trusted keys (ADR-025 D2.4, D2.7): it projected its own.
	Refused []string `json:"refused,omitempty"`
}

// memReader is a Runner whose union comes from the memory index. Every answer holds the union's
// read lock while it reads (memOpener.hold).
type memReader struct {
	*Runner
	o *memOpener
}

func (r memReader) Answered() *Answered {
	r.o.mu.Lock()
	defer r.o.mu.Unlock()
	if r.o.used == nil {
		return nil
	}
	return &Answered{Kind: "memory", Kept: r.o.kept, Opened: r.o.used.opened.Format(time.RFC3339Nano)}
}

func (r memReader) Records(ctx context.Context) ([]Record, error) {
	defer r.o.hold()()
	return r.Runner.Records(ctx)
}

func (r memReader) EnvelopeFor(ctx context.Context, recordID string) (json.RawMessage, error) {
	defer r.o.hold()()
	return r.Runner.EnvelopeFor(ctx, recordID)
}

func (r memReader) Foton(ctx context.Context, id string) (*core.Foton, error) {
	defer r.o.hold()()
	return r.Runner.Foton(ctx, id)
}

func (r memReader) FotonByID(ctx context.Context, id string) (*FotonDetail, error) {
	defer r.o.hold()()
	return r.Runner.FotonByID(ctx, id)
}

func (r memReader) Producer(ctx context.Context, hash string) (*LineageResult, error) {
	defer r.o.hold()()
	return r.Runner.Producer(ctx, hash)
}

func (r memReader) Uses(ctx context.Context, hash string) (*LineageResult, error) {
	defer r.o.hold()()
	return r.Runner.Uses(ctx, hash)
}

func (r memReader) Lineage(ctx context.Context, hash string) (*LineageResult, error) {
	defer r.o.hold()()
	return r.Runner.Lineage(ctx, hash)
}

func (r memReader) Reproductions(ctx context.Context, outputHash, tier string) (*ReproductionsResult, error) {
	defer r.o.hold()()
	return r.Runner.Reproductions(ctx, outputHash, tier)
}

func (r memReader) About(ctx context.Context, subject string) ([]ClaimAxis, error) {
	defer r.o.hold()()
	return r.Runner.About(ctx, subject)
}

func (r memReader) By(ctx context.Context, axis ByAxis, value string) ([]ClaimAxis, error) {
	defer r.o.hold()()
	return r.Runner.By(ctx, axis, value)
}

func (r memReader) MaterialForFoton(ctx context.Context, fotonID string) ([]StoredMaterial, error) {
	defer r.o.hold()()
	return r.Runner.MaterialForFoton(ctx, fotonID)
}

func (r memReader) MaterialForClaim(ctx context.Context, claimID string) ([]StoredMaterial, error) {
	defer r.o.hold()()
	return r.Runner.MaterialForClaim(ctx, claimID)
}

func (r memReader) Head(ctx context.Context, scopeID string) (*ScopeHead, error) {
	defer r.o.hold()()
	return r.Runner.Head(ctx, scopeID)
}

func (r memReader) ScopeChain(ctx context.Context, scopeID string) ([]ScopeClaim, error) {
	defer r.o.hold()()
	return r.Runner.ScopeChain(ctx, scopeID)
}

func (r memReader) Seed(ctx context.Context, scopeID string) (*ScopeSeed, error) {
	defer r.o.hold()()
	return r.Runner.Seed(ctx, scopeID)
}
