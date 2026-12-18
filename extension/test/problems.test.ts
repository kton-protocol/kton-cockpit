// The window's problems (D15 PR 1): the model, the status item's text, the pick's items and details, and each source through the real
// packages area: a refused package, a side-bar tree the planner refuses, a view that cannot be shown; each cleared when the condition ends.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { PROBLEMS_CAP, PROBLEMS_TOOLTIP, Problems, problemDetails, problemItem, problemsForSupport, problemsText } from "../src/problems.js";
import { SupportWriter, withProblems } from "../src/support/view-now.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import type { Transport } from "../src/transport/port.js";
import type { UiListing } from "../src/packages/listing.js";
import { listed, PKGS, reader, type Fixture } from "./pkg-helpers.js";

const R = (key: string, message: string, extra: Record<string, unknown> = {}) => ({ key, kind: "tree" as const, where: "p/c", message, ...extra });

test("model: a repeat of a key updates one entry (count, last time); the first time stays", () => {
  const p = new Problems();
  p.report(R("k", "Side-bar tree \"A\" not shown: why", { lines: ["l1"] }), 1000);
  p.report(R("k", "Side-bar tree \"A\" not shown: why", { lines: ["l2"] }), 5000);
  const [one, ...rest] = p.visible();
  assert.equal(rest.length, 0);
  assert.deepEqual([one?.count, one?.firstAt, one?.lastAt, one?.lines], [2, 1000, 5000, ["l2"]]);
});

test("model: clear removes it, and its hiding with it; the newest comes first; the cap drops the oldest", () => {
  const p = new Problems();
  p.report(R("a", "A"), 1);
  p.report(R("b", "B"), 2);
  assert.deepEqual(p.visible().map((x) => x.key), ["b", "a"]);
  p.hide("a");
  p.clear("a");
  p.report(R("a", "A"), 3);
  assert.deepEqual(p.visible().map((x) => x.key), ["a", "b"], "reported again after a clear: shown, not hidden");
  const q = new Problems();
  for (let i = 0; i < PROBLEMS_CAP + 5; i++) q.report(R(`k${i}`, `m${i}`), i);
  assert.equal(q.size, PROBLEMS_CAP);
  assert.equal(q.visible().some((x) => x.key === "k0"), false, "the oldest went");
});

test("model: hide until it changes: hidden is not counted; the same message stays hidden; another message shows it again", () => {
  const p = new Problems();
  p.report(R("k", "same"), 1);
  p.hide("k");
  assert.equal(p.size, 0);
  p.report(R("k", "same"), 2);
  assert.equal(p.size, 0, "a repeat of the same message stays hidden");
  assert.equal(p.visible().length, 0);
  p.report(R("k", "changed"), 3);
  assert.deepEqual(p.visible().map((x) => [x.message, x.count]), [["changed", 3]], "a changed message shows again, the count goes on");
  p.hide("nope");
});

test("model: sync clears the keys of a group that are not kept; a listener hears every change", () => {
  const p = new Problems();
  let heard = 0;
  const off = p.onChange(() => heard++);
  p.report(R("package:a", "A"), 1);
  p.report(R("package:b", "B"), 2);
  p.report(R("tree:x", "X"), 3);
  p.sync("package:", new Set(["package:a"]));
  assert.deepEqual(p.visible().map((x) => x.key).sort(), ["package:a", "tree:x"]);
  const n = heard;
  off();
  p.clear("tree:x");
  assert.equal(heard, n);
});

test("text: the item says N workbench problems, singular for one, nothing for none; the tooltip is the given one", () => {
  assert.equal(problemsText(0), "");
  assert.equal(problemsText(1), "$(warning) 1 workbench problem");
  assert.equal(problemsText(3), "$(warning) 3 workbench problems");
  assert.equal(PROBLEMS_TOOLTIP, "Things in this window that failed without showing it. Click to list them.");
});

test("pick: label is the message, description 'kind · where', detail 'since hh:mm · N times'; details carry the message, source, where, times, count and the log lines", () => {
  const p = new Problems();
  const t0 = new Date(2026, 11, 8, 14, 3, 9).getTime();
  p.report(R("k", 'Side-bar tree "Rail" not shown: tree: unknown field "x"', { where: "qa.nbs/surface-tree", lines: ["side bar: qa.nbs/surface-tree is not shown: tree: unknown field \"x\""] }), t0);
  p.report(R("k", 'Side-bar tree "Rail" not shown: tree: unknown field "x"', { where: "qa.nbs/surface-tree", lines: ["line b"] }), t0 + 60_000);
  const one = p.visible()[0] as NonNullable<ReturnType<Problems["visible"]>[number]>;
  assert.deepEqual(problemItem(one), { key: "k", label: 'Side-bar tree "Rail" not shown: tree: unknown field "x"', description: "tree · qa.nbs/surface-tree", detail: "since 14:03 · 2 times" });
  const d = problemDetails(one);
  assert.equal(d.split("\n")[0], one.message);
  for (const part of ["source: tree", "where: qa.nbs/surface-tree", `first: ${new Date(t0).toISOString()}`, `last: ${new Date(t0 + 60_000).toISOString()}`, "count: 2", "log:\n  line b"]) assert.ok(d.includes(part), part);
  p.report(R("j", "one"), t0);
  assert.equal(problemItem(p.visible().find((x) => x.key === "j") as never).detail, "since 14:03 · 1 time");
});

