// Change events (SPEC §12.5): what the cockpit says moved, which graphs a view reads, and which views ask again.
// Pure code, no I/O. Graph IRIs are opaque names the cockpit hands out: this module never builds a scope's graph
// name, it learns it from the events. The graphs it does name are the view's own (`urn:kton:view:<slot>` and its
// `:rest` and `:labels`), which the contract fixes.

/** A scope an `events/indexMoved` names; `graph` is its graph in the view, where the view is known. */
export interface MovedScope {
  readonly seed: string;
  readonly label?: string;
  readonly graph?: string;
}

/** `events/indexMoved` as the window reads it. `graphs` and `removed` are absent when the event cannot name them. */
export interface IndexMoved {
  readonly slot: string;
  readonly key?: string;
  readonly graphs?: readonly string[];
  readonly removed?: readonly string[];
  readonly all: boolean;
  readonly scopes: readonly MovedScope[];
}

const strings = (v: unknown): string[] | undefined => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : undefined);

/** The notification's params, or undefined when they are not an indexMoved (no slot): such a notification is ignored. */
export function parseIndexMoved(params: unknown): IndexMoved | undefined {
  if (typeof params !== "object" || params === null) return undefined;
  const o = params as Record<string, unknown>;
  if (typeof o["slot"] !== "string") return undefined;
  const graphs = strings(o["graphs"]);
  const removed = strings(o["removed"]);
  const scopes: MovedScope[] = [];
  if (Array.isArray(o["scopes"])) {
    for (const s of o["scopes"]) {
      if (typeof s !== "object" || s === null) continue;
      const x = s as Record<string, unknown>;
      if (typeof x["seed"] !== "string") continue;
      scopes.push({ seed: x["seed"], ...(typeof x["label"] === "string" && x["label"] ? { label: x["label"] } : {}), ...(typeof x["graph"] === "string" && x["graph"] ? { graph: x["graph"] } : {}) });
    }
  }
  return {
    slot: o["slot"],
    ...(typeof o["key"] === "string" && o["key"] ? { key: o["key"] } : {}),
    ...(graphs ? { graphs } : {}),
    ...(removed ? { removed } : {}),
    all: o["all"] === true,
    scopes,
  };
}

/** What a view reads, as far as its declaration and its queries say. */
export interface ReadSet {
  /** a query on the default graph (with no scope declared), `GRAPH ?var` or a dataset clause: every graph */
  readonly everything: boolean;
  /** the graphs its queries name (`GRAPH <iri>`) */
  readonly graphs: ReadonlySet<string>;
  /**
   * A narrowed entry (`scopes.narrow`, kton-cockpit #386): the scope labels its queries were narrowed to, and the claim graphs
   * each use's last narrowed answer named (`sparql.claimGraphs[].graph`). Once one answer is recorded, these decide (see `reads`);
   * until then, and for a use asked wide (a cockpit without graphs), the query rules above hold.
   */
  readonly narrowed?: NarrowedReads;
  /** labels of scopes whose graphs it reads, with the view's rest, record and label graphs (empty until an ask carries a scope bound: readSetOf) */
  readonly scopes: ReadonlySet<string>;
}

/**
 * A narrowed view's read set (see `narrowedReads`). Known limit: the view's extra asks stay wide and are outside it. Citations
 * are cached per panel, so the real gap is the review checks: a review signed in another scope does not re-ask a narrowed view.
 * That is acceptable for a view about its own scopes (DESIGN.md §9); a view that gathers everything about a subject is not narrowed.
 */
export interface NarrowedReads {
  readonly scopes: ReadonlySet<string>;
  readonly byUse: Map<string, readonly string[]>;
}

/** The read set of a view with no queries and no scope: it reads nothing the cockpit's graphs hold. */
export const NOTHING: ReadSet = { everything: false, graphs: new Set(), scopes: new Set() };

/**
 * Query text with comments dropped and string literals replaced by "" (so a `#`, a brace or the word GRAPH inside a
 * string means nothing). IRIs in angle brackets are kept whole.
 */
