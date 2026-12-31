// A take this window holds is refreshed every 30 s (feature session.take-refresh), so the host can take a session back once the
// window that held it is gone. These tests drive OpenTabs with a fake module and a hand-fired timer, and the CLI with a fake cockpit.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { ASK_WINDOW_MS, AnswerPresence, answeringPresence, OpenTabs, REFRESH_MS, STARTING_TTL_S, TAKE_TTL_S, PRESENCE_MS, WATCHDOG_MS, HEARTBEAT_MS, windowPresence, heartbeatPresence, heartbeatPath, mtimeOf, ClientPresenceSource, type OpenedTab, type SessionTabCalls, type TabExit, type TabHost, type TabRecords } from "../src/sessions/open-tabs.js";
import { SESSION_OPEN_UNAVAILABLE, cockpitHasTakeRefresh, cockpitHasTakeConversation, type Outcome, type SessionOpened } from "../src/transport/port.js";

const OPENED: SessionOpened = { dir: "/work/lane-a", id: "c0ffee", program: "agent", args: ["--resume", "c0ffee"] };
const settle = async (): Promise<void> => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
};

type Answer = Outcome<unknown> | "throws";

function fake(over: Partial<{ feature: boolean; noRefresh: boolean; answers: Answer[]; records: TabRecords; states: Record<number, "runs" | "gone" | "other">; reconnect: number[]; adopt: boolean; clock: { t: number }; lastPresent: () => number; leftOpenMs: number; busy: () => boolean; endResult: "ended" | "other"; keepAway: boolean; pid: "unknown" | Promise<number>; classCalls: boolean }> = {}) {
  const calls: string[] = [];
  const refreshConversation: string[] = [];
  const answers = over.answers ?? [];
  const c: SessionTabCalls = {
    sessionTake: async (node, as, conv) => (calls.push(`take ${node} --as ${as}${conv ? " --conversation" : ""}`), { ok: true, value: { take: "t1", node, by: as, since: "now" } }),
    sessionOpen: async (name) => (calls.push(`open ${name}`), { ok: true, value: OPENED }),
    sessionHandover: async (name, pid) => (calls.push(`handover ${name}${pid !== undefined ? ` --wait-pid ${pid}` : ""}`), { ok: true, value: {} }),
    sessionRelease: async (node) => (calls.push(`release ${node}`), { ok: true, value: [] }),
    ...(over.noRefresh ? {} : {
      sessionTakeRefreshAvailable: async () => (calls.push("feature?"), over.feature ?? true),
      sessionTakeRefresh: async (node: string, as: string, ttl: number, conv?: boolean) => {
        calls.push(`refresh ${node} --as ${as} --ttl ${ttl}`);
        if (conv) refreshConversation.push(node);
        const a = answers.shift() ?? { ok: true, value: { node, by: as, refreshedAt: "2026-12-16T10:00:00Z", ttl } };
        if (a === "throws") throw new Error("cockpit timed out");
        return a;
      },
    }),
  };
  // a class transport, as the cockpit CLI's is: its methods read `this` (sessionTakeRefresh asks this.sessionTakeRefreshAvailable)
  class ClassCalls implements SessionTabCalls {
    constructor(private readonly inner: SessionTabCalls) {}
    sessionTake(node: string, as: string, conv?: boolean) { return this.inner.sessionTake!(node, as, conv); }
    sessionOpen(name: string) { return this.inner.sessionOpen!(name); }
    sessionHandover(name: string, pid?: number) { return this.inner.sessionHandover!(name, pid); }
    sessionRelease(node: string) { return this.inner.sessionRelease!(node); }
    sessionTakeRefreshAvailable() { return this.inner.sessionTakeRefreshAvailable!(); }
    async sessionTakeRefresh(node: string, as: string, ttl: number, conv?: boolean): Promise<Outcome<unknown>> {
      if (!(await this.sessionTakeRefreshAvailable())) return { ok: false, refusal: { code: SESSION_OPEN_UNAVAILABLE, reason: "no feature" } };
      return this.inner.sessionTakeRefresh!(node, as, ttl, conv);
    }
  }
  const t: SessionTabCalls = over.classCalls ? new ClassCalls(c) : c;
  const timers: Array<{ ms: number; f: () => void; stopped: boolean }> = [];
  const logs: string[] = [];
  const warned: string[] = [];
  const infos: string[] = [];
  const statuses: string[] = [];
  const tabs: Array<{ close: () => void }> = [];
  let records: TabRecords = over.records ?? {};
  const ended: number[] = [];
  const tabOf = (pid: number): OpenedTab => {
    let onClosed: ((e: TabExit) => void) | undefined;
    const t = { close: () => onClosed?.({ by: "closed" }) };
    tabs.push(t);
    return { pid: Promise.resolve(pid), close: () => t.close(), onClosed: (f) => (onClosed = f) };
  };
  const host: TabHost = {
    openTab: () => (over.pid === undefined ? tabOf(4242) : { ...tabOf(4242), pid: over.pid === "unknown" ? Promise.resolve(undefined) : over.pid }),
    ...(over.keepAway ? { keepTakeWhileAway: true } : {}),
    warn: (s) => void warned.push(s),
    status: (s, o) => void statuses.push(o?.untilFront ? `${s} (until in front)` : s),
    info: (s) => void infos.push(s),
    log: (l) => void logs.push(l),
    endProcess: (pid) => (ended.push(pid), over.endResult ?? "ended"),
    records: { get: () => records, set: (v) => void (records = v) },
    window: "w-new",
    processState: (pid) => over.states?.[pid] ?? "gone",
    reconnected: async (pid) => (over.reconnect?.includes(pid) ? tabOf(pid) : undefined),
    ...(over.adopt ? { adoptChat: (_id: string, pid: number) => tabOf(pid) } : {}),
    // the window state's presence, as the controller gives it: last seen `lastPresent()`, present within PRESENCE_MS
    ...(over.lastPresent ? { presence: () => windowPresence({ focused: false }, (over.lastPresent as () => number)(), over.clock ? over.clock.t : Date.now()) } : {}),
    ...(over.leftOpenMs !== undefined ? { leftOpenMs: () => over.leftOpenMs as number } : {}),
    firstRefreshMs: 50,
    ...(over.busy ? { busy: () => (over.busy as () => boolean)() } : {}),
    wait: async () => undefined,
    every: (ms, f) => {
      const t = { ms, f, stopped: false };
      timers.push(t);
      return () => void (t.stopped = true);
    },
  };
  let changes = 0;
  const ct = new OpenTabs(() => t, host, () => "window-a", () => void changes++, over.clock ? () => (over.clock as { t: number }).t : Date.now);
  const running = () => timers.filter((t) => !t.stopped);
  /** fire every running timer once, as its interval would */
  const tick = async () => {
    for (const t of running()) t.f();
    await settle();
  };
  const refreshes = () => calls.filter((l) => l.startsWith("refresh "));
  return { ct, calls, timers, running, tick, logs, warned, infos, statuses, tabs, refreshes, ended, refreshConversation, changes: () => changes };
}

