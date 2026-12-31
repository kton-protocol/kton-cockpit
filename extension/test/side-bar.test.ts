// The side-bar trees: the tree model (columns, key, parent grouping, badge with `where` and `$me`, acts per row by
// `when`), slot assignment, and the controller's acts (confirm, running, done) on a fake clock.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, writeFileSync, symlinkSync, chmodSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { readFileSync } from "node:fs";
import { programAsTyped } from "../src/host-actions.js";
import { REMOTE_WAIT_MS, clockTime, remoteFolderUri, REMOTE_SSH_EXTENSION, type RemoteWindow, stateOf, sessionDir, tabCli, sessionButtons, clickLine, ROW_BUTTONS, ATTACH_CMD, ACTIONS_CMD, type SessionAttach, type SessionTabs, type SurfaceScope, hasConversation, runStateText, sessionStateText, otherHost, FOCUS_REREAD_MS, accessibilityLabel, actionPick, assignSlots, countOf, buildTree, confirmPick, offeredActs, SideBar, SLOT_COUNT, treeDeclOf, type PickItem, type PlacedTree, type Row, type SlotView, type TreeAct, type TreeRows } from "../src/side-bar.js";
import type { HostBackend, HostConfig, HostRunResult } from "../src/host-actions.js";
import type { Outcome } from "../src/transport/port.js";
import { HostSources, parseMachineRows, type Clock, type MachineInfo } from "../src/host-sources.js";
import { decisionsBadgeTooltip } from "../src/ui/decisions-view.js";
import { TreeRedraw, type Redraw } from "../src/ui/redraw-guard.js";

const ROWS = [
  { name: "a", state: "idle", surface: "s1", owner: "me", up: "true", n: "3" },
  { name: "b", state: "busy", surface: "s1", owner: "you", up: "false", n: "0" },
  { name: "c", state: "gone", surface: "s2", owner: "me", up: "", n: "" },
];
const act = (o: Partial<TreeAct> & { id: string }): TreeAct => ({ package: "p", label: o.id, kind: "plain", holes: { name: "row.name" }, ...o });
const placed = (o: Partial<PlacedTree> = {}): PlacedTree => ({
  key: "p/sessions", package: "p", composition: "sessions", title: "Sessions", tree: { label: "name", description: "state", tooltip: ["owner"] },
  source: { package: "p", id: "sessions", format: "rows", columns: ["name", "state", "surface", "owner"] }, acts: [], ...o,
});
const cfgOf = (...acts: string[]): HostConfig => ({ actions: new Map(acts.map((a) => [`p/${a}`, { argv: ["run", a, "${name}"], env: {} }])), sources: new Map() });
const hostOf = (c: HostConfig): HostBackend => ({ config: () => c, exec: async () => ({ ok: true, line: "ok" }), terminal: () => "opened", onChange: () => undefined });
const ok = (rows: typeof ROWS): TreeRows => ({ ok: true, rows });

test("tree options: a string or a list of description columns, key, parent, badge", () => {
  assert.deepEqual(treeDeclOf({ label: "name", description: ["state", "host"], key: "id", parent: "surface", badge: { count: "rows", where: { column: "owner", in: ["$me"] } } }), {
    label: "name", description: ["state", "host"], key: "id", parent: "surface", badge: { count: "rows", where: { column: "owner", in: ["$me"] } },
  });
  assert.deepEqual(treeDeclOf({ label: "name", description: "state" }), { label: "name", description: "state" });
  assert.equal(treeDeclOf({ description: "x" }), undefined);
  assert.deepEqual(treeDeclOf({ label: "n", future: 1 }), { label: "n" });
  assert.deepEqual(treeDeclOf({ label: "n", bySurface: "name" }), { label: "n", bySurface: "name" });
  assert.deepEqual(treeDeclOf({ label: "n", bySurface: 3 }), { label: "n" });
});

test("a flat tree: label, description and tooltip from the named columns", () => {
  const b = buildTree(0, placed(), ok(ROWS), { me: "me" });
  assert.deepEqual(b.nodes.map((n) => [n.label, n.description]), [["a", "idle"], ["b", "busy"], ["c", "gone"]]);
  assert.equal(b.nodes[0]?.tooltip, "owner: me");
  assert.equal(b.nodes[0]?.children, undefined);
});

test("description may join several columns with ' · ', skipping empty values", () => {
  const b = buildTree(0, placed({ tree: { label: "name", description: ["state", "up", "n"] } }), ok(ROWS), { me: "me" });
  assert.deepEqual(b.nodes.map((n) => n.description), ["idle · true · 3", "busy · false · 0", "gone"]);
});

test("one parent level: a node per distinct value, the child count as its description", () => {
  const b = buildTree(1, placed({ tree: { label: "name", parent: "surface" } }), ok(ROWS), { me: "me" });
  assert.deepEqual(b.nodes.map((n) => [n.label, n.description, n.children?.map((c) => c.label)]), [["s1", "2", ["a", "b"]], ["s2", "1", ["c"]]]);
});

test("tree.key names the row: the id survives a changed label and a new order; without it the label is the id", () => {
  const keyed = (rows: Array<Record<string, string>>) => buildTree(0, placed({ tree: { label: "name", key: "id" } }), { ok: true, rows }, { me: "" }).nodes.map((n) => n.id);
  const one = keyed([{ id: "7", name: "a" }, { id: "9", name: "b" }]);
  const two = keyed([{ id: "9", name: "b2" }, { id: "7", name: "a2" }]);
  assert.deepEqual([...one].sort(), [...two].sort());
  assert.equal(buildTree(0, placed(), ok(ROWS), { me: "" }).nodes[0]?.id, "slot0:row:a");
  // two rows with the same key still get two ids
  const dup = keyed([{ id: "1", name: "x" }, { id: "1", name: "y" }]);
  assert.equal(new Set(dup).size, 2);
});

test("count: all rows, or those whose column has a value; $me is this window's identity; none at 0; the noun is the where column's name, else the count alone", () => {
  assert.deepEqual(countOf({ label: "n", badge: { count: "rows" } }, ROWS, "me"), { value: 3, description: "3" });
  assert.deepEqual(countOf({ label: "n", badge: { count: "rows" } }, ROWS.slice(0, 1), "me"), { value: 1, description: "1" }, "the count alone without a where, never 'row'/'rows'");
  const where = { label: "n", badge: { count: "rows" as const, where: { column: "owner", in: ["$me"] } } };
  assert.deepEqual(countOf(where, ROWS, "me"), { value: 2, description: "2 owner" });
  assert.equal(countOf(where, ROWS, "nobody"), undefined);
  assert.equal(countOf({ label: "n" }, ROWS, "me"), undefined);
  assert.equal(buildTree(0, placed({ tree: where }), ok(ROWS), { me: "me" }).description, "2 owner");
});

test("one badge: a placed tree's count is its view's description, never a view badge (only the Decisions view sets one)", () => {
  // the Sessions tree of a workgroup package: badge {count: rows, where: waiting in [true]}
  const sessions = { label: "name", badge: { count: "rows" as const, where: { column: "waiting", in: ["true"] } } };
  const rows: Row[] = [{ name: "s1", waiting: "true" }, { name: "s2", waiting: "false" }];
  const rowsOk = (r: readonly Row[]): TreeRows => ({ ok: true, rows: r });
  const one = buildTree(0, placed({ title: "Sessions", tree: sessions }), rowsOk(rows), { me: "me" });
  assert.equal(one.description, "1 waiting", "reads 'Sessions 1 waiting' beside the title");
  assert.equal("badge" in one, false, "no view badge");
  const none = buildTree(0, placed({ title: "Sessions", tree: sessions }), rowsOk(rows.map((r) => ({ ...r, waiting: "false" }))), { me: "me" });
  assert.equal(none.description, undefined, "0: no description, just 'Sessions'");
  assert.equal("badge" in none, false);
  // a tree with both count: "waiting" and a badge declaration says its total once
  const both = buildTree(0, placed({ tree: { label: "name", count: "waiting", badge: { count: "rows" as const, where: { column: "waiting", in: ["true"] } } } }), rowsOk([{ name: "c", lane: "x", since: "" }]), { me: "me" });
  assert.equal(both.description, "1 waiting");
  // the VS Code part clears a slot view's badge and never sets one
  const src = readFileSync(join(process.cwd(), "src", "side-bar-vscode.ts"), "utf8");
  assert.deepEqual([...src.matchAll(/\.badge\s*=(?!=)\s*([^;\n]*)/g)].map((m) => m[1]), ["undefined"]);
  // the Decisions view's badge and its words
  assert.equal(decisionsBadgeTooltip(1), "1 decision waiting for you");
  assert.equal(decisionsBadgeTooltip(3), "3 decisions waiting for you");
});

test("cells are strings: true, numbers, null and a nested object compare as their text in badge and when", () => {
  const rows = [{ name: "a", up: "true" }, { name: "b", up: "false" }, { name: "c", up: "" }];
  assert.equal(countOf({ label: "name", badge: { count: "rows", where: { column: "up", in: ["true"] } } }, rows, "")?.value, 1);
});

test("acts per row: only mapped acts whose `when` holds; a row with one has the contextValue `acts`; the tooltip no longer lists them", () => {
  const acts = [act({ id: "attach", label: "Attach", when: { column: "state", in: ["idle", "busy"] } }), act({ id: "stop", label: "Stop", confirm: true, when: { column: "state", in: ["idle"] } }), act({ id: "never" })];
  const host = hostOf(cfgOf("attach", "stop"));
  const b = buildTree(0, placed({ acts }), ok(ROWS), { me: "", host });
  assert.deepEqual(b.nodes.map((n) => n.contextValue), ["acts", "acts", undefined]);
  assert.deepEqual(offeredActs(placed({ acts }), ROWS[0] as never, host).map((o) => o.act.id), ["attach", "stop"]);
  assert.deepEqual(offeredActs(placed({ acts }), ROWS[1] as never, host).map((o) => o.act.id), ["attach"]);
  assert.deepEqual(offeredActs(placed({ acts }), ROWS[2] as never, host), [], "gone: nothing offered, not disabled");
  assert.ok(!/Attach|Stop|run attach/.test(b.nodes[0]?.tooltip ?? ""), "the tooltip drops the act list");
  assert.equal(buildTree(0, placed({ acts }), ok(ROWS), { me: "" }).nodes[0]?.contextValue, undefined, "no host: no acts");
});

test("the pick: <act> <row>, `opens a terminal` for a terminal act, the filled-in CLI line as detail; it is built even for one act", () => {
  const acts = [act({ id: "stop", label: "Stop", confirm: true }), act({ id: "attach", label: "Attach", kind: "terminal" })];
  const host = hostOf(cfgOf("stop", "attach"));
  const one = actionPick("a", offeredActs(placed({ acts: [acts[0] as TreeAct] }), ROWS[0] as never, host));
  assert.equal(one.title, "a: actions");
  assert.deepEqual(one.items, [{ label: "Stop a", detail: "CLI: run stop a" }]);
  const two = actionPick("a", offeredActs(placed({ acts }), ROWS[0] as never, host));
  assert.deepEqual(two.items, [{ label: "Stop a", detail: "CLI: run stop a" }, { label: "Attach a", description: "opens a terminal", detail: "CLI: run attach a" }]);
});

test("the confirm step: `Stop a?` with Cancel first, so Enter alone never stops", () => {
  const c = confirmPick("a", act({ id: "stop", label: "Stop", confirm: true }));
  assert.equal(c.title, "Stop a?");
  assert.deepEqual(c.items.map((i) => i.label), ["Cancel", "Stop"]);
});

test("accessibility: `<label>, <description>; actions: Stop, Attach`, no actions part without acts", () => {
  const acts = [act({ id: "attach", label: "Attach" }), act({ id: "stop", label: "Stop", when: { column: "state", in: ["idle"] } })];
  const host = hostOf(cfgOf("attach", "stop"));
  const b = buildTree(0, placed({ acts }), ok(ROWS), { me: "", host });
  assert.equal(b.nodes[0]?.accessibilityLabel, "a, idle; actions: Attach, Stop");
  assert.equal(b.nodes[1]?.accessibilityLabel, "b, busy; actions: Attach");
  assert.equal(accessibilityLabel("c", "gone", []), "c, gone");
  assert.equal(accessibilityLabel("c", undefined, []), "c");
});

test("a failed read is ONE row named by the tree's title, and never counted in the view's description", () => {
  const b = buildTree(2, placed({ tree: { label: "name", badge: { count: "rows" } } }), { ok: false, why: "exit code 2" }, { me: "" });
  assert.deepEqual(b.nodes.map((n) => n.label), ["Sessions could not be read: exit code 2"]);
  assert.equal(b.description, undefined);
  assert.equal(b.rows.size, 0);
});

test("slots: one that had a slot keeps it; the others take the first free; more than six are left out", () => {
  const mk = (n: string) => placed({ key: `p/${n}`, composition: n });
  const first = assignSlots([mk("a"), mk("b"), mk("c")], []);
  assert.deepEqual(first.slots.map((s) => s?.composition), ["a", "b", "c", undefined, undefined, undefined]);
  // b goes away, d comes: d takes b's slot; a and c stay
  const next = assignSlots([mk("a"), mk("c"), mk("d")], first.slots.map((s) => s?.key));
  assert.deepEqual(next.slots.map((s) => s?.composition), ["a", "d", "c", undefined, undefined, undefined]);
  const many = assignSlots("abcdefghi".split("").map(mk), []);
  assert.equal(many.slots.filter(Boolean).length, SLOT_COUNT);
  assert.deepEqual(many.over.map((o) => o.composition), ["g", "h", "i"]);
});

// ---- the controller

