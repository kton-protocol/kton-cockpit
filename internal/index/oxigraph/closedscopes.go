package oxigraph

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	nregistry "kton.dev/nekton/registry"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/closed"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ADR-023. A closed scope is left out of a view: its claims are no nodes, in no scope graph, not in the
// union of the claims and not counted, and its place is a stub in the view's rest graph that says it
// exists, who closed it, when, at which head, and how many claims it holds. Whether a scope is closed is
// internal/closed's judgment, from the kernel; this file only applies it to what the index builds.
//
// What the store keeps is another matter: the records of a closed scope are read into it like any
// others (the kernel's read has no way yet to skip a scope's file, ADR-023 D2), and stay there. The view,
// which is what a query reads, does not hold them, so memory and query cost fall, read cost does not.

// ClosedScope is a closed scope a view leaves out, as its stub says it.
type ClosedScope struct {
	Seed   string `json:"seed"`
	Label  string `json:"label,omitempty"`
	Parent string `json:"parent,omitempty"`
	// By is the keyid of the key that closed it and ByName that key's name; At and Head are the time and
	// the head the close states; Close is the claim that closed it.
	By     string `json:"by,omitempty"`
	ByName string `json:"byName,omitempty"`
	At     string `json:"at,omitempty"`
	Head   string `json:"head,omitempty"`
	Close  string `json:"close,omitempty"`
	// Claims is how many claims the kernel admits in the scope (the seed not counted).
	Claims int `json:"claims"`
}

// ClosedRef is how an answer names a scope it left out: enough to find it and to load it.
type ClosedRef struct {
	Seed  string `json:"seed"`
	Label string `json:"label,omitempty"`
}

// LeftOut are the scopes a view leaves out under set: the effective closed ones.
func LeftOut(set *closed.Set) []ClosedScope {
	var out []ClosedScope
	for _, c := range set.Effective() {
		out = append(out, ClosedScope{Seed: c.Seed, Label: c.Label, Parent: c.Parent, By: c.Close.Signer, ByName: c.Close.SignerName,
			At: c.Close.When, Head: c.Close.Head, Close: c.Close.ID, Claims: c.Records})
	}
	return out
}

// Refs names the scopes an answer left out.
func Refs(cs []ClosedScope) []ClosedRef {
	var out []ClosedRef
	for _, c := range cs {
		out = append(out, ClosedRef{Seed: c.Seed, Label: c.Label})
	}
	return out
}

func closedSeeds(cs []ClosedScope) map[string]bool {
	out := map[string]bool{}
	for _, c := range cs {
		out[closed.Hex(c.Seed)] = true
	}
	return out
}

// closedDigest names the scopes left out, for a view's fingerprint: closing, reopening, or a close
// voided changes it, and a patch built for another set is a full build instead.
func closedDigest(cs []ClosedScope) string {
	set := &closed.Set{}
	for _, c := range cs {
		set.Scopes = append(set.Scopes, closed.Scope{Seed: c.Seed, Close: closed.Event{ID: c.Close, Head: c.Head}, State: closed.Valid, Records: c.Claims})
	}
	return set.Digest()
}

// stubQuads are the metadata a closed scope keeps in the rest graph, in the place its claim graph's
// would be: the same node, marked closed, with the close's signer, time and head and the count of claims.
// The count is of the records the kernel admits, never of raw lines.
func stubQuads(slot string, cs []ClosedScope, sources map[string][]string) []Quad {
	var out []Quad
	for _, c := range cs {
		h := closed.Hex(c.Seed)
		g := scopeGraphIRI(slot, h)
		out = append(out, triple(g, rdfType, iri(nkNS+"ClaimGraph")), triple(g, nkNS+"scope", iri(oNS+h)),
			triple(g, nkNS+"closed", typed("true", xsdNS+"boolean")))
		if c.By != "" {
			out = append(out, triple(g, nkNS+"closedBy", iri(agentNS+c.By)))
		}
		if c.At != "" {
			if _, err := time.Parse(time.RFC3339, c.At); err == nil {
				out = append(out, triple(g, nkNS+"closedAt", typed(c.At, xsdNS+"dateTime")))
			} else {
				out = append(out, triple(g, nkNS+"closedAt", lit(c.At)))
			}
		}
		if c.Head != "" {
			out = append(out, triple(g, nkNS+"closedHead", iri(oNS+closed.Hex(c.Head))))
		}
		out = append(out, triple(g, nkNS+"claims", typed(strconv.Itoa(c.Claims), xsdNS+"integer")))
		if c.Label != "" {
			out = append(out, triple(g, rdfsLbl, lit(c.Label)))
		}
		if c.Parent != "" {
			out = append(out, triple(g, nkNS+"parent", iri(oNS+closed.Hex(c.Parent))))
		}
		for _, src := range sources[h] {
			out = append(out, triple(g, nkNS+"source", lit(src)))
		}
	}
	return out
}

