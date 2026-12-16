// A take this window holds is refreshed every 30 s (feature session.take-refresh), so the host can take a session back once the
// window that held it is gone. These tests drive OpenTabs with a fake module and a hand-fired timer, and the CLI with a fake cockpit.
import { test } from "node:test";
import assert from "node:assert/strict";
import { OpenTabs, REFRESH_MS, TAKE_TTL_S, type OpenedTab, type SessionTabCalls, type TabExit, type TabHost, type TabRecords } from "../src/sessions/open-tabs.js";
import { SESSION_OPEN_UNAVAILABLE, cockpitHasTakeRefresh, type Outcome, type SessionOpened } from "../src/transport/port.js";

const OPENED: SessionOpened = { dir: "/work/lane-a", id: "c0ffee", program: "agent", args: ["--resume", "c0ffee"] };
const settle = async (): Promise<void> => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
};

type Answer = Outcome<unknown> | "throws";

function fake(over: Partial<{ feature: boolean; noRefresh: boolean; answers: Answer[]; records: TabRecords; states: Record<number, "runs" | "gone" | "other">; reconnect: number[]; adopt: boolean }> = {}) {
  const calls: string[] = [];
  const answers = over.answers ?? [];
  const c: SessionTabCalls = {
    sessionTake: async (node, as) => (calls.push(`take ${node} --as ${as}`), { ok: true, value: { take: "t1", node, by: as, since: "now" } }),
    sessionOpen: async (name) => (calls.push(`open ${name}`), { ok: true, value: OPENED }),
    sessionHandover: async (name, pid) => (calls.push(`handover ${name}${pid !== undefined ? ` --wait-pid ${pid}` : ""}`), { ok: true, value: {} }),
    sessionRelease: async (node) => (calls.push(`release ${node}`), { ok: true, value: [] }),
    ...(over.noRefresh ? {} : {
      sessionTakeRefreshAvailable: async () => (calls.push("feature?"), over.feature ?? true),
      sessionTakeRefresh: async (node: string, as: string, ttl: number) => {
        calls.push(`refresh ${node} --as ${as} --ttl ${ttl}`);
        const a = answers.shift() ?? { ok: true, value: { node, by: as, refreshedAt: "2026-12-16T10:00:00Z", ttl } };
        if (a === "throws") throw new Error("cockpit timed out");
        return a;
      },
    }),
  };
  const timers: Array<{ ms: number; f: () => void; stopped: boolean }> = [];
  const logs: string[] = [];
  const warned: string[] = [];
  const infos: string[] = [];
  const tabs: Array<{ close: () => void }> = [];
  let records: TabRecords = over.records ?? {};
  const tabOf = (pid: number): OpenedTab => {
    let onClosed: ((e: TabExit) => void) | undefined;
    const t = { close: () => onClosed?.({ by: "closed" }) };
    tabs.push(t);
    return { pid: Promise.resolve(pid), close: () => t.close(), onClosed: (f) => (onClosed = f) };
  };
  const host: TabHost = {
    openTab: () => tabOf(4242),
    warn: (s) => void warned.push(s),
    status: () => undefined,
    info: (s) => void infos.push(s),
    log: (l) => void logs.push(l),
    endProcess: () => "ended",
    records: { get: () => records, set: (v) => void (records = v) },
    window: "w-new",
    processState: (pid) => over.states?.[pid] ?? "gone",
    reconnected: async (pid) => (over.reconnect?.includes(pid) ? tabOf(pid) : undefined),
    ...(over.adopt ? { adoptChat: (_id: string, pid: number) => tabOf(pid) } : {}),
    every: (ms, f) => {
      const t = { ms, f, stopped: false };
      timers.push(t);
      return () => void (t.stopped = true);
    },
  };
  let changes = 0;
  const ct = new OpenTabs(() => c, host, () => "window-a", () => void changes++);
  const running = () => timers.filter((t) => !t.stopped);
  /** fire every running timer once, as its interval would */
  const tick = async () => {
    for (const t of running()) t.f();
    await settle();
  };
  const refreshes = () => calls.filter((l) => l.startsWith("refresh "));
  return { ct, calls, timers, running, tick, logs, warned, infos, tabs, refreshes, changes: () => changes };
}