class Clk implements Clock {
  t = 1000;
  private n = 0;
  private q = new Map<number, { at: number; fn: () => void }>();
  setTimeout(fn: () => void, ms: number): unknown {
    this.q.set(++this.n, { at: this.t + ms, fn });
    return this.n;
  }
  clearTimeout(h: unknown): void {
    this.q.delete(h as number);
  }
  advance(ms: number): void {
    const end = this.t + ms;
    for (;;) {
      const next = [...this.q].filter(([, v]) => v.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
      if (!next) break;
      this.q.delete(next[0]);
      this.t = next[1].at;
      next[1].fn();
    }
    this.t = end;
  }
}
const tick = () => new Promise<void>((r) => setImmediate(r));

function bar(opts: { bySurface?: string; rows?: () => unknown; acts?: TreeAct[]; mapped?: string[]; result?: () => Promise<HostRunResult>; picks?: Array<number | undefined>; onPick?: (n: number) => void | Promise<void>; tabs?: SessionTabs; attach?: SessionAttach; wait?: (ms: number) => Promise<void>; scope?: SurfaceScope; openFor?: (s: string, l: string) => readonly Record<string, string>[]; here?: string; columns?: string[]; notices?: string[]; tells?: boolean } = {}) {
  const picked: Array<{ title: string; items: readonly PickItem[] }> = [];
  const clock = new Clk();
  const shown: Array<ReadonlyArray<SlotView | undefined>> = [];
  const runs: string[][] = [];
  const config: HostConfig = { ...cfgOf(...(opts.mapped ?? ["stop"])), sources: new Map([["p/sessions", { argv: ["cat"], env: {} }]]) };
  const sources = new HostSources({ config: () => config, capture: async () => ({ ok: true, stdout: JSON.stringify(opts.rows ? opts.rows() : ROWS) }), clock });
  const host: HostBackend = { ...hostOf(config), exec: async (c) => (runs.push([...c.argv]), opts.result ? opts.result() : { ok: true, line: "stopped a" }), sources };
  const p = placed({ acts: opts.acts ?? [act({ id: "stop", label: "Stop", confirm: true })], tree: { label: "name", description: "state", badge: { count: "rows", where: { column: "owner", in: ["$me"] } }, ...(opts.bySurface ? { bySurface: opts.bySurface } : {}) }, source: { package: "p", id: "sessions", format: "rows", columns: opts.columns ?? ["name", "state", "surface", "owner", "attached"] } });
  const logs: string[] = [];
  const statuses: string[] = [];
  const sb = new SideBar({
    ...(opts.tabs ? { tabs: opts.tabs } : {}), ...(opts.attach ? { attach: opts.attach } : {}), ...(opts.wait ? { wait: opts.wait } : {}), ...(opts.scope ? { surface: () => opts.scope as SurfaceScope } : {}), ...(opts.openFor ? { openFor: opts.openFor } : {}), ...(opts.here ? { here: opts.here } : {}), ...(opts.notices ? { notice: (t: string) => void opts.notices?.push(t) } : {}), ...(opts.tells === undefined ? {} : { tells: () => opts.tells as boolean }), status: (x) => void statuses.push(x),
    source: { placedTrees: async () => [p], treeRows: async (x) => (x.source ? await sources.answer(x.source).then((a) => (a.ok && a.format === "rows" ? { ok: true as const, rows: a.rows } : { ok: false as const, why: "x" })) : { ok: false, why: "no" }) },
    port: { show: (s) => void shown.push(s), pick: async (title, items) => (picked.push({ title, items }), await opts.onPick?.(picked.length), (opts.picks ?? []).shift()) }, host, identityName: () => "me", log: (l) => logs.push(l), clock, now: () => clock.t,
  });
  const last = () => shown[shown.length - 1]?.[0];
  return { sb, clock, runs, last, logs, sources, picked, statuses, shown };
}

test("sync: the tree is read once (open for its count) and shows its rows, count and title", async () => {
  const b = bar();
  await b.sb.sync();
  await tick();
  assert.equal(b.last()?.title, "Sessions");
  assert.deepEqual(b.last()?.nodes.map((n) => n.label), ["a", "b", "c"]);
  assert.equal(b.last()?.description, "2 owner");
  assert.equal(b.last() && "badge" in b.last()!, false);
});

test("Actions…: the pick opens, a confirm act has a second step (Cancel first); Cancel runs nothing; Stop runs and shows Done", async () => {
  const b = bar({ picks: [0, 0, 0, 1] });
  await b.sb.sync();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  // pick the act, then Cancel (the first item of the second step): nothing runs, and no "Click again" state
  await b.sb.actions(0, id);
  assert.equal(b.runs.length, 0);
  assert.equal(b.last()?.nodes[0]?.description, "idle");
  assert.deepEqual(b.picked.map((p) => p.title), ["a: actions", "Stop a?"]);
  assert.deepEqual(b.picked[1]?.items.map((i) => i.label), ["Cancel", "Stop"]);
  // pick the act, then Stop
  await b.sb.actions(0, id);
  assert.deepEqual(b.runs, [["run", "stop", "a"]]);
  assert.equal(b.last()?.nodes[0]?.description, "Done · stopped a");
  b.clock.advance(8100);
  assert.equal(b.last()?.nodes[0]?.description, "idle");
});

test("dismissing the pick runs nothing; an act without confirm runs from the first pick, showing Running then Failed with the first line", async () => {
  let release: (r: HostRunResult) => void = () => undefined;
  const b = bar({ acts: [act({ id: "stop", label: "Stop" })], result: () => new Promise<HostRunResult>((r) => (release = r)), picks: [undefined, 0] });
  await b.sb.sync();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  await b.sb.actions(0, id);
  assert.equal(b.runs.length, 0);
  const p = b.sb.actions(0, id);
  await tick();
  assert.match(b.last()?.nodes[0]?.description ?? "", /^Running · 0 s$/);
  b.clock.advance(2000);
  assert.match(b.last()?.nodes[0]?.description ?? "", /^Running · 2 s$/);
  release({ ok: false, line: "no such session" });
  await p;
  assert.equal(b.last()?.nodes[0]?.description, "Failed · no such session");
});

test("an act that ends makes the package's sources read again (afterAct)", async () => {
  let reads = 0;
  const cfg: HostConfig = { actions: new Map(), sources: new Map([["p/x", { argv: ["x"], env: {} }]]) };
  const s = new HostSources({ config: () => cfg, capture: async () => (reads++, { ok: true, stdout: "[]" }) });
  s.watch({ package: "p", id: "x", format: "rows", columns: ["a"] }, { changed: () => undefined }, true);
  await tick();
  const before = reads;
  s.trigger("afterAct", "p");
  await tick();
  assert.equal(reads, before + 1);
});

test("sync: a tree whose source is no longer offered (unmapped after a host.json change) leaves its slot, and comes back when offered", async () => {
  const clock = new Clk();
  const shown: Array<ReadonlyArray<SlotView | undefined>> = [];
  let offered: PlacedTree[] = [placed()];
  const sb = new SideBar({
    source: { placedTrees: async () => offered, treeRows: async () => ok(ROWS) },
    port: { show: (s) => void shown.push(s), pick: async () => undefined }, identityName: () => "me", log: () => undefined, clock, now: () => clock.t,
  });
  await sb.sync();
  assert.equal(shown[shown.length - 1]?.[0]?.title, "Sessions");
  offered = [];
  await sb.sync();
  assert.deepEqual(shown[shown.length - 1]?.filter(Boolean), [], "no slot, no view, no failure row");
  offered = [placed()];
  await sb.sync();
  assert.equal(shown[shown.length - 1]?.[0]?.title, "Sessions");
});

test("a use over an unmapped host source is omitted from the frame's plan; its answer is empty", async () => {
  const { CompositionHost } = await import("../src/composition/host.js");
  const src = { package: "p", id: "sessions", format: "rows" as const, columns: ["name"] };
  const plan = { root: { package: "p", composition: "c" }, subject: { iri: "s" }, uses: [{ key: "c#b", block: "rows", requires: ["host@1"], optional: [], host: src }] };
  const mapped = (on: boolean) => {
    const config: HostConfig = { actions: new Map(), sources: new Map(on ? [["p/sessions", { argv: ["cat"], env: {} }]] : []) };
    const sources = new HostSources({ config: () => config, capture: async () => ({ ok: true, stdout: '[{"name":"a"}]' }) });
    return { ...hostOf(config), sources };
  };
  for (const on of [false, true]) {
    const posted: Array<Record<string, unknown>> = [];
    const backend = { host: mapped(on), query: async () => ({}), bytes: async () => new Uint8Array(), open: async () => "", act: async () => "cancelled" as const, run: async () => "" };
    const h = new CompositionHost(plan as never, { packages: {}, controls: new Map() } as never, backend as never, { post: (m) => posted.push(m as Record<string, unknown>), log: () => undefined });
    await h.onMessage({ type: "kton:ready" });
    const set = posted.find((m) => m["type"] === "kton:set") as { plan: { uses: Array<{ empty?: string }> } };
    assert.equal(set.plan.uses[0]?.empty, on ? undefined : "omit");
    await h.onMessage({ type: "kton:request", id: "1", cap: "query@1", args: { use: "c#b" } });
    const data = posted.find((m) => m["type"] === "kton:data") as { result: { results: { bindings: unknown[] } } };
    assert.equal(data.result.results.bindings.length, on ? 1 : 0);
  }
});

test("a Done stays on the row for 8 s whatever re-reads rebuild the rows meanwhile, even when the act is no longer offered on the new state; a new act replaces it", async () => {
  let state = "idle";
  const b = bar({ acts: [act({ id: "stop", label: "Stop", when: { column: "state", in: ["idle"] } }), act({ id: "start", label: "Start", when: { column: "state", in: ["gone"] } })], mapped: ["stop", "start"], rows: () => ROWS.map((r) => (r.name === "a" ? { ...r, state } : r)), picks: [0, 0] });
  await b.sb.sync();
  b.sb.visible(0, true);
  await tick();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  // Stop ends Done; the afterAct re-read finds the row `gone`, where Stop is no longer offered
  state = "gone";
  await b.sb.actions(0, id);
  assert.deepEqual(b.runs, [["run", "stop", "a"]]);
  await tick();
  await tick();
  b.clock.advance(500);
  assert.equal(b.last()?.nodes[0]?.description, "Done · stopped a", "the re-read rebuilt the rows (the row is gone now), and Done is still there");
  assert.equal(b.last()?.nodes[0]?.contextValue, "acts", "Start is offered on the new state");
  b.clock.advance(7000);
  assert.equal(b.last()?.nodes[0]?.description, "Done · stopped a", "still there at 7.5 s");
  b.clock.advance(600);
  assert.equal(b.last()?.nodes[0]?.description, "gone", "the plain state after 8 s");
  // a new act on the row replaces a state that is still showing
  await b.sb.actions(0, id);
  assert.equal(b.runs.length, 2);
  assert.equal(b.last()?.nodes[0]?.description, "Done · stopped a");
});

const failing = (rows: () => unknown, extra: Partial<Parameters<typeof bar>[0]> = {}) =>
  bar({ acts: [act({ id: "stop", label: "Stop" })], result: async () => ({ ok: false, line: "no such session" }), rows, picks: [0, 0, 0], ...extra });

test("Failed stays past 8 s until a read shows the row changed; Done keeps its 8 s", async () => {
  let state = "idle";
  const b = failing(() => ROWS.map((r) => (r.name === "a" ? { ...r, state } : r)));
  await b.sb.sync();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  await b.sb.actions(0, id);
  assert.equal(b.last()?.nodes[0]?.description, "Failed · no such session");
  // a read that finds the row unchanged does not clear it, and time does not either
  await b.sb.refresh(0);
  b.clock.advance(60_000);
  assert.equal(b.last()?.nodes[0]?.description, "Failed · no such session");
  // a read that shows the row changed does
  state = "busy";
  await b.sb.refresh(0);
  assert.equal(b.last()?.nodes[0]?.description, "busy");
});

test("Failed also goes when the row's Actions… pick is opened again", async () => {
  const b = failing(() => ROWS, { picks: [0, undefined] });
  await b.sb.sync();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  await b.sb.actions(0, id);
  assert.equal(b.last()?.nodes[0]?.description, "Failed · no such session");
  await b.sb.actions(0, id);
  assert.equal(b.last()?.nodes[0]?.description, "idle");
});

test("the pick's CLI shows the program as typed: the basename when it resolves on the act's PATH to the same file, else as mapped", () => {
  const dir = mkdtempSync(join(tmpdir(), "typed-"));
  const bin = join(dir, "bin");
  const other = join(dir, "other");
  mkdirSync(bin);
  mkdirSync(other);
  writeFileSync(join(bin, "tool"), "#!/bin/sh\n");
  chmodSync(join(bin, "tool"), 0o755);
  writeFileSync(join(other, "tool"), "#!/bin/sh\n# another\n");
  chmodSync(join(other, "tool"), 0o755);
  symlinkSync(join(bin, "tool"), join(dir, "link"));
  assert.equal(programAsTyped(join(bin, "tool"), { PATH: `x:${bin}` }), "tool", "found on the PATH as the same file");
  assert.equal(programAsTyped(join(bin, "tool"), { PATH: `${other}:${bin}` }), join(bin, "tool"), "an earlier directory has another tool: typing tool would run that one");
  assert.equal(programAsTyped(join(other, "tool"), { PATH: `${bin}` }), join(other, "tool"), "another file of that name wins on the PATH: as mapped");
  assert.equal(programAsTyped(join(bin, "tool"), { PATH: other }), join(bin, "tool"), "not on the PATH: as mapped");
  assert.equal(programAsTyped(join(dir, "link"), { PATH: bin }), join(dir, "link"), "a link named otherwise: the basename `link` is not on the PATH");
  assert.equal(programAsTyped("cockpit", { PATH: "" }), "cockpit", "already a bare name");
  // in the pick
  const cfg: HostConfig = { actions: new Map([["p/stop", { argv: [join(bin, "tool"), "stop", "${name}"], env: { PATH: bin } }]]), sources: new Map() };
  const o = offeredActs(placed({ acts: [act({ id: "stop", label: "Stop" })] }), ROWS[0] as never, hostOf(cfg));
  assert.equal(o[0]?.cli, "tool stop a");
  const full = new Map([["p/stop", { argv: [join(bin, "tool"), "stop", "${name}"], env: { PATH: other } }]]);
  assert.equal(offeredActs(placed({ acts: [act({ id: "stop", label: "Stop" })] }), ROWS[0] as never, hostOf({ actions: full, sources: new Map() }))[0]?.cli, `${join(bin, "tool")} stop a`);
});

test("the pick's placeholder does not repeat its title", () => {
  const src = readFileSync(join(process.cwd(), "src", "side-bar-vscode.ts"), "utf8");
  assert.match(src, /placeHolder: "Type to filter"/);
  assert.ok(!/placeHolder: title/.test(src));
});

test("one row snapshot at pick time: the line shown, the confirm step and the run agree even when the row changes meanwhile", async () => {
  let state = "idle";
  const b = bar({
    acts: [act({ id: "stop", label: "Stop", confirm: true, holes: { name: "row.state" }, when: { column: "state", in: ["idle", "busy"] } })],
    rows: () => ROWS.map((r) => (r.name === "a" ? { ...r, state } : r)),
    picks: [0, 1],
    onPick: async (n) => { if (n === 1) { state = "busy"; await b.sb.refresh(0); } },
  });
  await b.sb.sync();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  await b.sb.actions(0, id);
  assert.match(b.picked[0]?.items[0]?.detail ?? "", /run stop idle$/);
  assert.deepEqual(b.runs, [["run", "stop", "idle"]], "ran the line that was shown");
});

test("the host checks `when` again on the row as it is now: if it no longer holds, nothing runs and the row says so", async () => {
  let state = "idle";
  const b = bar({
    acts: [act({ id: "stop", label: "Stop", when: { column: "state", in: ["idle"] } })],
    rows: () => ROWS.map((r) => (r.name === "a" ? { ...r, state } : r)),
    picks: [0],
    onPick: async () => { state = "busy"; await b.sb.refresh(0); },
  });
  await b.sb.sync();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  await b.sb.actions(0, id);
  assert.equal(b.runs.length, 0, "nothing ran");
  assert.equal(b.last()?.nodes[0]?.description, "Failed · Stop is no longer offered on this row");
});

test("reread: a query tree reads again, a host-source tree keeps its own policy; a moved event matches the tree's read set", async () => {
  const clock = new Clk();
  let reads = 0;
  let rowsNow = ROWS;
  const shown: Array<ReadonlyArray<SlotView | undefined>> = [];
  const q = placed({ key: "p/q", composition: "q", title: "Q", query: true, tree: { label: "name", badge: { count: "rows" } }, reads: { everything: false, graphs: new Set(["urn:g"]), scopes: new Set() } });
  delete (q as { source?: unknown }).source;
  const h = placed({ key: "p/h", composition: "h", title: "H" });
  const sb = new SideBar({
    source: { placedTrees: async () => [q, h], treeRows: async (x) => (x.query ? (reads++, ok(rowsNow)) : ok([])) },
    port: { show: (s) => void shown.push(s), pick: async () => undefined }, identityName: () => "me", log: () => undefined, clock, now: () => clock.t,
  });
  await sb.sync();
  const first = reads;
  assert.equal(sb.reread(), 1, "one query tree");
  await tick();
  assert.equal(reads, first + 1, "read again");
  rowsNow = ROWS.slice(0, 1);
  sb.reread();
  await tick();
  assert.equal(shown[shown.length - 1]?.[1]?.description, "1", "the count follows the rows (slot 1: h sorts before q)");
  const { Learned } = await import("../src/events.js");
  const learned = new Learned();
  const ev = (graphs: string[]) => ({ slot: "s", all: false, scopes: [], graphs });
  assert.equal(sb.moved(ev(["urn:other"]), learned), 0, "a graph it does not read");
  assert.equal(sb.moved(ev(["urn:g"]), learned), 1, "a graph it reads");
});

test("reread: overlapping reads show the newest one started; an older answer that arrives later is dropped", async () => {
  const clock = new Clk();
  const shown: Array<ReadonlyArray<SlotView | undefined>> = [];
  const logs: string[] = [];
  const q = placed({ key: "p/q", composition: "q", title: "Q", query: true, tree: { label: "name", badge: { count: "rows" } }, reads: { everything: true, graphs: new Set(), scopes: new Set() } });
  delete (q as { source?: unknown }).source;
  // each read waits until the test answers it, in the order the test chooses
  const pending: Array<(rows: typeof ROWS) => void> = [];
  let first = true;
  const sb = new SideBar({
    source: {
      placedTrees: async () => [q],
      treeRows: (x) => {
        if (first) { first = false; return Promise.resolve(ok(ROWS)); }
        return new Promise((res) => pending.push((rows) => res(ok(rows))));
      },
    },
    port: { show: (s) => void shown.push(s), pick: async () => undefined }, identityName: () => "me", log: (l) => void logs.push(l), clock, now: () => clock.t,
  });
  await sb.sync();
  sb.reread(); // the older read
  sb.reread(); // the newer read
  await tick();
  assert.equal(pending.length, 2, "two reads are running");
  pending[1]?.(ROWS.slice(0, 1)); // the newer answers first: 1 row
  await tick();
  pending[0]?.(ROWS); // the older answers later: all rows
  await tick();
  assert.equal(shown[shown.length - 1]?.[0]?.description, "1", "the newer answer stays shown");
  assert.equal(logs.filter((l) => /: \d+ rows$/.test(l)).at(-1), "side bar: Q: 1 rows", "the log ends with the newer count");
});

test("the view's description is logged once per change, by the tree's title", async () => {
  const clock = new Clk();
  let rowsNow = ROWS;
  const logs: string[] = [];
  const q = placed({ key: "p/q", composition: "q", title: "Q", query: true, tree: { label: "name", badge: { count: "rows" } } });
  delete (q as { source?: unknown }).source;
  const sb = new SideBar({
    source: { placedTrees: async () => [q], treeRows: async () => ok(rowsNow) },
    port: { show: () => undefined, pick: async () => undefined }, identityName: () => "me", log: (l) => logs.push(l), clock, now: () => clock.t,
  });
  await sb.sync();
  sb.reread();
  await tick();
  rowsNow = ROWS.slice(0, 1);
  sb.reread();
  await tick();
  rowsNow = [];
  sb.reread();
  await tick();
  assert.deepEqual(logs.filter((l) => /description/.test(l)), ["side bar: Q: description none", "side bar: Q: description 3", "side bar: Q: description 1", "side bar: Q: description none"]);
});

test("a hidden composition (kton.sideBar.hide) takes no slot and is never read; the row count is logged once per change", async () => {
  const clock = new Clk();
  let rowsNow = ROWS;
  let reads = 0;
  const logs: string[] = [];
  const shown: Array<ReadonlyArray<SlotView | undefined>> = [];
  let hide: string[] = ["p/q"];
  const q = placed({ key: "p/q", composition: "q", title: "Q", query: true, tree: { label: "name" } });
  delete (q as { source?: unknown }).source;
  const sb = new SideBar({
    source: { placedTrees: async () => [q], treeRows: async () => (reads++, ok(rowsNow)) },
    port: { show: (s) => void shown.push(s), pick: async () => undefined }, identityName: () => "me", log: (l) => logs.push(l), hidden: () => hide, clock, now: () => clock.t,
  });
  await sb.sync();
  assert.equal(reads, 0, "never read");
  assert.deepEqual(shown[shown.length - 1]?.filter(Boolean), []);
  hide = [];
  await sb.sync();
  await tick();
  assert.equal(shown[shown.length - 1]?.[0]?.title, "Q");
  rowsNow = ROWS.slice(0, 1);
  sb.reread();
  await tick();
  sb.reread();
  await tick();
  assert.deepEqual(logs.filter((l) => /rows$/.test(l)), ["side bar: Q: 3 rows", "side bar: Q: 1 rows"], "once per change");
});

// a session opened in a tab (11.12., ui-design's words): the acts in the row's Actions… pick and the held state in its description
const tabsOf = (open: string[] = [], available = true) => ({ available: () => available, isOpen: (s: string) => open.includes(s), focus: () => true, open: async () => undefined, sendBack: () => undefined });

test("session tabs: a tree naming its session column offers Open conversation on every running row when the cockpit can open a session; never Actions…", () => {
  const p = placed({ tree: { label: "name", description: "state", bySurface: "name" } });
  const b = buildTree(0, p, ok(ROWS), { me: "me", tabs: tabsOf() });
  assert.deepEqual(b.nodes.map((n) => n.contextValue), ["session conversation", "session conversation", "session conversation"]);
  const none = buildTree(0, p, ok(ROWS), { me: "me", tabs: tabsOf([], false) });
  assert.deepEqual(none.nodes.map((n) => n.contextValue), [undefined, undefined, undefined], "a cockpit without session.open (and no attach): no button, no menu");
  const noColumn = buildTree(0, placed(), ok(ROWS), { me: "me", tabs: tabsOf() });
  assert.deepEqual(noColumn.nodes.map((n) => n.contextValue), [undefined, undefined, undefined], "a tree without a session column: nothing offered");
});

test("session tabs: a session open here says so in its description, in place of taken by you", () => {
  const p = placed({ tree: { label: "name", description: "state", bySurface: "name" } });
  const held = new Map([["a", { by: "me", state: "held" as const }], ["b", { by: "me", state: "held" as const }]]);
  const b = buildTree(0, p, ok(ROWS), { me: "me", tabs: tabsOf(["a"]), scope: { sessions: undefined, held, isMe: (x) => x === "me" } });
  assert.equal(b.nodes[0]?.description, "● running · open in a tab here");
  assert.equal(b.nodes[1]?.description, "● running · busy · taken by you");
});

test("session tabs: the conversation's command lines (take then open; handover then release)", () => {
  assert.equal(tabCli("s-a", false, "window-a"), "cockpit session take s-a --as window-a; cockpit session open s-a");
  assert.equal(tabCli("s-a", true, "w"), "cockpit session handover s-a; cockpit session release s-a");
});

test("a session moved (a tab closed, a take ended): a tree naming its session column reads its rows again; other trees do not", async () => {
  let state = "stopped";
  const rows = () => ROWS.map((r) => (r.name === "a" ? { ...r, state } : r));
  const b = bar({ rows, bySurface: "name" });
  await b.sb.sync();
  await tick();
  assert.equal(b.last()?.nodes[0]?.description, "— stopped");
  // the lane is back in tmux: the module says idle now
  state = "idle";
  await b.sb.refreshSessions();
  assert.equal(b.last()?.nodes[0]?.description, "● running");
  const other = bar({ rows });
  await other.sb.sync();
  await tick();
  state = "busy";
  await other.sb.refreshSessions();
  assert.equal(other.last()?.nodes[0]?.description, "idle", "a tree without a session column is not read again");
});

test("a session's folder on its row: a dir, cwd or folder column with an absolute path; none otherwise", () => {
  assert.equal(sessionDir({ session: "s-a", dir: "/work/lane-a" }), "/work/lane-a");
  assert.equal(sessionDir({ session: "s-a", cwd: "/work/lane-b" }), "/work/lane-b");
  assert.equal(sessionDir({ session: "s-a", dir: "lane-a", folder: "/work/lane-c" }), "/work/lane-c");
  assert.equal(sessionDir({ session: "s-a", path: "/work/lane-a" }), undefined);
});

test("a tree whose question answers no rows says so: one line 'Nothing here for <name>', never a blank view (a tree with rows has no such line: the sync test)", async () => {
  const b = bar({ rows: () => [] });
  await b.sb.sync();
  await tick();
  assert.deepEqual(b.last()?.nodes.map((n) => [n.id, n.label]), [["slot0:empty", "Nothing here for me"]]);
});

test("a tree that asks a question says 'Reading…' until its first answer, never blank", async () => {
  let release: (v: unknown) => void = () => undefined;
  const gate = new Promise((r) => (release = r));
  const b = bar({ rows: () => [] });
  const orig = b.sources.answer.bind(b.sources);
  b.sources.answer = (async (...a: Parameters<typeof orig>) => (await gate, orig(...a))) as typeof b.sources.answer;
  const synced = b.sb.sync();
  await tick();
  assert.deepEqual(b.last()?.nodes.map((n) => n.label), ["Reading…"]);
  release(undefined);
  await synced;
  await tick();
  await tick();
  assert.deepEqual(b.last()?.nodes.map((n) => n.label), ["Nothing here for me"]);
});

// ---- session rows (the workgroup's yardstick, 16.12.): a click opens the lane in a terminal; the buttons are Open in terminal,
// Background, Start and Open conversation, each only where it applies, each with its CLI line in the row's tooltip

const SESSION_ACTS = [
  act({ id: "start", label: "Start", when: { column: "state", in: ["stopped"] } }),
  act({ id: "stop", label: "Stop", confirm: true, when: { column: "state", in: ["idle", "busy"] } }),
  act({ id: "attach", label: "Attach", kind: "terminal", when: { column: "state", in: ["idle", "busy"] } }),
  act({ id: "logs", label: "Logs" }),
];
const SESSION_ROWS = [
  { name: "a", state: "idle", surface: "s1", owner: "me", up: "", n: "" },
  { name: "b", state: "busy", surface: "s1", owner: "you", up: "", n: "", attached: "true" },
  { name: "d", state: "stopped", surface: "s1", owner: "me", up: "", n: "" },
];
const MAPPED = ["start", "stop", "attach", "logs"];
const attachOf = (o: { available?: boolean; attached?: string[] } = {}) => {
  const calls: string[] = [];
  const attached = new Set(o.attached ?? []);
  const a: SessionAttach = {
    available: () => o.available ?? true,
    isAttached: (s) => attached.has(s),
    attach: async (s, lane, title) => void calls.push(`attach ${s} ${lane} ${title ?? ""}`.trim()),
    detach: async (s) => (calls.push(`detach ${s}`), attached.delete(s)),
  };
  return { a, calls };
};
const sessionTree = (o: { attach?: SessionAttach; tabs?: SessionTabs; rows?: unknown[]; scope?: SurfaceScope; openFor?: (s: string, l: string) => readonly Record<string, string>[]; here?: string; description?: string[] } = {}) =>
  buildTree(0, placed({ acts: SESSION_ACTS, tree: { label: "name", description: o.description ?? ["state"], bySurface: "name" } }), ok((o.rows ?? SESSION_ROWS) as never), { me: "me", host: hostOf(cfgOf(...MAPPED)), tabs: o.tabs ?? tabsOf(), ...(o.attach ? { attach: o.attach } : {}), ...(o.scope ? { scope: o.scope } : {}), ...(o.openFor ? { openFor: o.openFor } : {}), ...(o.here ? { here: o.here } : {}) });

test("session rows: only the workgroup's buttons, each where it applies (Open in terminal: running; Background: our terminal open; Start: not started; Open conversation; Stop: running, the package's stop offered), never Hand back or More", () => {
  const b = sessionTree({ attach: attachOf({ attached: ["a"] }).a });
  assert.deepEqual(b.nodes.map((n) => n.contextValue), ["session open-terminal background conversation stop click", "session open-terminal conversation stop click", "session start"]);
  assert.deepEqual(b.nodes[0]?.command, { id: ATTACH_CMD, args: [b.nodes[0]?.id] }, "a click (or Enter) on a running lane opens it in a terminal");
  assert.equal(b.nodes[2]?.command, undefined, "a not-started row has no click");
  assert.equal(b.nodes[0]?.accessibilityLabel, "a, ● running · attached; actions: Open in terminal, Background, Open conversation, Stop");
  const noAttach = sessionTree({ attach: attachOf({ available: false }).a });
  assert.deepEqual(noAttach.nodes.map((n) => n.contextValue), ["session conversation stop", "session conversation stop", "session start"], "no attach: no terminal button, no click; the package's own Attach is never a button");
  const here = sessionTree({ attach: attachOf().a, tabs: tabsOf(["a"]) });
  assert.equal(here.nodes[0]?.contextValue, "session open-terminal stop click", "open in a tab here: no second Open conversation; the click shows the tab");
  assert.ok(!b.nodes.some((n) => /(^| )(acts|act-stop|tab-back|more)( |$)/.test(n.contextValue ?? "")));
  assert.deepEqual(Object.keys(ROW_BUTTONS), ["open-terminal", "background", "start", "conversation", "stop"]);
});

test("session rows: the tooltip lists each button with its CLI line (Background: what it does) and ends with the click's line; a not-started row has no click line", () => {
  const b = sessionTree({ attach: attachOf({ attached: ["a"] }).a });
  const tip = b.nodes[0]?.tooltip ?? "";
  assert.ok(tip.includes("Open in terminal\nCLI: cockpit session attach a"), tip);
  assert.ok(tip.includes("Background\ncloses this window's terminal: the lane keeps running"), tip);
  assert.ok(tip.includes("Open conversation\nCLI: cockpit session take a --as me; cockpit session open a"), tip);
  assert.ok(tip.includes("Stop: ends the session (asks first)\nCLI: run stop a"), tip);
  assert.ok(!/run logs|run attach/.test(tip), "no other act of the package");
  assert.equal(tip.split("\n").pop(), "Click: open in terminal · CLI: cockpit session attach a");
  const d = b.nodes[2]?.tooltip ?? "";
  assert.ok(d.includes("Start\nCLI: run start d"));
  assert.ok(!d.includes("Open conversation"), "not on a lane that is not up");
  assert.ok(!/Click:/.test(d), "no click on a not-started row");
  const noAttach = sessionTree({ attach: attachOf({ available: false }).a });
  assert.equal(noAttach.nodes[0]?.tooltip?.split("\n").pop(), "Click: selects the row (this cockpit has no session attach)");
  assert.equal(sessionTree({ tabs: tabsOf(["a"]) }).nodes[0]?.tooltip?.split("\n").pop(), "Click: show its conversation tab");
  assert.equal(clickLine("x", { tabHere: false, attach: true, stopped: true }), undefined);
});

test("session rows: the row text says the state (● running / — stopped), @host when another machine, N open with a mail icon and the messages in the tooltip, then the other columns", () => {
  assert.equal(runStateText({ state: "idle" }), "● running");
  assert.equal(runStateText({ state: "busy" }), "● running · busy");
  assert.equal(runStateText({ state: "stopped" }), "— stopped");
  assert.equal(runStateText({ state: "prompt" }), "● running · waiting for you");
  assert.equal(runStateText({ state: "held" }), "● running · held");
  const pr = sessionTree({ rows: [{ name: "p", state: "prompt" }], attach: attachOf().a });
  assert.equal(pr.nodes[0]?.description, "● running · waiting for you");
  assert.ok((pr.nodes[0]?.tooltip ?? "").includes("state: prompt"), "the tooltip keeps the module's word");
  assert.equal(runStateText({}), undefined);
  assert.equal(otherHost({ host: "box2" }, undefined, "box1"), "box2");
  assert.equal(otherHost({ host: "box1.example" }, undefined, "BOX1"), undefined, "this machine: nothing");
  assert.equal(otherHost({}, "box3", "box1"), "box3", "the session tree's machine");
  assert.equal(otherHost({}, undefined, "box1"), undefined);
  const msgs = [{ msg: "m1", title: "Please rerun", from: "lane-x", area: "qa", to: "a" }, { msg: "m2", title: "Look", from: "lane-y", area: "ops", to: "a" }];
  const rows = [{ name: "a", state: "idle", wakes: "3 waiting", host: "far" }, { name: "d", state: "stopped", wakes: "" }];
  const b = sessionTree({ rows, description: ["state", "wakes"], openFor: (s) => (s === "a" ? msgs : []), here: "near", attach: attachOf().a });
  assert.equal(b.nodes[0]?.description, "● running · @far · 2 open · 3 waiting");
  assert.equal(b.nodes[0]?.icon, "mail");
  assert.ok((b.nodes[0]?.tooltip ?? "").includes("2 open messages:\n  Please rerun · from lane-x · qa\n  Look · from lane-y · ops"));
  assert.equal(b.nodes[1]?.description, "— stopped");
  assert.equal(b.nodes[1]?.icon, undefined);
  assert.ok((b.nodes[0]?.tooltip ?? "").includes("state: idle"), "the module's word stays in the tooltip");
});

test("session rows: a row whose id column is empty has no conversation to open; without an id column it is assumed", () => {
  assert.equal(hasConversation({ name: "a" }), true);
  assert.equal(hasConversation({ name: "a", id: "c-1" }), true);
  assert.equal(hasConversation({ name: "a", id: "" }), false);
  const b = sessionTree({ rows: [{ name: "a", state: "idle", id: "" }], attach: attachOf().a });
  assert.equal(b.nodes[0]?.contextValue, "session open-terminal stop click");
});

test("session rows: an attached terminal (the module's attached column, or this window's own) says attached, and the tooltip says what it holds", () => {
  const b = sessionTree({ attach: attachOf({ attached: ["a"] }).a });
  assert.equal(b.nodes[0]?.description, "● running · attached", "ours");
  assert.equal(b.nodes[1]?.description, "● running · busy · attached", "elsewhere");
  assert.equal(b.nodes[2]?.description, "— stopped");
  assert.ok(b.nodes[0]?.tooltip?.includes("A terminal is attached: posts wait until it is closed"));
  assert.ok(!b.nodes[2]?.tooltip?.includes("A terminal is attached"));
  const st = sessionTree({ rows: [{ name: "e", state: "attached" }], attach: attachOf().a });
  assert.equal(st.nodes[0]?.description, "● running · attached", "never twice");
});

test("package.json: each row button is an inline entry shown by its contextValue token, titled as the button, in the same order, and in the context menu (keyboard); the click is no button; other trees keep Actions…", () => {
  const pj = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { commands: Array<{ command: string; title: string; icon?: string }>; menus: Record<string, Array<{ command: string; when: string; group: string }>> } };
  const items = pj.contributes.menus["view/item/context"] ?? [];
  const inline = items.filter((m) => m.group.startsWith("inline") && /tree\[1-6\]/.test(m.when));
  Object.entries(ROW_BUTTONS).forEach(([token, b], i) => {
    const cmd = pj.contributes.commands.find((c) => c.command === b.command);
    assert.equal(cmd?.title, b.title, token);
    assert.equal(cmd?.icon, b.icon, token);
    const entry = inline.find((m) => m.command === b.command);
    assert.ok(entry?.when.includes(`viewItem =~ /(^| )${token}( |$)/`), token);
    assert.equal(entry?.group, `inline@${i + 1}`, token);
    assert.ok(items.some((m) => m.command === b.command && m.group.startsWith("1_actions")), `${token} is in the context menu too (keyboard)`);
  });
  assert.ok(!items.some((m) => m.command === ATTACH_CMD), "the click is no menu entry: Open in terminal is");
  assert.ok(inline.some((m) => m.command === ACTIONS_CMD && m.when.includes(" )acts(")));
  for (const gone of ["treeTabOpen", "treeTabBack", "treeAttachAct", "treeMore"]) assert.ok(!pj.contributes.commands.some((c) => c.command === `ktonWorkbench.${gone}`), gone);
});

