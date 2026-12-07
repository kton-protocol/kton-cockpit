// The side-bar trees: a package places a view composition in the side bar as a tree (composition options
// `place: "sidebar"` and `tree`). Its rows come from the composition's ONE sourced use: a host source (read by
// the window's own config) or a query. A row can be grouped under one parent level, carry a badge, and act through
// the host actions that already exist.
//
// This module is pure (no VS Code): the tree model, the slot assignment, and the controller that keeps the slots
// current. The VS Code parts (six declared views, their commands, the badge) are src/side-bar-vscode.ts.
//
// SLOTS. VS Code needs views declared in package.json, so this shell declares SLOT_COUNT views
// (ktonWorkbench.tree1..6) in its one activity-bar container. A placed composition takes a free slot (the one it had,
// else the first free) and the slot's view carries its title. A composition beyond the last slot logs one line and is
// not shown.
import type { TreeNode } from "./ui/host.js";
import { displayLine, holeValues, fillArgv, performHostAct, whenAllows, type HostActDecl, type HostBackend } from "./host-actions.js";
import { realClock, type Clock, type SourceRef, type Watch } from "./host-sources.js";
import type { IndexMoved, Learned, ReadSet } from "./events.js";
import { reads } from "./events.js";

export const SLOT_COUNT = 6;
/** Done and Failed stay in a node's description this long. */
export const OUTCOME_MS = 8000;
export const VIEW_ID = (slot: number): string => `ktonWorkbench.tree${slot + 1}`;
/** The one inline command of a row (and its context menu entry): it opens the pick of the row's acts. */
export const ACTIONS_CMD = "ktonWorkbench.treeActions";

export type TreeAct = HostActDecl & { readonly package: string };
export interface TreeDecl {
  readonly label: string;
  /** one column, or several: the non-empty values are joined with " · " */
  readonly description?: string | readonly string[];
  readonly tooltip?: readonly string[];
  readonly parent?: string;
  /** the column naming the row: the node's id, so expansion and selection survive a refresh (else the label) */
  readonly key?: string;
  readonly badge?: { readonly count: "rows"; readonly where?: { readonly column: string; readonly in: readonly string[] } };
}
export type Row = Readonly<Record<string, string>>;

/** A composition placed in the side bar, as planned. */
export interface PlacedTree {
  /** <package>/<composition> */
  readonly key: string;
  readonly package: string;
  readonly composition: string;
  readonly title: string;
  readonly tree: TreeDecl;
  /** the host source the rows come from, or the query (the rows' use) */
  readonly source?: SourceRef;
  readonly query?: boolean;
  /** the host acts of the use, in the plan's order */
  readonly acts: readonly TreeAct[];
  /** the graphs the rows read (a query tree): none known means everything */
  readonly reads?: ReadSet;
}
export type TreeRows = { readonly ok: true; readonly rows: readonly Row[] } | { readonly ok: false; readonly why: string };

/** What the tree is read from: the window's area of packages. */
export interface TreeSource {
  placedTrees(): Promise<readonly PlacedTree[]>;
  treeRows(p: PlacedTree): Promise<TreeRows>;
}

/** The tree options as ktonpkg passes them: tolerant of fields a plan library may not carry yet (key, a list of description columns). */
export function treeDeclOf(o: unknown): TreeDecl | undefined {
  if (typeof o !== "object" || o === null) return undefined;
  const t = o as Record<string, unknown>;
  if (typeof t["label"] !== "string" || !t["label"]) return undefined;
  const strs = (v: unknown): string[] | undefined => (Array.isArray(v) && v.every((x) => typeof x === "string") ? (v as string[]) : undefined);
  const desc = typeof t["description"] === "string" ? t["description"] : strs(t["description"]);
  const where = (t["badge"] as { where?: { column?: unknown; in?: unknown } } | undefined)?.where;
  const inList = strs(where?.in);
  return {
    label: t["label"],
    ...(desc !== undefined && desc !== "" ? { description: desc } : {}),
    ...(strs(t["tooltip"]) ? { tooltip: strs(t["tooltip"]) as string[] } : {}),
    ...(typeof t["parent"] === "string" && t["parent"] ? { parent: t["parent"] } : {}),
    ...(typeof t["key"] === "string" && t["key"] ? { key: t["key"] } : {}),
    ...(t["badge"] && typeof t["badge"] === "object"
      ? { badge: { count: "rows" as const, ...(typeof where?.column === "string" && inList ? { where: { column: where.column, in: inList } } : {}) } }
      : {}),
  };
}