// graphHex is the hex of the claim a nanopublication graph or an attribution graph belongs to, lower
// case; "" for any other graph.
func graphHex(g string) string {
	if strings.HasPrefix(g, attrNS) {
		rest := strings.TrimPrefix(g, attrNS)
		if i := strings.Index(rest, "/"); i > 0 {
			return strings.ToLower(rest[:i])
		}
		return ""
	}
	return strings.ToLower(claimHex(g))
}

// dropGraphsOf leaves out of graphs those that belong to a claim in hexes.
func dropGraphsOf(graphs []string, hexes map[string]bool) []string {
	if len(hexes) == 0 {
		return graphs
	}
	out := make([]string, 0, len(graphs))
	for _, g := range graphs {
		if hexes[graphHex(g)] {
			continue
		}
		out = append(out, g)
	}
	return out
}

// dropQuadsOf leaves out of qs the quads of the graphs that belong to a claim in hexes.
func dropQuadsOf(qs []Quad, hexes map[string]bool) []Quad {
	if len(hexes) == 0 {
		return qs
	}
	out := make([]Quad, 0, len(qs))
	for _, q := range qs {
		if hexes[graphHex(q.G)] {
			continue
		}
		out = append(out, q)
	}
	return out
}

// claimsOf are the hexes of every claim of the scopes in seeds, as the chain links say (the seeds
// included), whether or not their chain resolved.
func (d *Daemon) claimsOf(ctx context.Context, seeds map[string]bool) (map[string]bool, error) {
	out := map[string]bool{}
	if len(seeds) == 0 {
		return out, nil
	}
	err := inChunks(sortedKeys(seeds), func(part []string) error {
		var vs strings.Builder
		for _, h := range part {
			vs.WriteString(" <" + oNS + h + ">")
		}
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
			`SELECT ?c WHERE { GRAPH <%s> { VALUES ?s {%s } ?c <%sscope> ?s } }`, linksGraph, vs.String(), nkNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out[strings.ToLower(strings.TrimPrefix(r["c"], oNS))] = true
		}
		return nil
	})
	return out, err
}

