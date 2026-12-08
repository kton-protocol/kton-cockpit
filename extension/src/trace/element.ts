// The element table of "Follow an element" (B5): one row per snapshot, built from the data of snapshot.ts. Pure functions. Nothing
// here is markup: the page draws these strings with textContent. A password's value is never in the data, only the word masked.
import type { ElementState, SnapshotHit } from "./snapshot.js";
import type { TraceCall } from "./reader.js";

export const ABSENT = "not in the page";
export const TOO_LARGE = "too large to follow";
export const MASKED = "•••• masked";
export const MAX_ROWS = 2000;
const CORE = ["role", "name", "text", "value"] as const;
const BASE = ["role", "name", "text", "value", "visible", "enabled"] as const;

export interface Cell {
  readonly text: string;
  /** value: shown as is; empty: nothing set (a muted dash); masked: a password's value */
  readonly kind: "value" | "empty" | "masked";
  readonly changed: boolean;
  /** what the cell said in the row before, for the tooltip of a changed cell */
  readonly prev?: string;
}
export interface TableRow {
  /** `0.1 s`: the snapshot's time from the first call's start */
  readonly at: string;
  readonly call?: number;
  readonly phase: string;
  readonly absent: boolean;
  /** what an absent row says: not in the page, or that the snapshot was too large to follow (the element may be in the part left out) */
  readonly note?: string;
  readonly cells: readonly Cell[];
  /** the whole row as text: the tooltip (the columns the narrow layout leaves out) */
  readonly tip: string;
}
export interface ElementTable {
  readonly selector: string;
  /** the columns shown: key, label, and whether the narrow layout keeps it (role, name, text, value) */
  readonly columns: ReadonlyArray<{ key: string; label: string; core: boolean }>;
  /** `role button`, `enabled true`: what never changes while the element is in the page */
  readonly unchanged: readonly string[];
  readonly rows: readonly TableRow[];
  /** rows left out beyond MAX_ROWS */
  readonly more: number;
  /** the snapshots in which the selector matched more than one element (the first is followed) */
  readonly ambiguous: number;
}

const secs = (ms: number): string => `${(Math.max(0, ms) / 1000).toFixed(1)} s`;

/** A cell's value for a column: its text and kind. */
function valueOf(s: ElementState, key: string): { text: string; kind: Cell["kind"] } {
  switch (key) {
    case "role":
    case "name":
    case "text":
      return s[key] === "" ? { text: "", kind: "empty" } : { text: s[key], kind: "value" };
    case "value":
      return s.masked ? { text: MASKED, kind: "masked" } : s.value === undefined || s.value === "" ? { text: "", kind: "empty" } : { text: s.value, kind: "value" };
    case "visible":
      return { text: String(s.visible), kind: "value" };
    case "enabled":
      return { text: String(s.enabled), kind: "value" };
    default: {
      const v = s.aria[key];
      return v === undefined ? { text: "", kind: "empty" } : { text: v, kind: "value" };
    }
  }
}

/** The table of the element's states at the snapshots. */
export function elementTable(selector: string, hits: readonly SnapshotHit[], calls: readonly TraceCall[], zeroMs: number): ElementTable {
  const byCall = new Map(calls.map((c) => [c.callId, c]));
  const found = hits.filter((h) => h.state !== undefined).map((h) => h.state as ElementState);
  const aria = [...new Set(found.flatMap((s) => Object.keys(s.aria)))].sort();
  const keys = [...BASE, ...aria];
  const val = (s: ElementState, k: string) => valueOf(s, k);
  // a column that holds one value in every row the element is in the page folds into the line above; one that is empty everywhere is left out
  const unchanged: string[] = [];
  const shown: string[] = [];
  for (const k of found.length ? keys : []) {
    const vs = found.map((s) => val(s, k));
    const first = vs[0];
    const same = first !== undefined && vs.every((v) => v.text === first.text && v.kind === first.kind);
    if (same && first.kind === "empty") continue;
    if (same) unchanged.push(`${k} ${first.text}`);
    else shown.push(k);
  }
  const label = (k: string): string => k;
  let prevCells: Record<string, string> | undefined;
  let ambiguous = 0;
  const rows: TableRow[] = [];
  for (const h of hits.slice(0, MAX_ROWS)) {
    const call = h.callId ? byCall.get(h.callId) : undefined;
    const phase = h.name.split("@")[0] ?? h.name;
    const at = secs(h.timestamp - zeroMs);
    if (h.matches > 1) ambiguous++;
    if (!h.state) {
      const note = h.tooLarge ? TOO_LARGE : ABSENT;
      rows.push({ at, ...(call ? { call: call.index } : {}), phase, absent: true, note, cells: [], tip: `${at} · ${phase}${call ? ` of call #${call.index}` : ""}: ${note}` });
      prevCells = { "": note };
      continue;
    }
    const st = h.state;
    const cur: Record<string, string> = {};
    const cells = shown.map((k): Cell => {
      const v = val(st, k);
      cur[k] = v.kind === "empty" ? "—" : v.text;
      const was = prevCells === undefined ? undefined : (prevCells[k] ?? (prevCells[""] ?? "—"));
      const changed = was !== undefined && was !== cur[k];
      return { text: v.text, kind: v.kind, changed, ...(changed ? { prev: `was ${was}` } : {}) };
    });
    const tip = `${at} · ${phase}${call ? ` of call #${call.index}` : ""}: ${keys.map((k) => `${k} ${val(st, k).kind === "empty" ? "—" : val(st, k).text}`).join(" · ")}${h.matches > 1 ? ` · first of ${h.matches} matches` : ""}`;
    rows.push({ at, ...(call ? { call: call.index } : {}), phase, absent: false, cells, tip });
    prevCells = cur;
  }
  return { selector, columns: shown.map((k) => ({ key: k, label: label(k), core: (CORE as readonly string[]).includes(k) })), unchanged, rows, more: Math.max(0, hits.length - MAX_ROWS), ambiguous };
}

const ROLES = new Set(["alert", "button", "cell", "checkbox", "combobox", "dialog", "grid", "gridcell", "heading", "img", "link", "list", "listbox", "listitem", "menu", "menuitem", "navigation", "option", "radio", "region", "row", "searchbox", "slider", "spinbutton", "switch", "tab", "table", "tablist", "tabpanel", "textbox", "tooltip", "tree", "treeitem"]);

/** Tag names that read as CSS: "table td" is a selector, "button Save" is a role and a name. */
const TAGS = new Set(["a", "article", "aside", "body", "button", "div", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "html", "img", "input", "label", "li", "main", "nav", "ol", "option", "p", "section", "select", "span", "svg", "table", "tbody", "td", "textarea", "th", "thead", "tr", "ul"]);

/** What the field takes: a selector as written, or a role and a name ("button Save"), which becomes a role selector. */
export function selectorFromInput(input: string): string | undefined {
  const t = input.trim();
  if (t === "" || t.length > 500) return undefined;
  const m = /^([a-z]+)\s+(.+)$/.exec(t);
  const cssLike = m ? /^[a-z][a-z0-9-]*(\s+[a-z][a-z0-9-]*)*$/.test(m[2] as string) && (m[2] as string).split(/\s+/).every((w) => TAGS.has(w)) : false;
  if (m && ROLES.has(m[1] as string) && !cssLike && !/[=>[\]#.]/.test(m[2] as string)) return `internal:role=${m[1]}[name="${(m[2] as string).replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"i]`;
  if (ROLES.has(t)) return `internal:role=${t}`;
  return t;
}
