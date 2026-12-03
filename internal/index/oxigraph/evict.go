package oxigraph

// evict.go forgets the registries no view reads any more. The index is a cache (PRINCIPLES.md,
// principle 6): what it holds of a registry is rebuilt from the registry's signed records, so dropping
// it loses nothing but the time to read it again.
//
// A registry is evicted when
//   - it is not among the registries of the prepare that sweeps (or of the configuration `index sweep`
//     runs in), and
//   - no repository read it within evictAfter. "Read" is a urn:kton:readFor note (registries.go, at most
//     one per registry and root, its minute refreshed at most once a minute). A registry with no note at
//     all was read before the notes were kept: the first sweep that meets it writes
//     <reg> urn:kton:unreadSince "<now>" and keeps it; a later sweep evicts it once that is older than
//     evictAfter and no note has appeared meanwhile. A missing note never means "evict now".
//
// What goes: the registry's attribution graphs no other registry attests, the record graphs no other
// registry holds, its own triples in urn:kton:index (holds, attests, position, stat, cursor, keys, held,
// arrivals, generation, resolves, defers, dir, readFor notes, its attestation digests), the arrival numbers it gave, and the
// links (urn:kton:links) of claims no other registry resolves or defers. What never goes: urn:kton:observed:*,
// the graphs `cockpit load` keeps (loaded.go), the views and their graphs, and anything another registry
// still holds. A view that lists an evicted registry loses its key mark and its kept file, so the next
// query that wants it builds it whole, and the registry, its state gone, is read from 0.

// The same sweep forgets a view (a slot: one set of registries, trusted keys and templates) that no
// repository read within evictAfter, by the readFor notes a build or a warm query writes for it
// (<urn:kton:view:slot> urn:kton:readFor ...). Removing a source from a configuration makes a new slot and
// leaves the old one's view, which is most of a store's triples, for good. A view with no note is marked
// unreadSince first, as a registry is. Its graphs (the view, its claims, chain and reader graph, and staging
// leftovers), its mark and its kept file go, under the lock its builds take, and the shared scope graphs it listed
// that no other reader lists (ADR-025 D2); never the view of
// the build that sweeps, and never one that is being built. The record graphs a view names are the
// registries', not the view's, and stay. A view no repository reads through any more (superseded.go) goes
// sooner: right after the query that moved its last root off it, and at every sweep whatever its age.

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

var (
	// evictAfter is how long no repository may have read a registry for it to be forgotten. A week:
	// a registry that left a configuration is read again when somebody comes back to it, a day or a
	// weekend later, and reading it again costs what its first read cost; a registry unread for a week
	// is one nobody is coming back to soon. Readers note at most once a minute, so "last read" is exact
	// to the minute.
	evictAfter = 7 * 24 * time.Hour
	// sweepEvery is the least time between two sweeps of one index directory that a prepare starts.
	sweepEvery = time.Hour
)

// sweepsConsidered counts the times a prepare asked whether to sweep (a warm query never does), and
// sweepRuns the sweeps that ran.
var sweepsConsidered, sweepRuns atomic.Int64

// EvictedRegistry is what one eviction removed.
type EvictedRegistry struct {
	ID           string `json:"id"`
	Dir          string `json:"dir,omitempty"` // as the read notes recorded it; absent when none did
	Records      int    `json:"records"`       // record graphs dropped (those no other registry holds)
	Attributions int    `json:"attributions"`  // attribution graphs dropped
}

// EvictedView is a view slot dropped, with the graphs it held.
type EvictedView struct {
	Slot   string `json:"slot"`
	Graphs int    `json:"graphs"`
	// Superseded says it went because no repository reads through it any more (superseded.go), not
	// because nobody read it within the sweep's age.
	Superseded bool `json:"superseded,omitempty"`
}

