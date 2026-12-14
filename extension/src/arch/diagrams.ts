// The architecture view's diagrams as Mermaid text (spec §4, §5, G6): the package graph, one composition's wiring, and
// the one graph of packages, templates and scopes. Always the same data as the table above it, never instead of it.
//
// The text is built here, never taken from a package or a query answer, and only from generated ids and escaped labels:
//   - node ids are n1, n2, ... (a name never becomes an id);
//   - a label is quoted, and the characters Mermaid reads as syntax or markup are replaced (see `label`);
//   - there is no `click`, no link, no `<br>`, no markdown string: a diagram does not navigate.
// Beyond 25 nodes the nodes without an edge collapse into one "n standalone packages" node; beyond 25 nodes or 60 edges
// after that the best-connected ones are kept and the rest is said to be left out (`omitted`), never silently dropped.
import type { CompositionRow, Inventory, PartNode, UseNode } from "./inventory.js";

/** What a collapsed node counts, in the diagram's own words. */
const UNIT = { packages: "package" + "s", uses: "uses", items: "items" } as const;
export const MAX_NODES = 25;
export const MAX_EDGES = 60;

export interface Diagram {
  readonly source: string;
  readonly nodes: number;
  readonly edges: number;
  /** how many nodes without an edge were folded into the one "standalone" node */
  readonly collapsed: number;
  /** nodes and edges left out because the diagram would be too big to read; 0 when all are drawn */
  readonly omitted: number;
  readonly alt: string;
}

/** A label that cannot become syntax: quoted by the caller, with every character Mermaid reads replaced. */
export function label(s: string): string {
  return s
    .replace(/[\r\n\t]+/g, " ")
    .replace(/%%/g, "%")
    .replace(/"/g, "'")
    .replace(/`/g, "'")
    .replace(/\\/g, "/")
    .replace(/</g, "‹")
    .replace(/>/g, "›")
    .replace(/&/g, "+")
    .replace(/#/g, "no.")
    .replace(/[[\]{}]/g, (c) => ({ "[": "(", "]": ")", "{": "(", "}": ")" })[c] as string)
    .replace(/\|/g, "/")
    .replace(/;/g, ",")
    .trim()
    .slice(0, 60);
}

interface N {
  readonly key: string;
  readonly text: string;
  /** a variable of a wiring, drawn rounded */
  readonly round?: boolean;
}
interface E {
  readonly from: string;
  readonly to: string;
  readonly dashed?: boolean;
  readonly text?: string;
}

/** Mermaid text from nodes and edges, applying the collapse and the caps. `unit` names what a collapsed node counts. */
function draw(nodes: readonly N[], edges: readonly E[], unit: string, alt: (n: number, e: number, kind: string) => string, edgeNoun: string): Diagram | undefined {
  if (nodes.length === 0) return undefined;
  const known = new Set(nodes.map((n) => n.key));
  const es = edges.filter((e) => known.has(e.from) && known.has(e.to));
  let keep = [...nodes];
  let collapsed = 0;
  const linked = new Set(es.flatMap((e) => [e.from, e.to]));
  if (keep.length > MAX_NODES) {
    const alone = keep.filter((n) => !linked.has(n.key));
    collapsed = alone.length;
    keep = keep.filter((n) => linked.has(n.key));
  }
  let omitted = 0;
  let shown = es;
  if (keep.length + (collapsed ? 1 : 0) > MAX_NODES || shown.length > MAX_EDGES) {
    const degree = new Map<string, number>();
    for (const e of shown) for (const k of [e.from, e.to]) degree.set(k, (degree.get(k) ?? 0) + 1);
    const sorted = [...keep].sort((a, b) => (degree.get(b.key) ?? 0) - (degree.get(a.key) ?? 0) || a.text.localeCompare(b.text));
    const room = MAX_NODES - (collapsed ? 1 : 0);
    const top = new Set(sorted.slice(0, room).map((n) => n.key));
    omitted += keep.length - top.size;
    keep = keep.filter((n) => top.has(n.key));
    shown = shown.filter((e) => top.has(e.from) && top.has(e.to));
    if (shown.length > MAX_EDGES) {
      omitted += shown.length - MAX_EDGES;
      shown = shown.slice(0, MAX_EDGES);
    }
  }
  const id = new Map(keep.map((n, i) => [n.key, `n${i + 1}`]));
  const lines = ["flowchart LR"];
  for (const n of keep) lines.push(n.round ? `  ${id.get(n.key)}(["${label(n.text)}"])` : `  ${id.get(n.key)}["${label(n.text)}"]`);
  if (collapsed) lines.push(`  n${keep.length + 1}["${collapsed} standalone ${unit}"]`);
  for (const e of shown) lines.push(`  ${id.get(e.from)} ${e.dashed ? "-.->" : "-->"}${e.text ? `|"${label(e.text)}"|` : ""} ${id.get(e.to)}`);
  const total = keep.length + collapsed;
  return { source: `${lines.join("\n")}\n`, nodes: keep.length + (collapsed ? 1 : 0), edges: shown.length, collapsed, omitted, alt: `${alt(total, shown.length, edgeNoun)}${omitted ? `; ${omitted} more not drawn` : ""}` };
}

/** The package graph: admitted packages as nodes, `requires` solid, references dashed. */
export function packageGraph(inv: Inventory): Diagram | undefined {
  const admitted = inv.packages.filter((p) => p.state === "admitted");
  const nodes: N[] = admitted.map((p) => ({ key: p.name, text: `${p.name} · ${p.counts ? p.counts.compositions + p.counts.blocks + p.counts.templates + p.counts.queries : 0}` }));
  const names = new Set(nodes.map((n) => n.key));
  // a require on a package that is not installed here is drawn as its own node, by name only
  for (const e of inv.edges) if (!names.has(e.to) && admitted.some((p) => p.name === e.from)) (names.add(e.to), nodes.push({ key: e.to, text: e.to }));
  const seen = new Set<string>();
  const edges: E[] = [];
  for (const e of inv.edges) {
    const k = `${e.from}\0${e.to}\0${e.kind}`;
    if (seen.has(k)) continue;
    seen.add(k);
    edges.push({ from: e.from, to: e.to, dashed: e.kind === "references" });
  }
  return draw(nodes, edges, UNIT.packages, (n, e) => `Diagram: ${n} packages, ${e} references; the same data as the table above`, "references");
}

/** The wiring of one composition: uses that emit into a var, the var, and the uses that read it. Undefined when none is wired. */
export function wiringDiagram(c: CompositionRow): Diagram | undefined {
  const uses: Array<{ key: string; use: UseNode }> = [];
  const walk = (parts: readonly PartNode[], path: string[]): void => {
    for (const p of parts) {
      const here = [...path, p.id];
      for (const u of p.uses) uses.push({ key: `${here.join("/")}#${u.id}`, use: u });
      walk(p.parts, here);
    }
  };
  walk(c.tree, []);
  const vars = new Set<string>();
  for (const { use } of uses) {
    for (const v of Object.values(use.emits)) vars.add(v);
  }
  const wired = uses.filter(({ use }) => Object.values(use.emits).length > 0 || use.reads.some((r) => vars.has(r)));
  const nodes: N[] = [];
  const edges: E[] = [];
  const used = new Set<string>();
  for (const { key, use } of wired) {
    nodes.push({ key, text: `${use.id || "use"} · ${use.block.name}` });
    for (const [ev, v] of Object.entries(use.emits)) {
      used.add(v);
      edges.push({ from: key, to: `var:${v}`, text: ev });
    }
    for (const r of use.reads) if (vars.has(r)) (used.add(r), edges.push({ from: `var:${r}`, to: key, dashed: true }));
  }
  for (const v of used) nodes.push({ key: `var:${v}`, text: v, round: true });
  if (edges.length === 0) return undefined;
  return draw(nodes, edges, UNIT.uses, (n, e) => `Diagram: wiring of ${c.name}, ${n} nodes, ${e} links; the same data as the tree in its details`, "links");
}