test("a click on a session row: a running lane opens in a terminal named '<surface> · <lane>'; a not-started one opens nothing; a row open in a tab here shows its tab; without attach nothing happens", async () => {
  const at = attachOf();
  const focused: string[] = [];
  const tabs = { ...tabsOf(["b"]), focus: (s: string) => (focused.push(s), true) };
  const scope: SurfaceScope = { sessions: undefined, held: new Map(), surfaceOf: new Map([["a", "Core"]]) };
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: at.a, tabs, acts: SESSION_ACTS, mapped: MAPPED, scope });
  await b.sb.sync();
  await tick();
  const [a, bb, d] = (b.last()?.nodes ?? []).map((n) => n.id);
  await b.sb.click(0, a as string);
  assert.deepEqual(at.calls, ["attach a a Core · a"]);
  await b.sb.button(0, a as string, "open-terminal");
  assert.deepEqual(at.calls, ["attach a a Core · a", "attach a a Core · a"], "the button is the click (the terminal reuses itself: session-attach tests)");
  await b.sb.click(0, d as string);
  assert.equal(at.calls.length, 2, "a not-started lane is never started by a click");
  await b.sb.click(0, bb as string);
  assert.deepEqual(focused, ["b"]);
  assert.equal(b.runs.length, 0, "no package act ran");
  const none = attachOf({ available: false });
  const c = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: none.a, acts: SESSION_ACTS, mapped: MAPPED });
  await c.sb.sync();
  await tick();
  await c.sb.click(0, c.last()?.nodes[0]?.id as string);
  assert.deepEqual(none.calls, []);
});

