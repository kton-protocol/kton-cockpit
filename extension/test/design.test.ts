// The workbench's look: the logic behind it, without a browser. The blocks are
// ES modules in media/workbench; their pure helpers are named exports, and a block that only writes innerHTML is mounted
// on a stand-in element.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { compositionPage } from "../src/composition/page.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const kit = { esc };
/** Mount a block on a stand-in element; returns the element (its innerHTML is what the block drew). */
export async function mountOn(viewer: string, options: Record<string, unknown>, extra: Record<string, unknown> = {}): Promise<{ innerHTML: string }> {
  const m = await media(`viewers/${viewer}/${viewer}.js`);
  const el = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [] };
  m.mount(el, { use: { options, ...extra }, kit, request: () => new Promise(() => {}), intent: async () => ({}), setState: () => {} });
  return el;
}

test("design: the composition page loads the workbench stylesheet after compose.css (and the frame decorator by nonce, when given)", () => {
  const html = compositionPage("T", "N0nce", { cspSource: "https://w", frame: "https://w/frame.js", css: "https://w/compose.css", design: { css: "https://w/workbench.css", js: "https://w/frame-design.js" } });
  assert.ok(html.indexOf("compose.css") < html.indexOf("workbench.css"), "the workbench's look overrides the vendored one");
  assert.match(html, /<script type="module" nonce="N0nce" src="https:\/\/w\/frame-design\.js"><\/script>/);
  assert.doesNotMatch(html, /style=/, "no style attributes (the nonce CSP)");
  assert.doesNotMatch(compositionPage("T", "N", { cspSource: "https://w", frame: "https://w/f.js", css: "https://w/c.css", design: { css: "https://w/wb.css" } }), /<script[^>]*src="[^"]*frame-design/);
});

test("design: notice tones: the banner keeps its text (Trial: <run>) and shows the hash as a chip; sub, head, empty", async () => {
  const b = await mountOn("notice", { tone: "banner", text: "Trial: run-b", stamp: "test keys · does not settle 2c50ddd6" });
  assert.match(b.innerHTML, /wb-banner/);
  assert.equal(b.innerHTML.replace(/<[^>]+>/g, ""), "Trial: run-b · test keys · does not settle 2c50ddd6");
  assert.match(b.innerHTML, /<button type="button" class="chip mono" data-tip="sha256:2c50ddd6…[^"]*">2c50ddd6<\/button>/);
  const s = await mountOn("notice", { tone: "sub", text: "Your scope, by area", nav: "Where" });
  assert.match(s.innerHTML, /class="kton-notice wb-sub"[^>]*data-nav-label="Where"/);
  const h = await mountOn("notice", { tone: "head", eyebrow: "Decision", text: "Can it be the basis?", lede: "And who settles." });
  assert.match(h.innerHTML, /<h1 class="wb-title">Can it be the basis\?<\/h1><p class="wb-lede">And who settles\.<\/p>/);
  const e = await mountOn("notice", { tone: "empty", text: "Not compared yet", how: "Not data yet", chips: ["cost", "residual"] });
  assert.match(e.innerHTML, /class="kton-notice empty"[\s\S]*<b>Not compared yet<\/b><p>Not data yet<\/p><div class="wb-dash-chips"><span>cost<\/span><span>residual<\/span><\/div>/);
  const p = await mountOn("notice", { text: "<b>plain</b>" });
  assert.match(p.innerHTML, /&lt;b&gt;plain&lt;\/b&gt;/, "escaped");
});

test("design: figures: the guard states the relation only when the numbers hold it; scope tags; tiles", async () => {
  const f = await media("viewers/figures/figures.js");
  const figs = [{ value: "20", scope: "in scope (as agreed)" }, { value: "25", scope: "all judged" }, { value: "5", scope: "outside your scope" }];
  assert.equal(f.relationText(figs, "1+3=2"), "20 in scope (as agreed) + 5 outside your scope = 25 all judged.");
  assert.equal(f.relationText(figs, "1+2=3"), undefined, "20 + 25 is not 5: no relation is claimed");
  assert.equal(f.relationText(figs, "1+3=4"), undefined);
  assert.equal(f.relationText(figs, undefined), undefined);
  assert.equal(f.relationText([{ value: "1,200" }, { value: "1,300" }, { value: "100" }], "3+1=2"), "100 + 1,200 = 1,300.");
  assert.deepEqual([...f.pairs(["in scope (as agreed)|in scope", "plain"])], [["in scope (as agreed)", "in scope"], ["plain", "plain"]]);
  assert.equal(f.stampAttrs({ stamp: { value: "sha256:0a1b2c3d" }, stampLabel: { value: "mapping round 3 · 0a1b2c3d" } }, (b: Any) => b?.value ?? "", esc), 'data-stamp="sha256:0a1b2c3d" data-stamp-label="mapping round 3 · 0a1b2c3d"');
});

test("design: estimate: positions on the stated scale, labels that never overlap, ticks, verdicts", async () => {
  const e = await media("viewers/estimate/estimate.js");
  const dom = e.domainOf("0,8", 6.1, 5);
  assert.deepEqual(dom, [0, 8]);
  assert.deepEqual(e.domainOf(undefined, 6.1, 5), [0, 8], "auto: ceil(max(high, target) × 1.3)");
  assert.deepEqual(e.domainOf("8,0", 6.1, 5), [0, 8], "a reversed domain is not taken");
  assert.deepEqual(e.positions({ rate: 4.5, low: 3.2, high: 6.1, target: 5 }, { rate: 4.4, low: 3.2, high: 6.0 }, dom), { lo: 40, hi: 76.25, pt: 56.25, t: 62.5, rpt: 55, rlo: 40, rhi: 75 });
  assert.equal(e.pos(12, dom), 100, "clamped to the bar");
  assert.deepEqual(e.labelSides(4.5, 5), { point: "end", target: "start" }, "point left of itself, target right of its line");
  assert.deepEqual(e.labelSides(7.8, 5), { point: "start", target: "end" }, "above the target they swap");
  assert.deepEqual(e.ticks([0, 8]), [0, 2, 4, 6, 8]);
  assert.deepEqual(e.ticks([0, 20]), [0, 5, 10, 15, 20]);
  const v = e.verdicts({ rate: 4.5, high: 6.1, target: 5 });
  assert.deepEqual([v.point.ok, v.upper.ok, v.upper.text], [true, false, "upper bound 6.1 % does not"]);
});

test("design: rows: groups keep query order and sum, numbers by type, the range spec and mini-bar positions", async () => {
  const r = await media("viewers/rows/rows.js");
  const b = (o: Record<string, string>) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, { type: "literal", value: v }]));
  // 5 groups, the unsettled per group 4/3/74/12/98 = 191
  const rows = [
    b({ group: "alpha", area: "north", unsettled: "3" }), b({ group: "alpha", area: "south", unsettled: "1" }),
    b({ group: "beta", area: "east", unsettled: "3" }),
    b({ group: "gamma", area: "one", unsettled: "60" }), b({ group: "gamma", area: "two", unsettled: "8" }), b({ group: "gamma", area: "three", unsettled: "4" }), b({ group: "gamma", area: "four", unsettled: "2" }),
    b({ group: "delta", area: "west", unsettled: "12" }),
    b({ group: "none", area: "p1", unsettled: "40" }), b({ group: "none", area: "p2", unsettled: "30" }), b({ group: "none", area: "p3", unsettled: "20" }), b({ group: "none", area: "p4", unsettled: "3" }), b({ group: "none", area: "p5", unsettled: "2" }), b({ group: "none", area: "p6", unsettled: "1" }), b({ group: "none", area: "p7", unsettled: "1" }), b({ group: "none", area: "p8", unsettled: "1" }),
  ];
  const g = r.groupRows(rows, "group", "unsettled");
  assert.deepEqual(g.map((x: Any) => [x.group, x.rows.length, x.sum]), [["alpha", 2, 4], ["beta", 1, 3], ["gamma", 4, 74], ["delta", 1, 12], ["none", 8, 98]]);
  assert.equal(g.reduce((a: number, x: Any) => a + x.sum, 0), 191);
  assert.deepEqual(g[2].rows.map((x: Any) => x.area.value), ["one", "two", "three", "four"], "query order within a group");
  assert.ok(r.isNumeric("n", [{ n: { type: "literal", value: "235", datatype: "http://www.w3.org/2001/XMLSchema#integer" } }]));
  assert.ok(r.isNumeric("rate", [{ rate: { type: "literal", value: "1.7" } }]));
  assert.ok(!r.isNumeric("rate", [{ rate: { type: "literal", value: "1.7 % (0.7–4.3, n=235)" } }]), "formatted text is not a number");
  assert.ok(r.isNumeric("x", [{ x: { value: "a" } }], ["x"]), "named numeric");
  assert.deepEqual(r.rangeSpec("rate,low,high,n", "0,20,5"), { rate: "rate", low: "low", high: "high", n: "n", lo: 0, hi: 20, target: 5 });
  assert.equal(r.rangeSpec("rate", "0,20,5"), undefined);
  assert.equal(r.barPos(1.7, 0, 20), 8.5);
  assert.equal(r.barPos(37.7, 0, 20), 100, "clamped");
});