// SweepReport is what one sweep did.
type SweepReport struct {
	Evicted []EvictedRegistry `json:"evicted"`
	// Views are the view slots dropped, and ViewsNoted those without a note that were marked and kept.
	Views      []EvictedView `json:"views"`
	ViewsNoted int           `json:"viewsNoted"`
	// Noted counts the registries without a read note that were marked unreadSince and kept.
	Noted int `json:"noted"`
	// Shared counts the shared scope graphs and reader graph generations no view lists any more that were emptied
	// (ADR-025 D2.6).
	Shared int `json:"shared"`
	// Skipped says why nothing was swept: another build was running.
	Skipped string `json:"skipped,omitempty"`
	// Flushed is the restart that flushed the store's write-ahead log (flush.go), when its log was above the
	// threshold; it is done even when Skipped says nothing else was.
	Flushed *Flushed `json:"flushed,omitempty"`
}

func (r *SweepReport) String() string {
	if r == nil {
		return ""
	}
	rec := 0
	for _, e := range r.Evicted {
		rec += e.Records
	}
	s := fmt.Sprintf("index sweep: %d registries evicted (%d records), %d views dropped, %d shared graphs emptied, %d marked unread", len(r.Evicted), rec, len(r.Views), r.Shared, r.Noted+r.ViewsNoted)
	if r.Flushed != nil {
		s += fmt.Sprintf(", %.2f GB of write-ahead log flushed (daemon restarted in %.0f s)", float64(r.Flushed.WAL)/(1<<30), r.Flushed.Seconds)
	}
	return s
}

func sweepMarker(dir string) string { return filepath.Join(dir, "sweep") }

// sweepAfterBuild runs the sweep a build ends with, at most once per sweepEvery per index directory.
// It never fails a query: what it cannot do waits for the next build.
//
// After it, due or not, a store whose write-ahead log is above flushThreshold is flushed (flush.go): the check is
// a stat of the log's files, and the log grows with every build, not once an hour.
func (d *Daemon) sweepAfterBuild(ctx context.Context, slot string, protect []string) *SweepReport {
	sweepsConsidered.Add(1)
	if d.Dir == "" {
		return nil
	}
	rep := d.sweepIfDue(ctx, slot, protect)
	// Not cut off with the query that built: a flush stopped halfway leaves the daemon down until the next query.
	if f := d.flushIfLarge(context.WithoutCancel(ctx)); f != nil {
		if rep == nil {
			rep = &SweepReport{Evicted: []EvictedRegistry{}, Views: []EvictedView{}}
		}
		rep.Flushed = f
	}
	return rep
}

// sweepIfDue is the sweep a build ends with when one is due.
func (d *Daemon) sweepIfDue(ctx context.Context, slot string, protect []string) *SweepReport {
	now := readClock()
	due := func() bool {
		b, err := os.ReadFile(sweepMarker(d.Dir))
		if err != nil {
			return true
		}
		last, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
		return err != nil || now.Sub(last) >= sweepEvery
	}
	if !due() {
		return nil
	}
	unlock, held, err := flock.TryLock(filepath.Join(d.Dir, "sweep.lock"))
	if err != nil || held {
		return nil
	}
	defer unlock()
	if !due() { // another process swept while this one took the lock
		return nil
	}
	began := time.Now()
	rep, err := d.sweep(ctx, []string{slot}, protect, evictAfter)
	if err != nil || rep == nil || rep.Skipped != "" {
		return nil
	}
	if len(rep.Evicted)+len(rep.Views)+rep.Shared > 0 {
		fmt.Fprintf(os.Stderr, "index: swept %d registries, %d views, %d shared graphs in %.1f s\n", len(rep.Evicted), len(rep.Views), rep.Shared, time.Since(began).Seconds())
	}
	_ = os.WriteFile(sweepMarker(d.Dir), []byte(now.UTC().Format(time.RFC3339Nano)), 0o644)
	return rep
}