test("a take this window made is refreshed at once and then every 30 s, with --ttl 300 and the take's --as; one start line, no line per refresh", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(REFRESH_MS, 30_000);
  assert.equal(TAKE_TTL_S, 300);
  assert.deepEqual(f.running().map((t) => t.ms), [30_000], "one timer, every 30 s");
  assert.equal(STARTING_TTL_S, 120);
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 120", "refresh s-a --as window-a --ttl 300"], "the first right after the take, sooner lapsed while nothing runs yet; the second as soon as the conversation runs");
  assert.ok(f.calls.indexOf("refresh s-a --as window-a --ttl 120") < f.calls.indexOf("open s-a"), "before the open ends the program in tmux");
  await f.tick();
  await f.tick();
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 120", ...Array(3).fill("refresh s-a --as window-a --ttl 300")], "300 once the conversation runs");
  assert.ok(f.ct.isRefreshing("s-a"));
  assert.deepEqual(f.logs.filter((l) => /refresh/.test(l)), ["session s-a: refreshing its take every 30 s (ttl 120 s until its conversation runs, then 300 s, as window-a)"]);
  assert.equal(f.calls.indexOf("take s-a --as window-a --conversation"), 0, "the take comes first");
});

test("a take that cannot be refreshed: the session is not opened (its program in tmux runs on), the take ends and the person reads why", async () => {
  const no = (code: string, reason: string): Answer => ({ ok: false, refusal: { code, reason } });
  for (const [answers, why, sent] of [
    [["throws", "throws"], "cockpit timed out", 2],
    [[no("session.busy", "the module is busy"), no("session.busy", "the module is busy")], "the module is busy", 2],
    [[no("session.take-other", "held by window-b")], "held by window-b", 1],
  ] as Array<[Answer[], string, number]>) {
    const f = fake({ answers });
    await f.ct.openTab("s-a", "lane-a");
    await settle();
    assert.ok(!f.calls.includes("open s-a"), why);
    assert.equal(f.refreshes().length, sent, why);
    assert.equal(f.calls.filter((c) => c === "release s-a").length, 1, why);
    assert.deepEqual(f.warned, [`Can't open lane-a now: ${why}`]);
    assert.equal(f.running().length, 0);
    assert.equal(f.ct.isOpen("s-a"), false);
  }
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
  assert.deepEqual(f.calls, ["take s-a --as window-a --conversation", "feature?", "open s-a"]);
  assert.ok(f.ct.isOpen("s-a"));
  const g = fake({ noRefresh: true });
  await g.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(g.timers.length, 0);
  assert.deepEqual(g.calls, ["take s-a --as window-a --conversation", "open s-a"], "a transport without the calls: exactly as today");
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
  const open = f.ct.openTab("s-a", "lane-a");
  await settle();
  f.ct.stopRefreshing();
  answer?.(true);
  await open;
  await settle();
  assert.ok(!f.calls.includes("open s-a"), "the window goes: the program in tmux is left running");
  assert.equal(f.timers.length, 0);
  assert.deepEqual(f.refreshes(), []);
});

