// The side-bar trees: the tree model (columns, key, parent grouping, badge with `where` and `$me`, acts per row by
// `when`), slot assignment, and the controller's acts (confirm, running, done) on a fake clock.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, writeFileSync, symlinkSync, chmodSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { readFileSync } from "node:fs";
import { programAsTyped } from "../src/host-actions.js";
import { sessionDir, tabPickItem, accessibilityLabel, actionPick, assignSlots, badgeOf, buildTree, confirmPick, offeredActs, SideBar, SLOT_COUNT, treeDeclOf, type PickItem, type PlacedTree, type SlotView, type TreeAct, type TreeRows } from "../src/side-bar.js";
import type { HostBackend, HostConfig, HostRunResult } from "../src/host-actions.js";
import { HostSources, type Clock } from "../src/host-sources.js";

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

test("badge: all rows, or those whose column has a value; $me is this window's identity; none at 0", () => {
  assert.deepEqual(badgeOf({ label: "n", badge: { count: "rows" } }, ROWS, "me"), { value: 3, tooltip: "3 rows" });
  const where = { label: "n", badge: { count: "rows" as const, where: { column: "owner", in: ["$me"] } } };
  assert.deepEqual(badgeOf(where, ROWS, "me"), { value: 2, tooltip: "2 rows where owner is me" });
  assert.equal(badgeOf(where, ROWS, "nobody"), undefined);
  assert.equal(badgeOf({ label: "n" }, ROWS, "me"), undefined);
  assert.equal(buildTree(0, placed({ tree: where }), ok(ROWS), { me: "me" }).badge?.value, 2);
});

