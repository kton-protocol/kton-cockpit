// Rows that fit: nothing scrolls sideways. The column tiers (cols, line2, details), the acts column's side, the
// disclosure, the narrow rule and the short hashes, without a browser (the block mounted on a stand-in element).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const VARS = ["a", "b", "c", "d", "e", "f", "g"];
const HEX = "0123456789abcdef0123456789abcdef01234567";

async function draw(options: Record<string, unknown>, width = 0, acts: Any[] = []): Promise<string> {
  const m = await media("viewers/rows/rows.js");
  const row = (n: number) => Object.fromEntries([...VARS.map((v) => [v, { value: `${v}${n}` }]), ["h", { value: HEX }], ["claim", { value: `https://example.org/r/${n}` }]]);
  const el: Any = { innerHTML: "", clientWidth: width, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options, acts }, kit: { esc }, request: async () => ({ head: { vars: [...VARS, "h", "claim"] }, results: { bindings: [row(1), row(2)] } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  return el.innerHTML as string;
}
const heads = (h: string) => [...h.matchAll(/<th scope="col"[^>]*data-head="([^"]+)"/g)].map((x) => x[1]);

test("rows fit: tiers: no option puts the first 4 columns on line 1 and the rest in the details", async () => {
  const { tiers } = await media("viewers/rows/rows.js");
  assert.deepEqual(tiers(VARS), { line1: ["a", "b", "c", "d"], line2: [], details: [{ col: "e" }, { col: "f" }, { col: "g" }] });
  assert.deepEqual(tiers(["a", "b"]), { line1: ["a", "b"], line2: [], details: [] });
});

test("rows fit: tiers: explicit cols, line2 and details; a column sits in one tier; unknown columns are dropped", async () => {
  const { tiers } = await media("viewers/rows/rows.js");
  const known = (c: string) => VARS.includes(c);
  assert.deepEqual(tiers(VARS, { cols: ["a", "b", "c", "d", "e"], line2: ["f|Label F"], details: ["g|Gee", "zz"] }, false, known), {
    line1: ["a", "b", "c", "d", "e"], line2: [{ col: "f", label: "Label F" }], details: [{ col: "g", label: "Gee" }],
  });
  // only details given: the rest is line 1 (never more than the shown columns)
  assert.deepEqual(tiers(VARS, { details: ["e", "f", "g"] }, false, known).line1, ["a", "b", "c", "d"]);
  // only line2 given
  assert.deepEqual(tiers(VARS, { line2: ["d", "e"] }, false, known), { line1: ["a", "b", "c", "f", "g"], line2: [{ col: "d" }, { col: "e" }], details: [] });
  // a column named in two tiers stays in the first (cols, line2, details)
  const t = tiers(VARS, { cols: ["a", "b"], line2: ["b", "c"], details: ["c", "d"] }, false, known);
  assert.deepEqual([t.line1, t.line2.map((e: Any) => e.col), t.details.map((e: Any) => e.col)], [["a", "b"], ["c"], ["d"]]);
});

test("rows fit: tiers: narrow moves the line 1 columns beyond the first 2 to the front of line 2", async () => {
  const { tiers } = await media("viewers/rows/rows.js");
  assert.deepEqual(tiers(VARS, {}, true), { line1: ["a", "b"], line2: [{ col: "c", moved: true }, { col: "d", moved: true }], details: [{ col: "e" }, { col: "f" }, { col: "g" }] });
  assert.deepEqual(tiers(VARS, { cols: ["a", "b", "c"], line2: ["f"] }, true, (c: string) => VARS.includes(c)), { line1: ["a", "b"], line2: [{ col: "c", moved: true }, { col: "f" }], details: [] });
  assert.deepEqual(tiers(["a", "b"], {}, true).line1, ["a", "b"], "two columns stay");
});

test("rows fit: the table has line 1's headers, a hidden details row behind a button, and no line 2 without line2 columns", async () => {
  const h = await draw({});
  assert.deepEqual(heads(h), ["a", "b", "c", "d"]);
  assert.match(h, /<button type="button" class="disc" data-disc="0" aria-expanded="false" aria-controls="det-\d+-0" aria-label="Details">/);
  assert.match(h, /<tr class="det" id="det-\d+-0" data-det="0" hidden><td colspan="4"><dl class="kv det-dl"><dt>e<\/dt><dd data-col="e" data-detail="e"><span>e1<\/span><\/dd><dt>f<\/dt>/);
  assert.doesNotMatch(h, /class="l2"/);
  assert.equal((h.match(/<tr data-row=/g) ?? []).length, 2);
});

test("rows fit: line2 is one muted line under the row with labels inline; the acts cell spans both lines", async () => {
  const acts = [{ intent: "record", control: { name: "note" } }];
  const h = await draw({ cols: ["a", "b", "c"], line2: ["d|Dee", "e"], details: ["f"], target: "claim" }, 0, acts);
  assert.match(h, /<tr class="l2" data-l2="0"><td colspan="3"><div class="l2g" title="[^"]*"><span class="l2i l2-short" data-col="d"><span class="l2l">Dee<\/span> <span>d1<\/span><\/span><span class="l2i l2-short" data-col="e"><span class="l2l">e<\/span> <span>e1<\/span><\/span><\/div><\/td><\/tr>/);
  assert.match(h, /<td data-acts class="acts" rowspan="2">/);
  assert.equal((h.match(/class="l2"/g) ?? []).length, 2, "one second line per row, never a third");
  assert.match(h, /<tr class="det"[^>]*><td colspan="4">/, "details span the line 1 columns and the acts");
});

test("rows fit: actsAt last (default) puts the acts column after the data, first before it", async () => {
  const acts = [{ intent: "record", control: { name: "note" } }];
  const last = await draw({ target: "claim" }, 0, acts);
  assert.ok(last.indexOf('data-head="d"') < last.indexOf('class="acts-h"'));
  assert.ok(last.indexOf('data-col="d"') < last.indexOf("data-acts"));
  const first = await draw({ target: "claim", actsAt: "first" }, 0, acts);
  assert.ok(first.indexOf('class="acts-h"') < first.indexOf('data-head="a"'));
  assert.match(first, /<tr data-row="0"[^>]*><td data-acts class="acts"><div class="acts-stack">/);
  assert.match(first, /data-actw="\d+"/);
});

test("rows fit: narrow (under 560 px): the line 1 columns beyond the first 2 are on line 2", async () => {
  const wide = await draw({ cols: ["a", "b", "c", "d"] }, 800);
  assert.deepEqual(heads(wide), ["a", "b", "c", "d"]);
  assert.doesNotMatch(wide, /class="l2"/);
  const narrow = await draw({ cols: ["a", "b", "c", "d"] }, 400);
  assert.deepEqual(heads(narrow), ["a", "b"]);
  assert.match(narrow, /class="tbl-wrap narrow"/);
  assert.match(narrow, /<tr class="l2" data-l2="0"><td colspan="2"><div class="l2g" title="[^"]*"><span class="l2i l2-short" data-col="c">/);
});

test("rows fit: a hash of 16 hex characters or more is shown as its first 8, the full value in the tooltip and copyable", async () => {
  const m = await media("viewers/rows/rows.js");
  assert.equal(m.shortHex(HEX), "01234567…");
  assert.equal(m.shortHex(`sha256:${HEX}`), "01234567…");
  assert.ok(m.isLongHex(HEX) && m.isLongHex(`sha256:${HEX}`) && !m.isLongHex("0123456789abcde") && !m.isLongHex("not a hash 0123456789abcdef"));
  const h = await draw({ cols: ["a", "h"] });
  assert.match(h, new RegExp(`<span class="hash" tabindex="0" role="button" title="${HEX}" data-copy="${HEX}">01234567…</span>`));
});

test("rows fit: the stylesheet lets nothing scroll sideways: no overflow-x on the table wrap or the nav, a fixed layout", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.doesNotMatch(css, /overflow-x:\s*auto/);
  assert.match(css, /\.tbl-wrap table \{ table-layout: fixed; \}/);
  assert.match(css, /\.tbl-wrap th, \.tbl-wrap td \{ overflow-wrap: anywhere; \}/);
  assert.match(css, /\.wb-nav \{[^}]*flex-wrap: wrap;/);
});

test("rows fit: the viewer declares the tier options", () => {
  const acc = JSON.parse(readFileSync(join(process.cwd(), "media", "workbench", "viewers", "rows", "viewer.json"), "utf8")).accepts as Record<string, unknown>;
  for (const k of ["cols", "line2", "details", "actsAt"]) assert.ok(k in acc, k);
});

test("rows fit: openAct gives each row with a value in that column an Open act, and the row itself is not a click target", async () => {
  const h = await draw({ cols: ["a", "b"], openAct: "claim" });
  assert.equal((h.match(/<button type="button" class="small ghost" data-row-open="\d+" data-testid="row-\d+-open">Open<\/button>/g) ?? []).length, 2);
  assert.match(h, /<td data-acts class="acts">/);
  assert.doesNotMatch(h, /kton-clickable|data-target=/);
  assert.doesNotMatch(await draw({ cols: ["a", "b"], openAct: "nosuch" }), /data-row-open/, "a row without a value has no Open");
  assert.doesNotMatch(await draw({ cols: ["a", "b"] }), /data-row-open/, "no option, no Open");
});

test("rows fit: tiles draw the card's fields as labelled tiles", async () => {
  const t = await draw({ card: "yes", tiles: "yes", columns: ["a", "b"], labels: ["a|Alpha"] });
  assert.match(t, /<dl class="kton-card kton-tiles"[^>]*><div><dt>Alpha<\/dt><dd data-col="a">/);
});

test("rows fit: chunk draws the first n rows and a ghost button names the next step", async () => {
  const m = await media("viewers/rows/rows.js");
  const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ a: { value: `a${i + 1}` } }));
  const html = async (n: number, chunk: number): Promise<string> => {
    const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
    m.mount(el, { use: { options: { chunk }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["a"] }, results: { bindings: rows(n) } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    return el.innerHTML as string;
  };
  const h = await html(120, 50);
  assert.equal((h.match(/<tr data-row=/g) ?? []).length, 50);
  assert.match(h, /<button type="button" class="ghost small" data-more>Show 50 more<\/button> <span class="kton-muted">50 of 120 shown<\/span>/);
  assert.match(await html(60, 50), /data-more>Show 10 more</, "the last step names what is left");
  assert.doesNotMatch(await html(50, 50), /data-more/, "no button when everything is shown");
});