test("Background closes this window's terminal (it detaches; the lane keeps running); Start runs the package's start on a not-started row", async () => {
  const at = attachOf({ attached: ["a"] });
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: at.a, acts: SESSION_ACTS, mapped: MAPPED, result: async () => ({ ok: true, line: "started d" }) });
  await b.sb.sync();
  await tick();
  const [a, , d] = (b.last()?.nodes ?? []).map((n) => n.id);
  await b.sb.button(0, a as string, "background");
  assert.deepEqual(at.calls, ["detach a"]);
  assert.ok(b.logs.includes("session a: its terminal here was closed (background): the lane keeps running"));
  assert.equal(b.runs.length, 0, "nothing stopped");
  await b.sb.button(0, d as string, "start");
  assert.deepEqual(b.runs, [["run", "start", "d"]]);
  assert.equal(b.last()?.nodes[2]?.description, "Done · started d");
});

test("session row buttons: a Failed note stays until an act on the row is chosen again", async () => {
  const b = failing(() => SESSION_ROWS, { bySurface: "name", acts: [act({ id: "start", label: "Start", confirm: true, when: { column: "state", in: ["stopped"] } })], mapped: ["start"], picks: [1, 0] });
  await b.sb.sync();
  await tick();
  const d = b.last()?.nodes[2]?.id as string;
  await b.sb.button(0, d, "start");
  assert.equal(b.last()?.nodes[2]?.description, "Failed · no such session");
  b.clock.advance(60_000);
  assert.equal(b.last()?.nodes[2]?.description, "Failed · no such session");
  await b.sb.button(0, d, "start");
  assert.equal(b.last()?.nodes[2]?.description, "— stopped");
});

// Stop (bb2): only Stop in the pane ends a session. Offered where the package's stop act is (mapped, its when holds) on a running
// lane; always asked first, naming the lane; run once through the act; a refusal is its Failed line, never retried
const STOP_TITLE = (lane: string) => `Stop ${lane}? Its session ends; its messages wait until it is started again.`;

test("Stop: on a running row where the package's stop is offered, after Background and Open conversation; not on a not-started row (Start is), and not when stop is unmapped or its when does not hold", async () => {
  const b = sessionTree({ attach: attachOf({ attached: ["a"] }).a });
  assert.deepEqual(b.nodes.map((n) => n.contextValue), ["session open-terminal background conversation stop click", "session open-terminal conversation stop click", "session start"]);
  assert.ok(!(b.nodes[2]?.tooltip ?? "").includes("Stop"), "no Stop on a not-started row");
  // the workgroup's states: running, attached, held, prompt all offer Stop where the act's when lists them; stopped does not
  const wg = [act({ id: "start", label: "Start", when: { column: "state", in: ["stopped"] } }), act({ id: "stop", label: "Stop", confirm: true, when: { column: "state", in: ["idle", "busy", "attached", "held", "prompt"] } })];
  const rows = ["idle", "busy", "attached", "held", "prompt", "stopped", "running"].map((state) => ({ name: `l-${state}`, state }));
  const states = buildTree(0, placed({ acts: wg, tree: { label: "name", description: ["state"], bySurface: "name" } }), ok(rows as never), { me: "me", host: hostOf(cfgOf("start", "stop")), tabs: tabsOf() });
  assert.deepEqual(states.nodes.map((n) => /(^| )stop( |$)/.test(n.contextValue ?? "")), [true, true, true, true, true, false, false], "Stop where the act's when holds, never on stopped");
  // a stop with no when is offered on every row, yet a not-started row still shows Start only: nothing to stop
  const any = buildTree(0, placed({ acts: [wg[0] as TreeAct, act({ id: "stop", label: "Stop" })], tree: { label: "name", description: ["state"], bySurface: "name" } }), ok(rows as never), { me: "me", host: hostOf(cfgOf("start", "stop")), tabs: tabsOf() });
  assert.equal(any.nodes[5]?.contextValue, "session start", "a not-started row: Start, never Stop");
  assert.equal(any.nodes[0]?.contextValue, "session conversation stop");
  // unmapped: no Stop anywhere
  const un = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: attachOf().a, acts: SESSION_ACTS, mapped: ["start", "attach", "logs"] });
  await un.sb.sync();
  await tick();
  assert.deepEqual(un.last()?.nodes.map((n) => n.contextValue), ["session open-terminal click", "session open-terminal click", "session start"]);
  await un.sb.button(0, un.last()?.nodes[0]?.id as string, "stop");
  assert.deepEqual([un.picked.length, un.runs.length], [0, 0], "an unmapped stop asks nothing and runs nothing");
});

test("Stop asks first, naming the lane (Cancel first): Cancel or dismissing runs nothing; Stop runs the package's stop once with the session filled, and the afterAct read shows the row not started, with Start", async () => {
  let state = "idle";
  const b = bar({ rows: () => SESSION_ROWS.map((r) => (r.name === "a" ? { ...r, state } : r)), bySurface: "name", attach: attachOf().a, acts: SESSION_ACTS, mapped: MAPPED, picks: [0, undefined, 1], result: async () => ((state = "stopped"), { ok: true, line: "stopped a" }) });
  await b.sb.sync();
  b.sb.visible(0, true);
  await tick();
  const a = b.last()?.nodes[0]?.id as string;
  await b.sb.button(0, a, "stop");
  assert.deepEqual(b.runs, [], "Cancel runs nothing");
  assert.deepEqual(b.picked.map((p) => p.title), [STOP_TITLE("a")]);
  assert.deepEqual(b.picked[0]?.items.map((i) => i.label), ["Cancel", "Stop"]);
  await b.sb.button(0, a, "stop");
  assert.deepEqual(b.runs, [], "dismissing the confirm runs nothing");
  await b.sb.button(0, a, "stop");
  assert.deepEqual(b.runs, [["run", "stop", "a"]], "run once, the session filled");
  assert.equal(b.picked.length, 3, "one confirm per Stop, even for an act that declares confirm");
  await tick();
  await tick();
  b.clock.advance(8100);
  assert.equal(b.last()?.nodes[0]?.contextValue, "session start", "the row is read again: not started, Start offered, no Stop");
  assert.equal(b.last()?.nodes[0]?.description, "— stopped");
});

test("Stop is asked even when the act declares no confirm", async () => {
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", acts: [act({ id: "stop", label: "Stop", when: { column: "state", in: ["idle", "busy"] } })], mapped: ["stop"], picks: [0] });
  await b.sb.sync();
  await tick();
  await b.sb.button(0, b.last()?.nodes[1]?.id as string, "stop");
  assert.deepEqual(b.picked.map((p) => p.title), [STOP_TITLE("b")]);
  assert.deepEqual(b.runs, []);
});