test("a take this window made is refreshed at once and then every 30 s, with --ttl 90 and the take's --as; one start line, no line per refresh", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(REFRESH_MS, 30_000);
  assert.equal(TAKE_TTL_S, 90);
  assert.deepEqual(f.running().map((t) => t.ms), [30_000], "one timer, every 30 s");
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 90"], "the first refresh right after the take");
  await f.tick();
  await f.tick();
  assert.deepEqual(f.refreshes(), Array(3).fill("refresh s-a --as window-a --ttl 90"));
  assert.ok(f.ct.isRefreshing("s-a"));
  assert.deepEqual(f.logs.filter((l) => /refresh/.test(l)), ["session s-a: refreshing its take every 30 s (ttl 90 s, as window-a)"]);
  assert.equal(f.calls.indexOf("take s-a --as window-a"), 0, "the take comes first");
});

test("no timer and no refresh while no take is held", async () => {
  const f = fake();
  await f.ct.releaseStale(new Map());
  await settle();
  assert.equal(f.timers.length, 0);
  assert.deepEqual(f.refreshes(), []);
});

test("without the feature: no refresh call and no timer; the open goes as before", async () => {
  const f = fake({ feature: false });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(f.timers.length, 0);
  assert.deepEqual(f.refreshes(), []);
  assert.deepEqual(f.calls, ["take s-a --as window-a", "feature?", "open s-a"]);
  assert.ok(f.ct.isOpen("s-a"));
  const g = fake({ noRefresh: true });
  await g.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(g.timers.length, 0);
  assert.deepEqual(g.calls, ["take s-a --as window-a", "open s-a"], "a transport without the calls: exactly as today");
});

test("closing the tab stops refreshing before the release; nothing more is refreshed", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  f.tabs[0]?.close();
  await settle();
  assert.equal(f.running().length, 0);
  assert.ok(!f.ct.isRefreshing("s-a"));
  assert.ok(f.calls.includes("release s-a"));
  const before = f.refreshes().length;
  await f.tick();
  for (const t of f.timers) t.f();
  await settle();
  assert.equal(f.refreshes().length, before, "a stopped timer's late tick sends nothing");
  assert.deepEqual(f.logs.filter((l) => /stopped refreshing/.test(l)), ["session s-a: stopped refreshing its take (released)"]);
});

test("hand back (the act) stops refreshing", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  f.ct.sendBack("s-a");
  await settle();
  assert.equal(f.running().length, 0);
  assert.ok(f.calls.includes("release s-a"));
});

test("an open the module refuses releases the take, and no refresh stays", async () => {
  const f = fake();
  const c = f.ct as unknown as { calls: () => SessionTabCalls };
  const calls = c.calls();
  calls.sessionOpen = async () => ({ ok: false, refusal: { code: "session.busy", reason: "busy" } });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(f.running().length, 0);
  assert.ok(!f.ct.isRefreshing("s-a"));
  assert.ok(f.calls.includes("release s-a"));
});

test("the window going (deactivate) stops refreshing and leaves the take; a rebuild stops it too", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  f.ct.stopRefreshing();
  assert.equal(f.running().length, 0);
  assert.ok(!f.calls.includes("release s-a"), "the take is left to the host");
  assert.ok(f.ct.isOpen("s-a"));
  assert.deepEqual(f.logs.filter((l) => /stopped refreshing/.test(l)), ["session s-a: stopped refreshing its take (the window closes)"]);
  const g = fake();
  await g.ct.openTab("s-a", "lane-a");
  await settle();
  g.ct.dispose();
  await settle();
  assert.equal(g.running().length, 0);
  assert.deepEqual(g.logs.filter((l) => /stopped refreshing/.test(l)), ["session s-a: stopped refreshing its take (the workbench is rebuilt)"]);
});

test("a stop while the feature is still being asked starts no timer", async () => {
  const f = fake();
  let answer: ((v: boolean) => void) | undefined;
  const c = (f.ct as unknown as { calls: () => SessionTabCalls }).calls();
  c.sessionTakeRefreshAvailable = () => new Promise((res) => (answer = res));
  await f.ct.openTab("s-a", "lane-a");
  f.ct.stopRefreshing();
  answer?.(true);
  await settle();
  assert.equal(f.timers.length, 0);
  assert.deepEqual(f.refreshes(), []);
});

