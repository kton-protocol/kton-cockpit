// The packages area around its panels (follow-ups to #174): a panel of an old revision never signs; a failed poll
// closes nothing and marks the panels stale; a panel is never closed under an act in progress; tiles ask the
// package's own named query; a leaf's product@1 is its own package's only; the member batch stops at a refusal.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { join } from "node:path";
import { PackagesArea, openedOf, type ActPath, type CompositionUi, type ExpectRevision } from "../src/composition/area.js";
import { CompositionHost, LeafHost, type Backend } from "../src/composition/host.js";
import { loadPackages, READ_WIDTH, type Control, type Loaded } from "../src/packages/model.js";
import type { Transport } from "../src/transport/port.js";
import type { UiListing } from "../src/packages/listing.js";
import { listed, PKGS, reader, type Fixture } from "./pkg-helpers.js";

const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };
const good = (label = "1", edit?: (p: string, b: Buffer) => Buffer) => listed(join(PKGS, "hostile", "good"), "hostile-good", label, edit);

/** A cockpit whose ui list the test sets (a fixture, or a failure), and what the area asked it. */
function cockpit(first: Fixture) {
  const state: { fx: Fixture | undefined; asked: string[]; queries: Array<string | { name: string; package: string }> } = { fx: first, asked: [], queries: [] };
  const t = {
    uiList: async () => {
      if (!state.fx) throw new Error("the cockpit cannot be reached");
      return { ok: true, value: { packages: [state.fx.pkg] } as UiListing };
    },
    uiCat: async (pkg: string, h: string) => reader(state.fx as Fixture)(pkg, h),
    list: async () => ({ ok: true, value: { queries: state.queries.map((q) => (typeof q === "string" ? { name: q } : q)) } }),
    ask: async (req: { name: string }) => {
      state.asked.push(req.name);
      return { ok: true, value: { results: { head: { vars: ["n"] }, results: { bindings: [{ n: { type: "literal", value: "3" } }] } } } };
    },
  } as unknown as Transport;
  return { t, state };
}