function cleaned(q: string): string {
  let out = "";
  for (let i = 0; i < q.length; ) {
    const c = q[i] as string;
    if (c === "#") {
      while (i < q.length && q[i] !== "\n") i++;
    } else if (c === '"' || c === "'") {
      const long = q.startsWith(c.repeat(3), i);
      const end = long ? c.repeat(3) : c;
      i += end.length;
      while (i < q.length && !q.startsWith(end, i)) i += q[i] === "\\" ? 2 : 1;
      i += end.length;
      out += '""';
    } else if (c === "<" && /^<[^\s<>"{}|^`\\]*>/.test(q.slice(i, i + 2048))) {
      const m = /^<[^\s<>"{}|^`\\]*>/.exec(q.slice(i, i + 2048)) as RegExpExecArray;
      out += m[0];
      i += m[0].length;
    } else {
      out += c;
      i++;
    }
  }
  return out;
}

/** The index just past the bracket that closes the one at `open` (`{` or `(`), or -1. */
function closing(s: string, open: number): number {
  const o = s[open];
  const c = o === "{" ? "}" : ")";
  let depth = 0;
  for (let i = open; i < s.length; i++) {
    const ch = s[i];
    if (ch === "<") {
      const m = /^<[^\s<>"{}|^`\\]*>/.exec(s.slice(i, i + 2048));
      if (m) i += m[0].length - 1;
    } else if (ch === o) depth++;
    else if (ch === c && --depth === 0) return i + 1;
  }
  return -1;
}

/** What one query reads: the graphs it names, whether it reads the default graph, whether it cannot be bounded at all. */
export interface QueryReads {
  /** `GRAPH <iri>` names */
  readonly graphs: readonly string[];
  /** a pattern outside every GRAPH block: the default graph */
  readonly defaultGraph: boolean;
  /** `GRAPH ?var`, a FROM clause, a GRAPH named by a prefix, a query form that is not SELECT or ASK, or a shape not understood: any graph */
  readonly unbounded: boolean;
}

/**
 * The graphs one query reads. Doubt means unbounded: a view asking too often is slow, a view that never asks is wrong.
 * After the GRAPH blocks are cut out, FILTER, BIND and VALUES are taken out too; any pattern left is on the default
 * graph (a FILTER with EXISTS is one, and is unbounded).
 */
export function queryReads(query: string): QueryReads {
  const unbounded: QueryReads = { graphs: [], defaultGraph: true, unbounded: true };
  let q = cleaned(query);
  q = q.replace(/\b(?:PREFIX\s+[^\s<]*\s*<[^>]*>|BASE\s*<[^>]*>)/gi, " ");
  if (!/^\s*(?:SELECT|ASK)\b/i.test(q) || /\bFROM\b/i.test(q)) return unbounded;
  if (!/\bGRAPH\b/i.test(q)) return { graphs: [], defaultGraph: true, unbounded: false };
  const graphs: string[] = [];
  // the GRAPH blocks: each names an IRI and is cut out whole; a subselect's blocks inside it are named too
  for (;;) {
    const m = /\bGRAPH\s*([^\s{]*)\s*\{/i.exec(q);
    if (!m) break;
    const open = m.index + m[0].length - 1;
    const end = closing(q, open);
    if (end < 0) return unbounded;
    for (const g of [m[1] as string, ...[...q.slice(open, end).matchAll(/\bGRAPH\s*([^\s{]*)\s*\{/gi)].map((x) => x[1] as string)]) {
      const iri = /^<([^<>]+)>$/.exec(g);
      if (!iri) return unbounded;
      graphs.push(iri[1] as string);
    }
    q = q.slice(0, m.index) + " " + q.slice(end);
  }
  if (/\bGRAPH\b/i.test(q)) return unbounded;
  // what is left must be structure only
  q = q.replace(/\bSELECT\b[^{]*/gi, " ").replace(/\bASK\b/gi, " ");
  for (const kw of ["FILTER", "BIND"]) {
    for (;;) {
      const m = new RegExp(`\\b${kw}\\b`, "i").exec(q);
      if (!m) break;
      const open = q.indexOf("(", m.index);
      if (open < 0 || q.slice(m.index + kw.length, open).trim() !== "") return { graphs, defaultGraph: true, unbounded: true };
      const end = closing(q, open);
      if (end < 0 || /\bEXISTS\b/i.test(q.slice(open, end))) return { graphs, defaultGraph: true, unbounded: true };
      q = q.slice(0, m.index) + " " + q.slice(end);
    }
  }
  for (;;) {
    const m = /\bVALUES\b[^{]*\{/i.exec(q);
    if (!m) break;
    const end = closing(q, m.index + m[0].length - 1);
    if (end < 0) return { graphs, defaultGraph: true, unbounded: true };
    q = q.slice(0, m.index) + " " + q.slice(end);
  }
  // solution modifiers after the last brace
  const last = q.lastIndexOf("}");
  if (last >= 0) q = q.slice(0, last + 1);
  q = q.replace(/\b(?:WHERE|OPTIONAL|UNION|MINUS|DISTINCT|REDUCED)\b/gi, " ").replace(/[{}.;\s]/g, "");
  return { graphs, defaultGraph: q !== "", unbounded: false };
}

/**
 * The read set of a view: the text of every query it asks. A query on the default graph reads the view's whole claims
 * union (SPEC §9.9, §12.5), and the asks carry no scope bound, so a view with such a query reads everything, whatever
 * scopes its entry declares. A view whose queries are all inside `GRAPH <iri>` blocks reads those graphs. `scopes` is
 * accepted for the day an ask carries a bound; it narrows nothing now, and the set's `scopes` stays empty.
 */
export function readSetOf(input: { readonly scopes?: readonly string[]; readonly queries: readonly string[] }): ReadSet {
  const scopes = new Set<string>();
  const graphs = new Set<string>();
  let everything = false;
  for (const text of input.queries) {
    const r = queryReads(text);
    if (r.unbounded || r.defaultGraph) everything = true;
    for (const g of r.graphs) graphs.add(g);
  }
  return { everything, graphs, scopes };
}

/** `urn:kton:view:<slot>:scope:<hex>`, `…:unscoped`: the graphs of claims, which a scope label may stand for. */
const CLAIM_GRAPH = /^urn:kton:view:.+:(?:scope:[0-9a-f]+|unscoped)$/;

/**
 * Which scope graphs the window has learned, from the events' `scopes[{label, graph}]`: label -> graph, and the reverse.
 * A graph name is opaque and changes on adoption (ADR-025), so what is learned later replaces what was learned before.
 */
export class Learned {
  private readonly byLabel = new Map<string, string>();
  private readonly byGraph = new Map<string, string>();

  learn(ev: IndexMoved): void {
    for (const s of ev.scopes) {
      if (!s.label || !s.graph) continue;
      const old = this.byLabel.get(s.label);
      if (old !== undefined && old !== s.graph) this.byGraph.delete(old);
      this.byLabel.set(s.label, s.graph);
      this.byGraph.set(s.graph, s.label);
    }
  }
  graphOf(label: string): string | undefined {
    return this.byLabel.get(label);
  }
  labelOf(graph: string): string | undefined {
    return this.byGraph.get(graph);
  }
}

/** How an event reads: every view (`all`, or an event with no graphs naming no scope), named graphs, or only that something moved. */
export type Kind = "all" | "graphs" | "legacy";
export function kindOf(ev: IndexMoved): Kind {
  if (ev.all) return "all";
  if (ev.graphs === undefined) return ev.scopes.length === 0 ? "all" : "legacy";
  return "graphs";
}

/**
 * Whether a view with this read set asks again for the event. `learned` has seen the event already (learn it first).
 *  - `all`: yes. An event with no graphs and naming scopes ("legacy", the old meaning): no view can tell from it; the
 *    caller keeps the poll for it, which compares the answers.
 *  - graphs: the view reads a graph named in `graphs` or `removed`: a graph its queries name, a declared scope's graph,
 *    or, when it declares scopes, its rest, record and label graphs. A declared scope whose graph is not known yet
 *    meets any claim graph the window knows no other scope for.
 */
export function reads(set: ReadSet, ev: IndexMoved, learned: Learned): boolean {
  const kind = kindOf(ev);
  if (kind === "all") return true;
  if (set.narrowed && set.narrowed.byUse.size > 0) return narrowedReads(set.narrowed, ev);
  if (set.everything) return true;
  if (kind === "legacy") return false;
  const changed = [...(ev.graphs ?? []), ...(ev.removed ?? [])];
  if (changed.length === 0) return false;
  const base = `urn:kton:view:${ev.slot}`;
  const own = new Set([base, `${base}:rest`, `${base}:labels`]);
  const unresolved = [...set.scopes].filter((l) => learned.graphOf(l) === undefined);
  for (const g of changed) {
    if (set.graphs.has(g)) return true;
    if (set.scopes.size > 0) {
      if (own.has(g)) return true;
      const label = learned.labelOf(g);
      if (label !== undefined && set.scopes.has(label)) return true;
      if (label === undefined && unresolved.length > 0 && CLAIM_GRAPH.test(g)) return true;
    }
  }
  return false;
}

/** Remembers the last keys seen, so an event delivered twice (a reconnect, a resend) asks nothing twice. */
export class Dedupe {
  private readonly seen: string[] = [];
  constructor(private readonly max = 64) {}
  /** true when the key is new (and now remembered); an event without a key is always new */
  fresh(key: string | undefined): boolean {
    if (key === undefined) return true;
    if (this.seen.includes(key)) return false;
    this.seen.push(key);
    if (this.seen.length > this.max) this.seen.shift();
    return true;
  }
}

/**
 * The re-ask rule of a narrowed view (SPEC §12.5): `all` (already answered by the caller); `graphs` or `removed` names its
 * record graph `urn:kton:view:<slot>` or a claim graph its answers read; `scopes` is empty; or `scopes` names one of its scopes
 * (by label). The reader graph alone does not re-ask. An event without `graphs` is judged by `scopes` only.
 */
export function narrowedReads(n: NarrowedReads, ev: IndexMoved): boolean {
  if (ev.all || ev.scopes.length === 0) return true;
  if (ev.scopes.some((s) => s.label !== undefined && n.scopes.has(s.label))) return true;
  if (ev.graphs === undefined) return false;
  const mine = new Set<string>([`urn:kton:view:${ev.slot}`, ...[...n.byUse.values()].flat()]);
  return [...ev.graphs, ...(ev.removed ?? [])].some((g) => mine.has(g));
}

/** `events/sourcePulled` as the window reads it: a federation source holds records it did not hold (`newIds` is a count, `cursor` a feed cursor). */
export interface SourcePulled {
  readonly source: string;
  readonly newIds: number;
  readonly head?: string;
  readonly cursor?: string;
}

/** The notification's params, or undefined when they name no source: such a notification is ignored. */
export function parseSourcePulled(params: unknown): SourcePulled | undefined {
  if (typeof params !== "object" || params === null) return undefined;
  const o = params as Record<string, unknown>;
  if (typeof o["source"] !== "string" || o["source"] === "") return undefined;
  return { source: o["source"], newIds: typeof o["newIds"] === "number" && Number.isFinite(o["newIds"]) ? o["newIds"] : 0, ...(typeof o["head"] === "string" && o["head"] ? { head: o["head"] } : {}), ...(typeof o["cursor"] === "string" && o["cursor"] ? { cursor: o["cursor"] } : {}) };
}

/** `events/sourcePullFailed`: a pull of a federation source failed, why (the first line of its error is shown) and when (RFC 3339). */
export interface SourcePullFailed {
  readonly source: string;
  readonly error: string;
  readonly at: string;
}

export function parseSourcePullFailed(params: unknown): SourcePullFailed | undefined {
  if (typeof params !== "object" || params === null) return undefined;
  const o = params as Record<string, unknown>;
  if (typeof o["source"] !== "string" || o["source"] === "") return undefined;
  return { source: o["source"], error: typeof o["error"] === "string" ? o["error"] : "", at: typeof o["at"] === "string" ? o["at"] : "" };
}

/** A run of the checkout's jobs journal as `run/list` and `run/status` answer it (SPEC §12.5); only what the shell reads is typed. */
export interface RunRecord {
  readonly id: string;
  readonly kind: string;
  readonly state: string;
  readonly origin?: unknown;
  readonly start?: string;
  readonly end?: string;
  readonly error?: string;
  readonly steps?: readonly string[];
  readonly result?: unknown;
  readonly ray?: { readonly package: string; readonly revision?: string };
}
/** `events/runStarted|runState|runFinished`: a run of the journal started, changed state or ended (whoever runs it). `start` and `end` come with them (kton-cockpit #562). */
export interface RunEvent extends RunRecord {
  readonly phase: "started" | "state" | "finished";
}

const str = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined);

/** A run as the cockpit's JSON says it, or undefined when it names no id or state (such a row is ignored). */
export function parseRunRecord(v: unknown): RunRecord | undefined {
  if (typeof v !== "object" || v === null || Array.isArray(v)) return undefined;
  const o = v as Record<string, unknown>;
  const id = str(o["id"]);
  const state = str(o["state"]);
  if (!id || !state) return undefined;
  const ray = typeof o["ray"] === "object" && o["ray"] !== null ? (o["ray"] as Record<string, unknown>) : undefined;
  return {
    id,
    kind: str(o["kind"]) ?? "workflow",
    state,
    ...(o["origin"] !== undefined && o["origin"] !== null ? { origin: o["origin"] } : {}),
    ...(str(o["start"]) ? { start: o["start"] as string } : {}),
    ...(str(o["end"]) ? { end: o["end"] as string } : {}),
    ...(str(o["error"]) ? { error: o["error"] as string } : {}),
    ...(Array.isArray(o["steps"]) ? { steps: o["steps"].filter((x): x is string => typeof x === "string") } : {}),
    ...(o["result"] !== undefined && o["result"] !== null ? { result: o["result"] } : {}),
    ...(ray && str(ray["package"]) ? { ray: { package: ray["package"] as string, ...(str(ray["revision"]) ? { revision: ray["revision"] as string } : {}) } } : {}),
  };
}

const RUN_PHASE: Readonly<Record<string, RunEvent["phase"]>> = { "events/runStarted": "started", "events/runState": "state", "events/runFinished": "finished" };
/** A run notification's params as an event; undefined for another method or params that name no run. */
export function parseRunEvent(method: string, params: unknown): RunEvent | undefined {
  const phase = RUN_PHASE[method];
  const r = phase ? parseRunRecord(params) : undefined;
  return phase && r ? { ...r, phase } : undefined;
}
