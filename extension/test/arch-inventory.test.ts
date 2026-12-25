// The architecture view's derivation (src/arch/inventory.ts): counts, uses and used-by, the wiring tree, package edges,
// and the visibility rule (a package that is not admitted, or refused, contributes nothing but its row).
import { test } from "node:test";
import assert from "node:assert/strict";
import { deriveInventory, MAX_DEPTH } from "../src/arch/inventory.js";
import type { Loaded, MirrorPackage } from "../src/packages/model.js";
import type { UiListing, UiPackage } from "../src/packages/listing.js";
import { fixture, H, pkg, row } from "./arch-fixture.js";

test("inventory: counts, kinds, parts and uses of a composition; nested parts count, a nested composition's parts do not", () => {
  const inv = deriveInventory(fixture());
  const main = inv.compositions.find((c) => c.key === "alpha/main");
  assert.ok(main);
  assert.deepEqual([main.kind, main.subject, main.layout, main.params, main.vars], ["view", "claim/note", "tabs", ["scope"], ["picked"]]);
  assert.equal(main.partCount, 3, "top, deep and side");
  assert.equal(main.useCount, 2);
  assert.deepEqual(main.openedFrom, ["activity (ui/main.json)"]);
  const inner = inv.compositions.find((c) => c.key === "beta/inner");
  assert.deepEqual(inner?.usedIn, ["alpha/main"]);
  assert.equal(inv.tiles.compositions, 2);
  assert.equal(inv.tiles.blocks, 2);
  assert.equal(inv.tiles.packages, 2);
});

test("inventory: the wiring tree names query, acts with their template, emits, var reads and the nested composition", () => {
  const main = deriveInventory(fixture()).compositions.find((c) => c.key === "alpha/main");
  const top = main?.tree[0];
  const use = top?.uses[0];
  assert.deepEqual(use?.query, { package: "alpha", name: "items" });
  assert.deepEqual(use?.emits, { pick: "picked" });
  assert.deepEqual(use?.reads, ["picked"]);
  assert.equal(use?.viewer, "table");
  assert.deepEqual(use?.acts[0], { intent: "sign", label: "Approve", control: { package: "alpha", name: "approve" }, template: "note", kind: "decision" });
  assert.deepEqual(top?.parts[0]?.uses[0]?.block, { package: "beta", name: "card" });
  assert.deepEqual(main?.tree[1]?.nested, { package: "beta", name: "inner" });
});

test("inventory: blocks carry their requirements and who uses them", () => {
  const inv = deriveInventory(fixture());
  const grid = inv.blocks.find((b) => b.key === "alpha/grid");
  assert.deepEqual([grid?.viewer, grid?.requires, grid?.options, grid?.accepts], ["table", ["query@1"], { label: "literal" }, { source: "literal" }]);
  assert.deepEqual(grid?.usedBy, [{ composition: "alpha/main", part: "top", use: "list" }]);
  const card = inv.blocks.find((b) => b.key === "beta/card");
  assert.equal(card?.usedBy.length, 2, "one use in alpha/main (top › deep) and one in beta/inner");
  assert.deepEqual(card?.usedBy.map((s) => s.part).sort(), ["p", "top › deep"]);
});

test("inventory: a template is joined to its controls and acts; its declared intent is carried only when listed", () => {
  const inv = deriveInventory(fixture());
  const note = inv.templates.find((t) => t.name === "note");
  assert.deepEqual(note?.controls.map((c) => c.name), ["approve"]);
  assert.deepEqual(note?.acts, [{ composition: "alpha/main", part: "top", use: "list", label: "Approve" }]);
  assert.deepEqual(note?.fields.map((f) => [f.name, f.required]), [["text", true], ["kind", false]]);
  assert.deepEqual(note?.signerRoles, ["https://example.org/role/r"]);
  const plain = inv.templates.find((t) => t.name === "plain");
  assert.ok(plain && plain.acts.length === 0 && !("signerRoles" in plain) && !("scopes" in plain));
});

