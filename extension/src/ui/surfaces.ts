// Surfaces: the switch changes which areas the views show, in the same window. Surfaces are the group nodes of the session
// module's control tree, read through the cockpit (`session tree`, serve `session/tree`): not claims, and never a file of the
// workgroup tool. A cockpit without the tree, or a tree of only the root, has no surfaces: the switch is hidden and the views show everything
// (what this window cannot see does not exist here). A surface's sessions are the session nodes below its group; the Sessions
// tree shows those, and opens one through its own path.

import type { Outcome, Transport } from "../transport/port.js";
import { SESSION_TREE_UNAVAILABLE } from "../transport/port.js";
import type { SessionTree, TreeHeld } from "../transport/setup.js";

export interface Surface {
  /** The group node's id. */
  readonly name: string;
  /** The group node's label (what the switch shows). */
  readonly label: string;
  /** Areas of the node's attrs.areas (a list of strings; other types are ignored). Empty: the surface filters nothing. */
  readonly areas: readonly string[];
  /** The session names of the session nodes below the group (at any depth), in tree order. */
  readonly sessions: readonly string[];
}

/** What holds a session, for the Sessions tree's description (read only). */
export interface SessionHold {
  readonly by?: string;
  readonly state: "held" | "below";
  readonly node?: string;
}

/** Where the surfaces come from: undefined (or none) means there are none to switch between. */
export interface SurfaceSource {
  surfaces(): Promise<readonly Surface[] | undefined>;
  /** session name → what holds it, as of the last read of surfaces(). */
  held?(): ReadonlyMap<string, SessionHold>;
  /** session name → its folder (an absolute path), as of the last read of surfaces(): Open in a tab opens the folder's window at the click */
  dirs?(): ReadonlyMap<string, string>;
  /** session name → the label of the surface it is under (its nearest group but the root), as of the last read */
  surfaceOf?(): ReadonlyMap<string, string>;
  /** session name → the machine its node names, as of the last read */
  machines?(): ReadonlyMap<string, string>;
}

/** A source with none: the switch is hidden and the views show everything. */
export const noSurfaces: SurfaceSource = { surfaces: async () => undefined };

export const ALL = "all";

/** The areas of a node's attrs: the strings of attrs.areas when it is a list; anything else is ignored. */
export function areasOfAttrs(attrs: Readonly<Record<string, unknown>> | undefined): string[] {
  const a = attrs?.["areas"];
  return Array.isArray(a) ? [...new Set(a.filter((x): x is string => typeof x === "string" && x.trim() !== "").map((x) => x.trim()))] : [];
}

const holdOf = (h: TreeHeld): SessionHold => ({ state: h.state, ...(h.by ? { by: h.by } : {}), ...(h.node ? { node: h.node } : {}) });

/** The surfaces and the held sessions of a tree: each group node but the root is a surface; a tree of only the root has none. */
export function surfacesOfTree(tree: SessionTree): { surfaces: Surface[]; held: Map<string, SessionHold>; dirs: Map<string, string>; surfaceOf: Map<string, string>; machines: Map<string, string> } {
  const kids = new Map<string, string[]>();
  for (const n of tree.nodes) if (n.parent !== undefined) kids.set(n.parent, [...(kids.get(n.parent) ?? []), n.node]);
  const byNode = new Map(tree.nodes.map((n) => [n.node, n]));
  const below = (node: string, out: string[] = []): string[] => {
    for (const k of kids.get(node) ?? []) {
      const n = byNode.get(k);
      if (!n) continue;
      if (n.kind === "session" && n.session) out.push(n.session);
      else if (n.kind === "group") below(k, out);
    }
    return out;
  };
  const held = new Map<string, SessionHold>();
  for (const n of tree.nodes) if (n.kind === "session" && n.session && n.held) held.set(n.session, holdOf(n.held));
  const dirs = new Map<string, string>();
  for (const n of tree.nodes) if (n.kind === "session" && n.session && n.dir?.startsWith("/")) dirs.set(n.session, n.dir);
  const surfaces = tree.nodes
    .filter((n) => n.kind === "group" && n.node !== tree.root)
    .map((n): Surface => ({ name: n.node, label: n.label, areas: areasOfAttrs(n.attrs), sessions: below(n.node) }));
  // a session's surface: its nearest group above it that is not the root
  const surfaceOf = new Map<string, string>();
  const machines = new Map<string, string>();
  for (const n of tree.nodes) {
    if (n.kind !== "session" || !n.session) continue;
    if (n.machine) machines.set(n.session, n.machine);
    // a session node may name its surface itself (attrs.surface): that wins over the group above it
    const own = n.attrs?.["surface"];
    if (typeof own === "string" && own.trim()) {
      surfaceOf.set(n.session, own.trim());
      continue;
    }
    for (let p = n.parent, i = 0; p !== undefined && i < tree.nodes.length; i++) {
      const g = byNode.get(p);
      if (!g || p === tree.root) break;
      if (g.kind === "group") {
        surfaceOf.set(n.session, g.label);
        break;
      }
      p = g.parent;
    }
  }
  return { surfaces, held, dirs, surfaceOf, machines };
}