test("rows fit: the viewer declares openAct and chunk", () => {
  const acc = JSON.parse(readFileSync(join(process.cwd(), "media", "workbench", "viewers", "rows", "viewer.json"), "utf8")).accepts as Record<string, unknown>;
  for (const k of ["openAct", "chunk"]) assert.ok(k in acc, k);
});

// a text host source: the use's answer is {text}
async function drawText(answer: Record<string, unknown>, options: Record<string, unknown> = {}): Promise<{ html: string; text: string | undefined }> {
  const m = await media("viewers/rows/rows.js");
  const pre: Any = { textContent: undefined };
  const el: Any = { innerHTML: "", clientWidth: 352, querySelectorAll: () => [], querySelector: (sel: string) => (/^pre\[data-host-text\]/.test(sel) ? pre : null) };
  m.mount(el, { use: { options, acts: [] }, kit: { esc }, request: async () => answer, intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  return { html: el.innerHTML as string, text: pre.textContent };
}

test("rows: a text host source is a <pre> whose text is set as textContent (never HTML)", async () => {
  const hostile = "line one\n<img src=x onerror=alert(1)>\n  indented";
  const r = await drawText({ text: hostile });
  assert.match(r.html, /<pre class="host-text" data-host-text><\/pre>/);
  assert.equal(r.text, hostile);
  assert.ok(!r.html.includes("onerror"), "the text is not in the markup");
});

test("rows: an empty text shows the block's empty state; a failed text source says why in the same pre", async () => {
  const e = await drawText({ text: "  \n" }, { emptyText: "Nothing yet." });
  assert.match(e.html, /data-area-empty/);
  assert.match(e.html, /Nothing yet\./);
  assert.equal(e.text, undefined);
  const f = await drawText({ text: "status could not be read: not mapped", failed: true });
  assert.match(f.html, /data-host-text data-failed/);
  assert.equal(f.text, "status could not be read: not mapped");
});

test("rows: the text style wraps at any width and uses the frame's mono font", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  const rule = /\.host-text \{([^}]*)\}/.exec(css)?.[1] ?? "";
  assert.match(rule, /white-space: pre-wrap/);
  assert.match(rule, /overflow-wrap: anywhere/);
  assert.match(rule, /font-family: var\(--wb-mono\)/);
});