test("design: rows draws group headers, too few muted, a total, no stamp column with stamp: section", async () => {
  const m = await media("viewers/rows/rows.js");
  const answer = { head: { vars: ["group", "area", "unsettled", "rate", "low", "high", "n", "enough", "stamp"] }, results: { bindings: [
    { group: { value: "gamma" }, area: { value: "one" }, unsettled: { value: "70" }, rate: { value: "1.7" }, low: { value: "0.7" }, high: { value: "4.3" }, n: { value: "235" }, enough: { value: "true" }, stamp: { value: "sha256:0a1b2c3d" } },
    { group: { value: "gamma" }, area: { value: "three" }, unsettled: { value: "4" }, rate: { value: "0" }, low: { value: "0" }, high: { value: "41" }, n: { value: "7" }, enough: { value: "false" }, stamp: { value: "sha256:0a1b2c3d" } },
  ] } };
  const el: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["area", "unsettled", "rate", "low", "n", "stamp"], group: "group", groupSum: "unsettled", range: "rate,low,high,n", scale: "0,20,5", measurable: "enough", total: "unsettled", stamp: "section", labels: ["area|Area", "unsettled|Unsettled"] } }, kit, request: async () => answer, intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  const h = el.innerHTML as string;
  assert.match(h, /<tr class="grp" data-group="gamma"><th colspan="4" scope="colgroup">Gamma <span class="muted">2 areas · 74 unsettled<\/span><\/th><\/tr>/);
  assert.doesNotMatch(h, /data-head="stamp"/, "no stamp column");
  assert.match(h, /data-stamp="sha256:0a1b2c3d"/, "each row keeps its stamp");
  assert.match(h, /class="few">too few to measure/);
  assert.match(h, /<span class="rv">1\.7 %<\/span><span class="mb" aria-hidden="true" data-lo="3\.5" data-hi="21\.5" data-pt="8\.5" data-t="25">/);
  assert.match(h, /<th class="r" data-total>74<\/th>/);
  assert.match(h, /Rate <span class="muted">\(scale 0–20 %, dashed = target 5 %\)<\/span>/);
});

test("design: source chips: once per part, the round's label, the scope where no round stamps it", async () => {
  const s = await media("design/stamps.js");
  const round = { stamp: "sha256:0a1b2c3d", label: "mapping round 3 · 0a1b2c3d", full: `https://kton.dev/o/0a1b2c3d${"f".repeat(56)}`, scope: "qa.mapping" };
  const c = s.chipFor(round);
  assert.equal(c.text, "source: mapping round 3 · 0a1b2c3d");
  assert.match(c.tip, /mapping round 3 · 0a1b2c3d \(scope qa\.mapping\)\nsha256:0a1b2c3df{56}$/, "scope and full hash in the tooltip");
  const runs = { stamp: "qa.runs · p2-rest-1", scope: "qa.runs" };
  assert.equal(s.chipFor(runs).text, "source: qa.runs", "no round: the scope");
  assert.equal(s.fullHash("https://kton.dev/o/" + "a".repeat(64)), `sha256:${"a".repeat(64)}`);
  const r = s.sectionStamps([
    { id: "spec", stamps: [round, round] },
    { id: "runs", stamps: [runs, { ...runs, stamp: "qa.runs · p2-rest-2" }, runs, runs, runs] },
    { id: "none", stamps: [] },
    { id: "mixed", stamps: [round, { stamp: "sha256:00000000" }] },
  ]);
  assert.equal(r.section, round, "the section's source: one vote per block, the first block's on a tie (many runs do not outvote the evidence)");
  assert.equal(r.blocks.spec, null, "equal to the section: no block chip");
  assert.equal(r.blocks.runs?.scope, "qa.runs", "another source: the block's own chip (one for all its runs)");
  assert.equal(r.blocks.none, null);
  assert.equal(r.blocks.mixed, "mixed", "a block that mixes sources keeps its row stamps");
  assert.deepEqual(s.sectionStamps([]), { section: null, blocks: {} });
  const perRun = s.sectionStamps([{ id: "runs", stamps: [{ stamp: "r1 · run.json sha256:1" }, { stamp: "r2 · run.json sha256:2" }] }]);
  assert.equal(perRun.section, null, "rows with a stamp each: no part chip naming one of them");
  assert.equal(perRun.blocks.runs, "mixed");
});

test("design: the active section is the one whose top is at or just above the sticky bar's bottom edge", async () => {
  const { shownSection, stickyHeight } = await media("design/nav.js");
  const ids = ["a", "b", "c"];
  // sections' tops relative to the viewport for a scroll position, the sections starting at 0, 600 and 1200 on the page
  const parts = (scroll: number) => ids.map((id, i) => ({ id, top: i * 600 - scroll, bottom: i * 600 - scroll + 600 }));
  const wide = stickyHeight({ bar: 96, banner: 24, index: 0 }, false) + 8; // banner + nav
  const narrow = stickyHeight({ bar: 96, banner: 24, index: 0 }, true) + 8; // banner only
  assert.equal(wide, 104);
  assert.equal(narrow, 32);
  // a link click scrolls the section to the line (to the pixel, or a fraction over): that section is active, not the one before
  assert.equal(shownSection(parts(600 - wide), { line: wide, viewH: 900 }), "b");
  assert.equal(shownSection(parts(600 - wide - 0.4), { line: wide, viewH: 900 }), "b", "a fraction of a pixel under the line");
  assert.equal(shownSection(parts(600 - wide + 0.6), { line: wide, viewH: 900 }), "b", "within a pixel above the line");
  assert.equal(shownSection(parts(600 - wide - 3), { line: wide, viewH: 900 }), "a", "a few pixels short: still the section before");
  // below 440 px the nav is not sticky: the line is the banner's, and the same scroll position names the section there
  assert.equal(shownSection(parts(600 - narrow), { line: narrow, viewH: 900 }), "b");
  assert.equal(shownSection(parts(600 - wide), { line: narrow, viewH: 900 }), "a", "measured against the narrow line, the section is not reached yet");
  assert.equal(stickyHeight({ bar: 96, banner: 24, index: 20 }, true), 44, "the loading line sticks under the banner");
  assert.equal(stickyHeight(undefined, true), 0);
});