test("a take adopted after a reload is refreshed by the adopting window: a reconnected tab and a chat that ran on", async () => {
  const f = fake({ records: { "s-a": { pid: 77, mark: "c0ffee", window: "w-old" } }, states: { 77: "runs" }, reconnect: [77] });
  await f.ct.releaseStale(new Map([["s-a", { by: "window-a", state: "held" }]]));
  await settle();
  assert.ok(f.ct.isOpen("s-a"));
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 300"]);
  assert.equal(f.running().length, 1);
  const g = fake({ records: { "s-b": { pid: 88, mark: "beef", chat: true, window: "w-old" } }, adopt: true });
  await g.ct.releaseStale(new Map([["s-b", { by: "window-a", state: "held" }]]));
  await settle();
  assert.deepEqual(g.refreshes(), ["refresh s-b --as window-a --ttl 300"]);
  // a reconnected tab whose take is not this window's: not refreshed
  const h = fake({ records: { "s-c": { pid: 99, mark: "c0de", window: "w-old" } }, states: { 99: "runs" }, reconnect: [99] });
  await h.ct.releaseStale(new Map([["s-c", { by: "window-b", state: "held" }]]));
  await settle();
  assert.equal(h.timers.length, 0);
});

for (const code of ["session.not-held", "session.take-other"]) {
  test(`a refresh refused with ${code} stops refreshing, logs it and reads the rows again; it does not take the session again`, async () => {
    const f = fake({ answers: [{ ok: true, value: {} }, { ok: true, value: {} }, { ok: false, refusal: { code, reason: "s-a: no take of yours" } }] });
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
    assert.equal(f.refreshes().length, 3);
  });
}