// ---- openArtifact: rows that are run artifacts open through open@1 {artifact}

async function drawArtifacts(options: Record<string, unknown>, rows: Array<Record<string, string>>): Promise<{ html: string; click: (i: number) => Promise<unknown[]> }> {
  const m = await media("viewers/rows/rows.js");
  const handlers = new Map<string, () => void>();
  const intents: Any[] = [];
  const btn = (i: string) => ({ dataset: { rowArt: i }, disabled: false, title: "", addEventListener: (_: string, f: (e: Any) => void) => handlers.set(i, () => f({ stopPropagation: () => undefined })) });
  const el: Any = {
    innerHTML: "", clientWidth: 0,
    querySelectorAll: (sel: string) => (sel === "button[data-row-art]" ? [...(el.innerHTML as string).matchAll(/data-row-art="(\d+)"/g)].map((x) => btn(x[1] as string)) : []),
    querySelector: () => null,
  };
  const cols = Object.keys(rows[0] ?? {});
  m.mount(el, {
    use: { options, acts: [] }, kit: { esc },
    request: async () => ({ head: { vars: cols }, results: { bindings: rows.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { value: v }]))) } }),
    intent: async (i: Any) => (intents.push(i), { result: { message: "Opened" } }), setState: () => {},
  });
  await new Promise((r) => setTimeout(r, 10));
  return { html: el.innerHTML as string, click: async (i) => { handlers.get(String(i))?.(); await new Promise((r) => setTimeout(r, 5)); return intents; } };
}

