// What a tree view redraws when its rows are set again. VS Code re-renders every row of a view on a full refresh
// (onDidChangeTreeData with no element), and a click or an inline button pressed while that happens is lost. So a tree
// provider hands its nodes to a TreeRedraw on each refresh and fires only what it answers:
//   - nothing, when every row would look the same (same labels, descriptions, tooltips, icons, menus, clicks, order);
//   - the changed rows alone, when the tree keeps its shape (the same ids under the same parents, folded the same way):
//     the other rows are not touched;
//   - the whole tree otherwise.
// The provider's elements are stable per id (the same object across refreshes), which a per-row fire needs; each one is
// updated in place to the node it stands for now. No vscode import: the providers in extension.ts and side-bar-vscode.ts
// wrap it, the unit tests drive it directly. A view's badge, title and description are not rows and never pass here.
import type { TreeNode } from "./host.js";

/** What to fire after set(): nothing, the whole tree (fire()), or these elements (fire(elements)). */
export type Redraw = { readonly kind: "none" } | { readonly kind: "all" } | { readonly kind: "rows"; readonly elements: readonly TreeNode[] };

type Mutable<T> = { -readonly [K in keyof T]: T[K] };

const folded = (n: TreeNode): string => (n.children && n.children.length ? (n.collapsed ? "c" : "e") : "n");

/** How one row looks and acts, without its children (a fixed field order: two nodes built in another key order are the same row). */
export function rowSignature(n: TreeNode): string {
  return JSON.stringify([n.label, n.description ?? null, n.tooltip ?? null, n.icon ?? null, n.contextValue ?? null, n.accessibilityLabel ?? null, n.disabled ?? false, n.command ? [n.command.id, n.command.args] : null]);
}

/** The tree's shape: the ids in order under each parent, and how each is folded. */
export function shapeSignature(nodes: readonly TreeNode[]): string {
  const walk = (ns: readonly TreeNode[]): unknown[] => ns.map((n) => [n.id, folded(n), walk(n.children ?? [])]);
  return JSON.stringify(walk(nodes));
}

export class TreeRedraw {
  private roots: readonly TreeNode[] = [];
  private shape: string | undefined;
  /** the shape and every row in order: equal means nothing shown changes */
  private whole: string | undefined;
  private readonly rows = new Map<string, string>();
  private readonly now = new Map<string, TreeNode>();
  private readonly elements = new Map<string, Mutable<TreeNode>>();
  /** ids repeat in this tree: no stable elements, the nodes are handed out as they are */
  private repeats = false;
  /** sets that changed nothing shown (no fire) */
  skipped = 0;

  set(nodes: readonly TreeNode[]): Redraw {
    const shape = shapeSignature(nodes);
    const rows = new Map<string, string>();
    const now = new Map<string, TreeNode>();
    const all: string[] = [];
    let repeats = false;
    const walk = (ns: readonly TreeNode[]): void => {
      for (const n of ns) {
        if (now.has(n.id)) repeats = true;
        const sig = rowSignature(n);
        now.set(n.id, n);
        rows.set(n.id, sig);
        all.push(sig);
        walk(n.children ?? []);
      }
    };
    walk(nodes);
    const whole = `${shape}\n${all.join("\n")}`;
    if (whole === this.whole) {
      // nothing shown changes; keep the newest nodes, no fire
      this.adopt(nodes, now, rows, repeats);
      this.skipped++;
      return { kind: "none" };
    }
    const sameShape = this.whole !== undefined && shape === this.shape && !repeats && !this.repeats;
    const changed = sameShape ? [...rows].filter(([id, sig]) => this.rows.get(id) !== sig).map(([id]) => id) : [];
    this.shape = shape;
    this.whole = whole;
    this.adopt(nodes, now, rows, repeats);
    return sameShape ? { kind: "rows", elements: changed.map((id) => this.elements.get(id) as TreeNode) } : { kind: "all" };
  }

  private adopt(nodes: readonly TreeNode[], now: Map<string, TreeNode>, rows: Map<string, string>, repeats: boolean): void {
    this.roots = nodes;
    this.repeats = repeats;
    this.rows.clear();
    for (const [k, v] of rows) this.rows.set(k, v);
    this.now.clear();
    for (const [k, v] of now) this.now.set(k, v);
    if (repeats) {
      this.elements.clear();
      return;
    }
    // each id keeps its element; a gone id loses it (it comes back as a new one)
    for (const id of [...this.elements.keys()]) if (!now.has(id)) this.elements.delete(id);
    for (const [id, n] of now) {
      const el = this.elements.get(id);
      if (!el) {
        this.elements.set(id, { ...n });
        continue;
      }
      for (const k of Object.keys(el)) delete (el as Record<string, unknown>)[k];
      Object.assign(el, n);
    }
  }

  /** The elements under an element (none: the roots), as the provider's getChildren gives them. */
  children(n?: TreeNode): TreeNode[] {
    const list = n ? (this.repeats ? n.children : this.now.get(n.id)?.children) ?? [] : this.roots;
    return this.repeats ? [...list] : list.map((c) => this.elements.get(c.id) ?? c);
  }

  /** The node an element shows now (the provider's getTreeItem draws this). */
  node(n: TreeNode): TreeNode {
    return this.repeats ? n : (this.now.get(n.id) ?? n);
  }
}