/** The surface source of the window: the transport's session tree, read each time the workbench asks; problems go to `log`. */
export class TreeSurfaces implements SurfaceSource {
  private absent = false;
  private last: readonly Surface[] | undefined;
  private heldNow = new Map<string, SessionHold>();
  private dirsNow = new Map<string, string>();
  private surfaceOfNow = new Map<string, string>();
  private machinesNow = new Map<string, string>();
  private problems = "";
  constructor(
    private readonly t: () => Pick<Transport, "sessionTree">,
    private readonly log: (line: string) => void,
  ) {}
  async surfaces(): Promise<readonly Surface[] | undefined> {
    const t = this.t();
    // a cockpit without the tree is asked once: after its refusal the window has no surfaces
    if (this.absent || !t.sessionTree) return undefined;
    let out: Outcome<SessionTree>;
    try {
      out = await t.sessionTree();
    } catch (e) {
      // a read that failed (not a refusal) keeps what the last read gave; the next poll asks again
      this.log(`surfaces: the session tree could not be read: ${e instanceof Error ? e.message : String(e)}`);
      return this.last;
    }
    if (!out.ok) {
      if (out.refusal.code === SESSION_TREE_UNAVAILABLE) this.absent = true;
      else this.log(`surfaces: the session tree was refused: ${out.refusal.reason}`);
      this.heldNow = new Map();
      this.dirsNow = new Map();
      this.surfaceOfNow = new Map();
      this.machinesNow = new Map();
      this.last = undefined;
      return undefined;
    }
    const now = out.value.problems.map((p) => `${p.node}: ${p.reason}`).join("\n");
    if (now !== this.problems) {
      this.problems = now;
      for (const p of out.value.problems) this.log(`surfaces: session tree ignores ${p.node || "a node"}: ${p.reason}`);
    }
    const { surfaces, held, dirs, surfaceOf, machines } = surfacesOfTree(out.value);
    this.heldNow = held;
    this.dirsNow = dirs;
    this.surfaceOfNow = surfaceOf;
    this.machinesNow = machines;
    this.last = surfaces;
    return surfaces;
  }
  held(): ReadonlyMap<string, SessionHold> {
    return this.heldNow;
  }
  dirs(): ReadonlyMap<string, string> {
    return this.dirsNow;
  }
  surfaceOf(): ReadonlyMap<string, string> {
    return this.surfaceOfNow;
  }
  machines(): ReadonlyMap<string, string> {
    return this.machinesNow;
  }
}

/** The areas a surface shows; undefined = everything (the "all" view, or a surface with no areas). */
export function surfaceAreas(surface: Surface | undefined): Set<string> | undefined {
  if (!surface || surface.areas.length === 0) return undefined;
  return new Set(surface.areas);
}

/** The text of a take in a Sessions row's description: "taken by <who>", "taken by you" when it is this window's person, "taken" without a name. */
export function holdText(h: SessionHold, isMe: (by: string) => boolean = () => false): string {
  return h.by ? (isMe(h.by) ? "taken by you" : `taken by ${h.by}`) : "taken";
}

/**
 * What a take means, as the session module enforces it (cockpit recorder/sessionmod: Host.Flush keeps a session's wakes while
 * takenBy says it is held; the kept wakes go as context into the person's next prompt in it; the person's own wake types as before; release flushes the kept wakes).
 */
export const HOLD_MEANING = "Automatic wakes are kept for it: they arrive with the next prompt typed in it, or after the release when it runs idle.";