// ---- the sources, through the real area

function world(fixtures: () => Fixture[]) {
  const logs: string[] = [];
  const errors: string[] = [];
  const state = { fixtures };
  const t = {
    uiList: async () => ({ ok: true, value: { packages: state.fixtures().map((f) => f.pkg) } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(...state.fixtures())(pkg, h),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async () => ({ ok: true, value: { results: { head: { vars: [] }, results: { bindings: [] } } } }),
  } as unknown as Transport;
  const ui: CompositionUi = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [], info: () => undefined, error: (x) => errors.push(x), log: (l) => logs.push(l) };
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa" };
  const problems = new Problems();
  const area = new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  area.problems = problems;
  return { area, problems, logs, errors };
}
const good = (label = "1", edit?: (p: string, b: Buffer) => Buffer) => listed(join(PKGS, "hostile", "good"), "hostile-good", label, edit);

test("source: a package that is refused says 'Package <p> not loaded: <why>' (and is still logged), and goes when it loads", async () => {
  const f = good();
  const js = f.pkg.members.find((m) => m.name === "viewers/table/index.js");
  f.blobs.set(js?.hash as string, Buffer.from("export function mount(el) { el.textContent = 'tampered'; }"));
  let current = f;
  const w = world(() => [current]);
  await w.area.refresh();
  const [p] = w.problems.visible();
  assert.equal(w.problems.size, 1);
  assert.match(p?.message ?? "", /^Package hostile-good not loaded: .*viewers\/table\/index\.js changed after admission/);
  assert.deepEqual([p?.kind, p?.where], ["package", "hostile-good"]);
  assert.ok(w.logs.some((l) => /^package hostile-good refused: /.test(l)), "the log line stays");
  assert.match(p?.lines[0] ?? "", /^package hostile-good refused: /);
  current = good("2"); // the package installed again: its listing changes, the shell reads it
  await w.area.refresh();
  assert.equal(w.problems.size, 0, "it loads: no problem");
});

test("source: a side-bar tree the planner refuses says 'Side-bar tree \"<title>\" not shown: <why>', and goes when it places", async () => {
  const bad = (on: boolean) => listed(join(PKGS, "views", "qa.nbs"), "qa.nbs", "1", (p, b) => (p === "ui/compositions/surface-tree.json" && on ? Buffer.from(b.toString().replace('"bySurface"', '"future"')) : b));
  let fx = bad(true);
  const w = world(() => [fx]);
  await w.area.refresh();
  assert.deepEqual(await w.area.placedTrees(), []);
  const [p] = w.problems.visible();
  assert.match(p?.message ?? "", /^Side-bar tree "Surface sessions" not shown: .*unknown field "future"/);
  assert.deepEqual([p?.kind, p?.where], ["tree", "qa.nbs/surface-tree"]);
  assert.ok(w.logs.some((l) => /^side bar: qa\.nbs\/surface-tree is not shown: /.test(l)), "the log line stays");
  await w.area.placedTrees();
  assert.equal(w.problems.visible()[0]?.count, 2, "a repeat updates the one entry");
  fx = bad(false);
  await w.area.refresh();
  await w.area.placedTrees();
  assert.equal(w.problems.size, 0, "the tree places: no problem");
});

test("source: a view that cannot be shown says 'View \"<label>\" not shown: <why>' (and the toast stays), and goes when it opens", async () => {
  const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };
  let records = "../x";
  const fx = good();
  const w = world(() => {
    (fx.pkg as unknown as { ui: Array<Record<string, unknown>> }).ui = fx.pkg.ui.map((e) => ({ ...e, scopes: { records } }));
    return [fx];
  });
  await w.area.refresh();
  const key = `hostile-good/${w.area.loaded?.entries[0]?.file}`;
  assert.equal(await w.area.openSlot(key, SUBJECT), undefined);
  assert.match(w.errors.at(-1) ?? "", /cannot be shown: its scopes\.records "\.\.\/x" is not a scope label/);
  const [p] = w.problems.visible();
  assert.match(p?.message ?? "", /^View "Review" not shown: its scopes\.records "\.\.\/x" is not a scope label$/);
  assert.equal(p?.kind, "view");
  records = "qa.review";
  await w.area.refresh();
  assert.ok(await w.area.openSlot(key, SUBJECT));
  assert.equal(w.problems.size, 0, "the view opened: no problem");
});

