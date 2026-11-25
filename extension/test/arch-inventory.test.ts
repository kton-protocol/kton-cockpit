// The architecture view's derivation (src/arch/inventory.ts): counts, uses and used-by, the wiring tree, package edges,
// and the visibility rule (a package that is not admitted, or refused, contributes nothing but its row).
import { test } from "node:test";
import assert from "node:assert/strict";
import { deriveInventory, MAX_DEPTH } from "../src/arch/inventory.js";
import type { Control, Loaded, MirrorPackage, SlotEntry } from "../src/packages/model.js";
import type { UiListing, UiPackage } from "../src/packages/listing.js";
import type { QueryInfo, TemplateInfo } from "../src/transport/port.js";

const H = (c: string) => `sha256:${c.repeat(64)}`;
const pin = { viewer: "kton-web/table", at: "x@1", tree: H("1") };

function pkg(name: string, over: Partial<MirrorPackage> = {}): MirrorPackage {
  return { name, id: H("a"), revision: H("b"), blocks: {}, compositions: {}, queries: {}, content: {}, controls: {}, templates: {}, viewers: {}, leaves: {}, ...over };
}
function row(name: string, over: Partial<UiPackage> = {}): UiPackage {
  return { name, package: `sha256:${name.length.toString(16).repeat(64)}`, revision: H("b"), label: "1", dir: `.kton/packages/${name}@1`, allowed: true, ui: [], blocks: [], compositions: [], refused: [], members: [], ...over };
}
const control = (package_: string, name: string, template: string, kind: "decision" | "record" = "decision"): Control => ({ package: package_, name, template, kind });

function fixture() {
  const alpha = pkg("alpha", {
    blocks: { grid: { decl: { block: "grid", viewer: pin, requires: ["query@1"], accepts: { source: "literal" }, options: { label: "literal" }, emits: { pick: "literal" } }, hash: H("2") } },
    compositions: {
      main: {
        hash: H("3"),
        text: "",
        decl: {
          composition: "main", kind: "view", subject: { kind: "claim", type: "note" }, params: ["scope"], vars: { picked: { type: "literal" } },
          layout: { type: "tabs" },
          parts: [
            { id: "top", heading: "Top", blocks: [{ id: "list", use: "grid", query: "items", options: { label: "var.picked" }, emits: { pick: "picked" }, acts: [{ intent: "sign", label: "Approve", control: "approve" }] }], parts: [{ id: "deep", blocks: [{ id: "x", use: { package: "beta", block: "card" } }] }] },
            { id: "side", composition: { package: "beta", composition: "inner" } },
          ],
        },
      },
    },
    queries: { items: { path: "queries/items.rq", hash: H("4"), text: "SELECT * {}" } },
    templates: { note: { decl: {} } },
  });
  const beta = pkg("beta", {
    blocks: { card: { decl: { block: "card", viewer: { ...pin, viewer: "card" }, requires: ["open@1"] }, hash: H("5") } },
    compositions: { inner: { hash: H("6"), text: "", decl: { composition: "inner", kind: "view", subject: { kind: "scope" }, parts: [{ id: "p", blocks: [{ id: "c", use: "card" }] }] } } },
  });
  const entries = [{ file: "ui/main.json", slot: "activity", label: "Main", composition: "main", package: "alpha", revision: H("b") } as SlotEntry];
  const loaded: Loaded = {
    packages: { alpha, beta },
    entries,
    controls: new Map([["alpha/approve", control("alpha", "approve", "note")]]),
    refusals: [],
    notAdmitted: ["gamma"],
    byHash: new Map(),
  };
  const listing: UiListing = {
    packages: [
      row("alpha", { members: [{ role: "block", name: "grid", hash: H("2") }, { role: "query", name: "items", hash: H("4") }], requires: [{ package: "beta", why: "cards" }], references: [{ where: "main/top/deep", what: "block", name: "card", package: "beta" }, { where: "main/side", what: "composition", name: "inner", package: "beta" }], source: { commit: "c".repeat(40) } }),
      row("beta", { references: [] }),
      row("gamma", { allowed: false }),
      row("hostile", { refused: [{ file: "", code: "package.check", reason: "seal broken" }] }),
    ],
  };
  const templates: TemplateInfo[] = [{ name: "note", target: "claim", predicate: "https://example.org/p/notes", package: "alpha", fields: { text: { type: "string", required: true }, kind: { type: "string", values: ["a", "b"] } }, signerRoles: ["https://example.org/role/r"] }, { name: "plain", fields: {} }];
  const queries: QueryInfo[] = [{ name: "items", parameters: [], package: "alpha" }, { name: "beta/other", parameters: ["X"] }];
  return { loaded, listing, templates, queries };
}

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

test("inventory: a package refused at load shows its load reasons and stays out of the counts", () => {
  const f = fixture();
  const loaded: Loaded = { ...f.loaded, packages: { alpha: f.loaded.packages["alpha"] as MirrorPackage }, refusals: [{ package: "beta", file: "ui/blocks/card.json", code: "viewer.pin", reason: "pin does not match" }] };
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