test("a transient failure (timeout, cockpit busy) is logged and tried again at the next tick, with no toast", async () => {
  const f = fake({ answers: ["throws", { ok: true, value: {} }, { ok: true, value: {} }, { ok: false, refusal: { code: "session.busy", reason: "the module is busy" } }] });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.ok(f.ct.isOpen("s-a"), "the first refresh is asked once more at once: the open goes on");
  await f.tick();
  await f.tick();
  assert.equal(f.refreshes().length, 5);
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
  const open = f.ct.openTab("s-a", "lane-a");
  await settle();
  await f.tick();
  await f.tick();
  assert.deepEqual(f.refreshes(), [], "still the first one, held");
  assert.ok(!f.calls.includes("open s-a"), "the open waits for it");
  release?.();
  await open;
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
  const open = f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(sent, 1, "the first refresh, at once");
  await f.tick();
  await f.tick();
  assert.equal(sent, 1, "no overlapping refresh");
  assert.ok(f.ct.isRefreshing("s-a"));
  // the open does not wait for it without end: the program in tmux runs on, the take ends
  await open;
  assert.ok(!f.calls.includes("open s-a") && f.calls.includes("release s-a"));
  assert.ok(!f.ct.isRefreshing("s-a"));
  assert.match(f.warned.join(), /^Can't open lane-a now: the cockpit did not answer within \d+ s$/);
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
  assert.deepEqual(await on.t.sessionTakeRefresh("lane-a", "window-a", TAKE_TTL_S), { ok: true, value: { take: "t1", node: "lane-a", by: "window-a", since: "now", refreshedAt: "2026-12-16T10:00:00Z", ttl: 300 } });
  assert.deepEqual(await on.t.sessionTakeRefresh("lane-b", "window-a", TAKE_TTL_S), { ok: false, refusal: { code: "session.not-held", reason: "lane-b has no take" } });
  assert.deepEqual(await on.t.sessionTakeRefresh("lane-c", "window-a", TAKE_TTL_S), { ok: false, refusal: { code: "session.take-other", reason: "lane-c is held by window-b" } });
  assert.ok(on.calls().includes("session take lane-a --as window-a --refresh --ttl 300"));
  const off = await run(["session.open"]);
  assert.equal(await off.t.sessionTakeRefreshAvailable(), false);
  const r = await off.t.sessionTakeRefresh("lane-a", "window-a", TAKE_TTL_S);
  assert.equal(r.ok, false);
  assert.equal(!r.ok && r.refusal.code, SESSION_OPEN_UNAVAILABLE);
  assert.ok(!off.calls().some((l) => l.startsWith("session take")), "nothing sent without the feature");
});

// ---- presence (19.12.): a window can live on with no client (code-server after the browser closed). The take is refreshed only
// while a client is present; with no client for kton.sessions.leftOpenMinutes the window ends its own idle conversation views.

const MIN = 60_000;

test("presence from the window state: focused or active now, or a change within 5 min; last seen now, else at the change", () => {
  const T = 100 * MIN;
  assert.deepEqual(windowPresence({ focused: true }, 5, T), { present: true, since: T });
  assert.deepEqual(windowPresence({ focused: false, active: true }, 5, T), { present: true, since: T });
  assert.deepEqual(windowPresence({ focused: false, active: false }, T - 4 * MIN, T), { present: true, since: T - 4 * MIN });
  assert.deepEqual(windowPresence({ focused: false }, T - 6 * MIN, T), { present: false, since: T - 6 * MIN });
  assert.equal(PRESENCE_MS, 5 * MIN);
});

test("code-server's heartbeat: the file three levels above the global storage; fresh (under 3 min) is present, stale is absent", () => {
  assert.equal(heartbeatPath("/home/u/.local/share/code-server/User/globalStorage/pub.ext"), "/home/u/.local/share/code-server/heartbeat");
  assert.equal(HEARTBEAT_MS, 3 * MIN);
  const T = 100 * MIN;
  assert.deepEqual(heartbeatPresence(T - 2 * MIN, T), { present: true, since: T });
  assert.deepEqual(heartbeatPresence(T - 4 * MIN, T), { present: false, since: T - 4 * MIN });
});

test("client presence: a readable heartbeat decides alone (stale is absent even while the window says focused); no file or a stat error falls back to the window state; the source is logged once", () => {
  const T = 100 * MIN;
  const logs: string[] = [];
  let mtime: number | Error = T - MIN;
  const stat = (p: string) => {
    assert.equal(p, "/d/heartbeat");
    if (mtime instanceof Error) throw mtime;
    return { mtimeMs: mtime };
  };
  const focused = () => windowPresence({ focused: true }, T, T);
  const src = new ClientPresenceSource("/d/heartbeat", focused, (l) => void logs.push(l), () => T, stat);
  assert.deepEqual(src.presence(), { present: true, since: T }, "fresh: present");
  mtime = T - 4 * MIN;
  assert.deepEqual(src.presence(), { present: false, since: T - 4 * MIN }, "stale: absent, though the window says focused");
  assert.deepEqual(logs, ["sessions: client presence from /d/heartbeat (code-server heartbeat)"], "said once");
  mtime = Object.assign(new Error("ENOENT: no such file"), { code: "ENOENT" });
  assert.deepEqual(src.presence(), { present: true, since: T }, "no file: the window state (focused)");
  mtime = Object.assign(new Error("EACCES: permission denied"), { code: "EACCES" });
  assert.deepEqual(src.presence(), { present: true, since: T }, "a stat error: the window state");
  assert.deepEqual(logs, ["sessions: client presence from /d/heartbeat (code-server heartbeat)", "sessions: client presence from the window state"]);
  // desktop VS Code: no heartbeat file asked at all
  const away = () => windowPresence({ focused: false }, T - 6 * MIN, T);
  const desk = new ClientPresenceSource(undefined, away, (l) => void logs.push(l), () => T, () => assert.fail("no stat without a file"));
  assert.deepEqual(desk.presence(), { present: false, since: T - 6 * MIN });
  assert.equal(mtimeOf("/no/such/file/here"), undefined, "the real stat: a missing file is undefined");
});

test("presence: a stale heartbeat stops the take refresh and the idle view is ended and released at once, while the window still says focused", async () => {
  const clock = { t: 1_000_000 };
  let beat = clock.t;
  const f = fake({ clock, leftOpenMs: 3 * MIN, states: { 4242: "runs" } });
  const src = new ClientPresenceSource("/d/heartbeat", () => windowPresence({ focused: true }, clock.t, clock.t), () => undefined, () => clock.t, () => ({ mtimeMs: beat }));
  (f.ct as unknown as { host: { presence: () => unknown } }).host.presence = () => src.presence();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(f.refreshes().length, 2);
  clock.t += 2 * MIN;
  beat = clock.t;
  await f.tick();
  assert.equal(f.refreshes().length, 3, "a fresh heartbeat: refreshed");
  clock.t += 4 * MIN;
  // only the refresh timer fires (the watchdog's next tick is up to a minute away)
  for (const t of f.running().filter((t) => t.ms === REFRESH_MS)) t.f();
  await settle();
  assert.equal(f.refreshes().length, 3, "a heartbeat 4 min old: not refreshed, whatever the window says");
  assert.deepEqual(f.ended, [4242], "the refresh's look ends the idle view at once, not at the watchdog's next tick");
  assert.ok(f.calls.includes("release s-a"));
});

test("presence: with no client the take is still refreshed for leftOpenMinutes, so it never lapses before the view is ended and released", async () => {
  const clock = { t: 1_000_000 };
  const seen = clock.t;
  const f = fake({ clock, lastPresent: () => seen, leftOpenMs: 10 * MIN, states: { 4242: "runs" } });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  clock.t += 6 * MIN;
  await f.tick();
  assert.equal(f.refreshes().length, 3, "no client for 6 min, within 10: refreshed");
  assert.deepEqual(f.ended, []);
  assert.ok(!f.logs.some((l) => /no window client/.test(l)));
  clock.t += 3 * MIN;
  await f.tick();
  assert.equal(f.refreshes().length, 4, "9 min: refreshed");
  clock.t += 2 * MIN;
  await f.tick();
  assert.equal(f.refreshes().length, 4, "11 min: not refreshed");
  assert.deepEqual(f.ended, [4242], "and the idle view is ended in the same tick");
  const after = f.calls.slice(f.calls.indexOf("open s-a") + 1).filter((l) => !l.startsWith("refresh"));
  assert.deepEqual(after, ["release s-a", "handover s-a --wait-pid 4242"], "released, then handed back");
});

test("presence: a closed browser under code-server with the default 3 min releases the take within 3.5 min of the last heartbeat (it lapsed after about 8 before)", async () => {
  const clock = { t: 1_000_000 };
  const beat = clock.t;
  const f = fake({ clock, leftOpenMs: 3 * MIN, states: { 4242: "runs" } });
  const src = new ClientPresenceSource("/d/heartbeat", () => windowPresence({ focused: false }, clock.t, clock.t), () => undefined, () => clock.t, () => ({ mtimeMs: beat }));
  (f.ct as unknown as { host: { presence: () => unknown } }).host.presence = () => src.presence();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  let released: number | undefined;
  for (let i = 1; i <= 16 && released === undefined; i++) {
    clock.t += REFRESH_MS;
    await f.tick();
    if (f.calls.includes("release s-a")) released = i * REFRESH_MS;
  }
  assert.ok(released !== undefined && released <= 3.5 * MIN, `released after ${released} ms`);
  assert.deepEqual(f.ended, [4242]);
});

test("presence: with a client present the take is refreshed with --ttl 300; with none for 5 min nothing is sent (said once); a client back refreshes again", async () => {
  const clock = { t: 1_000_000 };
  let seen = clock.t;
  const f = fake({ clock, lastPresent: () => seen });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 120", "refresh s-a --as window-a --ttl 300"]);
  clock.t += 4 * MIN;
  await f.tick();
  assert.equal(f.refreshes().length, 3, "a change 4 min ago: present");
  clock.t += 2 * MIN;
  await f.tick();
  await f.tick();
  assert.equal(f.refreshes().length, 3, "no client for 6 min: no refresh sent");
  assert.deepEqual(f.logs.filter((l) => /no window client/.test(l)), ["session s-a: no window client: the take is not refreshed and lapses"], "said once per lapse");
  seen = clock.t;
  await f.tick();
  assert.deepEqual(f.refreshes().slice(3), ["refresh s-a --as window-a --ttl 300"], "a client back: refreshed again");
  assert.ok(f.ct.isRefreshing("s-a"));
  clock.t += 6 * MIN;
  await f.tick();
  assert.equal(f.logs.filter((l) => /no window client/.test(l)).length, 2, "a second lapse is said again");
});

test("presence: the first refresh after a lapse that the module refuses says the view lost the lane, once; refreshing stops (no loop)", async () => {
  const clock = { t: 1_000_000 };
  let seen = clock.t;
  const f = fake({ clock, lastPresent: () => seen, answers: [{ ok: true, value: {} }, { ok: true, value: {} }, { ok: false, refusal: { code: "session.not-held", reason: "no take on s-a" } }] });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  clock.t += 10 * MIN;
  await f.tick();
  seen = clock.t;
  const changes = f.changes();
  await f.tick();
  assert.equal(f.refreshes().length, 3);
  assert.ok(!f.ct.isRefreshing("s-a"));
  assert.equal(f.running().length, 0, "no timer left: never asked again");
  assert.deepEqual(f.warned, ["s-a's conversation view lost the lane while no window client was present: it is back in its terminal. Open it again with a click."]);
  assert.ok(f.changes() > changes, "the rows are drawn again");
  await f.tick();
  await f.tick();
  assert.equal(f.refreshes().length, 3);
  assert.equal(f.warned.length, 1);
});

test("watchdog: with no client for leftOpenMinutes an idle view's process is ended, then the take released, then handed back (a handover under its own take is refused); logged", async () => {
  const clock = { t: 1_000_000 };
  const seen = clock.t;
  const f = fake({ clock, lastPresent: () => seen, leftOpenMs: 10 * MIN, states: { 4242: "runs" } });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.ok(f.timers.some((t) => t.ms === WATCHDOG_MS && !t.stopped), "a watchdog every minute while a view is open");
  clock.t += 9 * MIN;
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [], "9 min: nothing ended");
  clock.t += 2 * MIN;
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [4242]);
  const after = f.calls.slice(f.calls.indexOf("open s-a") + 1).filter((l) => !l.startsWith("refresh"));
  assert.deepEqual(after, ["release s-a", "handover s-a --wait-pid 4242"], "ended, then released, then handed back once");
  assert.ok(f.logs.includes("session s-a: no window client for 11 min: ending the conversation view (process 4242)"));
  // said where a person who comes back looks (kton-review 926 nit)
  assert.ok(f.statuses.includes("s-a: its conversation view was closed after 10 min without a window client; open it again with a click (until in front)"), f.statuses.join(" | "));
  assert.ok(!f.ct.isOpen("s-a"));
  assert.ok(!f.ct.isRefreshing("s-a"));
  assert.equal(f.running().length, 0, "no view left: no watchdog, no refresh");
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [4242], "an ended view stays ended");
});

