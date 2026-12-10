// Federation sources an ask went past (kton-cockpit #554, AskResult.unreadSources; ui-design 09.12.): the wording, the suffix on the counts, the problem (D15), the cut with it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { Problems } from "../src/problems.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import { assertAskResult } from "../src/transport/schema.js";
import { unreadOf } from "../src/unread.js";
import type { AskRequest, Transport } from "../src/transport/port.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", "&quot;": "", '"': "&quot;", "'": "&#39;" })[c] as string);
const src = (name: string, reason = "git fetch failed: remote hung up", code = "source.unreadable") => ({ name, code, reason });

test("the list: only source.unreadable is a source left out; other codes, nameless rows and repeats are dropped; the answer keeps the list through the schema check", () => {
  assert.deepEqual(unreadOf([src("a"), src("b", "x", "source.hidden"), { code: "source.unreadable" }, src("a", "again"), null, "x", src("c", "")]), [src("a"), src("c", "")]);
  assert.deepEqual(unreadOf(undefined), []);
  assert.deepEqual(unreadOf({ name: "a" }), []);
  const r = assertAskResult({ query: "producer", included: [], unreadSources: [src("a")] });
  assert.deepEqual(unreadOf(r.unreadSources), [src("a")]);
  assert.equal(assertAskResult({ query: "producer" }).unreadSources, undefined, "absent when every source was read");
});

// ---- the wording

test("wording: one source says its reason's first clause; two name themselves; three or more count; the tooltip has every full reason; the suffix says the same names", async () => {
  const m = await media("viewers/rows/rows.js");
  const one = m.unreadLine(m.unreadOf([src("a")]));
  assert.equal(one.text, "a couldn't be read (git fetch failed): these rows may be incomplete");
  assert.equal(one.tip, "a: git fetch failed: remote hung up");
  const two = m.unreadLine(m.unreadOf([src("a"), src("b", "no branch")]));
  assert.equal(two.text, "a and b couldn't be read: these rows may be incomplete");
  assert.equal(two.tip, "a: git fetch failed: remote hung up\nb: no branch");
  const three = m.unreadLine(m.unreadOf([src("a"), src("b"), src("c", "")]));
  assert.equal(three.text, "3 sources couldn't be read: these rows may be incomplete");
  assert.equal(three.tip, "a: git fetch failed: remote hung up\nb: git fetch failed: remote hung up\nc: couldn't be read", "the names, and the full reasons, are in the tooltip");
  assert.equal(m.unreadLine([{ name: "a", reason: "" }]).text, "a couldn't be read: these rows may be incomplete", "no reason: no brackets");
  assert.equal(m.withoutWords(m.unreadOf([src("a")])), "· without a");
  assert.equal(m.withoutWords(m.unreadOf([src("a"), src("b")])), "· without a and b");
  assert.equal(m.withoutWords(m.unreadOf([src("a"), src("b"), src("c")])), "· without 3 sources");
  assert.equal(m.firstClause("one; two"), "one");
  assert.equal(m.firstClause("multi\nline"), "multi");
});

// ---- the block

async function draw(options: Record<string, unknown>, answer: Record<string, unknown>): Promise<string> {
  const m = await media("viewers/rows/rows.js");
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["t"], ...options }, acts: [] }, kit: { esc }, request: async () => answer, intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  return el.innerHTML as string;
}
const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ s: { value: i % 2 ? "open" : "done" }, t: { value: `t${i}` } }));
const answer = (n: number, extra: Record<string, unknown> = {}) => ({ head: { vars: ["s", "t"] }, results: { bindings: rows(n) }, ...extra });

