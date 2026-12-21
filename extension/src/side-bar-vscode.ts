// The VS Code side of the side-bar trees: SLOT_COUNT views declared in package.json (ktonWorkbench.tree1..6, in the
// kton workbench container), shown with a context key when a composition holds the slot. Thin on purpose: the model
// and the behaviour are in side-bar.ts.
import * as vscode from "vscode";
import { ACTIONS_CMD, ATTACH_CMD, ROW_BUTTONS, SLOT_COUNT, type ButtonToken, VIEW_ID, type PickItem, type SideBarPort, type SlotView } from "./side-bar.js";
import type { TreeNode } from "./ui/host.js";
import { TreeRedraw, type Redraw } from "./ui/redraw-guard.js";
import type { Workbench } from "./ui/controller.js";

/** Fire what a TreeRedraw answered: nothing, the changed rows alone, or the whole tree. */
export function fireRedraw(changed: vscode.EventEmitter<TreeNode | TreeNode[] | undefined>, r: Redraw): void {
  if (r.kind === "all") changed.fire(undefined);
  else if (r.kind === "rows") changed.fire([...r.elements]);
}

class SlotTree implements vscode.TreeDataProvider<TreeNode> {
  private readonly redraw = new TreeRedraw();
  private readonly changed = new vscode.EventEmitter<TreeNode | TreeNode[] | undefined>();
  readonly onDidChangeTreeData = this.changed.event;
  set(nodes: readonly TreeNode[]): void {
    // a refresh redraws only what changed (src/ui/redraw-guard.ts): a redraw between mouse-down and mouse-up loses the click
    fireRedraw(this.changed, this.redraw.set(nodes));
  }
  getChildren(n?: TreeNode): TreeNode[] {
    return this.redraw.children(n);
  }
  getTreeItem(el: TreeNode): vscode.TreeItem {
    const n = this.redraw.node(el);
    const it = new vscode.TreeItem(n.label, n.children?.length ? (n.collapsed ? vscode.TreeItemCollapsibleState.Collapsed : vscode.TreeItemCollapsibleState.Expanded) : vscode.TreeItemCollapsibleState.None);
    // an id that holds across refreshes (the row's key, else its label): expansion and selection stay
    it.id = n.id;
    if (n.description !== undefined) it.description = n.description;
    if (n.tooltip !== undefined) it.tooltip = n.tooltip;
    if (n.contextValue !== undefined) it.contextValue = n.contextValue;
    if (n.icon === "warning") it.iconPath = new vscode.ThemeIcon("warning", new vscode.ThemeColor("list.warningForeground"));
    else if (n.icon) it.iconPath = new vscode.ThemeIcon(n.icon);
    if (n.accessibilityLabel !== undefined) it.accessibilityInformation = { label: n.accessibilityLabel };
    // a session row: a click (or Enter) attaches, or shows its tab
    if (n.command) it.command = { command: n.command.id, title: "Open in a terminal", arguments: [...n.command.args] };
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
    // a row's one `Actions…` (inline and in its context menu): a quick pick of the acts offered on the row
    ctx.subscriptions.push(vscode.commands.registerCommand(ACTIONS_CMD, (n?: TreeNode) => (n ? wb()?.treeActions(slotOf(n.id), n.id) : undefined)));
    // a session row: the click (its item command passes the node's id; the context menu passes the node) and one command per inline button
    const idOf = (n?: TreeNode | string): string | undefined => (typeof n === "string" ? n : n?.id);
    ctx.subscriptions.push(vscode.commands.registerCommand(ATTACH_CMD, (n?: TreeNode | string) => {
      const id = idOf(n);
      return id ? wb()?.treeClick(slotOf(id), id) : undefined;
    }));
    for (const [token, b] of Object.entries(ROW_BUTTONS) as Array<[ButtonToken, (typeof ROW_BUTTONS)[ButtonToken]]>) {
      ctx.subscriptions.push(vscode.commands.registerCommand(b.command, (n?: TreeNode | string) => {
        const id = idOf(n);
        return id ? wb()?.treeButton(slotOf(id), id, token) : undefined;
      }));
    }
    for (let i = 0; i < SLOT_COUNT; i++) ctx.subscriptions.push(vscode.commands.registerCommand(`ktonWorkbench.treeRefresh${i + 1}`, () => wb()?.treeRefresh(i)));
  }

  async pick(title: string, items: readonly PickItem[]): Promise<number | undefined> {
    const qp = items.map((it, i) => ({ ...it, i }));
    // Cancel is first in a confirm step, so the first item is active and Enter alone never runs the act
    const r = await vscode.window.showQuickPick(qp, { title, placeHolder: "Type to filter", matchOnDetail: true });
    return r?.i;
  }

  /** a conversation window: every slot view hidden and left so (src/sessions/chat-window.ts quietWindow) */
  private quiet = false;
  setQuiet(on: boolean): void {
    if (this.quiet === on) return;
    this.quiet = on;
    if (!on) return;
    this.sessionViews = "[]";
    void vscode.commands.executeCommand("setContext", "kton.sessionTrees", []);
    this.trees.forEach((t, i) => {
      this.held[i] = false;
      void vscode.commands.executeCommand("setContext", `kton.tree${i + 1}`, false);
      t.set([]);
    });
  }

  private sessionViews = "";
  show(slots: ReadonlyArray<SlotView | undefined>): void {
    if (this.quiet) return;
    // the views of session trees: their title has the Status button (package.json: view in kton.sessionTrees)
    const ids = slots.flatMap((s, i) => (s?.sessions ? [VIEW_ID(i)] : []));
    if (JSON.stringify(ids) !== this.sessionViews) {
      this.sessionViews = JSON.stringify(ids);
      void vscode.commands.executeCommand("setContext", "kton.sessionTrees", ids);
    }
    slots.forEach((s, i) => {
      const view = this.views[i] as vscode.TreeView<TreeNode>;
      if (!!s !== this.held[i]) {
        this.held[i] = !!s;
        void vscode.commands.executeCommand("setContext", `kton.tree${i + 1}`, !!s);
      }
      this.trees[i]?.set(s?.nodes ?? []);
      // the title and the description are set when they change only
      if (s && view.title !== s.title) view.title = s.title;
      if (view.description !== (s?.description ?? "")) view.description = s?.description ?? "";
      // never a badge on a slot tree: the one container badge is the Decisions view's (its count is the description above)
      if (view.badge !== undefined) view.badge = undefined;
    });
  }
}