const ART = (name: string, extra: Record<string, string> = {}) => ({ run: "r1", test: "adds a row", kind: "trace", name, sha256: "a".repeat(64), mediaType: "application/zip", unitClaim: "c".repeat(64), ...extra });

test("rows: openArtifact: a trace row says Look into, another file Open; both send open@1 with the artifact target from the columns", async () => {
  const d = await drawArtifacts({ openArtifact: [] }, [ART("attachments/trace-1.zip"), ART("shot.png", { kind: "screenshot", mediaType: "image/png" })]);
  assert.match(d.html, /data-row-art="0"[^>]*>Look into</);
  assert.match(d.html, /data-row-art="1"[^>]*>Open</);
  const sent = await d.click(0);
  assert.deepEqual(sent, [{ kind: "open", artifact: { run: "r1", name: "attachments/trace-1.zip", sha256: `sha256:${"a".repeat(64)}`, mediaType: "application/zip", test: "adds a row", unit: "c".repeat(64) } }]);
});

test("rows: openArtifact: the columns can be named; a row without a name or hash has no act; a removed trace is muted text with no act", async () => {
  const d = await drawArtifacts({ openArtifact: ["sha256=digest", "unit=u", "test=title"] }, [
    { run: "r1", name: "a/trace.zip", digest: "b".repeat(64), title: "t one", u: "d".repeat(64) },
    { run: "r1", name: "", digest: "b".repeat(64), title: "t two", u: "" },
    { run: "r1", name: "a/trace.zip.REMOVED", digest: "b".repeat(64), title: "t three", u: "" },
  ]);
  assert.equal((d.html.match(/data-row-art=/g) ?? []).length, 1);
  assert.match(d.html, /Trace removed: it held a secret that couldn&#39;t be cleaned|Trace removed: it held a secret that couldn't be cleaned/);
  const sent = (await d.click(0)) as Any[];
  assert.deepEqual(sent[0].artifact, { run: "r1", name: "a/trace.zip", sha256: `sha256:${"b".repeat(64)}`, test: "t one", unit: "d".repeat(64) });
  assert.equal((await drawArtifacts({}, [ART("trace.zip")])).html.includes("data-row-art"), false, "no option, no act");
});

// ---- S2 and S3: short columns keep their content width and the ellipsis column takes the rest; short line-2 items keep their width

test("rows fit: fitPx: short columns take their drawn width (a little over), the longest stays free; two long ones both stay free; all short leaves the longest free; the acts column is untouched", async () => {
  const { fitPx } = await media("viewers/rows/rows.js");
  assert.deepEqual(fitPx([100, 70, 400, 110]), [106, 76, null, 116], "Commit, Age, Title (long), Review: the long one takes what is left");
  assert.deepEqual(fitPx([100, 300, 60, 500]), [106, null, 66, null], "two long columns share the rest");
  assert.deepEqual(fitPx([60, 120, 90]), [66, null, 96], "all short: the longest stays free so the row still fills");
  assert.deepEqual(fitPx([null, 50, 600]), [null, 56, null]);
});

test("rows fit: the head cells get their widths after a draw, from the cells' text (a chip's hidden copy is no width)", async () => {
  const m = await media("viewers/rows/rows.js");
  const set: Record<string, string | null> = {};
  const th = (name: string, text: string, acts = false) => ({ textContent: text, dataset: acts ? { actw: "40" } : {}, classList: { contains: (c: string) => acts && c === "acts-h" }, style: { setProperty: (k: string, v: string) => { if (k === "width") set[name] = v; }, removeProperty: (k: string) => { if (k === "width") set[name] = null; } } });
  const cell = (text: string, hide = "") => ({ textContent: text + hide, querySelectorAll: () => (hide ? [{ textContent: hide }] : []) });
  const ths = [th("acts", "", true), th("commit", "Commit"), th("age", "Age"), th("title", "Title")];
  const trs = [{ children: [cell(""), cell("0123abcd", `sha256:${"0".repeat(64)}`), cell("6 d"), cell("a long commit title that takes what is left")] }, { children: [cell(""), cell("4567ef01"), cell("2 d"), cell("short")] }];
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  assert.deepEqual([set["acts"], set["commit"], set["age"], set["title"]], [undefined, "86px", "46px", null]);
});

test("rows fit: a short line-2 item keeps its width (l2-short, flex none in the css); a long one is left to shrink", async () => {
  const { isShort } = await media("viewers/rows/rows.js");
  assert.deepEqual([isShort("Age 6 d"), isShort("Review none"), isShort("Review reviewer-name · 1a2b3c4d extra")], [true, true, false]);
  assert.match(readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8"), /\.l2g > \.l2i\.l2-short \{ flex: 0 0 auto; \}/);
  const html = await draw({ columns: ["a"], line2: ["b", "c"] });
  assert.match(html, /<span class="l2i l2-short" data-col="b">/);
});

test("rows fit: narrowLine2 makes the last item of line 2 the one that is cut (l2-cut, named; data-cut-last on the line; the others do not shrink in the css (a share of a pixel ellipsizes), l2-cut does even when short); wide and without the option, as before", async () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.l2g\[data-cut-last\] > \.l2i \{ flex-shrink: 0; \}/);
  assert.match(css, /\.l2g\[data-cut-last\] > \.l2i\.l2-cut \{ flex-shrink: 1; \}/);
  // after the l2-short rule, which a short last item also has; never :last-child (the host's items may follow the row's own)
  assert.ok(css.indexOf(".l2g[data-cut-last] > .l2i {") > css.indexOf(".l2g > .l2i.l2-short"), "after the l2-short rule");
  assert.doesNotMatch(css, /data-cut-last\][^{]*:last-child/);
  const narrow = await draw({ cols: ["a", "b", "c", "d"], line2: ["e"], narrowLine2: ["c", "e", "d"] }, 400);
  assert.match(narrow, /<div class="l2g" data-cut-last title="[^"]*"><span class="l2i[^"]*" data-col="c">[\s\S]*data-col="e"[\s\S]*<span class="l2i[^"]* l2-cut" data-col="d">/, "ordered c, e, d; d is named as the one cut");
  assert.equal((narrow.match(/l2-cut/g) ?? []).length, 2, "one per row (two rows)");
  assert.doesNotMatch(await draw({ cols: ["a", "b", "c", "d"], line2: ["e"] }, 400), /data-cut-last|l2-cut/, "without the option: not marked");
  assert.doesNotMatch(await draw({ cols: ["a", "b", "c", "d"], line2: ["e"], narrowLine2: ["c", "e", "d"] }, 800), /data-cut-last|l2-cut/, "wide: not marked");
});

