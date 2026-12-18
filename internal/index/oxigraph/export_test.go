package oxigraph

import (
	"crypto/ed25519"
	"fmt"
	"strconv"
	"sync/atomic"

	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// SetStageChunk sets how much one graph-store request carries, for a test; it returns the undo.
func SetStageChunk(n int) func() {
	was := stageChunk
	stageChunk = n
	return func() { stageChunk = was }
}

// Count answers a COUNT query over the store's own dataset, for a test.
func (d *Daemon) Count(ctx context.Context, q string) (int64, error) { return d.count(ctx, q) }

// Stage writes triples into graph g through the graph store, for a test.
func (d *Daemon) Stage(ctx context.Context, g string, qs []Quad) error { return d.stage(ctx, g, qs) }

// ViewIRI names slot's view, for a test.
func ViewIRI(slot string) string { return viewIRI(slot) }

// Staged is how many graphs were uploaded so far, for a test.
func Staged() int64 { return staged.Load() }

// SetDuringBuild sets what runs once a build has marked itself.
func SetDuringBuild(f func()) { duringBuild = f }

func Notes() int64 { return notes.Load() }

// SetReadClock fixes the time read notes carry; the returned func restores it.
func SetReadClock(f func() time.Time) func() {
	old := readClock
	readClock = f
	return func() { readClock = old }
}

// IndexRows runs a SELECT over the store's own dataset (the index graph and the views), for a test.
func (d *Daemon) IndexRows(ctx context.Context, q string) ([]map[string]string, error) {
	return d.selectCSV(ctx, url.Values{"query": {q}})
}

// RegIRI names a registry directory in the index, for a test.
func RegIRI(dir string) string { return regIRI(dir) }

// ChainIRI names slot's chain graph, for a test.
func ChainIRI(slot string) string { return chainIRI(slot) }

// Builds says how many views were built whole and how many were patched so far, for a test.
func Builds() (full, patched int64) { return fullBuilds.Load(), patchBuilds.Load() }

// QuadGraphsRead is how many graphs the claim projection read out of the store so far, for a test.
func QuadGraphsRead() int64 { return quadGraphsRead.Load() }

// LastFallback is why the last patch gave way to a full build ("" when the view was just not patchable).
func LastFallback() string { s, _ := lastFallback.Load().(string); return s }

// GraphQuads reads graph g's triples, for a test.
func (d *Daemon) GraphQuads(ctx context.Context, g string) ([]Quad, error) {
	return d.quadsOf(ctx, []string{g})
}

// QuadKey identifies a triple as the patch compares them, for a test.
func QuadKey(q Quad) string { return quadKey(q) }

// ViewGraphs names the graphs of slot's view a test compares, by names that hold across slots and across shared
// graphs' opaque names (ADR-025 D2): records, claims (the union), chain, reader (labels and the scope graphs'
// metadata), and scope:<seed hex> and side:<seed hex> for each scope graph it lists ("-" for the unscoped claims).
func (d *Daemon) ViewGraphs(ctx context.Context, slot string) (map[string]string, error) {
	ls, err := d.readListings(ctx, slot)
	if err != nil {
		return nil, err
	}
	reader, err := d.readerGraph(ctx, slot)
	if err != nil {
		return nil, err
	}
	out := map[string]string{"records": viewIRI(slot), "claims": claimsIRI(slot), "chain": chainIRI(slot), "reader": reader}
	for s, l := range ls {
		out["scope:"+s], out["side:"+s] = l.graph, sideIRI(l.graph)
	}
	return out, nil
}

// Canonical rewrites text that names slot's graphs (the reader graph's metadata, a kept dataset's scopes) into the
// names ViewGraphs gives them.
func (d *Daemon) Canonical(ctx context.Context, slot string) (func(string) string, error) {
	ls, err := d.readListings(ctx, slot)
	if err != nil {
		return nil, err
	}
	var pairs []string
	for s, l := range ls {
		pairs = append(pairs, sideIRI(l.graph), "side:"+s, l.graph, "scope:"+s)
	}
	pairs = append(pairs, slot, "SLOT")
	r := strings.NewReplacer(pairs...)
	return r.Replace, nil
}

// Listing is what a reader's mark says of one scope graph it lists, for a test.
type Listing struct {
	Graph, Identity, Public string
	Private                 bool
}

// Listings are the scope graphs slot's mark lists, by scope ("-" for the unscoped claims), for a test.
func (d *Daemon) Listings(ctx context.Context, slot string) (map[string]Listing, error) {
	ls, err := d.readListings(ctx, slot)
	if err != nil {
		return nil, err
	}
	out := map[string]Listing{}
	for s, l := range ls {
		out[s] = Listing{l.graph, l.identity, l.public, l.private}
	}
	return out, nil
}

// SignersIn are the keys that sign a claim node in each of graphs, for a test.
func (d *Daemon) SignersIn(ctx context.Context, graphs []string) (map[string][]string, error) {
	return d.signersIn(ctx, graphs)
}

// DelIRI and InsIRI name the graphs a copy keeps its edit in (what it deleted from and inserted into its source),
// for a test.
func DelIRI(g string) string { return delIRI(g) }
func InsIRI(g string) string { return insIRI(g) }

// AdoptedByEdit is how many adoptions edited the union by the copy's recorded edit so far, for a test.
func AdoptedByEdit() int64 { return adoptedByEdit.Load() }

// SideIRI names a scope graph's side graph, for a test.
func SideIRI(g string) string { return sideIRI(g) }

// SharedIRI is the shared graphs' bookkeeping graph, for a test.
const SharedIRI = sharedGraph

// SharedCounts are how many scope graphs assemblies adopted, derived in place, derived on a copy, built with no
// predecessor, and refused by the signer check so far, for a test.
func SharedCounts() (adopt, inPlace, copies, built, refused int64) {
	return adopted.Load(), derivedInPlace.Load(), derivedCopies.Load(), builtScopes.Load(), refusedGraphs.Load()
}

// SharedDrops is how many shared graphs their last reader dropped so far, for a test.
func SharedDrops() int64 { return sharedDrops.Load() }

// SetShareNothing makes every scope graph its reader's own (no adoption: a full build per reader), for a reference
// build and a measurement's baseline; it returns the undo.
func SetShareNothing(on bool) func() {
	was := shareNothing
	shareNothing = on
	return func() { shareNothing = was }
}

// SetShareMaxClaims sets the copy threshold; it returns the undo.
func SetShareMaxClaims(n int) func() {
	was := shareMaxClaims
	shareMaxClaims = n
	return func() { shareMaxClaims = was }
}

// SetAfterIdentityLocks runs f once a reader holds its identity locks and decided, before its mark is written; it
// returns the undo.
func SetAfterIdentityLocks(f func(slot string)) func() {
	was := afterIdentityLocks
	afterIdentityLocks = f
	return func() { afterIdentityLocks = was }
}

// EditUnion edits slot's union as an assembly does (unionEdit), for a test of the union's rule.
func (d *Daemon) EditUnion(ctx context.Context, slot string, del, add []Quad, moved [][2]string, byEdit, listed []string) error {
	dm, am := map[string]Quad{}, map[string]Quad{}
	for _, q := range del {
		dm[quadKey(q)] = q
	}
	for _, q := range add {
		am[quadKey(q)] = q
	}
	var u strings.Builder
	unionEdit(&u, slot, dm, am, moved, byEdit, listed)
	if u.Len() == 0 {
		return nil
	}
	return d.update(ctx, []byte(strings.TrimSuffix(u.String(), " ;\n")))
}

// PreparedView is what prepare answered for a view, for a test.
type PreparedView struct {
	Slot           string
	Named, Scopes  []string
	Graphs         []ClaimGraph
	Registries     int
	KeptWholeQuery bool
	// Refused are the shared graphs the build did not adopt for an untrusted signer (ADR-025 D2.4).
	Refused []string
}

// Prepare brings cfg's view under keys up to date and says what it holds, for a test.
func (d *Daemon) Prepare(ctx context.Context, cfg *config.Config, keys []ed25519.PublicKey) (*PreparedView, error) {
	p, err := d.prepare(ctx, cfg, keys)
	if err != nil {
		return nil, err
	}
	d.done(ctx, p)
	return &PreparedView{p.slot, p.named, p.scopes, p.graphs, p.registries, p.kept, p.refused}, nil
}

// KernelPositionReads is how many registry positions were read through their own kernel so far, for a test.
func KernelPositionReads() int64 { return kernelPositionReads.Load() }

// SetWALThreshold sets the log size above which a start flushes the store first, for a test; it returns the undo.
func SetWALThreshold(n int64) func() {
	was := walThreshold
	walThreshold = n
	return func() { walThreshold = was }
}

// OptimizeRuns is how many optimizes the starts ran, for a test.
func OptimizeRuns() int64 { return optimizeRuns.Load() }

// WALSize is the store's write-ahead log in bytes, for a test.
func WALSize(store string) int64 { return walSize(store) }

// SetOptimizeWait sets how long an optimize at start may take, for a test of the timeout; it returns the undo.
func SetOptimizeWait(d time.Duration) func() {
	was := optimizeWait
	optimizeWait = d
	return func() { optimizeWait = was }
}

// OptimizeContainer is the name of the one-off optimize container of the daemon in dir.
func OptimizeContainer(dir string) string { return containerName(dir) + "-optimize" }

// SetOptimizeCommand swaps the command the optimize container runs; it returns the undo.
func SetOptimizeCommand(cmd ...string) func() {
	was := optimizeCommand
	optimizeCommand = cmd
	return func() { optimizeCommand = was }
}

// Answer is a query's rows and how the store was read for it, for a test.
type Answer struct {
	Rows       []map[string]string
	Registries int  // registries the query read
	Kept       bool // every one of them was current; nothing was read into the store for this query
}

// Query answers a SELECT over the kernel's projection, as a free query in the nanopub dataset does.
func Query(ctx context.Context, d *Daemon, cfg *config.Config, keys []ed25519.PublicKey, query string) (*Answer, error) {
	a, err := Free(ctx, d, cfg, keys, query, DatasetNanopub, time.Minute)
	if err != nil {
		return nil, err
	}
	return &Answer{Rows: a.Rows, Registries: a.Registries, Kept: a.Kept}, nil
}

// SetEvictAfter and SetSweepEvery set how long a registry may stay unread and how often a build sweeps; they return the undo.
func SetEvictAfter(d time.Duration) func() {
	was := evictAfter
	evictAfter = d
	return func() { evictAfter = was }
}
func SetSweepEvery(d time.Duration) func() {
	was := sweepEvery
	sweepEvery = d
	return func() { sweepEvery = was }
}

// Sweeps is how many times a build asked whether to sweep and how many sweeps ran, for a test.
func Sweeps() (considered, ran int64) { return sweepsConsidered.Load(), sweepRuns.Load() }

// SetEvictHook sets what runs between an eviction's selection and its updates; it returns the undo.
func SetEvictHook(f func(reg string)) func() {
	was := evictHook
	evictHook = f
	return func() { evictHook = was }
}

// SetApplyHook sets what runs in apply between the holds and the quads; it returns the undo.
func SetApplyHook(f func(reg string)) func() {
	was := applyHook
	applyHook = f
	return func() { applyHook = was }
}

// Post sends a form to the daemon as the client does, with its token, for a test.
func (d *Daemon) Post(ctx context.Context, path, accept string, form url.Values) ([]byte, error) {
	return d.post(ctx, path, accept, form)
}

// StateRequests is how many state requests were sent so far, for a test.
func StateRequests() int64 { return stateRequests.Load() }

// SetStateChunk sets how many registries one state request names, for a test; it returns the undo.
func SetStateChunk(n int) func() {
	was := stateChunk
	stateChunk = n
	return func() { stateChunk = was }
}

// RegStates is what the index holds of each of regs, asked as a query asks it (batched) and asked one
// registry at a time with the query each registry was asked with before the batch, for a test that the
// two agree.
func (d *Daemon) RegStates(ctx context.Context, regs []string) (batched, single map[string]string, err error) {
	all, err := d.states(ctx, regs)
	if err != nil {
		return nil, nil, err
	}
	batched, single = map[string]string{}, map[string]string{}
	for _, reg := range regs {
		batched[reg] = fmt.Sprintf("%+v", all[reg])
		q := fmt.Sprintf(`SELECT ?p ?o WHERE { GRAPH <%s> { <%s> ?p ?o FILTER(?p IN (<%sposition>, <%scursor>, <%skey>, <%sarrivals>, <%sheld>, <%sstat>, <%s>, <%s>)) } }`,
			indexGraph, reg, kNS, kNS, kNS, kNS, kNS, kNS, digestedP, linedP)
		rows, err := d.selectCSV(ctx, url.Values{"query": {q}})
		if err != nil {
			return nil, nil, err
		}
		s := regState{keys: map[string]bool{}}
		for _, r := range rows {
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
			case kNS + "arrivals":
				s.arrivals, _ = strconv.Atoi(r["o"])
				s.numbered = true
			case digestedP:
				s.digested = true
			case linedP:
				s.lined = true
			}
		}
		single[reg] = fmt.Sprintf("%+v", s)
	}
	return batched, single, nil
}

