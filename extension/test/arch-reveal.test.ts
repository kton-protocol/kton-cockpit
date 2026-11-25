// open@1 for the architecture view (G1): which targets are ours, what is shown (exactly the checked member), and
// every refusal: a package that is not admitted, a name that is not a member, a path, two kinds at once.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { archTargetOf, revealText } from "../src/arch/reveal.js";
import { loadPackages } from "../src/packages/model.js";
import { assertUiListing } from "../src/packages/listing.js";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import type { Transport } from "../src/transport/port.js";
import { listed, PKGS, reader } from "./pkg-helpers.js";

const kwt = () => listed(join(PKGS, "kton-web-test"), "kton-web-test", "test");
async function world() {
  const f = kwt();
  const listing = assertUiListing({ packages: [f.pkg, { name: "gone", package: `sha256:${"9".repeat(64)}`, revision: `sha256:${"8".repeat(64)}`, label: "1", dir: ".kton/packages/gone@1", allowed: false, ui: null, blocks: null, compositions: null, members: null }] });
  const loaded = await loadPackages(listing, reader(f));
  return { f, listing, loaded };
}

test("targets: the row's arch: form and the object forms are read; a target that is not ours is left alone", () => {
  assert.deepEqual(archTargetOf({ uri: "arch:composition/pkg/main" }), { kind: "composition", package: "pkg", name: "main" });
  assert.deepEqual(archTargetOf({ uri: "arch:query/pkg/other/deep" }), { kind: "query", package: "pkg", name: "other/deep" });
  assert.deepEqual(archTargetOf({ uri: "arch:package/pkg" }), { kind: "package", package: "pkg" });
  assert.deepEqual(archTargetOf({ uri: `arch:scope/sha256:${"a".repeat(64)}` }), { kind: "scope", name: `sha256:${"a".repeat(64)}` });
  assert.deepEqual(archTargetOf({ package: "pkg", block: "grid" }), { kind: "block", package: "pkg", name: "grid" });
  assert.deepEqual(archTargetOf({ package: "pkg" }), { kind: "package", package: "pkg" });
  assert.deepEqual(archTargetOf({ scope: "main" }), { kind: "scope", name: "main" });
  assert.equal(archTargetOf({ uri: "https://kton.dev/o/abc" }), undefined);
  assert.equal(archTargetOf({ hash: "sha256:x" }), undefined);
  assert.equal(archTargetOf({ source: {} }), undefined);
});

test("targets: an unknown kind, a missing package, two kinds at once, and a scope with a package are refused with a reason", () => {
  assert.match(String(archTargetOf({ uri: "arch:file/x" })), /not a target of this view/);
  assert.match(String(archTargetOf({ uri: "arch:composition/onlypackage" })), /needs a package and a name/);
  assert.match(String(archTargetOf({ block: "grid" })), /needs its package/);
  assert.match(String(archTargetOf({ package: "p", block: "a", query: "b" })), /one of block, query, not 2/);
  assert.match(String(archTargetOf({ package: "p", scope: "s" })), /no package/);
  assert.match(String(archTargetOf({ package: 3, block: "a" })), /package must be a name/);
  assert.match(String(archTargetOf({ package: "p", block: "" })), /block must be a name/);
});

test("reveal: a composition is shown as the checked member's own text, a block and a template as their declaration, a query as its text", async () => {
  const { f, loaded, listing } = await world();
  const comp = revealText({ kind: "composition", package: "kton-web-test", name: "test-shell" }, loaded, listing);
  assert.ok(typeof comp !== "string");
  assert.equal(comp.title, "kton-web-test/composition/test-shell");
  assert.equal(comp.text.trimEnd(), readFileSync(join(PKGS, "kton-web-test", "ui", "compositions", "test-shell.json"), "utf8").trimEnd());
  const block = revealText({ kind: "block", package: "kton-web-test", name: "probe" }, loaded, listing);
  assert.ok(typeof block !== "string" && JSON.parse(block.text).block === "probe" && block.language === "json");
  const tpl = Object.keys(loaded.packages["kton-web-test"]?.templates ?? {})[0];
  if (tpl) assert.ok(typeof revealText({ kind: "template", package: "kton-web-test", name: tpl }, loaded, listing) !== "string");
  const pkg = revealText({ kind: "package", package: "kton-web-test" }, loaded, listing);
  assert.ok(typeof pkg !== "string");
  const summary = JSON.parse(pkg.text) as { members: unknown[]; package: string };
  assert.equal(summary.package, "kton-web-test");
  assert.equal(summary.members.length, f.pkg.members.length);
});

test("reveal: not admitted, unknown, a path and a prototype name are all refused; nothing is read from a folder", async () => {
  const { loaded, listing } = await world();
  assert.match(String(revealText({ kind: "composition", package: "gone", name: "x" }, loaded, listing)), /gone is not admitted here/);
  assert.match(String(revealText({ kind: "composition", package: "../x", name: "y" }, loaded, listing)), /not admitted here/);
  assert.match(String(revealText({ kind: "composition", package: "kton-web-test", name: "../../etc/passwd" }, loaded, listing)), /has no composition/);
  assert.match(String(revealText({ kind: "block", package: "kton-web-test", name: "__proto__" }, loaded, listing)), /has no block/);
  assert.match(String(revealText({ kind: "query", package: "constructor", name: "x" }, loaded, listing)), /not admitted here/);
  assert.match(String(revealText({ kind: "template", package: "kton-web-test", name: "nope" }, loaded, listing)), /not a template/);
  assert.match(String(revealText({ kind: "scope", name: "main" }, loaded, listing)), /not shown/);
});

test("the area shows a reveal through the host's text view and records it as looked at; a refusal shows nothing", async () => {
  const f = kwt();
  const t = { uiList: async () => ({ ok: true, value: assertUiListing({ packages: [f.pkg] }) }), uiCat: async (p: string, h: string) => reader(f)(p, h), list: async () => ({ ok: true, value: { queries: [] } }) } as unknown as Transport;
  const shown: Array<[string, string, string]> = [];
  const ui = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [], info: () => undefined, error: () => undefined, log: () => undefined, openText: async (a: string, b: string, c: string) => (shown.push([a, b, c]), `Opened ${a} (read-only)`) } as CompositionUi;
  const path: ActPath = { act: async () => "failed", open: async () => "x", identityName: () => "p" };
  const area = new PackagesArea(t, ui, path);
  assert.match(await area.revealArch({ kind: "block", package: "kton-web-test", name: "probe" }), /^not opened: the packages are not read yet/);
  await area.refresh();
  const refs: string[] = [];
  assert.match(await area.revealArch({ kind: "block", package: "kton-web-test", name: "probe" }, (r) => refs.push(r)), /^Opened kton-web-test\/block\/probe/);
  assert.deepEqual(refs, ["kton-decl:kton-web-test/block/probe"]);
  assert.equal(shown.length, 1);
  assert.match(await area.revealArch({ kind: "block", package: "kton-web-test", name: "missing" }, (r) => refs.push(r)), /^not opened: kton-web-test has no block missing/);
  assert.equal(shown.length, 1);
  assert.equal(refs.length, 1);
  assert.match(await area.revealArch({ kind: "scope", name: "main" }), /^not opened/);
});
