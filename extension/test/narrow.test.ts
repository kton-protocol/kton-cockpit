// Narrowed views (kton-cockpit #386, ktonpkg #16): the ask passes `graphs`, a cockpit without it is asked wide, a narrow
// entry asks for its scopes and its read set follows the claim graphs of its answers (SPEC §12.5).
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeCockpit } from "./helpers.js";
import { StdioTransport } from "../src/transport/stdio.js";
import { assertAskResult } from "../src/transport/schema.js";
import { TransportError, type AskRequest, type Transport } from "../src/transport/port.js";
import { Learned, narrowedReads, reads, readSetOf, type IndexMoved, type ReadSet } from "../src/events.js";
import { PackagesArea, claimGraphNames, withScopeEmpty, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { CompositionHost } from "../src/composition/host.js";
import { loadPackages } from "../src/packages/model.js";
import type { UiListing } from "../src/packages/listing.js";
import { listed, PKGS, reader, type Fixture } from "./pkg-helpers.js";

const SP = { head: { vars: ["n"] }, results: { bindings: [] } };
const NARROWED = { query: "sparql", ref: "", raw: "", sparql: { results: SP, graphs: ["aa"], claimGraphs: [{ graph: "urn:kton:view:s1:scope:aa", label: "qm-a", claims: 2 }, { graph: "urn:kton:view:s1:unscoped", unscoped: true, claims: 1 }] } };

test("cli: graphs go with the ask (the JSON argument's field); without graphs nothing is added", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "ask", stdout: JSON.stringify(NARROWED) }]);
  const out = await transport.ask({ query: "sparql", name: "q", graphs: ["qm-a", "qm-b"] });
  assert.ok(out.ok);
  assert.deepEqual(JSON.parse(argvLog()[0]?.[1] ?? "{}").graphs, ["qm-a", "qm-b"]);
  await transport.ask({ query: "sparql", name: "q" });
  assert.equal("graphs" in JSON.parse(argvLog()[1]?.[1] ?? "{}"), false);
  assert.deepEqual(claimGraphNames(out.value), ["urn:kton:view:s1:scope:aa", "urn:kton:view:s1:unscoped"]);
});

test("cli: a cockpit that refuses the field as unknown is asked again wide, and later narrowed asks go out wide at once", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "ask", exit: 2, stdout: JSON.stringify({ code: "argument", reason: 'json: unknown field "graphs"' }) }]);
  const first = await transport.ask({ query: "sparql", name: "q", graphs: ["qm-a"] });
  assert.ok(!first.ok, "the fake refuses every ask: the wide retry's refusal is the answer");
  const sent = argvLog().map((a) => JSON.parse(a[1] ?? "{}") as Partial<AskRequest>);
  assert.deepEqual(sent.map((r) => r.graphs), [["qm-a"], undefined], "asked narrowed, then wide");
  await transport.ask({ query: "sparql", name: "q", graphs: ["qm-a"] });
  assert.equal(argvLog().length, 3, "one more call, wide at once");
  assert.equal(JSON.parse(argvLog()[2]?.[1] ?? "{}").graphs, undefined);
});

const FAKE = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
function stdio(env: Record<string, string> = {}) {
  chmodSync(FAKE, 0o755);
  return new StdioTransport({ executable: FAKE, cwd: mkdtempSync(join(tmpdir(), "fake-serve-")), env, timeoutMs: 5000 });
}

test("stdio: graphs go as serve's field and the answer's claimGraphs are kept; a cockpit without the field is asked wide", async () => {
  const t = stdio();
  try {
    const out = await t.ask({ query: "sparql", name: "q", graphs: ["qm-a"], format: "sparql-results+json" });
    assert.ok(out.ok);
    assert.deepEqual((out.value["sparql"] as { graphs: string[] }).graphs, ["qm-a"]);
    assert.deepEqual(claimGraphNames(out.value), ["urn:kton:view:s1:scope:aa", "urn:kton:view:s1:unscoped"]);
  } finally {
    t.dispose();
  }
  const old = stdio({ FAKE_SERVE_NO_GRAPHS: "1" });
  try {
    const out = await old.ask({ query: "sparql", name: "q", graphs: ["qm-a"], format: "sparql-results+json" });
    assert.ok(out.ok, "never refused");
    assert.equal(claimGraphNames(out.value), undefined, "and answered wide (no claim graphs)");
  } finally {
    old.dispose();
  }
});

