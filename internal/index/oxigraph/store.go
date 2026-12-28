package oxigraph

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"

	"kton.dev/nekton/nanopub"
	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"
	"kton.dev/plankton/rdf"
	pregistry "kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// The store holds every record once, in the kernel's own graphs (project.go), whichever
// repositories read it, and one attribution graph per key that verifies it. Trust is never stored:
// a query picks the attribution of the keys its configuration trusts.
//
// The graph urn:kton:index says what is in the store, per registry directory:
//   - <urn:kton:reg:<id>> urn:kton:holds <record graph>, for every record of that registry;
//   - <record graph> urn:kton:layer "plankton"|"nekton";
//   - <urn:kton:reg:<id>> urn:kton:attests <attribution graph>, for every signature of a key it was
//     attributed under that verifies in its own copy of the record (another registry's copy may
//     carry other signatures); <attribution graph> urn:kton:of <record graph> ; urn:kton:keyid "<keyid>";
//   - the registry's urn:kton:key (every public key it was attributed under), urn:kton:cursor (the
//     last position read with Records) and urn:kton:position (kton#233, read before the records),
//     replaced together last: a registry whose position differs is stale and is read again.
//
// ADR-022 adds, per registry, what arrived and what its kernel said of each chain (chainview.go):
// urn:kton:arrivals (the registry's own counter, replaced with the mark), urn:kton:generation, and
// <urn:kton:reg:<id>> urn:kton:resolves|defers <claim>.
//
// A registry is brought up to date before a query that reads it. Its position equal: nothing to do.
// Otherwise it is opened and Records(cursor) applied, or Records(0) when its epoch changed, when
// objects changed but nothing was numbered (records a git merge brought), or when the query trusts
// a key the registry was not attributed under yet.

const (
	indexGraph = "urn:kton:index"
	kNS        = "urn:kton:"
)

// prepared is the dataset of one query: its graphs, and how the registries behind them were read.
type prepared struct {
	// def and named are the kernel's projection (records once, claims as nanopublications); claims
	// is the default graph of the query projection (ADR-013): the records and the claims as nodes.
	def, named, claims []string
	// scopes are the view's claim graphs, one per scope and one for the unscoped claims (ADR-018): the
	// named graphs of a claims-dataset query, beside the repository's loaded graphs.
	scopes     []string
	graphs     []ClaimGraph // what the scope graphs are, for the answer
	slot       string       // the view: one per set of registries, trusted keys and templates
	registries int
	kept       bool
	swept      *SweepReport
	// release lets go of the view once the query that reads it is done; superseded is the view the
	// repository read through before this one, "" when the same (superseded.go). done does both.
	release    func()
	superseded string
	// epoch is the store's epoch the view was found or built in (epoch.go), "" for none: a query that reads the
	// view is answered only while the store still has it (FreeIn), so a rebuild that empties the store under the
	// query refuses it rather than answering from what was left.
	epoch string
	// pending says this build let a shared graph go that no reader lists any more: done empties it once no query
	// reads it (shared.go, dropPending).
	pending bool
	// refused are the shared graphs this build did not adopt: a signer in them is not one of its trusted keys
	// (ADR-025 D2.4); it built its own instead.
	refused []string
}

// afterViewWritten runs after each patch or whole assembly of a build, before its self-check, for a test.
var afterViewWritten func(slot string)

// noPatch makes every build whole, over the view the slot lists already (as when the kept view is gone), for a
// test.
var noPatch bool

// prepare reads into the store whatever changed in the registries of cfg's union and chooses the
// dataset a query under keys reads.
// duringBuild runs once a build has marked itself, for a test.
var duringBuild func()

func (d *Daemon) prepare(ctx context.Context, cfg *config.Config, keys []ed25519.PublicKey) (*prepared, error) {
	tr := trace.From(ctx)
	inputs, err := binaries.Inputs(ctx, cfg)
	if err != nil {
		return nil, err
	}
	tr.Mark("the sources (federation)")
	vc, err := ViewConfigFor(cfg)
	if err != nil {
		return nil, err
	}
	slot, key := datasetKey(inputs, keys, vc.Fingerprint())
	tr.Mark("the view's key (stat per source)")
	// The view is held from here until the query that reads it is done (superseded.go): no drop takes it
	// meanwhile, whoever's view it was.
	release, err := d.holdView(slot)
	if err != nil {
		return nil, err
	}
	tr.Mark("hold the view (readers' lock)")
	// A build the store was emptied under is done again (epoch.go): its registries are then read in full. So is
	// one whose write a flush's restart dropped (flush.go): nothing of it is marked current. So is a kept view another
	// process replaced while this one wrote its labels (labels.go).
	ds, err := d.prepareView(ctx, cfg, keys, inputs, vc, slot, key)
	for try := 0; (errors.Is(err, errEpochMoved) || errors.Is(err, errDropped) || errors.Is(err, errViewMoved)) && try < 2; try++ {
		ds, err = d.prepareView(ctx, cfg, keys, inputs, vc, slot, key)
	}
	if err != nil {
		release()
		return nil, err
	}
	ds.release = release
	// The view is built and current: the repository reads through it now, and the one it read through
	// before, if another, is superseded for it.
	ds.superseded, _ = d.noteCurrent(ctx, slot, cfg.RepoRoot)
	tr.Mark("note the view current")
	return ds, nil
}