test("watchdog: a process the end refuses (its command line does not name the conversation) is said not ended, never 'ended'", async () => {
  const clock = { t: 1_000_000 };
  const f = fake({ clock, lastPresent: () => 1_000_000, leftOpenMs: 10 * MIN, states: { 4242: "runs" }, endResult: "other" });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  clock.t += 11 * MIN;
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [4242], "the end was asked");
  const after = f.calls.slice(f.calls.indexOf("open s-a") + 1).filter((l) => !l.startsWith("refresh"));
  assert.deepEqual(after, ["release s-a", "handover s-a"], "no wait for a process that was not ended");
  assert.ok(f.logs.includes("session s-a: did not end process 4242 (its command line does not name the conversation), handed back"), f.logs.filter((l) => l.includes("handed back")).join(" | "));
  assert.ok(!f.logs.some((l) => /ended a conversation/.test(l)));
});

test("watchdog: a busy view is not ended until it is idle", async () => {
  const clock = { t: 1_000_000 };
  let busy = true;
  const f = fake({ clock, lastPresent: () => 1_000_000, leftOpenMs: 10 * MIN, busy: () => busy, states: { 4242: "runs" } });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  clock.t += 20 * MIN;
  await f.ct.presenceLook();
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [], "busy: left for the next tick");
  assert.ok(f.ct.isOpen("s-a"));
  assert.ok(f.logs.some((l) => /^session s-a: waiting: busy \(process 4242; its row says busy\), its conversation view here; looked at again at the next tick$/.test(l)));
  busy = false;
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [4242]);
  assert.ok(!f.ct.isOpen("s-a"));
});