// StatNotes is how many Stats were written for registries found current by their position, for a test.
func StatNotes() int64 { return statNotes.Load() }

// SupersededDrops is how many views were dropped as superseded right after a query, for a test.
func SupersededDrops() int64 { return supersededDrops.Load() }

// HoldView holds slot's view as a query reading it does, for a test; it returns the release.
func (d *Daemon) HoldView(slot string) (func(), error) { return d.holdView(slot) }

// SetDropSuperseded turns the drop of a superseded view right after a query off or on, for a measurement of
// what the store held before it; it returns the undo.
func SetDropSuperseded(on bool) func() {
	was := dropSuperseded
	dropSuperseded = on
	return func() { dropSuperseded = was }
}

// ContainerName is the name of the daemon's container for the index directory dir.
func ContainerName(dir string) string { return containerName(dir) }

// ReaderGraph is the generation of slot's reader graph (labels and the scope graphs' metadata) its mark names, for a
// test.
func (d *Daemon) ReaderGraph(ctx context.Context, slot string) (string, error) {
	return d.readerGraph(ctx, slot)
}

// ClaimsIRI names the union of slot's claims, for a test.
func ClaimsIRI(slot string) string { return claimsIRI(slot) }

// Relabels is how many label graphs were rewritten for other names or tiers so far, for a test.
func Relabels() int64 { return relabels.Load() }