// ---- slot assignment

/** Which composition takes which slot: one that had a slot keeps it, the others take the first free one in order. */
export function assignSlots(placed: readonly PlacedTree[], before: ReadonlyArray<string | undefined>, n = SLOT_COUNT): { slots: Array<PlacedTree | undefined>; over: PlacedTree[] } {
  const sorted = [...placed].sort((a, b) => a.package.localeCompare(b.package) || a.composition.localeCompare(b.composition));
  const slots: Array<PlacedTree | undefined> = Array.from({ length: n }, () => undefined);
  const rest: PlacedTree[] = [];
  for (const p of sorted) {
    const i = before.indexOf(p.key);
    if (i >= 0 && i < n && !slots[i]) slots[i] = p;
    else rest.push(p);
  }
  const over: PlacedTree[] = [];
  for (const p of rest) {
    const free = slots.indexOf(undefined);
    if (free < 0) over.push(p);
    else slots[free] = p;
  }
  return { slots, over };
}

// ---- the tree model

export type NodeState = { readonly phase: "running" | "done" | "failed"; readonly text: string };

/** One act offered on a row: its place in the use, its declaration, and its mapped command line filled in for the row. */
export interface Offered {
  readonly index: number;
  readonly act: TreeAct;
  readonly cli: string;
}
/** The acts offered on a row: mapped by the window, and their `when` holds. Others are not offered (not disabled). */
export function offeredActs(p: PlacedTree, row: Row, host: HostBackend | undefined): Offered[] {
  const cfg = host?.config();
  const out: Offered[] = [];
  p.acts.forEach((a, index) => {
    const mapped = cfg?.actions.get(`${a.package}/${a.id}`);
    if (!mapped || !whenAllows(a, row)) return;
    const f = fillArgv(mapped.argv, holeValues(a, row));
    out.push({ index, act: a, cli: "argv" in f ? displayLine(f.argv) : "(the mapped line has a hole this act does not fill)" });
  });
  return out;
}

/** One entry of a quick pick. */
export interface PickItem {
  readonly label: string;
  readonly description?: string;
  readonly detail?: string;
}
/** The pick of a row's acts: `<act label> <row label>`, `opens a terminal` for a terminal act, the filled-in CLI line as detail. */
export function actionPick(rowLabel: string, offered: readonly Offered[]): { title: string; items: PickItem[] } {
  return {
    title: `${rowLabel}: actions`,
    items: offered.map((o) => ({ label: `${o.act.label} ${rowLabel}`, ...(o.act.kind === "terminal" ? { description: "opens a terminal" } : {}), detail: `CLI: ${o.cli}` })),
  };
}
/** The second step of a confirm act: Cancel first, so Enter alone never runs it. */
export function confirmPick(rowLabel: string, act: TreeAct): { title: string; items: PickItem[] } {
  return { title: `${act.label} ${rowLabel}?`, items: [{ label: "Cancel" }, { label: act.label }] };
}
/** A row's accessibility label: `<label>, <description>; actions: Stop, Attach` (no actions part without acts). */
export function accessibilityLabel(label: string, description: string | undefined, offered: readonly Offered[]): string {
  return `${label}${description ? `, ${description}` : ""}${offered.length ? `; actions: ${offered.map((o) => o.act.label).join(", ")}` : ""}`;
}
export interface Built {
  readonly nodes: TreeNode[];
  /** node id → its row (the rows' nodes only) */
  readonly rows: ReadonlyMap<string, Row>;
  readonly badge?: { readonly value: number; readonly tooltip: string };
}

const joined = (row: Row, cols: string | readonly string[] | undefined): string | undefined => {
  if (cols === undefined) return undefined;
  const v = (Array.isArray(cols) ? cols : [cols as string]).map((c) => row[c] ?? "").filter((x) => x !== "");
  return v.length ? v.join(" · ") : undefined;
};

