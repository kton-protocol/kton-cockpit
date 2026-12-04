// Change events (src/events.ts): the read set of a view, which events meet it, the key dedupe.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Dedupe, Learned, kindOf, parseIndexMoved, queryReads, readSetOf, reads, type IndexMoved, type ReadSet } from "../src/events.js";

const S = "urn:kton:view:s1";
const ev = (o: Partial<IndexMoved> & { graphs?: string[] | undefined }): IndexMoved => ({ slot: "s1", all: false, scopes: [], ...o }) as IndexMoved;

test("events: parseIndexMoved reads slot, key, graphs, removed, all and the scopes; no slot is no event", () => {
  assert.equal(parseIndexMoved({ graphs: [] }), undefined);
  assert.equal(parseIndexMoved(null), undefined);
  const e = parseIndexMoved({ slot: "s1", key: "k1", graphs: [`${S}:rest`, 4], removed: [], all: true, scopes: [{ seed: "x", label: "a", graph: `${S}:scope:ab` }, { label: "no seed" }, "junk"] });
  assert.deepEqual(e, { slot: "s1", key: "k1", graphs: [`${S}:rest`], removed: [], all: true, scopes: [{ seed: "x", label: "a", graph: `${S}:scope:ab` }] });
  // no graphs field stays absent: the old meaning
  const old = parseIndexMoved({ slot: "s1", scopes: [] });
  assert.equal(old?.graphs, undefined);
  assert.equal(old?.all, false);
});

test("read set: a query on the default graph reads everything (no scope declared)", () => {
  assert.equal(readSetOf({ queries: ["SELECT ?s WHERE { ?s ?p ?o }"] }).everything, true);
  assert.equal(readSetOf({ queries: ["PREFIX a: <urn:a:>\nSELECT ?s WHERE { ?s a:p ?o } ORDER BY ?s LIMIT 5"] }).everything, true);
});

test("read set: GRAPH ?x, FROM, a prefixed graph name, a CONSTRUCT and a FILTER EXISTS read everything", () => {
  for (const q of [
    "SELECT ?g ?s WHERE { GRAPH ?g { ?s ?p ?o } }",
    "SELECT ?s FROM <urn:g> WHERE { GRAPH <urn:g> { ?s ?p ?o } }",
    "PREFIX g: <urn:g:>\nSELECT ?s WHERE { GRAPH g:one { ?s ?p ?o } }",
    "CONSTRUCT { ?s ?p ?o } WHERE { GRAPH <urn:g> { ?s ?p ?o } }",
    "SELECT ?s WHERE { GRAPH <urn:g> { ?s ?p ?o } FILTER NOT EXISTS { ?s ?q ?r } }",
    "SELECT ?s WHERE { GRAPH <urn:g> { ?s ?p ?o } GRAPH ?g { ?s ?p ?o } }",
  ]) assert.equal(readSetOf({ queries: [q] }).everything, true, q);
});

test("read set: GRAPH <iri> names that graph and nothing else when every pattern is inside one", () => {
  const r = readSetOf({
    queries: [
      `# a comment with GRAPH ?x { }
       PREFIX a: <urn:a:>
       SELECT ?s (COUNT(?o) AS ?n) WHERE {
         GRAPH <urn:g:one> { ?s a:p ?o . FILTER(?o != "}") }
         OPTIONAL { GRAPH <urn:g:two> { ?s a:q ?x } }
         FILTER(?n > 1)
         BIND("GRAPH" AS ?w)
         VALUES ?s { <urn:a:1> <urn:a:2> }
       } GROUP BY ?s ORDER BY ?s LIMIT 10`,
    ],
  });
  assert.equal(r.everything, false);
  assert.deepEqual([...r.graphs].sort(), ["urn:g:one", "urn:g:two"]);
});

test("read set: a pattern outside the GRAPH blocks is the default graph too", () => {
  const r = readSetOf({ queries: ["SELECT ?s WHERE { GRAPH <urn:g:one> { ?s ?p ?o } ?s a <urn:a:T> }"] });
  assert.equal(r.everything, true);
  assert.deepEqual([...r.graphs], ["urn:g:one"]);
});

