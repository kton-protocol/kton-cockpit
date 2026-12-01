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
// registry holds, its own triples in urn:kton:index (holds, attests, position, cursor, keys, held,
// arrivals, generation, resolves, defers, dir, readFor notes), the arrival numbers it gave, and the
// links (urn:kton:links) of claims no other registry resolves or defers. What never goes: urn:kton:observed:*,
// the graphs `cockpit load` keeps (loaded.go), the views and their graphs, and anything another registry
// still holds. A view that lists an evicted registry loses its key mark and its kept file, so the next
// query that wants it builds it whole, and the registry, its state gone, is read from 0.

// The same sweep forgets a view (a slot: one set of registries, trusted keys and templates) that no
// repository read within evictAfter, by the readFor notes a build or a warm query writes for it
// (<urn:kton:view:slot> urn:kton:readFor ...). Removing a source from a configuration makes a new slot and
// leaves the old one's view, which is most of a store's triples, for good. A view with no note is marked
// unreadSince first, as a registry is. Its graphs (the view, its claims, rest, chain, every scope graph
// and staging leftovers), its mark and its kept file go, under the lock its builds take; never the view of
// the build that sweeps, and never one that is being built. The record graphs a view names are the
// registries', not the view's, and stay.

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
}

// SweepReport is what one sweep did.
type SweepReport struct {
	Evicted []EvictedRegistry `json:"evicted"`
	// Views are the view slots dropped, and ViewsNoted those without a note that were marked and kept.
	Views      []EvictedView `json:"views"`
	ViewsNoted int           `json:"viewsNoted"`
	// Noted counts the registries without a read note that were marked unreadSince and kept.
	Noted int `json:"noted"`
	// Skipped says why nothing was swept: another build was running.
	Skipped string `json:"skipped,omitempty"`
}

func (r *SweepReport) String() string {
	if r == nil {
		return ""
	}
	rec := 0
	for _, e := range r.Evicted {
		rec += e.Records
	}
	return fmt.Sprintf("index sweep: %d registries evicted (%d records), %d views dropped, %d marked unread", len(r.Evicted), rec, len(r.Views), r.Noted+r.ViewsNoted)
}

func sweepMarker(dir string) string { return filepath.Join(dir, "sweep") }

// sweepAfterBuild runs the sweep a build ends with, at most once per sweepEvery per index directory.
// It never fails a query: what it cannot do waits for the next build.
func (d *Daemon) sweepAfterBuild(ctx context.Context, slot string, protect []string) *SweepReport {
	sweepsConsidered.Add(1)
	if d.Dir == "" {
		return nil
	}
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
	rep, err := d.sweep(ctx, []string{slot}, protect, evictAfter)
	if err != nil || rep == nil || rep.Skipped != "" {
		return nil
	}
	_ = os.WriteFile(sweepMarker(d.Dir), []byte(now.UTC().Format(time.RFC3339Nano)), 0o644)
	return rep
}

