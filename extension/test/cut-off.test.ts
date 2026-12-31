// A conversation whose window lost its connection, seen from a window opened anew on the same folder: both windows' processes run, both
// watch the conversation, and both act as the same person.
import { test } from "node:test";
import assert from "node:assert/strict";
import { ASK_WINDOW_MS, AnswerPresence, manyStopped, OpenTabs, type OpenedTab, type TabExit, type TabHost, type TabRecords } from "../src/sessions/open-tabs.js";

const settle = async (): Promise<void> => {
  for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r));
};

/** One machine: the conversation's process 700, its window's connection, one session, and the calls each window makes. */
function world(o: { busy?: () => boolean; onSample?: () => void } = {}) {
  const w = { away: true, chat: "runs" as "runs" | "gone", claimed: new Set<string>(), said: [] as unknown[], handed: [] as unknown[], calls: [] as string[], next: 800 };
  const watchers: Array<{ pid: number; f: (e: TabExit) => void }> = [];
  const ends = (pid: number): void => {
    for (const x of watchers.filter((x) => x.pid === pid)) x.f({ by: "process" });
  };
  const files: Record<string, TabRecords> = {};
  /** the windows that are gone (their heartbeat is old) */
  const gone = new Set<string>();
  const win = (name: string, more: Partial<TabHost> = {}) => {
    const warned: string[] = [];
    const status: string[] = [];
    /** the ones that stay until the window is in front */
    const kept: string[] = [];
    const noticed: string[] = [];
    const logs: string[] = [];
    const timers: Array<() => void> = [];
    let changes = 0;
    const call = (x: string) => void w.calls.push(`${name}: ${x}`);
    const watched = (pid: number): OpenedTab => ({ pid: Promise.resolve(pid), close: () => call(`close ${pid}`), onClosed: (f) => void watchers.push({ pid, f }) });
    const host: TabHost = {
      openTab: () => assert.fail("no terminal tab"),
      warn: (x) => void warned.push(x),
      status: (x, o) => void (status.push(x), o?.untilFront && kept.push(x), x.endsWith("stopped answering") && assert.equal(o?.many, manyStopped)),
      endedTo: (pid, start) => (pid === 700 && start === "5" ? (w.said.at(-1) as { to?: "window" | "terminal" } | undefined)?.to : undefined),
      notice: (x) => void (noticed.push(x), call("notice")),
      log: (x) => void logs.push(x),
      window: name,
      startOf: () => "5",
      records: { get: () => files[name] ?? {}, set: (v) => void (files[name] = v), earlier: () => Object.entries(files).filter(([k]) => k !== name).flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: gone.has(from) ? new Date(0).toISOString() : new Date().toISOString() }))), dropEarlier: (from, key) => void delete files[from]?.[key] },
      processState: (pid) => (pid === 700 ? w.chat : "runs"),
      endProcess: (pid) => (call(`end ${pid}`), (w.chat = "gone"), "ended"),
      adoptChat: (_id, pid) => watched(pid),
      busy: () => (o.onSample?.(), o.busy?.() ?? false),
      wait: async () => undefined,
      every: (_ms, f) => (timers.push(f), () => undefined),
      dirs: { get: () => "/work/lane-a", set: () => undefined },
      viewAway: (pid) => pid === 700 && w.away,
      claimEnd: (pid, start, ended) => {
        const k = `${pid} ${start}`;
        if (w.claimed.has(k)) return false;
        w.claimed.add(k);
        w.said.push(ended);
        return true;
      },
      chat: () => ({ openWindow: async (dir) => call(`window ${dir}`), watch: () => watched(w.next++), handOff: (h) => void w.handed.push(h), released: () => undefined }),
      ...more,
    };
    const ct = new OpenTabs(() => ({
      sessionTake: async (n, as) => (call("take"), { ok: true, value: { node: n, by: as } }),
      sessionOpen: async () => (call("open"), { ok: true, value: { id: "c0ffee", dir: "/work/lane-a", program: "agent", args: [] } }),
      sessionHandover: async () => (call("handover"), { ok: true, value: {} }),
      sessionRelease: async () => (call("release"), { ok: true, value: [] }),
      sessionTakeRefreshAvailable: async () => true,
      sessionTakeRefresh: async () => ({ ok: true, value: {} }),
    }), host, () => "me", () => void changes++);
    return { ct, warned, noticed, status, kept, logs, tick: () => timers.forEach((f) => f()), changes: () => changes };
  };
  return { w, win, ends, files, gone };
}
const HELD = new Map([["s-a", { by: "me", state: "held" }]]);
const record = (): TabRecords => ({ "s-a": { pid: 700, mark: "c0ffee", start: "5", chat: true, window: "old" } });