test("Stop: the module's refusal (busy) shows as the act's Failed line and is not retried", async () => {
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", acts: SESSION_ACTS, mapped: MAPPED, picks: [1], result: async () => ({ ok: false, line: "session.busy: b is working; stop it when it is idle" }) });
  await b.sb.sync();
  await tick();
  await b.sb.button(0, b.last()?.nodes[1]?.id as string, "stop");
  assert.deepEqual(b.runs, [["run", "stop", "b"]]);
  assert.equal(b.last()?.nodes[1]?.description, "Failed · session.busy: b is working; stop it when it is idle");
  b.clock.advance(60_000);
  await tick();
  assert.equal(b.runs.length, 1, "never retried");
  assert.equal(b.last()?.nodes[1]?.description, "Failed · session.busy: b is working; stop it when it is idle", "the refusal stays");
});

test("Open conversation: opens with the row's surface; a terminal attached elsewhere is said before anything opens, and nothing is taken", async () => {
  const opened: string[] = [];
  const tabs = { ...tabsOf(), open: async (s: string, _l: string, _d?: string, surface?: string) => void opened.push(`${s} ${surface ?? ""}`) };
  const scope: SurfaceScope = { sessions: undefined, held: new Map(), surfaceOf: new Map([["a", "Core"]]) };
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: attachOf().a, tabs, acts: SESSION_ACTS, mapped: MAPPED, scope });
  await b.sb.sync();
  await tick();
  const [a, bb] = (b.last()?.nodes ?? []).map((n) => n.id);
  await b.sb.button(0, a as string, "conversation");
  assert.deepEqual(opened, ["a Core"]);
  await b.sb.button(0, bb as string, "conversation");
  assert.deepEqual(opened, ["a Core"], "not opened");
  assert.deepEqual(b.statuses, ["b has a terminal attached elsewhere: detach it there first"]);
});

test("Open conversation after closing this window's terminal: the rows are read every 500 ms until the module no longer says attached, then it opens (logged)", async () => {
  const at = attachOf({ attached: ["a"] });
  const opened: string[] = [];
  const waits: number[] = [];
  let still = 0;
  const tabs = { ...tabsOf(), open: async (s: string) => void opened.push(s) };
  // the module still lists the terminal's client for two more reads after it closed
  const rows = () => SESSION_ROWS.map((r) => (r.name === "a" ? { ...r, attached: at.calls.includes("detach a") && still++ < 2 ? "1" : "0" } : r));
  const b = bar({ rows, bySurface: "name", attach: at.a, tabs, acts: SESSION_ACTS, mapped: MAPPED, wait: async (ms) => void waits.push(ms) });
  await b.sb.sync();
  await tick();
  await b.sb.button(0, b.last()?.nodes[0]?.id as string, "conversation");
  assert.deepEqual(waits, [500, 500]);
  assert.deepEqual(opened, ["a"], "opened once the module no longer says attached");
  assert.ok(b.logs.includes("session a: closed the attached terminal of a before opening its conversation"));
  assert.deepEqual(b.statuses, []);
});

test("Open conversation after closing this window's terminal: still attached after 10 s says so and takes nothing", async () => {
  const at = attachOf({ attached: ["a"] });
  const opened: string[] = [];
  const waits: number[] = [];
  const tabs = { ...tabsOf(), open: async (s: string) => void opened.push(s) };
  const rows = () => SESSION_ROWS.map((r) => (r.name === "a" ? { ...r, attached: "true" } : r));
  const b = bar({ rows, bySurface: "name", attach: at.a, tabs, acts: SESSION_ACTS, mapped: MAPPED, wait: async (ms) => void waits.push(ms) });
  await b.sb.sync();
  await tick();
  await b.sb.button(0, b.last()?.nodes[0]?.id as string, "conversation");
  assert.deepEqual(at.calls, ["detach a"]);
  assert.equal(waits.length, 20, "every 500 ms for 10 s");
  assert.deepEqual(opened, [], "nothing taken");
  assert.deepEqual(b.statuses, ["a still has a terminal attached 10 s after this window's closed: its conversation was not opened"]);
});

test("Open conversation goes through session open (OpenTabs): a take, then open, then a tab running the module's program; no attach, nothing typed; the row says open in a tab here", async () => {
  const { OpenTabs } = await import("../src/sessions/open-tabs.js");
  const calls: string[] = [];
  const opened: Array<{ title: string; program: string; args: readonly string[] }> = [];
  const ot = new OpenTabs(() => ({
    sessionTake: async (node: string, as: string) => (calls.push(`take ${node} --as ${as}`), { ok: true as const, value: { take: "t1", node, by: as, since: "now" } }),
    sessionOpen: async (name: string) => (calls.push(`open ${name}`), { ok: true as const, value: { dir: "/w/a", id: "c0ffee", program: "agent", args: ["--resume", "c0ffee"] } }),
    sessionHandover: async (name: string) => (calls.push(`handover ${name}`), { ok: true as const, value: {} }),
    sessionRelease: async (node: string) => (calls.push(`release ${node}`), { ok: true as const, value: [] }),
  }), {
    openTab: (o) => {
      opened.push({ title: o.title, program: o.program, args: o.args });
      calls.push("tab");
      return { pid: Promise.resolve(4242), close: () => undefined, onClosed: () => undefined };
    },
    warn: () => undefined,
    status: () => undefined,
    log: () => undefined,
  }, () => "me", () => undefined);
  const tabs: SessionTabs = { available: () => true, isOpen: (s) => ot.isOpen(s), focus: (s) => ot.focus(s), open: (s, l, d, sf, t) => ot.openTab(s, l, d, sf, t), sendBack: (s) => ot.sendBack(s) };
  const at = attachOf();
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: at.a, tabs, acts: SESSION_ACTS, mapped: MAPPED });
  await b.sb.sync();
  await tick();
  await b.sb.button(0, b.last()?.nodes[0]?.id as string, "conversation");
  assert.deepEqual(calls, ["take a --as me", "open a", "tab"], "a take, then open, then the tab");
  assert.deepEqual(opened, [{ title: "a", program: "agent", args: ["--resume", "c0ffee"] }], "the module's command line, nothing added to it");
  assert.deepEqual(at.calls, [], "no attach");
  assert.equal(b.runs.length, 0, "no package act ran");
  assert.ok(ot.isOpen("a"));
  assert.match(b.last()?.nodes[0]?.description ?? "", /open in a tab here$/);
  assert.equal(b.last()?.nodes[0]?.contextValue, "session open-terminal stop click", "open here: no second Open conversation; the click shows the tab");
});

test("a session tree is read again when its view is shown or the window gets the focus, at most once per 5 s", async () => {
  let reads = 0;
  const b = bar({ rows: () => (reads++, SESSION_ROWS), bySurface: "name", attach: attachOf().a, acts: SESSION_ACTS, mapped: MAPPED });
  await b.sb.sync();
  await tick();
  const first = reads;
  b.sb.visible(0, true);
  await tick();
  await tick();
  const shown = reads;
  assert.ok(shown > first, "shown: read again");
  assert.equal(b.sb.focused(), 0, "within 5 s: not again");
  await tick();
  assert.equal(reads, shown);
  b.clock.advance(FOCUS_REREAD_MS);
  assert.equal(b.sb.focused(), 1);
  await tick();
  await tick();
  assert.ok(reads > shown, "the window's focus after 5 s: read again");
  const rereads = b.logs.filter((l) => l.includes(": reread "));
  assert.equal(rereads.length, 2, "each reread is logged once");
  assert.match(rereads[0]!, /^side bar: .+: reread on view shown$/);
  assert.match(rereads[1]!, /^side bar: .+: reread on focus$/);
  const other = bar({ rows: () => (reads++, SESSION_ROWS), acts: SESSION_ACTS, mapped: MAPPED });
  await other.sb.sync();
  await tick();
  other.sb.visible(0, true);
  assert.equal(other.sb.focused(), 0, "a tree without a session column keeps its own policy");
});

test("session rows: attached is any yes of the column (true, yes, a count above 0) or the state attached; never 0, false or empty", () => {
  const forms: Array<[string, boolean]> = [["true", true], ["TRUE", true], ["yes", true], ["1", true], ["2", true], ["0", false], ["false", false], ["", false], ["no", false]];
  const rows = forms.map(([v], i) => ({ name: `r${i}`, state: "idle", attached: v }));
  const b = sessionTree({ rows, attach: attachOf().a });
  forms.forEach(([v, yes], i) => {
    assert.equal(b.nodes[i]?.description, yes ? "● running · attached" : "● running", v);
    assert.equal((b.nodes[i]?.tooltip ?? "").includes("A terminal is attached: posts wait until it is closed"), yes, v);
  });
});

test("a row's tooltip leaves out a column without a value (no bare 'owner:')", () => {
  const p = placed({ tree: { label: "name", description: "state", tooltip: ["dir", "owner"], bySurface: "name" } });
  const b = buildTree(0, p, ok([{ name: "a", state: "idle", dir: "/w/a", owner: "" }, { name: "b", state: "idle", dir: "", owner: " " }] as never), { me: "me", attach: attachOf().a });
  const lines = (b.nodes[0]?.tooltip ?? "").split("\n");
  assert.equal(lines[0], "dir: /w/a");
  assert.ok(!lines.some((l) => /^owner:/.test(l)));
  assert.ok(!(b.nodes[1]?.tooltip ?? "").split("\n").some((l) => /^(dir|owner):/.test(l)));
  const plain = buildTree(0, placed({ tree: { label: "name", tooltip: ["owner"] } }), ok([{ name: "a", owner: "" }] as never), { me: "me" });
  assert.equal(plain.nodes[0]?.tooltip, "", "other trees too");
});

test("a lane's terminal by its name (a toast's Open): the session row whose session or label names it, as its click; a session tree's view is marked for the Status button", async () => {
  const at = attachOf();
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: at.a, acts: SESSION_ACTS, mapped: MAPPED });
  await b.sb.sync();
  await tick();
  assert.equal(await b.sb.openLane("a"), true);
  assert.deepEqual(at.calls, ["attach a a s1 · a"], "the session tree names no surface: the row's surface column does");
  const bare = attachOf();
  const nb = bar({ rows: () => SESSION_ROWS.map(({ surface: _s, ...r }) => r), bySurface: "name", attach: bare.a, acts: SESSION_ACTS, mapped: MAPPED });
  await nb.sb.sync();
  await tick();
  await nb.sb.openLane("a");
  assert.deepEqual(bare.calls, ["attach a a a"], "no surface known: the terminal is named after the lane");
  assert.equal(await b.sb.openLane("nobody"), false);
  assert.equal(b.last()?.sessions, true);
  const other = bar({ rows: () => SESSION_ROWS, acts: SESSION_ACTS, mapped: MAPPED });
  await other.sb.sync();
  await tick();
  assert.equal(other.last()?.sessions, undefined);
  assert.equal(await other.sb.openLane("a"), false, "only session trees");
});

test("a session row's state is the module's alone: stopped (any case or spacing) says not started whatever this window holds; a conversation process left running is named in the tooltip; each read's states are logged once per change", async () => {
  const rows = [
    { name: "a", state: " Stopped ", surface: "s1", owner: "", up: "", n: "", id: "c0ffee" },
    { name: "b", state: "STOPPED", surface: "s1", owner: "", up: "", n: "" },
    { name: "d", state: "idle", surface: "s1", owner: "", up: "", n: "" },
  ];
  const tabs = { ...tabsOf([]), orphan: (s: string) => (s === "a" ? 3989 : undefined) };
  const at = attachOf({ attached: ["a"] });
  const b = bar({ rows: () => rows, bySurface: "name", attach: at.a, tabs, acts: SESSION_ACTS, mapped: MAPPED });
  await b.sb.sync();
  await tick();
  const [a, bb, d] = b.last()?.nodes ?? [];
  assert.match(a?.description ?? "", /^— stopped/, "this window's records never make it running");
  assert.ok(!(a?.contextValue ?? "").includes("conversation"), "no Open conversation on a stopped row");
  assert.ok((a?.tooltip ?? "").includes("a conversation process from a closed window still runs (process 3989)"));
  assert.match(bb?.description ?? "", /^— stopped/, "any case");
  assert.equal(stateOf({ state: "", running: "false" }), "stopped", "no state, running false: stopped");
  assert.equal(d?.description, "● running");
  assert.ok(!(d?.tooltip ?? "").includes("closed window"), "only on a stopped row");
  assert.equal(stateOf({ state: "IDLE" }), "idle");
  assert.equal(stateOf({}), "");
  assert.ok(b.logs.some((l) => /^side bar: .+: states a=Stopped, b=STOPPED, d=idle$/.test(l)), b.logs.join("\n"));
  const before = b.logs.filter((l) => /: states /.test(l)).length;
  await b.sb.refresh(0);
  assert.equal(b.logs.filter((l) => /: states /.test(l)).length, before, "logged once per change");
});

test("a lane's state by its name is its Sessions row's state column (stopped); Start is the row's Start, offered only on a stopped row", async () => {
  const at = attachOf();
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: at.a, acts: SESSION_ACTS, mapped: MAPPED, result: async () => ({ ok: true, line: "started d" }) });
  await b.sb.sync();
  await tick();
  assert.equal(b.sb.stateOfLane("a"), "running");
  assert.equal(b.sb.stateOfLane("d"), "not-started");
  assert.equal(b.sb.stateOfLane("nobody"), undefined);
  assert.equal(b.sb.canStartLane("d"), true);
  assert.equal(b.sb.canStartLane("a"), false, "a running lane offers no Start");
  assert.equal(await b.sb.startLane("d"), true);
  assert.deepEqual(b.runs, [["run", "start", "d"]]);
  assert.deepEqual(at.calls, [], "nothing attached");
  assert.equal(await b.sb.startLane("nobody"), false);
  // a click that comes anyway on the not-started row: said in the log too, never attached
  await b.sb.openLane("d");
  assert.deepEqual(at.calls, []);
  assert.ok(b.logs.some((l) => /session d: d is stopped: nothing to open/.test(l)));
  assert.deepEqual(b.statuses, ["d is stopped: nothing to open"]);
  // a cockpit without attach: said, never silent
  const none = attachOf({ available: false });
  const c = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: none.a, acts: SESSION_ACTS, mapped: MAPPED });
  await c.sb.sync();
  await tick();
  assert.equal(await c.sb.openLane("a"), true);
  assert.ok(c.logs.some((l) => /lane a: this cockpit offers no session attach/.test(l)));
  assert.deepEqual(none.calls, []);
});