/** The badge: the rows counted (all, or those whose column has one of the values; `$me` is this window's identity). */
export function badgeOf(decl: TreeDecl, rows: readonly Row[], me: string): { value: number; tooltip: string } | undefined {
  const b = decl.badge;
  if (!b) return undefined;
  const w = b.where;
  const values = w ? w.in.map((v) => (v === "$me" ? me : v)) : [];
  const n = w ? rows.filter((r) => values.includes(r[w.column] ?? "")).length : rows.length;
  if (n === 0) return undefined;
  return { value: n, tooltip: w ? `${n} ${n === 1 ? "row" : "rows"} where ${w.column} is ${values.join(" or ")}` : `${n} ${n === 1 ? "row" : "rows"}` };
}

/**
 * The tree for a slot. Labels, descriptions and tooltips come from the named columns; a row with at least one offered act
 * (mapped, and its `when` holds) has the contextValue `acts`, which the one `Actions…` button is shown for. A failed read is ONE row naming the tree and the reason, never counted.
 */
export function buildTree(slot: number, p: PlacedTree, read: TreeRows, ctx: { me: string; host?: HostBackend; state?: (nodeId: string, act: number) => NodeState | undefined }): Built {
  if (!read.ok) {
    return { nodes: [{ id: `slot${slot}:failed`, label: `${p.title} could not be read: ${read.why}`, tooltip: read.why }], rows: new Map() };
  }
  const cfg = ctx.host?.config();
  const rowsById = new Map<string, Row>();
  const used = new Set<string>();
  const unique = (id: string): string => {
    let x = id;
    for (let n = 2; used.has(x); n++) x = `${id}#${n}`;
    used.add(x);
    return x;
  };
  const leaf = (row: Row): TreeNode => {
    const label = row[p.tree.label] ?? "";
    const id = unique(`slot${slot}:row:${p.tree.key ? (row[p.tree.key] ?? "") : label}`);
    rowsById.set(id, row);
    const offered = offeredActs(p, row, ctx.host);
    const fields = (p.tree.tooltip ?? []).map((c) => `${c}: ${row[c] ?? ""}`);
    // the first act of a state shown in the description wins over the columns' text while it lasts
    let state: NodeState | undefined;
    // the state of an act that ended stays with the row (keyed by its id) whatever re-reads happen: even when the act is no
    // longer offered on the row's new state (Start on a row that is now running), its Done or Failed shows until it expires
    for (let i = 0; i < p.acts.length; i++) state ??= ctx.state?.(id, i);
    const description = state?.text ?? joined(row, p.tree.description);
    return {
      id,
      label,
      ...(description !== undefined ? { description } : {}),
      // the tooltip keeps the columns; the acts and their command lines are in the pick
      tooltip: fields.join("\n"),
      // one inline `Actions…` on a row with at least one offered act
      ...(offered.length ? { contextValue: "acts" } : {}),
      accessibilityLabel: accessibilityLabel(label, description, offered),
    };
  };
  const rows = read.rows;
  let nodes: TreeNode[];
  const col = p.tree.parent;
  if (col) {
    const groups = new Map<string, Row[]>();
    for (const r of rows) groups.set(r[col] ?? "", [...(groups.get(r[col] ?? "") ?? []), r]);
    nodes = [...groups].map(([v, rs]) => ({ id: `slot${slot}:parent:${v}`, label: v === "" ? "(none)" : v, description: String(rs.length), children: rs.map(leaf) }));
  } else nodes = rows.map(leaf);
  const badge = badgeOf(p.tree, rows, ctx.me);
  return { nodes, rows: rowsById, ...(badge ? { badge } : {}) };
}

// ---- the controller

export interface SlotView {
  readonly title: string;
  readonly nodes: readonly TreeNode[];
  readonly badge?: { readonly value: number; readonly tooltip: string };
}
export interface SideBarPort {
  /** the slots as they are now: index = slot; undefined = the slot's view is hidden */
  show(slots: ReadonlyArray<SlotView | undefined>): void;
  /** A quick pick: the index of the chosen item, or undefined when it was dismissed. */
  pick(title: string, items: readonly PickItem[]): Promise<number | undefined>;
}
export interface SideBarDeps {
  source: TreeSource;
  port: SideBarPort;
  host?: HostBackend;
  identityName(): string;
  log(line: string): void;
  clock?: Clock;
  now?(): number;
}