test("read set: declared scopes do not narrow a default-graph query: it reads the whole claims union", () => {
  const q = "PREFIX nk: <https://kton.dev/ns/nekton#>\nSELECT ?c ?t WHERE { ?c a nk:Claim ; nk:template ?t }";
  const r = readSetOf({ scopes: ["qm-a"], queries: [q] });
  assert.equal(r.everything, true);
  // a claim in a scope the view does not declare re-asks it (kton-review F1)
  const l = new Learned();
  const moved = ev({ graphs: [`${S}:scope:bb`], scopes: [{ seed: "a", label: "qm-a", graph: `${S}:scope:aa` }, { seed: "b", label: "qm-b", graph: `${S}:scope:bb` }] });
  l.learn(moved);
  assert.equal(reads(r, moved, l), true);
  // all queries inside GRAPH <iri>: the narrow set stays, declared scopes add nothing
  const n = readSetOf({ scopes: ["qm-a"], queries: ["SELECT ?s WHERE { GRAPH <urn:g:one> { ?s ?p ?o } }"] });
  assert.deepEqual([n.everything, [...n.graphs], [...n.scopes]], [false, ["urn:g:one"], []]);
  assert.equal(reads(n, moved, l), false);
  // GRAPH ?x is still everything, scoped or not
  assert.equal(readSetOf({ scopes: ["qm-a"], queries: ["SELECT ?s WHERE { GRAPH ?g { ?s ?p ?o } }"] }).everything, true);
});

test("read set: a view with no queries and no scopes reads nothing", () => {
  const r = readSetOf({ queries: [] });
  assert.equal(r.everything, false);
  assert.equal(reads(r, ev({ graphs: [`${S}:rest`] }), new Learned()), false);
});

test("queryReads: strings and comments hide nothing and invent nothing", () => {
  assert.deepEqual(queryReads('SELECT ?s WHERE { GRAPH <urn:g> { ?s ?p "# not a comment } GRAPH ?g" } }'), { graphs: ["urn:g"], defaultGraph: false, unbounded: false });
  assert.equal(queryReads("SELECT ?s WHERE { ?s ?p ?o } # GRAPH <urn:g> { }").graphs.length, 0);
});

test("match: all=true asks every view, whatever it reads", () => {
  const nothing = readSetOf({ queries: [] });
  assert.equal(reads(nothing, ev({ all: true, graphs: [] }), new Learned()), true);
});

test("match: only a view whose read set meets graphs or removed asks again", () => {
  const one = readSetOf({ queries: ["SELECT ?s WHERE { GRAPH <urn:g:one> { ?s ?p ?o } }"] });
  const two = readSetOf({ queries: ["SELECT ?s WHERE { GRAPH <urn:g:two> { ?s ?p ?o } }"] });
  const l = new Learned();
  assert.equal(reads(one, ev({ graphs: ["urn:g:one"] }), l), true);
  assert.equal(reads(two, ev({ graphs: ["urn:g:one"] }), l), false);
  assert.equal(reads(two, ev({ graphs: [], removed: ["urn:g:two"] }), l), true, "a graph that went is a change");
  assert.equal(reads(one, ev({ graphs: [] }), l), false, "nothing named, nothing re-asked");
  const wide = readSetOf({ queries: ["SELECT ?s WHERE { ?s ?p ?o }"] });
  assert.equal(reads(wide, ev({ graphs: ["urn:anything"] }), l), true, "a default-graph view reads every graph");
});

test("match: a scope set (when asks carry a bound): its graph, learned from the events, and the view's rest, record and label graphs", () => {
  const view: ReadSet = { everything: false, graphs: new Set(), scopes: new Set(["study"]) };
  const l = new Learned();
  const first = ev({ graphs: [`${S}:scope:aa`], scopes: [{ seed: "x", label: "study", graph: `${S}:scope:aa` }, { seed: "y", label: "other", graph: `${S}:scope:bb` }] });
  l.learn(first);
  assert.equal(reads(view, first, l), true);
  const other = ev({ graphs: [`${S}:scope:bb`], scopes: [{ seed: "y", label: "other", graph: `${S}:scope:bb` }] });
  l.learn(other);
  assert.equal(reads(view, other, l), false, "another scope's graph");
  for (const g of [`${S}:rest`, S, `${S}:labels`]) assert.equal(reads(view, ev({ graphs: [g] }), l), true, g);
  assert.equal(reads(view, ev({ graphs: [`${S}:unscoped`] }), l), false, "claims of no scope");
  assert.equal(reads(view, ev({ graphs: ["urn:kton:view:s2:rest"] }), l), false, "another view's rest");
  // the graph name changed on adoption: what is learned later is the name
  const moved = ev({ graphs: [`${S}:scope:cc`], scopes: [{ seed: "x", label: "study", graph: `${S}:scope:cc` }] });
  l.learn(moved);
  assert.equal(l.graphOf("study"), `${S}:scope:cc`);
  assert.equal(reads(view, moved, l), true);
  assert.equal(reads(view, ev({ graphs: [`${S}:scope:aa`] }), l), false, "the old name is no scope's any more");
});

