// Several filters (ANDed, per-column defaults), the answer line's counts that follow the filters, and tileFilter: tiles that are one column's filter.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
type R = Record<string, string>;
const bindings = (rows: R[]) => rows.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { value: v }])));

/** The block on a tiny DOM: the elements the block wires (selects, tiles) are found in the html it drew, their handlers kept by name. */
async function mounted(options: Record<string, unknown>, rows: R[]) {
  const m = await media("viewers/rows/rows.js");
  const vars = [...new Set(rows.flatMap((r) => Object.keys(r)))];
  const changes: Record<string, (e: unknown) => void> = {};
  const clicks: Record<string, () => void> = {};
  const el: Any = {
    innerHTML: "",
    querySelector: () => null,
    querySelectorAll: (q: string) => {
      if (q === "select[data-filter-col]") return [...el.innerHTML.matchAll(/<select data-filter-by data-filter-col="([^"]+)"/g)].map((x) => ({ dataset: { filterCol: x[1] }, addEventListener: (_t: string, f: (e: unknown) => void) => { changes[x[1] as string] = f; } }));
      if (q === "button[data-tile]") return [...el.innerHTML.matchAll(/<button type="button" class="tile[^"]*" data-tile="([^"]*)"/g)].map((x) => ({ dataset: { tile: x[1] }, addEventListener: (_t: string, f: () => void) => { clicks[x[1] as string] = f; } }));
      return [];
    },
  };
  m.mount(el, { use: { options: { columns: ["title"], ...options }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars }, results: { bindings: bindings(rows) } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  const nrows = () => (el.innerHTML.match(/data-row="/g) ?? []).length;
  const selected = (col: string) => new RegExp(`data-filter-col="${col}"><option value=""( selected)?>[^<]*</option>(?:<option value="[^"]*">[^<]*</option>)*<option value="([^"]*)" selected>[^<]*</option>`).exec(el.innerHTML)?.[2] ?? "All";
  const optionsOf = (col: string) => [...(new RegExp(`data-filter-col="${col}">(.*?)</select>`).exec(el.innerHTML)?.[1] ?? "").matchAll(/<option value="([^"]*)"[^>]*>([^<]*)<\/option>/g)].map((x) => ({ value: x[1] as string, text: x[2] as string }));
  const tiles = () => [...el.innerHTML.matchAll(/<button type="button" class="tile ([^"]*)" data-tile="([^"]*)" aria-pressed="([^"]*)"><span class="tn">([^<]*)<\/span><span class="tl">([^<]*)<\/span>/g)].map((x) => ({ cls: x[1] as string, value: x[2] as string, pressed: x[3] === "true", n: x[4] as string, label: x[5] as string }));
  return { el, nrows, selected, options: optionsOf, tiles, pick: (col: string, v: string) => changes[col]?.({ target: { value: v } }), click: (v: string) => clicks[v]?.() };
}

const DATA: R[] = [
  ...Array.from({ length: 5 }, (_, i) => ({ title: `o${i}`, owner: "river", decision: "open", decisionLabel: "Open", spec: `s${i % 2}` })),
  ...Array.from({ length: 3 }, (_, i) => ({ title: `d${i}`, owner: "river", decision: "differs", decisionLabel: "Code differs", spec: "s1" })),
  ...Array.from({ length: 2 }, (_, i) => ({ title: `a${i}`, owner: "stone", decision: "open", decisionLabel: "Open", spec: "s2" })),
  { title: "g0", owner: "stone", decision: "agreed", decisionLabel: "Agreed", spec: "s3" },
];

test("filters: several selects are ANDed, each with its own default ($me resolved as for filterDefault); the single forms still work", async () => {
  const t = await mounted({ filters: ["owner=$me", "decision=open"], filterMe: ["river", "river-claims"] }, DATA);
  assert.equal(t.nrows(), 5, "owner river AND decision open");
  assert.deepEqual([t.selected("owner"), t.selected("decision")], ["river", "open"]);
  t.pick("decision", "");
  assert.equal(t.nrows(), 8, "decision back to All: river's rows only");
  t.pick("owner", "");
  assert.equal(t.nrows(), 11, "both All");
  t.pick("owner", "stone");
  t.pick("decision", "open");
  assert.equal(t.nrows(), 2);
  const none = await mounted({ filters: ["owner=$me", "decision"], filterMe: ["nobody"] }, DATA);
  assert.equal(none.nrows(), 11);
  assert.match(none.el.innerHTML, /data-filter-note>No rows for nobody, so showing all</);
  const plain = await mounted({ filters: ["owner", "decision"] }, DATA);
  assert.equal(plain.nrows(), 11, "no defaults: All");
});

test("answerLine: {n}, {n:column=value}, {n:column} and {distinct:column} count the rows as the filters leave them, with thousands separators", async () => {
  const big: R[] = Array.from({ length: 1272 }, (_, i) => ({ title: `e${i}`, owner: "river", decision: i < 61 ? "open" : i < 82 ? "differs" : "agreed", needsWork: i < 82 ? "yes" : "", spec: `s${i % 247}` }));
  const t = await mounted({ answerLine: "{n:needsWork} need work ({n:decision=open} open · {n:decision=differs} code differs) · {n} elements · {distinct:spec} specs" }, big);
  assert.match(t.el.innerHTML, /<p class="answer-line" data-answer-line>82 need work \(61 open · 21 code differs\) · 1,272 elements · 247 specs<\/p>/);
  const f = await mounted({ filters: ["decision=open"], answerLine: "{n} {n:decision=open} {distinct:spec}" }, big);
  assert.match(f.el.innerHTML, /data-answer-line>61 61 61</, "the counts follow the filter");
});

test("tileFilter: a count per value over the rows the OTHER filters leave, labels, tiers, order, muted zero", async () => {
  const opts = { filters: ["owner"], tileFilter: ["column=decision", "label=decisionLabel", "tier1=open,differs", "order=open,differs,agreed,pending"] };
  const t = await mounted(opts, [...DATA, { title: "p0", owner: "stone", decision: "pending", decisionLabel: "Pending", spec: "s4" }]);
  assert.deepEqual(t.tiles().map((x) => [x.cls, x.value, x.n, x.label]), [
    ["big", "open", "7", "Open"], ["big", "differs", "3", "Code differs"], ["small", "agreed", "1", "Agreed"], ["small", "pending", "1", "Pending"],
  ]);
  t.pick("owner", "river");
  assert.deepEqual(t.tiles().map((x) => [x.value, x.n, x.cls.includes("zero")]), [["open", "5", false], ["differs", "3", false], ["agreed", "0", true], ["pending", "0", true]], "the other filter narrows the counts; a tile with 0 stays, muted");
  assert.match(t.el.innerHTML, /class="tiles-big"/);
  assert.match(t.el.innerHTML, /class="tiles-small"/);
  // no order: count descending
  const c = await mounted({ tileFilter: ["column=decision"] }, DATA);
  assert.deepEqual(c.tiles().map((x) => x.value), ["open", "differs", "agreed"]);
  assert.ok(c.tiles().every((x) => x.cls.startsWith("small")), "no tier1: all small");
});

test("tileFilter: a tile is its column's filter: a click presses it and filters, a second click goes back to All; the tile never shrinks by its own choice; the select agrees", async () => {
  const t = await mounted({ filters: ["owner"], tileFilter: ["column=decision", "label=decisionLabel", "tier1=open"] }, DATA);
  assert.equal(t.nrows(), 11);
  t.click("open");
  assert.equal(t.nrows(), 7);
  assert.deepEqual(t.tiles().map((x) => [x.value, x.pressed, x.n]), [["open", true, "7"], ["differs", false, "3"], ["agreed", false, "1"]], "pressed, and the other tiles keep their counts");
  assert.equal(t.selected("decision"), "open", "the select is the same state");
  t.pick("decision", "differs");
  assert.deepEqual(t.tiles().filter((x) => x.pressed).map((x) => x.value), ["differs"], "the select moves the tile");
  t.click("differs");
  assert.equal(t.nrows(), 11, "the second click: All");
  assert.ok(t.tiles().every((x) => !x.pressed));
});

test("tileSpecOf and answerText: the option syntax", async () => {
  const { tileSpecOf, answerText } = await media("viewers/rows/rows.js");
  assert.deepEqual(tileSpecOf(["column=decision", "label=decisionLabel", "tier1=a, b", "order=a,b,c"]), { column: "decision", label: "decisionLabel", tier1: ["a", "b"], order: ["a", "b", "c"] });
  assert.equal(tileSpecOf(["label=x"]), undefined);
  assert.equal(tileSpecOf("column=decision"), undefined, "a list, as the planner takes it");
  const value = (v: { value?: string } | undefined) => v?.value ?? "";
  const rows = [{ a: { value: "x" } }, { a: { value: "y" } }, { a: { value: "" } }];
  assert.equal(answerText("{n} {n:a} {n:a=x} {distinct:a} {oldest}", rows, "3 d", value), "3 2 1 2 3 d");
});

test("answerText: a count ending in |singular|plural reads with the word that fits it, for {n}, {n:column=value}, {n:column} and {distinct:column}", async () => {
  const { answerText } = await media("viewers/rows/rows.js");
  const value = (v: { value?: string } | undefined) => v?.value ?? "";
  const row = (d: string, w: string, s: string) => ({ d: { value: d }, w: { value: w }, s: { value: s } });
  const one = [row("open", "yes", "a")];
  const three = [row("open", "yes", "a"), row("open", "", "b"), row("done", "yes", "b")];
  const t = "{n|commit|commits} · {n:d=open|case|cases} · {n:w|item|items} · {distinct:s|spec|specs} · {n} {oldest}";
  assert.equal(answerText(t, one, "6 d", value), "1 commit · 1 case · 1 item · 1 spec · 1 6 d");
  assert.equal(answerText(t, three, "6 d", value), "3 commits · 2 cases · 2 items · 2 specs · 3 6 d");
  assert.equal(answerText(t, [], "-", value), "0 commits · 0 cases · 0 items · 0 specs · 0 -", "zero takes the plural");
  const many = Array.from({ length: 1272 }, () => row("open", "yes", "a"));
  assert.equal(answerText("{n|element|elements}", many, "-", value), "1,272 elements", "thousands separators still apply");
  assert.equal(answerText("{n} commits", one, "-", value), "1 commits", "without the words nothing changes (the view's wording)");
});

test("tiles: a label is escaped, and a muted row is not counted on its tile (kton-review on #534)", async () => {
  const rows: R[] = [
    { title: "x1", decision: "open", decisionLabel: "<b>Open</b>", note: "" },
    { title: "x2", decision: "open", decisionLabel: "<b>Open</b>", note: "replaced by 1a2b3c4d" },
  ];
  const b = await mounted({ tileFilter: ["column=decision", "label=decisionLabel"], muted: "note" }, rows);
  assert.ok(b.el.innerHTML.includes("&lt;b&gt;Open&lt;/b&gt;") && !b.el.innerHTML.includes("<b>Open</b>"), "the label is escaped");
  assert.equal(b.tiles()[0]?.n, "1", "the muted row is not counted");
});

test("select words: the tileFilter column's select says what its tiles say, with the tiles' counts; the raw value is the option's value; it starts on All", async () => {
  const t = await mounted({ filters: ["owner"], tileFilter: ["column=decision", "label=decisionLabel"] }, DATA);
  assert.deepEqual(t.options("decision"), [{ value: "", text: "All" }, { value: "open", text: "Open (7)" }, { value: "differs", text: "Code differs (3)" }, { value: "agreed", text: "Agreed (1)" }]);
  assert.equal(t.selected("decision"), "All");
  assert.deepEqual(t.tiles().map((x) => `${x.label} ${x.n}`).sort(), ["Agreed 1", "Code differs 3", "Open 7"], "the same numbers as the tiles");
  // the counts are of the rows the OTHER filters leave, as the tiles' are
  t.pick("owner", "river");
  assert.deepEqual(t.options("decision").map((x) => x.text), ["All", "Open (5)", "Code differs (3)", "Agreed (0)"]);
  assert.deepEqual(t.tiles().map((x) => `${x.label} ${x.n}`).sort(), ["Agreed 0", "Code differs 3", "Open 5"]);
  t.pick("decision", "differs");
  assert.equal(t.selected("decision"), "differs", "the choice is the raw value");
});

test("select words: another filter column with a <column>Label shows the label words and keeps the raw value, without counts", async () => {
  const t = await mounted({ filters: ["decision"] }, DATA);
  assert.deepEqual(t.options("decision"), [{ value: "", text: "All" }, { value: "agreed", text: "Agreed" }, { value: "differs", text: "Code differs" }, { value: "open", text: "Open" }]);
  const plain = await mounted({ filters: ["owner"] }, DATA);
  assert.deepEqual(plain.options("owner").map((x) => x.text), ["All", "river", "stone"], "no label column: the raw words");
});

test("mono: the listed columns draw in the mono font in the cells and in the details, wrapping anywhere; the others do not", async () => {
  const rows = [{ title: "t1", path: "a/very/long/path/with/no/spaces.md", owner: "river", more: "x/y" }];
  const t = await mounted({ columns: ["title", "path", "owner", "more"], cols: ["title", "path"], details: ["owner", "more"], mono: ["path", "more"] }, rows);
  const html = t.el.innerHTML as string;
  assert.match(html, /<td data-col="path"[^>]*><span class="mono wb-mono" data-mono><span[^>]*>a\/very/);
  assert.match(html, /data-detail="more"><span class="mono wb-mono" data-mono>/, "in the details too");
  assert.doesNotMatch(html, /data-col="title"[^>]*><span class="mono/);
  assert.doesNotMatch(html, /data-detail="owner"><span class="mono/);
  const plain = await mounted({ columns: ["title", "path"] }, rows);
  assert.doesNotMatch(plain.el.innerHTML as string, /data-mono/);
});

test("tile css: tier 2 is one line (15 px, 600, about 36 px high), three to a row and six in a band from 800 px of the tiles' own block; tier 1 keeps the large number", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.wb-tiles \{[^}]*container: tiles \/ inline-size/, "the tiles' own block is the container, not the window");
  assert.match(css, /\.wb-tiles \.tiles-small \{[^}]*grid-template-columns: repeat\(3, minmax\(0, 1fr\)\)/);
  assert.match(css, /@container tiles \(min-width: 800px\) \{ \.wb-tiles \.tiles-small \{ grid-template-columns: repeat\(6, minmax\(0, 1fr\)\)/);
  assert.match(css, /\.wb-tiles \.tile\.small \{[^}]*flex-direction: row;[^}]*min-height: 36px/);
  assert.match(css, /\.wb-tiles \.tile\.small \.tn \{ font-size: 15px; font-weight: 600; \}/);
  assert.match(css, /\.wb-tiles \.tile\.big \.tn \{ font-size: 22px; font-weight: 600; \}/);
  assert.match(css, /\.wb-mono \{ overflow-wrap: anywhere/);
});

test("filters: the select's words come from the label column, escaped; the option's value stays the raw value (kton-review on #537)", async () => {
  const rows: R[] = [
    { title: "x1", decision: "open", decisionLabel: "<b>Open</b>", note: "" },
    { title: "x2", decision: "agreed", decisionLabel: "Agreed & done", note: "" },
  ];
  const b = await mounted({ tileFilter: ["column=decision", "label=decisionLabel"] }, rows);
  const select = /<select data-filter-by data-filter-col="decision">[\s\S]*?<\/select>/.exec(b.el.innerHTML)?.[0] ?? "";
  assert.match(select, /<option value="open">&lt;b&gt;Open&lt;\/b&gt; \(1\)<\/option>/, "the label escaped, with the tile's count");
  assert.match(select, /<option value="agreed">Agreed &amp; done \(1\)<\/option>/);
  assert.ok(!select.includes("<b>"), "no markup from the data");
});

test("select order: the tileFilter column's options come in the tiles' order (order=, then count, then words), the other filters stay alphabetical", async () => {
  const rows: R[] = [
    ...Array.from({ length: 2 }, (_, i) => ({ title: `a${i}`, owner: "stone", decision: "agreed", decisionLabel: "Agreed" })),
    ...Array.from({ length: 5 }, (_, i) => ({ title: `o${i}`, owner: "river", decision: "open", decisionLabel: "Open" })),
    ...Array.from({ length: 3 }, (_, i) => ({ title: `d${i}`, owner: "alder", decision: "differs", decisionLabel: "Differs" })),
    { title: "z", owner: "river", decision: "zeta", decisionLabel: "Zeta" },
    { title: "y", owner: "river", decision: "beta", decisionLabel: "Beta" },
  ];
  const ordered = await mounted({ filters: ["owner"], tileFilter: ["column=decision", "label=decisionLabel", "order=differs,agreed"] }, rows);
  assert.deepEqual(ordered.options("decision").map((x) => x.value), ["", "differs", "agreed", "open", "beta", "zeta"], "order= first, then the larger count, then the words");
  assert.deepEqual(ordered.tiles().map((x) => x.value), ["differs", "agreed", "open", "beta", "zeta"], "the same as the tiles");
  assert.deepEqual(ordered.options("owner").map((x) => x.value), ["", "alder", "river", "stone"], "another filter: alphabetical, as it was");
  const byCount = await mounted({ tileFilter: ["column=decision", "label=decisionLabel"] }, rows);
  assert.deepEqual(byCount.options("decision").map((x) => x.value), ["", "open", "differs", "agreed", "beta", "zeta"], "no order=: by count");
});