test("watchdog: a client present within the window ends nothing; a regained focus resets the timer", async () => {
  const clock = { t: 1_000_000 };
  let seen = clock.t;
  const f = fake({ clock, lastPresent: () => seen, leftOpenMs: 10 * MIN, states: { 4242: "runs" } });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  clock.t += 8 * MIN;
  await f.ct.presenceLook();
  seen = clock.t;
  clock.t += 8 * MIN;
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [], "16 min open, but a client 8 min ago: nothing ended");
  assert.ok(f.ct.isOpen("s-a"));
  clock.t += 3 * MIN;
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [4242], "11 min after the focus came back and went: ended");
});

test("watchdog: without any view there is no timer and no call; without the host's presence nothing starts", async () => {
  const f = fake({ lastPresent: () => 0, leftOpenMs: MIN });
  await f.ct.presenceLook();
  assert.equal(f.timers.length, 0);
  assert.deepEqual(f.calls, []);
  assert.deepEqual(f.ended, []);
  const g = fake({ states: { 4242: "runs" } });
  await g.ct.openTab("s-a", "lane-a");
  await settle();
  assert.ok(!g.timers.some((t) => t.ms === WATCHDOG_MS), "no presence signal: no watchdog");
  await g.ct.presenceLook();
  assert.deepEqual(g.ended, []);
});

test("kton-review 926: watchdog: a client back during the busy look ends nothing", async () => {
  const clock = { t: 1_000_000 };
  let seen = 1_000_000;
  // the busy look is where the window waits; a client that comes back meanwhile moves the last-seen time to now
  const f = fake({ clock, lastPresent: () => seen, leftOpenMs: 10 * MIN, busy: () => { seen = clock.t; return false; }, states: { 4242: "runs" } });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  clock.t += 20 * MIN;
  await f.ct.presenceLook();
  assert.deepEqual(f.ended, [], "a client came back during the look: nothing ended");
  assert.ok(f.ct.isOpen("s-a"));
});

test("the conversation view's take and its refreshes ask for the conversation mark (kton-cockpit #933): the lane says conversation, not held", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.equal(f.calls[0], "take s-a --as window-a --conversation");
  await f.tick();
  assert.ok(f.refreshConversation.includes("s-a"), "a refresh keeps or sets the mark");
});

test("the feature word session.take-conversation", () => {
  assert.equal(cockpitHasTakeConversation(JSON.stringify({ cockpit: "v0.5.42", features: ["session.take-refresh", "session.take-conversation"] })), true);
  assert.equal(cockpitHasTakeConversation(JSON.stringify({ cockpit: "v0.5.41", features: ["session.take-refresh"] })), false);
  assert.equal(cockpitHasTakeConversation("cockpit v0.5.31"), false);
});