test("source: a tree's problem goes when its package is gone (nothing is left to place), not only when it places", async () => {
  const bad = listed(join(PKGS, "views", "qa.nbs"), "qa.nbs", "1", (p, b) => (p === "ui/compositions/surface-tree.json" ? Buffer.from(b.toString().replace('"bySurface"', '"future"')) : b));
  let fixtures: Fixture[] = [bad];
  const w = world(() => fixtures);
  await w.area.refresh();
  await w.area.placedTrees();
  assert.equal(w.problems.size, 1);
  fixtures = [];
  await w.area.refresh();
  await w.area.placedTrees();
  assert.equal(w.problems.size, 0, "the package is gone: the tree has nothing to place and nothing to report");
});

test("source: a view's problem goes when its entry or package is gone", async () => {
  const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };
  const fx = good();
  (fx.pkg as unknown as { ui: Array<Record<string, unknown>> }).ui = fx.pkg.ui.map((e) => ({ ...e, scopes: { records: "../x" } }));
  let fixtures: Fixture[] = [fx];
  const w = world(() => fixtures);
  await w.area.refresh();
  assert.equal(await w.area.openSlot(`hostile-good/${w.area.loaded?.entries[0]?.file}`, SUBJECT), undefined);
  assert.equal(w.problems.size, 1);
  fixtures = [];
  await w.area.refresh();
  assert.equal(w.problems.size, 0, "the entry is gone: no problem");
});

test("source: an entry's record panel, a claims panel and the entry's own view keep their problem across a read of the same packages, and each is cleared by opening that panel", async () => {
  let current = good();
  const w = world(() => [current]);
  await w.area.refresh();
  const key = `hostile-good/${w.area.loaded?.entries[0]?.file}`;
  const refuse = (panel: string) => (w.area as unknown as { refuseView(p: string, where: string, label: string, why: string): void }).refuseView(panel, "hostile-good", "A view", "why");
  refuse(`composition:${key}#record`);
  refuse("composition:claims-x");
  refuse(`composition:${key}`);
  assert.equal(w.problems.size, 3);
  current = good("2"); // a new revision of the same entries: the packages are read again
  await w.area.refresh();
  assert.equal(w.problems.size, 3, "the entries are still there: the record, the claims and the entry's panel keep their problem");
  // opening a panel clears its own key, whichever key it was reported under
  const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };
  assert.ok(await w.area.openSlot(key, SUBJECT));
  assert.deepEqual(w.problems.visible().map((p) => p.key).sort(), ["view:composition:claims-x", `view:entry:${key}#record`].sort(), "the entry's own panel opened: only its problem went");
});

test("model: a healing problem shows after a second report, not before; a hidden one is not counted; a non-healing one shows at once", () => {
  const p = new Problems();
  p.report(R("h", "slow", { healing: true }), 1000);
  assert.equal(p.size, 0, "one report of a healing problem");
  p.report(R("h", "slow", { healing: true }), 2000);
  assert.equal(p.size, 1, "the second report");
  const q = new Problems();
  q.report(R("h", "slow", { healing: true }), 1000);
  assert.equal(q.size, 0);
  q.report(R("other", "now"), 1000 + 3_600_000);
  assert.equal(q.visible().map((x) => x.key).join(), "other", "time alone does not show it");
  const r = new Problems();
  r.report(R("h", "slow", { healing: true }), 0);
  assert.equal(r.size, 0);
  r.clear("h");
  r.report(R("h", "slow", { healing: true }), 5000);
  assert.equal(r.size, 0, "cleared, then a new first report: not shown again until it repeats");
});