function windowUi() {
  const log = { closed: [] as string[], stale: [] as Array<[string, boolean]>, errors: [] as string[], info: [] as string[] };
  const ui: CompositionUi = {
    showComposition: () => ({ post: () => undefined, urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    closePanel: (k) => log.closed.push(k),
    markStale: (k, s) => log.stale.push([k, s]),
    openPanels: () => [],
    info: (x) => log.info.push(x),
    error: (x) => log.errors.push(x),
    log: () => undefined,
  };
  return { ui, log };
}

function actPath(answer: () => Promise<"signed" | "cancelled" | "failed"> = async () => "signed") {
  const acts: Control[] = [];
  const expects: Array<ExpectRevision | undefined> = [];
  const path: ActPath = {
    act: async (c, _about, _fields, _title, expect) => {
      acts.push(c);
      expects.push(expect);
      return answer();
    },
    open: async () => "opened",
    identityName: () => "qa-decider",
  };
  return { path, acts, expects };
}

const signIntent = (h: CompositionHost, n: number) => ({ type: "kton:intent", intent: { id: `s#t.${n}`, kind: "sign", from: h.plan.uses[0]?.key, about: SUBJECT.claim, control: { package: "hostile-good", name: "approve" } } });

async function opened(path: ActPath) {
  const c = cockpit(good("1"));
  const w = windowUi();
  const area = new PackagesArea(c.t, w.ui, path);
  await area.refresh();
  const key = `hostile-good/${area.loaded?.entries[0]?.file}`;
  const host = (await area.openSlot(key, SUBJECT)) as CompositionHost;
  assert.ok(host instanceof CompositionHost);
  return { ...c, ...w, area, host, panel: `composition:${key}` };
}

test("stale panels: after an upgrade (same name, new revision) the old panel is closed, and its control never signs", async () => {
  const { path, acts } = actPath();
  const o = await opened(path);
  await o.host.onMessage(signIntent(o.host, 1));
  assert.equal(acts.length, 1, "at revision 1 the act goes through");
  o.state.fx = good("2");
  await o.area.refresh();
  assert.deepEqual(o.log.closed, [o.panel]);
  assert.match(o.log.info.at(-1) ?? "", /package hostile-good changed revision/);
  // the old panel's frame is still there for a moment: its intent is refused, nothing reaches the sign path
  await o.host.onMessage(signIntent(o.host, 2));
  assert.equal(acts.length, 1, "no sign with the old revision's control");
  assert.match(o.log.errors.at(-1) ?? "", /Not signed: Review: the panel is closed/);
});

test("stale panels: an upgrade the area has not polled yet is still refused at the act (the panel's revision is checked then)", async () => {
  const { path, acts } = actPath();
  const o = await opened(path);
  // a second area instance would see revision 2; here the loaded packages change under the open panel
  o.state.fx = good("2");
  const reloaded = await loadPackages({ packages: [o.state.fx.pkg] }, reader(o.state.fx));
  o.area.loaded = reloaded;
  await o.host.onMessage(signIntent(o.host, 1));
  assert.equal(acts.length, 0);
  assert.match(o.log.errors.at(-1) ?? "", /package hostile-good changed revision/);
});

test("failed poll: a failed ui list closes no panel; the panels are marked stale, and current again on the next good poll", async () => {
  const { path, acts } = actPath();
  const o = await opened(path);
  o.state.fx = undefined;
  await o.area.refresh();
  assert.deepEqual(o.log.closed, [], "nothing closed");
  assert.deepEqual(o.log.stale, [[o.panel, true]]);
  assert.match(o.area.error ?? "", /cannot be reached/);
  await o.host.onMessage(signIntent(o.host, 1));
  assert.equal(acts.length, 1, "the panel keeps the last good packages");
  o.state.fx = good("1");
  await o.area.refresh();
  assert.deepEqual(o.log.stale, [[o.panel, true], [o.panel, false]]);
  assert.deepEqual(o.log.closed, []);
});

test("a panel with a sign dialog open is never closed under it: it closes when the dialog is answered; the act carries the revision it was offered at", async () => {
  let answer: (r: "failed") => void = () => undefined;
  const { path, acts, expects } = actPath(() => new Promise((r) => (answer = r)));
  const o = await opened(path);
  const r1 = o.area.loaded?.packages["hostile-good"]?.revision;
  const signing = o.host.onMessage(signIntent(o.host, 1));
  await new Promise((r) => setImmediate(r));
  assert.equal(acts.length, 1, "the dialog is open");
  // the sign path confirms this revision fresh before say (R1 on #177; controller tests): after revision 2, no claim
  assert.deepEqual(expects[0], { package: "hostile-good", revision: r1 });
  o.state.fx = good("2");
  await o.area.refresh();
  assert.deepEqual(o.log.closed, [], "not closed under the dialog");
  answer("failed");
  await signing;
  assert.deepEqual(o.log.closed, [o.panel], "closed once the dialog was answered");
});

test("tiles ask the package's named query: a name two packages bring goes as <package>/<name>", async () => {
  const tile = (p: string, b: Buffer) => (p === "ui/review.json" ? Buffer.from(JSON.stringify({ slot: "home-tile", label: "Items", query: "items" })) : b);
  const c = cockpit(good("1", tile));
  c.state.queries = ["hostile-good/items", "other/items"];
  const w = windowUi();
  const area = new PackagesArea(c.t, w.ui, actPath().path);
  await area.refresh();
  assert.deepEqual(c.state.asked, ["hostile-good/items"]);
  assert.match(JSON.stringify(area.homeNodes()), /"label":"Items","description":"3"/);
  // no clash: the bare name, as the cockpit offers it
  c.state.queries = ["items"];
  c.state.asked.length = 0;
  const again = new PackagesArea(c.t, w.ui, actPath().path);
  await again.refresh();
  assert.deepEqual(c.state.asked, ["items"]);
});

test("a leaf's product@1 serves its own entry's package only, never another admitted package's file", async () => {
  const bytes = (s: string) => new Uint8Array(Buffer.from(s));
  const hash = (s: string) => `sha256:${createHash("sha256").update(s).digest("hex")}`;
  const loaded = {
    packages: { mine: { name: "mine", id: "id-mine", revision: "r1" }, other: { name: "other", id: "id-other", revision: "r1" } },
    byHash: new Map([
      [hash("own"), new Map([["id-mine", { pkg: "id-mine", hash: hash("own"), type: "text/plain" }]])],
      [hash("theirs"), new Map([["id-other", { pkg: "id-other", hash: hash("theirs"), type: "text/plain" }]])],
    ]),
    controls: new Map(),
  } as unknown as Loaded;
  const backend = { bytes: async (_p: string, h: string) => bytes(h === hash("own") ? "own" : "theirs") } as unknown as Backend;
  const posted: unknown[] = [];
  const h = new LeafHost({ decl: { requires: [], optional: ["product@1"] }, slot: "record-view" }, { label: "L", package: "mine" }, { id: SUBJECT.id, closed: {} }, loaded, backend, { post: (m) => posted.push(m), log: () => undefined });
  await h.onMessage({ type: "kton:request", id: "p#x.1", cap: "product@1", args: { hash: hash("own") } });
  assert.match(JSON.stringify(posted.at(-1)), /"type":"kton:data"/);
  await h.onMessage({ type: "kton:request", id: "p#x.2", cap: "product@1", args: { hash: hash("theirs") } });
  assert.match(JSON.stringify(posted.at(-1)), /kton:refused.*is no file of package mine/);
});

test("the member batch stops at the first refusal: no member is read after it", async () => {
  const f = listed(join(PKGS, "kton-web-test"), "kton-web-test", "test");
  assert.ok(f.pkg.members.length > 2 * READ_WIDTH, "enough members to tell");
  const first = f.pkg.members[0]?.hash as string;
  f.blobs.set(first, Buffer.from("tampered"));
  let reads = 0;
  const read = reader(f);
  const l = await loadPackages({ packages: [f.pkg] }, async (p, h) => {
    reads++;
    return read(p, h);
  });
  assert.equal(l.refusals[0]?.code, "package.tampered");
  assert.ok(reads <= READ_WIDTH, `${reads} reads: only those already started when the refusal came`);
});

/** The hostile-good review entry with entry scopes (ktonpkg v0.9.11: scopes.records on review-view / record-view). */
async function openedWithScopes(path: ActPath, records: string) {
  const fx = good("1");
  (fx.pkg as unknown as { ui: Array<Record<string, unknown>> }).ui = fx.pkg.ui.map((e) => ({ ...e, scopes: { records } }));
  const c = cockpit(fx);
  const w = windowUi();
  const area = new PackagesArea(c.t, w.ui, path);
  await area.refresh();
  const key = `hostile-good/${area.loaded?.entries[0]?.file}`;
  const host = await area.openSlot(key, SUBJECT);
  return { ...c, ...w, area, host, key };
}

test("entry scopes: a review-view's scopes.records is where its acts sign (the area's records-scope path); a non-label is refused", async () => {
  const intos: unknown[] = [];
  const path: ActPath = {
    // the signed callback (the claim id for a nudge) is the host's; the rest is what these tests check
    act: async (_c, _a, _f, _t, _e, into) => { const { signed: _s, origin: _o, ...rest } = into ?? {}; intos.push(rest); return "signed"; },
    open: async () => "opened",
    identityName: () => "qa-decider",
  };
  const o = await openedWithScopes(path, "qa.review");
  assert.ok(o.host instanceof CompositionHost);
  await o.host.onMessage(signIntent(o.host, 1));
  assert.deepEqual(intos, [{ scope: "qa.review" }]);
  for (const bad of ["https://kton.dev/scope/x", "../x", "sha256:abc", ""]) {
    const b = await openedWithScopes(path, bad);
    assert.equal(b.host, undefined, `${JSON.stringify(bad)} opens nothing`);
    assert.match(b.log.errors.at(-1) ?? "", /scopes\.records .* is not a scope label/);
  }
});

test("looked-at: the evidence a panel opened goes with its acts (in memory, per panel); a refused open is not listed", async () => {
  const intos: Array<{ opened?: readonly string[] } | undefined> = [];
  const path: ActPath = {
    // the signed callback (the claim id for a nudge) is the host's; the rest is what these tests check
    act: async (_c, _a, _f, _t, _e, into) => { const { signed: _s, origin: _o, ...rest } = into ?? {}; intos.push(rest); return "signed"; },
    open: async (target, opened) => {
      const s = target["source"] as { path?: string } | undefined;
      if (s?.path === "refused.md") return "not opened: does not hash";
      opened?.(`kton-src:/r/${s?.path}?c`);
      return "Opened";
    },
    identityName: () => "qa-decider",
  };
  const o = await openedWithScopes(path, "qa.review");
  const h = o.host as CompositionHost;
  const open = (n: number, p: string) => h.onMessage({ type: "kton:intent", intent: { id: `o#${n}`, kind: "open", from: h.plan.uses[0]?.key, source: { repo: "r", commit: "c", path: p } } });
  await open(1, "a.md");
  await open(2, "refused.md");
  await open(3, "b.md");
  await open(4, "a.md");
  assert.deepEqual(openedOf(o.area, o.key), ["kton-src:/r/a.md?c", "kton-src:/r/b.md?c"]);
  await h.onMessage(signIntent(h, 5));
  assert.deepEqual(intos.at(-1), { scope: "qa.review", opened: ["kton-src:/r/a.md?c", "kton-src:/r/b.md?c"] });
  // a new view session (the panel opened again) starts with nothing looked at
  const again = (await o.area.openSlot(o.key, SUBJECT)) as CompositionHost;
  assert.deepEqual(openedOf(o.area, o.key), []);
  await again.onMessage(signIntent(again, 6));
  assert.deepEqual(intos.at(-1), { scope: "qa.review" });
});

test("a query name two packages bring, listed plainly with each package: the panel's package asks it qualified", async () => {
  const tile = (p: string, b: Buffer) => (p === "ui/review.json" ? Buffer.from(JSON.stringify({ slot: "home-tile", label: "Items", query: "items" })) : b);
  const c = cockpit(good("1", tile));
  c.state.queries = [{ name: "items", package: "hostile-good" }, { name: "items", package: "qa.review2" }];
  const area = new PackagesArea(c.t, windowUi().ui, actPath().path);
  await area.refresh();
  assert.deepEqual(c.state.asked, ["hostile-good/items"]);
  // one package only: the bare name
  c.state.queries = [{ name: "items", package: "hostile-good" }];
  c.state.asked.length = 0;
  await new PackagesArea(c.t, windowUi().ui, actPath().path).refresh();
  assert.deepEqual(c.state.asked, ["items"]);
});

test("a query name two packages bring is asked qualified also when the cockpit's listing could not be read", async () => {
  const tile = (p: string, b: Buffer) => (p === "ui/review.json" ? Buffer.from(JSON.stringify({ slot: "home-tile", label: "Items", query: "items" })) : b);
  const one = good("1", tile);
  const two = listed(join(PKGS, "hostile", "good"), "qa.second", "1", tile);
  const c = cockpit(one);
  const t = Object.assign(c.t, {
    uiList: async () => ({ ok: true, value: { packages: [one.pkg, two.pkg] } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(pkg.includes("qa.second") ? two : one)(pkg, h),
    list: async () => ({ ok: false, refusal: { code: "config.invalid", reason: "no listing" } }),
  }) as unknown as Transport;
  await new PackagesArea(t, windowUi().ui, actPath().path).refresh();
  assert.deepEqual([...c.state.asked].sort(), ["hostile-good/items", "qa.second/items"]);
});

test("requireReviewed through the area: a review row whose approvedCommit is a 7-hex prefix keeps the act blocked; the full sha unblocks it", async () => {
  const full = "0123456789abcdef0123456789abcdef01234567";
  const reviewRows = (approved: string) => ({ ok: true, value: { results: { head: { vars: ["approvedCommit", "by"] }, results: { bindings: [{ approvedCommit: { type: "literal", value: approved }, by: { type: "literal", value: "R" } }] } } } });
  let approved = full.slice(0, 7);
  const t = { ask: async () => reviewRows(approved) } as unknown as Transport;
  const { path } = actPath();
  // the host's reviewedState, as sources.reviewedState uses its callback: a commit with no review from reviewOf is missing
  path.reviewedState = async (_repo, _head, reviewOf) => {
    const review = reviewOf(full);
    return { commits: [{ sha: full, subject: "change", author: "a", date: "d", ...(review ? { review } : {}) }], missing: review ? [] : [full] };
  };
  const area = new PackagesArea(t, windowUi().ui, path);
  const state = () => (area as unknown as { reviewState(pkg: string, r: unknown): Promise<{ blocked?: string; lines: string[] }> }).reviewState("p", { repo: "app", head: "main", reviews: "reviews" });
  const short = await state();
  assert.match(short.blocked ?? "", /1 commit under this rerun has no review: 0123456/, "a prefix of the sha is not a review that counts");
  approved = full;
  assert.equal((await state()).blocked, undefined);
});

test("the architecture view opens as one panel from what the cockpit lists; its tables are answered by the window, the cockpit is asked only its questions", async () => {
  const { loadBuiltin } = await import("../src/packages/vendored.js");
  const c = cockpit(good("1"));
  const calls: string[] = [];
  const asked: string[] = [];
  const t = {
    ...c.t,
    list: async () => ({ ok: true as const, value: { templates: [], queries: [{ name: "items", parameters: [], package: "hostile-good" }], workflows: [] } }),
    ask: async (req: { sparql?: string; query?: string }) => {
      // the feed (what arrived from a source) is not one of the view's questions
      if (req.query === "feed") return { ok: true as const, value: { query: "feed", ref: "", raw: "", feed: { records: [], cursor: "c" } } };
      asked.push(req.sparql?.split("\n")[0] ?? "");
      return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [{ n: "2" }] } } };
    },
    configGet: async () => ({ ok: true as const, value: { path: "/r/.kton/cockpit.config.json", sessionId: "s", config: {} } }),
    indexRegistries: async () => ({ ok: true as const, value: { kind: "oxigraph", answering: true, registries: [], roots: [] } }),
    indexStatus: async () => ({ ok: true as const, value: { kind: "oxigraph", warnings: [], building: [] } }),
    federationList: async () => ({ ok: true as const, value: [] }),
    version: async () => ({ ok: true as const, value: { text: "cockpit 0.5.13" } }),
    graph: async () => ({ ok: true as const, value: { records: [], keys: {}, names: {}, packages: {} } }),
  } as unknown as Transport;
  const shown: Array<{ key: string; label: string }> = [];
  const w = windowUi();
  const ui: CompositionUi = { ...w.ui, showComposition: (key, label, ...rest) => (shown.push({ key, label }), w.ui.showComposition(key, label, ...rest)) };
  const area = new PackagesArea(t, ui, actPath().path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  const host = await area.openArchitecture();
  assert.ok(host instanceof CompositionHost, w.log.errors.join("; "));
  assert.deepEqual(shown, [{ key: "composition:architecture", label: "Architecture" }]);
  assert.equal(asked.length, 8, "the eight questions, and nothing for the tables");
  assert.ok(asked.every((q) => q.startsWith("#")), "each is the text of a package query file");
  assert.deepEqual(c.state.asked, [], "no named query went to the cockpit");
  // a table is answered by the window
  const rows = (await (area as unknown as { named: (p: string, n: string, t: object) => Promise<{ results: { bindings: unknown[] } }> }).named("@workbench", "arch-installed", {})).results.bindings;
  assert.equal(rows.length, 1);
  void calls;
});

test("the architecture view says why it cannot open when this shell carries no workbench blocks", async () => {
  const c = cockpit(good("1"));
  const w = windowUi();
  const area = new PackagesArea(c.t, w.ui, actPath().path);
  assert.equal(await area.openArchitecture(), undefined);
  assert.match(w.log.errors[0] ?? "", /carries no workbench blocks/);
});

test("a scope's claims open as a panel of their own: three asks bind the scope, an Open act shows a claim's JSON, a scope this window cannot resolve is named", async () => {
  const { loadBuiltin } = await import("../src/packages/vendored.js");
  const c = cockpit(good("1"));
  const seed = "a".repeat(64);
  const claim = "b".repeat(64);
  const asks: Array<{ query: string; ref?: string; bind?: unknown }> = [];
  const t = {
    ...c.t,
    list: async () => ({ ok: true as const, value: { templates: [], queries: [], workflows: [] } }),
    ask: async (req: { query: string; sparql?: string; ref?: string; bindTerms?: unknown }) => {
      asks.push({ query: req.query, ...(req.ref ? { ref: req.ref } : {}), ...(req.bindTerms ? { bind: req.bindTerms } : {}) });
      if (req.query === "scope") return { ok: true as const, value: { query: "scope", ref: "", raw: "", seal: { complete: true, heads: ["h"], chainLength: 1, writers: [] } } };
      if (req.sparql?.includes("?p ?o")) return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [{ c: `https://kton.dev/o/${claim}`, p: "https://kton.dev/v/lab/value", o: "hi" }] } } };
      if (req.bindTerms) return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [{ c: `https://kton.dev/o/${claim}`, t: "https://example.org/t/note", when: "2026-11-20T09:05:00Z", signers: "", about: "", replaces: "", replacedBy: "" }] } } };
      return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [{ scope: `https://kton.dev/o/${seed}`, n: "1" }] } } };
    },
    configGet: async () => ({ ok: true as const, value: { path: "/r/.kton/cockpit.config.json", sessionId: "s", config: { claims: { scopes: { ops: seed } } } } }),
    indexRegistries: async () => ({ ok: true as const, value: { kind: "oxigraph", answering: true, registries: [], roots: [] } }),
    indexStatus: async () => ({ ok: true as const, value: { kind: "oxigraph", warnings: [], building: [] } }),
    federationList: async () => ({ ok: true as const, value: [] }),
    version: async () => ({ ok: true as const, value: { text: "cockpit 0.5.13" } }),
    graph: async () => ({ ok: true as const, value: { records: [], keys: {}, names: {}, packages: {} } }),
  } as unknown as Transport;
  const shown: Array<{ key: string; label: string }> = [];
  const texts: Array<{ title: string; text: string }> = [];
  const w = windowUi();
  const ui: CompositionUi = { ...w.ui, showComposition: (key, label, ...rest) => (shown.push({ key, label }), w.ui.showComposition(key, label, ...rest)), openText: async (title, text) => (texts.push({ title, text }), `Opened ${title}`) };
  const area = new PackagesArea(t, ui, actPath().path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  assert.match(await area.revealArch({ kind: "scope", name: "ops" }), /not a scope this window can resolve/, "before the view is read, a label is not known");
  await area.openArchitecture();
  asks.length = 0;
  assert.equal(await area.revealArch({ kind: "scope", name: "ops" }), "Opened the claims of ops");
  assert.deepEqual(shown.map((s) => s.label), ["Architecture", "Claims · ops"]);
  assert.deepEqual(asks.map((a) => a.query).sort(), ["scope", "sparql", "sparql"]);
  assert.equal(asks.find((a) => a.query === "scope")?.ref, `sha256:${seed}`);
  assert.deepEqual(asks.filter((a) => a.query === "sparql").map((a) => a.bind), [{ SCOPE: { type: "iri", value: `https://kton.dev/o/${seed}` } }, { SCOPE: { type: "iri", value: `https://kton.dev/o/${seed}` } }]);
  // the Open act: the claim as JSON, read-only; a claim this window did not list is refused
  assert.equal(await area.revealArch({ kind: "claim", name: claim }), `Opened claim/${claim.slice(0, 8)}`);
  assert.deepEqual(JSON.parse(texts[0]?.text ?? "{}").fields, { value: "hi" });
  assert.match(await area.revealArch({ kind: "claim", name: "c".repeat(64) }), /lists no such claim/);
  assert.match(await area.revealArch({ kind: "scope", name: "../etc" }), /not a scope this window can resolve/);
});