test("block: the line sits under the title in the warning class with the tooltip; the answer line and the tile counts say 'without'; the tiles themselves get no mark", async () => {
  const html = await draw({ title: "Things", answerLine: "{n|element|elements}", tileFilter: ["column=s"] }, answer(4, { unreadSources: [src("a")] }));
  assert.match(html, /<h3 data-block-title>Things<\/h3>.*data-answer-line>4 elements/);
  assert.match(html, /<p class="wb-unread" data-unread-note title="a: git fetch failed: remote hung up">a couldn&#39;t be read \(git fetch failed\): these rows may be incomplete<\/p>/);
  assert.match(html, /data-answer-line>[^<]*<span class="kton-muted" data-unread-of>· without a<\/span><\/p>/);
  assert.match(html, /<p class="kton-muted" data-unread-of-tiles>· without a<\/p>/);
  assert.ok(![...html.matchAll(/<button[^>]*data-tile[^>]*>.*?<\/button>/g)].some((x) => /without/.test(x[0])), "no mark inside a tile");
  assert.ok(html.indexOf("data-answer-line") < html.indexOf("data-unread-note"), "the line under the answer line, under the title");
});

test("block: with 2 and 3 sources the line and the suffix change; none or another code: nothing", async () => {
  const two = await draw({ answerLine: "{n} rows" }, answer(2, { unreadSources: [src("a"), src("b")] }));
  assert.match(two, />a and b couldn&#39;t be read: these rows may be incomplete</);
  assert.match(two, /data-unread-of>· without a and b</);
  const three = await draw({ answerLine: "{n} rows" }, answer(2, { unreadSources: [src("a"), src("b"), src("c")] }));
  assert.match(three, />3 sources couldn&#39;t be read: these rows may be incomplete</);
  assert.match(three, /data-unread-of>· without 3 sources</);
  for (const extra of [{}, { unreadSources: [] }, { unreadSources: [src("a", "x", "source.hidden")] }]) {
    const none = await draw({ answerLine: "{n} rows", tileFilter: ["column=s"] }, answer(2, extra));
    assert.doesNotMatch(none, /data-unread|wb-unread/, JSON.stringify(extra));
  }
});

test("block: when it comes back the line and the suffix go (the next answer has no list)", async () => {
  const m = await media("viewers/rows/rows.js");
  let current: Record<string, unknown> = answer(2, { unreadSources: [src("a")] });
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  const seen: string[] = [];
  m.mount(el, { use: { options: { columns: ["t"], answerLine: "{n} rows" }, acts: [] }, kit: { esc }, request: async () => current, intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  seen.push(el.innerHTML);
  assert.match(seen[0] as string, /data-unread-note/);
  // a redraw with a whole answer: the same block instance reads again on its refresh message; here a fresh mount stands for it
  current = answer(2);
  const el2: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el2, { use: { options: { columns: ["t"], answerLine: "{n} rows" }, acts: [] }, kit: { esc }, request: async () => current, intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  assert.doesNotMatch(el2.innerHTML, /data-unread|wb-unread|without/);
});

test("block: with a cut the cut comes first: its notice, then the line; the answer line says '(of the first n)' then 'without'", async () => {
  const html = await draw({ answerLine: "{n} rows", tileFilter: ["column=s"] }, answer(6, { truncated: true, limit: 6, unreadSources: [src("a"), src("b")] }));
  assert.ok(html.indexOf("data-cut-note") > 0 && html.indexOf("data-cut-note") < html.indexOf("data-unread-note"), "the cut notice first");
  assert.match(html, /data-cut-of>\(of the first 6\)<\/span> <span class="kton-muted" data-unread-of>· without a and b<\/span>/);
  assert.ok(html.indexOf("data-cut-of-tiles") < html.indexOf("data-unread-of-tiles"), "the tile counts: cut, then without");
});

test("css: the unread line is in the warning colour", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.wb-unread \{ color: var\(--wb-warn-fg\);/);
});

// ---- the window: D15 and the ask path

function area(answers: Array<Record<string, unknown>>) {
  const logs: string[] = [];
  const asked: AskRequest[] = [];
  const t = { ask: async (r: AskRequest) => (asked.push(r), { ok: true, value: { results: { head: { vars: ["a"] }, results: { bindings: [{ a: { type: "literal", value: "1" } }] } }, ...(answers.shift() ?? {}) } }) } as unknown as Transport;
  const ui = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [], info: () => undefined, error: () => undefined, log: (l: string) => logs.push(l) } as unknown as CompositionUi;
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa" };
  const a = new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench"))) as Any;
  a.problems = new Problems();
  return { a, logs, problems: a.problems as Problems };
}

test("ask path: unreadSources ride the answer (with the cut), and are one D15 problem of kind source per source, said once in the Output channel, cleared on a good read without a word", async () => {
  const { a, logs, problems } = area([
    { unreadSources: [src("a"), src("b", "no branch")] },
    { unreadSources: [src("a"), src("b", "no branch")], truncated: true },
    { unreadSources: [src("a")] },
    {},
  ]);
  const first = await a.named("p", "q", {});
  assert.deepEqual(first.unreadSources.map((u: { name: string }) => u.name), ["a", "b"]);
  assert.equal(first.truncated, undefined);
  assert.deepEqual(problems.visible().map((p) => [p.kind, p.where, p.message]).sort(), [["source", "a", "Source a couldn't be read: git fetch failed: remote hung up"], ["source", "b", "Source b couldn't be read: no branch"]]);
  const second = await a.named("p", "q", {});
  assert.equal(second.truncated, true);
  assert.equal(second.unreadSources.length, 2, "the cut and the sources left out stand together");
  assert.equal(problems.size, 2, "once per source, however many reads");
  assert.deepEqual(logs.filter((l) => l.startsWith("source ")), ["source a can't be read: git fetch failed: remote hung up", "source b can't be read: no branch"], "said once, with the full reason");
  await a.named("p", "q", {});
  assert.deepEqual(problems.visible().map((p) => p.where), ["a"], "b came back: its problem goes");
  const whole = await a.named("p", "q", {});
  assert.equal(whole.unreadSources, undefined, "a whole answer carries no list");
  assert.equal(problems.size, 0, "a read that succeeds clears the rest, with no message of its own");
  assert.deepEqual(logs.filter((l) => !l.startsWith("source ")), [], "nothing else is logged: no toast, no recovery line");
});

test("ask path: a source with another code, or none at all, is no problem", async () => {
  const { a, problems } = area([{ unreadSources: [src("a", "x", "source.hidden")] }]);
  const r = await a.named("p", "q", {});
  assert.equal(r.unreadSources, undefined);
  assert.equal(problems.size, 0);
});

test("ask path: an answer that read no source (a narrowed ask, the union held from an earlier call) leaves the problem and its log line; a federated one clears it", async () => {
  const { a, logs, problems } = area([
    { unreadSources: [src("a")] },
    { sparql: { graphs: ["g1"], claimGraphs: [{ graph: "g1" }] } },
    { index: { kind: "oxigraph", kept: true } },
    { index: { kind: "oxigraph", kept: false } },
  ]);
  await a.named("p", "q", {});
  assert.equal(problems.size, 1);
  const narrowed = await a.named("p", "q", {}, undefined, undefined, { graphs: ["g1"], isWide: () => false, onWide: () => undefined, onGraphs: () => undefined });
  assert.equal(narrowed.unreadSources, undefined);
  assert.equal(problems.size, 1, "a narrowed answer did not read the source: the problem stays");
  await a.named("p", "q", {});
  assert.equal(problems.size, 1, "the union held from an earlier call did not read it either");
  await a.named("p", "q", {});
  assert.equal(problems.size, 0, "a read of the sources now, without it: gone");
  assert.equal(logs.filter((l) => l.startsWith("source ")).length, 1, "said once");
});