/** Both windows watch the conversation: the old one whose connection is lost, and the new one that adopted it. */
async function both(o: Parameters<typeof world>[0] = {}, more: Partial<TabHost> = {}, oldMore: Partial<TabHost> = {}) {
  const x = world(o);
  x.files["before"] = record();
  const old = x.win("old", oldMore);
  await old.ct.releaseStale(HELD);
  delete x.files["before"];
  const now = x.win("new", more);
  await now.ct.releaseStale(HELD);
  await settle();
  x.w.calls.length = 0;
  return { ...x, old, now };
}

test("Open conversation on a session whose window lost its connection: ended when idle, handed back, opened anew; the old window, which sees the end too, hands nothing back and releases nothing", async () => {
  const x = await both();
  assert.equal(x.now.ct.openAt("s-a"), "cut-off");
  await x.now.ct.openTab("s-a", "lane-a", undefined, undefined, "taken by you");
  await settle();
  const opened = ["new: end 700", "new: release", "new: handover", "new: close 700", "new: take", "new: open", "new: window /work/lane-a"];
  assert.deepEqual(x.w.calls, opened);
  assert.deepEqual(x.now.warned, []);
  assert.deepEqual(x.now.noticed, [], "the conversation's new window says it: it is in front then");
  assert.deepEqual(x.w.handed, [{ session: "s-a", id: "c0ffee", dir: "/work/lane-a", old: true }]);
  assert.equal(x.now.ct.openAt("s-a"), "elsewhere", "its new window answers");
  assert.deepEqual(x.w.said, [{ session: "s-a", to: "window" }], "the old window can tell its person");
  x.ends(700);
  await settle();
  assert.deepEqual(x.w.calls, opened, "a release now would end the new conversation's take");
  assert.equal(x.old.ct.isOpen("s-a"), false);
  assert.equal(x.old.ct.isRefreshing("s-a"), false);
  assert.deepEqual(x.files["old"], {});
  assert.ok(x.old.logs.includes("session s-a: another window ends its conversation and hands it back: nothing is handed back or released here"));
  assert.ok(x.now.ct.isRefreshing("s-a"));
});

test("a conversation in a window that lost its connection works on: nothing is ended or opened, and the person is told to come back when the turn ends", async () => {
  const x = await both({ busy: () => true });
  await x.now.ct.openTab("s-a", "lane-a");
  assert.equal(await x.now.ct.freeCutOff("s-a", "lane-a"), false);
  assert.deepEqual(x.w.calls, []);
  assert.deepEqual(x.now.warned, Array(2).fill("lane-a is finishing a turn. Open it again when it ends."));
  assert.deepEqual(x.now.noticed, [], "nothing was ended");
  assert.ok(x.now.ct.isOpen("s-a"));
});

test("a conversation is ended only while its window is known to be cut off: not when the window is back during the look, never in the usual case", async () => {
  let back = (): void => undefined;
  const x = await both({ onSample: () => back() });
  back = () => void (x.w.away = false);
  await x.now.ct.openTab("s-a", "lane-a");
  assert.deepEqual(x.now.warned, ["lane-a is open in another window."]);
  assert.deepEqual(x.w.calls, []);
  assert.equal(await x.now.ct.freeCutOff("s-a", "lane-a"), true, "nothing to free");
  // the usual case: no window is asked for by its folder
  await x.now.ct.openTab("s-a", "lane-a");
  assert.deepEqual(x.w.calls, []);
  assert.equal(x.now.ct.focus("s-a"), false, "the click says where it is");
});