// CheckView counts slot's claim nodes in its union and in scopes, as the self-check after a build does.
func (d *Daemon) CheckView(ctx context.Context, slot string, scopes []string) (union, graphs int, err error) {
	return d.checkView(ctx, slot, scopes)
}

// PartialViews counts the views the self-check found not whole; ViewChecks the checks run.
func PartialViews() int64 { return partialViews.Load() }
func ViewChecks() int64   { return viewChecks.Load() }

// SetNoPatch makes every build whole over the view its slot lists already; it returns the undo.
func SetNoPatch(on bool) func() {
	was := noPatch
	noPatch = on
	return func() { noPatch = was }
}

// SetAfterViewWritten runs f after each patch or makeView of a build, before its self-check; it returns the undo.
func SetAfterViewWritten(f func(slot string)) func() {
	was := afterViewWritten
	afterViewWritten = f
	return func() { afterViewWritten = was }
}

// SetApplyMarkHook runs f in apply just before its last update (what the kernel said, the position); it returns
// the undo.
func SetApplyMarkHook(f func(reg string)) func() {
	was := applyMarkHook
	applyMarkHook = f
	return func() { applyMarkHook = was }
}

// JoinSeeds is how many views were seeded from their root's predecessor so far (ADR-025 D3), for a test.
func JoinSeeds() int64 { return joinSeeds.Load() }

