package oxigraph

// applystep.go is how apply writes a registry it reads into the store: in bounded steps, each step's quads and
// a marker of how far the read got in one load (cockpit-runtime 058fffc9, hub 08.12.). The store applies a load
// as one transaction, which it holds in memory until it commits: a registry of 63,763 records written in one
// load wrote 1.0-1.5 GB of write-ahead log and took the daemon past its 4g limit, and the next read began at
// the first record again, since nothing marked how far the killed one had come.
//
// A step is at most applyStepRecords records (a record with its attribution, or a key's attribution of a record
// held already) or applyStepBytes of their quads, whichever comes first; a single record larger than the bytes
// bound is a step of its own. Each step is two loads, as the whole read was before: what the registry holds (the
// holds, layers and arrival numbers, in urn:kton:index), then the quads of it with the marker
//
//	<urn:kton:reg:<id>> urn:kton:applied "<token> <n>"   (in urn:kton:index)
//
// which says that the first n entries of the read named by token are in the store. The token is a digest of
// everything that decides what the read writes and in what order: the registry, its position and the cursor read
// from, the counter, keys and epoch the index holds, and the entries themselves. A read with the same token
// starts after the highest n written; any other starts at the first entry. The mark that makes the registry
// current (store.go) removes every marker, so markers live only while a read is unfinished.
//
// What a read that died left is never a subset of what the store held before it (the holds and quads are only
// added), and a resumed read decides as the one it resumes did: the graphs the dead read listed are numbered past
// the counter the index holds, so unseen counts them new again, and the steps before the marker are numbered once
// more, in the same order, without being written. A kill between a step's two loads leaves its marker unwritten,
// so the step is written again whole: the same holds with the same numbers, then the quads. The registry stays
// stale until the mark, as before: a query reads what is there (a superset of what it was) and the next read
// goes on.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// appliedP is the predicate of a read's progress marker.
const appliedP = kNS + "applied"

// applyStepRecords and applyStepBytes bound one step of a registry read: at most this many entries, or this many
// bytes of their quads. Variables so a test can make a small registry take several steps.
var (
	applyStepRecords       = 2000
	applyStepBytes   int64 = 8 << 20
)

// applySteps, appliedEntries and applyResumes count the steps written, the entries they wrote, and the reads
// that resumed one that died, for a test.
var applySteps, appliedEntries, applyResumes atomic.Int64

// applyStepHook runs after each step's marker is written, with the entries the read has written so far; an error
// ends the read there as a kill would, for a test.
var applyStepHook func(reg string, written int) error

// applyEntry is one thing a read writes: a record with its attribution (own), or only the attribution a key
// added signed of a record the registry held already.
type applyEntry struct {
	p   projected
	own bool
}

func (e applyEntry) size() int64 {
	n := int64(0)
	if e.own {
		n += int64(len(e.p.own))
	}
	for _, a := range e.p.attr {
		n += int64(len(a))
	}
	return n
}

// applyToken names one read of reg: the same token, the same entries written in the same order with the same
// numbers.
func applyToken(layer, reg, position string, since int, s regState, want map[string]bool, epoch string, entries []applyEntry) string {
	h := sha256.New()
	fmt.Fprintf(h, "apply 1\x00%s\x00%s\x00%s\x00%d\x00%d\x00%s\x00%s\x00", layer, reg, position, since, s.arrivals, s.held, epoch)
	fmt.Fprintf(h, "%s\x00%s\x00", strings.Join(slices.Sorted(maps.Keys(s.keys)), ","), strings.Join(slices.Sorted(maps.Keys(want)), ","))
	for _, e := range entries {
		fmt.Fprintf(h, "%t %s %s %s\x00", e.own, e.p.id, e.p.graph, strings.Join(slices.Sorted(maps.Keys(e.p.attr)), ","))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// appliedSoFar is how many entries of the read token a read that died wrote: the highest marker of it, 0 when
// there is none.
func (d *Daemon) appliedSoFar(ctx context.Context, reg, token string) (int, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?o WHERE { GRAPH <%s> { <%s> <%s> ?o } }`, indexGraph, reg, appliedP)}})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		tok, k, ok := strings.Cut(r["o"], " ")
		if !ok || tok != token {
			continue
		}
		if i, err := strconv.Atoi(k); err == nil && i > n {
			n = i
		}
	}
	return n, nil
}

// unwritten narrows a read's entries to what the registry does not list yet: a record's own quads where fresh has
// its graph, its attribution to a key where freshAttest has that graph. An entry left with neither is dropped. listed
// are the record graphs the registry lists already (read, not fresh), taken before the read numbers anything.
func unwritten(all []applyEntry, fresh, freshAttest map[string]bool) (entries []applyEntry, listed map[string]bool) {
	listed = map[string]bool{}
	entries = make([]applyEntry, 0, len(all))
	for _, e := range all {
		if e.own && !fresh[e.p.graph] {
			listed[e.p.graph] = true
			e.own = false
		}
		var attr map[string][]byte
		for kid, a := range e.p.attr {
			if freshAttest[e.p.attributionGraph(kid)] {
				if attr == nil {
					attr = map[string][]byte{}
				}
				attr[kid] = a
			}
		}
		if !e.own && len(attr) == 0 {
			continue
		}
		e.p.attr = attr
		entries = append(entries, e)
	}
	return entries, listed
}