test("redraw: a session tree read again with equal rows fires nothing; one row's state fires that row alone; a badge change alone fires no row", async () => {
  let rows = ROWS.map((r) => ({ ...r }));
  const b = bar({ bySurface: "name", rows: () => rows });
  await b.sb.sync();
  await tick();
  // what the slot's provider (VsSideBar) fires for each show
  const redraw = new TreeRedraw();
  const fires: Redraw[] = [];
  let seen = 0;
  const replay = () => {
    for (; seen < b.shown.length; seen++) {
      const r = redraw.set(b.shown[seen]?.[0]?.nodes ?? []);
      if (r.kind !== "none") fires.push(r);
    }
  };
  replay();
  const drawn = fires.length;
  assert.ok(drawn >= 1);
  assert.deepEqual(b.last()?.nodes.map((n) => n.label), ["a", "b", "c"]);
  // reads again (a focus, a tick) with the same rows
  await b.sb.refresh(0);
  await tick();
  await b.sb.refresh(0);
  await tick();
  replay();
  assert.equal(fires.length, drawn, "equal rows: no redraw");
  assert.ok(redraw.skipped >= 2);
  // b is now owned by me: the view's count says it, the rows (which do not show the owner) look the same
  rows = rows.map((r) => (r.name === "b" ? { ...r, owner: "me" } : r));
  await b.sb.refresh(0);
  await tick();
  replay();
  assert.equal(b.last()?.description, "3 owner");
  assert.equal(fires.length, drawn, "the count changed alone: no row is redrawn");
  // a's state changes: a alone is redrawn, as the same element the view holds
  const [elA] = redraw.children();
  rows = rows.map((r) => (r.name === "a" ? { ...r, state: "busy" } : r));
  await b.sb.refresh(0);
  await tick();
  replay();
  assert.equal(fires.length, drawn + 1);
  const last = fires.at(-1) as Redraw;
  assert.equal(last.kind, "rows");
  assert.deepEqual(last.kind === "rows" ? last.elements.map((e) => e.id) : [], [elA?.id]);
  assert.equal(last.kind === "rows" ? last.elements[0] : undefined, elA, "the element the view holds");
  assert.match(redraw.node(elA as never).description ?? "", /busy/);
  // a row more: the whole tree
  rows = [...rows, { name: "d", state: "idle", surface: "s1", owner: "me", up: "", n: "" }];
  await b.sb.refresh(0);
  await tick();
  replay();
  assert.equal(fires.at(-1)?.kind, "all");
});

test("a running lane a closed window's conversation holds: its row says so in place of a bare running; Open in terminal frees it first (ended, handed back, released) and then attaches once; busy, nothing attaches", async () => {
  const { OpenTabs } = await import("../src/sessions/open-tabs.js");
  const order: string[] = [];
  const warned: string[] = [];
  const files: Record<string, Record<string, { pid: number; mark: string }>> = { gone: { a: { pid: 6225, mark: "c0ffee" } } };
  const states: Record<number, "runs" | "gone"> = { 6225: "runs" };
  let busy = false;
  const ot = new OpenTabs(() => ({
    sessionHandover: async (n: string, pid?: number) => (order.push(`handover ${n} ${pid}`), { ok: true as const, value: {} }),
    sessionRelease: async (n: string) => (order.push(`release ${n}`), { ok: true as const, value: [] }),
  }), {
    openTab: () => assert.fail("no tab"),
    warn: (x) => void warned.push(x),
    status: () => undefined,
    log: () => undefined,
    busy: () => busy,
    wait: async () => undefined,
    processState: (pid) => states[pid] ?? "gone",
    endProcess: (pid) => (order.push(`end ${pid}`), (states[pid] = "gone"), "ended"),
    records: {
      get: () => ({}),
      set: () => undefined,
      earlier: () => Object.entries(files).flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: new Date(0).toISOString() }))),
      dropEarlier: (from: string, key: string) => void delete files[from]?.[key],
    },
  }, () => "me", () => undefined);
  await ot.releaseStale(new Map());
  const tabs: SessionTabs = { ...tabsOf([]), heldByLeft: (s: string) => ot.heldByLeft(s), freeLeft: (s: string, l: string) => ot.freeLeft(s, l) };
  const rows = SESSION_ROWS.filter((r) => r.name !== "b");
  const tree = sessionTree({ attach: attachOf().a, tabs, rows });
  assert.equal(tree.nodes[0]?.description, "● running · held by a closed window's conversation");
  assert.equal(tree.nodes[0]?.contextValue, "session open-terminal conversation stop click", "the buttons stay Open in terminal, Open conversation and Stop");
  assert.match(tree.nodes[1]?.description ?? "", /^— stopped$/, "a stopped row is not said to be held");
  const at = attachOf();
  const sb = bar({ rows: () => rows, bySurface: "name", attach: { ...at.a, attach: async (s, l, t) => (order.push(`attach ${s}`), at.a.attach(s, l, t)) }, tabs, acts: SESSION_ACTS, mapped: MAPPED });
  await sb.sb.sync();
  await tick();
  busy = true;
  await sb.sb.button(0, sb.last()?.nodes[0]?.id as string, "open-terminal");
  assert.deepEqual(order, [], "busy: nothing ended, nothing attached");
  assert.deepEqual(warned, ["a is finishing a turn. Open it again when it ends."]);
  busy = false;
  await sb.sb.button(0, sb.last()?.nodes[0]?.id as string, "open-terminal");
  assert.deepEqual(order, ["end 6225", "release a", "handover a undefined", "attach a"]);
  assert.equal(ot.heldByLeft("a"), false);
  assert.equal(sessionTree({ attach: attachOf().a, tabs, rows }).nodes[0]?.description, "● running");
});

test("a taken running lane: before any look, its row says a closed window's conversation holds it; with no record the click attaches nothing and says it is open as a conversation", async () => {
  const { OpenTabs } = await import("../src/sessions/open-tabs.js");
  const order: string[] = [];
  const warned: string[] = [];
  const files: Record<string, Record<string, { pid: number; mark: string }>> = { gone: { a: { pid: 6225, mark: "c0ffee" } } };
  const ot = new OpenTabs(() => ({
    sessionHandover: async (n: string, pid?: number) => (order.push(`handover ${n} ${pid}`), { ok: true as const, value: {} }),
    sessionRelease: async (n: string) => (order.push(`release ${n}`), { ok: true as const, value: [] }),
  }), {
    openTab: () => assert.fail("no tab"),
    warn: (x) => void warned.push(x),
    status: () => undefined,
    log: () => undefined,
    wait: async () => undefined,
    processState: (pid) => (pid === 6225 ? "runs" : "gone"),
    endProcess: (pid) => (order.push(`end ${pid}`), "ended"),
    records: {
      get: () => ({}),
      set: () => undefined,
      earlier: () => Object.entries(files).flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: new Date(0).toISOString() }))),
      dropEarlier: (from: string, key: string) => void delete files[from]?.[key],
    },
  }, () => "me", () => undefined);
  // no start look (releaseStale) and no sweep yet: the records alone say it
  const tabs: SessionTabs = { ...tabsOf([]), heldByLeft: (s: string, t?: boolean) => ot.heldByLeft(s, t), freeLeft: (s: string, l: string, t?: string) => ot.freeLeft(s, l, t) };
  const scope: SurfaceScope = { sessions: undefined, held: new Map([["a", { by: "me", state: "held" as const }], ["n", { by: "me", state: "held" as const }]]), isMe: (x) => x === "me" };
  const rows = [SESSION_ROWS[0], { name: "n", state: "idle", surface: "s1", owner: "me", up: "", n: "" }];
  const tree = sessionTree({ attach: attachOf().a, tabs, rows, scope });
  assert.equal(tree.nodes[0]?.description, "● running · held by a closed window's conversation · taken by you");
  assert.equal(tree.nodes[1]?.description, "● running · taken by you");
  assert.match(tree.nodes[1]?.tooltip ?? "", /Click: it is open as a conversation \(taken by you\)/);
  const at = attachOf();
  const sb = bar({ rows: () => rows, bySurface: "name", attach: { ...at.a, attach: async (s, l, t) => (order.push(`attach ${s}`), at.a.attach(s, l, t)) }, tabs, acts: SESSION_ACTS, mapped: MAPPED, scope });
  await sb.sb.sync();
  await tick();
  await sb.sb.click(0, sb.last()?.nodes[1]?.id as string);
  assert.deepEqual(order, [], "no record of its conversation: nothing ended, nothing attached");
  assert.deepEqual(warned, ["n is open as a conversation (taken by you); open that, or hand it back first"]);
  await sb.sb.click(0, sb.last()?.nodes[0]?.id as string);
  assert.deepEqual(order, ["end 6225", "release a", "handover a 6225", "attach a"], "the closed window's idle conversation first, then the attach");
});

test("a lane open in a tab here whose row the module says stopped (it may while the tab holds it): never 'not started', never Start", () => {
  // d is stopped in the module's list; its conversation is open in a tab here
  const b = sessionTree({ attach: attachOf().a, tabs: tabsOf(["d"]) });
  const d = b.nodes[2];
  assert.ok(!/not started/.test(d?.description ?? ""), d?.description);
  assert.match(d?.description ?? "", /open in a tab here/);
  assert.ok(!/(^| )start( |$)/.test(d?.contextValue ?? ""), `no Start beside the open tab: ${d?.contextValue}`);
  assert.deepEqual(d?.command, { id: ATTACH_CMD, args: [d?.id] }, "the click shows the tab");
  // without the tab the stopped row is as before: not started, Start offered
  const plain = sessionTree({ attach: attachOf().a });
  assert.match(plain.nodes[2]?.description ?? "", /— stopped/);
  assert.match(plain.nodes[2]?.contextValue ?? "", /(^| )start( |$)/);
});

test("kton-review 858: a lane open in a tab here that the module lists stopped is not 'not-started' to a message's toast, and its Start runs nothing", async () => {
  const at = attachOf();
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", attach: at.a, acts: SESSION_ACTS, mapped: MAPPED, tabs: tabsOf(["d"]), result: async () => ({ ok: true, line: "started d" }) });
  await b.sb.sync();
  await tick();
  assert.notEqual(b.sb.stateOfLane("d"), "not-started", "the toast would say 'd is stopped'");
  assert.equal(b.sb.canStartLane("d"), false, "the toast would offer Start beside the open tab");
  await b.sb.startLane("d");
  assert.deepEqual(b.runs, [], "Start ran a second process of the lane");
});

test("kton-review 859: the row tooltip lists an untitled open message by its text's first line", () => {
  const msgs = [{ text: "Merged it.\nDetails below", from: "lane-x", area: "qa" }];
  const b = sessionTree({ openFor: (s) => (s === "a" ? msgs : []), attach: attachOf().a });
  assert.ok((b.nodes[0]?.tooltip ?? "").includes("1 open message:\n  Merged it. · from lane-x · qa"), b.nodes[0]?.tooltip);
});

// ---- the module's status (kton-cockpit #923): the row's state from `status` with `· N new`, and the notice in the window whose
// conversation view holds the lane

test("session rows: the word is the module's status itself, as session list says it (idle, running, attached, conversation here or elsewhere, held with its take, stopped), `· N new` on any status, and `state` when there is no status", () => {
  assert.equal(sessionStateText({ status: "idle", state: "busy" }, false), "● idle", "status wins over state");
  assert.equal(sessionStateText({ status: "running", state: "busy" }, false), "● running");
  assert.equal(sessionStateText({ status: "attached" }, false), "● attached");
  assert.equal(sessionStateText({ status: "conversation" }, false), "● conversation");
  assert.equal(sessionStateText({ status: "conversation" }, true), "● open in a tab here");
  assert.equal(sessionStateText({ status: "held" }, false), "● held");
  assert.equal(sessionStateText({ status: "stopped" }, false), "— stopped");
  assert.equal(sessionStateText({ status: "conversation", pending: "2" }, true), "● open in a tab here · 2 new");
  assert.equal(sessionStateText({ status: "stopped", pending: "1" }, false), "— stopped · 1 new");
  assert.equal(sessionStateText({ status: "busy" }, false), "● busy", "a word the module adds later is said as it is");
  assert.equal(sessionStateText({ status: "idle", pending: "0" }, false), "● idle", "the module's idle is said as idle, as session list says it");
  assert.equal(sessionStateText({ status: "running", pending: "0" }, false), "● running");
  assert.equal(sessionStateText({ status: "idle", pending: "1" }, false), "● idle · 1 new");
  assert.equal(sessionStateText({ state: "busy", pending: "2" }, false), "● running · busy", "no status: the state's words, as before");
  assert.equal(sessionStateText({ state: "stopped" }, false), "— stopped");
  const rows = [
    { name: "a", state: "idle", status: "conversation", pending: "2", wakes: "2 waiting" },
    { name: "b", state: "idle", status: "conversation", pending: "0", wakes: "" },
    { name: "c", state: "attached", status: "attached", pending: "3", wakes: "3 waiting", attached: "1" },
    { name: "h", state: "idle", status: "held", pending: "0", wakes: "" },
    { name: "s", state: "stopped", status: "stopped", pending: "0", wakes: "" },
    { name: "o", state: "idle", wakes: "2 waiting", pending: "2" },
  ];
  const scope: SurfaceScope = { sessions: undefined, held: new Map([["h", { by: "me", state: "held" as const }]]), isMe: (x) => x === "me" };
  const t = sessionTree({ rows, description: ["state", "wakes"], tabs: tabsOf(["a"]), scope, attach: attachOf().a });
  assert.deepEqual(t.nodes.map((n) => n.description), [
    "● open in a tab here · 2 new",
    "● conversation",
    "● attached · 3 new",
    "● held · taken by you",
    "— stopped",
    "● running · 2 waiting",
  ]);
  assert.ok((t.nodes[0]?.tooltip ?? "").includes("status: conversation"), "the tooltip keeps the module's status word");
  assert.ok(!(t.nodes[5]?.tooltip ?? "").includes("status:"));
});

test("session rows: a lane open in this window's conversation view with new kept wakes is told once per rise, by its label; another window's is not; nothing without a status", async () => {
  let rows: Array<Record<string, string>> = [
    { name: "lane-a", state: "idle", status: "conversation", pending: "2" },
    { name: "lane-b", state: "idle", status: "conversation", pending: "4" },
    { name: "lane-c", state: "idle", pending: "5" },
  ];
  const notices: string[] = [];
  const b = bar({ rows: () => rows, bySurface: "name", tabs: tabsOf(["lane-a", "lane-c"]), acts: SESSION_ACTS, mapped: MAPPED, columns: ["name", "state", "status", "pending"], notices });
  await b.sb.sync();
  await tick();
  assert.deepEqual(notices, ["lane-a: 2 new, type check"], "lane-b is another window's conversation view; lane-c has no status");
  await b.sb.refresh(0);
  assert.deepEqual(notices, ["lane-a: 2 new, type check"], "the same count on the next read: no toast");
  rows = rows.map((r) => (r["name"] === "lane-a" ? { ...r, pending: "3" } : r));
  await b.sb.refresh(0);
  assert.deepEqual(notices, ["lane-a: 2 new, type check", "lane-a: 3 new, type check"]);
  const quiet: string[] = [];
  const q = bar({ rows: () => rows, bySurface: "name", tabs: tabsOf(["lane-a"]), acts: SESSION_ACTS, mapped: MAPPED, columns: ["name", "state", "status", "pending"], notices: quiet, tells: false });
  await q.sb.sync();
  await tick();
  assert.deepEqual(quiet, [], "kton.sessions.notifyNewMessages off");
  assert.equal(b.last()?.nodes[0]?.description, "● open in a tab here · 3 new");
  assert.equal(b.last()?.nodes[1]?.description, "● conversation · 4 new");
});