test("a take adopted after a reload is refreshed by the adopting window: a reconnected tab and a chat that ran on", async () => {
  const f = fake({ records: { "s-a": { pid: 77, mark: "c0ffee", window: "w-old" } }, states: { 77: "runs" }, reconnect: [77] });
  await f.ct.releaseStale(new Map([["s-a", { by: "window-a", state: "held" }]]));
  await settle();
  assert.ok(f.ct.isOpen("s-a"));
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 90"]);
  assert.equal(f.running().length, 1);
  const g = fake({ records: { "s-b": { pid: 88, mark: "beef", chat: true, window: "w-old" } }, adopt: true });
  await g.ct.releaseStale(new Map([["s-b", { by: "window-a", state: "held" }]]));
  await settle();
  assert.deepEqual(g.refreshes(), ["refresh s-b --as window-a --ttl 90"]);
  // a reconnected tab whose take is not this window's: not refreshed
  const h = fake({ records: { "s-c": { pid: 99, mark: "c0de", window: "w-old" } }, states: { 99: "runs" }, reconnect: [99] });
  await h.ct.releaseStale(new Map([["s-c", { by: "window-b", state: "held" }]]));
  await settle();
  assert.equal(h.timers.length, 0);
});

for (const code of ["session.not-held", "session.take-other"]) {
  test(`a refresh refused with ${code} stops refreshing, logs it and reads the rows again; it does not take the session again`, async () => {
    const f = fake({ answers: [{ ok: true, value: {} }, { ok: false, refusal: { code, reason: "s-a: no take of yours" } }] });
    await f.ct.openTab("s-a", "lane-a");
    await settle();
    const changed = f.changes();
    await f.tick();
    assert.equal(f.running().length, 0);
    assert.ok(!f.ct.isRefreshing("s-a"));
    assert.ok(f.changes() > changed, "the rows are read again");
    assert.equal(f.calls.filter((l) => l.startsWith("take ")).length, 1, "never taken again by itself");
    assert.ok(!f.calls.includes("release s-a"));
    assert.equal(f.warned.length + f.infos.length, 0, "no toast");
    assert.ok(f.logs.includes(`session s-a: take refresh refused (${code}): s-a: no take of yours`));
    assert.equal(f.logs.filter((l) => /stopped refreshing/.test(l)).length, 1);
    await f.tick();
    assert.equal(f.refreshes().length, 2);
  });
}

test("a transient failure (timeout, cockpit busy) is logged and tried again at the next tick, with no toast", async () => {
  const f = fake({ answers: ["throws", { ok: false, refusal: { code: "session.busy", reason: "the module is busy" } }] });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  await f.tick();
  await f.tick();
  assert.equal(f.refreshes().length, 3);
  assert.ok(f.ct.isRefreshing("s-a"));
  assert.equal(f.running().length, 1);
  assert.equal(f.warned.length + f.infos.length, 0, "no toast");
  assert.deepEqual(f.logs.filter((l) => /take refresh/.test(l)), [
    "session s-a: take refresh failed, tried again in 30 s: cockpit timed out",
    "session s-a: take refresh refused (session.busy), tried again in 30 s: the module is busy",
  ]);
});

test("a tick while the last refresh still runs sends no second one", async () => {
  const f = fake();
  let release: (() => void) | undefined;
  const c = (f.ct as unknown as { calls: () => SessionTabCalls }).calls();
  const orig = c.sessionTakeRefresh;
  c.sessionTakeRefresh = (node, as, ttl) => new Promise((res) => (release = () => void orig?.(node, as, ttl).then(res)));
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  await f.tick();
  await f.tick();
  assert.deepEqual(f.refreshes(), [], "still the first one, held");
  release?.();
  await settle();
  assert.equal(f.refreshes().length, 1);
});

test("a tab close whose hand back throws before the release still stops refreshing: the take stays held, and is not refreshed on", async () => {
  const f = fake();
  const c = (f.ct as unknown as { calls: () => SessionTabCalls }).calls();
  // thrown before any promise: the hand back's own catch does not see it, so the close goes straight to its finally
  c.sessionHandover = () => {
    throw new Error("cockpit: transport gone");
  };
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.ok(f.ct.isRefreshing("s-a"));
  // the close path itself (what the tab's onClosed runs), awaited here so its throw is seen rather than left unhandled
  const inner = f.ct as unknown as { open: Map<string, OpenedTab>; handBack: (session: string, lane: string, tab: OpenedTab) => Promise<void> };
  const tab = inner.open.get("s-a");
  assert.ok(tab);
  await assert.rejects(inner.handBack("s-a", "lane-a", tab), /transport gone/);
  assert.ok(!f.calls.includes("release s-a"), "the release never ran: the take is still held");
  assert.ok(!f.ct.isRefreshing("s-a"), "stopped by the close itself");
  assert.equal(f.running().length, 0);
  const before = f.refreshes().length;
  await f.tick();
  assert.equal(f.refreshes().length, before);
  assert.deepEqual(f.logs.filter((l) => /stopped refreshing/.test(l)), ["session s-a: stopped refreshing its take (the tab closed)"]);
});