test("inventory: queries are joined to the uses that name them, by package and plain name", () => {
  const inv = deriveInventory(fixture());
  assert.deepEqual(inv.queries.find((q) => q.name === "items")?.usedBy.map((s) => s.use), ["list"]);
  assert.equal(inv.queries.find((q) => q.name === "beta/other")?.package, "beta");
  assert.deepEqual(inv.queries.find((q) => q.name === "beta/other")?.parameters, ["X"]);
});

test("inventory: packages: uses and used-by from references, requires and references as separate edges, contents counted", () => {
  const inv = deriveInventory(fixture());
  const alpha = inv.packages.find((p) => p.name === "alpha");
  const beta = inv.packages.find((p) => p.name === "beta");
  assert.deepEqual(alpha?.counts, { compositions: 1, blocks: 1, templates: 1, queries: 1 });
  assert.deepEqual(alpha?.members, { block: 1, query: 1 });
  assert.deepEqual(alpha?.uses, ["beta"]);
  assert.deepEqual(beta?.usedBy, ["alpha"]);
  assert.deepEqual(alpha?.capabilities, ["query@1"]);
  assert.equal(alpha?.source?.commit, "c".repeat(40));
  assert.deepEqual(inv.edges.map((e) => [e.from, e.to, e.kind]), [["alpha", "beta", "requires"], ["alpha", "beta", "references"], ["alpha", "beta", "references"]]);
});

test("inventory: not admitted and refused packages are rows with their state and nothing else", () => {
  const inv = deriveInventory(fixture());
  const g = inv.packages.find((p) => p.name === "gamma");
  assert.equal(g?.state, "not admitted");
  assert.ok(g && !g.counts && !g.members && g.capabilities.length === 0 && g.source === null && g.requires === null);
  const h = inv.packages.find((p) => p.name === "hostile");
  assert.equal(h?.state, "refused");
  assert.equal(h?.refused[0]?.reason, "seal broken");
  assert.equal(inv.tiles.packages, 2, "only the admitted ones are counted");
  // and nothing of theirs is anywhere else
  assert.ok(![...inv.compositions, ...inv.blocks].some((x) => x.package === "gamma" || x.package === "hostile"));
});

test("inventory: the cockpit's listed templates and queries of a package this window refuses, or that is not admitted, are left out", () => {
  const f = fixture();
  const beta = f.listing.packages.find((p) => p.name === "beta") as UiPackage;
  const loaded: Loaded = { ...f.loaded, packages: { alpha: f.loaded.packages["alpha"] as MirrorPackage }, refusals: [{ package: "beta", revision: beta.revision, dir: beta.dir, atLoad: true, file: "ui/blocks/card.json", code: "viewer.pin", reason: "pin does not match" }] };
  const extra = {
    templates: [{ name: "beta/approves", package: "beta", fields: {} }, { name: "gamma/notes", fields: {} }, { name: "loose", package: "templates-only", fields: {} }],
    queries: [{ name: "rows", package: "beta", parameters: [] }, { name: "gamma/rows", parameters: [] }, { name: "templates-only/rows", parameters: [] }],
  };
  const input = { ...f, loaded, templates: [...f.templates, ...extra.templates], queries: [...f.queries, ...extra.queries] };
  const inv = deriveInventory(input);
  const names = [...inv.templates, ...inv.queries].map((x) => x.name);
  for (const n of ["beta/approves", "gamma/notes", "rows", "gamma/rows", "beta/other"]) assert.ok(!names.includes(n), n);
  for (const n of ["loose", "templates-only/rows", "items"]) assert.ok(names.includes(n), `${n}: nothing refused its package`);
  assert.equal(inv.tiles.templates, inv.templates.length);
  assert.ok(deriveInventory({ ...input, loaded: f.loaded }).templates.some((t) => t.name === "beta/approves"), "the same package, loaded: listed");
});

test("inventory: an older revision that is not admitted, beside the one in use, hides nothing of the package", () => {
  const f = fixture();
  const old = row("beta", { revision: H("e"), dir: ".kton/packages/beta@0", allowed: false });
  const input = { ...f, listing: { ...f.listing, packages: [old, ...f.listing.packages] } as UiListing, templates: [...f.templates, { name: "beta/approves", package: "beta", fields: {} }] };
  const inv = deriveInventory(input);
  assert.ok(inv.templates.some((t) => t.name === "beta/approves"));
  assert.ok(inv.queries.some((q) => q.name === "beta/other"));
});

