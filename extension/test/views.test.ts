// Views (C2.1): an `activity` entry that names a composition and no area is a place of its own, a view not hung on a
// proposal or a record. It is listed under "Views", opened with its own place as the subject, and planned with the
// workbench's blocks ("@workbench") like an area. Fixture: test/e2e/packages/views/qa.views.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { loadBuiltin } from "../src/composition/qm-area.js";
import { isView, nameMatches, viewOf, viewToOpen, type ShownView } from "../src/composition/slots.js";
import { claimSubject } from "../src/ui/controller.js";
import { PackagesArea, viewSubject, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { CompositionHost, useFor } from "../src/composition/host.js";
import type { Loaded, SlotEntry } from "../src/packages/model.js";
import type { UiListing } from "../src/packages/listing.js";
import type { Transport } from "../src/transport/port.js";
import { listed, PKGS, reader } from "./pkg-helpers.js";

const builtin = () => loadBuiltin(join(process.cwd(), "media", "workbench"));
const ITEM = `https://kton.dev/o/${"3".repeat(64)}`;

function views(memo?: Map<string, unknown>, fx = [listed(join(PKGS, "views", "qa.views"), "qa.views")]) {
  const logs: string[] = [];
  const shown: Array<{ key: string; title: string }> = [];
  const closed: string[] = [];
  const restorable: unknown[] = [];
  const tabs: string[] = [];
  const errors: string[] = [];
  const asked: Array<{ name: string; terms: unknown }> = [];
  const posts: unknown[] = [];
  const t = {
    uiList: async () => ({ ok: true, value: { packages: fx.map((f) => f.pkg) } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(...fx)(pkg, h),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async (req: { name: string; bindTerms?: unknown }) => {
      asked.push({ name: req.name, terms: req.bindTerms });
      return { ok: true, value: { results: { head: { vars: [] }, results: { bindings: [] } } } };
    },
  } as unknown as Transport;
  const ui: CompositionUi = {
    showComposition: (key, title, _v, _m, back) => (restorable.push(back), shown.push({ key, title }), { post: (m) => posts.push(m), urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    closePanel: (k) => void closed.push(k),
    openPanels: () => tabs,
    info: () => undefined,
    error: (x) => errors.push(x),
    log: (l) => logs.push(l),
    ...(memo ? { memo: { get: (k: string) => memo.get(k), set: (k: string, v: unknown) => void memo.set(k, v) } } : {}),
  };
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa-decider" };
  return { area: new PackagesArea(t, ui, path, new Map(), builtin()), shown, closed, restorable, tabs, errors, asked, posts, logs };
}

test("views: an activity entry with a composition and no area is listed under Views, with its own place as the subject", async () => {
  const w = views();
  await w.area.refresh();
  const l = w.area.loaded as Loaded;
  assert.deepEqual(l.entries.filter(isView).map((e) => e.label), ["Items (a view)"], "an activity with only a query is no view");
  const node = w.area.viewNodes()[0];
  assert.equal(node?.label, "Views");
  assert.deepEqual(node?.children?.map((c) => [c.label, c.description]), [["Items (a view)", "qa.views"]]);
  const e = l.entries.find(isView);
  assert.ok(e);
  assert.deepEqual(node?.children?.[0]?.command?.args, [`qa.views/${e.file}`, { kind: "scope", iri: `https://kton.dev/scope/${encodeURIComponent(`qa.views/${e.file}`)}`, id: `qa.views/${e.file}` }]);
  assert.deepEqual(w.area.areaNodes(), [], "a view is no QM area");
});

test("views: the view plans with the workbench's blocks; a pick feeds the next block's param; a declared refine pages", async () => {
  const w = views();
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find(isView);
  assert.ok(e);
  const host = (await w.area.openSlot(`qa.views/${e.file}`, viewSubject(e))) as CompositionHost;
  assert.ok(host instanceof CompositionHost, w.errors.join("; "));
  assert.deepEqual(w.shown.at(-1), { key: `composition:qa.views/${e.file}`, title: "Items (a view)" });
  const use = (id: string) => host.plan.uses.find((u) => u.key.endsWith(`#${id}`));
  assert.deepEqual(host.plan.uses.map((u) => [u.key.split("#").pop(), u.block]), [["items", "@workbench/rows"], ["history", "@workbench/rows"], ["elements", "@workbench/rows"]]);
  // the history waits for the pick; with the picked claim it is asked with that IRI
  const history = use("history") as unknown as { key: string; waiting?: string[]; bind?: { params: Record<string, { comp: string }> } };
  assert.deepEqual(history.waiting, ["item"]);
  const comp = history.bind?.params["item"]?.comp as string;
  await host.onMessage({ type: "kton:request", id: "h#1", cap: "query@1", args: { use: history.key }, vars: { [comp]: { item: ITEM } } });
  assert.deepEqual(w.asked.at(-1), { name: "item-history", terms: { item: { type: "iri", value: ITEM } } });
  // a new value of the variable (a typed one, from a text filter) is a new ask with that value; the unset variable asks nothing
  const asks = w.asked.length;
  const ITEM2 = `https://kton.dev/o/${"4".repeat(64)}`;
  await host.onMessage({ type: "kton:request", id: "h#2", cap: "query@1", args: { use: history.key }, vars: { [comp]: { item: ITEM2 } } });
  assert.equal(w.asked.length, asks + 1, "one ask for the new value");
  assert.deepEqual(w.asked.at(-1), { name: "item-history", terms: { item: { type: "iri", value: ITEM2 } } });
  // paging: the declared refine params may vary (a part of the declared values, a page key); anything else is refused
  const elements = use("elements") as unknown as { key: string };
  await host.onMessage({ type: "kton:request", id: "e#1", cap: "query@1", args: { use: elements.key } });
  assert.deepEqual(w.asked.at(-1), { name: "elements", terms: { part: { type: "literal", value: "A" }, after: { type: "literal", value: "" } } });
  await host.onMessage({ type: "kton:request", id: "e#2", cap: "query@1", args: { use: elements.key, refine: { part: "B", after: "e2" } } });
  assert.deepEqual(w.asked.at(-1), { name: "elements", terms: { part: { type: "literal", value: "B" }, after: { type: "literal", value: "e2" } } });
  assert.throws(() => useFor(host.plan, "query@1", { use: elements.key, refine: { part: "C" } }, undefined), /not one of the declared values/);
  assert.throws(() => useFor(host.plan, "query@1", { use: (use("items") as { key: string }).key, refine: { after: "x" } }, undefined), /does not declare refine after/);
});

test("views: the rows block offers paging and refine choices as options it accepts", () => {
  const rows = builtin().viewers["rows"];
  const accepts = (rows?.decl["accepts"] ?? {}) as Record<string, unknown>;
  assert.equal(accepts["page"], "literal");
  assert.equal(accepts["pageSize"], "literal");
});

// Row acts: a view with no record of its own acts about a row it showed (option target), through
// another package's control pinned to its sealed revision (ktonpkg v0.9.13 `from`), into the entry's records scope.
function rowActs(withOwner = true) {
  const fx = [listed(join(PKGS, "views", "qa.rowacts"), "qa.rowacts"), ...(withOwner ? [listed(join(PKGS, "views", "qa.owner"), "qa.owner")] : [])];
  const acts: Array<{ control: string; about: string; fields: unknown; scope?: string }> = [];
  const errors: string[] = [];
  const posts: Array<Record<string, unknown>> = [];
  const logs: string[] = [];
  const UNIT = `https://kton.dev/o/${"7".repeat(64)}`;
  const t = {
    uiList: async () => ({ ok: true, value: { packages: fx.map((f) => f.pkg) } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(...fx)(pkg, h),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async () => ({ ok: true, value: { results: { head: { vars: ["test", "result", "stamp", "claim"] }, results: { bindings: [{ test: { type: "literal", value: "item-1829 STP-002" }, result: { type: "literal", value: "error" }, stamp: { type: "literal", value: "qa.runs · r1" }, claim: { type: "uri", value: UNIT } }] } } } }),
  } as unknown as Transport;
  const ui: CompositionUi = {
    showComposition: () => ({ post: (m) => posts.push(m as Record<string, unknown>), urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    closePanel: () => undefined,
    openPanels: () => [],
    info: () => undefined,
    error: (x) => errors.push(x),
    log: (l) => logs.push(l),
  };
  const path: ActPath = {
    act: async (c, about, fields, _t, _e, into) => {
      acts.push({ control: `${c.package}/${c.name}`, about, fields, ...(into?.scope ? { scope: into.scope } : {}) });
      into?.signed?.({ id: `sha256:${"9".repeat(64)}`, fields: { ...fields, test: "item-1829 STP-002" } });
      return "signed";
    },
    open: async () => "opened",
    identityName: () => "role-a",
  };
  return { area: new PackagesArea(t, ui, path, new Map(), builtin()), acts, errors, posts, logs, UNIT };
}

test("row acts: a claimless view's act is about the picked row, through another package's pinned control, into the entry's records scope; the nudge is printed", async () => {
  const w = rowActs();
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find((x) => x.package === "qa.rowacts");
  assert.ok(e);
  const host = (await w.area.openSlot(`qa.rowacts/${e.file}`, viewSubject(e))) as CompositionHost;
  assert.ok(host instanceof CompositionHost, w.errors.join("; "));
  const u = host.plan.uses[0] as unknown as { key: string; acts: Array<{ control: { package: string; name: string; pin: { at: string } } }> };
  assert.deepEqual([u.acts[0]?.control.package, u.acts[0]?.control.name, u.acts[0]?.control.pin.at], ["qa.owner", "rerun-request", "1"], "the foreign control, with its pin");
  const act = { intent: "record", control: { package: "qa.owner", name: "rerun-request" } };
  // without a picked row there is nothing to be about
  await host.onMessage({ type: "kton:intent", intent: { id: "i0", kind: "record", from: u.key, control: act.control, about: (u.acts[0] as unknown as { about: string }).about, fields: {} } });
  assert.match(JSON.stringify(w.posts.at(-1)), /its acts are about a row/);
  assert.equal(w.acts.length, 0);
  // a row this block was not shown is refused; a served one signs about it
  await host.onMessage({ type: "kton:request", id: "q1", cap: "query@1", args: { use: u.key } });
  await host.onMessage({ type: "kton:intent", intent: { id: "i1", kind: "record", from: u.key, control: act.control, about: (u.acts[0] as unknown as { about: string }).about, target: `https://kton.dev/o/${"8".repeat(64)}`, fields: {} } });
  assert.match(JSON.stringify(w.posts.at(-1)), /not a row this block was shown/);
  await host.onMessage({ type: "kton:intent", intent: { id: "i2", kind: "record", from: u.key, control: act.control, about: (u.acts[0] as unknown as { about: string }).about, target: w.UNIT, fields: { test: "item-1829 STP-002", reason: "capture mode" } } });
  // the choice the use declares ("reason=capture mode") is an act field; the row's test is only proposed
  assert.deepEqual(w.acts, [{ control: "qa.owner/rerun-request", about: `sha256:${"7".repeat(64)}`, fields: { reason: "capture mode" }, scope: "qa.requests" }]);
  assert.ok(w.logs.some((l) => l.endsWith(`./send lane-a requests area=area-b title="rerun: item-1829 STP-002" text="rerun request claim sha256:${"9".repeat(64)}; test item-1829 STP-002" why="row acts"`)), w.logs.join("\n"));
  // a value no choice declares is not an act field (only proposed: a record takes none)
  await host.onMessage({ type: "kton:intent", intent: { id: "i3", kind: "record", from: u.key, control: act.control, about: (u.acts[0] as unknown as { about: string }).about, target: w.UNIT, fields: { reason: "made up" } } });
  assert.deepEqual(w.acts.at(-1)?.fields, {});
});

test("row acts: with the owner package not in use, the act is refused and names the pin", async () => {
  const w = rowActs(false);
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find((x) => x.package === "qa.rowacts");
  assert.ok(e);
  const host = (await w.area.openSlot(`qa.rowacts/${e.file}`, viewSubject(e))) as CompositionHost;
  assert.ok(host instanceof CompositionHost, w.errors.join("; "));
  const u = host.plan.uses[0] as unknown as { key: string; acts: Array<{ about: string }> };
  await host.onMessage({ type: "kton:request", id: "q1", cap: "query@1", args: { use: u.key } });
  await host.onMessage({ type: "kton:intent", intent: { id: "i1", kind: "record", from: u.key, control: { package: "qa.owner", name: "rerun-request" }, about: u.acts[0]?.about, target: w.UNIT, fields: {} } });
  assert.match(JSON.stringify(w.posts.at(-1)), /qa\.owner@1 is not in use here/);
  assert.equal(w.acts.length, 0);
});

test("row acts: a malformed pin refuses the package; the rows block accepts target, choices, propose and nudge", async () => {
  const { withForeignControls } = await import("../src/packages/model.js");
  assert.throws(() => withForeignControls({ parts: [{ blocks: [{ acts: [{ intent: "record", control: "c", from: { package: "p", at: "1", head: "x" } }] }] }] }, "self", "f"), /from must be/);
  assert.throws(() => withForeignControls({ parts: [{ blocks: [{ acts: [{ intent: "record", control: "c", from: { package: "self", at: "1", head: `sha256:${"a".repeat(64)}` } }] }] }] }, "self", "f"), /from must be/);
  const accepts = (builtin().viewers["rows"]?.decl["accepts"] ?? {}) as Record<string, unknown>;
  assert.deepEqual([accepts["target"], accepts["choices"], accepts["propose"], accepts["nudge"]], ["literal", { set: "literal" }, { set: "literal" }, "literal"]);
});

test("acts once: a block that draws its own act buttons gets its acts as blockActs, and no act for the renderer's own bar", async () => {
  const w = rowActs();
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find((x) => x.package === "qa.rowacts");
  assert.ok(e);
  const host = (await w.area.openSlot(`qa.rowacts/${e.file}`, viewSubject(e))) as CompositionHost;
  await host.onMessage({ type: "kton:ready" });
  const set = w.posts.find((m) => m["type"] === "kton:set") as { plan: { uses: Array<{ acts?: unknown[]; blockActs?: Array<{ label: string }> }> } };
  assert.deepEqual(set.plan.uses[0]?.acts, [], "compose.js draws no bar of its own for it");
  assert.deepEqual(set.plan.uses[0]?.blockActs?.map((a) => a.label), ["Request rerun"], "the block draws each act once");
  assert.equal(host.plan.uses[0]?.acts?.length, 1, "the host's plan keeps the act: intents are checked against it");
  for (const v of ["cards", "figures", "rows", "requests"]) assert.equal(builtin().viewers[v]?.decl["rendersActs"], true, v);
});

test("open on start: the pattern names whole package names, only * is special", () => {
  assert.ok(nameMatches("report-*", "report-2026-01-02") && nameMatches("*", "x") && nameMatches("a*c*", "abcd"));
  assert.ok(!nameMatches("report-*", "my-report-1"), "from the start of the name");
  assert.ok(!nameMatches("report", "report-1"), "to its end");
  assert.ok(!nameMatches("qa.views", "qaxviews") && nameMatches("qa.views", "qa.views"), "a dot is a dot");
  assert.ok(nameMatches("a**b", "ab") && nameMatches("a**b", "axb"), "several stars are as one");
  assert.ok(!nameMatches("ab*b", "ab") && nameMatches("ab*b", "abb"), "the end is not the start's letters again");
  assert.ok(!nameMatches("a*bc*c", "abc") && nameMatches("a*bc*c", "abcc"), "nor a middle part's");
  assert.ok(nameMatches("*ab*ab*", "xabyab") && !nameMatches("*ab*ab*", "xaby"), "each part once, in order");
  const t = Date.now();
  assert.ok(!nameMatches(`${"*a".repeat(40)}x`, "a".repeat(200)));
  assert.ok(Date.now() - t < 200, "many stars stay quick");
});

test("open on start: of the ones not shown, the newest, and only when it is newer than every one shown", () => {
  const view = (pkg: string) => ({ package: pkg, revision: "r", file: "ui/v.json", label: pkg, slot: "activity", composition: "c", when: { kind: "scope" } }) as unknown as SlotEntry;
  const pick = (names: string[], at: Record<string, string>, shown: ShownView[]) => {
    const r = viewToOpen(names.map(view), "r-*", (n) => at[n], shown);
    return [r.any, r.entry?.package];
  };
  const day = (n: number) => `2026-01-${n}T00:00:00Z`;
  assert.deepEqual(pick(["r-1", "r-2"], { "r-1": day(24), "r-2": day(23) }, [{ package: "r-1", sealedAt: day(22) }]), [true, "r-2"], "r-1 was corrected after r-2 came: r-2 opens");
  assert.deepEqual(pick(["r-0", "r-1"], { "r-0": day(20), "r-1": day(22) }, [{ package: "r-1", sealedAt: day(22) }]), [true, undefined], "an older one not shown stays closed");
  assert.deepEqual(pick(["r-1"], { "r-1": day(24) }, [{ package: "r-1", sealedAt: day(22) }]), [true, undefined], "a new revision of one shown stays closed");
  assert.deepEqual(pick(["r-1"], { "r-1": day(10) }, [{ package: "other", sealedAt: day(22) }]), [true, "r-1"], "one the pattern does not name does not count");
  assert.deepEqual(pick(["r-2"], {}, [{ package: "r-1" }]), [true, "r-2"], "without seal dates the names decide");
  assert.deepEqual(pick(["r-1"], {}, [{ package: "r-2" }]), [true, undefined]);
  assert.deepEqual(pick(["other"], {}, []), [false, undefined], "no match at all");
});

test("open on start: the newest is the latest seal, not the name; a tie takes the name that sorts last; no seal comes last", () => {
  const view = (pkg: string, more: object = {}) => ({ package: pkg, revision: "r", file: "ui/v.json", label: pkg, slot: "activity", composition: "c", when: { kind: "scope" }, ...more }) as unknown as SlotEntry;
  const pick = (names: SlotEntry[], at: Record<string, string>) => viewToOpen(names, "r-*", (n) => at[n]).entry?.package;
  const three = [view("r-a"), view("r-b"), view("r-c")];
  assert.equal(pick(three, { "r-a": "2026-01-03T00:00:00Z", "r-b": "2026-01-02T00:00:00Z", "r-c": "2026-01-01T00:00:00Z" }), "r-a");
  assert.equal(pick(three, { "r-a": "2026-01-02T01:00:00+02:00", "r-b": "2026-01-02T00:00:00Z", "r-c": "2026-01-01T00:00:00Z" }), "r-b", "instants, not texts");
  const same = { "r-a": "2026-01-02T00:00:00Z", "r-b": "2026-01-02T00:00:00Z" };
  assert.equal(pick(three, same), "r-b");
  assert.equal(pick([...three].reverse(), same), "r-b", "in any order");
  assert.equal(pick(three, {}), "r-c", "none sealed: the name alone");
  assert.equal(pick([view("other"), view("r-z", { area: {} })], {}), undefined, "another name, and an area, are not taken");
  assert.equal(viewToOpen([view("r-a", { file: "ui/1.json" }), view("r-a", { file: "ui/2.json" })], "r-*", () => undefined).entry?.file, "ui/1.json", "its first view");
});

test("open on start: the view opens the first time this window shows it, and not again; no match is only a log line", async () => {
  const memo = new Map<string, unknown>();
  const first = views(memo);
  await first.area.refresh();
  assert.equal(await first.area.openViewOnStart("none-*"), false);
  assert.deepEqual([first.shown.length, first.errors.length], [0, 0]);
  assert.match(first.logs.at(-1) ?? "", /no installed view matches none-\*/);
  assert.equal(await first.area.openViewOnStart("qa.*"), true);
  assert.equal(first.shown.length, 1);
  const again = views(memo);
  await again.area.refresh();
  assert.equal(await again.area.openViewOnStart("qa.*"), false, "a reload leaves the editor alone");
  assert.equal(again.shown.length, 0);
});

test("open on start: a view opened by a click counts as shown", async () => {
  const memo = new Map<string, unknown>();
  const w = views(memo);
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find(isView) as SlotEntry;
  await w.area.openSlot(`qa.views/${e.file}`, viewSubject(e));
  const again = views(memo);
  await again.area.refresh();
  assert.equal(await again.area.openViewOnStart("qa.*"), false);
});

test("open on start: a package counts with its first seal, over its installed revisions; another package id of the name does not", async () => {
  const at = (name: string, label: string, day: number, more: object = {}) => {
    const f = listed(join(PKGS, "views", "qa.views"), name, label);
    return { ...f, pkg: { ...f.pkg, sealedAt: `2026-01-${day}T00:00:00Z`, ...more } };
  };
  const first = async (...fx: ReturnType<typeof at>[]) => {
    const w = views(new Map(), fx);
    await w.area.refresh();
    assert.equal(await w.area.openViewOnStart("qa.*"), true, w.errors.join("; "));
    return /^composition:(qa\.[a-z])\//.exec(w.shown[0]?.key ?? "")?.[1];
  };
  // qa.a of the 22nd, corrected on the 24th, qa.b of the 23rd: neither shown yet, qa.b is the new one, in any order of the listing
  const old = at("qa.a", "1", 22, { usable: false }), corrected = at("qa.a", "2", 24, { usable: true }), b = at("qa.b", "1", 23);
  assert.equal(await first(old, corrected, b), "qa.b");
  assert.equal(await first(corrected, old, b), "qa.b");
  assert.equal(await first(corrected, b), "qa.a", "only the correction installed: nothing says it is older");
  const stranger = at("qa.b", "0", 10, { package: `sha256:${"9".repeat(64)}`, allowed: false });
  assert.equal(await first(stranger, old, b), "qa.b", "a foreign package of the same name does not date it");
});

test("open on start: what the window keeps is each view's package and first seal, the last 200, and only of views", async () => {
  const f = listed(join(PKGS, "views", "qa.views"), "qa.views");
  const sealed = (at: string) => [{ ...f, pkg: { ...f.pkg, sealedAt: at } }];
  const old = Array.from({ length: 200 }, (_x, i) => ({ package: `p${i}` }));
  const memo = new Map<string, unknown>([["kton.viewsShown", old]]);
  const w = views(memo, sealed("2026-01-22T00:00:00Z"));
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find(isView) as SlotEntry;
  await w.area.openSlot(`qa.views/${e.file}`, viewSubject(e));
  const kept = memo.get("kton.viewsShown") as ShownView[];
  assert.deepEqual([kept.length, kept[0]?.package, kept.at(-1)], [200, "p1", { package: "qa.views", sealedAt: "2026-01-22T00:00:00Z" }], "the oldest goes");
  const later = views(memo, sealed("2026-01-24T00:00:00Z"));
  await later.area.refresh();
  await later.area.openSlot(`qa.views/${e.file}`, viewSubject(e));
  assert.equal((memo.get("kton.viewsShown") as ShownView[]).at(-1)?.sealedAt, "2026-01-22T00:00:00Z", "the first seal stays");
});

test("open on start: opening something that is no view (a proposal's review view) is not kept as shown", async () => {
  const memo = new Map<string, unknown>();
  const w = views(memo, [listed(join(PKGS, "kton-web-test"), "kton-web-test", "test")]);
  await w.area.refresh();
  assert.ok(await w.area.openSlot("kton-web-test/ui/test-shell.json", claimSubject(`sha256:${"1".repeat(64)}`)), w.errors.join("; "));
  assert.equal(memo.has("kton.viewsShown"), false);
});

test("archive: the matching views stand newest first by their first seal; Views on Home leaves them out", async () => {
  const at = (name: string, d: string) => {
    const f = listed(join(PKGS, "views", "qa.views"), name);
    return { ...f, pkg: { ...f.pkg, sealedAt: `2026-01-${d}T00:00:00Z` } };
  };
  const w = views(undefined, [at("r-a", "03"), at("r-b", "05"), at("r-c", "04"), at("other", "09")]);
  await w.area.refresh();
  assert.deepEqual(w.area.viewNodesNewestFirst("r-*").map((n) => n.description), ["r-b", "r-c", "r-a"]);
  assert.deepEqual(w.area.viewNodes("r-*")[0]?.children?.map((n) => n.description), ["other"]);
  assert.equal(w.area.viewNodes()[0]?.children?.length, 4, "no pattern: all");
});

test("after a reload: a view's tab is filled with its view, and one whose view is gone is closed with a line in the log", async () => {
  const w = views();
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find(isView);
  assert.ok(e);
  const panel = `composition:qa.views/${e.file}`;
  // the person closed the tab while it was being filled: it stays closed, and a click after it opens the view
  await w.area.restoreView(panel);
  assert.deepEqual([w.shown, w.errors], [[], []]);
  assert.match(w.logs.at(-1) ?? "", /its tab was closed meanwhile/);
  w.closed.length = 0;
  await w.area.openSlot(`qa.views/${e.file}`, viewSubject(e));
  assert.equal(w.shown.splice(0).length, 1);
  w.restorable.length = 0;
  w.tabs.push(panel);
  await w.area.restoreView(panel);
  assert.deepEqual([w.shown, w.restorable, w.closed], [[{ key: panel, title: e.label }], [true], []]);
  const other = (w.area.loaded as Loaded).entries.find((x) => !isView(x));
  for (const gone of ["composition:gone/ui/v.json", ...(other ? [`composition:qa.views/${other.file}`] : [])]) {
    await w.area.restoreView(gone);
    assert.equal(w.closed.at(-1), gone);
    assert.match(w.logs.at(-1) ?? "", /is no installed view any more: its tab is closed/);
  }
  assert.deepEqual([w.shown.length, w.errors], [1, []], "no error to the person");
});

test("open@1 view:<package>: only a view of a listed package is found; several views must be told apart; other targets are not taken", () => {
  const view = (pkg: string, more: object = {}) => ({ package: pkg, revision: "r", file: "ui/v.json", label: pkg, slot: "activity", composition: "c", when: { kind: "scope" }, ...more }) as unknown as SlotEntry;
  const one = view("p-one");
  const two = [view("p-two", { file: "ui/a.json" }), view("p-two", { file: "ui/b.json" })];
  const area = view("p-area", { area: {} });
  const all = [one, ...two, area];
  assert.equal(viewOf("view:p-one", all), one);
  assert.equal(viewOf("view:p-one/ui/v.json", all), one);
  assert.equal(viewOf("view:p-two/ui/b.json", all), two[1]);
  assert.match(String(viewOf("view:p-two", all)), /^p-two has 2 views: name one of view:p-two\/ui\/a\.json, view:p-two\/ui\/b\.json$/);
  for (const u of ["view:", "view:p-", "view:p-one/../p-two/ui/a.json", "view:p-area", "view:none"]) assert.match(String(viewOf(u, all)), /^no installed and accepted package has the view /, u);
  for (const u of [undefined, 5, "https://kton.dev/o/x", "arch:package/p-one", "p-one"]) assert.equal(viewOf(u, all), undefined, String(u));
});

test("open@1 view:<package>: the view opens in its own tab with its own place as the subject; an unknown one opens nothing", async () => {
  const w = views();
  assert.equal(await w.area.openViewTarget("view:qa.views"), "not opened: the packages are not read yet");
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find(isView) as SlotEntry;
  assert.equal(await w.area.openViewTarget("view:qa.views"), "Opened Items (a view)");
  assert.deepEqual(w.shown, [{ key: `composition:${e.package}/${e.file}`, title: "Items (a view)" }]);
  assert.equal(await w.area.openViewTarget("view:qa.none"), "not opened: no installed and accepted package has the view qa.none");
  assert.equal(await w.area.openViewTarget("https://kton.dev/o/x"), undefined);
  assert.equal(w.shown.length, 1);
  assert.deepEqual(w.errors, []);
});

test("open@1 view:<package>: a view that cannot be shown is not reported as opened", async () => {
  const w = views();
  await w.area.refresh();
  (w.area as unknown as { ui: CompositionUi }).ui.showComposition = () => { throw new Error("no panel"); };
  assert.equal(await w.area.openViewTarget("view:qa.views"), "not opened: Items (a view) (the message says why)");
  assert.deepEqual(w.errors, ["Items (a view) cannot be shown: no panel"]);
});