test("a refresh that never answers: two more ticks send no second refresh (the call itself is counted, not its answer)", async () => {
  const f = fake();
  const c = (f.ct as unknown as { calls: () => SessionTabCalls }).calls();
  let sent = 0;
  c.sessionTakeRefresh = () => (sent++, new Promise<Outcome<unknown>>(() => undefined));
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(sent, 1, "the first refresh, at once");
  await f.tick();
  await f.tick();
  assert.equal(sent, 1, "no overlapping refresh");
  assert.ok(f.ct.isRefreshing("s-a"));
});

test("the feature word session.take-refresh", () => {
  assert.equal(cockpitHasTakeRefresh(JSON.stringify({ cockpit: "v0.6.0", features: ["session.open", "session.take-refresh"] })), true);
  assert.equal(cockpitHasTakeRefresh(JSON.stringify({ cockpit: "v0.6.0", features: ["session.open"] })), false);
  assert.equal(cockpitHasTakeRefresh("cockpit v0.5.31"), false);
});

test("the CLI sends take --refresh only with the feature: its words, and the module's refusals", async () => {
  const { mkdtempSync, writeFileSync, chmodSync, readFileSync, existsSync } = await import("node:fs");
  const { join } = await import("node:path");
  const { tmpdir } = await import("node:os");
  const { CliTransport } = await import("../src/transport/cli.js");
  const run = async (features: string[]) => {
    const dir = mkdtempSync(join(tmpdir(), "takerefresh-"));
    writeFileSync(join(dir, "version.json"), JSON.stringify({ cockpit: "v0.6.0", kernels: [], features }));
    const bin = join(dir, "cockpit");
    writeFileSync(bin, [
      "#!/bin/sh",
      'd=$(dirname "$0")',
      'echo "$*" >> "$d/calls.log"',
      'case "$1 $2 $3" in',
      '  "version --json "*) cat "$d/version.json" ;;',
      '  "session take lane-a") printf \'{"take":"t1","node":"%s","by":"%s","since":"now","refreshedAt":"2026-12-16T10:00:00Z","ttl":%s}\\n\' "$3" "$5" "$8" ;;',
      '  "session take lane-b") echo "cockpit: session.not-held: lane-b has no take" >&2; exit 1 ;;',
      '  "session take lane-c") echo "cockpit: session.take-other: lane-c is held by window-b" >&2; exit 1 ;;',
      '  *) echo "cockpit: unknown $*" >&2; exit 1 ;;',
      "esac",
    ].join("\n") + "\n");
    chmodSync(bin, 0o755);
    const t = new CliTransport({ executable: bin, cwd: dir });
    const calls = () => (existsSync(join(dir, "calls.log")) ? readFileSync(join(dir, "calls.log"), "utf8").split("\n").filter(Boolean) : []);
    return { t, calls };
  };
  const on = await run(["session.open", "session.take-refresh"]);
  assert.equal(await on.t.sessionTakeRefreshAvailable(), true);
  assert.deepEqual(await on.t.sessionTakeRefresh("lane-a", "window-a", 90), { ok: true, value: { take: "t1", node: "lane-a", by: "window-a", since: "now", refreshedAt: "2026-12-16T10:00:00Z", ttl: 90 } });
  assert.deepEqual(await on.t.sessionTakeRefresh("lane-b", "window-a", 90), { ok: false, refusal: { code: "session.not-held", reason: "lane-b has no take" } });
  assert.deepEqual(await on.t.sessionTakeRefresh("lane-c", "window-a", 90), { ok: false, refusal: { code: "session.take-other", reason: "lane-c is held by window-b" } });
  assert.ok(on.calls().includes("session take lane-a --as window-a --refresh --ttl 90"));
  const off = await run(["session.open"]);
  assert.equal(await off.t.sessionTakeRefreshAvailable(), false);
  const r = await off.t.sessionTakeRefresh("lane-a", "window-a", 90);
  assert.equal(r.ok, false);
  assert.equal(!r.ok && r.refusal.code, SESSION_OPEN_UNAVAILABLE);
  assert.ok(!off.calls().some((l) => l.startsWith("session take")), "nothing sent without the feature");
});