test("inventory: a package refused at load shows its load reasons and stays out of the counts", () => {
  const f = fixture();
  const loaded: Loaded = { ...f.loaded, packages: { alpha: f.loaded.packages["alpha"] as MirrorPackage }, refusals: [{ package: "beta", revision: f.listing.packages.find((p) => p.name === "beta")?.revision ?? "", dir: f.listing.packages.find((p) => p.name === "beta")?.dir ?? "", atLoad: true, file: "ui/blocks/card.json", code: "viewer.pin", reason: "pin does not match" }] };
  const inv = deriveInventory({ ...f, loaded });
  const beta = inv.packages.find((p) => p.name === "beta");
  assert.equal(beta?.state, "refused");
  assert.deepEqual(beta?.refused, [{ file: "ui/blocks/card.json", code: "viewer.pin", reason: "pin does not match" }]);
  assert.equal(inv.tiles.packages, 1);
});

test("inventory: a requires naming a package id is drawn to the package's name; a listing from an older cockpit has no edges", () => {
  const f = fixture();
  const beta = f.listing.packages[1] as UiPackage;
  const { references: _r, ...alpha } = f.listing.packages[0] as UiPackage;
  const listing: UiListing = { packages: [{ ...alpha, requires: [{ package: beta.package }] }, beta] };
  const inv = deriveInventory({ ...f, listing });
  assert.deepEqual(inv.edges.map((e) => [e.to, e.kind]), [["beta", "requires"]]);
  const old = deriveInventory({ ...f, listing: { packages: [row("alpha"), row("beta")] } });
  assert.equal(old.edges.length, 0);
  assert.equal(old.packages[0]?.source, null, "unknown, not empty");
});

test("inventory: the wiring tree stops at the manifest's depth and says so", () => {
  const f = fixture();
  let part: Record<string, unknown> = { id: "leaf", blocks: [] };
  for (let i = MAX_DEPTH + 2; i > 0; i--) part = { id: `p${i}`, parts: [part] };
  const alpha = f.loaded.packages["alpha"] as MirrorPackage;
  const deep = pkg("alpha", { ...alpha, compositions: { main: { hash: H("3"), text: "", decl: { composition: "main", kind: "view", subject: { kind: "scope" }, parts: [part] } } } });
  const inv = deriveInventory({ ...f, loaded: { ...f.loaded, packages: { ...f.loaded.packages, alpha: deep } } });
  const main = inv.compositions.find((c) => c.key === "alpha/main");
  let n = 0;
  for (let p = main?.tree[0]; p; p = p.parts[0]) n++;
  assert.equal(n, MAX_DEPTH);
  assert.equal(main?.truncated, true);
});

test("inventory: what an admitted package declares is listed even when the cockpit lists none, so the tab, the head and a package's contents count the same", () => {
  const inv = deriveInventory({ ...fixture(), templates: [], queries: [] });
  assert.deepEqual(inv.templates.map((t) => [t.name, t.package, t.listed]), [["note", "alpha", false]]);
  assert.deepEqual(inv.queries.map((q) => [q.name, q.package, q.listed]), [["items", "alpha", false]]);
  assert.equal(inv.tiles.templates, 1);
  const alpha = inv.packages.find((p) => p.name === "alpha");
  assert.deepEqual([alpha?.counts?.templates, alpha?.counts?.queries], [inv.templates.length, inv.queries.length]);
  // a template or query the cockpit lists is not listed twice
  const both = deriveInventory(fixture());
  assert.equal(both.templates.filter((t) => t.name === "note").length, 1);
  assert.equal(both.templates.find((t) => t.name === "note")?.listed, true);
  assert.equal(both.queries.filter((q) => q.name === "items").length, 1);
  // nothing of a package that is not admitted
  assert.ok(![...inv.templates, ...inv.queries].some((x) => x.package === "gamma" || x.package === "hostile"));
});