// Sweep forgets the registries that are not in protect and that no repository read within older (see the
// top of this file), whenever it is called. protect are the registry directories the caller reads now.
func (d *Daemon) Sweep(ctx context.Context, protect, protectSlots []string, older time.Duration) (*SweepReport, error) {
	if d.Dir == "" {
		return nil, fmt.Errorf("this index is not one the cockpit keeps (index.url): sweep it where it runs")
	}
	ids := make([]string, len(protect))
	for i, dir := range protect {
		ids[i] = regIRI(dir)
	}
	unlock, err := flock.Lock(filepath.Join(d.Dir, "sweep.lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	rep, err := d.sweep(ctx, protectSlots, ids, older)
	if err == nil && rep.Skipped == "" {
		_ = os.WriteFile(sweepMarker(d.Dir), []byte(readClock().UTC().Format(time.RFC3339Nano)), 0o644)
	}
	if err == nil {
		rep.Flushed = d.flushIfLarge(context.WithoutCancel(ctx))
	}
	return rep, err
}

func iriOK(s string) bool { return s != "" && !strings.ContainsAny(s, "<>\"{}|\\^`\n\r\t ") }

func (d *Daemon) sweep(ctx context.Context, slots, protect []string, older time.Duration) (*SweepReport, error) {
	sweepRuns.Add(1)
	rep := &SweepReport{Evicted: []EvictedRegistry{}, Views: []EvictedView{}}
	// A build of another view may have read a registry and not yet taken its records: while one runs,
	// nothing is evicted.
	for _, b := range BuildsRunning(d.Dir, "") {
		if !slices.Contains(slots, b.Slot) || b.PID != os.Getpid() {
			rep.Skipped = "a build is running"
			return rep, nil
		}
	}
	now := readClock()
	keep := map[string]bool{}
	for _, r := range protect {
		keep[r] = true
	}
	cut := func(q string) ([]map[string]string, error) {
		return d.selectCSV(ctx, mapForm(q))
	}
	rows, err := cut(fmt.Sprintf(`SELECT DISTINCT ?r WHERE { GRAPH <%[1]s> { { ?r <%[2]scursor> ?x } UNION { ?r <%[2]sposition> ?x } UNION { ?r <%[2]sreadFor> ?x } UNION { ?r <%[2]sunreadSince> ?x } } }`, indexGraph, kNS))
	if err != nil {
		return nil, err
	}
	var universe []string
	for _, r := range rows {
		if strings.HasPrefix(r["r"], kNS+"reg:") && iriOK(r["r"]) && !keep[r["r"]] {
			universe = append(universe, r["r"])
		}
	}
	lastRead, dirs := map[string]time.Time{}, map[string]string{}
	unparsable := map[string]bool{}
	if rows, err = cut(fmt.Sprintf(`SELECT ?r ?at WHERE { GRAPH <%[1]s> { ?r <%[2]sreadFor> ?n . ?n <%[2]slastRead> ?at } }`, indexGraph, kNS)); err != nil {
		return nil, err
	}
	for _, r := range rows {
		t, err := time.Parse("2006-01-02T15:04Z", r["at"])
		if err != nil {
			unparsable[r["r"]] = true // cannot judge it: keep
			continue
		}
		if t.After(lastRead[r["r"]]) {
			lastRead[r["r"]] = t
		}
	}
	unread := map[string]time.Time{}
	if rows, err = cut(fmt.Sprintf(`SELECT ?r ?t WHERE { GRAPH <%[1]s> { ?r <%[2]sunreadSince> ?t } }`, indexGraph, kNS)); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if t, err := time.Parse(time.RFC3339, r["t"]); err == nil {
			unread[r["r"]] = t
		} else {
			unparsable[r["r"]] = true
		}
	}
	if rows, err = cut(fmt.Sprintf(`SELECT ?r ?d WHERE { GRAPH <%[1]s> { ?r <%[2]sdir> ?d } }`, indexGraph, kNS)); err != nil {
		return nil, err
	}
	for _, r := range rows {
		dirs[r["r"]] = r["d"]
	}
	// A registry the caller reads is read: whatever mark it carried goes.
	if len(protect) > 0 {
		var del strings.Builder
		for _, r := range protect {
			if iriOK(r) {
				fmt.Fprintf(&del, "DELETE WHERE { GRAPH <%s> { <%s> <%sunreadSince> ?t } } ;\n", indexGraph, r, kNS)
			}
		}
		if del.Len() > 0 {
			if err := d.updateSweep(ctx, strings.TrimSuffix(del.String(), " ;\n")); err != nil {
				return nil, err
			}
		}
	}
	var mark strings.Builder
	var todo []string
	for _, r := range universe {
		if unparsable[r] {
			continue
		}
		if t, ok := lastRead[r]; ok {
			if !now.Before(t.Add(older)) {
				todo = append(todo, r)
			}
			continue
		}
		if t, ok := unread[r]; ok {
			if !now.Before(t.Add(older)) {
				todo = append(todo, r)
			}
			continue
		}
		fmt.Fprintf(&mark, "<%s> <%sunreadSince> %s <%s> .\n", r, kNS, nqLit(now.UTC().Format(time.RFC3339)), indexGraph)
		rep.Noted++
	}
	if mark.Len() > 0 {
		if err := d.load(ctx, "application/n-quads", mark.String()); err != nil {
			return nil, err
		}
	}
	if err := d.sweepViews(ctx, rep, slots, now, older); err != nil {
		return rep, err
	}
	// What no view lists any more and nothing else empties (ADR-025 D2.6, shared.go), after the views that went
	// let theirs go.
	n, err := d.sweepShared(ctx, slots)
	rep.Shared += n
	if err != nil {
		return rep, err
	}
	d.sweepReadersLocks(ctx, slots)
	for _, r := range todo {
		ev, ok, err := d.evict(ctx, r)
		if err != nil {
			return rep, err
		}
		if ok {
			ev.Dir = dirs[r]
			rep.Evicted = append(rep.Evicted, ev)
		}
	}
	return rep, nil
}

func mapForm(q string) url.Values { return url.Values{"query": {q}} }

func (d *Daemon) updateSweep(ctx context.Context, u string) error {
	_, err := d.request(ctx, "/update", "", "update", u)
	return err
}

// evictHook is called between an eviction's selection of the records to drop and the updates that drop them,
// for a test.
var evictHook func(reg string)

// evict removes one registry, under the lock a read of it takes. ok is false when somebody reads it now.
func (d *Daemon) evict(ctx context.Context, reg string) (ev EvictedRegistry, ok bool, err error) {
	regID := strings.TrimPrefix(reg, kNS+"reg:")
	unlock, held, err := flock.TryLock(filepath.Join(d.Dir, regID+".lock"))
	if err != nil || held {
		return ev, false, err
	}
	defer unlock()
	ev.ID = reg
	sel := func(q string) ([]map[string]string, error) { return d.selectCSV(ctx, mapForm(q)) }

	// 1. A view that lists the registry cannot be kept or patched any more: its registry's counters start
	// again. Without its key mark it is built whole, and the registry read from 0.
	rows, err := sel(fmt.Sprintf(`SELECT DISTINCT ?m WHERE { GRAPH ?m { <%s> <%sbuiltAt> ?x } }`, reg, kNS))
	if err != nil {
		return ev, false, err
	}
	for _, r := range rows {
		slot := strings.TrimPrefix(r["m"], kNS+"view-of:")
		if r["m"] == slot || !iriOK(r["m"]) {
			continue
		}
		if err := d.updateSweep(ctx, fmt.Sprintf(`DELETE WHERE { GRAPH <%s> { <%s> <%skey> ?k } }`, r["m"], viewIRI(slot), kNS)); err != nil {
			return ev, false, err
		}
		_ = os.Remove(filepath.Join(d.datasetDir(), slot+".json"))
	}

	// 2. Record graphs no other registry holds. What is dropped is decided inside the update that drops it:
	// a registry that comes to hold the record between the selection and the update (evictHook) keeps it.
	// The selection only says what to try; one update request is one transaction.
	rows, err = sel(fmt.Sprintf(`SELECT ?g ?layer WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sholds> ?g . OPTIONAL { ?g <%[3]slayer> ?layer } } }`, indexGraph, reg, kNS))
	if err != nil {
		return ev, false, err
	}
	var recs []map[string]string
	for _, r := range rows {
		if iriOK(r["g"]) {
			recs = append(recs, r)
		}
	}
	if evictHook != nil {
		evictHook(reg)
	}
	for i := 0; i < len(recs); i += 100 {
		var vals, claims strings.Builder
		for _, r := range recs[i:min(i+100, len(recs))] {
			g := r["g"]
			graphs := []string{g}
			if r["layer"] != "plankton" {
				graphs = append(graphs, g+"#Head", g+"#assertion", g+"#provenance", g+"#pubinfo")
			}
			for _, x := range graphs {
				fmt.Fprintf(&vals, " (<%s> <%s>)", x, g)
			}
			if hex, ok := strings.CutPrefix(g, "https://kton.dev/np/"); ok && r["layer"] == "nekton" {
				fmt.Fprintf(&claims, " (<%s%s> <%s>)", oNS, strings.TrimSuffix(hex, "."), g)
			}
		}
		notHeld := fmt.Sprintf(`FILTER NOT EXISTS { GRAPH <%s> { ?other <%sholds> ?base FILTER(?other != <%s>) } }`, indexGraph, kNS, reg)
		// This registry's own holds go with the batch, whoever else holds the record.
		u := fmt.Sprintf(`DELETE { GRAPH ?g { ?s ?p ?o } } WHERE { VALUES (?g ?base) {%[1]s } %[2]s GRAPH ?g { ?s ?p ?o } } ;
DELETE { GRAPH <%[3]s> { ?base ?p ?o } } WHERE { VALUES (?g ?base) {%[1]s } %[2]s GRAPH <%[3]s> { ?base ?p ?o } } ;
DELETE { GRAPH <%[3]s> { <%[4]s> <%[5]sholds> ?base } } WHERE { VALUES (?g ?base) {%[1]s } GRAPH <%[3]s> { <%[4]s> <%[5]sholds> ?base } }`,
			vals.String(), notHeld, indexGraph, reg, kNS)
		if claims.Len() > 0 {
			u += fmt.Sprintf(` ;
DELETE { GRAPH <%[1]s> { ?c ?p ?o } } WHERE { VALUES (?c ?base) {%[2]s } %[3]s GRAPH <%[1]s> { ?c ?p ?o } }`, linksGraph, claims.String(), notHeld)
		}
		if err := d.updateSweep(ctx, u); err != nil {
			return ev, false, err
		}
	}
	ev.Records = len(recs)

	// 3. Attribution graphs no other registry attests, decided inside the update as above.
	rows, err = sel(fmt.Sprintf(`SELECT ?ag WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sattests> ?ag } }`, indexGraph, reg, kNS))
	if err != nil {
		return ev, false, err
	}
	var ags []string
	for _, r := range rows {
		if iriOK(r["ag"]) {
			ags = append(ags, r["ag"])
		}
	}
	for i := 0; i < len(ags); i += 100 {
		var vals strings.Builder
		for _, g := range ags[i:min(i+100, len(ags))] {
			fmt.Fprintf(&vals, " (<%s> <%s>)", g, g)
		}
		notAttested := fmt.Sprintf(`FILTER NOT EXISTS { GRAPH <%s> { ?other <%sattests> ?base FILTER(?other != <%s>) } }`, indexGraph, kNS, reg)
		u := fmt.Sprintf(`DELETE { GRAPH ?g { ?s ?p ?o } } WHERE { VALUES (?g ?base) {%[1]s } %[2]s GRAPH ?g { ?s ?p ?o } } ;
DELETE { GRAPH <%[3]s> { ?base ?p ?o } } WHERE { VALUES (?g ?base) {%[1]s } %[2]s GRAPH <%[3]s> { ?base ?p ?o } } ;
DELETE { GRAPH <%[3]s> { <%[4]s> <%[5]sattests> ?base } } WHERE { VALUES (?g ?base) {%[1]s } GRAPH <%[3]s> { <%[4]s> <%[5]sattests> ?base } }`,
			vals.String(), notAttested, indexGraph, reg, kNS)
		if err := d.updateSweep(ctx, u); err != nil {
			return ev, false, err
		}
	}
	ev.Attributions = len(ags)

	// 4. Links of claims no other registry resolves or defers, decided inside the update.
	rows, err = sel(fmt.Sprintf(`SELECT DISTINCT ?c WHERE { GRAPH <%[1]s> { { <%[2]s> <%[3]sresolves> ?c } UNION { <%[2]s> <%[3]sdefers> ?c } } }`, indexGraph, reg, kNS))
	if err != nil {
		return ev, false, err
	}
	var cs []string
	for _, r := range rows {
		if iriOK(r["c"]) {
			cs = append(cs, r["c"])
		}
	}
	for i := 0; i < len(cs); i += 100 {
		var vals strings.Builder
		for _, c := range cs[i:min(i+100, len(cs))] {
			fmt.Fprintf(&vals, " <%s>", c)
		}
		none := fmt.Sprintf(`FILTER NOT EXISTS { GRAPH <%s> { { ?other <%sresolves> ?c } UNION { ?other <%sdefers> ?c } FILTER(?other != <%s>) } }`, indexGraph, kNS, kNS, reg)
		u := fmt.Sprintf(`DELETE { GRAPH <%[1]s> { ?c ?p ?o } } WHERE { VALUES ?c {%[2]s } %[3]s GRAPH <%[1]s> { ?c ?p ?o } } ;
DELETE { GRAPH <%[4]s> { ?c <%[5]ssettled:%[6]s> ?n } } WHERE { VALUES ?c {%[2]s } GRAPH <%[4]s> { ?c <%[5]ssettled:%[6]s> ?n } }`,
			linksGraph, vals.String(), none, indexGraph, kNS, regID)
		if err := d.updateSweep(ctx, u); err != nil {
			return ev, false, err
		}
	}

	// 5. The registry's own state, its read notes and the arrival numbers it gave to graphs another
	// registry also holds. Its position and cursor go last: an eviction that stopped before this still
	// lists the registry, and the next sweep finishes it.
	fin := fmt.Sprintf(`DELETE { GRAPH <%[1]s> { ?n ?p ?o } } WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sreadFor> ?n . ?n ?p ?o } } ;
DELETE { GRAPH <%[1]s> { ?n ?p ?o } } WHERE { GRAPH <%[1]s> { ?n <%[5]s> <%[2]s> ; ?p ?o } } ;
DELETE WHERE { GRAPH <%[1]s> { ?g <%[3]sarrived:%[4]s> ?n } } ;
DELETE WHERE { GRAPH <%[1]s> { ?c <%[3]ssettled:%[4]s> ?n } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> ?p ?o } }`, indexGraph, reg, kNS, regID, aRegP)
	if err := d.updateSweep(ctx, fin); err != nil {
		return ev, false, err
	}
	return ev, true, nil
}

// sweepViews drops the views that no repository read within older and that are not slots. A view without a
// note is marked unreadSince and kept.
func (d *Daemon) sweepViews(ctx context.Context, rep *SweepReport, protect []string, now time.Time, older time.Duration) error {
	// Shared graphs their last reader let go while a query still read them (shared.go).
	rep.Shared += d.dropPending(ctx, "")
	rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT DISTINCT ?m WHERE { GRAPH ?m { { ?v <%[1]skey> ?x } UNION { ?v <%[1]sdefHash> ?x } UNION { ?v <%[1]sfingerprint> ?x } } }`, kNS)))
	if err != nil {
		return err
	}
	var slots []string
	for _, r := range rows {
		if slot, ok := strings.CutPrefix(r["m"], kNS+"view-of:"); ok && iriOK(slot) && !slices.Contains(protect, slot) {
			slots = append(slots, slot)
		}
	}
	if len(slots) == 0 {
		return nil
	}
	last, unread := map[string]time.Time{}, map[string]time.Time{}
	bad := map[string]bool{}
	if rows, err = d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT ?v ?at WHERE { GRAPH <%[1]s> { ?v <%[2]sreadFor> ?n . ?n <%[2]slastRead> ?at FILTER(STRSTARTS(STR(?v), "%[2]sview:")) } }`, indexGraph, kNS))); err != nil {
		return err
	}
	for _, r := range rows {
		if t, err := time.Parse("2006-01-02T15:04Z", r["at"]); err != nil {
			bad[r["v"]] = true
		} else if t.After(last[r["v"]]) {
			last[r["v"]] = t
		}
	}
	if rows, err = d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT ?v ?t WHERE { GRAPH <%[1]s> { ?v <%[2]sunreadSince> ?t FILTER(STRSTARTS(STR(?v), "%[2]sview:")) } }`, indexGraph, kNS))); err != nil {
		return err
	}
	for _, r := range rows {
		if t, err := time.Parse(time.RFC3339, r["t"]); err == nil {
			unread[r["v"]] = t
		} else {
			bad[r["v"]] = true
		}
	}
	// A superseded view goes whatever its age (superseded.go).
	gone := map[string]bool{}
	if dropSuperseded {
		if gone, err = d.supersededViews(ctx); err != nil {
			return err
		}
	}
	var mark strings.Builder
	for _, slot := range slots {
		v := viewIRI(slot)
		if gone[slot] {
			n, ok, err := d.dropView(ctx, slot, d.isSuperseded)
			if err != nil {
				return err
			}
			if ok {
				rep.Views = append(rep.Views, EvictedView{Slot: slot, Graphs: n, Superseded: true})
			}
			continue
		}
		if bad[v] {
			continue
		}
		t, ok := last[v]
		if !ok {
			if t, ok = unread[v]; !ok {
				fmt.Fprintf(&mark, "<%s> <%sunreadSince> %s <%s> .\n", v, kNS, nqLit(now.UTC().Format(time.RFC3339)), indexGraph)
				rep.ViewsNoted++
				continue
			}
		}
		if now.Before(t.Add(older)) {
			continue
		}
		n, ok, err := d.dropView(ctx, slot, nil)
		if err != nil {
			return err
		}
		if ok {
			rep.Views = append(rep.Views, EvictedView{Slot: slot, Graphs: n})
		}
	}
	if mark.Len() > 0 {
		return d.load(ctx, "application/n-quads", mark.String())
	}
	return nil
}

// dropChunk is how many triples one update takes out of a big graph. DROP GRAPH of a view's scope graph (tens of
// thousands of claims) is one transaction that holds all of its deletions at once: dropping a view with 20k
// claims peaked at 2.19 GiB of the daemon's memory (cockpit-runtime), which a daemon under index.memory is
// killed for. Chunks of this size are separate transactions.
const dropChunk = 20000

// dropChunked empties graph g in transactions of dropChunk triples.
func (d *Daemon) dropChunked(ctx context.Context, g string) error {
	for {
		if err := d.updateSweep(ctx, fmt.Sprintf(`DELETE { GRAPH <%[1]s> { ?s ?p ?o } } WHERE { { SELECT ?s ?p ?o WHERE { GRAPH <%[1]s> { ?s ?p ?o } } LIMIT %[2]d } }`, g, dropChunk)); err != nil {
			return err
		}
		n, err := d.count(ctx, fmt.Sprintf(`SELECT (COUNT(*) AS ?n) WHERE { { SELECT * WHERE { GRAPH <%s> { ?s ?p ?o } } LIMIT 1 } }`, g))
		if err != nil {
			return err
		}
		if n == 0 { // the emptied graph's name goes too
			return d.updateSweep(ctx, "DROP SILENT GRAPH <"+g+">")
		}
	}
}

// dropView removes every graph of slot's view, its mark, its kept file and its notes, under the lock a query
// holds while it reads the view (superseded.go) and the slot's lock (the one a build of it holds); a view a
// query reads or that is being built is left. still, when given, is asked under both locks whether the view
// is still to go.
func (d *Daemon) dropView(ctx context.Context, slot string, still func(context.Context, string) (bool, error)) (int, bool, error) {
	if err := os.MkdirAll(d.datasetDir(), 0o755); err != nil {
		return 0, false, err
	}
	unread, held, err := flock.TryLock(d.readersLock(slot))
	if err != nil || held {
		return 0, false, err
	}
	defer unread()
	unlock, held, err := flock.TryLock(filepath.Join(d.datasetDir(), slot+".lock"))
	if err != nil || held {
		return 0, false, err
	}
	defer unlock()
	if still != nil {
		if ok, err := still(ctx, slot); err != nil || !ok {
			return 0, false, err
		}
	}
	v := viewIRI(slot)
	rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(?g = <%[1]s> || STRSTARTS(STR(?g), "%[1]s:")) }`, v)))
	if err != nil {
		return 0, false, err
	}
	n := 0
	for _, r := range rows {
		if iriOK(r["g"]) {
			if err := d.dropChunked(ctx, r["g"]); err != nil {
				return 0, false, err
			}
			n++
		}
	}
	// The shared scope graphs it lists (ADR-025 D2) are released after its mark goes: those no other mark lists
	// are unregistered and emptied (shared.go).
	listed, err := d.readListings(ctx, slot)
	if err != nil {
		return 0, false, err
	}
	// The mark goes after the view: a view without graphs but with its mark would be kept as it is.
	if err := d.updateSweep(ctx, fmt.Sprintf("DROP SILENT GRAPH <%s>", markIRI(slot))); err != nil {
		return 0, false, err
	}
	_ = os.Remove(filepath.Join(d.datasetDir(), slot+".json"))
	if err := d.releaseListed(ctx, slot, listed); err != nil {
		return 0, false, err
	}
	// A root whose current view this was (one nobody read for evictAfter) loses its node; its marker still
	// names the view, so its next move finds it.
	err = d.updateSweep(ctx, fmt.Sprintf(`DELETE { GRAPH <%[1]s> { ?n ?p ?o } } WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sreadFor> ?n . ?n ?p ?o } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> ?p ?o } } ;
DELETE { GRAPH <%[1]s> { ?r ?p ?o } } WHERE { GRAPH <%[1]s> { ?r <%[3]scurrent> <%[2]s> . ?r ?p ?o } }`, indexGraph, v, kNS))
	if err == nil {
		// Its readers' lock goes with it, removed while held exclusively: a query that waited on it holds it only
		// while it is the file at its path (flock), so it takes the one made there next, which a later drop sees.
		_ = os.Remove(d.readersLock(slot))
	}
	return n, true, err
}

