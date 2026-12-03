package oxigraph

// attest.go is the a(reg, S, k) of ADR-025 D2.1: per nekton registry, per scope and per key, a digest of the
// attribution graphs by that key of the scope's claims the registry attests. A shared scope graph's identity is
// computed from these rows (shared.go), so it names what the reader's trusted keys verify in the scope and never
// a registry's path. apply writes them for the scopes a read touched, machine-wide and once per registry change,
// in the same update as the rest of its bookkeeping.
//
// The digest is the XOR of sha256 of each attribution graph's name. An attribution graph is named by its claim and
// its key (nanopub.AttributionGraph) and the claim's graphs by the claim id, so the set of names is the set of
// (claim, key) pairs the registry attests, and the digest of a set is updated by the graphs a read brings for the
// first time. A full read (from 0) writes every row again. Equal digests mean equal sets up to a collision of
// sha256 sums; the index decides nothing (PRINCIPLES.md, principle 6), and every answer stays checkable against
// the signed records.
//
// In urn:kton:index, one node per (registry, scope, key):
//
//	<urn:kton:att:<registry>:<scope hex or ->:<keyid>> urn:kton:aReg <registry> ; urn:kton:aScope "<scope hex or ->" ;
//	    urn:kton:aKey "<keyid>" ; urn:kton:aDigest "<hex>" .

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

const (
	attPrefix = kNS + "att:"
	aRegP     = kNS + "aReg"
	aScopeP   = kNS + "aScope"
	aKeyP     = kNS + "aKey"
	aDigestP  = kNS + "aDigest"
	// digestedP marks a registry whose rows were written counting each attribution graph once. Rows written before
	// (a read from 0 XORed a graph twice when two feed lines of one claim carried the same key's signature) are not
	// corrected by a read from the cursor, which only XORs in what is new; a registry without the mark is read from 0
	// once, which writes its rows again.
	digestedP = kNS + "digested"
)

// attKey is one row's (scope, keyid).
type attKey struct{ scope, kid string }

func attNode(reg string, k attKey) string {
	return attPrefix + strings.TrimPrefix(reg, kNS+"reg:") + ":" + k.scope + ":" + k.kid
}

// attestDigests are the XOR digests, per (scope, key), of the attribution graphs of the nekton records ps, each
// filed under its claim's scope as chain states it (a seed is its own scope; a claim with none is Unscoped), each
// graph once however many of ps carry it. only, when not nil, keeps the attribution graphs it names.
func attestDigests(ps []projected, chain []chainRecord, only map[string]bool) map[attKey][32]byte {
	scope := map[string]string{}
	for _, c := range chain {
		if c.scope != "" {
			scope[c.hex] = c.scope
		}
	}
	out := map[attKey][32]byte{}
	counted := map[string]bool{} // a claim's co-signature is a line of its own: each attribution graph counts once
	for _, p := range ps {
		if p.layer != "nekton" {
			continue
		}
		h := strings.ToLower(strings.TrimPrefix(p.id, "sha256:"))
		s := scope[h]
		if s == "" {
			s = Unscoped
		}
		for kid := range p.attr {
			g := p.attributionGraph(kid)
			if (only != nil && !only[g]) || counted[g] {
				continue
			}
			counted[g] = true
			k := attKey{s, kid}
			out[k] = xorSum(out[k], sha256.Sum256([]byte(g)))
		}
	}
	return out
}

func xorSum(a, b [32]byte) [32]byte {
	for i := range a {
		a[i] ^= b[i]
	}
	return a
}

// attestUpdate is what brings reg's rows to this read: del, to run before the mark; ins, N-Triples to write with
// the mark under the store's epoch. A full read replaces every row of reg; an incremental one XORs what it
// brought into the rows it touched.
func (d *Daemon) attestUpdate(ctx context.Context, reg string, full bool, brought map[attKey][32]byte) (del, ins string, err error) {
	var dl, in strings.Builder
	rows := map[attKey][32]byte{}
	if full {
		fmt.Fprintf(&dl, "DELETE { GRAPH <%[1]s> { ?n ?p ?o } } WHERE { GRAPH <%[1]s> { ?n <%[2]s> <%[3]s> ; ?p ?o } } ;\n", indexGraph, aRegP, reg)
		rows = brought
	} else if len(brought) > 0 {
		old, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?s ?k ?d WHERE { GRAPH <%s> { ?n <%s> <%s> ; <%s> ?s ; <%s> ?k ; <%s> ?d } }`,
			indexGraph, aRegP, reg, aScopeP, aKeyP, aDigestP)}})
		if err != nil {
			return "", "", err
		}
		have := map[attKey][32]byte{}
		for _, r := range old {
			var b [32]byte
			if x, err := hex.DecodeString(r["d"]); err == nil && len(x) == 32 {
				copy(b[:], x)
			}
			have[attKey{r["s"], r["k"]}] = b
		}
		for k, b := range brought {
			rows[k] = xorSum(have[k], b)
			fmt.Fprintf(&dl, "DELETE WHERE { GRAPH <%s> { <%s> <%s> ?d } } ;\n", indexGraph, attNode(reg, k), aDigestP)
		}
	}
	var zero [32]byte
	for _, k := range slices.SortedFunc(maps.Keys(rows), func(a, b attKey) int { return strings.Compare(a.scope+" "+a.kid, b.scope+" "+b.kid) }) {
		b := rows[k]
		if b == zero {
			continue
		}
		n := attNode(reg, k)
		fmt.Fprintf(&in, "<%s> <%s> <%s> .\n<%s> <%s> %s .\n<%s> <%s> %s .\n<%s> <%s> %s .\n",
			n, aRegP, reg, n, aScopeP, nqLit(k.scope), n, aKeyP, nqLit(k.kid), n, aDigestP, nqLit(hex.EncodeToString(b[:])))
	}
	return dl.String(), in.String(), nil
}

// attestRows are the rows of regs, per scope: each (keyid, digest) the scope's claims are attested under in one of
// them, as "keyid=digest", for the keys trusted names. scopes, when not empty, narrows it to those scopes.
func (d *Daemon) attestRows(ctx context.Context, regs, scopes []string, trusted map[string]bool) (map[string][]string, error) {
	if len(regs) == 0 {
		return map[string][]string{}, nil
	}
	rv := make([]string, len(regs))
	for i, r := range regs {
		rv[i] = "<" + r + ">"
	}
	sv := ""
	if len(scopes) > 0 {
		lits := make([]string, len(scopes))
		for i, s := range scopes {
			lits[i] = nqLit(s)
		}
		sv = "VALUES ?s { " + strings.Join(lits, " ") + " } "
	}
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?s ?k ?d WHERE { GRAPH <%s> { VALUES ?reg { %s } %s?n <%s> ?reg ; <%s> ?s ; <%s> ?k ; <%s> ?d } }`,
		indexGraph, strings.Join(rv, " "), sv, aRegP, aScopeP, aKeyP, aDigestP)}})
	if err != nil {
		return nil, err
	}
	set := map[string]map[string]bool{}
	for _, r := range rows {
		if !trusted[r["k"]] {
			continue
		}
		if set[r["s"]] == nil {
			set[r["s"]] = map[string]bool{}
		}
		set[r["s"]][r["k"]+"="+r["d"]] = true
	}
	out := map[string][]string{}
	for s, m := range set {
		out[s] = slices.Sorted(maps.Keys(m))
	}
	return out, nil
}