test("rows fit: narrowAlt 'column|alt' shows the alt column's value below 560 px when the row has one; wide, or without a value, the column's own", async () => {
  const m = await media("viewers/rows/rows.js");
  const draw2 = async (width: number, short: string) => {
    const el: Any = { innerHTML: "", clientWidth: width, querySelectorAll: () => [], querySelector: () => null };
    const b = { a: { value: "row" }, owner: { value: "Zoe, Ada" }, ownerShort: { value: short }, ownerTip: { value: "Zoe, Ada" } };
    m.mount(el, { use: { options: { cols: ["a", "owner"], narrowAlt: ["owner|ownerShort"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: Object.keys(b) }, results: { bindings: [b] } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    return ((el.innerHTML as string).match(/<td[^>]*data-col="owner"[^>]*>([\s\S]*?)<\/td>/) ?? [])[1] ?? "";
  };
  assert.match(await draw2(800, "Zoe +1"), /Zoe, Ada/, "wide: all names");
  const narrow = await draw2(400, "Zoe +1");
  assert.match(narrow, /Zoe \+1/, "narrow: the short form");
  assert.match(narrow, /data-tip="Zoe, Ada"/, "the tooltip lists all (ownerTip)");
  assert.match(await draw2(400, ""), /Zoe, Ada/, "narrow without a short value: the column's own");
  // kton-review PR 643: wide, the cell shows the column's own value, never the short form (the tooltip carries all names either way)
  assert.doesNotMatch(await draw2(800, "Zoe +1"), /Zoe \+1/, "wide: not the short form");
});

test("rows: a row with a value in the notCounted column is drawn but not counted in its group's header; a group of only such rows names no count", async () => {
  const m = await media("viewers/rows/rows.js");
  const rowOf = (lane: string, title: string, status = "") => ({ lane: { value: lane }, title: { value: title }, status: { value: status } });
  const run = async (options: Record<string, unknown>) => {
    const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
    m.mount(el, { use: { options, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["lane", "title", "status"] }, results: { bindings: [rowOf("a", "c1"), rowOf("a", "c2"), rowOf("a", "repo · unavailable", "unavailable"), rowOf("b", "x · unavailable", "unavailable")] } }), intent: async () => ({}), setState: () => undefined });
    await new Promise((r) => setTimeout(r, 10));
    return el.innerHTML as string;
  };
  const html = await run({ group: "lane", columns: ["title", "status"], notCounted: "status" });
  assert.match(html, /data-group="a"[^>]*><th[^>]*>A <span class="muted">2 titles<\/span>/, "two counted, the unavailable one is not");
  assert.match(html, /data-group="b"[^>]*><th[^>]*>B<\/th>/, "a group of only uncounted rows names no count");
  assert.match(html, /repo · unavailable/, "the row is still drawn");
  assert.match(await run({ group: "lane", columns: ["title", "status"] }), /A <span class="muted">3 titles/, "without the option every row counts, as before");
});

test("rows fit: a line-2 item is short by its text, not its escaped form: 'a & b' counts 5, not 9", async () => {
  const m = await media("viewers/rows/rows.js");
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  // "Review" + " " + 9 ampersands = 16 characters of text, but 9 x "&amp;" would be 45 escaped
  m.mount(el, { use: { options: { columns: ["a"], line2: ["b"], labels: ["b|Review"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["a", "b"] }, results: { bindings: [{ a: { value: "x" }, b: { value: "&&&&&&&&&" } }] } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  assert.match(el.innerHTML, /<span class="l2i l2-short" data-col="b">/);
});

test("rows fit: a pane too narrow for the short columns' widths plus a minimum for the free one gets no fixed widths (no sideways scroll); a wide one gets them", async () => {
  const m = await media("viewers/rows/rows.js");
  const run = async (width: number) => {
    const set: Record<string, string | null> = {};
    const th = (name: string, text: string) => ({ textContent: text, dataset: {}, classList: { contains: () => false }, style: { setProperty: (k: string, v: string) => { if (k === "width") set[name] = v; }, removeProperty: (k: string) => { if (k === "width") set[name] = null; } } });
    const cell = (text: string) => ({ textContent: text, querySelectorAll: () => [] });
    const ths = [th("commit", "Commit"), th("age", "Age"), th("review", "Review"), th("title", "Title")];
    const trs = [{ children: [cell("0123abcd"), cell("6 d"), cell("someone · 1a2b3c4d"), cell("a long commit title that takes what is left of the row")] }];
    const el: Any = { innerHTML: "", clientWidth: width, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
    m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
    await new Promise((r) => setTimeout(r, 10));
    return set;
  };
  const wide = await run(900);
  assert.deepEqual([wide["commit"], wide["age"]], ["86px", "46px"], "room: the short columns take their content");
  const narrow = await run(180);
  assert.deepEqual([narrow["commit"], narrow["age"], narrow["review"], narrow["title"]], [null, null, null, null], "180 px: nothing fixed, the columns share the table as before");
  const edge = await run(352);
  assert.equal(edge["age"], "46px", "352 px still fits (88+16 + 48+16 + a free column of 128): the 352 px case keeps the benefit");
});

test("rows fit: a resize that keeps the same layout fits the fixed widths again: dragged narrow they go, dragged wide they come back", async () => {
  const m = await media("viewers/rows/rows.js");
  const set: Record<string, string | null> = {};
  const th = (name: string, text: string) => ({ textContent: text, dataset: {}, classList: { contains: () => false }, style: { setProperty: (k: string, v: string) => { if (k === "width") set[name] = v; }, removeProperty: (k: string) => { if (k === "width") set[name] = null; } } });
  const cell = (text: string) => ({ textContent: text, querySelectorAll: () => [] });
  const ths = [th("commit", "Commit"), th("age", "Age"), th("review", "Review"), th("title", "Title")];
  const trs = [{ children: [cell("0123abcd"), cell("6 d"), cell("someone · 1a2b3c4d"), cell("a long commit title that takes what is left of the row")] }];
  const el: Any = { innerHTML: "", clientWidth: 500, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
  let cb: () => void = () => undefined;
  const was = (globalThis as Any).ResizeObserver;
  (globalThis as Any).ResizeObserver = class { constructor(f: () => void) { cb = f; } observe() {} disconnect() {} };
  try {
    m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
    await new Promise((r) => setTimeout(r, 10));
    assert.deepEqual([set["commit"], set["age"]], ["86px", "46px"], "500 px: fitted");
    el.clientWidth = 180;
    cb();
    assert.deepEqual([set["commit"], set["age"]], [null, null], "dragged to 180 px without crossing the narrow rule: the widths are dropped");
    el.clientWidth = 500;
    cb();
    assert.deepEqual([set["commit"], set["age"]], ["86px", "46px"], "and back");
  } finally {
    (globalThis as Any).ResizeObserver = was;
  }
});

// ---- S2 follow-up: the width a cell needs is measured as drawn (a details chevron, its gap, hash chips), not counted from its text

test("rows fit: a first column with a details chevron gets its measured width, not its text's: a value at the old boundary does not wrap", async () => {
  const m = await media("viewers/rows/rows.js");
  const set: Record<string, string | null> = {};
  const th = (name: string, w: number) => ({ textContent: name, dataset: {}, ownerDocument: layout(w), classList: { contains: () => false }, style: { setProperty: (k: string, v: string) => { if (k === "width") set[name] = v; }, removeProperty: (k: string) => { if (k === "width") set[name] = null; } } });
  // a cell whose content (the chevron button, its gap and the text) is `w` px wide as drawn; no computed padding in the stand-in: 16 is assumed
  const layout = (w: number) => ({ createRange: () => ({ selectNodeContents: () => undefined, getBoundingClientRect: () => ({ width: w }) }) });
  const cell = (text: string, w: number) => ({ textContent: text, ownerDocument: layout(w), querySelectorAll: () => [] });
  const ths = [th("Element", 40), th("Outcome", 50)];
  const trs = [{ children: [cell("spec-12#e15", 118), cell("approved · changed since 842a9a8 and a long reason that fills the rest of the row", 480)] }, { children: [cell("spec-7#e1", 100), cell("approved", 60)] }];
  const el: Any = { innerHTML: "", clientWidth: 1100, classList: { add: () => undefined, remove: () => undefined }, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  // 118 + 16 padding + 8 gap = 142 px needed: the column is at least that (counting its 11 characters would have given 110)
  assert.equal(set["Element"], "148px");
  assert.equal(set["Outcome"], null, "the long column takes the rest");
});

test("rows fit: a chip column takes its drawn width (the visible chip), and a column whose widest value does not fit short is left free, never narrower than its widest value", async () => {
  const m = await media("viewers/rows/rows.js");
  const set: Record<string, string | null> = {};
  const layout = (w: number) => ({ createRange: () => ({ selectNodeContents: () => undefined, getBoundingClientRect: () => ({ width: w }) }) });
  const th = (name: string) => ({ textContent: name, dataset: {}, ownerDocument: layout(30), classList: { contains: () => false }, style: { setProperty: (k: string, v: string) => { if (k === "width") set[name] = v; }, removeProperty: (k: string) => { if (k === "width") set[name] = null; } } });
  const cell = (w: number) => ({ textContent: "x".repeat(70), ownerDocument: layout(w), querySelectorAll: () => [{ textContent: "x".repeat(64) }] });
  const ths = [th("claim"), th("record"), th("title")];
  const trs = [{ children: [cell(66), cell(210), cell(300)] }, { children: [cell(60), cell(150), cell(90)] }];
  const el: Any = { innerHTML: "", clientWidth: 1200, classList: { add: () => undefined, remove: () => undefined }, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(set["claim"], "96px", "66 + 16 + 8 + 6: the chip as drawn, not its 64 hidden characters");
  assert.deepEqual([set["record"], set["title"]], [null, null], "wider than short: left free, so never cut below the widest value");
});

test("rows fit: a measured table too wide for a narrow pane falls back to no fixed widths; the measure class is in the css", async () => {
  const m = await media("viewers/rows/rows.js");
  const layout = (w: number) => ({ createRange: () => ({ selectNodeContents: () => undefined, getBoundingClientRect: () => ({ width: w }) }) });
  const run = async (width: number) => {
    const set: Record<string, string | null> = {};
    const th = (name: string) => ({ textContent: name, dataset: {}, ownerDocument: layout(30), classList: { contains: () => false }, style: { setProperty: (k: string, v: string) => { if (k === "width") set[name] = v; }, removeProperty: (k: string) => { if (k === "width") set[name] = null; } } });
    const cell = (w: number) => ({ textContent: "x", ownerDocument: layout(w), querySelectorAll: () => [] });
    const ths = [th("a"), th("b"), th("c")];
    const trs = [{ children: [cell(100), cell(100), cell(400)] }];
    const el: Any = { innerHTML: "", clientWidth: width, classList: { add: () => undefined, remove: () => undefined }, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
    m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
    await new Promise((r) => setTimeout(r, 10));
    return set;
  };
  assert.deepEqual([(await run(900))["a"], (await run(900))["b"]], ["130px", "130px"]);
  assert.deepEqual([(await run(180))["a"], (await run(180))["b"]], [null, null], "180 px: nothing fixed");
  assert.match(readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8"), /\.fit-measure td, \.fit-measure th \{ white-space: nowrap; \}/);
});

test("rows fit: the cells are measured while nothing wraps (fit-measure on the block), and the class is gone after, so the drawn rows wrap again", async () => {
  const m = await media("viewers/rows/rows.js");
  const on = new Set<string>();
  const seen: boolean[] = [];
  const layout = (w: number) => ({ createRange: () => ({ selectNodeContents: () => undefined, getBoundingClientRect: () => (seen.push(on.has("fit-measure")), { width: w }) }) });
  const th = (name: string) => ({ textContent: name, dataset: {}, ownerDocument: layout(30), classList: { contains: () => false }, style: { setProperty: () => undefined, removeProperty: () => undefined } });
  const cell = (w: number) => ({ textContent: "x", ownerDocument: layout(w), querySelectorAll: () => [] });
  const ths = [th("a"), th("b")];
  const trs = [{ children: [cell(100), cell(400)] }];
  const el: Any = { innerHTML: "", clientWidth: 900, classList: { add: (c: string) => on.add(c), remove: (c: string) => on.delete(c) }, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 10));
  assert.ok(seen.length >= 4 && seen.every(Boolean), "every cell measured under fit-measure");
  assert.equal(on.has("fit-measure"), false, "the class is removed after measuring");
});

test("rows fit: a fixed column gets box-sizing border-box with its width (the measure includes the padding), and loses both together", async () => {
  const m = await media("viewers/rows/rows.js");
  const run = async (width: number) => {
    const props: Record<string, Record<string, string>> = {};
    const th = (name: string) => ({ textContent: name, dataset: {}, ownerDocument: layout(30), classList: { contains: () => false }, style: { setProperty: (k: string, v: string) => ((props[name] ??= {})[k] = v), removeProperty: (k: string) => { delete (props[name] ??= {})[k]; } } });
    const layout = (w: number) => ({ createRange: () => ({ selectNodeContents: () => undefined, getBoundingClientRect: () => ({ width: w }) }) });
    const cell = (w: number) => ({ textContent: "x", ownerDocument: layout(w), querySelectorAll: () => [] });
    const ths = [th("a"), th("b")];
    const trs = [{ children: [cell(100), cell(400)] }];
    const el: Any = { innerHTML: "", clientWidth: width, classList: { add: () => undefined, remove: () => undefined }, querySelectorAll: (q: string) => (q === "thead th" ? ths : q === "tr[data-row]" ? trs : []), querySelector: () => null };
    m.mount(el, { use: { options: { columns: ["claim"] }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: ["claim"] }, results: { bindings: [{ claim: { value: "x" } }] } }), intent: async () => ({}), setState: () => undefined });
    await new Promise((r) => setTimeout(r, 10));
    return props;
  };
  const wide = await run(900);
  assert.deepEqual(wide["a"], { "box-sizing": "border-box", width: "130px" }, "a fixed column: its width counts its padding");
  assert.deepEqual(wide["b"] ?? {}, {}, "the free column has neither");
  const narrow = await run(150);
  assert.deepEqual(narrow["a"] ?? {}, {}, "a pane that cannot hold it: no width and no box-sizing");
});