// sweepReadersLocks removes the readers' locks of views that are gone (one per view ever built, kept before a drop
// removed its own), each while holding it exclusively, as dropView does; one a query holds stays. protect are the
// views of the build that sweeps.
func (d *Daemon) sweepReadersLocks(ctx context.Context, protect []string) {
	entries, err := os.ReadDir(filepath.Join(d.Dir, "readers"))
	if err != nil {
		return
	}
	rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT DISTINCT ?m WHERE { GRAPH ?m { } FILTER(STRSTARTS(STR(?m), "%sview-of:")) }`, kNS)))
	if err != nil {
		return
	}
	marked := map[string]bool{}
	for _, r := range rows {
		marked[strings.TrimPrefix(r["m"], kNS+"view-of:")] = true
	}
	for _, e := range entries {
		slot, ok := strings.CutSuffix(e.Name(), ".lock")
		if !ok || marked[slot] || slices.Contains(protect, slot) {
			continue
		}
		unlock, held, err := flock.TryLock(d.readersLock(slot))
		if err != nil || held {
			continue
		}
		_ = os.Remove(d.readersLock(slot))
		unlock()
		readersLocksRemoved.Add(1)
	}
}

// readersLocksRemoved counts the readers' locks of gone views the sweep removed, for a test.
var readersLocksRemoved atomic.Int64