// SetAfterSeed runs f once a slot is seeded from its predecessor, before its patch (ADR-025 D3); it returns the undo.
func SetAfterSeed(f func(slot string)) func() {
	was := afterSeed
	afterSeed = f
	return func() { afterSeed = was }
}

// SetBeforeSeedCopy runs f between reading the predecessor's kept file and copying it; it returns the undo.
func SetBeforeSeedCopy(f func(pred string)) func() {
	was := beforeSeedCopy
	beforeSeedCopy = f
	return func() { beforeSeedCopy = was }
}

// HeldView is a query that has prepared its view and not yet read its answer, for a test of what may change under
// it: Ask runs a query over the claims dataset prepare chose, as Free does; Done ends the query as Free does.
type HeldView struct {
	d  *Daemon
	ds *prepared
}

// HoldPrepared prepares cfg's view under keys as a query does and holds it until Done.
func (d *Daemon) HoldPrepared(ctx context.Context, cfg *config.Config, keys []ed25519.PublicKey) (*HeldView, error) {
	ds, err := d.prepare(ctx, cfg, keys)
	if err != nil {
		return nil, err
	}
	return &HeldView{d, ds}, nil
}

func (h *HeldView) Ask(ctx context.Context, q string) (*Results, error) {
	body, err := h.d.post(ctx, "/query", "application/sparql-results+json", datasetForm(h.ds.claims, h.ds.scopes, q))
	if err != nil {
		return nil, err
	}
	return ParseResults(body)
}

