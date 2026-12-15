// The repository's setup as the cockpit lists it, for a frontend that draws it (cockpit serve --stdio:
// federation/list, trust/list, config/get, index/status, index/registries; the command line's
// `federation list`, `trust list`, `config`, `index status`, `index registries`, each with --json). Read only.
// Each answer is shape-checked for the fields the shell reads; unknown fields are ignored.
import { TransportError } from "./port.js";

/** One configured federation source and what it holds now (`federation list --json`). */
export interface SourceStatus {
  readonly name: string;
  readonly kind: string;
  /** the remote the source reads (`url`, or `remote` in the configuration) */
  readonly url?: string;
  /** the branch it reads; absent: the remote's default branch */
  readonly branch?: string;
  readonly path?: string;
  /** the revision the source was last read at */
  readonly readAt?: string;
  readonly problem?: string;
  /** the last attempt to pull this source (cockpit SPEC §9.8); absent until one is recorded, and on a cockpit before it */
  readonly pull?: SourcePull;
  readonly records: number;
  readonly claims: number;
  readonly verifiedRecords: number;
  readonly verifiedClaims: number;
}

export interface SourcePull {
  /** RFC 3339, UTC */
  readonly at: string;
  readonly ok: boolean;
  readonly error?: string;
  readonly was?: string;
  readonly now?: string;
  readonly by?: string;
}

export interface TierKey {
  readonly file: string;
  readonly keyId?: string;
  readonly problem?: string;
}
/** One trust tier, its folder and the keys in it (`trust list --json`). */
export interface Tier {
  readonly name: string;
  readonly dir: string;
  readonly keys: readonly TierKey[];
}

/** `config --json`: the configuration file as written (defaults not filled in), where it is, the session id. */
export interface ConfigShown {
  readonly path: string;
  readonly sessionId: string;
  readonly config: Readonly<Record<string, unknown>>;
}

export interface IndexBuilding {
  readonly slot?: string;
  readonly repo?: string;
  readonly since?: string;
  readonly phase?: string;
}
/** `index status --json`: the configured index, and its daemon when one runs. */
export interface IndexStatus {
  readonly kind: string;
  readonly url?: string;
  readonly daemon?: { readonly url: string; readonly answering: boolean; readonly registries?: number };
  readonly store?: string;
  readonly warnings: readonly string[];
  readonly building: readonly IndexBuilding[];
}

export interface IndexRegistry {
  readonly id: string;
  readonly dir?: string;
  readonly records: number;
  /** the registry moved since the store read it; absent when its folder is not known */
  readonly stale?: boolean;
  /** the repository roots whose queries read it (absent from older cockpits) */
  readonly readBy?: readonly string[];
}
export interface IndexPackage {
  readonly name: string;
  readonly package: string;
  readonly revision: string;
}
export interface IndexRoot {
  readonly root: string;
  readonly packages: readonly IndexPackage[];
  readonly problem?: string;
}
/** `index registries --json`: the registries the machine's index holds, and per repository the packages it admits. */
export interface IndexRegistries {
  readonly kind: string;
  readonly answering: boolean;
  readonly registries: readonly IndexRegistry[];
  readonly roots: readonly IndexRoot[];
}

const bad = (what: string, why: string): never => {
  throw new TransportError(`${what}: ${why}`, 0, "");
};
const obj = (v: unknown, what: string): Record<string, unknown> => (typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : bad(what, "expected an object"));
// the cockpit writes null for an empty list in places: nothing to read
const arr = (v: unknown, what: string): unknown[] => (v === undefined || v === null ? [] : Array.isArray(v) ? v : bad(what, "expected a list"));
const str = (o: Record<string, unknown>, k: string, what: string): string => (typeof o[k] === "string" ? (o[k] as string) : bad(what, `${k} must be a string`));
const opt = (o: Record<string, unknown>, k: string, what: string): Record<string, string> => (o[k] === undefined || o[k] === null ? {} : { [k]: str(o, k, what) });
const num = (o: Record<string, unknown>, k: string, what: string): number => (typeof o[k] === "number" ? (o[k] as number) : bad(what, `${k} must be a number`));