test("support file: problems: {count, items} with each problem's kind, where and message; the file has them with no view, and with one", async () => {
  const p = new Problems();
  p.report(R("a", "A message", { where: "pkg/comp" }), 1);
  assert.deepEqual(problemsForSupport(p.visible()), { count: 1, items: [{ kind: "tree", where: "pkg/comp", message: "A message" }] });
  assert.deepEqual(problemsForSupport([]), { count: 0, items: [] });
  assert.deepEqual(withProblems(undefined, { count: 0, items: [] }, new Date(0)), { at: "1970-01-01T00:00:00.000Z", problems: { count: 0, items: [] } });
  assert.deepEqual(withProblems({ view: "v" }, { count: 0, items: [] }), { view: "v", problems: { count: 0, items: [] } });
  const written: string[] = [];
  const w = new SupportWriter(() => "/x", (_p, text) => written.push(text), 0);
  w.changed(() => withProblems(undefined, problemsForSupport(p.visible())));
  await new Promise((r) => setTimeout(r, 10));
  assert.match(written[0] ?? "", /"problems": \{\n\s+"count": 1,\n\s+"items": \[\n\s+\{\n\s+"kind": "tree",\n\s+"where": "pkg\/comp",\n\s+"message": "A message"/);
});

test("model: reports of one key within a read pass count once; two passes count twice; outside a pass each report counts", () => {
  const p = new Problems();
  p.beginPass("pkg");
  for (let i = 0; i < 3; i++) p.report(R("pkg", "refused"), 1000 + i);
  p.endPass("pkg");
  assert.equal(p.visible()[0]?.count, 1, "one read, three reports");
  p.beginPass("pkg");
  for (let i = 0; i < 3; i++) p.report(R("pkg", "refused"), 2000 + i);
  p.endPass("pkg");
  assert.equal(p.visible()[0]?.count, 2, "two reads");
  p.report(R("pkg", "refused"), 3000);
  assert.equal(p.visible()[0]?.count, 3, "a report outside a pass counts");
  assert.equal(p.visible()[0]?.firstAt, 1000);
});

test("model: a pass over one prefix does not swallow another's reports: two index polls during an open tree pass show the healing problem", () => {
  const p = new Problems();
  p.beginPass("tree:");
  const idx = R("index", "Index not answering: timed out", { healing: true });
  p.report(idx, 1);
  p.report(idx, 30_001);
  assert.deepEqual(p.visible().map((x) => x.key), ["index"]);
  p.report(R("tree:a", "x"), 2);
  p.report(R("tree:a", "x"), 3);
  assert.equal(p.visible().find((x) => x.key === "tree:a")?.count, 1, "the tree key counts once in its pass");
  p.endPass("tree:");
});

test("source: one packages read that refuses a package three times counts it once; the next read counts it twice", async () => {
  const bad = (label: string) => good(label, (path, b) => (/^viewers\/table\/index\.js$|\.json$/.test(path) ? Buffer.concat([b, Buffer.from(" ")]) : b));
  let current = bad("1");
  const w = world(() => [current]);
  // one read reports the refusal three times (a package refused for several files)
  const report = w.problems.report.bind(w.problems);
  w.problems.report = (r, now) => { for (let i = 0; i < 3; i++) report(r, now); };
  await w.area.refresh();
  assert.equal(w.problems.visible()[0]?.count, 1);
  current = bad("2");
  await w.area.refresh();
  assert.equal(w.problems.visible()[0]?.count, 2);
});

// ---- D8: one version per package name

const slotted = (label: string, edit?: (p: string, b: Buffer) => Buffer) => {
  const f = good(label, edit);
  const extra = ["home-tile", "review-view", "claim-check", "finding-source", "status-item"].map((slot) => ({ file: `ui/${slot}-${label}.json`, slot, label: `${slot} ${label}`, query: "q", when: { kind: "claim" } }));
  return { ...f, pkg: { ...f.pkg, ui: [...f.pkg.ui, ...extra] } } as Fixture;
};
const countBy = (l: { entries: ReadonlyArray<{ slot: string }> }, slot: string) => l.entries.filter((e) => e.slot === slot).length;

test("versions: two allowed versions of one name load ONE: its slot entries, packages and controls only; the problem names both; it clears when one is listed", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const one = slotted("1"), two = slotted("2");
  const both = await loadPackages({ packages: [one.pkg, two.pkg] } as UiListing, reader(one, two));
  const alone = await loadPackages({ packages: [two.pkg] } as UiListing, reader(two));
  for (const slot of ["home-tile", "review-view", "claim-check", "finding-source", "status-item"]) assert.ok(countBy(both, slot) > 0 && countBy(both, slot) === countBy(alone, slot), slot);
  assert.equal(both.entries.length, alone.entries.length, "the same entries as the kept version alone");
  assert.ok(both.entries.every((e) => e.revision === two.pkg.revision), "all from the kept (last listed) version");
  assert.deepEqual([...both.controls.keys()], [...alone.controls.keys()]);
  assert.deepEqual(both.versions, [{ name: "hostile-good", used: two.pkg.revision, others: [one.pkg.revision], dirs: [".kton/packages/hostile-good@1"] }]);
  assert.deepEqual(alone.versions, []);
  // a version the cockpit marks current is the one kept, wherever it is listed
  const marked = await loadPackages({ packages: [{ ...one.pkg, usable: true }, two.pkg] } as UiListing, reader(one, two));
  assert.ok(marked.entries.every((e) => e.revision === one.pkg.revision));
  // a refused newer version does not count: the older good one is the only allowed one
  const refused = await loadPackages({ packages: [one.pkg, { ...two.pkg, refused: [{ file: "x", code: "c", reason: "r" }] }] } as UiListing, reader(one, two));
  assert.deepEqual(refused.versions, []);
  assert.ok(refused.entries.every((e) => e.revision === one.pkg.revision));

  let current = [one, two];
  const w = world(() => current);
  await w.area.refresh();
  const p = w.problems.visible().find((x) => x.key === "package:hostile-good#versions");
  assert.equal(p?.kind, "package");
  const h8 = (r: string) => r.replace(/^sha256:/, "").slice(0, 8);
  assert.equal(p?.message, `Package hostile-good: using ${h8(two.pkg.revision)}, not ${h8(one.pkg.revision)} (2 versions installed; remove the older installs: .kton/packages/hostile-good@1 (delete each directory and commit))`);
  assert.equal(w.problems.size, 1);
  current = [two];
  await w.area.refresh();
  assert.equal(w.problems.size, 0, "one version listed: the problem is gone");
});

test("versions: the architecture view marks the other version's row 'installed, not loaded', and counts one package", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const one = slotted("1"), two = slotted("2");
  const listing = { packages: [one.pkg, two.pkg] } as UiListing;
  const loaded = await loadPackages(listing, reader(one, two));
  const inv = deriveInventory({ listing, loaded, templates: [], queries: [] });
  assert.deepEqual(inv.packages.map((p) => [p.revision === one.pkg.revision, p.state]), [[true, "installed, not loaded"], [false, "admitted"]]);
  assert.equal(inv.tiles.packages, 1);
});

test("versions: one revision installed in two places is one version: no problem, both rows admitted, one package, the entries of one install (kton-review F1)", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const two = slotted("2");
  const elsewhere = { ...two.pkg, dir: "/machine/hostile-good" };
  const listing = { packages: [elsewhere, two.pkg] } as UiListing;
  const loaded = await loadPackages(listing, reader(two));
  const alone = await loadPackages({ packages: [two.pkg] } as UiListing, reader(two));
  assert.deepEqual(loaded.versions, []);
  assert.equal(loaded.entries.length, alone.entries.length);
  const inv = deriveInventory({ listing, loaded, templates: [], queries: [] });
  assert.deepEqual(inv.packages.map((p) => p.state), ["admitted", "admitted"]);
  assert.equal(inv.tiles.packages, 1, "one package by name");
  const w = world(() => [two, { ...two, pkg: elsewhere }]);
  await w.area.refresh();
  assert.equal(w.problems.size, 0);
});