test("the CLI sends --conversation only where the module lists session.take-conversation (an older module refuses the flag)", async () => {
  const { mkdtempSync, writeFileSync, chmodSync, readFileSync, existsSync } = await import("node:fs");
  const { join } = await import("node:path");
  const { tmpdir } = await import("node:os");
  const { CliTransport } = await import("../src/transport/cli.js");
  const run = async (features: string[]) => {
    const dir = mkdtempSync(join(tmpdir(), "takeconv-"));
    writeFileSync(join(dir, "version.json"), JSON.stringify({ cockpit: "v0.6.0", kernels: [], features }));
    const bin = join(dir, "cockpit");
    writeFileSync(bin, [
      "#!/bin/sh",
      'd=$(dirname "$0")',
      'echo "$*" >> "$d/calls.log"',
      'case "$1 $2" in',
      '  "version --json") cat "$d/version.json" ;;',
      '  "session take") echo \'{"take":"t1"}\' ;;',
      '  *) echo "cockpit: unknown $*" >&2; exit 1 ;;',
      "esac",
    ].join("\n") + "\n");
    chmodSync(bin, 0o755);
    const t = new CliTransport({ executable: bin, cwd: dir });
    const calls = () => (existsSync(join(dir, "calls.log")) ? readFileSync(join(dir, "calls.log"), "utf8").split("\n").filter((l) => l.startsWith("session take")) : []);
    return { t, calls };
  };
  const on = await run(["session.open", "session.take-refresh", "session.take-conversation"]);
  assert.equal((await on.t.sessionTake("lane-a", "window-a", true)).ok, true);
  await on.t.sessionTakeRefresh("lane-a", "window-a", TAKE_TTL_S, true);
  await on.t.sessionTake("lane-b", "window-a");
  assert.deepEqual(on.calls(), ["session take lane-a --as window-a --conversation", "session take lane-a --as window-a --refresh --ttl 300 --conversation", "session take lane-b --as window-a"]);
  const off = await run(["session.open", "session.take-refresh"]);
  await off.t.sessionTake("lane-a", "window-a", true);
  await off.t.sessionTakeRefresh("lane-a", "window-a", TAKE_TTL_S, true);
  assert.deepEqual(off.calls(), ["session take lane-a --as window-a", "session take lane-a --as window-a --refresh --ttl 300"], "no flag without the feature");
});

test("kton.sessions.leftOpenMinutes defaults to 3 in package.json: the heartbeat's own threshold, so a closed browser is released when noticed", () => {
  const pkg = JSON.parse(readFileSync(join(process.cwd(), "package.json"), "utf8")) as { contributes: { configuration: { properties: Record<string, { default?: unknown; minimum?: unknown }> } } };
  const setting = pkg.contributes.configuration.properties["kton.sessions.leftOpenMinutes"];
  assert.equal(setting?.default, 3);
  assert.equal(setting?.minimum, 1);
  assert.equal((setting.default as number) * 60_000, HEARTBEAT_MS, "the default is the heartbeat threshold");
});

test("a class transport (methods that read this, as the cockpit CLI's) is refreshed: the call is made on it, never detached", async () => {
  const f = fake({ classCalls: true });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  await f.tick();
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 120", ...Array(2).fill("refresh s-a --as window-a --ttl 300")]);
  assert.ok(!f.logs.some((l) => /take refresh failed/.test(l)), f.logs.filter((l) => /refresh/.test(l)).join(" | "));
});

test("presence from the window's own answers: away since the first question without an answer, counted in questions (a machine that slept is not away), one question at a time, back with the next answer", async () => {
  let t = 1_000_000;
  let says: () => Promise<boolean> = async () => true;
  let asked = 0;
  const timers: Array<{ ms: number; f: () => void }> = [];
  const p = new AnswerPresence(() => (asked++, says()), () => t, (ms, f) => (timers.push({ ms, f }), () => undefined));
  const tick = async (after = ASK_WINDOW_MS) => {
    t += after;
    for (const x of timers) x.f();
    await settle();
  };
  assert.deepEqual(timers.map((x) => x.ms), [30_000]);
  assert.deepEqual(p.presence(), { present: true, since: t }, "there until it does not answer");
  await tick();
  assert.deepEqual(p.presence(), { present: true, since: t });
  says = async () => false;
  await tick();
  await tick();
  assert.deepEqual(p.presence(), { present: false, since: t - 60_000 });
  // eight hours of sleep between two questions: still two and one more
  await tick(8 * 60 * MIN);
  assert.deepEqual(p.presence(), { present: false, since: t - 90_000 });
  says = async () => true;
  await tick();
  assert.deepEqual(p.presence(), { present: true, since: t });
  says = async () => { throw new Error("gone"); };
  await tick();
  assert.equal(p.presence().present, false);
  // a question still without an answer: no second one beside it
  says = () => new Promise(() => undefined);
  await tick();
  const before = asked;
  await tick();
  assert.equal(asked, before);
});

test("keepTakeWhileAway: the take of a busy view is refreshed until its turn ends, also when leftOpenMinutes is longer than the take; then it is ended, released and handed back", async () => {
  const clock = { t: 1_000_000 };
  let busy = true;
  const f = fake({ clock, lastPresent: () => 1_000_000, leftOpenMs: 10 * MIN, busy: () => busy, keepAway: true });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  for (let i = 0; i < 40; i++) {
    clock.t += REFRESH_MS;
    await f.tick();
  }
  assert.equal(f.refreshes().length, 42, "20 minutes away: every refresh was sent");
  assert.deepEqual(f.ended, []);
  assert.ok(!f.logs.some((l) => /lapses/.test(l)));
  busy = false;
  clock.t += REFRESH_MS;
  await f.tick();
  await settle();
  assert.deepEqual(f.ended, [4242]);
  assert.deepEqual(f.calls.slice(-2), ["release s-a", "handover s-a"]);
  const sent = f.refreshes().length;
  await f.tick();
  assert.equal(f.refreshes().length, sent, "no refresh after the end");
  assert.ok(!f.ct.isRefreshing("s-a"));
});