test("kton-review 926: Stop opens nothing after it: no conversation is opened, even where tabs are offered", async () => {
  const opened: string[] = [];
  const tabs = { ...tabsOf(), open: async (s: string) => { opened.push(s); } };
  const b = bar({ rows: () => SESSION_ROWS, bySurface: "name", acts: SESSION_ACTS, mapped: MAPPED, picks: [1], tabs: tabs as never });
  await b.sb.sync();
  await tick();
  await b.sb.button(0, b.last()?.nodes[0]?.id as string, "stop");
  assert.deepEqual(b.runs, [["run", "stop", "a"]]);
  assert.deepEqual(opened, [], "Stop then nothing: no conversation opened");
});

test("session rows: this window's tab holds the lane while the module says held or (for a moment) stopped: the row keeps that word and says open in a tab here, once", () => {
  assert.equal(sessionStateText({ status: "held", pending: "1" }, true), "● held · open in a tab here · 1 new");
  assert.equal(sessionStateText({ status: "held", pending: "0" }, false), "● held", "another holder: held only");
  assert.equal(sessionStateText({ status: "stopped" }, true), "— stopped · open in a tab here", "the word stays the module's, as session list says it");
  assert.equal(sessionStateText({ status: "stopped" }, false), "— stopped");
  assert.equal(sessionStateText({ status: "conversation" }, false), "● conversation");
  assert.equal(sessionStateText({ status: "idle" }, true), "● idle", "open in a tab here only beside conversation, held and stopped");
});

test("kton-review 932: a row whose module says held or stopped while this window's tab holds it says open in a tab here once, beside the module's word", () => {
  for (const status of ["held", "stopped", "conversation"]) {
    const b = sessionTree({ attach: attachOf().a, tabs: tabsOf(["a"]), rows: [{ name: "a", state: "idle", status, surface: "s1", owner: "me", up: "", n: "" }] });
    assert.equal(b.nodes[0]?.description, status === "conversation" ? "● open in a tab here" : `${status === "stopped" ? "—" : "●"} ${status} · open in a tab here`, status);
  }
});


// ---- the sessions of every machine (session list --json --machines): a group per machine, the other machines first, this PC last

const M_LIST = {
  machines: [
    { machine: "pc", local: true, asOf: "2026-12-22T09:00:00Z", sessions: [{ name: "a", state: "idle", surface: "s1" }] },
    { machine: "buildhost", dest: "build", asOf: "2026-12-22T08:59:00Z", stale: false, sessions: [{ name: "a", state: "idle", dir: "/srv/a" }, { name: "b", state: "stopped" }, { name: "p", state: "prompt" }, { name: "n", state: "busy" }] },
    { machine: "other", dest: "oth", asOf: "2026-12-22T07:30:00Z", stale: true, sessions: [{ name: "c", state: "idle", dir: "/x/c" }] },
  ],
  problems: [{ machine: "other", why: "ssh: connect to host oth port 22: timed out" }],
};
const M_COLUMNS = ["name", "state", "surface", "owner", "attached"];
const flat = (list: unknown): { rows: Row[]; machines: MachineInfo[] } => {
  const p = parseMachineRows(JSON.stringify(list), M_COLUMNS);
  if (!p || "why" in p) throw new Error("not a machines list");
  return p;
};
const mCfg = (): HostConfig => ({ ...cfgOf(...MAPPED), machineActs: new Set(["p/start", "p/stop", "p/attach"]) });
const mTree = (list: unknown, o: { attach?: SessionAttach; tabs?: SessionTabs; remote?: boolean } = {}) => {
  const f = flat(list);
  return buildTree(0, placed({ acts: SESSION_ACTS, tree: { label: "name", key: "name", description: ["state"], bySurface: "name" } }), { ok: true, rows: f.rows, machines: f.machines }, { me: "me", host: hostOf(mCfg()), tabs: o.tabs ?? tabsOf(), attach: o.attach ?? attachOf().a, here: "pc", ...(o.remote ? { remote: true } : {}) });
};

test("machines: a group per machine, the other machines first in the module's order, this PC last; open by default; same-named sessions are two nodes", () => {
  const b = mTree(M_LIST);
  assert.deepEqual(b.nodes.map((n) => n.label), ["buildhost", "other", "pc"]);
  assert.deepEqual(b.nodes.map((n) => n.id), ["slot0:machine:buildhost", "slot0:machine:other", "slot0:machine:pc"]);
  assert.ok(b.nodes.every((n) => n.collapsed === undefined), "groups start open");
  assert.equal(b.nodes[0]?.description, "4 sessions · 1 waiting for you");
  assert.equal(b.nodes[2]?.description, "1 session");
  assert.equal(b.nodes[1]?.description, `cannot be reached · as of ${clockTime("2026-12-22T07:30:00Z")}`);
  assert.ok((b.nodes[1]?.tooltip ?? "").startsWith("ssh: connect to host oth port 22: timed out"), b.nodes[1]?.tooltip);
  const remoteA = b.nodes[0]?.children?.[0];
  const localA = b.nodes[2]?.children?.[0];
  assert.equal(remoteA?.label, "a");
  assert.equal(localA?.label, "a");
  assert.notEqual(remoteA?.id, localA?.id);
  assert.deepEqual([remoteA?.id, localA?.id], ["slot0:row:a@buildhost", "slot0:row:a"]);
  assert.equal(b.rows.size, 6);
  // no @host inside a machine's group
  assert.equal(remoteA?.description, "● running");
  // the module's order is kept among the other machines, wherever this PC stands in the list
  const moved = mTree({ machines: [M_LIST.machines[1], M_LIST.machines[2], M_LIST.machines[0]], problems: [] });
  assert.deepEqual(moved.nodes.map((n) => n.label), ["buildhost", "other", "pc"]);
});

test("machines: one machine is flat, exactly as without --machines; an unreachable machine without a last good read says only cannot be reached", () => {
  const one = mTree({ machines: [M_LIST.machines[0]], problems: [] });
  const today = buildTree(0, placed({ acts: SESSION_ACTS, tree: { label: "name", key: "name", description: ["state"], bySurface: "name" } }), { ok: true, rows: [{ name: "a", state: "idle", surface: "s1" }] }, { me: "me", host: hostOf(mCfg()), tabs: tabsOf(), attach: attachOf().a, here: "pc" });
  assert.deepEqual(one.nodes.map((n) => [n.id, n.label, n.description, n.contextValue, n.tooltip]), today.nodes.map((n) => [n.id, n.label, n.description, n.contextValue, n.tooltip]));
  const never = mTree({ machines: [M_LIST.machines[0], { machine: "far", dest: "far", stale: true, sessions: [] }], problems: [{ machine: "far", why: "no route to host" }] });
  assert.equal(never.nodes[0]?.label, "far");
  assert.equal(never.nodes[0]?.description, "cannot be reached");
  assert.equal(never.nodes[0]?.tooltip, "no route to host");
  assert.equal(never.nodes[0]?.children, undefined, "nothing below a machine with no rows");
  // a problem alone (stale not set) is unreachable too
  const problem = mTree({ machines: [M_LIST.machines[0], { ...M_LIST.machines[1], stale: false }], problems: [{ machine: "buildhost", why: "refused" }] });
  assert.equal(problem.nodes[0]?.description, `cannot be reached · as of ${clockTime("2026-12-22T08:59:00Z")}`);
  assert.equal(problem.nodes[0]?.children?.[0]?.command, undefined);
});

test("machines: a stale row keeps its last state, its tooltip starts with the as-of line, and it has no click, no button and no contextValue", () => {
  const b = mTree(M_LIST, { remote: true });
  const c = b.nodes[1]?.children?.[0];
  assert.equal(c?.label, "c");
  assert.equal(c?.description, "● running");
  assert.equal(c?.tooltip?.split("\n")[0], `as of ${clockTime("2026-12-22T07:30:00Z")}, other cannot be reached`);
  assert.equal(c?.command, undefined);
  assert.equal(c?.contextValue, undefined);
  const noTime = mTree({ machines: [M_LIST.machines[0], { machine: "far", stale: true, sessions: [{ name: "z", state: "idle" }] }], problems: [] });
  assert.equal(noTime.nodes[0]?.children?.[0]?.tooltip?.split("\n")[0], "far cannot be reached");
});

test("machines: another machine's row has Open in terminal, Open conversation (a window there) and Stop with --machine; this PC's open tab or terminal is not read for it", () => {
  // this PC's a is open in a tab and has a terminal here (keyed by machine, as SessionTerminals keys them)
  const here = attachOf({ attached: ["a"] }).a;
  const b = mTree(M_LIST, { remote: true, tabs: tabsOf(["a"]), attach: { ...here, isAttached: (s: string, m?: string) => m === undefined && here.isAttached(s) } });
  const remoteA = b.nodes[0]?.children?.[0];
  const localA = b.nodes[2]?.children?.[0];
  assert.equal(remoteA?.contextValue, "session open-terminal conversation stop click", "no Background: this PC's terminal of a is not its own");
  assert.equal(remoteA?.description, "● running", "never open in a tab here");
  const tip = remoteA?.tooltip ?? "";
  assert.ok(tip.includes("Open in terminal\nCLI: cockpit session attach a --machine buildhost"), tip);
  assert.ok(tip.includes("Stop: ends the session (asks first)\nCLI: run stop a --machine buildhost"), tip);
  assert.ok(tip.includes("Open conversation\nopens a new window on buildhost over SSH"), tip);
  assert.equal(tip.split("\n").pop(), "Click: open in terminal · CLI: cockpit session attach a --machine buildhost");
  assert.ok((localA?.description ?? "").includes("open in a tab here"), "this PC's a is");
  assert.ok((b.nodes[0]?.children?.[1]?.tooltip ?? "").includes("Start\nCLI: run start b --machine buildhost"));
  // without a way to open a window there: no Open conversation on another machine's row
  assert.equal(mTree(M_LIST).nodes[0]?.children?.[0]?.contextValue, "session open-terminal stop click");
  // a remote terminal of this window counts as attached
  const at = attachOf();
  const ours = { ...at.a, isAttached: (s: string, m?: string) => s === "a" && m === "buildhost" };
  const r = mTree(M_LIST, { attach: ours });
  assert.equal(r.nodes[0]?.children?.[0]?.contextValue, "session open-terminal background stop click");
  assert.equal(r.nodes[2]?.children?.[0]?.contextValue, "session open-terminal conversation stop click", "this PC's a: its own buttons");
});

/** A side bar over the machines list, with a window on another machine as a fake. */
function machinesBar(o: { installed?: boolean; unknown?: boolean; list?: unknown; picks?: Array<number | undefined>; request?: Outcome<unknown> | Promise<Outcome<unknown>>; noNotice?: boolean } = {}) {
  const clk = new Clk();
  const notices: Array<{ text: string; closed: boolean }> = [];
  const runs: string[][] = [];
  const opened: Array<[string, string]> = [];
  const events: string[] = [];
  const statuses: string[] = [];
  const errors: string[] = [];
  const at = attachOf();
  const tabCalls: string[] = [];
  const tabs: SessionTabs = { ...tabsOf(), open: async (s) => void tabCalls.push(`open ${s}`) };
  const remote: RemoteWindow = { installed: (id) => (o.unknown ? undefined : id === REMOTE_SSH_EXTENSION && (o.installed ?? true)), open: async (authority, path) => void (opened.push([authority, path]), events.push(`window ${authority}${path}`)) };
  const config = mCfg();
  const host: HostBackend = { ...hostOf(config), exec: async (c) => (runs.push([...c.argv]), { ok: true, line: "ok" }) };
  const p = placed({ acts: SESSION_ACTS, tree: { label: "name", key: "name", description: ["state"], bySurface: "name" } });
  const picks = [...(o.picks ?? [])];
  let shown: ReadonlyArray<SlotView | undefined> = [];
  const sb = new SideBar({
    source: { placedTrees: async () => [p], treeRows: async () => ({ ok: true, ...flat(o.list ?? M_LIST) }) },
    port: { show: (s) => void (shown = s), pick: async () => picks.shift() },
    host, identityName: () => "me", log: () => undefined, tabs, attach: at.a, remote, error: (t) => void errors.push(t), status: (t) => void statuses.push(t), clock: clk, now: () => clk.t,
    ...(o.noNotice ? {} : { waitNotice: (text: string) => { const n = { text, closed: false }; notices.push(n); return { close: () => void (n.closed = true) }; } }),
    ...(o.request ? { openRequest: async (session: string, machine: string) => (events.push(`request ${session} ${machine}`), o.request as Outcome<unknown> | Promise<Outcome<unknown>>) } : {}),
  });
  const node = (machine: string, name: string) => shown[0]?.nodes.find((n) => n.label === machine)?.children?.find((c) => c.label === name)?.id as string;
  return { sb, runs, opened, errors, at, tabCalls, node, events, statuses, clk, notices };
}

test("machines: acts on another machine's row pass --machine (Stop still asks first); this PC's rows pass none; a click attaches with the machine", async () => {
  const m = machinesBar({ picks: [1, 1] });
  await m.sb.sync();
  await m.sb.button(0, m.node("buildhost", "a"), "stop");
  await m.sb.button(0, m.node("buildhost", "b"), "start");
  await m.sb.button(0, m.node("pc", "a"), "stop");
  assert.deepEqual(m.runs, [["run", "stop", "a", "--machine", "buildhost"], ["run", "start", "b", "--machine", "buildhost"], ["run", "stop", "a"]]);
  await m.sb.click(0, m.node("buildhost", "a"));
  await m.sb.click(0, m.node("pc", "a"));
  assert.deepEqual(m.at.calls, ["attach a a a @buildhost", "attach a a s1 · a"]);
  // a stale row: nothing, whatever comes
  await m.sb.click(0, m.node("other", "c"));
  await m.sb.button(0, m.node("other", "c"), "stop");
  assert.equal(m.at.calls.length, 2);
  assert.equal(m.runs.length, 3);
  // Stop dismissed: nothing runs
  const n = machinesBar({ picks: [0] });
  await n.sb.sync();
  await n.sb.button(0, n.node("buildhost", "a"), "stop");
  assert.deepEqual(n.runs, []);
});