test("an old window that may still be open is said where the person looks next: here for its terminal, and when no new window opens; never of a usual open", async () => {
  const text = "An old window of lane-a may still be open. What you type there does not arrive. Copy any text you still need, then close it.";
  const x = await both();
  assert.equal(await x.now.ct.freeCutOff("s-a", "lane-a"), true);
  assert.deepEqual(x.now.noticed, [text]);
  await x.now.ct.openTab("s-a", "lane-a");
  assert.deepEqual(x.w.handed, [{ session: "s-a", id: "c0ffee", dir: "/work/lane-a" }], "said already");
  assert.deepEqual(x.now.noticed, [text]);
  // the new window's chat does not start: it could not say it
  let end: (e: TabExit) => void = () => undefined;
  const never: OpenedTab = { pid: new Promise((r) => setImmediate(() => r(undefined))), close: () => undefined, onClosed: (f) => void (end = f) };
  for (const [cut, waited] of [[true, false], [false, false], [true, true]] as const) {
    const z = await both({}, { chat: () => ({ openWindow: async () => undefined, watch: () => never, handOff: () => undefined, released: () => undefined }) });
    if (!cut) await z.now.ct.freeCutOff("s-a", "lane-a");
    z.now.noticed.length = 0;
    await z.now.ct.openTab("s-a", "lane-a");
    assert.deepEqual(z.now.noticed, []);
    end({ by: "unstarted", ...(waited ? { waited: true as const } : {}) });
    await settle();
    assert.deepEqual(z.now.noticed, cut && !waited ? [text] : []);
  }
  const tab: OpenedTab = { pid: Promise.resolve(900), close: () => undefined, onClosed: () => undefined };
  const y = await both({}, { openTab: () => tab, chat: () => ({ openWindow: async () => { throw new Error("no window"); }, watch: () => tab, handOff: () => assert.fail(), released: () => undefined }) });
  await y.now.ct.openTab("s-a", "lane-a");
  assert.ok(y.now.ct.isOpen("s-a"));
  assert.deepEqual(y.now.noticed, [text]);
});

test("the old window ends and hands back its conversation in the same moment: this click opens nothing under it", async () => {
  const x = await both();
  x.w.claimed.add("700 5");
  await x.now.ct.openTab("s-a", "lane-a");
  assert.deepEqual(x.w.calls, []);
  assert.deepEqual(x.now.warned, ["lane-a is being handed back; open it again in a moment"]);
  assert.deepEqual(x.now.noticed, []);
  assert.equal(x.now.ct.isOpen("s-a"), false);
  assert.equal(x.now.ct.isRefreshing("s-a"), false);
});

test("a second click during the look opens nothing twice", async () => {
  const x = await both();
  await Promise.all([x.now.ct.openTab("s-a", "lane-a"), x.now.ct.openTab("s-a", "lane-a")]);
  assert.equal(x.w.calls.filter((c) => c === "new: end 700").length, 1);
  assert.equal(x.w.calls.filter((c) => c === "new: open").length, 1);
  assert.deepEqual(x.now.warned, [], "and says nothing: the first one opens it");
});

test("the old window's watchdog after minutes without its person: it ends the conversation only when no other window does", async () => {
  let there = true;
  const gone = { presence: () => ({ present: there, since: there ? Date.now() : 0 }), leftOpenMs: () => 1000 };
  const x = await both({}, {}, gone);
  there = false;
  x.w.claimed.add("700 5");
  await x.old.ct.presenceLook();
  assert.deepEqual(x.w.calls, []);
  assert.equal(x.old.ct.isOpen("s-a"), false);
  there = true;
  const y = await both({}, {}, gone);
  there = false;
  await y.old.ct.presenceLook();
  assert.deepEqual(y.w.calls, ["old: end 700", "old: release", "old: handover", "old: close 700"]);
  y.ends(700);
  await settle();
  assert.equal(y.w.calls.length, 4, "the new window, which saw it end, hands nothing back again");
  assert.equal(y.now.ct.isOpen("s-a"), false);
  assert.deepEqual(y.w.said, [{ session: "s-a", to: "terminal" }]);
  // for its terminal, and a conversation that ended by itself: nothing is told of that one
  const z = await both();
  assert.equal(await z.now.ct.freeCutOff("s-a", "lane-a"), true);
  assert.deepEqual(z.w.said, [{ session: "s-a", to: "terminal" }]);
  const own = await both();
  own.ends(700);
  await settle();
  assert.deepEqual(own.w.said, [undefined]);
  assert.equal(own.w.calls.filter((c) => c.endsWith("handover")).length, 1, "handed back once, by the window that saw it first");
});