// prepareView is prepare once slot is held.
func (d *Daemon) prepareView(ctx context.Context, cfg *config.Config, keys []ed25519.PublicKey, inputs []binaries.Input, vc ViewConfig, slot, key string) (*prepared, error) {
	tr := trace.From(ctx)
	ds, labels, ok := d.keptDataset(ctx, slot, key)
	tr.Mark("position check (kept view)")
	if ok {
		// A rename or a changed tier is one small update of the label graph, not a build (ADR-025 D1).
		if err := d.ensureLabels(ctx, ds, key, labels, vc); err != nil {
			return nil, fmt.Errorf("writing the signers' names and tiers: %w", err)
		}
		_ = d.noteRead(ctx, slot, cfg.RepoRoot, inputs, readClock())
		tr.Mark("labels, note the read (kept view)")
		return ds, nil
	}
	// One build of a view at a time: asks that come together for the same view (a window's startup asks) build
	// it once; the others wait for that build and find the view kept (cockpit-runtime, 15.12., ai1: four builds of
	// one view wrote the store's log past 1 GB within minutes).
	unlockView, err := d.lockViewBuild(ctx, slot)
	if err != nil {
		return nil, err
	}
	defer unlockView()
	if ds, labels, ok := d.keptDataset(ctx, slot, key); ok {
		if err := d.ensureLabels(ctx, ds, key, labels, vc); err != nil {
			return nil, fmt.Errorf("writing the signers' names and tiers: %w", err)
		}
		_ = d.noteRead(ctx, slot, cfg.RepoRoot, inputs, readClock())
		tr.Mark("built meanwhile by another ask (kept view)")
		viewBuildsJoined.Add(1)
		return ds, nil
	}
	if f := d.flushBeforeBuild(ctx); f != nil {
		tr.Mark("flush the write-ahead log before a build")
	}
	building := markBuilding(d.Dir, slot, cfg.RepoRoot)
	defer building.done()
	if duringBuild != nil {
		duringBuild()
	}
	kept := true
	type layerDir struct{ layer, dir string }
	var regs, nektonDirs []string
	var dirs []layerDir
	for _, in := range inputs {
		nektonDirs = append(nektonDirs, in.NektonDir)
		for _, r := range []layerDir{{"plankton", in.PlanktonDir}, {"nekton", in.NektonDir}} {
			dirs = append(dirs, r)
			regs = append(regs, regIRI(r.dir))
		}
	}
	// The store's epoch, before anything of it is read (epoch.go): what this build marks current, it marks
	// only in the store it read.
	epoch, err := d.epoch(ctx)
	if err != nil {
		return nil, err
	}
	// What the index holds of every registry, in one request; a registry whose Stat did not move since the
	// position stored there is current, and nothing of it is opened or parsed.
	states, err := d.states(ctx, regs)
	if err != nil {
		return nil, err
	}
	tr.Mark("position check (index states)")
	// A registry another reader is reading (its lock held) is not waited for in turn: this reader goes on with
	// the next and comes back to it once it has been through the others (convoy.go). Readers that start
	// together, walking the same registries in the same order, so spread over them instead of queueing behind
	// the first: each registry is read once, by whoever took it, and the others find it current.
	var moved []int
	for i, r := range dirs {
		if !unmoved(r.dir, states[regs[i]], keys) {
			moved = append(moved, i)
		}
	}
	err = d.applyAll(ctx, len(moved), func(j int) string { return regs[moved[j]] }, states,
		func(j int, s regState, wait bool) (bool, bool, error) {
			r := dirs[moved[j]]
			var t0 time.Time
			if tr != nil {
				t0 = time.Now()
			}
			changed, skipped, err := d.apply(ctx, r.layer, r.dir, keys, s, epoch, wait)
			if err != nil {
				return false, false, fmt.Errorf("reading %s registry %s into the index: %w", r.layer, r.dir, err)
			}
			if tr != nil && !skipped {
				tr.Detail(sourceName(r.layer, r.dir, changed), time.Since(t0))
			}
			kept = kept && !changed
			return changed, skipped, nil
		})
	if err != nil {
		return nil, err
	}
	tr.Mark("delta projection (moved sources)")
	// What each registry had brought when this build read it: the numbers the view is marked with, read
	// before the records so that a record landing meanwhile is in the next delta, never lost.
	arrivals, gens, err := d.counters(ctx, regs)
	if err != nil {
		return nil, err
	}
	tr.Mark("the registries' counters")
	built := builtInfo{regs: regs, arrivals: arrivals, generation: gens, fingerprint: vc.Fingerprint(), labels: labelsDigest(vc.Signers), epoch: epoch,
		trusts: trustsLine(trustedIDs(keys)), inputs: inputsLine(inputs)}
	patchedIn := patchIn{slot: slot, key: key, root: cfg.RepoRoot, regs: regs, inputs: inputs, keys: keys, vc: vc, built: built}
	// A view built under a Racy Stat's key, which nothing moved since, is taken under this query's key (rekey.go).
	if !noPatch {
		if ds, ok, err = d.rekeyView(ctx, patchedIn, kept); err != nil {
			return nil, err
		}
		if ok {
			_ = d.noteRead(ctx, slot, cfg.RepoRoot, inputs, readClock())
			tr.Mark("the view under a settled key")
			return ds, nil
		}
	}
	// A view is held against what it promises once it is built or patched (viewWhole): one that does not hold
	// it is built again, whole, once; one that still does not fails the query rather than answer partially.
	rebuilt := false
	if !noPatch {
		ds, ok, err = d.patchView(ctx, patchedIn)
	}
	tr.Mark("patch the view")
	if err == nil && ok {
		if afterViewWritten != nil {
			afterViewWritten(slot)
		}
		werr := d.viewWhole(ctx, slot, key, ds.scopes)
		tr.Mark("check the view whole")
		if werr == nil {
			if err := d.sameEpoch(ctx, epoch); err != nil {
				return nil, err
			}
			patchBuilds.Add(1)
			// Kept says nothing was read into the store for this query: a patch of what arrived never is; a
			// view seeded from the root's predecessor is when its registries were current (ADR-025 D3).
			ds.kept = ds.kept && kept
			ds.epoch = epoch
			d.keepDataset(slot, key, ds)
			_ = d.noteRead(ctx, slot, cfg.RepoRoot, inputs, readClock())
			tr.Mark("keep the view, note the read")
			ds.swept = d.sweepAfterBuild(ctx, slot, regs)
			d.startIdleFlush(cfg.RepoRoot)
			tr.Mark("sweep after a build")
			return ds, nil
		}
		if !errors.Is(werr, ErrPartialView) {
			return nil, werr
		}
		rebuilt = true
		lastFallback.Store(werr.Error())
	} else if err != nil {
		lastFallback.Store(err.Error())
	} else {
		lastFallback.Store("")
	}
	fullBuilds.Add(1)
	def, named, _, err := d.dataset(ctx, regs, trustedIDs(keys))
	if err != nil {
		return nil, err
	}
	ci, err := d.chainOf(ctx, regs, nektonDirs)
	if err != nil {
		return nil, fmt.Errorf("reading which chains resolve: %w", err)
	}
	sources, err := binaries.ClaimSources(inputs)
	if err != nil {
		return nil, err
	}
	tr.Mark("whole build: the dataset, the chains")
	for {
		if ds, err = d.buildWhole(ctx, patchedIn, def, named, ci, sources, building); err != nil {
			return nil, fmt.Errorf("writing the index's view of the trusted records: %w", err)
		}
		if afterViewWritten != nil {
			afterViewWritten(slot)
		}
		werr := d.viewWhole(ctx, slot, key, ds.scopes)
		if werr == nil {
			break
		}
		if !errors.Is(werr, ErrPartialView) {
			return nil, werr
		}
		if rebuilt {
			return nil, fmt.Errorf("%w, built whole again; `cockpit index rebuild` empties the index, and index.kind none reads the registries without it", werr)
		}
		rebuilt = true // unmarked: the next build writes the view whole
	}
	tr.Mark("whole build: write and check the view")
	if err := d.sameEpoch(ctx, epoch); err != nil {
		return nil, err
	}
	ds.kept = kept
	ds.epoch = epoch
	d.keepDataset(slot, key, ds)
	_ = d.noteRead(ctx, slot, cfg.RepoRoot, inputs, readClock())
	tr.Mark("keep the view, note the read")
	ds.swept = d.sweepAfterBuild(ctx, slot, regs)
	// The log this build left is flushed once the index is idle, without this ask waiting (idleflush.go).
	d.startIdleFlush(cfg.RepoRoot)
	tr.Mark("sweep after a build")
	return ds, nil
}

// viewBuildsJoined counts the asks that found their view built by another while they waited for its build, for a
// test.
var viewBuildsJoined atomic.Int64