test("schema: a narrowed answer's graphs and claimGraphs are validated", () => {
  assert.ok(assertAskResult(NARROWED));
  for (const bad of [{ graphs: "aa" }, { claimGraphs: "x" }, { claimGraphs: [{ graph: 4 }] }, { claimGraphs: [7] }]) {
    assert.throws(() => assertAskResult({ query: "sparql", sparql: { results: SP, ...bad } }), TransportError);
  }
});

// ---- the read set and the re-ask rule
const ev = (o: Partial<IndexMoved>): IndexMoved => ({ slot: "s1", all: false, scopes: [{ seed: "x", label: "qm-z" }], ...o }) as IndexMoved;
const narrowedSet = (): ReadSet => ({ ...readSetOf({ queries: ["SELECT ?s WHERE { ?s ?p ?o }"] }), narrowed: { scopes: new Set(["qm-a"]), byUse: new Map([["a#one", ["urn:kton:view:s1:scope:aa", "urn:kton:view:s1:unscoped"]]]) } });

test("narrowed re-ask rule: all; a graph it read; the record graph; a graph it did not read; empty scopes; a scope of its own; the reader graph alone", () => {
  const l = new Learned();
  const set = narrowedSet();
  assert.equal(reads(set, ev({ all: true }), l), true, "all");
  assert.equal(reads(set, ev({ graphs: ["urn:kton:view:s1:scope:aa"] }), l), true, "a claim graph it read");
  assert.equal(reads(set, ev({ graphs: [], removed: ["urn:kton:view:s1:unscoped"] }), l), true, "removed names one it read");
  assert.equal(reads(set, ev({ graphs: ["urn:kton:view:s1"] }), l), true, "its record graph");
  assert.equal(reads(set, ev({ graphs: ["urn:kton:view:s1:scope:bb"] }), l), false, "a graph it did not read");
  assert.equal(reads(set, ev({ graphs: ["urn:kton:view:s1:scope:bb"], scopes: [] }), l), true, "empty scopes");
  assert.equal(reads(set, ev({ graphs: ["urn:kton:view:s1:scope:bb"], scopes: [{ seed: "a", label: "qm-a" }] }), l), true, "scopes names one of its scopes");
  assert.equal(reads(set, ev({ graphs: ["urn:kton:view:s1:rest", "urn:kton:view:s1:labels"] }), l), false, "the reader's graphs alone do not re-ask");
  assert.equal(reads(set, ev({ graphs: ["urn:kton:view:s2:scope:aa"] }), l), false, "another view's graph of the same name");
  assert.equal(narrowedReads(set.narrowed as never, { slot: "s1", all: false, scopes: [{ seed: "a", label: "qm-a" }] }), true, "no graphs field: by scopes");
  assert.equal(narrowedReads(set.narrowed as never, { slot: "s1", all: false, scopes: [{ seed: "x", label: "qm-z" }] }), false);
});

test("a wide entry is unchanged, and a narrow one before its first answer reads as the query says (a default-graph query: everything)", () => {
  const wide = readSetOf({ queries: ["SELECT ?s WHERE { ?s ?p ?o }"] });
  assert.equal(reads(wide, ev({ graphs: ["urn:other"] }), new Learned()), true);
  const first: ReadSet = { ...wide, narrowed: { scopes: new Set(["qm-a"]), byUse: new Map() } };
  assert.equal(reads(first, ev({ graphs: ["urn:other"] }), new Learned()), true, "no answer yet: not narrowed yet");
});