test("versions: the package reveal shows the loaded revision's row, not the first listed", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { revealText } = await import("../src/arch/reveal.js");
  const one = slotted("1"), two = slotted("2");
  const listing = { packages: [one.pkg, two.pkg] } as UiListing;
  const loaded = await loadPackages(listing, reader(one, two)); // the last listed (2) is loaded; both versions share the package id
  const r = revealText({ kind: "package", package: "hostile-good" }, loaded, listing);
  assert.ok(typeof r !== "string");
  const shown = JSON.parse((r as { text: string }).text) as { revision: string; label: string };
  assert.deepEqual([shown.revision, shown.label], [two.pkg.revision, "2"], "the loaded (last listed) revision's label, though its row is second");
  assert.equal(loaded.versions[0]?.used, two.pkg.revision);
});

// ---- an older install the cockpit refuses as package.unusable is a version beside the one that loads (#505: packages.Usable)

const UNUSABLE = [{ file: "", code: "package.unusable", reason: "not usable here" }];

test("unusable: an older install refused only as package.unusable beside a loaded one is the versions problem, no refusal, and an 'installed, not loaded' row", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const one = slotted("1"), two = slotted("2");
  const older = { ...one, pkg: { ...one.pkg, refused: UNUSABLE } };
  const listing = { packages: [older.pkg, two.pkg] } as UiListing;
  const loaded = await loadPackages(listing, reader(one, two));
  assert.deepEqual(loaded.refusals, [], "no refusal");
  assert.deepEqual(loaded.versions, [{ name: "hostile-good", used: two.pkg.revision, others: [one.pkg.revision], dirs: [".kton/packages/hostile-good@1"] }]);
  assert.ok(loaded.entries.every((e) => e.revision === two.pkg.revision));
  const inv = deriveInventory({ listing, loaded, templates: [], queries: [] });
  assert.deepEqual(inv.packages.map((p) => [p.state, p.refused.length]), [["installed, not loaded", 0], ["admitted", 0]]);
  const w = world(() => [older, two]);
  await w.area.refresh();
  assert.deepEqual(w.problems.visible().map((p) => p.key), ["package:hostile-good#versions"], "the versions problem only: no 'not loaded' beside it");
  const h8 = (r: string) => r.replace(/^sha256:/, "").slice(0, 8);
  assert.equal(w.problems.visible()[0]?.message, `Package hostile-good: using ${h8(two.pkg.revision)}, not ${h8(one.pkg.revision)} (2 versions installed; remove the older installs: .kton/packages/hostile-good@1 (delete each directory and commit))`);
});

test("unusable: the same refusal with no version that loads stays a real refusal problem", async () => {
  const one = slotted("1");
  const older = { ...one, pkg: { ...one.pkg, refused: UNUSABLE } };
  const w = world(() => [older]);
  await w.area.refresh();
  const p = w.problems.visible();
  assert.equal(p.length, 1);
  assert.match(p[0]?.message ?? "", /^Package hostile-good not loaded: .*not usable here/);
  // a refusal with another code beside the unusable one is a refusal, whatever else loads
  const { loadPackages } = await import("../src/packages/model.js");
  const two = slotted("2");
  const mixed = { ...one.pkg, refused: [...UNUSABLE, { file: "x", code: "package.seal", reason: "seal broken" }] };
  const l = await loadPackages({ packages: [mixed, two.pkg] } as UiListing, reader(one, two));
  assert.equal(l.refusals.length, 2, "refused for more than being unusable: still a refusal");
  assert.deepEqual(l.versions, []);
});

