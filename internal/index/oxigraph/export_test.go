package oxigraph

import (
	"crypto/ed25519"
	"fmt"
	"strconv"

	"context"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"net/url"
	"time"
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

// ViewGraphs names the graphs of slot's view a test compares: the record graph, the union of the claims,
// the rest, the chain graph, the label graph and every scope graph its metadata names.
func (d *Daemon) ViewGraphs(ctx context.Context, slot string) ([]string, error) {
	gs, err := d.claimGraphs(ctx, slot)
	if err != nil {
		return nil, err
	}
	return append([]string{viewIRI(slot), claimsIRI(slot), restIRI(slot), chainIRI(slot), labelsIRI(slot)}, gs...), nil
}

// PreparedView is what prepare answered for a view, for a test.
type PreparedView struct {
	Slot           string
	Named, Scopes  []string
	Graphs         []ClaimGraph
	Registries     int
	KeptWholeQuery bool
}

// Prepare brings cfg's view under keys up to date and says what it holds, for a test.
func (d *Daemon) Prepare(ctx context.Context, cfg *config.Config, keys []ed25519.PublicKey) (*PreparedView, error) {
	p, err := d.prepare(ctx, cfg, keys)
	if err != nil {
		return nil, err
	}
	d.done(ctx, p)
	return &PreparedView{p.slot, p.named, p.scopes, p.graphs, p.registries, p.kept}, nil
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
		q := fmt.Sprintf(`SELECT ?p ?o WHERE { GRAPH <%s> { <%s> ?p ?o FILTER(?p IN (<%sposition>, <%scursor>, <%skey>, <%sarrivals>, <%sheld>, <%sstat>)) } }`,
			indexGraph, reg, kNS, kNS, kNS, kNS, kNS, kNS)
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

// LabelsIRI names slot's label graph, for a test.
func LabelsIRI(slot string) string { return labelsIRI(slot) }

// ClaimsIRI names the union of slot's claims, for a test.
func ClaimsIRI(slot string) string { return claimsIRI(slot) }

// Relabels is how many label graphs were rewritten for other names or tiers so far, for a test.
func Relabels() int64 { return relabels.Load() }

// MakeViewOf writes slot's view from scopes alone (no records, no rest, no chain, no labels), as a build does, for a test
// of the union of the claims.
func (d *Daemon) MakeViewOf(ctx context.Context, slot, key string, scopes map[string][]Quad) error {
	return d.makeView(ctx, slot, key, nil, nil, scopes, nil, nil, builtInfo{})
}

// ScopeGraphIRI names a scope's graph in slot's view.
func ScopeGraphIRI(slot, hex string) string { return scopeGraphIRI(slot, hex) }

// CheckView counts slot's claim nodes in its union and in scopes, as the self-check after a build does.
func (d *Daemon) CheckView(ctx context.Context, slot string, scopes []string) (union, graphs int, err error) {
	return d.checkView(ctx, slot, scopes)
}

// PartialViews counts the views the self-check found not whole; ViewChecks the checks run.
func PartialViews() int64 { return partialViews.Load() }
func ViewChecks() int64   { return viewChecks.Load() }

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
