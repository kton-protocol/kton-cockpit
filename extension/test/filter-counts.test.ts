// Blocks for views that filter and count: the filter block, nav counts, a figures stamp once per source, the evidence
// 'for' line. Without a browser (the blocks mounted on a stand-in element).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);

test("filter: filter: segments from choices, the default checked, a change emits `value`, the kept choice wins", async () => {
  const { choicesOf, chosen } = await media("viewers/filter/filter.js");
  const list = choicesOf(["mine|Mine", "all|All", "all|Again", "|none", "plain"]);
  assert.deepEqual(list, [{ value: "mine", label: "Mine" }, { value: "all", label: "All" }, { value: "plain", label: "plain" }]);
  assert.equal(chosen(list, undefined, undefined), "mine");
  assert.equal(chosen(list, undefined, "all"), "all");
  assert.equal(chosen(list, "plain", "all"), "plain", "the kept choice");
  assert.equal(chosen(list, "gone", "nope"), "mine", "not a choice: the first");
  const m = await media("viewers/filter/filter.js");
  const handlers: Array<() => void> = [];
  const radios: Any[] = [{ value: "mine", checked: true }, { value: "all", checked: false }].map((r) => ({ ...r, addEventListener: (_e: string, f: () => void) => handlers.push(() => f()) }));
  const el: Any = { innerHTML: "", querySelectorAll: () => radios };
  const states: Any[] = [];
  m.mount(el, { use: { options: { choices: ["mine|Mine", "all|All"], default: "mine", label: "Show" } }, kit: { esc }, state: undefined, setState: (s: Any) => states.push(s) });
  assert.match(el.innerHTML, /<legend>Show<\/legend>/);
  assert.match(el.innerHTML, /<input type="radio" name="flt-\d+" value="mine" data-testid="filter-mine" checked><span>Mine<\/span>/);
  assert.doesNotMatch(el.innerHTML, /value="all"[^>]*checked/);
  assert.deepEqual(states, [], "nothing is emitted before a choice");
  radios[0].checked = false;
  radios[1].checked = true;
  handlers[1]!();
  assert.deepEqual(states, [{ value: "all" }]);
  handlers[1]!();
  assert.equal(states.length, 1, "the same choice twice emits once");
  const kept: Any = { innerHTML: "", querySelectorAll: () => [] };
  m.mount(kept, { use: { options: { choices: ["mine|Mine", "all|All"] } }, kit: { esc }, state: { value: "all" }, setState: () => {} });
  assert.match(kept.innerHTML, /value="all"[^>]*checked/);
  assert.match(kept.innerHTML, /<legend>Show<\/legend>/, "the legend defaults to Show");
  const decl = JSON.parse(readFileSync(join(process.cwd(), "media", "workbench", "viewers", "filter", "viewer.json"), "utf8"));
  assert.deepEqual(decl.emits, { value: { from: "state.value", type: "literal" } });
  assert.deepEqual(decl.requires, [], "no query, no act");
});

function textMount(options: Any, state?: Any) {
  const submits: Array<(ev: Any) => void> = [];
  const input: Any = { value: "" };
  const form: Any = { addEventListener: (e: string, f: (ev: Any) => void) => e === "submit" && submits.push(f) };
  const el: Any = { innerHTML: "", querySelector: (sel: string) => (sel === "form" ? form : sel === "input[type=text]" ? input : null), querySelectorAll: () => [] };
  const states: Any[] = [];
  return { el, input, states, submit: () => { let prevented = false; for (const f of submits) f({ preventDefault: () => (prevented = true) }); return prevented; }, mount: async () => (await media("viewers/filter/filter.js")).mount(el, { use: { options }, kit: { esc }, state, setState: (s: Any) => states.push(s) }) };
}

test("filter: text mode renders a labelled field and a button; the label, hint and button text have defaults", async () => {
  const t = textMount({ input: "text" });
  await t.mount();
  assert.match(t.el.innerHTML, /<form class="kton-filter kton-filter-text" data-filter data-filter-text>/);
  assert.match(t.el.innerHTML, /<label for="(flt-\d+)"><span>Value<\/span><input type="text" id="\1"/);
  assert.match(t.el.innerHTML, /<button type="submit" data-testid="filter-submit">Show<\/button>/);
  assert.doesNotMatch(t.el.innerHTML, /type="radio"/, "no segments");
  const own = textMount({ input: "text", label: "Item", placeholder: "an item id", submit: "Look up" });
  await own.mount();
  assert.match(own.el.innerHTML, /<span>Item<\/span>/);
  assert.match(own.el.innerHTML, /placeholder="an item id"/);
  assert.match(own.el.innerHTML, />Look up<\/button>/);
});

test("filter: text mode: Enter or the button submits the form and emits the trimmed text as `value`; empty or blank emits nothing", async () => {
  const t = textMount({ input: "text" });
  await t.mount();
  t.input.value = "  item-12  ";
  assert.equal(t.submit(), true, "the form is not sent anywhere");
  assert.deepEqual(t.states, [{ value: "item-12" }]);
  for (const blank of ["", "   ", "\t\n"]) {
    t.input.value = blank;
    t.submit();
  }
  assert.equal(t.states.length, 1, "an empty or blank field emits nothing, and draws no error");
  assert.doesNotMatch(t.el.innerHTML, /error|invalid|required/i);
  const { textOf } = await media("viewers/filter/filter.js");
  assert.deepEqual([textOf(" a b "), textOf(""), textOf(undefined), textOf(5)], ["a b", "", "", ""]);
});

