// A block's query is asked up to the cockpit's maximum, and an answer the cockpit says it cut is said so (ui-dryrun's parity run: 1,272 rows, 1,000 shown, no word).
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { BLOCK_ROW_LIMIT, PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import type { AskRequest, Transport } from "../src/transport/port.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;

function areaAnswering(value: Record<string, unknown>) {
  const asked: AskRequest[] = [];
  const t = { ask: async (r: AskRequest) => (asked.push(r), { ok: true, value }) } as unknown as Transport;
  const ui = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [] } as unknown as CompositionUi;
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa" };
  const area = new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  return { area: area as Any, asked };
}
const results = { head: { vars: ["a"] }, results: { bindings: [{ a: { type: "literal", value: "1" } }] } };

test("block limit: a named ask carries the cockpit's maximum (10000), never the default cut of 1000", async () => {
  assert.equal(BLOCK_ROW_LIMIT, 10000);
  const w = areaAnswering({ results });
  await w.area.named("p", "q", {});
  assert.equal(w.asked[0]?.limit, 10000);
});

test("block limit: an answer the cockpit says it cut (top level or under sparql) comes back marked, a whole one is not", async () => {
  for (const value of [{ results, truncated: true }, { sparql: { results, truncated: true } }]) {
    const r = await areaAnswering(value).area.named("p", "q", {});
    assert.equal(r.truncated, true);
    assert.equal(r.limit, 10000);
    assert.equal(r.results.bindings.length, 1, "the rows are kept");
  }
  const whole = await areaAnswering({ results }).area.named("p", "q", {});
  assert.equal(whole.truncated, undefined);
});

// the block
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
async function drawAnswer(options: Record<string, unknown>, answer: Record<string, unknown>): Promise<string> {
  const m = await import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers/rows/rows.js")).href);
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options, acts: [] }, kit: { esc }, request: async () => answer, intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  return el.innerHTML as string;
}
const rowsOf = (n: number) => Array.from({ length: n }, (_, i) => ({ s: { value: i % 2 ? "open" : "done" }, t: { value: `t${i}` } }));

test("cut notice: a cut answer says 'Showing the first n rows; the query has more' and marks the answer line and the tiles", async () => {
  const opts = { columns: ["t"], answerLine: "{n|element|elements}", tileFilter: ["column=s"] };
  const cut = await drawAnswer(opts, { head: { vars: ["s", "t"] }, results: { bindings: rowsOf(10) }, truncated: true, limit: 10 });
  assert.match(cut, /data-cut-note>Showing the first 10 rows; the query has more<\/p>/);
  assert.match(cut, /data-answer-line>10 elements <span class="kton-muted" data-cut-of>\(of the first 10\)<\/span>/);
  assert.match(cut, /data-cut-of-tiles>\(counts of the first 10\)/);
  const whole = await drawAnswer(opts, { head: { vars: ["s", "t"] }, results: { bindings: rowsOf(10) } });
  assert.doesNotMatch(whole, /data-cut/);
});

test("cut notice: thousands are written with a separator", async () => {
  const cut = await drawAnswer({ columns: ["t"] }, { head: { vars: ["s", "t"] }, results: { bindings: rowsOf(1000) }, truncated: true });
  assert.match(cut, /Showing the first 1,000 rows/);
});