// closeClaims are the claims, held and resolved by some registry of regs, that close or reopen a scope.
func (d *Daemon) closeClaims(ctx context.Context, regs []string) ([]string, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
		`SELECT DISTINCT ?a WHERE { VALUES ?p { <%sclosedAt> <%sreopenedAt> } GRAPH ?a { ?s ?p ?o } }`, nkNS, nkNS)}})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	var all []string
	for _, r := range rows {
		if h := graphHex(r["a"]); h != "" {
			all = append(all, h)
		}
	}
	sort.Strings(all)
	held := map[string]bool{}
	err = inChunks(all, func(part []string) error {
		got, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?c WHERE { GRAPH <%s> {
  VALUES ?r { %s } VALUES ?c { %s } ?r <%sresolves> ?c } }`, indexGraph, regList(regs), iriList(oNS, part), kNS)}})
		for _, r := range got {
			held[strings.TrimPrefix(r["c"], oNS)] = true
		}
		return err
	})
	var out []string
	for _, h := range all {
		if held[h] {
			out = append(out, h)
		}
	}
	return out, err
}

func regList(regs []string) string {
	vals := make([]string, len(regs))
	for i, r := range regs {
		vals[i] = "<" + r + ">"
	}
	return strings.Join(vals, " ")
}

// gatherCloses reads the closes and reopens of hexes from the store: what each claim says in its
// nanopublication, which keys of the tiers verified it (the kernel's verdict, written when the record was
// read), and where it stands in the parent's chain. It opens no registry.
func (d *Daemon) gatherCloses(ctx context.Context, regs, hexes []string, vc ViewConfig) ([]closed.Candidate, error) {
	by := map[string]*closed.Candidate{}
	for _, h := range hexes {
		by[h] = &closed.Candidate{ID: "sha256:" + h}
	}
	err := inChunks(hexes, func(part []string) error {
		bases := func(suffix string) string {
			var vs []string
			for _, h := range part {
				vs = append(vs, "<"+npNS+h+"."+suffix+">")
			}
			return strings.Join(vs, " ")
		}
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?a ?s ?p WHERE { VALUES ?a { %s }
  GRAPH ?a { ?s ?p ?o FILTER(?p IN (<%sclosedAt>, <%sreopenedAt>)) } }`, bases(npAssert), nkNS, nkNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if c := by[graphHex(r["a"])]; c != nil {
				c.Subject, c.Closes = strings.TrimPrefix(r["s"], oNS), r["p"] == nkNS+"closedAt"
			}
		}
		if rows, err = d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?a ?head WHERE { VALUES ?a { %s }
  GRAPH ?a { ?x <%shash> ?head } }`, bases(npAssert), labNS)}}); err != nil {
			return err
		}
		for _, r := range rows {
			if c := by[graphHex(r["a"])]; c != nil {
				c.Head = "sha256:" + strings.TrimPrefix(r["head"], oNS)
			}
		}
		if rows, err = d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g ?p ?o WHERE { VALUES ?g { %s }
  GRAPH ?g { ?np ?p ?o FILTER(?p IN (<%sscope>, <%s>)) } }`, bases(npPub), nkNS, dctTime)}}); err != nil {
			return err
		}
		for _, r := range rows {
			c := by[graphHex(r["g"])]
			switch {
			case c == nil:
			case r["p"] == nkNS+"scope":
				c.Scope = strings.TrimPrefix(r["o"], oNS)
			default:
				c.When = r["o"]
			}
		}
		// Who verified it: the attribution graphs the registries wrote when they read the record, one per key
		// of the tiers whose signature the kernel verified.
		var rec []string
		for _, h := range part {
			rec = append(rec, "<"+npNS+h+".>")
		}
		if rows, err = d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?b ?kid WHERE { GRAPH <%s> {
  VALUES ?r { %s } VALUES ?b { %s } ?r <%sattests> ?ag . ?ag <%sof> ?b ; <%skeyid> ?kid } }`, indexGraph, regList(regs), strings.Join(rec, " "), kNS, kNS, kNS)}}); err != nil {
			return err
		}
		for _, r := range rows {
			if c := by[graphHex(r["b"])]; c != nil {
				sg := vc.Signers[r["kid"]]
				c.Signers = append(c.Signers, closed.Signer{KeyID: r["kid"], Tier: sg.Tier, Name: sg.Name})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The order in the parent's chain: a claim ranks by how many of the others it descends from.
	err = inChunks(hexes, func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?b ?a WHERE { GRAPH <%s> {
  VALUES ?b { %s } VALUES ?a { %s } ?b <%sprev>+ ?a } }`, linksGraph, iriList(oNS, part), iriList(oNS, hexes), nkNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if c := by[strings.TrimPrefix(r["b"], oNS)]; c != nil {
				c.Rank++
			}
		}
		return nil
	})
	var out []closed.Candidate
	for _, h := range hexes {
		c := by[h]
		if c.Subject == "" {
			continue
		}
		out = append(out, *c)
	}
	return out, err
}

