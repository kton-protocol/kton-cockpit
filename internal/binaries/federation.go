package binaries

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/flock"
	nclaim "kton.dev/nekton/claim"
	nregistry "kton.dev/nekton/registry"
	pregistry "kton.dev/plankton/registry"
)

// PinnedUnion opens the union of inputs holding only the records and claims keep names: the dataset a
// query run pinned (ADR-020). Registries only grow, so the pinned ids are the state they were in when
// pinned, whatever was added since. It is the kernels' OpenUnionKeep over the inputs, read in place
// like OpenUnion, and refused like it when a source holds a record the kernel does not take.
func PinnedUnion(cfg *config.Config, inputs []Input, keep func(id string) bool) (*Union, error) {
	unlock, err := readSources(cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return openInputs(cfg, inputs, keep)
}

// Input is one registry a union is built from: the own one, or one a federation source brought.
type Input struct {
	Name string // Own, or the source's name
	source.Registry
}

// Own names the repository's own registries among the Inputs.
const Own = "(own)"

// Inputs are the registries the union of cfg is built from, in the order they are joined. A source
// is fetched into its cache first, as the union does, and refused when it holds no registry at all.
// The own registry is never refused: before the first publish there is none yet.
func Inputs(ctx context.Context, cfg *config.Config) ([]Input, error) {
	out := []Input{{Own, source.Registry{PlanktonDir: cfg.PlanktonDir, NektonDir: cfg.NektonDir}}}
	srcs := cfg.Raw.Federation.Sources
	if len(srcs) == 0 {
		return out, nil
	}
	base, err := cacheDir(cfg)
	if err != nil {
		return nil, err
	}
	// Two cockpits reading one repository — an editor and a watcher, or fifteen asks at once — read the
	// cache at once while it holds every source already: under the lock held shared, each source fetched only
	// for reading (source.ReadFetcher). Only a first clone, a branch not fetched yet or a kind that cannot tell
	// takes it exclusively, and they take turns there (a first fetch clones into the cache).
	if in, ok, err := inputsShared(ctx, cfg, base, out); err != nil || ok {
		return in, err
	}
	unlock, err := LockSources(cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if InputsExclusive != nil {
		InputsExclusive()
	}
	ctx = SourceContext(ctx, cfg)
	past := unreadOf(ctx)
	for _, s := range srcs {
		if past.has(s.Name) {
			continue // said once for this read: not fetched again
		}
		k, _ := source.Lookup(s.Kind) // validated at load
		cache := filepath.Join(base, "sources", s.Name)
		if err := os.MkdirAll(cache, 0o755); err != nil {
			return nil, err
		}
		regs, err := k.Fetch(ctx, s, cfg.RepoRoot, cache)
		if err != nil {
			if past != nil && ctx.Err() == nil { // a read cancelled is not a source unread
				past.add(s.Name, err.Error())
				continue
			}
			return nil, fmt.Errorf("federation source %s (%s): %w", s.Name, s.Kind, err)
		}
		var ins []Input
		for _, reg := range regs {
			// A source with no registry at all is a wrong path, not an empty source; every reader of
			// the union (the union itself, the index) gets the same refusal from here.
			if !Exists(reg.PlanktonDir) && !Exists(reg.NektonDir) {
				err = fmt.Errorf("there is no registry at %s or %s", reg.PlanktonDir, reg.NektonDir)
				break
			}
			ins = append(ins, Input{s.Name, reg})
		}
		if err != nil {
			if past != nil {
				past.add(s.Name, err.Error())
				continue
			}
			return nil, fmt.Errorf("source %s: %w", s.Name, err)
		}
		out = append(out, ins...)
	}
	return out, nil
}

// InputsShared and InputsExclusive, when a test sets them, are called while Inputs holds the sources' lock shared
// (every source read without a write) or exclusively (to fetch).
var InputsShared, InputsExclusive func()

// inputsShared is Inputs under the sources' lock held shared, when every source can be read from the cache as it
// is (ok). Not ok when one cannot (it needs a write, its kind cannot tell, or it fails): Inputs then fetches all of
// them under the exclusive lock as before, so what goes past a source unread and why is decided there alone.
func inputsShared(ctx context.Context, cfg *config.Config, base string, out []Input) ([]Input, bool, error) {
	if ctx.Err() != nil {
		return nil, false, nil
	}
	unlock, err := lockSources(cfg, flock.Shared)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	if InputsShared != nil {
		InputsShared()
	}
	ctx = SourceContext(ctx, cfg)
	past := unreadOf(ctx)
	for _, s := range cfg.Raw.Federation.Sources {
		if past.has(s.Name) {
			continue
		}
		k, _ := source.Lookup(s.Kind)
		rf, can := k.(source.ReadFetcher)
		if !can {
			return nil, false, nil
		}
		cache := filepath.Join(base, "sources", s.Name)
		if _, err := os.Stat(cache); err != nil {
			return nil, false, nil
		}
		regs, err := rf.FetchRead(ctx, s, cfg.RepoRoot, cache)
		if err != nil {
			return nil, false, nil
		}
		for _, reg := range regs {
			if !Exists(reg.PlanktonDir) && !Exists(reg.NektonDir) {
				return nil, false, nil
			}
			out = append(out, Input{s.Name, reg})
		}
	}
	return out, true, nil
}

// SourceUnreadable is the code an unread source is named with.
const SourceUnreadable = "source.unreadable"

// UnreadSource is a federation source a read went past because it could not be read: its branch is not on
// the remote, it holds no registry there, the remote did not answer or the fetch failed (SPEC §9.8). It is
// named in the answer, so a partial answer is never taken for a whole one.
type UnreadSource struct {
	Name   string `json:"name"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// unread is the sources one read went past, in the order they were met; each is fetched once per read.
type unread struct {
	mu   sync.Mutex
	list []UnreadSource
}

func (u *unread) has(name string) bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.ContainsFunc(u.list, func(s UnreadSource) bool { return s.Name == name })
}

func (u *unread) add(name, reason string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !slices.ContainsFunc(u.list, func(s UnreadSource) bool { return s.Name == name }) {
		// One line: git's own message runs over several, and the source is said in one.
		reason = strings.Join(strings.Fields(reason), " ")
		u.list = append(u.list, UnreadSource{Name: name, Code: SourceUnreadable, Reason: reason})
	}
}

type unreadKey struct{}

func unreadOf(ctx context.Context) *unread {
	u, _ := ctx.Value(unreadKey{}).(*unread)
	return u
}

// ReadPast returns ctx under which Inputs, and every read of the union through it, goes past a federation
// source that cannot be read instead of failing, and the function listing those sources for the answer to
// name. Only a caller that names them in what it answers asks for it: without it a source that cannot be
// read fails the read, as before. A source read but holding a record the union does not take still fails it
// (openInputs): that is a source read, and wrong, not one unread.
func ReadPast(ctx context.Context) (context.Context, func() []UnreadSource) {
	u := &unread{}
	return context.WithValue(ctx, unreadKey{}, u), func() []UnreadSource {
		u.mu.Lock()
		defer u.mu.Unlock()
		return slices.Clone(u.list)
	}
}

// Unread says whether the read under ctx went past the source name (ReadPast): what that source holds is in
// no part of the answer, the graphs its load list brought included.
func Unread(ctx context.Context, name string) bool { return unreadOf(ctx).has(name) }

// LockSources holds the sources' cache for a writer until the returned function is called: a fetch, or a
// pull, which resets a clone and rewrites its store files. A union read holds it shared (readSources) while
// the kernels open the clones in place, so a read never sees a store half rewritten.
func LockSources(cfg *config.Config) (func(), error) { return lockSources(cfg, flock.Lock) }

func readSources(cfg *config.Config) (func(), error) {
	unlock, err := lockSources(cfg, flock.Shared)
	if err == nil && SourcesHeld != nil {
		SourcesHeld()
	}
	return unlock, err
}

// ReadSources holds the sources' cache for a reader until the returned function is called: any reader that
// opens the clones in place (the feed, UnionResolves) holds it shared, so a pull's reset never shows it a store
// half rewritten (kton-review, follow-up on #328).
func ReadSources(cfg *config.Config) (func(), error) { return readSources(cfg) }

// SourcesHeld, when set, is called each time a reader has taken the sources shared: a test's hook, so a test can
// hold a reader inside and see a pull wait (as UnionResolveReads counts for a test).
var SourcesHeld func()

func lockSources(cfg *config.Config, lock func(string) (func(), error)) (func(), error) {
	base, err := cacheDir(cfg)
	if err != nil {
		return nil, err
	}
	unlock, err := lock(filepath.Join(base, "fetch.lock"))
	if err != nil {
		return nil, fmt.Errorf("locking the source cache: %w", err)
	}
	return unlock, nil
}

// unionOpening is called while OpenUnion holds the sources shared (a test's hook).
var unionOpening = func() {}

// cacheDir is outside the repository: what a source fetched is derived, and a repository holds nothing
// the cockpit derived on its own.
func cacheDir(cfg *config.Config) (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	h := sha256.Sum256([]byte(cfg.RepoRoot))
	d := filepath.Join(root, "kton-cockpit", hex.EncodeToString(h[:8]))
	return d, os.MkdirAll(d, 0o755)
}

// Union is the read side, opened: this repository's own registries, or — when the configuration names
// federated sources — the union of them and every source's, as the kernels opened them. Reads only — a
// write goes to the own registry, never to a union.
type Union struct {
	Plankton *pregistry.Registry
	Nekton   *nregistry.Registry
}

// An Opener opens the union a configuration reads from. Fresh opens it from the registries every
// time; a derived index (internal/index) keeps what it opened as long as nothing it was opened from
// has changed. Every Opener must answer as Fresh would.
type Opener interface {
	Open(ctx context.Context, cfg *config.Config) (*Union, error)
}

// OpenerFunc is a function as an Opener.
type OpenerFunc func(ctx context.Context, cfg *config.Config) (*Union, error)

func (f OpenerFunc) Open(ctx context.Context, cfg *config.Config) (*Union, error) { return f(ctx, cfg) }

// Fresh opens the union from the registries, holding nothing afterwards.
var Fresh Opener = OpenerFunc(OpenUnion)

// OpenUnion opens what a read goes to: the own registries, or, with federated sources, the kernels' union
// of the own registries and every source's (OpenUnion of their directories), read in place and joined by
// record id. Nothing is copied, so a record written a moment ago is in the next union opened.
//
// The kernels open every directory of a union read-only: nothing is numbered on disk or created, in a
// source or in the own registry. Every record entering the union passes the kernel's checks on the
// way in (plankton: Add's own CheckAdmissible; nekton: the admission and chain checks Add runs); a
// source that holds one the union does not take is named, not skipped — a partial union must not pass
// for a whole one. Trust does not widen: the configured tiers stay the ceiling for every answer.
func OpenUnion(ctx context.Context, cfg *config.Config) (*Union, error) {
	UnionOpens.Add(1)
	if len(cfg.Raw.Federation.Sources) == 0 {
		if !HasStore(cfg.PlanktonDir) || !HasStore(cfg.NektonDir) {
			// A read creates no store: the kernels' Open makes a missing registry (and writes its
			// objects/.format), so an own registry that is not there yet (a clone that never stored a
			// record: git keeps no empty folder) is read as the sources are, absent as empty.
			return openInputs(cfg, []Input{{Own, source.Registry{PlanktonDir: cfg.PlanktonDir, NektonDir: cfg.NektonDir}}}, nil)
		}
		preg, err := pregistry.Open(cfg.PlanktonDir)
		if err != nil {
			return nil, fmt.Errorf("opening the plankton registry: %w", err)
		}
		nreg, err := nregistry.Open(cfg.NektonDir)
		if err != nil {
			return nil, fmt.Errorf("opening the nekton registry: %w", err)
		}
		return &Union{Plankton: preg, Nekton: nreg}, nil
	}
	inputs, err := Inputs(ctx, cfg)
	if err != nil {
		return nil, err
	}
	unlock, err := readSources(cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	unionOpening()
	return openInputs(cfg, inputs, nil)
}

// openInputs opens the kernels' union of inputs, holding only what keep names when it is given
// (OpenUnionKeep), and refuses it when it is not every record the inputs' stores hold.
func openInputs(cfg *config.Config, inputs []Input, keep func(id string) bool) (*Union, error) {
	var pdirs, ndirs []string
	for _, in := range inputs {
		if Exists(in.PlanktonDir) {
			pdirs = append(pdirs, in.PlanktonDir)
		}
		if Exists(in.NektonDir) {
			ndirs = append(ndirs, in.NektonDir)
		}
	}
	if len(ndirs) == 0 {
		// The kernel's nekton union needs one directory; no input holds claims yet (the own registry
		// before its first say, sources of fotons only), so it reads an empty one.
		base, err := cacheDir(cfg)
		if err != nil {
			return nil, err
		}
		empty := filepath.Join(base, "no-claims")
		if err := os.MkdirAll(empty, 0o755); err != nil {
			return nil, err
		}
		ndirs = []string{empty}
	}
	u := &Union{}
	var err error
	if keep == nil {
		u.Plankton, err = pregistry.OpenUnion(pdirs...)
	} else {
		u.Plankton, err = pregistry.OpenUnionKeep(keep, pdirs...)
	}
	if err != nil {
		return nil, fmt.Errorf("opening the plankton union: %w", err)
	}
	if keep == nil {
		u.Nekton, err = nregistry.OpenUnion(ndirs...)
	} else {
		u.Nekton, err = nregistry.OpenUnionKeep(keep, ndirs...)
	}
	if err != nil {
		return nil, fmt.Errorf("opening the nekton union: %w", err)
	}
	if err := whole(u.Plankton, u.Nekton, func() (raw []nregistry.Record) {
		for _, d := range ndirs {
			if n, err := OpenNektonSource(d); err == nil {
				raw = append(raw, n.RawRecords()...)
			}
		}
		return raw
	}); err != nil {
		// The kernels count what they left out of a union, not where it was; each input alone, as the
		// kernel reads it, names the one that holds it.
		for _, in := range inputs {
			p, _ := OpenPlanktonSource(in.PlanktonDir)
			n, _ := OpenNektonSource(in.NektonDir)
			var raw func() []nregistry.Record
			if n != nil {
				raw = n.RawRecords
			}
			if err := whole(p, n, raw); err != nil {
				return nil, fmt.Errorf("source %s: %w", in.Name, err)
			}
		}
		return nil, fmt.Errorf("the union of the sources: %w", err)
	}
	return u, nil
}

// whole says why p and n, as the kernels opened them, are not every record their stores hold. A nil
// registry is no layer; raw gives every line of the stores n was opened from.
func whole(p *pregistry.Registry, n *nregistry.Registry, raw func() []nregistry.Record) error {
	if p != nil {
		if d := p.Degraded(); d > 0 {
			return fmt.Errorf("its plankton registry skipped %d record(s) on load", d)
		}
		// The read path indexes a record Add would refuse (one that is not a foton); Add's own check
		// says which.
		for _, rec := range p.Records(0) {
			if err := pregistry.CheckAdmissible(rec.Envelope); err != nil {
				return fmt.Errorf("plankton %s: %w", rec.FotonID, err)
			}
		}
	}
	if n != nil {
		// A store line that does not parse (half a line, a torn write) is in neither the records nor
		// Dropped: the union would look whole without it (kton-review F2 on #200; kton v0.4.2).
		if u := n.Unreadable(); u > 0 {
			return fmt.Errorf("its nekton store has %d line(s) that do not parse: this read is incomplete", u)
		}
		// Dropped counts the lines the kernel refused (kton-review F1 on #198) and every line of a claim
		// still waiting for its seed or prev; Deferred counts the waiting claims, not their lines. A claim
		// held by two sources, or co-signed, waits on two lines, so only when more is dropped than
		// waits are the waiting lines counted: a signed line whose envelope derives (never its stored
		// id, which a planted line could fake) a claim the kernel holds waiting.
		if d := n.Dropped() - n.Deferred(); d > 0 {
			waiting := 0
			for _, rec := range raw() {
				if !rec.Envelope.HasSignature() {
					continue
				}
				if _, payload, err := nclaim.ParseEnvelope(rec.Envelope); err == nil {
					if _, _, ok := n.DeferredClaim(nclaim.ClaimID(payload)); ok {
						waiting++
					}
				}
			}
			if d := n.Dropped() - waiting; d > 0 {
				return fmt.Errorf("its nekton store has %d line(s) the kernel refused to read", d)
			}
		}
	}
	return nil
}

type heldUnion struct {
	u       *Union
	sources string // the federation sources it was opened from
}

func (r *Runner) read(ctx context.Context) (*Union, error) {
	srcs, _ := json.Marshal(r.cfg.Raw.Federation.Sources)
	if r.held != nil && r.held.sources == string(srcs) {
		return r.held.u, nil
	}
	u, err := r.opener.Open(ctx, r.cfg)
	if err != nil {
		return nil, err
	}
	r.held = &heldUnion{u, string(srcs)}
	return u, nil
}

// wrote drops the union and the own registries after a write to the own registry: the next read
// opens them again.
func (r *Runner) wrote() { r.held, r.ownP, r.ownN, r.ownClaims, r.writeReg = nil, nil, nil, nil, nil }

// Reading a registry the cockpit does not own must not change it. The kernel's Open is the writer's:
// it numbers the store and persists that (.seq, a fresh epoch), and creates a directory that is not
// there, so a read would write into a federation source and a mistyped path would become an empty
// registry. A source is read with the kernel's read-only open (OpenUnion), which numbers in memory only
// and never creates anything. (kton-review W1 on PR #10.)

// HasStore says a registry folder holds a store (its objects/). A read checks this, not the folder: a
// folder without objects/ (a stray file in it, a copy made without git) would still be made a store by
// the kernels' Open (kton-review F1 on #563).
func HasStore(dir string) bool { return Exists(filepath.Join(dir, "objects")) }

// OpenPlanktonSource opens a plankton registry read-only. A directory that is not there is
// os.ErrNotExist: an empty layer, not one to create.
func OpenPlanktonSource(dir string) (*pregistry.Registry, error) {
	if !Exists(dir) {
		return nil, fmt.Errorf("%s: %w", dir, os.ErrNotExist)
	}
	return pregistry.OpenUnion(dir)
}

// A registry opened only for its material is kept for the process, by directory, under the position
// it was opened at (its Stat: its numbering and a stat of every object file, no record opened). A process that answers many calls — the MCP server, a held Cockpit — opens each source
// once until it moves, instead of every source on every question about a foton. A read-only
// registry is never changed after Open, so the one kept can be read by several calls at once.
var heldSources = struct {
	sync.Mutex
	m map[string]heldSource
}{m: map[string]heldSource{}}

type heldSource struct {
	pos Stat
	reg *pregistry.Registry
}

func heldPlanktonSource(dir string) (*pregistry.Registry, error) {
	pos, err := ReadStat(dir)
	if err != nil {
		return OpenPlanktonSource(dir)
	}
	heldSources.Lock()
	h, ok := heldSources.m[dir]
	heldSources.Unlock()
	if ok && h.pos == pos && !pos.Racy {
		return h.reg, nil
	}
	reg, err := OpenPlanktonSource(dir)
	if err != nil {
		return nil, err
	}
	heldSources.Lock()
	// Kept under the position read BEFORE opening: a write landing in between leaves a position
	// older than what was opened, and the next call opens again (as the held union does).
	heldSources.m[dir] = heldSource{pos, reg}
	heldSources.Unlock()
	return reg, nil
}

// OpenNektonSource opens a nekton registry read-only, as OpenPlanktonSource does.
func OpenNektonSource(dir string) (*nregistry.Registry, error) {
	if !Exists(dir) {
		return nil, fmt.Errorf("%s: %w", dir, os.ErrNotExist)
	}
	return nregistry.OpenUnion(dir)
}

// Exists says whether dir is a directory.
func Exists(dir string) bool {
	fi, err := os.Stat(dir)
	return err == nil && fi.IsDir()
}

// ClaimSources maps each claim the inputs hold, by its lower-case hex, to the names of the inputs that
// hold it ("own" for the repository's own registry), in the order the inputs are joined: which source
// a scope's seed came from (ADR-018, section 3). Both query engines ask it, so they name the same.
func ClaimSources(inputs []Input) (map[string][]string, error) {
	out := map[string][]string{}
	for _, in := range inputs {
		n, err := OpenNektonSource(in.NektonDir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", in.Name, err)
		}
		name := in.Name
		if name == Own {
			name = "own"
		}
		for _, rec := range n.RawRecords() {
			h := strings.ToLower(strings.TrimPrefix(rec.ClaimID, "sha256:"))
			if l := out[h]; len(l) == 0 || l[len(l)-1] != name {
				out[h] = append(l, name)
			}
		}
	}
	return out, nil
}