// ---- the packages area: a narrow entry asks for its scopes
function narrowCockpit(narrowAnswer: boolean | "refuse") {
  const asked: AskRequest[] = [];
  const fx: Fixture = (() => {
    const f = listed(join(PKGS, "hostile", "good"), "hostile-good", "1");
    (f.pkg as unknown as { ui: Array<Record<string, unknown>> }).ui = f.pkg.ui.map((e) => ({ ...e, scopes: { records: "qm-a", reads: ["qm-b"], narrow: true } }));
    return f;
  })();
  const t = {
    uiList: async () => ({ ok: true, value: { packages: [fx.pkg] } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(fx)(pkg, h),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async (req: AskRequest) => {
      asked.push(req);
      if (req.graphs && narrowAnswer === "refuse") return { ok: false, refusal: { code: "argument", reason: "qm-b is no scope of this repository" } };
      return { ok: true, value: req.graphs && narrowAnswer ? NARROWED : { query: "sparql", ref: "", raw: "", sparql: { results: SP } } };
    },
  } as unknown as Transport;
  return { t, asked };
}
const ui = (): CompositionUi => ({ showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, markStale: () => undefined, openPanels: () => [], info: () => undefined, error: () => undefined, log: () => undefined });
const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa-decider" };
const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };

async function openNarrow(mode: boolean | "refuse") {
  const c = narrowCockpit(mode);
  const area = new PackagesArea(c.t, ui(), path);
  await area.refresh();
  const host = (await area.openSlot(`hostile-good/${area.loaded?.entries[0]?.file}`, SUBJECT)) as CompositionHost;
  assert.ok(host instanceof CompositionHost);
  await host.onMessage({ type: "kton:ready" });
  const use = host.plan.uses.find((u) => u.query)?.key as string;
  await host.onMessage({ type: "kton:request", id: "r1", cap: "query@1", args: { use } });
  return { ...c, area, host, use };
}

test("a narrow entry asks its queries with graphs = records + reads, and its read set follows the answer's claim graphs", async () => {
  const o = await openNarrow(true);
  const q = o.asked.filter((a) => a.name === "items");
  assert.deepEqual(q.at(-1)?.graphs, ["qm-a", "qm-b"]);
  // an event that names a graph it read re-asks it; one that names another view's graph does not
  const learned = new Learned();
  const moved = (graphs: string[]): IndexMoved => ({ slot: "s1", all: false, graphs, scopes: [{ seed: "z", label: "qm-z" }] });
  assert.equal(o.area.claimsMoved(moved(["urn:kton:view:s1:scope:aa"]), learned), 1);
  assert.equal(o.area.claimsMoved(moved(["urn:kton:view:s1:scope:bb"]), learned), 0);
  assert.equal(o.area.claimsMoved(moved(["urn:kton:view:s1:rest"]), learned), 0, "the reader graph alone");
});

test("a narrow entry on a cockpit that answers wide, or refuses the narrowing: the view is asked wide, never refused, never empty", async () => {
  const wide = await openNarrow(false);
  assert.ok(wide.asked.filter((a) => a.name === "items").length > 0);
  // its read set stays the query's own (a default-graph query reads everything)
  assert.equal(wide.area.claimsMoved({ slot: "s1", all: false, graphs: ["urn:other"], scopes: [{ seed: "z", label: "qm-z" }] }, new Learned()), 1);
  const refused = await openNarrow("refuse");
  const q = refused.asked.filter((a) => a.name === "items");
  assert.equal(q.at(-2)?.graphs?.length, 2, "tried narrowed");
  assert.equal(q.at(-1)?.graphs, undefined, "then asked wide");
});

test("a wide entry asks without graphs", async () => {
  const asked: AskRequest[] = [];
  const f = listed(join(PKGS, "hostile", "good"), "hostile-good", "1");
  const t = { uiList: async () => ({ ok: true, value: { packages: [f.pkg] } as UiListing }), uiCat: async (p: string, h: string) => reader(f)(p, h), list: async () => ({ ok: true, value: { queries: [] } }), ask: async (r: AskRequest) => (asked.push(r), { ok: true, value: { query: "sparql", ref: "", raw: "", sparql: { results: SP } } }) } as unknown as Transport;
  const area = new PackagesArea(t, ui(), path);
  await area.refresh();
  const host = (await area.openSlot(`hostile-good/${area.loaded?.entries[0]?.file}`, SUBJECT)) as CompositionHost;
  await host.onMessage({ type: "kton:ready" });
  await host.onMessage({ type: "kton:request", id: "r1", cap: "query@1", args: { use: host.plan.uses.find((u) => u.query)?.key } });
  assert.ok(asked.filter((a) => a.name === "items").every((a) => a.graphs === undefined));
});

test("saying it: the view title's tooltip gets the scope names (not the body), the empty state names the scope, the architecture row names them", async () => {
  const o = await openNarrow(true);
  const posted: Array<Record<string, unknown>> = [];
  const h = new CompositionHost(o.host.plan, { controls: new Map(), byHash: new Map(), packages: {} } as never, { query: async () => SP } as never, { post: (m) => posted.push(m as Record<string, unknown>), log: () => undefined });
  h.setReads(["qm-a", "qm-b"]);
  await h.onMessage({ type: "kton:ready" });
  assert.deepEqual(posted.find((m) => m["type"] === "kton:set")?.["reads"], ["qm-a", "qm-b"]);
  // the empty text: "No requests." becomes "No requests in qm-a yet."; a text that is not an empty state is left alone
  const use = (emptyText?: string, block = "@workbench/rows") => ({ key: "u", block, options: emptyText === undefined ? {} : { emptyText } });
  assert.equal((withScopeEmpty(use("No requests."), ["qm-a"]) as { options: { emptyText: string } }).options.emptyText, "No requests in qm-a yet.");
  assert.equal((withScopeEmpty(use(undefined), ["qm-a", "qm-b"]) as { options: { emptyText: string } }).options.emptyText, "No rows in qm-a, qm-b yet.");
  assert.deepEqual(withScopeEmpty(use("Nothing here."), ["qm-a"]), use("Nothing here."));
  assert.deepEqual(withScopeEmpty(use(undefined, "@x/cards"), ["qm-a"]), use(undefined, "@x/cards"));
  // the plan a narrow entry shows: no "scoped to" line and no count anywhere in the head or the use options
  assert.ok(!JSON.stringify(o.host.plan).includes("scoped to"));
});

test("the architecture view's Compositions row names the scopes of a narrowed entry", async () => {
  const f = listed(join(PKGS, "hostile", "good"), "hostile-good", "1");
  (f.pkg as unknown as { ui: Array<Record<string, unknown>> }).ui = f.pkg.ui.map((e) => ({ ...e, composition: "list", scopes: { records: "qm-a", reads: ["qm-b"], narrow: true } }));
  const loaded = await loadPackages({ packages: [f.pkg] } as UiListing, reader(f));
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const inv = deriveInventory({ listing: { packages: [f.pkg] } as UiListing, loaded, templates: [], queries: [] });
  const row = inv.compositions.find((c) => c.name === "list");
  assert.deepEqual(row?.reads, ["qm-a", "qm-b"]);
});

test("a refused narrowing: the view reads wide, its tooltip no longer says 'Reads', and it asks wide once and stays wide", async () => {
  const o = await openNarrow("refuse");
  const q1 = o.asked.filter((a) => a.name === "items");
  assert.deepEqual(q1.map((a) => a.graphs?.length), [2, undefined], "narrowed, refused, then wide");
  const posted: Array<Record<string, unknown>> = [];
  // the host's reads after the fallback: none (the frame is told [] and says nothing)
  assert.deepEqual((o.host as unknown as { reads: readonly string[] }).reads, [], "the view no longer says it reads only these scopes");
  void posted;
  // the second request goes wide directly
  await o.host.onMessage({ type: "kton:request", id: "r2", cap: "query@1", args: { use: o.use } });
  const q2 = o.asked.filter((a) => a.name === "items").slice(q1.length);
  assert.deepEqual(q2.map((a) => a.graphs), [undefined], "one wide ask, no narrowed one first");
});

test("an answer without sparql.graphs to a narrowed ask is wide: the reads are cleared and the use stays wide", async () => {
  const o = await openNarrow(false);
  assert.deepEqual((o.host as unknown as { reads: readonly string[] }).reads, []);
  const before = o.asked.filter((a) => a.name === "items").length;
  await o.host.onMessage({ type: "kton:request", id: "r2", cap: "query@1", args: { use: o.use } });
  const again = o.asked.filter((a) => a.name === "items").slice(before);
  assert.equal(again[0]?.graphs, undefined);
});

test("cli: the real refusal of cockpits v0.5.12-v0.5.19 ('graphs narrows a query run: ask with reproducible') is a fallback to wide too", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "ask", exit: 2, stdout: JSON.stringify({ code: "argument", clause: "SPEC §9.7", reason: "graphs narrows a query run: ask with reproducible" }) }]);
  await transport.ask({ query: "sparql", name: "q", graphs: ["qm-a"] });
  assert.deepEqual(argvLog().map((a) => JSON.parse(a[1] ?? "{}").graphs), [["qm-a"], undefined], "asked narrowed, then wide");
  await transport.ask({ query: "sparql", name: "q", graphs: ["qm-a"] });
  assert.equal(argvLog().length, 3, "and wide at once afterwards");
});