// lockViewBuild takes the build lock of slot's view in d.Dir, waiting for it while ctx lasts; nothing for an index
// without a directory.
func (d *Daemon) lockViewBuild(ctx context.Context, slot string) (func(), error) {
	if d.Dir == "" {
		return func() {}, nil
	}
	dir := filepath.Join(d.Dir, "viewbuild")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return func() {}, nil // no lock to take: built as before
	}
	p := filepath.Join(dir, slot+".lock")
	for {
		unlock, held, err := flock.TryLock(p)
		if err != nil {
			return func() {}, nil
		}
		if !held {
			return unlock, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// sourceName names a registry in a trace: its layer and the directory holding its .kton, and whether
// anything of it was read.
func sourceName(layer, dir string, changed bool) string {
	d := filepath.Clean(dir)
	if filepath.Base(d) == layer {
		d = filepath.Dir(d)
	}
	if filepath.Base(d) == ".kton" {
		d = filepath.Dir(d)
	}
	name := layer + " " + filepath.Base(d)
	if !changed {
		name += " (current)"
	}
	return name
}

// regIRI names a registry directory. The index belongs to one machine, so its path names it.
func regIRI(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	h := sha256.Sum256([]byte(abs))
	return kNS + "reg:" + hex.EncodeToString(h[:12])
}

type regState struct {
	position string // core.Position as JSON; "" when the registry was never read, or is being read
	cursor   int
	arrivals int             // the registry's own counter of what arrived (ADR-022)
	numbered bool            // arrivals was written: a registry read before ADR-022 is read again
	digested bool            // its attestation digests count each graph once (attest.go): one written before is read again
	keys     map[string]bool // public keys, hex
	held     string          // core.Position.Held the index expects of the registry; "" when none was written
	stat     string          // binaries.Stat read before position, as String; "" when none was written
	lined    bool            // its line list is every line its last read took in (lines.go)
}

// stateChunk is how many registries one state request names: well within what a query carries.
var stateChunk = 500

// stateRequests counts the requests states sent, for a test that a query asks once for all its registries.
var stateRequests atomic.Int64

// states is what the index holds of each of regs, in one request (or one per stateChunk registries).
// A registry the index never read has the zero state, with an empty key set.
func (d *Daemon) states(ctx context.Context, regs []string) (map[string]regState, error) {
	out := make(map[string]regState, len(regs))
	for _, r := range regs {
		out[r] = regState{keys: map[string]bool{}}
	}
	uniq := slices.Sorted(maps.Keys(out))
	for i := 0; i < len(uniq); i += stateChunk {
		chunk := uniq[i:min(i+stateChunk, len(uniq))]
		vals := make([]string, len(chunk))
		for j, r := range chunk {
			vals[j] = "<" + r + ">"
		}
		q := fmt.Sprintf(`SELECT ?r ?p ?o WHERE { GRAPH <%s> { VALUES ?r { %s } ?r ?p ?o FILTER(?p IN (<%sposition>, <%scursor>, <%skey>, <%sarrivals>, <%sheld>, <%sstat>, <%s>, <%s>)) } }`,
			indexGraph, strings.Join(vals, " "), kNS, kNS, kNS, kNS, kNS, kNS, digestedP, linedP)
		stateRequests.Add(1)
		rows, err := d.selectCSV(ctx, url.Values{"query": {q}})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			s, ok := out[r["r"]]
			if !ok {
				continue
			}
			switch r["p"] {
			case kNS + "position":
				s.position = r["o"]
			case kNS + "cursor":
				s.cursor, _ = strconv.Atoi(r["o"])
			case kNS + "key":
				s.keys[r["o"]] = true
			case kNS + "held":
				s.held = r["o"]
			case kNS + "stat":
				s.stat = r["o"]
			case digestedP:
				s.digested = true
			case linedP:
				s.lined = true
			case kNS + "arrivals":
				s.arrivals, _ = strconv.Atoi(r["o"])
				s.numbered = true
			}
			out[r["r"]] = s
		}
	}
	return out, nil
}

// state is what the index holds of one registry.
func (d *Daemon) state(ctx context.Context, reg string) (regState, error) {
	m, err := d.states(ctx, []string{reg})
	if err != nil {
		return regState{}, err
	}
	return m[reg], nil
}

// unmoved says whether the registry in dir is current in the index without reading it: its Stat now is the
// Stat the index stored when it last found the registry current (binaries.Stat says why every change to its
// records, including bytes overwritten with the modification time reset, moves it), the index numbered
// what it brought, and every trusted key was attributed already. It never decides the opposite: a registry
// it does not call unmoved goes to apply, which reads its full position and decides as before. The Stat is
// stored beside the position (urn:kton:stat), never as it: the position the index keeps, and the Held it
// checks loss against, are read in full on that path. An index written before the Stat has none, so each
// registry goes to apply once, which finds it current by its position and writes its Stat.
func unmoved(dir string, s regState, trusted []ed25519.PublicKey) bool {
	if s.position == "" || !s.numbered || !s.digested || s.stat == "" {
		return false
	}
	for _, k := range trusted {
		if !s.keys[hex.EncodeToString(k)] {
			return false
		}
	}
	st, err := readStat(dir)
	return err == nil && !st.Racy && st.String() == s.stat
}

// apply brings one registry up to date and reports whether anything was read. s is the registry's state
// as prepare read it for all of them; apply reads it again under the registry's lock. Unless wait, a registry
// whose lock another reader holds is left as it is and reported skipped (convoy.go).
//
// epoch is the store's epoch the query read before any registry (epoch.go): the position, cursor and keys are
// written only while it stands, so a read the store was emptied under leaves the registry unread, never
// current with what the emptying took.
func (d *Daemon) apply(ctx context.Context, layer, dir string, trusted []ed25519.PublicKey, s regState, epoch string, wait bool) (changed, skipped bool, err error) {
	reg := regIRI(dir)
	// The Stat first, then the position, then the records (kton#233): what is stored was true no later than
	// what was read after it, so a change in between shows as a move next time, never as current.
	st, err := readStat(dir)
	if err != nil {
		return false, false, err
	}
	stat := st.String()
	if st.Racy {
		stat = "" // not kept: a later write could share its ctime (binaries.Stat); the next query reads in full
	}
	pos, err := core.ReadPosition(dir)
	if err != nil {
		return false, false, err
	}
	pb, _ := json.Marshal(pos)
	now := string(pb)
	want := map[string]bool{}
	for _, k := range trusted {
		want[hex.EncodeToString(k)] = true
	}
	current := func(s regState) bool {
		if s.position != now || !s.numbered || !s.digested {
			return false
		}
		for k := range want {
			if !s.keys[k] {
				return false
			}
		}
		return true
	}
	if current(s) {
		return false, false, d.noteStat(ctx, reg, s, stat)
	}
	if d.Dir != "" { // two cockpits reading the same registry take turns; the second finds it current
		tr := trace.From(ctx)
		var t0 time.Time
		if tr != nil {
			t0 = time.Now()
		}
		lock := filepath.Join(d.Dir, strings.TrimPrefix(reg, kNS+"reg:")+".lock")
		var unlock func()
		if wait {
			if unlock, err = flock.Lock(lock); err != nil {
				return false, false, err
			}
			if tr != nil {
				tr.Detail("waited for "+sourceName(layer, dir, true), time.Since(t0))
			}
		} else {
			var held bool
			if unlock, held, err = flock.TryLock(lock); err != nil {
				return false, false, err
			} else if held {
				return false, true, nil
			}
		}
		defer unlock()
		if s, err = d.state(ctx, reg); err != nil {
			return false, false, err
		}
		if current(s) {
			return false, false, d.noteStat(ctx, reg, s, stat)
		}
	}

	// The registry changed, so it is read anyway: its Held is now taken from its own kernel, which counts
	// exactly the records Records delivers. core.ReadPosition's Held counts by a generic rule and also counts
	// lines the kernel refuses, so a store writer could plant lines whose keys cancel a removed record's
	// (kton-review security round 11, residual R-H; kton #322). The generic position stays the cheap change
	// signal above; this parse of every line happens only here, for a registry whose position moved.
	kernelPos, err := kernelPosition(layer, dir)
	if err != nil {
		return false, false, err
	}
	held := kernelPos.Held

	var last core.Position
	_ = json.Unmarshal([]byte(s.position), &last)
	since := s.cursor
	var added []ed25519.PublicKey // trusted keys the registry was not attributed under yet
	for _, k := range trusted {
		if !s.keys[hex.EncodeToString(k)] {
			added = append(added, k)
		}
	}
	// A registry read before the index kept its Held digest is read from 0 once (s.held == ""). A key added is
	// no reason to: what it signed before the cursor is attributed to it alone (keyjoin.go).
	if s.position == "" || !s.numbered || !s.digested || s.held == "" || last.Epoch != pos.Epoch || (last.Objects != pos.Objects && last.MaxSeq == pos.MaxSeq) ||
		(rereadOnNewKey && len(added) > 0) {
		since = 0
	}
	if since == 0 && s.cursor > 0 {
		rereads.Add(1)
	}
	var keys []ed25519.PublicKey
	all := map[string]bool{}
	for k := range s.keys {
		all[k] = true
	}
	for k := range want {
		all[k] = true
	}
	for k := range all {
		if b, err := hex.DecodeString(k); err == nil && len(b) == ed25519.PublicKeySize {
			keys = append(keys, ed25519.PublicKey(b))
		}
	}

	// The cursor is a position the store has written down, never one a read-only open handed out in
	// memory: records that arrived unnumbered get their lasting positions from the next writer, in its
	// own order, and a cursor past them would skip one that sorts earlier (kton-review V1 on PR #11).
	// Until a writer numbers them, objects differ while maxSeq does not, and they are read from 0.
	var ps []projected
	var chain []chainRecord   // every record the registry returned, for the chain links (nekton)
	var said kernelSaid       // what its kernel says of those records and of those it held waiting before
	var waitedBefore []string // the claims it held waiting at the last read
	// What the keys added signed before the cursor: their attribution graphs alone (keyjoin.go), and, for
	// claims, the chain records that file them under their scopes.
	var byKey []projected
	var byKeyChain []chainRecord
	// The line list of a nekton registry (lines.go): what this read took in that the list lacks (newLines), and what
	// the list has that this read no longer returns (goneLines, on a read from 0); onlyNew when the read projected
	// only newLines, lined when the list is complete once the mark is written.
	var newLines, goneLines []string
	var old []nregistry.Record     // the lines taken in already, on a read of only the new ones
	var saidBefore map[string]bool // what the index holds of what the kernel said (kernelSaidBefore), once read
	onlyNew, lined := false, false
	cursor := 0
	if _, err := os.Stat(dir); err == nil {
		switch layer {
		case "plankton":
			r, err := binaries.OpenPlanktonSource(dir)
			if err != nil {
				return false, false, err
			}
			recs := r.Records(since)
			if since > 0 {
				kg := map[string]string{}
				for _, rec := range recs {
					g := ""
					if rec.FotonID != "" {
						g = rdf.RecordGraph(rec.FotonID)
					}
					kg[pregistry.HeldKey(rec)] = g
				}
				if lost, err := d.lostRecords(ctx, reg, s.held, held, kg, s.arrivals); err != nil {
					return false, false, err
				} else if lost {
					since, recs = 0, r.Records(0)
				}
			}
			if ps, err = projectPlankton(r, recs, keys); err != nil {
				return false, false, err
			}
			if since > 0 && len(added) > 0 {
				signed, err := addedAttributionPlankton(r, r.Records(0), added)
				if err != nil {
					return false, false, err
				}
				byKey = signed
			}
			cursor = min(r.MaxSeq(), pos.MaxSeq)
		default:
			r, err := binaries.OpenNektonSource(dir)
			if err != nil {
				return false, false, err
			}
			recs := r.Records(since)
			if since > 0 {
				kg := map[string]string{}
				for _, rec := range recs {
					kg[nregistry.HeldKey(rec)] = nanopub.RecordBase(rec.ClaimID)
				}
				if lost, err := d.lostRecords(ctx, reg, s.held, held, kg, s.arrivals); err != nil {
					return false, false, err
				} else if lost {
					since, recs = 0, r.Records(0)
				}
			}
			lk := lineKeys(recs)
			todo := recs
			if since == 0 {
				had, err := d.lines(ctx, reg)
				if err != nil {
					return false, false, err
				}
				now := make(map[string]bool, len(lk))
				for _, k := range lk {
					now[k] = true
				}
				for k := range had {
					if !now[k] {
						goneLines = append(goneLines, k)
					}
				}
				// Only what the list lacks is projected when the list is complete, nothing it has left, and what
				// the index holds of the registry is what a read from 0 would keep (the same conditions under which
				// a read from the cursor would be taken, but for the numbering git does not bring).
				onlyNew = !projectEveryLine && s.lined && len(goneLines) == 0 && s.position != "" && s.numbered && s.digested && s.held != "" &&
					last.Epoch == pos.Epoch && !(rereadOnNewKey && len(added) > 0)
				if s.lined && len(goneLines) > 0 {
					lineFallbacks.Add(1)
				}
				if onlyNew {
					todo = nil
					for i, rec := range recs {
						if had[lk[i]] {
							old = append(old, rec)
						} else {
							todo = append(todo, rec)
						}
					}
					lineReads.Add(1)
				}
				for _, k := range lk {
					if !had[k] {
						newLines = append(newLines, k)
						had[k] = true // a line two records share is written once
					}
				}
				if onlyNew && len(added) > 0 {
					// What the keys added signed of the lines taken in already (keyjoin.go); the new lines are
					// projected under every key below.
					byKey, byKeyChain = addedAttributionNekton(old, added)
				}
				lined = true
			} else {
				newLines, lined = lk, s.lined
			}
			projectedLines.Add(int64(len(todo)))
			ps = projectNekton(todo, keys)
			if since > 0 && len(added) > 0 {
				byKey, byKeyChain = addedAttributionNekton(r.Records(0), added)
			}
			cursor = min(r.MaxSeq(), pos.MaxSeq)
			// The kernel is asked about every claim the read returned, as a read of every line asks: a full read
			// replaces what it said of each (saidAnew). The chain records of the lines taken in are not written
			// again, nor counted again in the digests.
			chain = chainRecords(todo)
			ids := make([]string, len(chain))
			for i, c := range chain {
				ids[i] = c.hex
			}
			if onlyNew {
				// A line taken in had its chain record read by the read that took it in, and its claim is in what
				// the kernel said then (resolved or waiting) exactly when that read could read it: those claims are
				// asked again by id, without parsing every envelope again.
				if saidBefore, err = d.kernelSaidBefore(ctx, reg); err != nil {
					return false, false, err
				}
				asked := map[string]bool{}
				for _, id := range ids {
					asked[id] = true
				}
				for _, rec := range old {
					h := strings.TrimPrefix(rec.ClaimID, "sha256:")
					if !asked[h] && (saidBefore[kNS+"resolves "+h] || saidBefore[kNS+"defers "+h]) {
						asked[h] = true
						ids = append(ids, h)
					}
				}
			}
			// The kernel does not feed a claim again when it settles (its feed entry keeps the number it
			// had while it waited), so what this registry held waiting at the last read is asked by id.
			waitedBefore, err = d.previouslyDeferred(ctx, reg)
			if err != nil {
				return false, false, err
			}
			if since > 0 {
				ids = append(ids, waitedBefore...)
			}
			said = askKernel(r, ids)
		}
	} else if !os.IsNotExist(err) {
		return false, false, err
	}

	// Readers do not wait for the lock, and a full read can run while the position stays what it was
	// (a newly trusted key), so nothing a reader may select ever goes missing on the way: the new
	// records and attribution are added first, what the registry no longer holds is removed after,
	// and the position, cursor and keys are replaced together last. A registry half read is either
	// stale (its position not yet written) or a superset of what it was, never a subset.
	//
	// What it brings is written in bounded steps (applystep.go): each step is at most applyStepRecords records
	// or applyStepBytes of quads, one load per step, and the step's load carries the progress marker that says
	// how far this read got. A read that dies (the daemon killed for its memory, the process gone) resumes at
	// the last step written, not at the first record.
	regID := strings.TrimPrefix(reg, kNS+"reg:")
	heldNow, attestsNow := map[string]bool{}, map[string]bool{}
	// What this registry brings for the first time is numbered, in the order it is read, from its own
	// counter: the delta of a view is what arrived past the number the view was built at (ADR-022 D1.1).
	var newHeld, newAttests []string
	read := make([]applyEntry, 0, len(ps)+len(byKey))
	for _, p := range ps {
		read = append(read, applyEntry{p: p, own: true})
		newHeld = append(newHeld, p.graph)
		heldNow[p.graph] = true
		for _, kid := range slices.Sorted(maps.Keys(p.attr)) {
			newAttests = append(newAttests, p.attributionGraph(kid))
			attestsNow[p.attributionGraph(kid)] = true
		}
	}
	for _, p := range byKey {
		read = append(read, applyEntry{p: p})
		for _, kid := range slices.Sorted(maps.Keys(p.attr)) {
			newAttests = append(newAttests, p.attributionGraph(kid))
			attestsNow[p.attributionGraph(kid)] = true
		}
	}
	if since > 0 && len(added) > 0 {
		keyJoinReads.Add(1)
	}
	// New to the registry: a graph it does not list, or one a read that never got to write its mark listed (numbered
	// past the counter the index holds). The second is what makes a resumed read decide as the read it resumes did:
	// the steps that read wrote count as new again, so they are numbered and folded into the digests as before.
	fresh, err := d.unseen(ctx, reg, "holds", newHeld, s.arrivals)
	if err != nil {
		return false, false, err
	}
	freshAttest, err := d.unseen(ctx, reg, "attests", newAttests, s.arrivals)
	if err != nil {
		return false, false, err
	}
	// Only what the registry does not list yet is written (unwritten). A graph it lists is in the store already, with
	// exactly these quads: a record's own quads and its attribution to a key are functions of the record's id and the
	// key (records are content-addressed and stored once), and a graph a registry lists is never dropped while it
	// lists it (evict.go). So a read from 0, the one a federation source pulled through git always gets (git brings
	// objects, never their numbering), writes what the pull brought, not the whole registry again; the whole
	// registry is still read, and what it no longer holds still goes (forgetDeparted).
	entries, listed := unwritten(read, fresh, freshAttest)
	if applyWritten != nil {
		n := 0
		for _, e := range entries {
			if e.own {
				n++
			}
		}
		applyWritten(reg, n)
	}
	// The registry's attestation digests per scope and key (ADR-025 D2.1), before arrive takes the fresh graphs
	// out of freshAttest: a full read writes every row again, a read from the cursor adds what it brought first.
	var attDel, attIns string
	if layer == "nekton" {
		var only map[string]bool
		if since > 0 || onlyNew {
			only = maps.Clone(freshAttest)
		}
		if attDel, attIns, err = d.attestUpdate(ctx, reg, since == 0 && !onlyNew, attestDigests(slices.Concat(ps, byKey), slices.Concat(chain, byKeyChain), only)); err != nil {
			return false, false, err
		}
	}
	// The read this one continues, if one with the same inputs wrote steps and died before its mark.
	token := applyToken(layer, reg, now, since, s, want, epoch, entries)
	from, err := d.appliedSoFar(ctx, reg, token)
	if err != nil {
		return false, false, err
	}
	if from > len(entries) {
		from = 0
	}
	if from > 0 {
		applyResumes.Add(1)
	}
	arrivals := s.arrivals
	var recs, meta strings.Builder
	m := func(s, p, o string) { fmt.Fprintf(&meta, "%s <%s%s> %s <%s> .\n", s, kNS, p, o, indexGraph) }
	arrive := func(g string, isNew map[string]bool) {
		if isNew[g] {
			arrivals++
			delete(isNew, g) // a graph two records name is numbered once
			m("<"+g+">", "arrived:"+regID, fmt.Sprintf(`"%d"^^<%s>`, arrivals, xsdInteger))
		}
	}
	// add writes what e brings into meta and recs, and counts it held or attested; the entries before from are
	// added too, to number exactly as the read that wrote them did, and their writing is dropped.
	add := func(e applyEntry) {
		p := e.p
		if e.own {
			recs.Write(p.own)
			m("<"+reg+">", "holds", "<"+p.graph+">")
			m("<"+p.graph+">", "layer", nqLit(p.layer))
			arrive(p.graph, fresh)
		}
		for _, kid := range slices.Sorted(maps.Keys(p.attr)) {
			recs.Write(p.attr[kid])
			g := p.attributionGraph(kid)
			// Attribution belongs to the registry that holds the signature: another registry's copy
			// of the same record may carry fewer signatures, and must not be attributed by this one.
			// What a key added signed before the cursor is filed as a full read files it; the record itself,
			// held already, is not written again.
			m("<"+reg+">", "attests", "<"+g+">")
			m("<"+g+">", "of", "<"+p.graph+">")
			m("<"+g+">", "keyid", nqLit(kid))
			arrive(g, freshAttest)
		}
	}
	for _, e := range entries[:from] {
		add(e)
	}
	meta.Reset()
	recs.Reset()
	for lo := from; lo < len(entries); {
		hi, size := lo, int64(0)
		for hi < len(entries) && hi-lo < applyStepRecords && (hi == lo || size+entries[hi].size() <= applyStepBytes) {
			size += entries[hi].size()
			add(entries[hi])
			hi++
		}
		// What the registry holds is written before the quads of what it holds. A sweep that evicts another
		// registry drops a record's graphs only where no other registry holds the record, decided in the same
		// update (evict.go): with the holds first, either the sweep runs before them and the quads written after
		// bring the graph back, or it runs after and finds the hold and keeps the graph. Written the other way
		// round, a sweep between the quads and the holds drops quads that are then claimed held. Nothing here is
		// read before the position is marked (below). A kill between the two loads leaves the step's marker
		// unwritten, so the read resumes at this step and writes both again: the same holds with the same numbers
		// (the step's graphs count as new again, see fresh), then the quads.
		if meta.Len() > 0 {
			if err := d.load(ctx, "application/n-quads", meta.String()); err != nil {
				return false, false, fmt.Errorf("recording what was loaded: %w", err)
			}
		}
		if applyHook != nil {
			applyHook(reg)
		}
		// The step's quads and its marker in one load: the store applies a load whole or not at all, so the
		// marker never says more than the store holds.
		fmt.Fprintf(&recs, "<%s> <%s> %s <%s> .\n", reg, appliedP, nqLit(token+" "+strconv.Itoa(hi)), indexGraph)
		if err := d.load(ctx, "application/n-quads", recs.String()); err != nil {
			return false, false, fmt.Errorf("loading records: %w", err)
		}
		meta.Reset()
		recs.Reset()
		applySteps.Add(1)
		appliedEntries.Add(int64(hi - lo))
		// The step is committed and nothing of this read is in flight: the place to flush a log grown too large
		// for the daemon's memory (flush.go, flushBetweenSteps).
		d.flushBetweenSteps(ctx)
		if applyStepHook != nil {
			if err := applyStepHook(reg, hi); err != nil {
				return false, false, err
			}
		}
		lo = hi
	}
	if from == len(entries) && applyHook != nil { // nothing left to write: the point between holds and quads all the same
		applyHook(reg)
	}
	// A claim's chain links are a function of the claim, written once with it: those of a claim the registry lists
	// already are in the store.
	if links := linkNQuads(slices.DeleteFunc(slices.Clone(chain), func(c chainRecord) bool { return listed[nanopub.RecordBase("sha256:"+c.hex)] })); links != "" {
		if err := d.load(ctx, "application/n-quads", links); err != nil {
			return false, false, fmt.Errorf("recording the chain links: %w", err)
		}
	}
	// A read of only the new lines found every line taken in before still there: nothing departed.
	if since == 0 && !onlyNew {
		if err := d.forgetDeparted(ctx, reg, heldNow, attestsNow, trustedIDs(keys)); err != nil {
			return false, false, err
		}
	}
	var mark strings.Builder
	for k := range all {
		fmt.Fprintf(&mark, "<%s> <%skey> %s .\n", reg, kNS, nqLit(k))
	}
	// A claim this registry held waiting and its kernel now holds resolved is numbered like an arrival
	// (<claim> urn:kton:settled:<registry> n): no record came, yet a view built before must take the claim in.
	var settled strings.Builder
	resolvedNow := map[string]bool{}
	for _, h := range said.resolves {
		resolvedNow[h] = true
	}
	for _, h := range waitedBefore {
		if resolvedNow[h] {
			arrivals++
			fmt.Fprintf(&settled, "<%s%s> <%ssettled:%s> \"%d\"^^<%s> .\n", oNS, h, kNS, regID, arrivals, xsdInteger)
		}
	}
	fmt.Fprintf(&mark, "<%s> <%scursor> %s .\n<%s> <%sposition> %s .\n", reg, kNS, nqLit(strconv.Itoa(cursor)), reg, kNS, nqLit(now))
	fmt.Fprintf(&mark, "<%s> <%sarrivals> \"%d\"^^<%s> .\n", reg, kNS, arrivals, xsdInteger)
	fmt.Fprintf(&mark, "<%s> <%sheld> %s .\n", reg, kNS, nqLit(held))
	fmt.Fprintf(&mark, "<%s> <%s> \"1\" .\n", reg, digestedP)
	mark.WriteString(attIns)
	if stat != "" {
		fmt.Fprintf(&mark, "<%s> <%sstat> %s .\n", reg, kNS, nqLit(stat))
	}
	if layer == "nekton" {
		// The lines this read took in are listed with its mark, never before: a read that dies leaves them to the next.
		for _, k := range newLines {
			fmt.Fprintf(&mark, "<%s> <%s> %s .\n", linesIRI(reg), lineP, nqLit(k))
		}
		if lined {
			fmt.Fprintf(&mark, "<%s> <%s> \"1\" .\n", reg, linedP)
		}
	}
	// What the registry's kernel said of its claims is replaced with the mark, in the same update: a
	// full read says it for every claim, so what it said before goes; a read from the cursor says it
	// for the claims it returned and for those that were waiting, each moving from one list to the other.
	var kernel strings.Builder
	kernel.WriteString(attDel)
	if len(goneLines) > 0 {
		fmt.Fprintf(&kernel, "DELETE DATA { GRAPH <%s> {\n", indexGraph)
		for _, k := range goneLines {
			fmt.Fprintf(&kernel, "<%s> <%s> %s .\n", linesIRI(reg), lineP, nqLit(k))
		}
		kernel.WriteString("} } ;\n")
	}
	if since == 0 {
		// A full read says it for every claim: what it said before and says no more goes, what it says that was not
		// written yet is added, and the rest stays as it is (most of it, a read from 0 being what every git pull of a
		// source gets).
		if saidBefore == nil {
			if saidBefore, err = d.kernelSaidBefore(ctx, reg); err != nil {
				return false, false, err
			}
		}
		said = d.saidAnew(reg, said, saidBefore, &kernel)
	}
	said.write(&kernel, reg, since == 0, epoch)
	if settled.Len() > 0 {
		// Numbered from this registry's counter as this store has it: in a store emptied since, the counter
		// starts again, and a number from before would stand beside it (cockpit-runtime N2 on #338).
		kernel.WriteString(whileEpoch(epoch, indexGraph, settled.String()) + " ;\n")
	}
	done := fmt.Sprintf(`DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sposition> ?a } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]scursor> ?b } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]skey> ?c } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sarrivals> ?d } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sheld> ?h } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sstat> ?st } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sdigested> ?dg } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]slined> ?ld } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[7]s> ?ap } } ;
%[5]s%[6]s`, indexGraph, reg, kNS, mark.String(), kernel.String(), whileEpoch(epoch, indexGraph, mark.String()), appliedP)
	if applyMarkHook != nil {
		applyMarkHook(reg)
	}
	if _, err := d.post(ctx, "/update", "", url.Values{"update": {done}}); err != nil {
		return false, false, fmt.Errorf("marking %s read: %w", reg, err)
	}
	return true, false, nil
}

// noteStat stores stat as reg's Stat when apply found reg current by its full position and the Stat stored
// is another (none yet, after an upgrade; or a ctime that moved with no record changed, a chmod): the next
// query then skips it by the Stat alone. stat was read before the position that found it current, so it
// never claims more than the index holds.
func (d *Daemon) noteStat(ctx context.Context, reg string, s regState, stat string) error {
	if stat == "" || s.stat == stat {
		return nil
	}
	statNotes.Add(1)
	u := fmt.Sprintf(`DELETE WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sstat> ?st } } ;
INSERT DATA { GRAPH <%[1]s> { <%[2]s> <%[3]sstat> %[4]s } }`, indexGraph, reg, kNS, nqLit(stat))
	if _, err := d.post(ctx, "/update", "", url.Values{"update": {u}}); err != nil {
		return fmt.Errorf("noting %s's stat: %w", reg, err)
	}
	return nil
}

// statNotes counts the Stats noteStat wrote, for a test.
var statNotes atomic.Int64

// applyMarkHook runs in apply just before the update that writes what the kernel said and the position, for a
// test.
var applyMarkHook func(reg string)

// applyWritten is told, for a test, how many records a read of reg writes (those the registry does not list yet).
var applyWritten func(reg string, records int)

// applyHook runs in apply between what a registry holds and the quads of it being written, for a test.
var applyHook func(reg string)

// kernelPositionReads counts the reads of a registry's position through its own kernel (every line parsed),
// so a test can hold that a registry that did not change never costs one.
var kernelPositionReads atomic.Int64

// kernelPosition reads dir's position through the kernel of its layer: Held counts what Records delivers.
func kernelPosition(layer, dir string) (core.Position, error) {
	kernelPositionReads.Add(1)
	if layer == "plankton" {
		return pregistry.ReadPosition(dir)
	}
	return nregistry.ReadPosition(dir)
}

// lostRecords reports whether the registry lost records since the index last read it, by the
// kernel's own loss detector (core.Position.Held, an XOR digest of the record keys the store holds).
// The index keeps the digest it expects: what it stored at the last read, toggled with HeldWith for
// every key the incremental read brings that the registry did not hold before (keyGraph: key -> the
// record graph, "" when unknown, which counts as new). If the store's Held differs, something was
// removed behind the kernel's back (a checkout or merge; the kernel never removes) - even when .seq
// and maxSeq grew meanwhile - and the registry is read again from 0, which runs forgetDeparted and
// bumps the generation the patch gate (ADR-022) compares. Held detects loss, not a forger who plants
// records that cancel it (XOR is linear), and held is the kernel's own count, so lines the kernel does not
// deliver cannot be planted to cancel a loss.
func (d *Daemon) lostRecords(ctx context.Context, reg, stored, held string, keyGraph map[string]string, past int) (bool, error) {
	var gs []string
	for _, g := range keyGraph {
		if g != "" {
			gs = append(gs, g)
		}
	}
	fresh, err := d.unseen(ctx, reg, "holds", gs, past)
	if err != nil {
		return false, err
	}
	expected := stored
	for k, g := range keyGraph { // XOR: the order does not matter
		if g == "" || fresh[g] {
			expected = core.HeldWith(expected, k)
		}
	}
	if expected != held {
		lossesFound.Add(1)
	}
	return expected != held, nil
}

// lossesFound counts the reads lostRecords found a registry to have lost records in, for a test.
var lossesFound atomic.Int64

// forgetDeparted removes, after a full read, what reg listed and no longer holds: records that left
// it, and its attribution under keys that no longer verify. Only the keys this read used are
// judged; attribution under a key another reader added meanwhile is that reader's to keep.
func (d *Daemon) forgetDeparted(ctx context.Context, reg string, held, attests, used map[string]bool) error {
	q := fmt.Sprintf(`SELECT ?p ?o ?kid WHERE { GRAPH <%s> { <%s> ?p ?o
  FILTER(?p IN (<%sholds>, <%sattests>)) OPTIONAL { ?o <%skeyid> ?kid } } }`, indexGraph, reg, kNS, kNS, kNS)
	rows, err := d.selectCSV(ctx, url.Values{"query": {q}})
	if err != nil {
		return err
	}
	var gone, arrived strings.Builder
	regID := strings.TrimPrefix(reg, kNS+"reg:")
	for _, r := range rows {
		switch {
		case r["p"] == kNS+"holds" && !held[r["o"]]:
		case r["p"] == kNS+"attests" && !attests[r["o"]] && used[r["kid"]]:
		default:
			continue
		}
		fmt.Fprintf(&gone, "<%s> <%s> <%s> .\n", reg, r["p"], r["o"])
		fmt.Fprintf(&arrived, "DELETE WHERE { GRAPH <%s> { <%s> <%sarrived:%s> ?n } } ;\n", indexGraph, r["o"], kNS, regID)
	}
	if gone.Len() == 0 {
		return nil
	}
	// A registry that lost records is one a view built from it cannot be patched against (ADR-022 D1.4):
	// the generation says so, and a view built at another generation is built whole.
	gen, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
		`SELECT ?n WHERE { GRAPH <%s> { <%s> <%sgeneration> ?n } }`, indexGraph, reg, kNS)}})
	if err != nil {
		return err
	}
	n := 0
	if len(gen) > 0 {
		n, _ = strconv.Atoi(gen[0]["n"])
	}
	u := fmt.Sprintf(`DELETE DATA { GRAPH <%[1]s> { %[2]s } } ;
%[3]sDELETE WHERE { GRAPH <%[1]s> { <%[4]s> <%[5]sgeneration> ?g } } ;
INSERT DATA { GRAPH <%[1]s> { <%[4]s> <%[5]sgeneration> "%[6]d"^^<%[7]s> } }`,
		indexGraph, gone.String(), arrived.String(), reg, kNS, n+1, xsdInteger)
	_, err = d.post(ctx, "/update", "", url.Values{"update": {u}})
	return err
}

