// kton-review #776: a field a row no longer has (a description, a tooltip, a command) is gone from what the row
// draws after a same-shape refresh, through both getTreeItem's node() and the stable element itself.
import { test } from "node:test";
import assert from "node:assert/strict";
import { TreeRedraw } from "../src/ui/redraw-guard.js";
import type { TreeNode } from "../src/ui/host.js";

test("a field a row drops is not drawn from the stable element", () => {
  const r = new TreeRedraw();
  const before: TreeNode[] = [{ id: "a", label: "A", description: "old", tooltip: "t", command: { id: "x", args: [1] } }];
  r.set(before);
  const el = r.children()[0] as TreeNode;
  const red = r.set([{ id: "a", label: "A" }]);
  assert.equal(red.kind, "rows");
  const drawn = r.node(el);
  assert.equal(drawn.description, undefined);
  assert.equal(drawn.tooltip, undefined);
  assert.equal(drawn.command, undefined);
  assert.equal((el as TreeNode).description, undefined, "the element VS Code holds keeps no stale field");
});