test("machines: Open conversation on another machine's row opens a new window on vscode-remote://ssh-remote+<dest><dir>, never the local hand-off; refused without Remote - SSH or without dest/dir", async () => {
  const m = machinesBar();
  await m.sb.sync();
  await m.sb.button(0, m.node("buildhost", "a"), "conversation");
  assert.deepEqual(m.opened, [["ssh-remote+build", "/srv/a"]]);
  assert.equal(remoteFolderUri("build", "/srv/a"), "vscode-remote://ssh-remote+build/srv/a");
  assert.deepEqual(m.tabCalls, [], "no take, no local tab");
  assert.deepEqual(m.errors, []);
  // no folder on the row
  await m.sb.button(0, m.node("buildhost", "n"), "conversation");
  assert.equal(m.opened.length, 1);
  assert.deepEqual(m.errors, ["Can't open n on buildhost: the session list gives no folder for it"]);
  // no destination
  const nd = machinesBar({ list: { machines: [M_LIST.machines[0], { machine: "buildhost", stale: false, sessions: [{ name: "a", state: "idle", dir: "/srv/a" }] }], problems: [] } });
  await nd.sb.sync();
  await nd.sb.button(0, nd.node("buildhost", "a"), "conversation");
  assert.deepEqual(nd.opened, []);
  assert.deepEqual(nd.errors, ["Can't open a on buildhost: the session list gives no SSH destination for it"]);
  // no Remote - SSH
  const none = machinesBar({ installed: false });
  await none.sb.sync();
  await none.sb.button(0, none.node("buildhost", "a"), "conversation");
  assert.deepEqual(none.opened, []);
  assert.deepEqual(none.errors, ["Can't open a on buildhost: the Remote - SSH extension (ms-vscode-remote.remote-ssh) is needed to open a window on another machine"]);
});

test("a window that cannot tell whether Remote - SSH is installed (it runs remotely itself, as over WSL) opens the window; VS Code says if it is missing", async () => {
  const w = machinesBar({ unknown: true });
  await w.sb.sync();
  await w.sb.button(0, w.node("buildhost", "a"), "conversation");
  assert.deepEqual(w.opened, [["ssh-remote+build", "/srv/a"]], "the window opens");
  assert.deepEqual(w.errors, []);
});

test("this PC's take and lane lookups never land on another machine's row of the same name", async () => {
  const list = {
    machines: [
      { machine: "buildhost", dest: "build", stale: false, sessions: [{ name: "a", state: "stopped", dir: "/srv/a" }] },
      { machine: "pc", local: true, sessions: [{ name: "a", state: "idle", surface: "s1" }] },
    ],
    problems: [],
  };
  const f = flat(list);
  const scope: SurfaceScope = { sessions: undefined, held: new Map([["a", { by: "me", state: "held" as const }]]), isMe: (x) => x === "me" };
  const b = buildTree(0, placed({ acts: SESSION_ACTS, tree: { label: "name", key: "name", description: ["state"], bySurface: "name" } }), { ok: true, rows: f.rows, machines: f.machines }, { me: "me", host: hostOf(mCfg()), tabs: tabsOf(), attach: attachOf().a, here: "pc", scope });
  const remoteA = b.nodes[0]?.children?.find((c) => c.label === "a");
  const localA = b.nodes[1]?.children?.find((c) => c.label === "a");
  assert.match(localA?.description ?? "", /taken by you/, "this PC's take shows on this PC's row");
  assert.ok(!/taken/.test(remoteA?.description ?? "") && !/taken/.test(remoteA?.tooltip ?? ""), `not on buildhost's: ${remoteA?.description} / ${remoteA?.tooltip}`);
  const m = machinesBar({ list });
  await m.sb.sync();
  await tick();
  assert.equal(m.sb.stateOfLane("a"), "running", "this PC's a (idle), not buildhost's (stopped), listed first");
  assert.equal(m.sb.canStartLane("a"), false, "Start is not offered for this PC's running a because buildhost's a is stopped");
});

test("machines: an open request without an answer for 2 s says what the window waits for, until the answer; a second click meanwhile asks nothing", async () => {
  const waits = "Waiting for the cockpit to open a on buildhost";
  let answer: (r: Outcome<unknown>) => void = () => undefined;
  const slow = () => new Promise<Outcome<unknown>>((r) => (answer = r));
  const m = machinesBar({ request: slow() });
  await m.sb.sync();
  const click = m.sb.button(0, m.node("buildhost", "a"), "conversation");
  await tick();
  m.clk.advance(REMOTE_WAIT_MS - 1);
  assert.deepEqual(m.notices, [], "a quick answer shows nothing");
  await m.sb.button(0, m.node("buildhost", "a"), "conversation");
  assert.deepEqual(m.statuses, [], "a double click shows nothing either");
  m.clk.advance(1);
  assert.deepEqual(m.notices, [{ text: waits, closed: false }]);
  await m.sb.button(0, m.node("buildhost", "a"), "conversation");
  assert.deepEqual(m.events, ["request a buildhost"], "asked once");
  assert.deepEqual(m.statuses, [waits], "the second click is answered, also when the notice was closed by hand");
  assert.equal(m.notices.length, 1, "no second notice");
  answer({ ok: true, value: {} });
  await click;
  assert.deepEqual(m.notices, [{ text: waits, closed: true }]);
  assert.deepEqual(m.events, ["request a buildhost", "window ssh-remote+build/srv/a"]);
  // the next click asks again: the wait is over
  await m.sb.button(0, m.node("buildhost", "a"), "conversation");
  assert.equal(m.events.filter((e) => e === "request a buildhost").length, 2);
  m.clk.advance(60_000);
  assert.equal(m.notices.length, 1, "no notice after an answer");

  // another lane of the same machine is asked for during the wait
  const list = { machines: [M_LIST.machines[0], { machine: "buildhost", dest: "build", stale: false, sessions: [{ name: "a", state: "idle", dir: "/srv/a" }, { name: "d", state: "idle", dir: "/srv/d" }] }], problems: [] };
  const two = machinesBar({ request: slow(), list });
  await two.sb.sync();
  const both = ["a", "d"].map((name) => two.sb.button(0, two.node("buildhost", name), "conversation"));
  await tick();
  assert.deepEqual(two.events, ["request a buildhost", "request d buildhost"]);
  answer({ ok: true, value: {} });
  await Promise.all(both);

  // a refusal closes the notice too, and is said
  const no = machinesBar({ request: slow() });
  await no.sb.sync();
  const refused = no.sb.button(0, no.node("buildhost", "a"), "conversation");
  await tick();
  no.clk.advance(REMOTE_WAIT_MS);
  answer({ ok: false, refusal: { code: "session.open-request", reason: "no route" } });
  await refused;
  assert.deepEqual(no.notices, [{ text: waits, closed: true }]);
  assert.deepEqual(no.errors, ["Can't open a on buildhost: no route"]);

  // a host without closable notices: the status bar
  const bar = machinesBar({ request: slow(), noNotice: true });
  await bar.sb.sync();
  const shown = bar.sb.button(0, bar.node("buildhost", "a"), "conversation");
  await tick();
  bar.clk.advance(REMOTE_WAIT_MS);
  assert.deepEqual(bar.statuses, [waits]);
  answer({ ok: true, value: {} });
  await shown;
});

test("machines: Open conversation on another machine asks that machine to open it (open-request) before the window opens; a failed request opens no window and says the module's reason; without the word the window opens and the person is told to open it there by hand", async () => {
  const m = machinesBar({ request: { ok: true, value: {} } });
  await m.sb.sync();
  await m.sb.button(0, m.node("buildhost", "a"), "conversation");
  assert.deepEqual(m.events, ["request a buildhost", "window ssh-remote+build/srv/a"]);
  assert.deepEqual(m.statuses, []);
  assert.deepEqual(m.errors, []);
  const failed = machinesBar({ request: { ok: false, refusal: { code: "session.open-request", reason: "ssh: connect to host build port 22: Connection refused" } } });
  await failed.sb.sync();
  await failed.sb.button(0, failed.node("buildhost", "a"), "conversation");
  assert.deepEqual(failed.events, ["request a buildhost"], "no window");
  assert.deepEqual(failed.errors, ["Can't open a on buildhost: ssh: connect to host build port 22: Connection refused"]);
  const old = machinesBar({ request: { ok: false, refusal: { code: "session.open-request.unavailable", reason: "no feature" } } });
  await old.sb.sync();
  await old.sb.button(0, old.node("buildhost", "a"), "conversation");
  assert.deepEqual(old.events, ["request a buildhost", "window ssh-remote+build/srv/a"]);
  assert.deepEqual(old.statuses, ["a on buildhost: this cockpit cannot ask buildhost to open the conversation (no session.open-request): the window opens as a full workbench; open the conversation there by hand"]);
  assert.deepEqual(old.errors, []);
});

test("a conversation another window shows, and one whose window lost its connection: the row says which; the click says so of the one, and the other opens anew here, its button first", async () => {
  let at: "elsewhere" | "cut-off" = "elsewhere";
  let idle = true;
  const did: string[] = [];
  const tabs: SessionTabs = { ...tabsOf(["a"]), openAt: () => at, focus: (s) => (did.push(`focus ${s}`), false), open: async (s) => void did.push(`open ${s}`), freeCutOff: async (s, l) => (did.push(`free ${s} ${l}`), idle) };
  const rows = [{ name: "a", state: "idle", status: "conversation", pending: "1" }];
  const at_ = attachOf();
  const node = () => sessionTree({ attach: at_.a, tabs, rows }).nodes[0];
  assert.equal(node()?.description, "● open in another window · 1 new");
  assert.equal(node()?.contextValue, "session open-terminal stop click");
  assert.ok(node()?.tooltip?.endsWith("Click: says that it is open in another window"));
  let waits = true;
  tabs.waits = () => waits;
  assert.ok(node()?.tooltip?.startsWith("Open in its conversation window. It goes on with the first message there; close its tab to hand it back."));
  waits = false;
  assert.doesNotMatch(node()?.tooltip ?? "", /first message/);
  const b = bar({ rows: () => rows, bySurface: "name", attach: { ...at_.a, attach: async (s) => void did.push(`attach ${s}`) }, tabs, acts: SESSION_ACTS, mapped: MAPPED, columns: ["name", "state", "status", "pending"] });
  await b.sb.sync();
  await tick();
  const id = b.last()?.nodes[0]?.id as string;
  await b.sb.click(0, id);
  await b.sb.button(0, id, "conversation");
  assert.deepEqual(did, ["focus a"], "nothing is ended or opened beside it");
  assert.deepEqual(b.statuses, ["a is open in another window."]);
  did.length = 0;
  at = "cut-off";
  assert.equal(node()?.description, "● window not answering · 1 new");
  assert.equal(node()?.contextValue, "session conversation-first open-terminal stop click");
  assert.ok(node()?.accessibilityLabel?.endsWith("actions: Open conversation, Open in terminal, Stop"));
  assert.ok(node()?.tooltip?.startsWith("The conversation still runs in a window that was closed or lost the connection. Open conversation opens it here. Otherwise it goes back to its terminal by itself after a few minutes."));
  await b.sb.button(0, id, "conversation");
  assert.deepEqual(did, ["open a"]);
  await b.sb.button(0, id, "open-terminal");
  assert.deepEqual(did, ["open a", "free a a", "attach a"]);
  idle = false;
  await b.sb.click(0, id);
  assert.deepEqual(did, ["open a", "free a a", "attach a", "free a a"], "it works on: no terminal opens");
  assert.equal(b.last()?.nodes[0]?.description, "● window not answering · 1 new", "the row says again what it said");
  const pj = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { menus: Record<string, Array<{ command: string; when: string; group: string }>> } };
  const first = (pj.contributes.menus["view/item/context"] ?? []).filter((m) => m.when.includes("viewItem =~ /(^| )conversation-first( |$)/"));
  assert.deepEqual(first.map((m) => [m.command, m.group]), [["ktonWorkbench.treeConversation", "inline@0"], ["ktonWorkbench.treeConversation", "1_actions@0"]]);
});

test("from the click on, the row says opening, for Open conversation and for Open in terminal, until it opened or did not; another machine's row of the name does not", async () => {
  let let_go: (ok: boolean) => void = () => undefined;
  const wait = () => new Promise<boolean>((r) => (let_go = r));
  const tabs: SessionTabs = { ...tabsOf([]), open: async () => { if (!(await wait())) throw new Error("no"); }, freeLeft: () => wait() };
  const b = bar({ rows: () => [{ name: "a", state: "idle", status: "idle", pending: "1" }, { name: "b", state: "idle", status: "idle" }], bySurface: "name", attach: attachOf().a, tabs, acts: SESSION_ACTS, mapped: MAPPED, columns: ["name", "state", "status", "pending"] });
  await b.sb.sync();
  await tick();
  const said = () => b.last()?.nodes.map((n) => n.description);
  const before = ["● idle · 1 new", "● idle"];
  const id = b.last()?.nodes[0]?.id as string;
  for (const token of ["conversation", "open-terminal"] as const) for (const ok of [true, false]) {
    assert.deepEqual(said(), before);
    const done = b.sb.button(0, id, token).catch(() => undefined);
    assert.deepEqual(said(), ["opening…", "● idle"], token);
    assert.equal(b.last()?.nodes[0]?.contextValue, "session stop click", "neither way to open it meanwhile: a double click hits none");
    assert.equal(b.last()?.nodes[1]?.contextValue, "session open-terminal conversation stop click");
    b.statuses.length = 0;
    await b.sb.click(0, id);
    assert.deepEqual(b.statuses, ["a is opening already"]);
    await tick();
    let_go(ok);
    await done;
  }
  assert.deepEqual(said(), before);
  const p = placed({ acts: SESSION_ACTS, tree: { label: "name", description: "state", bySurface: "name" } });
  const far = buildTree(0, p, ok([{ name: "a", state: "idle", machine: "m2", local: "false", stale: "false" }] as never), { me: "me", tabs: tabsOf([]), opening: new Set(["a"]) });
  assert.ok(!JSON.stringify(far.nodes).includes("opening…"));
  // on the way from its terminal into a window it is stopped for a moment
  const value = (opening: Set<string>) => buildTree(0, p, ok([{ name: "a", state: "stopped", status: "stopped" }] as never), { me: "me", host: hostOf(cfgOf(...MAPPED)), tabs: tabsOf([]), opening }).nodes[0]?.contextValue;
  assert.equal(value(new Set()), "session start");
  assert.equal(value(new Set(["a"])), undefined, "no button at all");
});