test("filter: text mode: hostile text is escaped (a kept value, the label, the hint, the button), never HTML", async () => {
  const bad = `"><img src=x onerror=alert(1)>`;
  const t = textMount({ input: "text", label: bad, placeholder: bad, submit: bad }, { value: bad });
  await t.mount();
  assert.doesNotMatch(t.el.innerHTML, /<img/);
  assert.match(t.el.innerHTML, /&lt;img src=x onerror=alert\(1\)&gt;/);
  assert.match(t.el.innerHTML, /value="&quot;&gt;&lt;img/);
});

test("filter: text mode: the field shows the kept state after a redraw; a state that is no text shows an empty field; choices mode is unchanged", async () => {
  const t = textMount({ input: "text" }, { value: "item-7" });
  await t.mount();
  assert.match(t.el.innerHTML, /value="item-7"/);
  const none = textMount({ input: "text" }, { value: 5 });
  await none.mount();
  assert.match(none.el.innerHTML, /value=""/);
  const plain: Any = { innerHTML: "", querySelectorAll: () => [] };
  (await media("viewers/filter/filter.js")).mount(plain, { use: { options: { choices: ["a|A", "b|B"], input: "other" } }, kit: { esc }, setState: () => {} });
  assert.match(plain.innerHTML, /type="radio"/, "only input: text switches the mode");
  const decl = JSON.parse(readFileSync(join(process.cwd(), "media", "workbench", "viewers", "filter", "viewer.json"), "utf8"));
  assert.deepEqual([decl.accepts.input, decl.accepts.placeholder, decl.accepts.submit], ["literal", "literal", "literal"]);
  assert.deepEqual(decl.emits, { value: { from: "state.value", type: "literal" } }, "still emits value");
});

test("filter: nav counts: the cards' count, else the tables' rows summed, else none", async () => {
  const { navCount } = await media("design/nav.js");
  assert.equal(navCount("4", ["9"]), "4");
  assert.equal(navCount(undefined, ["3", "4"]), "3", "the main table only: the first one with a count, never the sum");
  assert.equal(navCount(undefined, ["", "5", "2"]), "5", "a table without a count is passed over");
  assert.equal(navCount(undefined, ["0"]), "0");
  assert.equal(navCount(undefined, []), undefined);
  assert.equal(navCount(undefined, ["x"]), undefined);
});

test("filter: figures stamp: column draws a chip a figure; section one per source; hide none; a missing source still says so", async () => {
  const m = await media("viewers/figures/figures.js");
  const data = [
    { value: { value: "5" }, label: { value: "open" }, stamp: { value: "run-a" } },
    { value: { value: "6" }, label: { value: "done" }, stamp: { value: "run-a" } },
    { value: { value: "7" }, label: { value: "late" }, stamp: { value: "run-b" } },
    { value: { value: "8" }, label: { value: "lost" } },
  ];
  const draw = async (options: Record<string, unknown>) => {
    const el: Any = { innerHTML: "", querySelectorAll: () => [] };
    m.mount(el, { use: { options }, kit: { esc }, request: async () => ({ results: { bindings: data } }), intent: async () => ({}), setState: () => {} });
    await new Promise((r) => setTimeout(r, 10));
    return el.innerHTML as string;
  };
  const chips = (h: string) => (h.match(/data-stamp="/g) ?? []).length;
  assert.equal(chips(await draw({})), 3);
  const sec = await draw({ stamp: "section" });
  assert.equal(chips(sec), 2, "run-a once, run-b once");
  assert.match(sec, /data-figure-sources>/);
  assert.equal((sec.match(/data-stamp-missing/g) ?? []).length, 1);
  const hid = await draw({ stamp: "hide" });
  assert.match(hid, /class="kton-figure-sources sr-only"/);
  assert.equal((hid.match(/data-stamp-missing/g) ?? []).length, 1);
  assert.doesNotMatch(hid.replace(/<p class="kton-figure-sources[\s\S]*?<\/p>/, ""), /data-stamp="/);
});

test("filter: the evidence 'for' line wraps anywhere", () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\[data-evidence-for\][^{]*\{[^}]*overflow-wrap: anywhere/);
});

test("filter: follow-ups: the pager position stays on one line, key and value stack when narrow, an empty Lanes view says why, a diagram waits in a skeleton", async () => {
  const css = readFileSync(join(process.cwd(), "media", "workbench", "design", "workbench.css"), "utf8");
  assert.match(css, /\.pager \.pos \{[^}]*white-space: nowrap/);
  assert.match(css, /@container view \(max-width: 559px\) \{\s+dl\.kv, dl\.kton-card:not\(\.kton-tiles\) \{ grid-template-columns: minmax\(0, 1fr\)/);
  assert.match(css, /\.tbl-wrap\.narrow dl\.det-dl \{ grid-template-columns: minmax\(0, 1fr\)/);
  const pkg = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8"));
  const w = pkg.contributes.viewsWelcome.find((x: Any) => x.view === "ktonWorkbench.lanes");
  assert.match(w.contents, /^No lanes/);
  assert.ok(pkg.contributes.views.ktonWorkbench.some((v: Any) => v.id === w.view), "the welcome names a view this shell has");
  const m = await media("viewers/mermaid/mermaid.js");
  const el: Any = { innerHTML: "", dataset: {}, classList: { add() {}, remove() {} } };
  m.mount(el, { use: { options: { source: "graph TD; a-->b" } }, kit: { esc, mermaid: () => new Promise(() => {}) } });
  assert.match(el.innerHTML, /class="wb-skel lines"[^>]*aria-busy="true"/);
  assert.doesNotMatch(el.innerHTML, /drawing…/);
});