// dataset is the default and the named graphs a query of these registries reads under trusted.
func (d *Daemon) dataset(ctx context.Context, regs []string, trusted map[string]bool) (def, named, pubinfo []string, err error) {
	vals := make([]string, len(regs))
	for i, r := range regs {
		vals[i] = "<" + r + ">"
	}
	// Two queries joined here rather than one with an OPTIONAL: the engine evaluates that OPTIONAL
	// against every attestation of the registry for each record it holds, which on a union of a few
	// thousand records took 20 s where these take milliseconds.
	held, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?reg ?rec ?layer WHERE { GRAPH <%s> {
  VALUES ?reg { %s } ?reg <%sholds> ?rec . ?rec <%slayer> ?layer } }`, indexGraph, strings.Join(vals, " "), kNS, kNS)}})
	if err != nil {
		return nil, nil, nil, err
	}
	attested, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?reg ?rec ?ag ?kid WHERE { GRAPH <%s> {
  VALUES ?reg { %s } ?reg <%sattests> ?ag . ?ag <%sof> ?rec ; <%skeyid> ?kid } }`, indexGraph, strings.Join(vals, " "), kNS, kNS, kNS)}})
	if err != nil {
		return nil, nil, nil, err
	}
	type rec struct {
		layer string
		attr  []string
	}
	recs := map[string]*rec{}
	holds := map[[2]string]bool{}
	for _, r := range held {
		if recs[r["rec"]] == nil {
			recs[r["rec"]] = &rec{layer: r["layer"]}
		}
		holds[[2]string{r["reg"], r["rec"]}] = true
	}
	// Attribution is the registry's own: an attestation counts where the registry that attests
	// it also holds the record, as the single query joined them.
	seen := map[string]bool{}
	for _, r := range attested {
		if x := recs[r["rec"]]; x != nil && trusted[r["kid"]] && holds[[2]string{r["reg"], r["rec"]}] && !seen[r["ag"]] {
			seen[r["ag"]] = true
			x.attr = append(x.attr, r["ag"])
		}
	}
	for g, x := range recs {
		p := projected{layer: x.layer, graph: g}
		switch {
		case x.layer == "plankton":
			def = append(def, g)
			def = append(def, x.attr...)
		case len(x.attr) > 0: // a claim only when a trusted key signed it
			named = append(named, p.graphs()...)
			named = append(named, x.attr...)
		}
		if x.layer == "nekton" {
			pubinfo = append(pubinfo, g+"#pubinfo") // every claim: a chain counts all of them
		}
	}
	sort.Strings(def)
	sort.Strings(named)
	sort.Strings(pubinfo)
	return def, named, pubinfo, nil
}