interface Slot {
  placed: PlacedTree;
  watch?: Watch;
  read?: TreeRows;
  built?: Built;
  visible: boolean;
  states: Map<string, NodeState & { until: number }>;
}

export class SideBar {
  private slots: Array<Slot | undefined> = Array.from({ length: SLOT_COUNT }, () => undefined);
  private readonly clock: Clock;
  private readonly now: () => number;
  private overLogged = "";

  constructor(private readonly d: SideBarDeps) {
    this.clock = d.clock ?? realClock;
    this.now = d.now ?? Date.now;
  }

  /** The packages changed (or the window starts): the placed compositions again, each in its slot. */
  async sync(): Promise<void> {
    const placed = await this.d.source.placedTrees();
    const { slots, over } = assignSlots(placed, this.slots.map((s) => s?.placed.key));
    const key = over.map((o) => o.key).join(",");
    if (key !== this.overLogged) {
      this.overLogged = key;
      if (over.length) this.d.log(`side bar: ${over.map((o) => o.key).join(", ")} not shown: only ${SLOT_COUNT} side-bar trees fit`);
    }
    const next = slots.map((p, i): Slot | undefined => {
      const old = this.slots[i];
      if (!p) {
        old?.watch?.dispose();
        return undefined;
      }
      if (old && old.placed.key === p.key) {
        // the same composition: it keeps its rows and its watch (a changed source declaration watches again)
        if (JSON.stringify(old.placed.source) !== JSON.stringify(p.source)) {
          old.watch?.dispose();
          old.placed = p;
          delete old.watch;
          this.watch(i, old);
        } else old.placed = p;
        return old;
      }
      old?.watch?.dispose();
      const s: Slot = { placed: p, visible: false, states: new Map() };
      this.watch(i, s);
      return s;
    });
    this.slots = next;
    this.render();
    await Promise.all(next.map((s, i) => (s && !s.read ? this.load(i) : undefined)));
  }

  private watch(i: number, s: Slot): void {
    const src = s.placed.source;
    const sources = this.d.host?.sources;
    if (src && sources) s.watch = sources.watch(src, { changed: () => void this.load(i) }, s.visible);
  }

  /** Read the slot's rows (a host source: its last read, or the first). */
  async load(i: number): Promise<void> {
    const s = this.slots[i];
    if (!s) return;
    const r = await this.d.source.treeRows(s.placed);
    if (this.slots[i] !== s) return;
    s.read = r;
    this.render();
  }

  /** A slot's view was shown or hidden (VS Code). */
  visible(i: number, v: boolean): void {
    const s = this.slots[i];
    if (!s) return;
    s.visible = v;
    s.watch?.visible(v);
    // a query tree is read again when its view is shown (focus); a host source follows its own policy
    if (v && s.placed.query) void this.load(i);
  }

  /** The tree's refresh button (slot) or the Refresh command (no slot): read now. */
  async refresh(i?: number): Promise<void> {
    const todo = i === undefined ? this.slots.map((_s, n) => n) : [i];
    await Promise.all(
      todo.map(async (n) => {
        const s = this.slots[n];
        if (!s) return;
        if (s.placed.source && this.d.host?.sources) await this.d.host.sources.refresh(s.placed.source);
        await this.load(n);
      }),
    );
  }

  /** Index events: a query tree whose rows read a graph that moved reads again. */
  moved(ev: IndexMoved, learned: Learned): number {
    let n = 0;
    this.slots.forEach((s, i) => {
      if (!s?.placed.query) return;
      if (s.placed.reads && !reads(s.placed.reads, ev, learned)) return;
      n++;
      void this.load(i);
    });
    return n;
  }

  private stateOf(slot: number): (nodeId: string, act: number) => NodeState | undefined {
    return (id, a) => {
      const st = this.slots[slot]?.states.get(`${id}|${a}`);
      return st && st.until > this.now() ? st : undefined;
    };
  }

  private render(): void {
    const me = this.d.identityName();
    const out = this.slots.map((s, i): SlotView | undefined => {
      if (!s) return undefined;
      const read: TreeRows = s.read ?? { ok: true, rows: [] };
      s.built = buildTree(i, s.placed, read, { me, ...(this.d.host ? { host: this.d.host } : {}), state: this.stateOf(i) });
      return { title: s.placed.title, nodes: s.built.nodes, ...(s.built.badge ? { badge: s.built.badge } : {}) };
    });
    this.d.port.show(out);
  }