test("unusable: usable: false without a refusal is not the one in use while another row is, wherever it is listed", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const one = slotted("1"), two = slotted("2");
  const listing = { packages: [two.pkg, { ...one.pkg, usable: false }] } as UiListing;
  const l = await loadPackages(listing, reader(one, two));
  assert.deepEqual(l.versions, [{ name: "hostile-good", used: two.pkg.revision, others: [one.pkg.revision], dirs: [".kton/packages/hostile-good@1"] }], "the last listed is not taken when it says usable: false");
  assert.ok(l.entries.every((e) => e.revision === two.pkg.revision));
  assert.deepEqual(l.refusals, []);
  // only unusable rows: one is loaded anyway (never none)
  const only = await loadPackages({ packages: [{ ...one.pkg, usable: false }] } as UiListing, reader(one));
  assert.ok(Object.keys(only.packages).includes("hostile-good"));
});

test("unusable: another package of the same name (another package id), refused as package.unusable because its revisions fork, stays a refusal beside the one that loads", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const one = slotted("1"), two = slotted("2");
  assert.equal(one.pkg.package, two.pkg.package, "the older-install tests rely on both rows sharing the package id");
  const FORK = [{ file: "", code: "package.unusable", reason: "installed more than once, as revisions neither of which follows the other" }];
  const other = { ...one, pkg: { ...one.pkg, package: `sha256:${"b".repeat(64)}`, refused: FORK } };
  const listing = { packages: [other.pkg, two.pkg] } as UiListing;
  const l = await loadPackages(listing, reader(one, two));
  assert.deepEqual(l.refusals.map((r) => r.reason), [FORK[0]?.reason], "the other package's refusal stays");
  assert.deepEqual(l.versions, [], "another package is no version of this one");
  const inv = deriveInventory({ listing, loaded: l, templates: [], queries: [] });
  assert.equal(inv.packages[0]?.state, "refused", "the other package's row is a refusal, not 'installed, not loaded'");
  const w = world(() => [other, two]);
  await w.area.refresh();
  assert.deepEqual(w.problems.visible().map((p) => p.message), [`Package hostile-good not loaded: ${FORK[0]?.reason}`]);
});

// ---- the architecture view's refusals belong to their own listing row

test("inventory: two rows of one name, one refused by the listing: only that row is refused, listing its refusals once; the loaded one stays admitted", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const one = slotted("1"), two = slotted("2");
  const refusals = [{ file: "ui/a.json", code: "ui.shape", reason: "not a ui entry" }, { file: "", code: "package.seal", reason: "seal broken" }];
  const bad = { ...one.pkg, package: `sha256:${"b".repeat(64)}`, dir: ".kton/packages/other", refused: refusals };
  const listing = { packages: [bad, two.pkg] } as UiListing;
  const loaded = await loadPackages(listing, reader(one, two));
  const inv = deriveInventory({ listing, loaded, templates: [], queries: [] });
  const [rb, rg] = inv.packages;
  assert.deepEqual([rb?.state, rg?.state], ["refused", "admitted"]);
  assert.deepEqual(rb?.refused.map((r) => r.code), ["ui.shape", "package.seal"], "each refusal once, not twice");
  assert.deepEqual(rg?.refused, [], "the loaded row has none of the other row's");
});

test("inventory: a refusal raised while loading a row shows on that row only, once", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const good = slotted("1");
  const js = slotted("2", (p, b) => (p === "viewers/table/index.js" ? Buffer.from("export function mount(el) { el.textContent = 'tampered'; }") : b));
  const listing = { packages: [good.pkg, js.pkg] } as UiListing; // the last listed (the tampered one) is the one loaded
  const loaded = await loadPackages(listing, reader(good, js));
  assert.equal(loaded.refusals.filter((r) => r.atLoad).length, 1);
  const inv = deriveInventory({ listing, loaded, templates: [], queries: [] });
  const byRev = (r: string) => inv.packages.find((p) => p.revision === r);
  assert.equal(byRev(js.pkg.revision)?.state, "refused");
  assert.equal(byRev(js.pkg.revision)?.refused.length, 1, "the load-time refusal, once");
  assert.match(byRev(js.pkg.revision)?.refused[0]?.reason ?? "", /viewers\/table\/index\.js/);
  assert.deepEqual([byRev(good.pkg.revision)?.state, byRev(good.pkg.revision)?.refused.length], ["installed, not loaded", 0], "the other row of the name is not marked by it");
});