// datasetForm is a protocol request for query over the dataset of def and named.
func datasetForm(def, named []string, query string) url.Values {
	form := url.Values{"query": {query}}
	// An empty list would mean "the store's own", not "none": name one nobody uses.
	if len(def) == 0 {
		def = []string{kNS + "none"}
	}
	if len(named) == 0 {
		named = []string{kNS + "none"}
	}
	for _, g := range def {
		form.Add("default-graph-uri", g)
	}
	for _, g := range named {
		form.Add("named-graph-uri", g)
	}
	return form
}

func (d *Daemon) selectCSV(ctx context.Context, form url.Values) ([]map[string]string, error) {
	body, err := d.post(ctx, "/query", "text/csv", form)
	if err != nil {
		return nil, err
	}
	rows, err := csv.NewReader(strings.NewReader(string(body))).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("reading the index's answer: %w", err)
	}
	var out []map[string]string
	for i, row := range rows {
		if i == 0 {
			continue
		}
		m := map[string]string{}
		for j, v := range row {
			if j < len(rows[0]) {
				m[rows[0][j]] = v
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// nqLit writes s as an N-Quads string literal.
func nqLit(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)
	return `"` + r.Replace(s) + `"`
}

func (d *Daemon) post(ctx context.Context, path, accept string, form url.Values) ([]byte, error) {
	req, err := d.newRequest(ctx, http.MethodPost, path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	return d.do(req)
}

func (d *Daemon) load(ctx context.Context, mediaType, data string) error {
	req, err := d.newRequest(ctx, http.MethodPost, "/store", mediaType, strings.NewReader(data))
	if err != nil {
		return err
	}
	_, err = d.do(req)
	return err
}

// do sends req and reads its answer. A request the daemon dropped because a flush restarted it (flush.go) is
// sent once more when the restart is done, if it cannot have changed the store (afterRestart); an answer cut
// off while it was read counts as dropped too (a query's rows stream: the restart can kill the daemon between
// the first and the last of them). A write that is not sent again fails as errDropped once the restart is
// done, so the build that is done again from the start does not meet the daemon still away.
//
// A free query's timeout (a budget, budget.go) runs only while the request is with the daemon: the wait for
// busy.lock and for a restart are not counted, and a wait for busy.lock longer than the timeout is ErrBusy.
//
// A query the engine could not begin for want of a thread or the like (errShort) is asked once more after a short
// pause (askAgain).
func (d *Daemon) do(req *http.Request) ([]byte, error) {
	body, err := d.doOnce(req)
	if errors.Is(err, errShort) {
		if again := askAgain(req); again != nil {
			return d.doOnce(again)
		}
	}
	return body, err
}

// errShort is the engine's answer that the machine had nothing left for it at that moment: 500 with the system's
// EAGAIN. Seen once, in CI, on a query that was right (28.12.2026).
var errShort = errors.New("the index engine was short of a resource")

const shortText = "Resource temporarily unavailable"

// againAfter is the pause before a query answered errShort is asked again; a variable so a test can lower it.
var againAfter = 500 * time.Millisecond

// askAgain is req to send once more after againAfter, or nil: only a query, which changes nothing in the store, and
// only while its caller still waits.
func askAgain(req *http.Request) *http.Request {
	if req.URL.Path != "/query" || req.GetBody == nil {
		return nil
	}
	select {
	case <-time.After(againAfter):
	case <-req.Context().Done():
		return nil
	}
	body, err := req.GetBody()
	if err != nil {
		return nil
	}
	again := req.Clone(req.Context())
	again.Body = body
	return again
}

// shortAnswer keeps the message of an answer it wraps and makes it errShort.
type shortAnswer struct{ error }

func (shortAnswer) Is(target error) bool { return target == errShort }

func (d *Daemon) doOnce(req *http.Request) ([]byte, error) {
	// In flight until its answer is read: an idle flush waits for it, and it waits for an idle flush's restart
	// (idleflush.go).
	b := budgetOf(req.Context())
	done, slot, err := d.waitBusy(req.Context(), req.URL.Path)
	if err != nil {
		return nil, err
	}
	defer func() { done() }()
	if inFlight != nil {
		inFlight(req.URL.Path)
	}
	if requestHook != nil {
		defer requestHook(req, time.Now())
	}
	if dropWrite != nil && req.URL.Path != "/query" && dropWrite() {
		return nil, fmt.Errorf("%w: dropped by a test", errDropped)
	}
	body, status, err := sendCounted(b, req, slot)
	if err != nil {
		// Out of flight before waiting for a restart: the restart waits for busy.lock while it holds the daemon
		// lock, and this would wait for the daemon lock while holding busy.lock (kton-review N1 on #689).
		done()
		done = func() {}
		if again := d.afterRestart(req, err); again != nil {
			againDone, againSlot, berr := d.waitBusy(again.Context(), again.URL.Path)
			if berr != nil {
				return nil, berr // done is the no-op set above: the deferred call must not meet a nil func
			}
			done = againDone
			body, status, err = sendCounted(b, again, againSlot)
		} else if req.URL.Path != "/query" && req.Context().Err() == nil {
			d.waitForRestart(req.Context())
			err = fmt.Errorf("%w: %w", errDropped, err)
		}
	}
	if err != nil {
		return nil, err
	}
	if status.code >= 300 {
		err := fmt.Errorf("%s %s: %s: %s", req.Method, req.URL.Path, status.text, strings.TrimSpace(string(body)))
		if status.code == http.StatusInternalServerError && strings.Contains(string(body), shortText) {
			return nil, shortAnswer{err}
		}
		return nil, err
	}
	return body, nil
}

// requestHook, when a test sets it, sees every request the daemon was sent and when it was sent; it is called
// once the answer is read.
var requestHook func(req *http.Request, sent time.Time)

type httpStatus struct {
	code int
	text string
}

// sendCounted is send with the query's budget, if it has one, counting while it is sent and its answer read. A
// request that holds a query slot goes through sendHoldingSlot, which lets the slot go once the engine is done.
func sendCounted(b *budget, req *http.Request, slot func()) ([]byte, httpStatus, error) {
	if slot != nil {
		return sendHoldingSlot(b, req, slot)
	}
	if b == nil {
		return send(req)
	}
	b.run()
	defer b.pause()
	return send(req)
}

// send sends req and reads its whole answer: an error is one of either.
func send(req *http.Request) ([]byte, httpStatus, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, httpStatus{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, httpStatus{}, fmt.Errorf("%s %s: reading the answer: %w", req.Method, req.URL.Path, err)
	}
	return body, httpStatus{resp.StatusCode, resp.Status}, nil
}