test("design: the section nav highlights the section on screen, not the last link clicked", async () => {
  const { shownSection } = await media("design/nav.js");
  // the decision view's nav, scrolled so that Rule cases' head has passed the sticky bar (line 80); Evidence is above it
  const at = (tops: number[]) => ["summary", "spot", "where", "evidence", "capture", "rules", "options", "sign"].map((id, i) => ({ id, top: tops[i] as number, bottom: tops.find((t, j) => j > i && t > (tops[i] as number)) ?? (tops[i] as number) + 400 }));
  const scrolled = at([-2400, -2400, -1800, -1200, -700, 40, 1300, 1700]);
  assert.equal(shownSection(scrolled, { line: 80, viewH: 900 }), "rules", "the section whose head passed the bar last");
  assert.equal(shownSection(scrolled, { line: 80, viewH: 900, clicked: "evidence" }), "rules", "a link clicked earlier does not keep the highlight");
  assert.equal(shownSection(at([100, 100, 700, 1300, 1900, 2400, 3600, 4000]), { line: 80, viewH: 900 }), "summary", "at the top: the first section");
  assert.equal(shownSection(at([-40, -40, 700, 1300, 1900, 2400, 3600, 4000]), { line: 80, viewH: 900 }), "summary", "side by side (equal tops): the first of them");
  // at the bottom of the page the last sections never reach the bar: the one clicked if it is on screen, else the last on screen
  const bottom = at([-4000, -4000, -3400, -2800, -2200, -600, 300, 700]);
  assert.equal(shownSection(bottom, { line: 80, viewH: 900, atBottom: true }), "sign");
  assert.equal(shownSection(bottom, { line: 80, viewH: 900, atBottom: true, clicked: "options" }), "options");
  assert.equal(shownSection(bottom, { line: 80, viewH: 900, atBottom: true, clicked: "evidence" }), "sign", "a clicked section off screen does not win");
  assert.equal(shownSection([], { line: 80 }), "");
  assert.equal(shownSection([{ id: "x", top: NaN, bottom: NaN }], { line: 80 }), "", "unmeasured sections are skipped");
});

