package oxigraph

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/closed"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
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

// holdsCloseClaims says whether any of regs holds a claim that closes or reopens a scope. The registries'
// own kernel is asked about closes only when one is there, so a view of registries that close nothing
// costs nothing for it.
func (d *Daemon) holdsCloseClaims(ctx context.Context, regs []string) (bool, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
		`SELECT DISTINCT ?a WHERE { VALUES ?p { <%sclosedAt> <%sreopenedAt> } GRAPH ?a { ?s ?p ?o } }`, nkNS, nkNS)}})
	if err != nil {
		return false, err
	}
	vals := make([]string, len(regs))
	for i, r := range regs {
		vals[i] = "<" + r + ">"
	}
	for _, r := range rows {
		base := strings.TrimSuffix(r["a"], npAssert)
		body, err := d.post(ctx, "/query", "application/sparql-results+json", url.Values{"query": {fmt.Sprintf(
			`ASK { GRAPH <%s> { VALUES ?r { %s } ?r <%sholds> <%s> } }`, indexGraph, strings.Join(vals, " "), kNS, base)}})
		if err != nil {
			return false, err
		}
		res, err := ParseResults(body)
		if err != nil {
			return false, err
		}
		if res.Boolean != nil && *res.Boolean {
			return true, nil
		}
	}
	return false, nil
}

// closedScopes are the scopes the registries behind regs hold validly closed (ADR-023). The kernel is
// opened only when the store says some registry holds a close or a reopen and this configuration lets any
// key close; otherwise nothing is closed and nothing is read.
func (d *Daemon) closedScopes(ctx context.Context, cfg *config.Config, regs []string) ([]ClosedScope, error) {
	if !closed.Possible(cfg) {
		return nil, nil
	}
	held, err := d.holdsCloseClaims(ctx, regs)
	if err != nil || !held {
		return nil, err
	}
	set, err := closed.Compute(ctx, cfg, index.Open(cfg))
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