test("over SSH a window without its person leaves a conversation alone that is open in another window which answers; one whose window does not answer is ended", async () => {
  let there = true;
  const gone = { presence: () => ({ present: there, since: there ? Date.now() : 0 }), leftOpenMs: () => 1000, keepTakeWhileAway: true };
  let looks = 0;
  const x = await both({ onSample: () => void looks++ }, {}, gone);
  x.w.away = false;
  there = false;
  await x.old.ct.presenceLook();
  assert.deepEqual(x.w.calls, []);
  assert.equal(looks, 0, "nor is it looked at whether it is idle, every minute");
  assert.ok(x.old.ct.isOpen("s-a"));
  x.w.away = true;
  await x.old.ct.presenceLook();
  assert.equal(x.w.calls[0], "old: end 700");
  // back during the look
  let back = (): void => undefined;
  there = true;
  const y = await both({ onSample: () => back() }, {}, gone);
  there = false;
  back = () => void (y.w.away = false);
  await y.old.ct.presenceLook();
  assert.deepEqual(y.w.calls, []);
  // not over SSH: a window there says nothing of itself, so its conversation is ended as before
  there = true;
  const z = await both({}, {}, { ...gone, keepTakeWhileAway: false });
  z.w.away = false;
  there = false;
  await z.old.ct.presenceLook();
  assert.equal(z.w.calls[0], "old: end 700");
});

test("the rows are drawn again when the conversation's window loses its connection or has it back, not at every look", async () => {
  const x = await both();
  x.w.away = false;
  const at = x.now.changes();
  x.now.tick();
  assert.equal(x.now.changes(), at);
  x.w.away = true;
  x.now.tick();
  x.now.tick();
  assert.equal(x.now.changes(), at + 1);
  x.w.away = false;
  x.now.tick();
  assert.equal(x.now.changes(), at + 2);
});

test("a window that is asked whether it answers tells each result", async () => {
  let says = true;
  const told: boolean[] = [];
  const p = new AnswerPresence(async () => says, () => 0, (ms) => (assert.equal(ms, ASK_WINDOW_MS), () => undefined), (x) => void told.push(x));
  await p.look();
  says = false;
  await p.look();
  await p.look();
  says = true;
  await p.look();
  assert.deepEqual(told, [true, false, false, true]);
});

test("a window that was open before the conversation: once that one's window loses its connection the row here offers the way back in", async () => {
  const x = world();
  x.w.away = false;
  let present = true;
  const here = x.win("lanes", { presence: () => ({ present, since: Date.now() }) });
  await here.ct.releaseStale(HELD);
  x.files["other"] = record();
  await here.ct.sweepClosed(HELD);
  assert.equal(here.ct.isOpen("s-a"), false, "its window answers");
  x.w.away = true;
  present = false;
  await here.ct.sweepClosed(HELD);
  assert.equal(here.ct.isOpen("s-a"), false, "this window does not answer itself");
  present = true;
  for (const held of [new Map(), new Map([["s-a", { by: "someone", state: "held" }]]), new Map([["s-a", { by: "me", state: "free" }]])]) await here.ct.sweepClosed(held);
  assert.equal(here.ct.isOpen("s-a"), false, "not this person's take");
  x.files["other"] = { "s-a": { pid: 700, mark: "c0ffee", start: "5" } };
  await here.ct.sweepClosed(HELD);
  assert.equal(here.ct.isOpen("s-a"), false, "a terminal is no chat");
  x.files["other"] = record();
  await here.ct.sweepClosed(HELD);
  await settle();
  assert.equal(here.ct.openAt("s-a"), "cut-off", "at the next read, not a minute later");
  await here.ct.sweepClosed(HELD);
  assert.equal(here.logs.filter((l) => l.includes("watched here too")).length, 1);
  await here.ct.openTab("s-a", "lane-a", "/work/lane-a");
  await settle();
  assert.deepEqual([x.w.calls.includes("lanes: end 700"), x.w.handed.length, here.warned], [true, 1, []]);
});