test("design: cards: short test names and decoded locations, verdict pills, the segmented choice gates the one primary", async () => {
  const c = await media("viewers/cards/cards.js");
  assert.equal(c.shortTest("api-tests:com/example/app/integrationtests/resources/StepRunTest.kt#a step can be run with a clean inventory"), "StepRunTest.kt · a step can be run with a clean inventory");
  assert.equal(c.shortTest("rlib:test-reviews.R#deleteReviewer returns FALSE for invalid review ID|item-369,item-2045"), "test-reviews.R · deleteReviewer returns FALSE for invalid review ID");
  assert.equal(c.shortTest("ui-tests:Basic/Workbench/t340%20Views.rsc"), "t340 Views.rsc", "decoded, never %20");
  assert.equal(c.shortTest("plain text"), "plain text");
  assert.equal(c.locLabel("api-tests/src/test/kotlin/com/example/app/integrationtests/BasicTest.kt:749"), "api-tests · …/integrationtests/BasicTest.kt:749");
  assert.deepEqual(["asserted", "exercised", "no-relation", "unclear", "covered"].map(c.verdictClass), ["v-asserted", "v-exercised", "v-norel", "v-unclear", "v-asserted"]);
  const el: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null };
  const row = { element: { value: "item-41#e6" }, group: { value: "gamma" }, target: { value: "https://x/e6" }, statement: { value: "The export body" }, earlier: { value: "unclear" }, stamp: { value: "sha256:0a1b2c3d" } };
  c.mount(el, { use: { key: "spot#cards", options: { title: "element", group: "group", badge: "earlier|earlier: ", quote: "statement", fields: ["testName|Test"], compare: ["judge1|Judge 1 · rule judge"], target: "target", choices: ["verdict=rule-judge-right|Rule judge is right", "verdict=spec-unclear|Spec unclear"], choiceLegend: "Your verdict", layout: "pager", pick: "element|Show evidence" }, blockActs: [{ intent: "sign", label: "Sign verdict…", control: { name: "spotcheck" } }] }, kit, request: async () => ({ results: { bindings: [row] } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  const h = el.innerHTML as string;
  assert.match(h, /<dd class="empty-line" data-col="testName">No test recorded\.<\/dd>/, "a missing value is said, never \" · :\" (bug 6)");
  assert.match(h, /<div class="jh">Judge 1 · rule judge<\/div><p class="empty-line">No verdict recorded\.<\/p>/);
  assert.match(h, /<fieldset class="seg" data-choices="0"><legend>Your verdict<\/legend>/);
  assert.equal((h.match(/class="primary"/g) ?? []).length, 1, "one primary per card");
  assert.match(h, /<button type="button" class="primary" data-card="0" data-act="0" disabled data-needs-choice data-testid="card-0-spotcheck">Sign verdict…<\/button>/, "disabled until a choice");
  assert.match(h, /class="ghost" data-pick="0"[^>]*>Show evidence</);
  assert.match(h, /<span class="badge" data-badge>earlier: unclear<\/span>/);
  assert.doesNotMatch(h, /class="pager"/, "one card: no pager");
});

test("design: rule cases: effects per answer, the resolves line, a stacked bar to scale", async () => {
  const c = await media("viewers/cards/cards.js");
  const e = c.parseEffects("asserted|78|0|0|78;exercised|0|78|0|78;no-relation|0|22|56|78;bad|x|1|1|1");
  assert.deepEqual(e.map((x: Any) => [x.answer, x.covered, x.exercisedOnly, x.gap, x.resolved]), [["asserted", 78, 0, 0, 78], ["exercised", 0, 78, 0, 78], ["no-relation", 0, 22, 56, 78]]);
  assert.equal(c.resolvesLine(e, 78), "Resolves 78 of 78 elements, whatever the answer");
  assert.equal(c.resolvesLine(c.parseEffects("asserted|28|0|0|28;no-relation|0|2|26|29"), 29), "Resolves 28–29 of 29 elements, depending on the answer");
  assert.equal(c.resolvesLine(c.parseEffects("asserted|1|0|0|1"), 1), "Resolves 1 of 1 element, whatever the answer");
  const el: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null };
  c.mount(el, { use: { options: { title: "title", effects: "effects", touched: "touched" } }, kit, request: async () => ({ results: { bindings: [{ title: { value: "Rule case 10" }, effects: { value: "no-relation|0|2|26|28" }, touched: { value: "29" }, stamp: { value: "s" } }] } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  assert.match(el.innerHTML, /<td>no relation<div class="stack" aria-hidden="true"><i class="s-ex" data-w="6\.9"><\/i><i class="s-gap" data-w="89\.7"><\/i><\/div><\/td><td>0<\/td><td>2<\/td><td>26<\/td>/);
});

test("design: one primary per object: the first sign act; record acts and the rest secondary", async () => {
  for (const v of ["figures", "rows", "requests"]) {
    const m = await media(`viewers/${v}/${v}.js`);
    assert.deepEqual(m.actClasses([{ intent: "sign" }, { intent: "record" }]), ["primary", "secondary"], v);
    assert.deepEqual(m.actClasses([{ intent: "record" }, { intent: "sign" }, { intent: "sign" }]), ["secondary", "primary", "secondary"], v);
    assert.deepEqual(m.actClasses([{ intent: "record" }]), ["secondary"], v);
  }
  const el: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null };
  (await media("viewers/figures/figures.js")).mount(el, { use: { options: {}, blockActs: [{ intent: "sign", label: "Choose and sign…", control: { name: "decides" } }, { intent: "record", label: "Ask a question", control: { name: "question" } }] }, kit, request: async () => ({ results: { bindings: [{ value: { value: "0" }, label: { value: "questions asked" }, stamp: { value: "s" } }] } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  assert.match(el.innerHTML, /class="primary" data-act="0" data-testid="act-decides">Choose and sign…<\/button><button type="button" class="secondary" data-act="1" data-testid="act-question">Ask a question</);
});

test("design: every block: a skeleton while it loads (busy), an empty state that says what and how, an error callout", async () => {
  for (const v of ["figures", "estimate", "rows", "evidence", "requests", "cards"]) {
    const loading = await mountOn(v, { emptyText: "No data for run-b", emptyHow: "Counts come from run-b.mapping." });
    assert.match(loading.innerHTML, /class="wb-skel [a-z]+" data-area-loading aria-busy="true"/, `${v}: skeleton`);
    assert.doesNotMatch(loading.innerHTML, /<button/, `${v}: no act while it loads`);
    const el: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null };
    const m = await media(`viewers/${v}/${v}.js`);
    m.mount(el, { use: { options: { emptyText: "No data for run-b", emptyHow: "Counts come from run-b.mapping.", title: "x" } }, kit, request: async () => ({ head: { vars: [] }, results: { bindings: [] } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    assert.match(el.innerHTML, /<div class="empty" data-area-empty>[\s\S]*<b>No data for run-b<\/b><p>Counts come from run-b\.mapping\.<\/p>/, `${v}: empty says what and how`);
    const er: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null, insertAdjacentHTML: () => {} };
    m.mount(er, { use: { options: {} }, kit, request: async () => { throw new Error("the cockpit refused <x>"); }, intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    assert.match(er.innerHTML, /<div class="callout error" data-area-error role="alert"><p>the cockpit refused &lt;x&gt;<\/p><\/div>/, `${v}: error callout`);
  }
});

test("design: evidence: decoded names with line and location, the mismatch flag (bug 5), runs collapsed when passing without artifacts", async () => {
  const e = await media("viewers/evidence/evidence.js");
  const v = (b: Any) => (b && typeof b.value === "string" ? b.value : "");
  const b = (o: Record<string, string>) => Object.fromEntries(Object.entries(o).map(([k, x]) => [k, { value: x }]));
  const spec = b({ kind: "spec", repo: "specs", commit: "49966c23eceb754264ea6c36296a6ca2ff6214b8", path: "specifications/Rights%20Management/item-1000%20Publish%20rights.md", line: "31", label: "Open spec: item-1000 Publish rights.md at line 31" });
  assert.deepEqual(e.itemTitle(spec, v), { title: "item-1000 Publish rights.md", sub: "line 31", loc: "specs · specifications/Rights Management/ · at 49966c23eceb" }, "never %20");
  const test = b({ kind: "test", repo: "api-tests", commit: "d74be51196a3", path: "src/test/kotlin/BasicTest.kt", line: "749", label: "Open test at line 749: api-tests:com/x/ResourceAclTest.kt#an acl for a publish user" });
  assert.equal(e.mismatch(test, v), "Opens BasicTest.kt line 749, not the test in ResourceAclTest.kt.");
  assert.equal(e.mismatch(b({ ...Object.fromEntries(Object.entries(test).map(([k, x]: Any) => [k, x.value])), path: "src/x/ResourceAclTest.kt" }), v), "", "the same file: no flag");
  const runs = [b({ run: "r1", testName: "t", outcome: "failed", sha256: "sha256:" + "a".repeat(64), name: "x.png", label: "Open screenshot: run r1 (failed)", artifact: "screenshot" }), b({ run: "r2", testName: "t", outcome: "passed", note: "no", passingWhy: "a passing test leaves no screenshot" }), b({ run: "r3", testName: "t", outcome: "passed", passingWhy: "a passing test leaves no screenshot" })];
  const h = e.runsTable(esc, runs, v, () => "", true);
  assert.equal((h.match(/data-evidence="artifact"/g) ?? []).length, 1, "passing runs without artifacts are not listed one per line (bug 13)");
  assert.match(h, /<p class="kton-muted" data-passing="2">2 passing runs without an artifact: a passing test leaves no screenshot/);
  assert.match(h, /data-label="Open screenshot: run r1 \(failed\)"/);
  // the tiers: line 1 = Run, Result, Artifact + the acts cell with only "Open"; line 2 = Test, Bytes, the open's status
  assert.match(h, /<th scope="col" data-head="artifact">Artifact<\/th>/);
  assert.match(h, /<td data-acts class="acts" rowspan="2"><div class="acts-stack"><button[^>]*>Open<\/button><\/div><\/td>/, "only the button sits in the acts cell");
  assert.match(h, /<tr class="l2"[^>]*><td colspan="3"><div class="l2g"[^>]*>.*data-col="test".*<span class="l2s kton-muted" data-open-out="0"/, "the status is under the row, in line 2");
  const n = e.runsTable(esc, runs, v, () => "", true, true);
  assert.doesNotMatch(n, /data-head="artifact"/, "narrow: Artifact leaves line 1");
  assert.match(n, /<span class="l2i" data-col="artifact">/, "narrow: Artifact is the first item of line 2");
});

test("design: thumbnails: hash-checked data URLs in assertion order, at most per row and per answer; nothing else changes", async () => {
  const { withThumbs } = await import("../src/ui/artifacts.js");
  const sha = (c: string) => `sha256:${c.repeat(64)}`;
  const entry = (n: string, kind: string, c: string, mt = "image/jpeg") => [n, kind, sha(c), "run1", `out/${c}.jpg`, mt, "100", "a.spec.ts:12", "expect visible"].join("\t");
  const answer = { head: { vars: ["test", "evidence"] }, results: { bindings: [
    { test: { type: "literal", value: "t1" }, evidence: { type: "literal", value: [entry("2", "assertion-screenshot", "b"), entry("1", "assertion-screenshot", "a"), entry("", "error-context", "c", "text/markdown")].join("\n") } },
    { test: { type: "literal", value: "t2" }, run: { type: "literal", value: "run1" }, name: { type: "literal", value: "x.png" }, sha256: { type: "literal", value: sha("d") }, mediaType: { type: "literal", value: "image/png" }, artifact: { type: "literal", value: "screenshot" } },
  ] } };
  const asked: string[] = [];
  const out = (await withThumbs(answer, async (t) => (asked.push(t.sha256), t.sha256.endsWith("b") ? undefined : `data:${t.mediaType};base64,QQ==`), { perRow: 4, total: 2 })) as Any;
  const es = out.results.bindings[0].evidence.value.split("\n").map((l: string) => l.split("\t"));
  assert.deepEqual(es.map((x: string[]) => [x[0], x[1], x[9]]), [["1", "assertion-screenshot", "data:image/jpeg;base64,QQ=="], ["2", "assertion-screenshot", ""], ["", "error-context", ""]], "assertion order; a refused hash gets none; text is never a thumbnail");
  assert.equal(out.results.bindings[1].thumb.value, "data:image/png;base64,QQ==");
  assert.deepEqual(asked, [sha("a"), sha("b"), sha("d")]);
  const capped = (await withThumbs(answer, async () => "data:image/png;base64,QQ==", { perRow: 1, total: 1 })) as Any;
  assert.equal(capped.results.bindings[1].thumb, undefined, "the answer's cap");
  const plain = { head: { vars: ["x"] }, results: { bindings: [{ x: { type: "literal", value: "1" } }] } };
  assert.equal(await withThumbs(plain, async () => "data:"), plain, "an answer without artifacts is returned as it is");
});

test("design: rows: short test ids, group notes once, the packed evidence in assertion order", async () => {
  const r = await media("viewers/rows/rows.js");
  assert.equal(r.shortId("ui-e2e:ui/item-24.spec.ts#T-002: the toolbar"), "item-24.spec.ts · T-002: the toolbar");
  assert.equal(r.shortId("lane:api-tests:ReviewsTest.kt#entries of another review"), "ReviewsTest.kt · entries of another review");
  assert.equal(r.shortId(`https://kton.dev/o/${"a".repeat(64)}`), "sha256:aaaaaaaa…");
  assert.equal(r.shortId("https://example.org/qa/spec/item-41/6da9"), "6da9");
  assert.deepEqual(r.groupNotes(["lane harness 1: login | lane harness 3: New (+)", "lane harness 1: login", ""]), ["lane harness 1: login", "lane harness 3: New (+)"]);
  const sha = (c: string) => `sha256:${c.repeat(64)}`;
  const ev = r.parseEvidence([["2", "assertion-screenshot", sha("b"), "r", "n2", "image/jpeg", "1", "a.ts:9", "two"], ["1", "assertion-screenshot", sha("a"), "r", "n1", "image/jpeg", "1", "a.ts:3", "one"], ["", "trace", sha("c"), "r", "t.zip", "application/zip", "1", "", ""], ["", "bad", "nohash"]].map((x) => x.join("\t")).join("\n"));
  assert.deepEqual(ev.map((x: Any) => [x.assertion, x.kind, x.site]), [["1", "assertion-screenshot", "a.ts:3"], ["2", "assertion-screenshot", "a.ts:9"], ["", "trace", ""]]);
});

test("design: the sign dialog's structure keeps every line's text, decodes the references, and Sign stays gated", async () => {
  const { signDialogPage, refLabel } = await import("../src/ui/pages.js");
  assert.deepEqual(refLabel("kton-src:/specs/specifications/Rights%20Management/item-1000%20Publish%20rights.md?49966c23eceb754264ea6c36296a6ca2ff6214b8#L31"), { title: "item-1000 Publish rights.md", sub: "line 31", loc: "specs · specifications/Rights Management/ · at 49966c23eceb" });
  assert.deepEqual(refLabel(`run-artifact:p2-e2e-1/out/a/test-failed-1.png@sha256:${"c".repeat(64)}`), { title: "test-failed-1.png", sub: "screenshot, hash checked", loc: `run p2-e2e-1 · out/a/ · sha256 ${"c".repeat(12)}` });
  const refs = ["kton-src:/app/A%20B.java?fa218aa8#L127", `run-artifact:r/x.png@sha256:${"d".repeat(64)}`];
  const plan: Any = { control: { package: "qa.review", name: "decides", template: "review-decides", kind: "decision", title: "Choose and sign" }, template: "review-decides", subject: `https://kton.dev/o/${"4".repeat(64)}`, fields: { choice: "a", lookedAt: refs.join(" ") }, meaning: "approved", scope: "qa.review", opened: refs, as: "qa-decider", keyRole: "person", needsDialog: true, footer: "A kton signature is not yet a QMS e-signature: every signature here is test-only.", rules: "Rules shown for information.", predicate: "https://example.org/qa/decide/decides", expect: { template: `sha256:${"e".repeat(64)}`, revision: `sha256:${"f".repeat(64)}` }, digest: "x" };
  const html = signDialogPage("Choose and sign: qa.review/decision", "detail", "qa (qa-decider)", "n0", { plan, signer: { verified: false, hint: "qa", why: "no identity verb yet" } as Any });
  const text = html.replace(/<script[\s\S]*<\/script>/, "").replace(/<[^>]+>/g, "").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/\s+/g, " ");
  for (const t of ["Template: review-decides", "choice = a", "Act: approved (the control's meaning, not a field of the claim)", "Into scope: qa.review", 'person key "qa-decider"', "Evidence you opened in this view (2)", "(in lookedAt)", `About: https://kton.dev/o/${"4".repeat(64)}`, "not yet a QMS e-signature"]) assert.ok(text.includes(t), `the dialog still says ${t}`);
  assert.match(html, /data-testid="sign-detail"/);
  assert.equal((html.match(/data-in-lookedat/g) ?? []).length, 2);
  assert.match(html, /<div class="t" title="kton-src:\/app\/A%20B\.java\?fa218aa8#L127" tabindex="0">A B\.java <span class="muted">· line 127<\/span>/, "decoded name, full reference in the tooltip");
  assert.match(html, /lookedAt<span class="hide"> = <\/span><\/span><span class="v">2 references: the evidence below/, "lookedAt is not printed twice");
  assert.match(html, /<button id="sign" type="button" data-testid="sign-button" disabled>Sign<\/button><button id="cancel"/);
  assert.match(html, /cancelBtn\.focus\(\)/, "Cancel has the initial focus");
  assert.doesNotMatch(html, /autofocus|style="/);
});

test("design: rows show a label beside an IRI (the IRI in the tooltip), and the label column is not a column of its own", async () => {
  const m = await media("viewers/rows/rows.js");
  const el: Any = { innerHTML: "", querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options: {} }, kit, request: async () => ({ head: { vars: ["owner", "ownerLabel"] }, results: { bindings: [{ owner: { value: "https://example.org/person/p1" }, ownerLabel: { value: "Ann Example" } }] } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  assert.match(el.innerHTML, /<td data-col="owner"><span data-tip="https:\/\/example\.org\/person\/p1">Ann Example<\/span><\/td>/);
  assert.doesNotMatch(el.innerHTML, /data-head="ownerLabel"/);
});

test("design: muted text is the theme's descriptionForeground, mixed toward the background only for the listed themes; high contrast mutes nothing; never opacity", async () => {
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  const rules = css.replace(/\/\*[\s\S]*?\*\//g, "");
  const defaults = rules.match(/--wb-muted:\s*var\(--vscode-descriptionForeground, #[0-9a-f]{6}\)/g) ?? [];
  assert.equal(defaults.length, 2, "light and dark default to descriptionForeground");
  assert.match(rules, /body\[data-vscode-theme-id='Light Modern'\], body\[data-vscode-theme-id='Default Light Modern'\] \{ --wb-muted: color-mix\(in srgb, var\(--vscode-foreground, #3b3b3b\) 72%, var\(--vscode-editor-background, #ffffff\)\); \}/, "the mix by theme id");
  assert.equal((rules.match(/--wb-muted:\s*color-mix/g) ?? []).length, 1, "the muted mix only there");
  assert.match(rules, /body\.vscode-high-contrast, body\.vscode-high-contrast-light \{ --wb-muted: var\(--vscode-foreground/);
  for (const line of rules.split("\n")) if (/muted/.test(line)) assert.doesNotMatch(line, /opacity/, `a muted rule fades with opacity: ${line.trim()}`);
  // the shell's own pages (Claim page, decision, thread, dialogs) carry the same token
  const { claimPage } = await import("../src/ui/claim.js");
  const { decisionPage, MIX_THEMES, MUTED_STYLE, signDialogPage } = await import("../src/ui/pages.js");
  for (const html of [claimPage({ id: `sha256:${"1".repeat(64)}`, meta: {}, fields: [], related: [], now: 0 }, "n"), decisionPage({ msg: "m", title: "t" }, "n"), signDialogPage("t", "d", "p", "n")]) {
    assert.ok(html.includes(MUTED_STYLE), "the token is defined");
    assert.doesNotMatch(html, /opacity[^;}]*muted|muted[^;}]*opacity/);
    assert.match(html, /\.muted\{color:var\(--wb-muted\)\}/);
  }
  assert.deepEqual(MIX_THEMES, ["Light Modern", "Default Light Modern"], "the current id and the older one, no other");
  assert.match(MUTED_STYLE, /^:root\{--wb-muted:var\(--vscode-descriptionForeground,#616161\)\} body\[data-vscode-theme-id='Light Modern'\],body\[data-vscode-theme-id='Default Light Modern'\]\{--wb-muted:color-mix\(in srgb,var\(--vscode-foreground,#3b3b3b\) 72%,var\(--vscode-editor-background,#ffffff\)\)\} body\.vscode-high-contrast,body\.vscode-high-contrast-light\{--wb-muted:var\(--vscode-foreground\)\}$/);
  assert.doesNotMatch(MUTED_STYLE, /opacity/);
});

test("design: every field of the shell has the theme's colours, with the panel's border where the theme gives a field none; radio buttons and check boxes keep their own", async () => {
  const { pageShell } = await import("../src/ui/pages.js");
  const { archivePage } = await import("../src/ui/archive.js");
  const archive = archivePage({ title: "Decisions", intro: "", columns: ["From", "Answer", "Age"], filter: { first: "Waiting", all: "All", start: "all" }, rows: [], now: 0, asOf: "now" }, "n");
  for (const h of [pageShell("T", "", "n"), archive]) {
    const rule = (selector: string): string => h.split("\n").find((l) => l.startsWith(`${selector}{`)) ?? "";
    const text = rule("input:not([type=radio],[type=checkbox]),textarea");
    for (const x of ["background:var(--vscode-input-background)", "color:var(--vscode-input-foreground)", "border:1px solid var(--vscode-input-border,var(--vscode-panel-border))", "::placeholder{color:var(--vscode-input-placeholderForeground);opacity:1}"]) assert.ok(text.includes(x), x);
    assert.equal(rule("button.secondary"), "button.secondary{background:var(--vscode-button-secondaryBackground);color:var(--vscode-button-secondaryForeground)}");
    // VS Code draws the focus of these in a near black: not to be seen on a dark page, and over the field's own border
    assert.equal(rule("a:focus,input:focus,textarea:focus,select:focus"), "a:focus,input:focus,textarea:focus,select:focus{outline-color:var(--vscode-focusBorder)}");
    // a field with colours of its own is no longer paled by the browser when it is switched off: it is dimmed as the buttons are
    const off = "button:disabled,textarea:disabled,input:not([type=radio],[type=checkbox]):disabled,select:disabled";
    assert.equal(rule(off), `${off}{opacity:.5;cursor:default}`);
    // the browser's own ring has another colour on every machine, orange on some, pale on a light page: ours has the theme's.
    // 2px of the page stand between button and ring, else the focus colour lies on a button of the same blue
    const ring = "button:focus-visible,summary:focus-visible";
    assert.equal(rule(ring), `${ring}{outline:2px solid var(--vscode-focusBorder);outline-offset:2px}`);
    // an id chip stands inside a line of text: its ring lies close around it, clear of the next word
    assert.equal(rule('[tabindex="0"]:focus-visible'), '[tabindex="0"]:focus-visible{outline:2px solid var(--vscode-focusBorder);outline-offset:0}');
    const list = rule("select");
    for (const x of ["background:var(--vscode-dropdown-background)", "color:var(--vscode-dropdown-foreground)", "border:1px solid var(--vscode-dropdown-border,var(--vscode-panel-border))"]) assert.ok(list.includes(x), x);
  }
  assert.ok(!/\.arch select\{[^}]*(?:color|background|border)/.test(archive), "one rule for every list");
});

test("design: an approval cell carries the 'file changed since' marker after the approval, in the warning class, with its tooltip; the count line counts only the rows drawn; a click opens the claim page", async () => {
  const m = await media("viewers/rows/rows.js");
  const A = (c: string) => `https://kton.dev/o/${c.repeat(64)}`;
  const row = (c: string, mark?: string) => ({ claim: { value: A(c) }, record: { value: "https://example.org/r" }, outcome: { value: "approved" }, signer: { value: "https://kton.dev/agent/aa" }, counts: { value: "yes: person key" }, ...(mark ? { outcomeMark: { value: mark }, outcomeMarkTip: { value: 'Changed since <b>k</b> approved it on 05.12.: spec/a.md · open the approval to compare' } } : {}) });
  const answer = { head: { vars: ["claim", "record", "outcome", "signer", "counts", "outcomeMark", "outcomeMarkTip"] }, results: { bindings: [row("1", "file changed since"), row("2", "file gone since"), row("3")] } };
  const draw = async (options: Record<string, unknown>, intents: unknown[] = [], handlers: Array<{ markOpen: string; fn: (e: unknown) => void }> = []) => {
    const el: Any = {
      innerHTML: "",
      querySelector: () => null,
      querySelectorAll: (sel: string) => (sel === "[data-mark-open]" ? [...(el.innerHTML as string).matchAll(/data-mark-open="([^"]+)"/g)].map((x) => ({ dataset: { markOpen: x[1] }, addEventListener: (type: string, fn: (e: unknown) => void) => { if (type === "click") handlers.push({ markOpen: x[1] as string, fn }); } })) : []),
    };
    m.mount(el, { use: { options: { columns: ["record", "outcome", "signer", "counts"], ...options }, key: "k#approvals" }, kit, request: async () => answer, intent: async (i: unknown) => (intents.push(i), {}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    return el.innerHTML as string;
  };
  const intents: unknown[] = [];
  const handlers: Array<{ markOpen: string; fn: (e: unknown) => void }> = [];
  const h = await draw({}, intents, handlers);
  assert.match(h, /approved<\/span> <span class="wb-mark wb-mark-inline" data-mark data-mark-open="https:\/\/kton\.dev\/o\/1{64}" tabindex="0" role="button" data-tip="Changed since &lt;b&gt;k&lt;\/b&gt; approved it on 05\.12\.: spec\/a\.md · open the approval to compare">· file changed since<\/span>/);
  assert.match(h, /· file gone since<\/span>/);
  assert.equal((h.match(/class="wb-mark wb-mark-inline" data-mark /g) ?? []).length, 2, "the third approval has no marker");
  assert.match(h, /<p class="wb-mark" data-mark-count>2 with file changed or gone since approval<\/p>/, "a gone file among them: the words say so");
  // a click opens the approval's claim page (opening only)
  handlers[0]?.fn({ stopPropagation() {} });
  assert.deepEqual(intents, [{ kind: "open", uri: A("1"), claimPage: true }]);
  // only the rows drawn are counted: with one row drawn at a time, a marked row left out is no part of the count
  const one = await draw({ chunk: 1 });
  assert.match(one, /<p class="wb-mark" data-mark-count>1 with file changed since approval<\/p>/, "none gone among the rows drawn: changed only");
  // no marker at all: no count line
  answer.results.bindings = [row("3")];
  assert.doesNotMatch(await draw({}), /data-mark/);
});

test("design: the count line splits element approvals ('changed since approval') from whole-file ones ('with file changed since approval'), over the rows drawn", async () => {
  const m = await media("viewers/rows/rows.js");
  const row = (c: string, mark?: string) => ({ claim: { value: `https://kton.dev/o/${c.repeat(64)}` }, outcome: { value: "approved" }, ...(mark ? { outcomeMark: { value: mark }, outcomeMarkTip: { value: "t" } } : {}) });
  const draw = async (bindings: unknown[], options: Record<string, unknown> = {}) => {
    const el: Any = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [] };
    m.mount(el, { use: { options: { columns: ["outcome"], ...options }, key: "k#a" }, kit, request: async () => ({ head: { vars: ["claim", "outcome", "outcomeMark", "outcomeMarkTip"] }, results: { bindings } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    return el.innerHTML as string;
  };
  assert.match(await draw([row("1", "changed since"), row("2", "changed since"), row("3", "file changed since"), row("4", "file gone since"), row("5")]), /<p class="wb-mark" data-mark-count>2 changed since approval · 2 with file changed or gone since approval<\/p>/);
  assert.match(await draw([row("1", "changed since")]), /data-mark-count>1 changed since approval<\/p>/);
  assert.match(await draw([row("3", "file changed since")]), /data-mark-count>1 with file changed since approval<\/p>/);
  assert.match(await draw([row("1", "changed since"), row("3", "file changed since")], { chunk: "1" }), /data-mark-count>1 changed since approval<\/p>/, "only the rows drawn are counted");
});

test("design: narrowKeep keeps the named columns on line 1 below 560 px and moves the others to line 2, in order", async () => {
  const m = await media("viewers/rows/rows.js");
  const cols = ["source", "kind", "where", "readAt", "claims"];
  const o = { cols, narrowKeep: ["source", "where", "readAt"], line2: ["problem"] };
  assert.deepEqual(m.tiers(cols, o, true).line1, ["source", "where", "readAt"]);
  assert.deepEqual(m.tiers(cols, o, true).line2.map((e: { col: string }) => e.col), ["kind", "claims", "problem"]);
  assert.deepEqual(m.tiers(cols, o, false).line1, cols, "wide: all on line 1");
  assert.deepEqual(m.tiers(cols, { cols }, true).line1, ["source", "kind"], "without narrowKeep: the first two, as before");
});

test("design: narrowLine2 orders line 2 below 560 px (moved columns and line2's own), the rest after as they were; wide is untouched", async () => {
  const m = await media("viewers/rows/rows.js");
  const cols = ["scope", "owner", "claims", "last"];
  const o = { cols, line2: ["shared|"], narrowLine2: ["claims", "shared", "last"] };
  assert.deepEqual(m.tiers(cols, o, true).line2.map((e: { col: string }) => e.col), ["claims", "shared", "last"], "the mark before the date, so the date is what gets cut");
  assert.deepEqual(m.tiers(cols, { cols, line2: ["shared|"] }, true).line2.map((e: { col: string }) => e.col), ["claims", "last", "shared"], "without it: moved columns first, as before");
  assert.deepEqual(m.tiers(cols, { ...o, narrowLine2: ["shared"] }, true).line2.map((e: { col: string }) => e.col), ["shared", "claims", "last"], "unnamed columns follow in their order");
  assert.deepEqual(m.tiers(cols, o, false).line2.map((e: { col: string }) => e.col), ["shared"], "wide: line 2 is line2's own");
});

test("design: every notice (the head's own-remote line included) wraps anywhere and may shrink, so a long remote never scrolls the head sideways", async () => {
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /^\.kton-notice, [^{]*\{ overflow-wrap: anywhere; min-width: 0; max-width: 100%; \}$/m);
});

test("design: a marker is drawn in both places, after the value in the cell and first on line 2; a container query shows one (a row never gets a third line)", async () => {
  const m = await media("viewers/rows/rows.js");
  const row = (c: string, mark?: string, note?: string) => ({ claim: { value: `https://kton.dev/o/${c.repeat(64)}` }, outcome: { value: "approved" }, signer: { value: "alice" }, ...(note ? { note: { value: note } } : {}), ...(mark ? { outcomeMark: { value: mark }, outcomeMarkTip: { value: "Changed since alice approved it" } } : {}) });
  const draw = async (bindings: unknown[], options: Record<string, unknown>) => {
    const el: Any = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [], clientWidth: 400 };
    m.mount(el, { use: { options, key: "k#a" }, kit, request: async () => ({ head: { vars: ["claim", "outcome", "signer", "note", "outcomeMark", "outcomeMarkTip"] }, results: { bindings } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    return el.innerHTML as string;
  };
  // no other line 2: the marker alone is line 2 (hidden while the cell has room)
  const alone = await draw([row("1", "file changed since")], { cols: ["outcome", "signer"] });
  assert.match(alone, /<td data-col="outcome"><span>approved<\/span> <span class="wb-mark wb-mark-inline" data-mark data-mark-open="https:\/\/kton\.dev\/o\/1{64}" tabindex="0" role="button" data-tip="Changed since alice approved it">· file changed since<\/span><\/td>/, "after the value in the cell");
  assert.match(alone, /<tr class="l2 l2-mark-only" data-l2="0"><td colspan="2"><div class="l2g" title="[^"]*"><span class="l2i wb-mark wb-mark-l2" data-mark data-mark-open="https:\/\/kton\.dev\/o\/1{64}" tabindex="0" role="button" data-tip="Changed since alice approved it">file changed since<\/span><\/div><\/td><\/tr>/, "and first on line 2");
  // with line 2 items: the marker leads them, in the same line
  const withNote = await draw([row("2", "changed since", "a note")], { cols: ["outcome", "signer"], line2: ["note|Note"] });
  assert.match(withNote, /<div class="l2g" title="[^"]*"><span class="l2i wb-mark wb-mark-l2"[^>]*>changed since<\/span><span class="l2i l2-short" data-col="note"><span class="l2l">Note<\/span> /, "line 2: the marker first, then the rest");
  assert.doesNotMatch(withNote, /l2-mark-only/, "a row with its own line 2 has no marker-only row");
  assert.equal((withNote.match(/class="l2 /g) ?? []).length + (withNote.match(/class="l2"/g) ?? []).length, 1, "one line 2 per row: never a third line");
  // a row without a marker has neither
  assert.doesNotMatch(await draw([row("3")], { cols: ["outcome", "signer"] }), /wb-mark/);
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.tbl-wrap \{ container-type: inline-size; container-name: wbrows; \}/);
  assert.match(css, /\.wb-mark-l2, tr\.l2\.l2-mark-only \{ display: none; \}/, "hidden while the cell has room");
  assert.match(css, /@container wbrows \(max-width: 560px\) \{\s*\.wb-mark-inline \{ display: none; \}\s*\.wb-mark-l2 \{ display: inline; \}\s*(?:\.l2i\.wb-mark-l2 \+ \.l2i::before \{ content: "· "; \}\s*)?tr\.l2\.l2-mark-only \{ display: table-row; \}\s*\}/, "narrow: line 2 shows it, the cell does not");
});

test("design: a marker leads line 2 wherever the value moved to line 2; line 2 is one line with its whole text in a tooltip; the separator belongs to the visible items", async () => {
  const m = await media("viewers/rows/rows.js");
  const row = { claim: { value: `https://kton.dev/o/${"1".repeat(64)}` }, outcome: { value: "approved" }, age: { value: "1 h" }, by: { value: "alice & bob" }, outcomeMark: { value: "file changed since" }, outcomeMarkTip: { value: "tip" } };
  const el: Any = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [], clientWidth: 352 };
  // the outcome moved to line 2 (a narrow layout's cols): the marker copy is still there, first on line 2
  m.mount(el, { use: { options: { cols: ["by"], line2: ["outcome|outcome", "age|Age"] }, key: "k#a" }, kit, request: async () => ({ head: { vars: ["claim", "outcome", "age", "by", "outcomeMark", "outcomeMarkTip"] }, results: { bindings: [row] } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  assert.match(el.innerHTML, /<div class="l2g" title="file changed since outcome approved Age 1 h"><span class="l2i wb-mark wb-mark-l2 wb-mark-l2-always"[^>]*>file changed since<\/span><span class="l2i" data-col="outcome">/, "the marker leads line 2 though the outcome is on line 2; the tooltip is the whole line");
  // the tooltip is real text (entities undone, then escaped for the attribute)
  const titled = (el.innerHTML.match(/<div class="l2g" title="([^"]*)"/) ?? [])[1] ?? "";
  assert.ok(!/<|&lt;span/.test(titled));
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  // (3) one line, ellipsis, the marker kept
  assert.match(css, /^\.l2g \{ display: flex; flex-wrap: nowrap; overflow: hidden; white-space: nowrap; \}$/m);
  assert.match(css, /^\.l2g > \.l2i \{ flex: 0 1 auto; overflow: hidden; text-overflow: ellipsis; overflow-wrap: normal; \}$/m);
  assert.match(css, /^\.l2g > \.wb-mark-l2 \{ flex: 0 0 auto; \}$/m, "the marker does not shrink");
  // (4) no separator after the hidden marker copy; one after the shown copy
  assert.match(css, /^\.l2i\.wb-mark-l2 \+ \.l2i::before \{ content: none; \}$/m);
  assert.match(css, /@container wbrows \(max-width: 560px\) \{[\s\S]*?\.wb-mark-l2 \{ display: inline; \}\s*\.l2i\.wb-mark-l2 \+ \.l2i::before \{ content: "· "; \}/, "the shown copy keeps the separator before the next item");
});

test("design: filterBy offers the column's values, shows every row for the first choice, and only that source's rows for another", async () => {
  const m = await media("viewers/rows/rows.js");
  const answer = { head: { vars: ["title", "source"] }, results: { bindings: [{ title: { value: "one" }, source: { value: "peer" } }, { title: { value: "two" }, source: { value: "other" } }, { title: { value: "three" }, source: { value: "peer" } }] } };
  let change: ((e: unknown) => void) | undefined;
  const el: Any = { innerHTML: "", querySelector: (s: string) => (s === "select[data-filter-by]" && el.innerHTML.includes("data-filter-by") ? { addEventListener: (_t: string, f: (e: unknown) => void) => { change = f; } } : null), querySelectorAll: () => [] };
  m.mount(el, { use: { options: { columns: ["title"], filterBy: "source", filterAll: "All sources" }, key: "k#incoming" }, kit, request: async () => answer, intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  assert.match(el.innerHTML, /<select data-filter-by><option value="" selected>All sources<\/option><option value="other">other<\/option><option value="peer">peer<\/option><\/select>/);
  assert.equal((el.innerHTML.match(/data-row="/g) ?? []).length, 3);
  change?.({ target: { value: "peer" } });
  assert.equal((el.innerHTML.match(/data-row="/g) ?? []).length, 2, "only the peer's rows");
  assert.doesNotMatch(el.innerHTML, />two</);
});

test("design: a <column>Warn line follows the value in the warning class, wraps, carries its tooltip; at 400 px it is never dropped", async () => {
  const m = await media("viewers/rows/rows.js");
  const answer = { head: { vars: ["source", "readAt", "readAtWarn", "readAtWarnTip"] }, results: { bindings: [{ source: { value: "bad" }, readAt: { value: "0123456" }, readAtWarn: { value: "pull failed 2 min ago: a very long first line of an error that must wrap rather than push the table wide" }, readAtWarnTip: { value: "the full error" } }, { source: { value: "good" }, readAt: { value: "0123456 · 12 min ago" } }] } };
  const el: Any = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [], clientWidth: 400 };
  m.mount(el, { use: { options: { cols: ["source", "readAt"], narrowKeep: ["source", "readAt"] }, key: "k#f" }, kit, request: async () => answer, intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 10));
  assert.match(el.innerHTML, /<span class="wb-mark" data-warn data-tip="the full error">· pull failed 2 min ago: a very long first line[^<]*<\/span>/);
  assert.equal((el.innerHTML.match(/data-warn/g) ?? []).length, 1, "only the failed row");
  const { readFileSync } = await import("node:fs");
  assert.match(readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8"), /\.wb-mark \{ color: var\(--wb-warn-fg\); overflow-wrap: anywhere; \}/, "the line wraps anywhere: nothing scrolls sideways");
});

test("design: the notice block has an error tone: a callout in the error class", async () => {
  const el = await mountOn("notice", { text: "branch mismatch", tone: "error" });
  assert.match(el.innerHTML, /<div class="kton-notice callout error" data-area-notice data-tone="error">/);
});

test("design: a callout's text (the head's error lines) may shrink and wraps anywhere", async () => {
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /^\.kton-notice\.callout > div, \.kton-notice\.callout p \{ min-width: 0; overflow-wrap: anywhere; \}$/m);
});

test("design: a marked column that sits on line 2 at every width keeps its marker first on line 2 at every width, and draws no copy after its value", async () => {
  const m = await media("viewers/rows/rows.js");
  const bind = (mark?: string) => ({ claim: { value: `https://kton.dev/o/${"1".repeat(64)}` }, by: { value: "alice" }, outcome: { value: "approved" }, age: { value: "1 h" }, ...(mark ? { outcomeMark: { value: mark }, outcomeMarkTip: { value: "tip" } } : {}) });
  const draw = async (width: number, row: unknown, options: Record<string, unknown>) => {
    const el: Any = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [], clientWidth: width };
    m.mount(el, { use: { options, key: "k#a" }, kit, request: async () => ({ head: { vars: ["claim", "by", "outcome", "age", "outcomeMark", "outcomeMarkTip"] }, results: { bindings: [row] } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    return el.innerHTML as string;
  };
  for (const width of [800, 400]) {
    const h = await draw(width, bind("file changed since"), { cols: ["by"], line2: ["outcome|outcome", "age|Age"] });
    assert.match(h, /<div class="l2g"[^>]*><span class="l2i wb-mark wb-mark-l2 wb-mark-l2-always" data-mark[^>]*>file changed since<\/span><span class="l2i" data-col="outcome">/, `${width}: the marker leads line 2 and is drawn for every width`);
    assert.equal((h.match(/class="l2 /g) ?? []).length + (h.match(/class="l2"/g) ?? []).length, 1, "one line 2: never a third line");
  }
  // a marked column on line 1 keeps the width-dependent copy only
  const one = await draw(800, bind("changed since"), { cols: ["by", "outcome"], line2: ["age|Age"] });
  assert.match(one, /class="l2i wb-mark wb-mark-l2" data-mark/);
  assert.doesNotMatch(one, /wb-mark-l2-always/);
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /^\.wb-mark-l2\.wb-mark-l2-always \{ display: inline; \}$/m, "shown at every width");
  assert.match(css, /^\.l2i\.wb-mark-l2-always \+ \.l2i::before \{ content: "· "; \}$/m, "its separator stays when the width-dependent copy's is off");
  assert.match(css, /^\.l2i \.wb-mark-inline \{ display: none; \}$/m, "the copy after a line-2 value is not drawn: the leading one stands for it");
});

test("design: every marked column's marker is visible at every width: one leading copy per marked column on line 2, in column order, and the count line counts the row once", async () => {
  const m = await media("viewers/rows/rows.js");
  const row = { claim: { value: `https://kton.dev/o/${"1".repeat(64)}` }, by: { value: "alice" }, outcome: { value: "approved" }, age: { value: "1 h" }, byMark: { value: "file gone since" }, byMarkTip: { value: "tip one" }, outcomeMark: { value: "changed since" }, outcomeMarkTip: { value: "tip two" } };
  const { readFileSync } = await import("node:fs");
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  for (const width of [800, 400]) {
    const el: Any = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [], clientWidth: width };
    m.mount(el, { use: { options: { cols: ["by"], line2: ["outcome|outcome", "age|Age"] }, key: "k#a" }, kit, request: async () => ({ head: { vars: ["claim", "by", "outcome", "age", "byMark", "byMarkTip", "outcomeMark", "outcomeMarkTip"] }, results: { bindings: [row] } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    const h = el.innerHTML as string;
    // line 1's column ("by", marker "file gone since") and line 2's ("outcome", "changed since"): two copies, in column order
    assert.match(h, /<div class="l2g"[^>]*><span class="l2i wb-mark wb-mark-l2" data-mark[^>]*data-tip="tip one">file gone since<\/span><span class="l2i wb-mark wb-mark-l2 wb-mark-l2-always" data-mark[^>]*data-tip="tip two">changed since<\/span><span class="l2i" data-col="outcome">/, `${width}: one copy per marked column, line 1's first`);
    assert.equal((h.match(/class="l2 /g) ?? []).length + (h.match(/class="l2"/g) ?? []).length, 1, "one line 2: never a third line");
    // the count line counts the row once, by its first marker
    assert.equal((h.match(/data-mark-count/g) ?? []).length, 1);
    assert.match(h, /data-mark-count>1 with file changed or gone since approval<\/p>/, "one row, once");
  }
  // visible at every width: the line-1 column's copy in narrow (the container query), the line-2 column's at every width; the separators follow
  assert.match(css, /@container wbrows \(max-width: 560px\) \{[\s\S]*?\.wb-mark-l2 \{ display: inline; \}/, "narrow: every copy shows");
  assert.match(css, /^\.wb-mark-l2\.wb-mark-l2-always \{ display: inline; \}$/m, "wide: the line-2 column's copy shows");
  assert.match(css, /^\.l2i\.wb-mark-l2-always \+ \.l2i::before \{ content: "· "; \}$/m, "and the next copy or item has its separator");
});

test("design: the section nav links no section that is inside tabs (it would be a second tab bar)", async () => {
  const { navSections } = await media("design/nav.js");
  /** a section as the frame draws it: inside a layout or not, with its own blocks or a layout of cells */
  const section = (id: string, o: { banner?: boolean; inTabs?: boolean; blocks?: boolean; layout?: "tabs" | "columns"; cells?: unknown[] } = {}) => ({
    id,
    classList: { contains: (c: string) => c === "wb-banner-part" && o.banner === true },
    closest: (sel: string) => (sel === ".kton-layout-tabs" && o.inTabs ? {} : null),
    querySelector: (sel: string) => {
      if (sel === ":scope > .kton-block") return o.blocks ? {} : null;
      return sel === ":scope > .kton-layout:not(.kton-layout-tabs)" && o.layout && o.layout !== "tabs" ? { querySelectorAll: () => o.cells ?? [] } : null;
    },
  });
  const ids = (top: unknown[]) => navSections(top).map((p: { id: string }) => p.id);
  const plain = ["a", "b", "c", "d"].map((id) => section(id, { blocks: true }));
  assert.deepEqual(ids([section("banner", { banner: true, blocks: true }), ...plain]), ["a", "b", "c", "d"], "a stacked view: every section but the banner's");
  assert.deepEqual(ids(["a", "b", "c", "d"].map((id) => section(id, { blocks: true, inTabs: true }))), [], "the view's own layout is tabs: no nav");
  assert.deepEqual(ids([section("pair", { layout: "columns", cells: [section("left"), section("right")] }), section("tabbed", { layout: "tabs" })]), ["left", "right", "tabbed"], "a group side by side stands for its sections, one of tabs for itself");
});