/** A recorded pull, leniently: one that is not that shape is left out (an older cockpit has none). */
function pullOf(v: unknown): { pull?: SourcePull } {
  if (typeof v !== "object" || v === null) return {};
  const o = v as Record<string, unknown>;
  if (typeof o["at"] !== "string" || typeof o["ok"] !== "boolean") return {};
  const text = (k: string): { [x: string]: string } => (typeof o[k] === "string" && o[k] !== "" ? { [k]: o[k] as string } : {});
  return { pull: { at: o["at"], ok: o["ok"], ...text("error"), ...text("was"), ...text("now"), ...text("by") } };
}

export function parseFederation(v: unknown): SourceStatus[] {
  return arr(v, "federation list").map((raw, i) => {
    const w = `federation list[${i}]`;
    const o = obj(raw, w);
    return {
      name: str(o, "name", w),
      kind: str(o, "kind", w),
      ...opt(o, "url", w),
      ...opt(o, "branch", w),
      ...opt(o, "path", w),
      ...opt(o, "readAt", w),
      ...opt(o, "problem", w),
      ...pullOf(o["pull"]),
      records: num(o, "records", w),
      claims: num(o, "claims", w),
      verifiedRecords: num(o, "verifiedRecords", w),
      verifiedClaims: num(o, "verifiedClaims", w),
    };
  });
}

export function parseTiers(v: unknown): Tier[] {
  return arr(v, "trust list").map((raw, i) => {
    const w = `trust list[${i}]`;
    const o = obj(raw, w);
    const keys = arr(o["keys"], `${w}.keys`).map((k, j) => {
      const ko = obj(k, `${w}.keys[${j}]`);
      return { file: str(ko, "file", `${w}.keys[${j}]`), ...opt(ko, "keyId", `${w}.keys[${j}]`), ...opt(ko, "problem", `${w}.keys[${j}]`) };
    });
    return { name: str(o, "name", w), dir: str(o, "dir", w), keys };
  });
}

export function parseConfigShown(v: unknown): ConfigShown {
  const o = obj(v, "config");
  return { path: str(o, "path", "config"), sessionId: str(o, "sessionId", "config"), config: obj(o["config"], "config.config") };
}

export function parseIndexStatus(v: unknown): IndexStatus {
  const o = obj(v, "index status");
  const d = o["daemon"] === undefined || o["daemon"] === null ? undefined : obj(o["daemon"], "index status.daemon");
  const building = arr(o["building"], "index status.building").map((b, i) => {
    const w = `index status.building[${i}]`;
    const bo = obj(b, w);
    return { ...opt(bo, "slot", w), ...opt(bo, "repo", w), ...opt(bo, "since", w), ...opt(bo, "phase", w) };
  });
  return {
    kind: str(o, "kind", "index status"),
    ...opt(o, "url", "index status"),
    ...(d ? { daemon: { url: str(d, "url", "index status.daemon"), answering: d["answering"] === true, ...(typeof d["registries"] === "number" ? { registries: d["registries"] } : {}) } } : {}),
    ...opt(o, "store", "index status"),
    warnings: arr(o["warnings"], "index status.warnings").map((x, i) => (typeof x === "string" ? x : bad("index status", `warnings[${i}] must be a string`))),
    building,
  };
}

export function parseIndexRegistries(v: unknown): IndexRegistries {
  const o = obj(v, "index registries");
  const registries = arr(o["registries"], "index registries.registries").map((r, i) => {
    const w = `index registries.registries[${i}]`;
    const ro = obj(r, w);
    return { id: str(ro, "id", w), ...opt(ro, "dir", w), records: num(ro, "records", w), ...(typeof ro["stale"] === "boolean" ? { stale: ro["stale"] } : {}), ...(Array.isArray(ro["readBy"]) ? { readBy: (ro["readBy"] as unknown[]).flatMap((b) => (b && typeof b === "object" && typeof (b as { root?: unknown }).root === "string" ? [(b as { root: string }).root] : [])) } : {}) };
  });
  const roots = arr(o["roots"], "index registries.roots").map((r, i) => {
    const w = `index registries.roots[${i}]`;
    const ro = obj(r, w);
    const packages = arr(ro["packages"], `${w}.packages`).map((p, j) => {
      const pw = `${w}.packages[${j}]`;
      const po = obj(p, pw);
      return { name: str(po, "name", pw), package: str(po, "package", pw), revision: str(po, "revision", pw) };
    });
    return { root: str(ro, "root", w), packages, ...opt(ro, "problem", w) };
  });
  return { kind: str(o, "kind", "index registries"), answering: o["answering"] === true, registries, roots };
}

