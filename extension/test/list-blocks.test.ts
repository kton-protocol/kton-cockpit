// Blocks for dense list views: the acts column that fits its buttons, a label per row act, one-line cells with an
// ellipsis, a group header without a count, the loading line under the banner. Without a browser (the blocks mounted
// on a stand-in element).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);

async function rows(options: Record<string, unknown>, data: Array<Record<string, string>>, vars: string[], acts: Any[] = []): Promise<string> {
  const m = await media("viewers/rows/rows.js");
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  const bindings = data.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { value: v }])));
  m.mount(el, { use: { options, acts }, kit: { esc }, request: async () => ({ head: { vars }, results: { bindings } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  return el.innerHTML as string;
}

test("list: actsFit: one short button needs about 60 px; two stack; more sit two to a line", async () => {
  const { actsFit, actsWidth } = await media("viewers/rows/rows.js");
  const btn = (t: string) => `<button type="button" class="small ghost">${t}</button> `;
  const one = actsFit(btn("Open"));
  assert.ok(one.one >= 50 && one.one <= 64, `one short button: ${one.one}`);
  assert.equal(one.row, one.one);
  assert.equal(actsFit(btn("Open") + btn("Decide…")).row, actsFit(btn("Decide…")).one, "two stack: the widest decides");
  assert.ok(actsFit(btn("Open") + btn("Decide…") + btn("Skip")).row > actsFit(btn("Open") + btn("Decide…")).row, "three: two to a line");
  assert.deepEqual(actsFit(""), { one: 0, row: 0 });
  // the cap: 14rem and 40% of the block, never under the widest button
  assert.equal(actsWidth(500, 60, 352), 140);
  assert.equal(actsWidth(500, 60, 1600), 224);
  assert.equal(actsWidth(60, 60, 352), 60);
  assert.equal(actsWidth(200, 150, 200), 150, "the widest button wins over the 40%");
});

test("list: the acts column's width is data on its header; no acts: none", async () => {
  const h = await rows({ openAct: "u" }, [{ a: "x", u: "https://example.org/x" }], ["a", "u"]);
  const m = /<th class="acts-h" data-actw="(\d+)" data-actmin="(\d+)">/.exec(h);
  assert.ok(m && Number(m[1]) > 0 && Number(m[1]) === Number(m[2]), "one button: the row's width is the button's");
  const none = await rows({}, [{ a: "x" }], ["a"]);
  assert.doesNotMatch(none, /acts-h/);
});

test("list: openLabel: a column names each row's label (empty: Open); no such column: the text itself", async () => {
  const data = [{ a: "x", u: "https://example.org/x", t: "Decide…" }, { a: "y", u: "https://example.org/y", t: "" }, { a: "z", u: "" , t: "Decide…" }];
  const col = await rows({ openAct: "u", openLabel: "t" }, data, ["a", "u", "t"]);
  assert.match(col, /data-row-open="0" data-testid="row-0-open">Decide…<\/button>/);
  assert.match(col, /data-row-open="1" data-testid="row-1-open">Open<\/button>/);
  assert.doesNotMatch(col, /data-row-open="2"/, "no value in openAct: no act");
  const lit = await rows({ openAct: "u", openLabel: "Review <now>" }, data, ["a", "u"]);
  assert.match(lit, /data-row-open="0"[^>]*>Review &lt;now&gt;<\/button>/);
  const dflt = await rows({ openAct: "u" }, data, ["a", "u"]);
  assert.match(dflt, /data-row-open="0"[^>]*>Open<\/button>/);
});

test("list: ellipsis: the named column's cell is marked, its full text is the tooltip (the column's own tip wins)", async () => {
  const data = [{ a: "A very long title that must not wrap", b: "b1", aTip: "" }, { a: "Short", b: "b2", aTip: "Own tip" }];
  const h = await rows({ ellipsis: "a", cols: ["a", "b"] }, data, ["a", "b", "aTip"]);
  assert.match(h, /<td data-col="a" data-ell><span data-tip="A very long title that must not wrap">A very long title that must not wrap<\/span><\/td>/);
  assert.match(h, /<td data-col="a" data-ell><span data-tip="Own tip">Short<\/span><\/td>/);
  assert.doesNotMatch(h, /<td data-col="b" data-ell/);
  assert.doesNotMatch(await rows({ cols: ["a", "b"] }, data, ["a", "b", "aTip"]), /data-ell/, "no option: nothing marked");
  assert.match(await rows({ ellipsis: "b, a", cols: ["a", "b"] }, data, ["a", "b"]), /<td data-col="b" data-ell>/, "a list");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /td\[data-ell\] \{[^}]*max-width: 0;[^}]*overflow: hidden; text-overflow: ellipsis/);
});

test("list: ellipsis: a column shown on line 2 is marked too, with its full text as the tooltip", async () => {
  const data = [{ a: "A", b: "b1", c: "A long note that must not wrap onto a third line" }];
  const h = await rows({ ellipsis: "c", cols: ["a", "b"], line2: ["c|Note"] }, data, ["a", "b", "c"]);
  assert.match(h, /<span class="l2i" data-col="c" data-ell><span class="l2l">Note<\/span> <span data-tip="A long note that must not wrap onto a third line">/);
  assert.doesNotMatch(await rows({ cols: ["a", "b"], line2: ["c|Note"] }, data, ["a", "b", "c"]), /l2i"[^>]*data-ell/, "no option: not marked");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.l2i\[data-ell\] \{[^}]*overflow: hidden; text-overflow: ellipsis/);
});

test("frame css: the banner is one line with an ellipsis; below 440 px only the banner and loading line are sticky", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.wb-banner \{[^}]*white-space: nowrap; overflow: hidden; text-overflow: ellipsis/);
  assert.match(css, /@media \(max-width: 439\.98px\) \{[^}]*#wb-top\.wb-sticky \{ display: contents; \}[^}]*#wb-top > \.wb-banner \{ position: sticky/);
});

test("list: groupCount hide: the header names no count; groupSum stays", async () => {
  const data = [{ g: "mine", a: "x", n: "2" }, { g: "mine", a: "y", n: "3" }];
  const on = await rows({ group: "g" }, data, ["g", "a", "n"]);
  assert.match(on, /Mine <span class="muted">2 as<\/span>/);
  const off = await rows({ group: "g", groupCount: "hide" }, data, ["g", "a", "n"]);
  assert.match(off, /scope="colgroup">Mine<\/th>/);
  const sum = await rows({ group: "g", groupCount: "hide", groupSum: "n" }, data, ["g", "a", "n"]);
  assert.match(sum, /Mine <span class="muted">5 n<\/span>/);
});

test("list: the loading line sits in the sticky bar under the banner, never over it", () => {
  const dir = join(process.cwd(), "media", "workbench", "design");
  const js = readFileSync(join(dir, "frame-design.js"), "utf8");
  const css = readFileSync(join(dir, "workbench.css"), "utf8");
  assert.match(js, /bar\.insertBefore\(p, at\)/, "placed inside #wb-top");
  assert.match(js, /const at = banner \? banner\.nextSibling : bar\.firstChild;/, "after the banner");
  assert.match(js, /const idx = document\.getElementById\("wb-index"\);\n\s+if \(idx\) placeIndex\(idx\);/, "moved in when the bar is built");
  assert.match(css, /body > \.wb-index \{ position: sticky; top: 0; z-index: 30; \}/, "alone on the body only until the bar exists");
  assert.doesNotMatch(css, /^\.wb-index \{[^}]*position: sticky/m, "never a second sticky layer over the banner");
});

test("list: a clicked section lands right under the bar: one offset (html scroll-padding), never a section scroll-margin on top of it", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /html \{ scroll-padding-top: calc\(var\(--wb-top-h, 0px\) \+ 8px\); \}/);
  assert.doesNotMatch(css, /scroll-margin-top/, "a second offset would put the section a bar height lower, and the nav would mark the one before it");
});

test("list: narrow tiles are one row each, the label left and the figure right, the figure never broken", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  const narrow = css.slice(css.indexOf("@container view (max-width: 440px)"));
  assert.match(narrow, /\.tiles \.tile \.n \{[^}]*grid-column: 2;[^}]*white-space: nowrap;/);
  assert.match(narrow, /\.tiles \.tile \.scope, \.tiles \.tile \.l, \.tiles \.tile \.s \{ grid-column: 1; \}/);
});
