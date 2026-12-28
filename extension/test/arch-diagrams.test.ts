// The architecture view's diagrams: Mermaid text built from generated ids and escaped labels, the collapse and caps,
// the wiring edges; the `mermaid` block that draws the text; the CSP the composition frame keeps.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { label, MAX_EDGES, MAX_NODES, oneGraph, packageGraph, wiringDiagram } from "../src/arch/diagrams.js";
import { deriveInventory, type Inventory, type PackageRow } from "../src/arch/inventory.js";
import { archComposition, MAX_WIRING } from "../src/arch/composition.js";
import { compositionCsp } from "../src/composition/page.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import { fixture } from "./arch-fixture.js";
import type { ArchRead } from "../src/arch/load.js";

const pk = (name: string): PackageRow => ({ name, id: "", revision: "", version: "1", dir: "", state: "admitted", refused: [], counts: { compositions: 1, blocks: 2, templates: 0, queries: 0 }, capabilities: [], requires: null, source: null, uses: [], usedBy: [] });
const inv = (names: string[], edges: Array<[string, string, "requires" | "references"]> = []): Inventory => ({ packages: names.map(pk), compositions: [], blocks: [], templates: [], queries: [], edges: edges.map(([from, to, kind]) => ({ from, to, kind, note: "" })), tiles: { packages: names.length, compositions: 0, blocks: 0, templates: 0 } });

