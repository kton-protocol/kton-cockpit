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
  const selected = () => /<option value="[^"]*" selected>([^<]*)<\/option>/.exec(el.innerHTML)?.[1] ?? "All";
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
  assert.match(t.el.innerHTML, /<span class="kton-muted" data-filter-note>No rows for river, so showing all<\/span>/);
  // the note sits right after the filter select (what it explains), and is gone once the reader picks
  assert.match(t.el.innerHTML, /<\/select><\/label><span class="kton-muted" data-filter-note>/);
  t.pick("stone");
  assert.doesNotMatch(t.el.innerHTML, /data-filter-note/);
  const lit = await mounted({ filterDefault: "river" }, ["stone", "reed"]);
  assert.match(lit.el.innerHTML, /No rows for river, so showing all/);
  const noNames = await mounted({ filterDefault: "$me" }, ["stone", "reed"]);
  assert.match(noNames.el.innerHTML, /No rows for this window, so showing all/, "no names resolved at all: still a plain name, never \"you\"");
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

test("filterDefault \"$me\" with the person's short name first: it matches a plain name in the column and the note names it", async () => {
  // personName "river" is first among the names (the signer labels follow); owner values in the data are plain names
  const hit = await mounted({ filterDefault: "$me", filterMe: ["river", "river-win", "river-win-claims"] }, ["river", "stone", "river", "reed"]);
  assert.deepEqual([hit.selected(), hit.rows()], ["river", 2]);
  const miss = await mounted({ filterDefault: "$me", filterMe: ["river", "river-win", "river-win-claims"] }, ["stone", "reed"]);
  assert.match(miss.el.innerHTML, /No rows for river, so showing all/, "the note names the short name, not the longest");
});

test("filterDefault \"$me\": a padded personName setting (\" river \") is trimmed once, so the first name and the note read river", async () => {
  const { personNameOf } = await import("../src/identity.js");
  assert.deepEqual([personNameOf(" river "), personNameOf("river"), personNameOf(""), personNameOf(undefined), personNameOf(7)], ["river", "river", "", "", ""]);
  const t = await mounted({ filterDefault: "$me", filterMe: [personNameOf(" river "), "river-claims"] }, ["stone", "reed"]);
  assert.match(t.el.innerHTML, /data-filter-note>No rows for river, so showing all</, "no padding in the note");
});