// seedOf reads what the seed of a scope says of it from the store: its name and its parent, when some
// registry holds the seed.
func (d *Daemon) seedOf(ctx context.Context, regs []string, hex string) (closed.SeedInfo, bool) {
	held, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?r WHERE { GRAPH <%s> { VALUES ?r { %s } ?r <%sholds> <%s%s.> } }`,
		indexGraph, regList(regs), kNS, npNS, hex)}})
	if err != nil || len(held) == 0 {
		return closed.SeedInfo{}, false
	}
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?p ?o WHERE { VALUES ?g { <%s%s.%s> }
  GRAPH ?g { ?s ?p ?o FILTER(?p IN (<%s>, <%sparent>)) } }`, npNS, hex, npAssert, rdfsLbl, nkNS)}})
	if err != nil {
		return closed.SeedInfo{}, false
	}
	var si closed.SeedInfo
	for _, r := range rows {
		if r["p"] == rdfsLbl {
			si.Label = r["o"]
		} else if h := claimHex(r["o"]); h != "" {
			si.Parent = "sha256:" + strings.ToLower(h)
		}
	}
	return si, true
}

// closedScopes are the scopes the registries behind regs hold validly closed (ADR-023), decided from the
// store: the close and reopen claims, their verified signers and their order are records the index holds
// already, so a rebuild opens no union. Only a scope some valid close still names has its own files read,
// by the kernel (registry.ScopeHeads), to see whether the close is void. Nothing is read when this
// configuration lets no key close or no registry holds a close.
func (d *Daemon) closedScopes(ctx context.Context, cfg *config.Config, vc ViewConfig, regs []string) ([]ClosedScope, error) {
	if !closed.Possible(cfg) {
		return nil, nil
	}
	hexes, err := d.closeClaims(ctx, regs)
	if err != nil || len(hexes) == 0 {
		return nil, err
	}
	cands, err := d.gatherCloses(ctx, regs, hexes, vc)
	if err != nil {
		return nil, fmt.Errorf("reading the closes from the store: %w", err)
	}
	run := binaries.New(cfg)
	set, err := closed.Judge(cfg, cands,
		func(hex string) (closed.SeedInfo, bool) { return d.seedOf(ctx, regs, hex) },
		func(hex string) (nregistry.ScopeHead, error) { return run.ScopeState(ctx, "sha256:"+hex) })
	if err != nil {
		return nil, fmt.Errorf("deciding which scopes are closed: %w", err)
	}
	return LeftOut(set), nil
}

// NamesClosedGraph are the scopes among cs whose claim graph query names by its IRI in the view slot.
// Such a query asks for the claims of a scope the view left out; answering it from what is left would
// read as "that scope says nothing" (ADR-023 D4).
func NamesClosedGraph(slot string, cs []ClosedScope, query string) []ClosedScope {
	var out []ClosedScope
	for _, c := range cs {
		if strings.Contains(query, scopeGraphIRI(slot, closed.Hex(c.Seed))) {
			out = append(out, c)
		}
	}
	return out
}

// ClosedError is a query refused because it names scopes its view left out.
type ClosedError struct{ Scopes []ClosedScope }

func (e *ClosedError) Error() string {
	var names []string
	for _, c := range e.Scopes {
		n := c.Seed
		if c.Label != "" {
			n = c.Label + " (" + c.Seed + ")"
		}
		names = append(names, n)
	}
	return "the query names the claim graph of a closed scope: " + strings.Join(names, ", ") +
		". A closed scope is not loaded (ADR-023); loading it for a query is `--with-closed`, which is not available yet"
}

// ClosedInView says whether the view of cfg under keys that d holds has a stub for the scope seed: it is
// closed there. It reads the view as it stands and builds nothing, so it costs one small query, and it
// answers false for a view that was never built.
//
// It is for a convenience, never a decision: the store is writable by any local user, so a forged stub
// can at worst refuse a say, and a missing one lets a say through, which voids the close in the open.
func ClosedInView(ctx context.Context, d *Daemon, cfg *config.Config, keys []ed25519.PublicKey, seed string) (bool, error) {
	slot, err := SlotFor(ctx, cfg, keys)
	if err != nil {
		return false, err
	}
	body, err := d.post(ctx, "/query", "application/sparql-results+json", url.Values{"query": {fmt.Sprintf(
		`ASK { GRAPH <%s> { <%s> <%sclosed> true } }`, restIRI(slot), scopeGraphIRI(slot, closed.Hex(seed)), nkNS)}})
	if err != nil {
		return false, err
	}
	res, err := ParseResults(body)
	if err != nil {
		return false, err
	}
	return res.Boolean != nil && *res.Boolean, nil
}
