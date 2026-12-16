// The redraw guard (src/ui/redraw-guard.ts): a tree set again fires nothing when no row would look different, the changed
// rows alone when the shape holds (as the elements the view already holds), and the whole tree otherwise.
import { test } from "node:test";
import assert from "node:assert/strict";
import { TreeRedraw, rowSignature, shapeSignature } from "../src/ui/redraw-guard.js";
import type { TreeNode } from "../src/ui/host.js";

const tree = (o: { desc?: string; childLabel?: string; collapsed?: boolean; args?: string[] } = {}): TreeNode[] => [
  { id: "g", label: "Group", description: o.desc ?? "2", ...(o.collapsed ? { collapsed: true } : {}), children: [
    { id: "g/a", label: o.childLabel ?? "a", tooltip: "row a", contextValue: "acts", command: { id: "open", args: o.args ?? ["a"] } },
    { id: "g/b", label: "b", icon: "mail" },
  ] },
  { id: "x", label: "Other" },
];

test("the first set draws the whole tree; an equal set draws nothing and is counted", () => {
  const r = new TreeRedraw();
  assert.equal(r.set(tree()).kind, "all");
  assert.equal(r.set(tree()).kind, "none");
  assert.equal(r.set(tree()).kind, "none");
  assert.equal(r.skipped, 2);
});

test("the same rows built in another key order are equal", () => {
  const r = new TreeRedraw();
  r.set([{ id: "a", label: "A", description: "d", tooltip: "t" }]);
  assert.equal(r.set([{ tooltip: "t", description: "d", label: "A", id: "a" }]).kind, "none");
  assert.equal(rowSignature({ id: "a", label: "A", icon: "x" }), rowSignature({ icon: "x", label: "A", id: "a" }));
});

test("a changed row alone is fired, as the element the view holds, which now shows the new node", () => {
  const r = new TreeRedraw();
  r.set(tree());
  const [g] = r.children();
  const [a] = r.children(g);
  const out = r.set(tree({ childLabel: "a2" }));
  assert.equal(out.kind, "rows");
  assert.deepEqual(out.kind === "rows" ? out.elements : [], [a], "the same object");
  assert.equal(r.node(a as TreeNode).label, "a2");
  assert.equal(a?.label, "a2", "the element is updated in place");
  assert.equal(r.children()[0], g, "the other elements stay");
  // a parent's description: the parent alone
  const p = r.set(tree({ childLabel: "a2", desc: "3" }));
  assert.deepEqual(p.kind === "rows" ? p.elements.map((e) => e.id) : p.kind, ["g"]);
  // a click's arguments are part of the row
  const c = r.set(tree({ childLabel: "a2", desc: "3", args: ["a", "x"] }));
  assert.deepEqual(c.kind === "rows" ? c.elements.map((e) => e.id) : c.kind, ["g/a"]);
});

test("another shape draws the whole tree: a row more or less, another order, another folding", () => {
  const r = new TreeRedraw();
  r.set(tree());
  assert.equal(r.set([...tree(), { id: "y", label: "Y" }]).kind, "all");
  assert.equal(r.set(tree()).kind, "all");
  assert.equal(r.set([...tree()].reverse()).kind, "all");
  r.set(tree());
  assert.equal(r.set(tree({ collapsed: true })).kind, "all");
  assert.notEqual(shapeSignature(tree()), shapeSignature(tree({ collapsed: true })));
  assert.equal(shapeSignature(tree()), shapeSignature(tree({ childLabel: "z" })));
});

test("an id that goes and comes back is a new element; the others keep theirs across a whole redraw", () => {
  const r = new TreeRedraw();
  r.set(tree());
  const x = r.children()[1];
  const g = r.children()[0];
  r.set([tree()[0] as TreeNode]);
  r.set(tree());
  assert.notEqual(r.children()[1], x);
  assert.equal(r.children()[0], g);
});

test("ids that repeat: no stable elements, the nodes as they are, and every change draws the whole tree", () => {
  const r = new TreeRedraw();
  const twice: TreeNode[] = [{ id: "a", label: "one" }, { id: "a", label: "two" }];
  assert.equal(r.set(twice).kind, "all");
  assert.deepEqual(r.children().map((n) => n.label), ["one", "two"]);
  assert.equal(r.set([{ id: "a", label: "one" }, { id: "a", label: "three" }]).kind, "all");
  assert.equal(r.set([{ id: "a", label: "one" }, { id: "a", label: "three" }]).kind, "none");
});

test("an empty tree set again draws nothing", () => {
  const r = new TreeRedraw();
  assert.equal(r.set([]).kind, "all");
  assert.equal(r.set([]).kind, "none");
  assert.deepEqual(r.children(), []);
});
