// The rows option filterDefault: the table opens on "$me" (this window's person) or a literal value of the filterBy column, and falls back to
// All with a note when no row has it; the reader can still pick another value.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const rowsOf = (owners: string[]) => ({ head: { vars: ["title", "owner"] }, results: { bindings: owners.map((o, i) => ({ title: { value: `item ${i + 1}` }, owner: { value: o } })) } });

async function mounted(options: Record<string, unknown>, owners: string[]) {
  const m = await media("viewers/rows/rows.js");
  let change: ((e: unknown) => void) | undefined;
  const el: Any = { innerHTML: "", querySelector: (s: string) => (s === "select[data-filter-by]" && el.innerHTML.includes("data-filter-by") ? { addEventListener: (_t: string, f: (e: unknown) => void) => { change = f; } } : null), querySelectorAll: () => [] };
  m.mount(el, { use: { options: { columns: ["title"], filterBy: "owner", ...options }, key: "k#q" }, kit: { esc }, request: async () => rowsOf(owners), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  const rows = () => (el.innerHTML.match(/data-row="/g) ?? []).length;
  const selected = () => /<option selected>([^<]*)<\/option>/.exec(el.innerHTML)?.[1] ?? "All";
  return { el, rows, selected, pick: (v: string) => change?.({ target: { value: v } }) };
}

test("filterDefault: a literal value is the choice the table opens on, and only its rows show", async () => {
  const t = await mounted({ filterDefault: "river" }, ["river", "stone", "river", "stone", "stone"]);
  assert.deepEqual([t.rows(), t.selected()], [2, "river"]);
  assert.doesNotMatch(t.el.innerHTML, /data-filter-note/);
});

test("filterDefault \"$me\": the host's names for this window decide (a signer label, any case, a trailing tier), and the first value that is one of them is chosen", async () => {
  const t = await mounted({ filterDefault: "$me", filterMe: ["river", "river-claims", "9dbaee59"] }, ["stone-claims", "River-Claims (self)", "stone-claims", "river-claims"]);
  assert.equal(t.selected(), "River-Claims (self)", "the first value of the sorted choices that is this window's");
  assert.equal(t.rows(), 1);
  const id = await mounted({ filterDefault: "$me", filterMe: ["river", "9dbaee59"] }, ["9dbaee59", "stone", "9dbaee59"]);
  assert.deepEqual([id.selected(), id.rows()], ["9dbaee59", 2], "a key id too");
});

test("filterDefault: no row has the value: every row shows, with a muted note saying so", async () => {
  const t = await mounted({ filterDefault: "$me", filterMe: ["river", "river-claims"] }, ["stone", "reed", "stone"]);
  assert.equal(t.rows(), 3);
  assert.match(t.el.innerHTML, /<span class="kton-muted" data-filter-note>no rows for river: showing all<\/span>/);
  const lit = await mounted({ filterDefault: "river" }, ["stone", "reed"]);
  assert.match(lit.el.innerHTML, /no rows for river: showing all/);
  const noNames = await mounted({ filterDefault: "$me" }, ["stone", "reed"]);
  assert.match(noNames.el.innerHTML, /no rows for you: showing all/, "no names resolved: says so plainly, shows all");
});

test("filterDefault: the reader can pick All or another value, and the default does not come back", async () => {
  const t = await mounted({ filterDefault: "river" }, ["river", "stone", "river", "stone", "stone"]);
  assert.equal(t.rows(), 2);
  t.pick("");
  assert.deepEqual([t.rows(), t.selected()], [5, "All"], "All");
  t.pick("stone");
  assert.deepEqual([t.rows(), t.selected()], [3, "stone"], "another value");
  t.pick("");
  assert.equal(t.rows(), 5, "All again: the default is only the opening choice");
  assert.doesNotMatch(t.el.innerHTML, /data-filter-note/);
});

test("filterDefault: without it the table opens on All, as before", async () => {
  const t = await mounted({}, ["river", "stone"]);
  assert.deepEqual([t.rows(), t.selected()], [2, "All"]);
});