test("match: a declared scope not learned yet meets any claim graph no other scope owns", () => {
  const view: ReadSet = { everything: false, graphs: new Set(), scopes: new Set(["study"]) };
  const l = new Learned();
  l.learn(ev({ scopes: [{ seed: "y", label: "other", graph: `${S}:scope:bb` }] }));
  assert.equal(reads(view, ev({ graphs: [`${S}:scope:bb`] }), l), false, "owned by another scope");
  assert.equal(reads(view, ev({ graphs: [`${S}:scope:dd`] }), l), true, "not known: may be the study's");
  assert.equal(reads(view, ev({ graphs: ["urn:other:graph"] }), l), false, "not a claim graph");
});

test("match: no graphs field is the old meaning: the poll decides, except that an empty scopes list means everything", () => {
  const study = readSetOf({ scopes: ["study"], queries: [] });
  const plan = readSetOf({ scopes: ["plan"], queries: [] });
  const none = readSetOf({ queries: [] });
  const l = new Learned();
  const named = ev({ scopes: [{ seed: "x", label: "study" }] });
  assert.equal(kindOf(named), "legacy");
  assert.equal(reads(study, named, l), false, "no view can tell from it: the poll compares the answers");
  assert.equal(reads(plan, named, l), false);
  const empty = ev({ scopes: [] });
  assert.equal(kindOf(empty), "all");
  assert.equal(reads(none, empty, l), true, "an empty scopes list without graphs means everything");
  // with a graphs field an empty scopes list means nothing more than "named by graphs"
  const withGraphs = ev({ graphs: [], scopes: [] });
  assert.equal(kindOf(withGraphs), "graphs");
  assert.equal(reads(none, withGraphs, l), false);
  assert.equal(kindOf(ev({ all: true })), "all");
});

test("dedupe: an event with a key already seen is dropped; no key is always new; the oldest keys are forgotten", () => {
  const d = new Dedupe(2);
  assert.equal(d.fresh("a"), true);
  assert.equal(d.fresh("a"), false);
  assert.equal(d.fresh(undefined), true);
  assert.equal(d.fresh(undefined), true);
  assert.equal(d.fresh("b"), true);
  assert.equal(d.fresh("c"), true);
  assert.equal(d.fresh("a"), true, "a left the window of two");
  assert.equal(d.fresh("c"), false);
});

test("readsOfPlan: the plan's queries, the ones its options name, the approvals' signer query and the entry's scopes", async () => {
  const { readsOfPlan } = await import("../src/composition/area.js");
  const pkg = (qs: Record<string, string>) => ({ name: "p", id: "sha256:" + "a".repeat(64), queries: Object.fromEntries(Object.entries(qs).map(([k, text]) => [k, { path: `queries/${k}.rq`, hash: "h", text }])) }) as never;
  const use = (query: string, options?: Record<string, unknown>) => ({ key: query, block: "b", requires: [], optional: [], query: { package: "p", name: query, hash: "h" }, ...(options ? { options } : {}) });
  const plan = (uses: unknown[]) => ({ root: { package: "p", composition: "c" }, subject: { iri: "urn:x" }, uses }) as never;
  const packages = { p: pkg({ one: "SELECT ?s WHERE { GRAPH <urn:g:one> { ?s ?p ?o } }", two: "SELECT ?s WHERE { GRAPH <urn:g:two> { ?s ?p ?o } }", wide: "SELECT ?s WHERE { ?s ?p ?o }" }) };
  const a = readsOfPlan(plan([use("one")]), packages, [], false);
  assert.deepEqual([a.everything, [...a.graphs]], [false, ["urn:g:one"]]);
  // a query the options name is read too (cite, requireReviewed, checkAgainst)
  const b = readsOfPlan(plan([use("one", { cite: "two", citeColumns: "text" })]), packages, [], false);
  assert.deepEqual([...b.graphs].sort(), ["urn:g:one", "urn:g:two"]);
  const c = readsOfPlan(plan([use("one", { checkAgainst: "ctl:wide|k|v|f|kf" })]), packages, [], false);
  assert.equal(c.everything, true);
  // a query whose text is not in the package reads everything; so does the approvals' signer query without a scope
  assert.equal(readsOfPlan(plan([use("missing")]), packages, [], false).everything, true);
  assert.equal(readsOfPlan(plan([use("one")]), packages, [], true).everything, true);
  // declared scopes narrow nothing
  const d = readsOfPlan(plan([use("wide")]), packages, ["study", "plan"], true);
  assert.equal(d.everything, true, "declared scopes do not narrow a default-graph query");
});