test("inventory: a refusal raised while loading a row is not borrowed by a listing-refused row of the same name", async () => {
  const { loadPackages } = await import("../src/packages/model.js");
  const { deriveInventory } = await import("../src/arch/inventory.js");
  const one = slotted("1");
  const js = slotted("2", (p, b) => (p === "viewers/table/index.js" ? Buffer.from("export function mount(el) { el.textContent = 'tampered'; }") : b));
  const bad = { ...one.pkg, package: `sha256:${"b".repeat(64)}`, dir: ".kton/packages/other", refused: [{ file: "", code: "package.seal", reason: "seal broken" }] };
  const listing = { packages: [bad, js.pkg] } as UiListing;
  const loaded = await loadPackages(listing, reader(one, js));
  assert.equal(loaded.refusals.filter((r) => r.atLoad).length, 1, "the loaded row fails at load");
  const inv = deriveInventory({ listing, loaded, templates: [], queries: [] });
  assert.deepEqual(inv.packages.map((p) => [p.state, p.refused.map((r) => r.code)]), [["refused", ["package.seal"]], ["refused", [loaded.refusals.find((r) => r.atLoad)?.code]]], "each row its own refusals, once");
});

test("versions: the hint names up to 3 install dirs then '…', relative to the repository; Copy details lists every one in full; another package of the name gets no hint", async () => {
  const fx = ["1", "2", "3", "4", "5"].map((l) => slotted(l));
  const absolute = fx.map((f, i) => (i === 0 ? { ...f, pkg: { ...f.pkg, dir: "/srv/repo/.kton/packages/hostile-good@1" } } : f)); // an absolute dir is shown from .kton/
  const w = world(() => absolute);
  await w.area.refresh();
  const p = w.problems.visible().find((x) => x.key === "package:hostile-good#versions");
  const h8 = (r: string) => r.replace(/^sha256:/, "").slice(0, 8);
  assert.equal(p?.message, `Package hostile-good: using ${h8(fx[4]?.pkg.revision as string)}, not ${fx.slice(0, 4).map((f) => h8(f.pkg.revision)).join(", ")} (5 versions installed; remove the older installs: .kton/packages/hostile-good@1, .kton/packages/hostile-good@2, .kton/packages/hostile-good@3, … (delete each directory and commit))`);
  const { problemDetails } = await import("../src/problems.js");
  const details = problemDetails(p as NonNullable<typeof p>);
  for (const l of ["1", "2", "3", "4"]) assert.ok(details.includes(`  .kton/packages/hostile-good@${l}\n`) || details.endsWith(`  .kton/packages/hostile-good@${l}`), `the details list @${l}`);
  // another package of the same name (another id) is a refusal, not a version: no hint
  const other = { ...fx[0], pkg: { ...fx[0]?.pkg, package: `sha256:${"b".repeat(64)}`, refused: [{ file: "", code: "package.unusable", reason: "installed more than once, as revisions neither of which follows the other" }] } } as typeof fx[number];
  const w2 = world(() => [other, fx[4] as typeof fx[number]]);
  await w2.area.refresh();
  assert.deepEqual(w2.problems.visible().map((x) => x.key), ["package:hostile-good"], "a refusal only, with no versions problem or hint");
});

test("filterDefault \"$me\": the host resolves it to this window's names (filterMe) in the plan's uses; a literal default and other uses are left alone", async () => {
  const w = world(() => []);
  (w.area as unknown as { path: { identityNames?: () => string[] } }).path.identityNames = () => ["river", "river-claims", "", "9dbaee59", "river"];
  const plan = { root: { package: "p", composition: "c" }, subject: { iri: "x" }, uses: [{ key: "a", options: { filterBy: "owner", filterDefault: "$me" } }, { key: "b", options: { filterBy: "owner", filterDefault: "stone" } }, { key: "c" }] };
  const out = (await (w.area as unknown as { withReviewState(p: unknown): Promise<{ uses: Array<{ options?: Record<string, unknown> }> }> }).withReviewState(plan)).uses;
  assert.deepEqual(out[0]?.options?.["filterMe"], ["river", "river-claims", "9dbaee59"], "the names, no blank, each once, the first shown");
  assert.equal(out[1]?.options?.["filterMe"], undefined);
  assert.equal(out[2]?.options, undefined);
});

test("reviews waiting: a repository that cannot be read is a workbench problem 'Repository <repo> can't be read: <why>' (kind source), cleared when it reads again", async () => {
  const w = world(() => []);
  let appReads = false;
  const area = w.area as unknown as { path: { reviewedState?: (repo: string) => Promise<unknown> }; reviewsWaiting(spec: unknown, ref: unknown): Promise<{ ok: boolean; rows?: Array<Record<string, string>> }> };
  area.path.reviewedState = async (repo: string) => (repo === "app-x" && !appReads ? { why: "main is no branch of app-x" } : { commits: [], missing: [] });
  const spec = { reviews: "qa/reviews", repos: [{ lane: "a", repo: "app-x", head: "main" }, { lane: "b", repo: "tools", head: "main" }] };
  const ref = { package: "qa", id: "waiting", format: "rows" as const };
  const first = await area.reviewsWaiting(spec, ref);
  assert.equal(first.rows?.[0]?.["status"], "unavailable");
  assert.deepEqual(w.problems.visible().map((p) => [p.kind, p.where, p.message]), [["source", "app-x", "Repository app-x can't be read: no branch main in app-x"]]);
  appReads = true;
  await area.reviewsWaiting(spec, ref);
  assert.equal(w.problems.size, 0, "it reads again: the problem is gone");
});