func (h *HeldView) Done(ctx context.Context) { h.d.done(ctx, h.ds) }

// Beside is the held view's claims dataset with the union of the claims taken out (kton-review R5): the default
// graphs a claims query reads besides that union (the records and the reader graph), and the claim graphs the view
// lists, the named graphs of every claims query.
func (h *HeldView) Beside() (def []string, graphs []ClaimGraph) {
	for _, g := range h.ds.claims {
		if g != claimsIRI(h.ds.slot) {
			def = append(def, g)
		}
	}
	return def, append([]ClaimGraph(nil), h.ds.graphs...)
}

// AskIn runs q over the held view's claim graphs as named graphs, with def as its default graphs.
func (h *HeldView) AskIn(ctx context.Context, def []string, q string) (*Results, error) {
	body, err := h.d.post(ctx, "/query", "application/sparql-results+json", datasetForm(def, h.ds.scopes, q))
	if err != nil {
		return nil, err
	}
	return ParseResults(body)
}

// SweepShared runs the sweep's collection of shared graphs and reader graph generations no view lists (ADR-025 D2.6)
// alone, for a test; n is how many graphs were emptied.
func (d *Daemon) SweepShared(ctx context.Context, protect []string) (int, error) {
	return d.sweepShared(ctx, protect)
}

// SetSweepHook runs f when the sweep holds a registered graph's identity lock, before it looks again; it returns the
// undo.
func SetSweepHook(f func(g string)) func() {
	was := sweepHook
	sweepHook = f
	return func() { sweepHook = was }
}

// ReadersLock is the path of slot's readers' lock, for a test.
func (d *Daemon) ReadersLock(slot string) string { return d.readersLock(slot) }

// ReadersLocksRemoved counts the readers' locks of gone views the sweep removed, for a test.
func ReadersLocksRemoved() int64 { return readersLocksRemoved.Load() }

// DropView drops slot's view as a sweep does, for a test.
func (d *Daemon) DropView(ctx context.Context, slot string) (bool, error) {
	_, ok, err := d.dropView(ctx, slot, nil)
	return ok, err
}

// SetFlushThreshold sets the log size above which a sweep restarts the daemon flushed, for a test; it returns the undo.
func SetFlushThreshold(n int64) func() {
	was := flushThreshold
	flushThreshold = n
	return func() { flushThreshold = was }
}

// FlushRuns is how many restarts a flush did, and Resent how many requests were sent once more after one.
func FlushRuns() int64 { return flushRuns.Load() }
func Resent() int64    { return resent.Load() }

// LossesFound is how many reads found a registry to have lost records since the index last read it, for a test.
func LossesFound() int64 { return lossesFound.Load() }

// DropWrites makes the next n writes to the daemon fail as a flush's restart drops them, for a test; it returns
// how many were dropped so far and the undo.
func DropWrites(n int64) (func() int64, func()) {
	var left, dropped atomic.Int64
	left.Store(n)
	dropWrite = func() bool {
		if left.Add(-1) < 0 {
			return false
		}
		dropped.Add(1)
		return true
	}
	return dropped.Load, func() { dropWrite = nil }
}

// RegLock is the lock a reader takes to read the registry in dir into the store (convoy.go).
func (d *Daemon) RegLock(dir string) string {
	return filepath.Join(d.Dir, strings.TrimPrefix(regIRI(dir), kNS+"reg:")+".lock")
}

// ConvoyCounts are the registries builds left for later because another reader held them, the registries read
// from 0 again, and those brought up to a new key by attribution alone.
func ConvoyCounts() (skips, rereadsN, keyJoins int64) {
	return convoySkips.Load(), rereads.Load(), keyJoinReads.Load()
}

// SetWaitInTurn makes builds wait for every registry's lock in turn, as before convoy.go.
func SetWaitInTurn(on bool) func() {
	old := waitInTurn
	waitInTurn = on
	return func() { waitInTurn = old }
}