test("keepTakeWhileAway: a view whose process is not known cannot be ended by the watchdog, so its take lapses", async () => {
  const clock = { t: 1_000_000 };
  const f = fake({ clock, lastPresent: () => 1_000_000, leftOpenMs: 10 * MIN, keepAway: true, pid: "unknown" });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  const sent = f.refreshes().length;
  clock.t += 20 * MIN;
  await f.tick();
  assert.equal(f.refreshes().length, sent);
  assert.ok(f.logs.includes("session s-a: no window client: the take is not refreshed and lapses"));
});

test("the first refresh goes out also when no client was seen for long: the click is one, and the open must never go under a take that cannot lapse", async () => {
  const clock = { t: 100 * PRESENCE_MS };
  const f = fake({ clock, lastPresent: () => 0, leftOpenMs: 1 });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.deepEqual(f.calls.slice(0, 4), ["take s-a --as window-a --conversation", "feature?", "refresh s-a --as window-a --ttl 120", "open s-a"]);
});

test("as soon as the conversation runs its take gets the long ttl, beside a refresh that hangs and with no client seen: else the sweep would end a running conversation", async () => {
  const clock = { t: 100 * PRESENCE_MS };
  let runs: (pid: number) => void = () => undefined;
  const f = fake({ clock, lastPresent: () => 0, pid: new Promise((r) => (runs = r)) });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.deepEqual(f.refreshes(), ["refresh s-a --as window-a --ttl 120"]);
  // the next one hangs
  const c = (f.ct as unknown as { calls: () => SessionTabCalls }).calls();
  const orig = c.sessionTakeRefresh as NonNullable<SessionTabCalls["sessionTakeRefresh"]>;
  c.sessionTakeRefresh = () => new Promise(() => undefined);
  await f.tick();
  c.sessionTakeRefresh = orig;
  await f.tick();
  assert.equal(f.refreshes().length, 1, "a tick sends none beside it");
  runs(4242);
  await settle();
  assert.deepEqual(f.refreshes().slice(1), ["refresh s-a --as window-a --ttl 300"]);
});

test("a cockpit that could not say its features is not one without take-refresh: the refresh asks again, and when it fails too nothing is opened", async () => {
  for (const ok of [true, false]) {
    const f = fake(ok ? {} : { answers: ["throws", "throws"] });
    const c = (f.ct as unknown as { calls: () => SessionTabCalls }).calls();
    c.sessionTakeRefreshAvailable = () => Promise.reject(new Error("version failed"));
    await f.ct.openTab("s-a", "lane-a");
    await settle();
    assert.equal(f.calls.includes("open s-a"), ok);
    assert.equal(f.ct.isRefreshing("s-a"), ok);
    assert.equal(f.calls.includes("release s-a"), !ok);
  }
});

test("the CLI asks for the feature again after a version that could not be read; an answer is kept", async () => {
  const { CliTransport } = await import("../src/transport/cli.js");
  let asked = 0;
  class T extends CliTransport {
    protected override async readVersion() {
      if (++asked === 1) throw new Error("version failed");
      return { text: "cockpit", facts: JSON.stringify({ cockpit: "v0.6.0", features: ["session.take-refresh"] }) };
    }
  }
  const t = new T({ executable: "cockpit", cwd: "/" });
  await assert.rejects(t.sessionTakeRefreshAvailable(), /version failed/);
  assert.equal(await t.sessionTakeRefreshAvailable(), true);
  assert.equal(await t.sessionTakeRefreshAvailable(), true);
  assert.equal(asked, 2);
});

test("a window that does not answer is away whatever its last state says, since the earlier of the two; one that answers, or is not asked, is as its state says", () => {
  const here = { present: true, since: 1000 };
  const gone = { present: false, since: 400 };
  assert.deepEqual(answeringPresence(here, undefined), here);
  assert.deepEqual(answeringPresence(gone, undefined), gone);
  assert.deepEqual(answeringPresence(here, { present: true, since: 1000 }), here);
  assert.deepEqual(answeringPresence(gone, { present: true, since: 1000 }), gone, "it answers, but nobody used it");
  assert.deepEqual(answeringPresence(here, { present: false, since: 700 }), { present: false, since: 700 }, "focused when it was cut off");
  assert.deepEqual(answeringPresence(gone, { present: false, since: 700 }), gone);
  assert.deepEqual(answeringPresence({ present: false, since: 900 }, { present: false, since: 700 }), { present: false, since: 700 });
});