/** One wake of the session module (`session/wakes`): which session, kept for its next turn or delivered, and when. */
export interface WakeState {
  readonly wake: string;
  readonly session: string;
  readonly state: "kept" | "delivered";
  readonly why?: string;
  readonly keptAt?: string;
  readonly deliveredAt?: string;
  readonly how?: string;
}

export function parseWakes(v: unknown): WakeState[] {
  return arr(v, "session wakes").flatMap((raw, i) => {
    const w = `session wakes[${i}]`;
    const o = obj(raw, w);
    const state = o["state"];
    if (typeof o["wake"] !== "string" || typeof o["session"] !== "string" || (state !== "kept" && state !== "delivered")) return [];
    return [{ wake: o["wake"], session: o["session"], state, ...opt(o, "why", w), ...opt(o, "keptAt", w), ...opt(o, "deliveredAt", w), ...opt(o, "how", w) }];
  });
}

/** The take that holds a node (`held` of a `session/tree` node): "held" on the node taken, "below" on every node under it. */
export interface TreeHeld {
  readonly take: string;
  readonly by?: string;
  readonly state: "held" | "below";
  /** the node taken (for "below") */
  readonly node?: string;
}

/** One node of the session module's control tree. */
export interface TreeNodeInfo {
  readonly node: string;
  readonly label: string;
  readonly parent?: string;
  readonly kind: "group" | "session";
  readonly session?: string;
  readonly machine?: string;
  /** a session node's folder, the one session open answers (absent from older session modules) */
  readonly dir?: string;
  /** as written in the instance config.json tree.nodes[].attrs; the shell reads `areas` only */
  readonly attrs?: Readonly<Record<string, unknown>>;
  readonly held?: TreeHeld;
}

/** `cockpit session tree` / serve `session/tree`: the root first, parents before children; nodes the module ignored are in `problems`. */
export interface SessionTree {
  readonly root: string;
  readonly nodes: readonly TreeNodeInfo[];
  readonly problems: ReadonlyArray<{ readonly node: string; readonly reason: string }>;
}

export function parseSessionTree(v: unknown): SessionTree {
  const w = "session tree";
  const o = obj(v, w);
  const root = str(o, "root", w);
  const nodes = arr(o["nodes"], `${w} nodes`).map((raw, i): TreeNodeInfo => {
    const n = `${w} nodes[${i}]`;
    const x = obj(raw, n);
    const kind = x["kind"];
    if (kind !== "group" && kind !== "session") return bad(n, 'kind must be "group" or "session"');
    const attrs = x["attrs"];
    if (attrs !== undefined && attrs !== null && (typeof attrs !== "object" || Array.isArray(attrs))) return bad(n, "attrs must be an object");
    let held: TreeHeld | undefined;
    if (x["held"] !== undefined && x["held"] !== null) {
      const h = obj(x["held"], `${n} held`);
      const state = h["state"];
      if (state !== "held" && state !== "below") return bad(`${n} held`, 'state must be "held" or "below"');
      held = { take: str(h, "take", `${n} held`), state, ...opt(h, "by", `${n} held`), ...opt(h, "node", `${n} held`) };
    }
    return {
      node: str(x, "node", n),
      label: typeof x["label"] === "string" && x["label"] !== "" ? x["label"] : str(x, "node", n),
      ...opt(x, "parent", n),
      kind,
      ...opt(x, "session", n),
      ...opt(x, "machine", n),
      ...opt(x, "dir", n),
      ...(attrs ? { attrs: attrs as Record<string, unknown> } : {}),
      ...(held ? { held } : {}),
    };
  });
  const problems = arr(o["problems"], `${w} problems`).map((raw, i) => {
    const n = `${w} problems[${i}]`;
    const x = obj(raw, n);
    return { node: typeof x["node"] === "string" ? x["node"] : "", reason: str(x, "reason", n) };
  });
  return { root, nodes, problems };
}