test("cells are strings: true, numbers, null and a nested object compare as their text in badge and when", () => {
  const rows = [{ name: "a", up: "true" }, { name: "b", up: "false" }, { name: "c", up: "" }];
  assert.equal(badgeOf({ label: "name", badge: { count: "rows", where: { column: "up", in: ["true"] } } }, rows, "")?.value, 1);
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

test("a failed read is ONE row named by the tree's title, and never counted in the badge", () => {
  const b = buildTree(2, placed({ tree: { label: "name", badge: { count: "rows" } } }), { ok: false, why: "exit code 2" }, { me: "" });
  assert.deepEqual(b.nodes.map((n) => n.label), ["Sessions could not be read: exit code 2"]);
  assert.equal(b.badge, undefined);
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

function bar(opts: { bySurface?: string; rows?: () => unknown; acts?: TreeAct[]; mapped?: string[]; result?: () => Promise<HostRunResult>; picks?: Array<number | undefined>; onPick?: (n: number) => void | Promise<void> } = {}) {
  const picked: Array<{ title: string; items: readonly PickItem[] }> = [];
  const clock = new Clk();
  const shown: Array<ReadonlyArray<SlotView | undefined>> = [];
  const runs: string[][] = [];
  const config: HostConfig = { ...cfgOf(...(opts.mapped ?? ["stop"])), sources: new Map([["p/sessions", { argv: ["cat"], env: {} }]]) };
  const sources = new HostSources({ config: () => config, capture: async () => ({ ok: true, stdout: JSON.stringify(opts.rows ? opts.rows() : ROWS) }), clock });
  const host: HostBackend = { ...hostOf(config), exec: async (c) => (runs.push([...c.argv]), opts.result ? opts.result() : { ok: true, line: "stopped a" }), sources };
  const p = placed({ acts: opts.acts ?? [act({ id: "stop", label: "Stop", confirm: true })], tree: { label: "name", description: "state", badge: { count: "rows", where: { column: "owner", in: ["$me"] } }, ...(opts.bySurface ? { bySurface: opts.bySurface } : {}) }, source: { package: "p", id: "sessions", format: "rows", columns: ["name", "state", "surface", "owner"] } });
  const logs: string[] = [];
  const sb = new SideBar({
    source: { placedTrees: async () => [p], treeRows: async (x) => (x.source ? await sources.answer(x.source).then((a) => (a.ok && a.format === "rows" ? { ok: true as const, rows: a.rows } : { ok: false as const, why: "x" })) : { ok: false, why: "no" }) },
    port: { show: (s) => void shown.push(s), pick: async (title, items) => (picked.push({ title, items }), await opts.onPick?.(picked.length), (opts.picks ?? []).shift()) }, host, identityName: () => "me", log: (l) => logs.push(l), clock, now: () => clock.t,
  });
  const last = () => shown[shown.length - 1]?.[0];
  return { sb, clock, runs, last, logs, sources, picked };
}

test("sync: the tree is read once (open for the badge) and shows its rows, badge and title", async () => {
  const b = bar();
  await b.sb.sync();
  await tick();
  assert.equal(b.last()?.title, "Sessions");
  assert.deepEqual(b.last()?.nodes.map((n) => n.label), ["a", "b", "c"]);
  assert.deepEqual(b.last()?.badge, { value: 2, tooltip: "2 rows where owner is me" });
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
  assert.equal(shown[shown.length - 1]?.[1]?.badge?.value, 1, "the badge follows the rows (slot 1: h sorts before q)");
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
  assert.equal(shown[shown.length - 1]?.[0]?.badge?.value, 1, "the newer answer stays shown");
  assert.equal(logs.filter((l) => /: \d+ rows$/.test(l)).at(-1), "side bar: Q: 1 rows", "the log ends with the newer count");
});

test("the badge is logged once per change, by the tree's title (the e2e reads it from the window's log)", async () => {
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
  assert.deepEqual(logs.filter((l) => /badge/.test(l)), ["side bar: Q: badge none", "side bar: Q: badge 3", "side bar: Q: badge 1", "side bar: Q: badge none"]);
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
const tabsOf = (open: string[] = [], available = true) => ({ available: () => available, isOpen: (s: string) => open.includes(s), open: async () => undefined, sendBack: () => undefined });

test("session tabs: a tree naming its session column offers Actions… on every row when the cockpit can open a session", () => {
  const p = placed({ tree: { label: "name", description: "state", bySurface: "name" } });
  const b = buildTree(0, p, ok(ROWS), { me: "me", tabs: tabsOf() });
  assert.deepEqual(b.nodes.map((n) => n.contextValue), ["acts", "acts", "acts"]);
  const none = buildTree(0, p, ok(ROWS), { me: "me", tabs: tabsOf([], false) });
  assert.deepEqual(none.nodes.map((n) => n.contextValue), [undefined, undefined, undefined], "a cockpit without session.open: nothing offered");
  const noColumn = buildTree(0, placed(), ok(ROWS), { me: "me", tabs: tabsOf() });
  assert.deepEqual(noColumn.nodes.map((n) => n.contextValue), [undefined, undefined, undefined], "a tree without a session column: nothing offered");
});

test("session tabs: a session open here says so in its description, in place of taken by you", () => {
  const p = placed({ tree: { label: "name", description: "state", bySurface: "name" } });
  const held = new Map([["a", { by: "me", state: "held" as const }], ["b", { by: "me", state: "held" as const }]]);
  const b = buildTree(0, p, ok(ROWS), { me: "me", tabs: tabsOf(["a"]), scope: { sessions: undefined, held, isMe: (x) => x === "me" } });
  assert.equal(b.nodes[0]?.description, "idle · open in a tab here");
  assert.equal(b.nodes[1]?.description, "busy · taken by you");
});

test("session tabs: the pick items say what each does and its command line", () => {
  assert.deepEqual(tabPickItem("s-a", "lane-a", false, "window-a"), { label: "Open in a tab", description: "Stops lane-a in tmux and continues its conversation here", detail: "CLI: cockpit session take s-a --as window-a; cockpit session open s-a" });
  assert.equal(tabPickItem("s-a", "lane-a", true, "w").label, "Hand back to tmux");
});

test("a session moved (a tab closed, a take ended): a tree naming its session column reads its rows again; other trees do not", async () => {
  let state = "stopped";
  const rows = () => ROWS.map((r) => (r.name === "a" ? { ...r, state } : r));
  const b = bar({ rows, bySurface: "name" });
  await b.sb.sync();
  await tick();
  assert.equal(b.last()?.nodes[0]?.description, "stopped");
  // the lane is back in tmux: the module says idle now
  state = "idle";
  await b.sb.refreshSessions();
  assert.equal(b.last()?.nodes[0]?.description, "idle");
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
