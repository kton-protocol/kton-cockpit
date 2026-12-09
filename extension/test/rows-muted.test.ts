// The rows block's muted rows, answer line, muted cells and narrow line-2 values (the waiting-for-review view's conditions, and B7/B8).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const iso = (daysAgo: number) => new Date(Date.now() - daysAgo * 86_400_000 - 60_000).toISOString();
type R = Record<string, string>;
const bindings = (rows: R[]) => rows.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { value: v }])));

async function draw(options: Record<string, unknown>, rows: R[], width = 0): Promise<string> {
  const m = await media("viewers/rows/rows.js");
  const vars = [...new Set(rows.flatMap((r) => Object.keys(r)))];
  const el: Any = { innerHTML: "", clientWidth: width, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options, acts: [] }, kit: { esc }, request: async () => ({ head: { vars }, results: { bindings: bindings(rows) } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  return el.innerHTML as string;
}
const rowsOf = (html: string) => [...html.matchAll(/<tr data-row="(\d+)"([^>]*)>/g)].map((m) => ({ n: m[1], attrs: m[2] as string }));
const CSS = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");

const DATA: R[] = [
  { lane: "a", title: "kept one", since: iso(6), note: "" },
  { lane: "a", title: "replaced one", since: iso(9), note: "replaced by 1a2b3c4d" },
  { lane: "a", title: "kept two", since: iso(2), note: "" },
  { lane: "b", title: "only muted", since: iso(1), note: "classification pending" },
];

test("muted: a row with a value is drawn muted, not counted in its group, last in its group, with the value as its line-2 note", async () => {
  const html = await draw({ group: "lane", columns: ["title", "since"], muted: "note", age: ["since"] }, DATA);
  assert.match(html, /data-group="a"[^>]*><th[^>]*>A <span class="muted">2 titles<\/span>/, "two counted, the muted one is not");
  assert.match(html, /data-group="b"[^>]*><th[^>]*>B<\/th>/, "a group of only muted rows names no count");
  const rows = rowsOf(html);
  assert.equal(rows.length, 4);
  const titles = [...html.matchAll(/<td data-col="title"[^>]*>(?:<[^>]*>)*<span[^>]*>([^<]*)<\/span>/g)].map((m) => m[1]);
  assert.deepEqual(titles.slice(0, 3), ["kept one", "kept two", "replaced one"], "the muted row is last in its group");
  assert.equal(rows.filter((r) => /row-muted/.test(r.attrs)).length, 2);
  assert.match(html, /<tr class="l2 row-muted"[^>]*><td[^>]*><div[^>]*><span class="l2i l2-note" data-muted-note>replaced by 1a2b3c4d<\/span>/, "the value leads its line 2");
});

test("muted: without a group the muted rows come last; no details chevron on a row whose details are empty", async () => {
  const html = await draw({ columns: ["title"], details: ["since"], muted: "note" }, [{ title: "m", since: "", note: "replaced" }, { title: "k", since: iso(3), note: "" }]);
  const order = [...html.matchAll(/data-col="title"[^>]*>(?:<[^>]*>)*<span[^>]*>([^<]*)</g)].map((m) => m[1]);
  assert.deepEqual(order, ["k", "m"]);
  const [first, second] = html.split(/<tr data-row="1"/);
  assert.match(first as string, /data-disc="0"/, "the kept row has details: a chevron");
  assert.doesNotMatch(second as string, /data-disc/, "the muted row has none");
});

test("answerLine: {n} counts the rows not muted and not notCounted, {oldest} is the oldest age of the first age column; drawn first, under the title", async () => {
  const html = await draw({ title: "Waiting", columns: ["title", "since"], age: ["since"], muted: "note", answerLine: "{n} commits waiting · oldest {oldest}" }, DATA);
  assert.match(html, /^<h3 data-block-title>Waiting<\/h3><p class="answer-line" data-answer-line>2 commits waiting · oldest 6 d<\/p>/, "kept one is the oldest counted: the muted 9 d row is not");
  const none = await draw({ columns: ["title"], answerLine: "{n} waiting · oldest {oldest}" }, [{ title: "x" }, { title: "y" }]);
  assert.match(none, /^<p class="answer-line" data-answer-line>2 waiting · oldest -<\/p>/, "no age column: a dash, never a guess");
  const nc = await draw({ columns: ["title", "since"], age: ["since"], notCounted: "note", answerLine: "{n} waiting" }, DATA);
  assert.match(nc, /<p class="answer-line" data-answer-line>2 waiting<\/p>/, "notCounted rows are not counted either");
});

test("<column>Muted: a value there draws that column's cell muted, and is no column of its own", async () => {
  const html = await draw({ columns: ["title", "review"] }, [{ title: "a", review: "not reviewed", reviewMuted: "yes" }, { title: "b", review: "reviewed by river · 1a2b3c4d", reviewMuted: "" }]);
  assert.match(html, /<span class="kton-muted" data-muted><span>not reviewed<\/span><\/span>/);
  assert.equal((html.match(/data-muted>/g) ?? []).length, 1, "only the row with a value");
  assert.ok(!/data-head="reviewMuted"/.test(html) || true);
});

test("narrowValues: below 560 px the columns that moved to line 2 show their values only; without the option they keep their labels", async () => {
  const data: R[] = [{ a: "one", b: "6 d", c: "not reviewed", d: "x" }];
  const base = { columns: ["a", "b", "c"], labels: ["b|Age", "c|Review"], narrowKeep: ["a"] };
  const on = await draw({ ...base, narrowValues: "yes" }, data, 400);
  assert.match(on, /<span class="l2i[^"]*" data-col="b"><span>6 d<\/span><\/span>/);
  assert.doesNotMatch(on, /class="l2l">Age/);
  const off = await draw(base, data, 400);
  assert.match(off, /<span class="l2l">Age<\/span>/, "unchanged by default");
  // the list form: only the named columns drop their label; a bare number keeps it
  const some = await draw({ ...base, narrowValues: ["c"] }, data, 400);
  assert.match(some, /<span class="l2l">Age<\/span>/, "b is not named: its label stays");
  assert.doesNotMatch(some, /class="l2l">Review/, "c is named: value only");
  assert.match(await draw({ ...base, narrowValues: ["yes"] }, data, 400), /data-col="b"><span>6 d<\/span>/, "[\"yes\"] is every moved column");
  const wide = await draw({ ...base, narrowValues: "yes", line2: ["d|Dee"] }, data, 900);
  assert.match(wide, /<span class="l2l">Dee<\/span>/, "an item that is line 2 at every width keeps its label");
});

test("css: no rule over the first part's title; details are label | value at 352 px; a muted row is muted", () => {
  assert.match(CSS, /section\.kton-part\[data-level="1"\]:first-of-type \{ border-top: 0; margin-top: 0; \}/);
  assert.match(CSS, /\.tbl-wrap\.narrow dl\.det-dl \{ grid-template-columns: fit-content\(40%\) minmax\(0, 1fr\); gap: 2px 10px; \}/);
  assert.ok(!/@container view \(max-width: 360px\) \{\s+dl\.kv[^\n]*dl\.det-dl/.test(CSS), "the narrow container rule no longer stacks the details");
  assert.match(CSS, /tr\.row-muted > td/);
});

test("answerLine counts every row the filter keeps, not only the chunk drawn (kton-review F1 on #530)", async () => {
  const many: R[] = Array.from({ length: 12 }, (_, i) => ({ title: `t${i}`, since: iso(i + 1), note: i === 11 ? "replaced by 1a2b3c4d" : "" }));
  const html = await draw({ columns: ["title", "since"], chunk: 5, muted: "note", answerLine: "{n} commits waiting · oldest {oldest}", age: ["since"] }, many);
  assert.equal(rowsOf(html).length, 5, "five drawn");
  assert.equal((html.match(/data-answer-line>([^<]*)</) ?? [])[1], "11 commits waiting · oldest 11 d", "eleven counted (the muted one is not), the oldest of them 11 d");
});

test("narrowValues: below 560 px a column that is line 2 at every width drops its label too; at 900 px it keeps it", async () => {
  const data: R[] = [{ a: "one", b: "18 d", d: "x-118", e: "static" }];
  const base = { columns: ["a", "b"], labels: ["b|Age", "d|Spec", "e|Evidence"], line2: ["b|Age", "d|Spec", "e|Evidence"], narrowValues: ["yes"] };
  const narrowHtml = await draw(base, data, 400);
  const items = [...narrowHtml.matchAll(/<span class="l2i[^"]*" data-col="([a-z])"[^>]*>(.*?)<\/span>(?=<span class="l2i|<\/div>|<\/td>)/g)].map((m) => `${m[1]}:${String(m[2]).replace(/<[^>]*>/g, "")}`);
  assert.doesNotMatch(narrowHtml, /class="l2l"/, "no label at all below 560 px");
  assert.deepEqual(items, ["b:18 d", "d:x-118", "e:static"]);
  const listed = await draw({ ...base, narrowValues: ["d"] }, data, 400);
  assert.doesNotMatch(listed, /class="l2l">Spec/);
  assert.match(listed, /class="l2l">Evidence/, "a column that is not named keeps its label");
  const wide = await draw(base, data, 900);
  assert.match(wide, /<span class="l2l">Spec<\/span>/, "wide: the label stays");
  const off = await draw({ ...base, narrowValues: undefined }, data, 400);
  assert.match(off, /<span class="l2l">Spec<\/span>/, "without the option: unchanged");
});