test("the jobs view opens as one panel with the jobs block planned form B; its model comes from the window's runs and is built again when they change; a node's act starts its ray with the node's origin", async () => {
  const { loadBuiltin } = await import("../src/packages/vendored.js");
  const c = cockpit(good("1"));
  const started: Array<{ workflow: string; origin?: unknown }> = [];
  const t = {
    ...c.t,
    workflowRun: async (req: { workflow: string; origin?: unknown }) => (started.push(req), { ok: true as const, value: { runId: "run-x", name: req.workflow } }),
  } as unknown as Transport;
  const shown: string[] = [];
  const w = windowUi();
  const ui: CompositionUi = { ...w.ui, showComposition: (key, label, ...rest) => (shown.push(key), w.ui.showComposition(key, label, ...rest)) };
  const area = new PackagesArea(t, ui, actPath().path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  let runs: Array<Record<string, unknown>> = [];
  let opened = 0;
  area.jobsSource = { runs: () => runs as never, mine: () => true, opened: () => void opened++ };
  const host = await area.openJobs("*");
  assert.ok(host instanceof CompositionHost, w.log.errors.join("; "));
  assert.deepEqual(shown, ["composition:jobs"]);
  assert.equal(opened, 1, "the jobs were opened: the news is read");
  const use = (host as unknown as { plan: { uses: Array<{ key: string; block: string; options: Record<string, unknown> }> } }).plan.uses[0];
  assert.equal(use?.block, "@workbench/jobs");
  const model = use?.options["jobs"] as { ok: boolean; title: string; jobs: unknown[]; nodes: Array<{ name: string; acts: unknown[] }> };
  assert.equal(model.ok, true, "form B: the block's data is the shell's own model");
  assert.equal(model.title, "All packages");
  assert.equal(model.jobs.length, 0);
  // the runs change: every open jobs block is sent its model again
  runs = [{ id: "run-1", state: "running", origin: { kind: "act", package: "hostile-good", composition: "nope", act: "r", identity: "qa-decider" }, start: new Date().toISOString() }];
  await area.refreshJobs();
  const again = (host as unknown as { overrides: Map<string, Record<string, unknown>> }).overrides.get(use?.key ?? "")?.["jobs"] as { ok: boolean; elsewhere: number; jobs: unknown[] };
  assert.equal(again.ok, true);
  assert.equal(again.jobs.length, 1, "the run the window now knows is placed under its package");
  assert.equal(again.elsewhere, 0);
});

test("the jobs view says why it cannot open when this shell carries no workbench blocks", async () => {
  const c = cockpit(good("1"));
  const w = windowUi();
  const area = new PackagesArea(c.t, w.ui, actPath().path);
  assert.equal(await area.openJobs("*"), undefined);
  assert.match(w.log.errors.join("\n"), /Jobs cannot be shown: this shell carries no workbench blocks\./);
});

test("a node's act from the jobs block's empty state: a hole-free ray starts with the node's origin; an act that needs values (a request, a ray with holes) is refused by the host, whatever the frame says", async () => {
  const { jobsFixture } = await import("./jobs-fixture.js");
  const c = cockpit(good("1"));
  const started: Array<{ workflow: string; origin?: unknown }> = [];
  const t = { ...c.t, workflowRun: async (req: { workflow: string; origin?: unknown }) => (started.push(req), { ok: true as const, value: { runId: "run-x", name: req.workflow } }) } as unknown as Transport;
  const w = windowUi();
  const area = new PackagesArea(t, w.ui, actPath().path) as unknown as { loaded: unknown; jobsAct: (o: object, root: string, node: string, i: number) => Promise<string> };
  area.loaded = { ...jobsFixture(), entries: [], controls: new Map(), refusals: [], versions: [], notAdmitted: [], byHash: new Map() };
  const free = await area.jobsAct({ root: "p1/c1" }, "p1/c1", "p1/c1/a", 0);
  assert.match(free, /started render|ran render/);
  assert.equal(started.length, 1);
  assert.deepEqual((started[0]?.origin as { part?: string; act?: string }).part, "a");
  const request = await area.jobsAct({ root: "p1/c3" }, "p1/c3", "p1/c3/z", 0);
  assert.match(request, /needs values: start it where the act is shown/);
  assert.equal(started.length, 1, "a request is never started from here");
  assert.equal(await area.jobsAct({ root: "p1/c1" }, "p1/c1", "p1/c1/a", 99), "this node offers no such act");
});

test("the request claims are read through the cockpit only while a jobs block is open: two asks (requests, answers) when due, none otherwise, again after a claim moved; a refused read keeps the last", async () => {
  const { loadBuiltin } = await import("../src/packages/vendored.js");
  const { jobsFixture } = await import("./jobs-fixture.js");
  const c = cockpit(good("1"));
  const asked: string[] = [];
  let refuse = false;
  const hex = (x: string) => x.repeat(64);
  const t = {
    ...c.t,
    ask: async (req: { sparql?: string }) => {
      asked.push(req.sparql?.includes("?a a nk:Claim") ? "answers" : "requests");
      if (refuse) return { ok: false as const, refusal: { code: "kernel", reason: "the index is busy" } };
      const rows = req.sparql?.includes("?a a nk:Claim") ? [] : [{ c: { value: `https://kton.dev/o/${hex("1")}` }, when: { value: "2026-12-09T10:00:00Z" }, origin: { value: JSON.stringify({ kind: "act", package: "p1", composition: "c1", part: "a", act: "x", identity: "qa" }) } }];
      return { ok: true as const, value: { query: "sparql", ref: "", raw: "", results: { head: { vars: [] }, results: { bindings: rows } } } };
    },
  } as unknown as Transport;
  const w = windowUi();
  const logs: string[] = [];
  const ui: CompositionUi = { ...w.ui, log: (l) => void logs.push(l) };
  const area = new PackagesArea(t, ui, actPath().path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench"))) as unknown as { loaded: unknown; jobRequests: Array<{ claim: string }>; requestsStale: boolean; refreshJobs(): Promise<void>; openJobs(root: string): Promise<unknown>; claimsChanged(): number };
  const f = jobsFixture().packages as unknown as Record<string, { templates: Record<string, { decl: Record<string, unknown> }> }>;
  f["p1"]!.templates["ask-thing"] = { decl: { predicate: "https://example.org/v/askThing" } };
  f["p1"]!.templates["ask-thing-result"] = { decl: { predicate: "https://example.org/v/askThingResult", answers: "ask-thing" } };
  area.loaded = { packages: f, entries: [], controls: new Map(), refusals: [], versions: [], notAdmitted: [], byHash: new Map() };
  await area.refreshJobs();
  assert.deepEqual(asked, [], "no jobs block is open: nothing is asked");
  const host = await area.openJobs("*");
  assert.ok(host instanceof CompositionHost, w.log.errors.join("; "));
  assert.deepEqual(asked.sort(), ["answers", "requests"], "opening the block reads the two");
  assert.equal(area.jobRequests.length, 1);
  asked.length = 0;
  await area.refreshJobs();
  assert.deepEqual(asked, [], "a read that is not due is not asked again");
  area.claimsChanged();
  await area.refreshJobs();
  assert.deepEqual(asked.sort(), ["answers", "requests"], "a claim moved: read again, once");
  asked.length = 0;
  refuse = true;
  area.requestsStale = true;
  await area.refreshJobs();
  assert.equal(area.jobRequests.length, 1, "a refused read keeps the last");
  assert.ok(logs.some((l) => /the request claims could not be read \(the index is busy\)/.test(l)));
});

// kton-review PR 636: a branch's row (ADR-031) opens on all its seeds, by its label and by the text it shows; each seed is
// asked on its own and both seeds' claims are in the one panel.
test("kton-review 636: a branch row opens on all its seeds, by its label and by its text", async () => {
  const { loadBuiltin } = await import("../src/packages/vendored.js");
  const c = cockpit(good("1"));
  const s1 = "1".repeat(64);
  const s2 = "2".repeat(64);
  const claimOf = (s: string) => (s === s1 ? "b" : "c").repeat(64);
  const asks: Array<{ query: string; ref?: string }> = [];
  const t = {
    ...c.t,
    list: async () => ({ ok: true as const, value: { templates: [], queries: [], workflows: [] } }),
    ask: async (req: { query: string; sparql?: string; ref?: string; bindTerms?: { SCOPE?: { value: string } } }) => {
      asks.push({ query: req.query, ...(req.ref ? { ref: req.ref } : {}) });
      if (req.query === "scope") return { ok: true as const, value: { query: "scope", ref: "", raw: "", seal: { complete: true, heads: ["h"], chainLength: 1, writers: [] } } };
      const bound = req.bindTerms?.SCOPE?.value.replace("https://kton.dev/o/", "");
      if (bound && req.sparql?.includes("?p ?o")) return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [] } } };
      if (bound) return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [{ c: `https://kton.dev/o/${claimOf(bound)}`, t: "https://example.org/t/note", when: bound === s1 ? "2026-11-20T09:05:00Z" : "2026-11-21T09:05:00Z", signers: "", about: "", replaces: "", replacedBy: "" }] } } };
      return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: [{ scope: `https://kton.dev/o/${s1}`, n: "1" }, { scope: `https://kton.dev/o/${s2}`, n: "1" }], claimGraphs: [{ label: "branch/x", seed: `https://kton.dev/o/${s1}`, claims: 1 }, { label: "branch/x", seed: `https://kton.dev/o/${s2}`, claims: 1 }] } } };
    },
    configGet: async () => ({ ok: true as const, value: { path: "/r/.kton/cockpit.config.json", sessionId: "s", config: {} } }),
    indexRegistries: async () => ({ ok: true as const, value: { kind: "oxigraph", answering: true, registries: [], roots: [] } }),
    indexStatus: async () => ({ ok: true as const, value: { kind: "oxigraph", warnings: [], building: [] } }),
    federationList: async () => ({ ok: true as const, value: [] }),
    version: async () => ({ ok: true as const, value: { text: "cockpit 0.5.13" } }),
    graph: async () => ({ ok: true as const, value: { records: [], keys: {}, names: {}, packages: {} } }),
  } as unknown as Transport;
  const shown: Array<{ key: string; label: string }> = [];
  const texts: Array<{ title: string; text: string }> = [];
  const w = windowUi();
  const ui: CompositionUi = { ...w.ui, showComposition: (key, label, ...rest) => (shown.push({ key, label }), w.ui.showComposition(key, label, ...rest)), openText: async (title, text) => (texts.push({ title, text }), `Opened ${title}`) };
  const area = new PackagesArea(t, ui, actPath().path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  await area.openArchitecture();
  for (const name of ["branch/x", "branch x"]) {
    asks.length = 0;
    assert.match(await area.revealArch({ kind: "scope", name }), /^Opened the claims of branch x/, name);
    assert.deepEqual(asks.filter((a) => a.query === "scope").map((a) => a.ref).sort(), [`sha256:${s1}`, `sha256:${s2}`], `${name}: each seed's chain is asked`);
    for (const s of [s1, s2]) assert.equal(await area.revealArch({ kind: "claim", name: claimOf(s) }), `Opened claim/${claimOf(s).slice(0, 8)}`, `${name}: the claim of seed ${s.slice(0, 1)} is in the panel`);
  }
  assert.ok(shown.some((s) => s.label === "Claims · branch x"), JSON.stringify(shown));
});