// SetRereadOnNewKey makes a key added read a registry from 0, as before keyjoin.go.
func SetRereadOnNewKey(on bool) func() {
	old := rereadOnNewKey
	rereadOnNewKey = on
	return func() { rereadOnNewKey = old }
}

// Request is one request the daemon was sent, for a test that profiles where a build spends its time: its path,
// the size of what was sent, how long until its answer was read, and the functions of this package on the way to
// it (innermost first, "name:line"), without the request plumbing.
type Request struct {
	Path   string
	Size   int64
	Took   time.Duration
	Frames []string
}

// SetRequestHook calls f with every request the daemon is sent; it returns the undo.
func SetRequestHook(f func(Request)) func() {
	requestHook = func(req *http.Request, sent time.Time) {
		took := time.Since(sent)
		pcs := make([]uintptr, 40)
		n := runtime.Callers(3, pcs)
		fr := runtime.CallersFrames(pcs[:n])
		var frames []string
		for {
			x, more := fr.Next()
			name := x.Function
			if i := strings.LastIndex(name, "/oxigraph."); i >= 0 {
				name = name[i+len("/oxigraph."):]
				switch name {
				case "(*Daemon).do", "(*Daemon).post", "(*Daemon).selectCSV", "(*Daemon).selectTerms", "(*Daemon).update":
				default:
					frames = append(frames, name+":"+strconv.Itoa(x.Line))
				}
			}
			if !more {
				break
			}
		}
		f(Request{Path: req.URL.Path, Size: req.ContentLength, Took: took, Frames: frames})
	}
	return func() { requestHook = nil }
}

// SetArrivedChunk sets how many moved registries one request of a patch reads the arrivals of, for a test; it
// returns the undo.
func SetArrivedChunk(n int) func() {
	was := arrivedChunk
	arrivedChunk = n
	return func() { arrivedChunk = was }
}

// NarrowUnion is narrowUnion, for a test.
func (d *Daemon) NarrowUnion(ctx context.Context, sides []string) (string, func(), error) {
	return d.narrowUnion(ctx, sides)
}

// SweepNarrowed is sweepNarrowed, for a test.
func (d *Daemon) SweepNarrowed(ctx context.Context, before int64) { d.sweepNarrowed(ctx, before) }

// NarrowPrefix is narrowPrefix, for a test.
const NarrowPrefix = narrowPrefix

// SetIdle sets how long the index must be unasked before an idle flush, how often the waiter looks and when it
// gives up, for a test; it returns the undo.
func SetIdle(after, every, giveUp time.Duration) func() {
	a, e, g := idleAfter, idleEvery, idleGiveUp
	idleAfter, idleEvery, idleGiveUp = after, every, giveUp
	return func() { idleAfter, idleEvery, idleGiveUp = a, e, g }
}

// SetInFlight calls f while a request holds busy.lock, before it is sent; it returns the undo.
func SetInFlight(f func(path string)) func() {
	inFlight = f
	return func() { inFlight = nil }
}

// IdleWaitsStarted is how many waits for an idle index the end of a build started.
func IdleWaitsStarted() int64 { return idleWaitsStarted.Load() }

// SetIdleWaiterForTest sets the idle waiter and returns the undo.
func SetIdleWaiterForTest(f func(dir, repo string)) func() {
	was := idleWaiter
	idleWaiter = f
	return func() { idleWaiter = was }
}

// SetApplyStep bounds one step of a registry read to records entries and bytes of quads, for a test; it returns
// the undo.
func SetApplyStep(records int, bytes int64) func() {
	wr, wb := applyStepRecords, applyStepBytes
	applyStepRecords, applyStepBytes = records, bytes
	return func() { applyStepRecords, applyStepBytes = wr, wb }
}

// SetApplyStepHook runs f after each step of a registry read is written; an error from it ends the read there.
// It returns the undo.
func SetApplyStepHook(f func(reg string, written int) error) func() {
	was := applyStepHook
	applyStepHook = f
	return func() { applyStepHook = was }
}

// ApplySteps is how many steps registry reads wrote, how many entries those steps wrote, and how many reads
// resumed one that died, so far, for a test.
func ApplySteps() (steps, entries, resumes int64) {
	return applySteps.Load(), appliedEntries.Load(), applyResumes.Load()
}