test("labels: every character Mermaid reads as syntax or markup is replaced; the text stays one short line", () => {
  const hostile = 'a"b`c\\d<img onerror=x>&amp;[x](y){z}|e;\nclick n1 call alert()\t%% comment #quot;';
  const l = label(hostile);
  assert.ok(!/["`\\<>&[\]{}|;\n\t#]/.test(l), l);
  assert.ok(!l.includes("%%"));
  assert.equal(label("x".repeat(200)).length, 60);
});

test("package graph: generated ids, quoted labels with the count, requires solid and references dashed, the same data as the table", () => {
  const d = packageGraph(inv(["alpha", "beta", 'e"vil<'], [["alpha", "beta", "requires"], ["alpha", "beta", "references"], ["alpha", "beta", "references"], ["beta", 'e"vil<', "references"]]));
  assert.ok(d);
  assert.equal(d.source, `flowchart LR\n  n1["alpha · 3"]\n  n2["beta · 3"]\n  n3["e'vil‹ · 3"]\n  n1 --> n2\n  n1 -.-> n2\n  n2 -.-> n3\n`);
  assert.deepEqual([d.nodes, d.edges, d.collapsed, d.omitted], [3, 3, 0, 0]);
  assert.equal(d.alt, "Diagram: 3 packages, 3 references; the same data as the table above");
  assert.ok(!/click|href|<br|<a /i.test(d.source));
  // stable: the same listing is the same text
  assert.equal(packageGraph(inv(["alpha", "beta", 'e"vil<'], [["alpha", "beta", "requires"], ["alpha", "beta", "references"], ["beta", 'e"vil<', "references"]]))?.source, d.source);
});

test("package graph: a name never becomes an id or a statement", () => {
  const d = packageGraph(inv(["a\nclick n1 call x()", "b"], [["a\nclick n1 call x()", "b", "references"]]));
  assert.ok(d);
  assert.equal(d.source.split("\n").length, 5, "one line per node and edge, plus the header and the end");
  assert.ok(d.source.split("\n").every((l) => l === "" || l === "flowchart LR" || /^ {2}n\d+(\["[^"\n]*"\]| -(\.)?-> n\d+)$/.test(l)), d.source);
});

test(`collapse: ${MAX_NODES} nodes are all drawn; one more and the packages without an edge fold into one standalone node`, () => {
  const names = (n: number) => Array.from({ length: n }, (_, i) => `p${i}`);
  const at = packageGraph(inv(names(MAX_NODES), [["p0", "p1", "references"]]));
  assert.deepEqual([at?.nodes, at?.collapsed], [MAX_NODES, 0]);
  const over = packageGraph(inv(names(MAX_NODES + 1), [["p0", "p1", "references"], ["p1", "p2", "requires"]]));
  assert.deepEqual([over?.nodes, over?.collapsed, over?.omitted], [4, MAX_NODES + 1 - 3, 0]);
  assert.match(over?.source ?? "", /n4\["23 standalone packages"\]/);
  assert.equal(packageGraph(inv([])), undefined);
});

test("caps: a graph that stays too big after the collapse keeps the best-connected nodes and says what is left out", () => {
  const names = Array.from({ length: 40 }, (_, i) => `p${i}`);
  const edges = names.slice(1).map((n): [string, string, "references"] => ["p0", n, "references"]);
  const d = packageGraph(inv(names, edges));
  assert.ok(d);
  assert.ok(d.nodes <= MAX_NODES && d.edges <= MAX_EDGES);
  assert.ok(d.omitted > 0);
  assert.match(d.alt, /more not drawn/);
  assert.match(d.source, /n1\["p0 · 3"\]/, "the hub stays");
});

test("wiring: a use that emits into a var, the var, and the uses that read it; none wired, no diagram", () => {
  const f = fixture();
  const inventory = deriveInventory(f);
  const d = wiringDiagram(inventory.compositions.find((c) => c.key === "alpha/main") as never);
  assert.ok(d);
  assert.equal(d.source, `flowchart LR\n  n1["list · grid"]\n  n2(["picked"])\n  n1 -->|"pick"| n2\n  n2 -.-> n1\n`);
  assert.equal(wiringDiagram(inventory.compositions.find((c) => c.key === "beta/inner") as never), undefined);
});

test("one graph: packages declare templates, templates are written into scopes with the count; sources are nodes", () => {
  const inventory = deriveInventory(fixture());
  const d = oneGraph({ inventory, written: [{ template: "note", scope: `sha256:${"a".repeat(64)}`, n: 4 }], sources: ["peer"] });
  assert.ok(d);
  assert.match(d.source, /n\d\["alpha"\]/);
  assert.match(d.source, /-->\|"4"\| n\d/);
  assert.match(d.source, /\["peer"\]/);
  assert.match(d.alt, /the same data as the tables above/);
});

test("the view places the diagrams under their tables as the workbench's mermaid block; no link, no id from a name", () => {
  const f = fixture();
  const read = { config: { ok: false, message: "x" }, registries: { ok: false, message: "x" }, status: { ok: false, message: "x" }, federation: { ok: true, value: [{ name: "peer", kind: "git", records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1 }] }, version: "", names: {}, total: { ok: false, message: "x" }, scopes: { ok: false, message: "x" }, templates: { ok: false, message: "x" }, signers: { ok: false, message: "x" }, templateScopes: { ok: true, value: [{ template: "note", scope: `sha256:${"a".repeat(64)}`, n: 2 }] }, owners: { ok: false, message: "x" }, predicates: { ok: false, message: "x" } } as unknown as ArchRead;
  const b = archComposition({ ...f, read, identity: "x", at: new Date() });
  assert.deepEqual(Object.keys(b.diagrams).sort(), ["one-graph", "package-graph", "wiring-1"]);
  const tabs = (b.decl as { parts: Array<{ parts?: Array<{ id: string; blocks: Array<{ id: string; use: { block: string }; options: Record<string, string> }> }> }> }).parts[1]?.parts ?? [];
  const last = (id: string) => tabs.find((t) => t.id === id)?.blocks.at(-1);
  assert.equal(last("installed")?.use.block, "mermaid");
  assert.equal(last("installed")?.options["source"], b.diagrams["package-graph"]?.source);
  assert.equal(last("data")?.id, "one-graph");
  assert.equal(tabs.find((t) => t.id === "compositions")?.blocks.at(-1)?.id, "wiring-1");
  assert.ok(MAX_WIRING >= 1);
});

test("the mermaid block draws the host's text as an image, never HTML; a missing source or frame says so", async () => {
  const m = await import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers", "mermaid", "mermaid.js")).href);
  const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
  const mk = () => ({ innerHTML: "", dataset: {} as Record<string, string>, classList: { add() {} } });
  const el = mk();
  let sent = "";
  m.mount(el, { use: { options: { source: "flowchart LR\n n1", alt: 'A <b>"x"</b>', caption: "cap" } }, kit: { esc, mermaid: async (s: string) => ((sent = s), { svg: "<svg><text>a<b</text></svg>", width: 10, height: 5, labels: ["a"], foreignObjects: 0 }) } });
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(sent, "flowchart LR\n n1");
  assert.equal(el.dataset["drawn"], "true");
  assert.match(el.innerHTML, /^<img width="10" height="5" alt="A &lt;b&gt;&quot;x&quot;&lt;\/b&gt;" src="data:image\/svg\+xml;charset=utf-8,%3Csvg/);
  assert.ok(!el.innerHTML.includes("<svg"), "the SVG is a data URL, not markup");
  const none = mk();
  m.mount(none, { use: { options: {} }, kit: { esc, mermaid: async () => ({}) } });
  assert.match(none.innerHTML, /no Mermaid source/);
  const down = mk();
  m.mount(down, { use: { options: { source: "x" } }, kit: { esc, mermaid: async () => { throw new Error("no frame <x>"); } } });
  await new Promise((r) => setTimeout(r, 0));
  assert.match(down.innerHTML, /Could not draw the diagram: no frame &lt;x&gt;/);
  assert.equal(down.dataset["drawn"], "false");
});

test("the block is carried like the others (a tree-checked viewer, options typed as literals) and the composition CSP is unchanged", () => {
  const b = loadBuiltin(join(process.cwd(), "media", "workbench"));
  assert.ok(b.viewers["mermaid"] && /^sha256:[0-9a-f]{64}$/.test(b.viewers["mermaid"].tree));
  assert.deepEqual(b.blocks["mermaid"]?.decl["options"], { source: "literal", caption: "literal", alt: "literal" });
  assert.deepEqual(b.blocks["mermaid"]?.decl["requires"], []);
  assert.equal(
    compositionCsp("N", "https://w", "http://127.0.0.1:9"),
    "default-src 'none'; script-src 'nonce-N' https://w 'wasm-unsafe-eval'; style-src https://w; img-src https://w data: blob:; media-src https://w; frame-src blob: http://127.0.0.1:9; font-src 'none'; connect-src 'none'; form-action 'none'; base-uri 'none'",
  );
});