  /**
   * `Actions…` on a row: a quick pick of the acts offered on it (it opens even with one, so the command line is seen
   * before the act runs). A `confirm` act has a second step, `<act> <row>?` with Cancel first. Running, then Done or
   * Failed, show in the row's description while they last. A row click only selects.
   */
  async actions(slot: number, nodeId: string): Promise<void> {
    const s = this.slots[slot];
    const row = s?.built?.rows.get(nodeId);
    if (!s || !row) return;
    const offered = offeredActs(s.placed, row, this.d.host);
    if (!offered.length) return;
    const rowLabel = row[s.placed.tree.label] ?? "";
    const first = actionPick(rowLabel, offered);
    const at = await this.d.port.pick(first.title, first.items);
    const chosen = at === undefined ? undefined : offered[at];
    if (!chosen) return;
    if (chosen.act.confirm) {
      const second = confirmPick(rowLabel, chosen.act);
      if ((await this.d.port.pick(second.title, second.items)) !== 1) return;
    }
    await this.run(slot, nodeId, chosen.index);
  }

  /** Run one act on a row now (the person has chosen, and confirmed when it asks). */
  private async run(slot: number, nodeId: string, act: number): Promise<void> {
    const s = this.slots[slot];
    const row = s?.built?.rows.get(nodeId);
    const decl = s?.placed.acts[act];
    const hb = this.d.host;
    if (!s || !row || !decl || !hb) return;
    const k = `${nodeId}|${act}`;
    const at = this.now();
    const cur = s.states.get(k);
    // a new act on the row replaces what an earlier act left
    for (const other of [...s.states.keys()]) if (other.startsWith(`${nodeId}|`) && other !== k && s.states.get(other)?.phase !== "running") s.states.delete(other);
    if (cur && cur.until > at && cur.phase === "running") return;
    const started = at;
    s.states.set(k, { phase: "running", text: "Running · 0 s", until: Number.MAX_SAFE_INTEGER });
    this.render();
    this.ticking(slot, k, started);
    let result: NodeState & { until: number };
    try {
      const r = await performHostAct(hb, decl, row);
      if ("refused" in r) result = { phase: "failed", text: `Failed · ${r.refused}`, until: this.now() + OUTCOME_MS };
      else if (r.kind === "terminal") result = { phase: "done", text: r.terminal === "opened" ? "Opened a terminal" : "Showed the terminal", until: this.now() + OUTCOME_MS };
      else {
        this.d.log(`host act ${decl.package}/${decl.id}: ${r.ok ? "done" : "failed"}: ${r.line} (${r.command})`);
        result = { phase: r.ok ? "done" : "failed", text: r.ok ? `Done${r.line ? ` · ${r.line}` : ""}` : `Failed · ${r.line}`, until: this.now() + OUTCOME_MS };
      }
    } catch (e) {
      result = { phase: "failed", text: `Failed · ${e instanceof Error ? e.message : String(e)}`, until: this.now() + OUTCOME_MS };
    }
    s.states.set(k, result);
    this.render();
    this.clock.setTimeout(() => this.settle(slot), OUTCOME_MS + 1);
    // the acts of this package that read afterAct: its sources are read again
    if (decl.kind === "plain") hb.sources?.trigger("afterAct", decl.package);
  }

  /** "Running · n s" counts while the act runs. */
  private ticking(slot: number, k: string, started: number): void {
    const step = () => {
      const st = this.slots[slot]?.states.get(k);
      if (!st || st.phase !== "running") return;
      const s = this.slots[slot] as Slot;
      s.states.set(k, { phase: "running", text: `Running · ${Math.floor((this.now() - started) / 1000)} s`, until: st.until });
      this.render();
      this.clock.setTimeout(step, 1000);
    };
    this.clock.setTimeout(step, 1000);
  }

  /** Expired confirm and outcome states leave the descriptions. */
  private settle(slot: number): void {
    const s = this.slots[slot];
    if (!s) return;
    for (const [k, v] of s.states) if (v.until <= this.now()) s.states.delete(k);
    this.render();
  }

  dispose(): void {
    for (const s of this.slots) s?.watch?.dispose();
    this.slots = Array.from({ length: SLOT_COUNT }, () => undefined);
  }
}