// RestartMigrations is how many daemons were changed to --restart no in place, for a test.
func RestartMigrations() int64 { return restartMigrations.Load() }

// SetBoundedFirstBuild turns the first build in steps on or off (off: the one-update build); it returns the undo.
func SetBoundedFirstBuild(on bool) func() {
	was := boundedFirstBuild
	boundedFirstBuild = on
	return func() { boundedFirstBuild = was }
}

// ViewSteps is how many steps first builds wrote their graphs in so far, for a test.
func ViewSteps() int64 { return viewSteps.Load() }

// SetStepFlushAt makes a read or a build flush between its steps once the log is above n, whatever the daemon's
// memory; it returns the undo.
func SetStepFlushAt(n int64) func() {
	was := stepFlushAt
	stepFlushAt = func(string) int64 { return n }
	return func() { stepFlushAt = was }
}

// StepFlushes is how many flushes between steps there were so far, for a test.
func StepFlushes() int64 { return stepFlushes.Load() }

// SweepStaging drops what builds of slot staged and left, for a test.
func (d *Daemon) SweepStaging(ctx context.Context, slot string) error {
	return d.sweepStaging(ctx, slot)
}

// SetApplyWritten calls f with how many records each registry read writes; it returns the undo.
func SetApplyWritten(f func(reg string, records int)) func() {
	was := applyWritten
	applyWritten = f
	return func() { applyWritten = was }
}

// SetReadStat replaces how a query reads a registry's Stat (binaries.ReadStat), for a test; it returns the undo.
func SetReadStat(f func(dir string) (binaries.Stat, error)) func() {
	was := readStat
	readStat = f
	return func() { readStat = was }
}

// Rekeys is how many views a query took under a settled key without a build, for a test.
func Rekeys() int64 { return rekeys.Load() }

// ViewBuildsJoined counts the asks that found their view built by another while they waited for its build.
func ViewBuildsJoined() int64 { return viewBuildsJoined.Load() }

// SetFlushWait sets how long a flush above 1.5 times its threshold waits for the requests in flight, and returns
// what puts it back.
func SetFlushWait(w time.Duration) func() {
	was := flushWait
	flushWait = w
	return func() { flushWait = was }
}

// GrownPrivate counts the scopes patches made their reader's own because they grew while another reader listed them.
func GrownPrivate() int64 { return grownPrivate.Load() }

// SetKeepSharingGrowth makes a scope that grows while another reader lists its graph derive on a public copy for the
// others to adopt, as before such a scope became the reader's own (as a copy made because a query reads the graph
// still is).
func SetKeepSharingGrowth(on bool) func() {
	old := keepSharingGrowth
	keepSharingGrowth = on
	return func() { keepSharingGrowth = old }
}

// LineCounts are the reads from 0 that projected only the lines their registry's list lacked, the reads of a lined
// registry that found a listed line gone and projected every line, and the lines apply projected (lines.go).
func LineCounts() (reads, fallbacks, projected int64) {
	return lineReads.Load(), lineFallbacks.Load(), projectedLines.Load()
}

// SetProjectEveryLine makes a read from 0 project every line, as before lines.go.
func SetProjectEveryLine(on bool) func() {
	old := projectEveryLine
	projectEveryLine = on
	return func() { projectEveryLine = old }
}

// SetBeforeFreeQuery runs f once a free query's view is prepared and held, before the query is sent; it returns the
// undo.
func SetBeforeFreeQuery(f func(slot string)) func() {
	was := beforeFreeQuery
	beforeFreeQuery = f
	return func() { beforeFreeQuery = was }
}

// RebuiltRetries counts the free queries asked once more because a rebuild emptied the store under them, for a test.
func RebuiltRetries() int64 { return rebuiltRetries.Load() }

// ReaderGenerations are the reader graph generations of slot the store holds, for a test.
func (d *Daemon) ReaderGenerations(ctx context.Context, slot string) ([]string, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {`SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(STRSTARTS(STR(?g), "` + labelsIRI(slot) + `")) }`}})
	var out []string
	for _, r := range rows {
		out = append(out, r["g"])
	}
	return out, err
}

// Slot is the view the held query reads.
func (h *HeldView) Slot() string { return h.ds.slot }
