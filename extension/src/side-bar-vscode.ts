// The VS Code side of the side-bar trees: SLOT_COUNT views declared in package.json (ktonWorkbench.tree1..6, in the
// kton workbench container), shown with a context key when a composition holds the slot. Thin on purpose: the model
// and the behaviour are in side-bar.ts.
import * as vscode from "vscode";
import { ACT_SLOTS, SLOT_COUNT, VIEW_ID, type SideBarPort, type SlotView } from "./side-bar.js";
import type { TreeNode } from "./ui/host.js";
import type { Workbench } from "./ui/controller.js";

class SlotTree implements vscode.TreeDataProvider<TreeNode> {
  private nodes: readonly TreeNode[] = [];
  private shown = "";
  private readonly changed = new vscode.EventEmitter<void>();
  readonly onDidChangeTreeData = this.changed.event;
  set(nodes: readonly TreeNode[]): void {
    // an unchanged tree is not redrawn: a redraw between mouse-down and mouse-up loses the click
    const next = JSON.stringify(nodes);
    if (next === this.shown) return;
    this.shown = next;
    this.nodes = nodes;
    this.changed.fire();
  }
  getChildren(n?: TreeNode): TreeNode[] {
    return [...(n ? (n.children ?? []) : this.nodes)];
  }
  getTreeItem(n: TreeNode): vscode.TreeItem {
    const it = new vscode.TreeItem(n.label, n.children?.length ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.None);
    // an id that holds across refreshes (the row's key, else its label): expansion and selection stay
    it.id = n.id;
    if (n.description !== undefined) it.description = n.description;
    if (n.tooltip !== undefined) it.tooltip = n.tooltip;
    if (n.contextValue !== undefined) it.contextValue = n.contextValue;
    return it;
  }
}

/** `slotN:...` → N-1 */
const slotOf = (id: string): number => Number(/^slot(\d+):/.exec(id)?.[1] ?? -1);

export class VsSideBar implements SideBarPort {
  private readonly trees = Array.from({ length: SLOT_COUNT }, () => new SlotTree());
  private readonly views: vscode.TreeView<TreeNode>[];
  private held: boolean[] = Array.from({ length: SLOT_COUNT }, () => false);

  constructor(ctx: vscode.ExtensionContext, wb: () => Workbench | undefined) {
    this.views = this.trees.map((t, i) => {
      const v = vscode.window.createTreeView(VIEW_ID(i), { treeDataProvider: t });
      v.onDidChangeVisibility((e) => wb()?.treeVisible(i, e.visible));
      return v;
    });
    ctx.subscriptions.push(...this.views);
    // a row's inline acts: the nth act of the tree's use (a command's title is fixed in package.json, the tooltip names the act)
    for (let a = 0; a < ACT_SLOTS; a++) ctx.subscriptions.push(vscode.commands.registerCommand(`ktonWorkbench.treeAct${a}`, (n?: TreeNode) => (n ? wb()?.treeAct(slotOf(n.id), n.id, a) : undefined)));
    for (let i = 0; i < SLOT_COUNT; i++) ctx.subscriptions.push(vscode.commands.registerCommand(`ktonWorkbench.treeRefresh${i + 1}`, () => wb()?.treeRefresh(i)));
  }

  show(slots: ReadonlyArray<SlotView | undefined>): void {
    slots.forEach((s, i) => {
      const view = this.views[i] as vscode.TreeView<TreeNode>;
      if (!!s !== this.held[i]) {
        this.held[i] = !!s;
        void vscode.commands.executeCommand("setContext", `kton.tree${i + 1}`, !!s);
      }
      this.trees[i]?.set(s?.nodes ?? []);
      if (s) view.title = s.title;
      // no badge when the count is 0
      view.badge = s?.badge ? { value: s.badge.value, tooltip: s.badge.tooltip } : undefined;
    });
  }
}