test("a conversation opened again in its old window waits for the first message there: the row is drawn again when that begins, and it is over once the program runs", async () => {
  const x = world();
  let waits = false;
  const asked: string[] = [];
  let runs: (pid: number) => void = () => undefined;
  const pid = new Promise<number>((r) => (runs = r));
  const here = x.win("lanes", { chat: () => ({ openWindow: async () => undefined, watch: () => ({ pid, close: () => undefined, onClosed: () => undefined }), waits: (id) => (asked.push(id), waits), handOff: () => undefined, released: () => undefined }) });
  await here.ct.openTab("s-a", "lane-a", "/work/lane-a");
  await settle();
  assert.deepEqual([here.ct.waits("s-a"), here.ct.waits("s-b")], [false, false]);
  assert.ok(asked.every((id) => id === "c0ffee"));
  const before = here.changes();
  waits = true;
  here.tick();
  assert.deepEqual([here.ct.waits("s-a"), here.changes()], [true, before + 1]);
  here.tick();
  assert.equal(here.changes(), before + 1, "drawn once");
  runs(900);
  await settle();
  assert.equal(here.ct.waits("s-a"), false, "a mark that is still there says nothing any more");
  const ran = here.changes();
  here.tick();
  assert.equal(here.changes(), ran + 1);
});

test("over SSH, its first window is gone: a conversation whose own window answers is watched here, not ended, and its take refreshed; also after a window that adopted it was closed", async () => {
  const x = world();
  x.w.away = false;
  const ssh = { keepTakeWhileAway: true, presence: () => ({ present: true, since: Date.now() }), leftOpenMs: () => 180_000 };
  const third = x.win("third", ssh);
  await third.ct.releaseStale(HELD);
  x.files["first"] = record();
  for (let n = 0; n < 3; n++) await third.ct.sweepClosed(HELD, true);
  assert.deepEqual([third.ct.isOpen("s-a"), x.w.calls], [false, []], "its first window lives");
  x.gone.add("first");
  for (let n = 0; n < 4; n++) await third.ct.sweepClosed(HELD, true);
  await settle();
  assert.deepEqual([third.ct.openAt("s-a"), x.w.calls], ["elsewhere", []]);
  assert.ok(third.logs.some((l) => l.includes("refreshing its take")));
  assert.equal(x.files["first"]?.["s-a"], undefined);
  x.gone.add("third");
  const fourth = x.win("fourth", ssh);
  await fourth.ct.releaseStale(new Map());
  for (let n = 0; n < 4; n++) await fourth.ct.sweepClosed(HELD, true);
  assert.deepEqual([fourth.ct.openAt("s-a"), x.w.calls], ["elsewhere", []]);
  // ended after the idle looks, as before: not over SSH (such a window says nothing of itself), a terminal, another one's take
  for (const [more, chat, held] of [[{ ...ssh, keepTakeWhileAway: false }, true, HELD], [ssh, false, HELD], [ssh, true, new Map([["s-a", { by: "someone", state: "held" }]])]] as const) {
    const y = world();
    y.w.away = false;
    const t = y.win("third", more);
    await t.ct.releaseStale(HELD);
    const r = record()["s-a"] as TabRecords[string];
    y.files["first"] = { "s-a": chat ? r : { pid: r.pid, mark: r.mark, start: "5" } };
    y.gone.add("first");
    for (let n = 0; n < 4; n++) await t.ct.sweepClosed(held, true);
    assert.ok(y.w.calls.includes("third: end 700"));
  }
  // its own window does not answer either, and nobody is here
  const z = world();
  const t = z.win("third", { ...ssh, presence: () => ({ present: false, since: Date.now() }) });
  await t.ct.releaseStale(HELD);
  z.files["first"] = record();
  z.gone.add("first");
  for (let n = 0; n < 4; n++) await t.ct.sweepClosed(HELD, true);
  assert.ok(z.w.calls.includes("third: end 700"));
});