test("filters: a \"column=$me\" entry resolves $me like filterDefault does; entries with other defaults do not", async () => {
  const w = world(() => []);
  (w.area as unknown as { path: { identityNames?: () => string[] } }).path.identityNames = () => ["river", "river-claims"];
  const plan = { root: { package: "p", composition: "c" }, subject: { iri: "x" }, uses: [{ key: "a", options: { filters: ["owner=$me", "decision=open"] } }, { key: "b", options: { filters: ["owner=stone"] } }] };
  const out = (await (w.area as unknown as { withReviewState(p: unknown): Promise<{ uses: Array<{ options?: Record<string, unknown> }> }> }).withReviewState(plan)).uses;
  assert.deepEqual(out[0]?.options?.["filterMe"], ["river", "river-claims"]);
  assert.equal(out[1]?.options?.["filterMe"], undefined);
});

test("filters: \"column = $me\" with spaces resolves $me too, as the block parses it (kton-review on #534)", async () => {
  const w = world(() => []);
  (w.area as unknown as { path: { identityNames?: () => string[] } }).path.identityNames = () => ["river"];
  const plan = { root: { package: "p", composition: "c" }, subject: { iri: "x" }, uses: [{ key: "a", options: { filters: ["owner = $me"] } }] };
  const out = (await (w.area as unknown as { withReviewState(p: unknown): Promise<{ uses: Array<{ options?: Record<string, unknown> }> }> }).withReviewState(plan)).uses;
  assert.deepEqual(out[0]?.options?.["filterMe"], ["river"]);
});

test("model: a problem is logged when it first appears and when its message changes; a repeat is not logged again; its end is silent", () => {
  const lines: string[] = [];
  const p = new Problems({ log: (l) => lines.push(l) });
  p.report({ key: "package:member", kind: "package", where: "member", message: "Package member: 2 versions installed" });
  p.report({ key: "package:member", kind: "package", where: "member", message: "Package member: 2 versions installed" });
  assert.deepEqual(lines, ["workbench problem (package, member): Package member: 2 versions installed"]);
  p.report({ key: "package:member", kind: "package", where: "member", message: "Package member: 3 versions installed" });
  assert.equal(lines.length, 2);
  assert.equal(lines[1], "workbench problem (package, member): Package member: 3 versions installed");
  p.clear("package:member");
  assert.equal(lines.length, 2, "cleared silently");
  // without a logger nothing changes
  const q = new Problems();
  q.report({ key: "k", kind: "tree", where: "p/c", message: "m" });
  assert.equal(q.size, 1);
});

// kton-review #809 F1: a package refused twice in one read alternates two messages under one key; each is logged once, not on every poll
test("model: a key reported with two messages in one read logs each once, not on every poll", () => {
  const lines: string[] = [];
  const p = new Problems({ log: (l) => lines.push(l) });
  for (let poll = 1; poll <= 4; poll++) {
    p.beginPass("package:");
    p.report({ key: "package:member", kind: "package", where: "member", message: "Package member not loaded: a.json: bad" });
    p.report({ key: "package:member", kind: "package", where: "member", message: "Package member not loaded: b.json: bad" });
    p.endPass("package:");
    p.sync("package:", new Set(["package:member"]));
  }
  assert.equal(lines.length, 2);
  // after the key clears, a new report logs again
  p.clear("package:member");
  p.report({ key: "package:member", kind: "package", where: "member", message: "Package member not loaded: a.json: bad" });
  assert.equal(lines.length, 3);
});

test("source: a side-bar tree over a host source the window does not map is left out, said once in the log (no problem), and said again only after it was mapped and unmapped", async () => {
  const fx = listed(join(PKGS, "views", "qa.nbs"), "qa.nbs", "1");
  const w = world(() => [fx]);
  await w.area.refresh();
  assert.deepEqual(await w.area.placedTrees(), [], "no host.json: the Sessions tree is not offered");
  await w.area.placedTrees();
  const said = () => w.logs.filter((l) => l.startsWith("side bar: qa.nbs/surface-tree is not offered: its host source qa.nbs/sessions is not mapped in .kton/local/host.json"));
  assert.equal(said().length, 1, `once, not on every pass: ${w.logs.join(" | ")}`);
  assert.equal(w.problems.size, 0, "an unmapped source is never a problem");
  // mapped: placed, and the note is over; unmapped again: said again
  const path = (w.area as unknown as { path: { host?: unknown } }).path;
  path.host = { sources: { mapped: () => true } };
  assert.equal((await w.area.placedTrees()).length >= 1, true, "mapped: offered");
  path.host = undefined;
  await w.area.placedTrees();
  assert.equal(said().length, 2, "said again after it was mapped and then unmapped");
});