export interface OneGraphInput {
  readonly inventory: Inventory;
  /** template name -> its observed scopes, with the claim count */
  readonly written: ReadonlyArray<{ readonly template: string; readonly scope: string; readonly n: number }>;
  readonly sources: readonly string[];
  /** a scope node's text (a branch's group reads "branch <b>"); default the seed's 8 hex */
  readonly scopeText?: (scope: string) => string;
}
/** One graph: packages, templates, scopes and federation sources; package -> template (declares), template -> scope (written, with the count). */
export function oneGraph(i: OneGraphInput): Diagram | undefined {
  const nodes: N[] = [];
  const edges: E[] = [];
  const have = new Set<string>();
  const add = (n: N): void => {
    if (!have.has(n.key)) (have.add(n.key), nodes.push(n));
  };
  for (const p of i.inventory.packages) if (p.state === "admitted") add({ key: `p:${p.name}`, text: p.name });
  for (const t of i.inventory.templates) {
    add({ key: `t:${t.name}`, text: t.name });
    if (t.package && have.has(`p:${t.package}`)) edges.push({ from: `p:${t.package}`, to: `t:${t.name}` });
  }
  const scopes = new Set(i.written.map((w) => w.scope));
  for (const s of scopes) add({ key: `s:${s}`, text: i.scopeText ? i.scopeText(s) : s.replace(/^sha256:/, "").slice(0, 8) });
  for (const w of i.written) {
    const t = i.inventory.templates.find((x) => x.name === w.template);
    if (t) edges.push({ from: `t:${t.name}`, to: `s:${w.scope}`, text: String(w.n) });
  }
  for (const s of i.sources) add({ key: `f:${s}`, text: s });
  return draw(nodes, edges, UNIT.items, (n, e) => `Diagram: ${n} nodes, ${e} links among packages, templates, scopes and sources; the same data as the tables above`, "links");
}