test("a conversation whose window is gone for good goes back to its terminal after the usual minutes, also while somebody is in the window that watches it", async (t) => {
  let clock = 1_000_000_000;
  t.mock.method(Date, "now", () => clock);
  const here = { keepTakeWhileAway: true, presence: () => ({ present: true, since: clock }), leftOpenMs: () => 180_000 };
  let onSample = (): void => undefined;
  let samples = 0;
  const x = await both({ onSample: () => (samples++, onSample()) }, here);
  const look = async (ms: number): Promise<void> => {
    clock += ms;
    await x.now.ct.presenceLook();
  };
  await look(0);
  await look(179_000);
  x.w.away = false;
  await look(500);
  x.w.away = true;
  await look(1000);
  await look(179_999);
  assert.deepEqual([x.w.calls, samples], [[], 0], "counted from the last time it answered; not looked at before");
  onSample = () => void (x.w.away = false);
  await look(1);
  assert.deepEqual(x.w.calls, [], "it answers during the look");
  onSample = () => undefined;
  x.w.away = true;
  await look(1000);
  await look(180_000);
  assert.deepEqual(x.w.calls, ["new: end 700", "new: release", "new: handover", "new: close 700"]);
  assert.deepEqual(x.now.status, ["s-a is back in its terminal: its conversation window stopped answering"]);
  assert.ok(x.now.logs.includes("session s-a: the window of its conversation does not answer for 3 min: ending the conversation (process 700)"));
  assert.deepEqual(x.now.kept, x.now.status, "for a person who comes back");
  assert.deepEqual(x.w.said, [{ session: "s-a", to: "terminal" }]);
  // this window lay in the background meanwhile: the same words
  const z = await both({}, { ...here, presence: () => ({ present: false, since: clock - 300_000 }) });
  await z.now.ct.presenceLook();
  assert.deepEqual([z.w.calls[0], z.now.status], ["new: end 700", ["s-a is back in its terminal: its conversation window stopped answering"]]);
  assert.ok(z.now.logs.includes("session s-a: the window of its conversation does not answer, and no client here for 5 min: ending the conversation (process 700)"));
  // nobody was here, and the person comes back during the look
  let present = false;
  const y = await both({ onSample: () => void (present = true) }, { ...here, presence: () => ({ present, since: present ? clock : 0 }) });
  await y.now.ct.presenceLook();
  assert.deepEqual([present, y.w.calls], [true, []]);
});

test("another window ended a conversation whose window stopped answering: a window whose row said so tells why it does not any more", async () => {
  const gone = { presence: () => ({ present: false, since: 0 }), leftOpenMs: () => 1000, keepTakeWhileAway: true };
  const says = "s-a is back in its terminal: its conversation window stopped answering";
  const x = await both({}, {}, gone);
  x.now.tick();
  await x.old.ct.presenceLook();
  x.ends(700);
  await settle();
  assert.deepEqual([x.now.status, x.now.kept], [[says], [says]]);
  assert.ok(!x.now.ct.isOpen("s-a"));
  // its row did not say so
  const y = await both({}, {}, gone);
  y.w.away = false;
  y.now.tick();
  y.w.away = true;
  await y.old.ct.presenceLook();
  y.ends(700);
  await settle();
  assert.deepEqual(y.now.status, []);
  // opened anew in another window, and one that ended by itself
  const z = await both();
  z.now.tick();
  z.old.tick();
  await z.now.ct.openTab("s-a", "lane-a", "/work/lane-a");
  z.ends(700);
  await settle();
  assert.ok(!z.old.status.includes(says));
  const own = await both();
  own.now.tick();
  own.ends(700);
  await settle();
  assert.ok(!own.now.status.includes(says));
});