// Sweep forgets the registries that are not in protect and that no repository read within older (see the
// top of this file), whenever it is called. protect are the registry directories the caller reads now.
func (d *Daemon) Sweep(ctx context.Context, protect []string, older time.Duration) (*SweepReport, error) {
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
	rep, err := d.sweep(ctx, nil, ids, older)
	if err == nil && rep.Skipped == "" {
		_ = os.WriteFile(sweepMarker(d.Dir), []byte(readClock().UTC().Format(time.RFC3339Nano)), 0o644)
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
	if err := d.sweepViews(ctx, rep, slots, keep, now, older); err != nil {
		return rep, err
	}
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

	// 2. Record graphs no other registry holds.
	rows, err = sel(fmt.Sprintf(`SELECT ?g ?layer WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sholds> ?g . OPTIONAL { ?g <%[3]slayer> ?layer }
  FILTER NOT EXISTS { ?o <%[3]sholds> ?g FILTER(?o != <%[2]s>) } } }`, indexGraph, reg, kNS))
	if err != nil {
		return ev, false, err
	}
	var recs []map[string]string
	for _, r := range rows {
		if iriOK(r["g"]) {
			recs = append(recs, r)
		}
	}
	for i := 0; i < len(recs); i += 300 {
		var u strings.Builder
		for _, r := range recs[i:min(i+300, len(recs))] {
			g := r["g"]
			drop := []string{g}
			if r["layer"] != "plankton" {
				drop = append(drop, g+"#Head", g+"#assertion", g+"#provenance", g+"#pubinfo")
			}
			for _, x := range drop {
				fmt.Fprintf(&u, "DROP SILENT GRAPH <%s> ;\n", x)
			}
			fmt.Fprintf(&u, "DELETE WHERE { GRAPH <%s> { <%s> ?p ?o } } ;\n", indexGraph, g)
			fmt.Fprintf(&u, "DELETE WHERE { GRAPH <%s> { <%s> <%sholds> <%s> } } ;\n", indexGraph, reg, kNS, g)
			if hex, ok := strings.CutPrefix(g, "https://kton.dev/np/"); ok && r["layer"] == "nekton" {
				fmt.Fprintf(&u, "DELETE WHERE { GRAPH <%s> { <%s%s> ?p ?o } } ;\n", linksGraph, oNS, strings.TrimSuffix(hex, "."))
			}
		}
		if err := d.updateSweep(ctx, strings.TrimSuffix(u.String(), " ;\n")); err != nil {
			return ev, false, err
		}
	}
	ev.Records = len(recs)

	// 3. Attribution graphs no other registry attests.
	rows, err = sel(fmt.Sprintf(`SELECT ?ag WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sattests> ?ag
  FILTER NOT EXISTS { ?o <%[3]sattests> ?ag FILTER(?o != <%[2]s>) } } }`, indexGraph, reg, kNS))
	if err != nil {
		return ev, false, err
	}
	var ags []string
	for _, r := range rows {
		if iriOK(r["ag"]) {
			ags = append(ags, r["ag"])
		}
	}
	for i := 0; i < len(ags); i += 300 {
		var u strings.Builder
		for _, g := range ags[i:min(i+300, len(ags))] {
			fmt.Fprintf(&u, "DROP SILENT GRAPH <%s> ;\nDELETE WHERE { GRAPH <%s> { <%s> ?p ?o } } ;\n", g, indexGraph, g)
			fmt.Fprintf(&u, "DELETE WHERE { GRAPH <%s> { <%s> <%sattests> <%s> } } ;\n", indexGraph, reg, kNS, g)
		}
		if err := d.updateSweep(ctx, strings.TrimSuffix(u.String(), " ;\n")); err != nil {
			return ev, false, err
		}
	}
	ev.Attributions = len(ags)

	// 4. Links of claims no other registry resolves or defers.
	rows, err = sel(fmt.Sprintf(`SELECT DISTINCT ?c WHERE { GRAPH <%[1]s> { { <%[2]s> <%[3]sresolves> ?c } UNION { <%[2]s> <%[3]sdefers> ?c }
  FILTER NOT EXISTS { { ?o <%[3]sresolves> ?c } UNION { ?o <%[3]sdefers> ?c } FILTER(?o != <%[2]s>) } } }`, indexGraph, reg, kNS))
	if err != nil {
		return ev, false, err
	}
	var cs []string
	for _, r := range rows {
		if iriOK(r["c"]) {
			cs = append(cs, r["c"])
		}
	}
	for i := 0; i < len(cs); i += 300 {
		var u strings.Builder
		for _, c := range cs[i:min(i+300, len(cs))] {
			fmt.Fprintf(&u, "DELETE WHERE { GRAPH <%s> { <%s> ?p ?o } } ;\n", linksGraph, c)
			fmt.Fprintf(&u, "DELETE WHERE { GRAPH <%s> { <%s> <%ssettled:%s> ?n } } ;\n", indexGraph, c, kNS, regID)
		}
		if err := d.updateSweep(ctx, strings.TrimSuffix(u.String(), " ;\n")); err != nil {
			return ev, false, err
		}
	}

	// 5. The registry's own state, its read notes and the arrival numbers it gave to graphs another
	// registry also holds. Its position and cursor go last: an eviction that stopped before this still
	// lists the registry, and the next sweep finishes it.
	fin := fmt.Sprintf(`DELETE { GRAPH <%[1]s> { ?n ?p ?o } } WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sreadFor> ?n . ?n ?p ?o } } ;
DELETE WHERE { GRAPH <%[1]s> { ?g <%[3]sarrived:%[4]s> ?n } } ;
DELETE WHERE { GRAPH <%[1]s> { ?c <%[3]ssettled:%[4]s> ?n } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> ?p ?o } }`, indexGraph, reg, kNS, regID)
	if err := d.updateSweep(ctx, fin); err != nil {
		return ev, false, err
	}
	return ev, true, nil
}

// sweepViews drops the views that no repository read within older and that are not slots. A view without a
// note is marked unreadSince and kept.
func (d *Daemon) sweepViews(ctx context.Context, rep *SweepReport, protect []string, keep map[string]bool, now time.Time, older time.Duration) error {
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
	// A view whose registries are all ones the caller reads is a view of the caller's configuration
	// (under some trusted keys): it stays, whoever read it last.
	if len(keep) > 0 {
		if rows, err = d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT ?m ?r WHERE { GRAPH ?m { ?r <%sbuiltAt> ?x } }`, kNS))); err != nil {
			return err
		}
		regs, outside := map[string]bool{}, map[string]bool{}
		for _, r := range rows {
			regs[r["m"]] = true
			if !keep[r["r"]] {
				outside[r["m"]] = true
			}
		}
		slots = slices.DeleteFunc(slots, func(slot string) bool { m := markIRI(slot); return regs[m] && !outside[m] })
		if len(slots) == 0 {
			return nil
		}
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
	var mark strings.Builder
	for _, slot := range slots {
		v := viewIRI(slot)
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
		n, ok, err := d.dropView(ctx, slot)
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

// dropView removes every graph of slot's view, its mark, its kept file and its notes, under the slot's lock
// (the one a build of it holds); a view being built is left.
func (d *Daemon) dropView(ctx context.Context, slot string) (int, bool, error) {
	if err := os.MkdirAll(d.datasetDir(), 0o755); err != nil {
		return 0, false, err
	}
	unlock, held, err := flock.TryLock(filepath.Join(d.datasetDir(), slot+".lock"))
	if err != nil || held {
		return 0, false, err
	}
	defer unlock()
	v := viewIRI(slot)
	rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(?g = <%[1]s> || STRSTARTS(STR(?g), "%[1]s:")) }`, v)))
	if err != nil {
		return 0, false, err
	}
	var u strings.Builder
	n := 0
	for _, r := range rows {
		if iriOK(r["g"]) {
			fmt.Fprintf(&u, "DROP SILENT GRAPH <%s> ;\n", r["g"])
			n++
		}
	}
	// The mark goes after the view: a view without graphs but with its mark would be kept as it is.
	if err := d.updateSweep(ctx, u.String()+fmt.Sprintf("DROP SILENT GRAPH <%s>", markIRI(slot))); err != nil {
		return 0, false, err
	}
	_ = os.Remove(filepath.Join(d.datasetDir(), slot+".json"))
	err = d.updateSweep(ctx, fmt.Sprintf(`DELETE { GRAPH <%[1]s> { ?n ?p ?o } } WHERE { GRAPH <%[1]s> { <%[2]s> <%[3]sreadFor> ?n . ?n ?p ?o } } ;
DELETE WHERE { GRAPH <%[1]s> { <%[2]s> ?p ?o } }`, indexGraph, v, kNS))
	return n, true, err
}
