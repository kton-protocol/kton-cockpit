import { test } from "node:test";
import assert from "node:assert/strict";
import { CHAT_POLL_MS, CHAT_START_MS, LATE_CHAT_MS, LATE_MORE_MS, endLateChat, ownChats, resumedId, runsElsewhere, processOf, resumes, watchChat, type ProcList, type Ticks } from "../src/sessions/chat-tab.js";
import type { TabExit } from "../src/sessions/open-tabs.js";

const ID = "0b5e1d2c-0000-4000-8000-00000000c0de";

function procs(init: Record<number, string[]> = {}) {
  const table = new Map<number, string[]>(Object.entries(init).map(([k, v]) => [Number(k), v]));
  const p: ProcList = { pids: () => [...table.keys()], argv: (pid) => table.get(pid) };
  return { p, set: (pid: number, argv: string[]) => void table.set(pid, argv), drop: (pid: number) => void table.delete(pid) };
}
function ticks() {
  let now = 0;
  let f: (() => void) | undefined;
  const t: Ticks = { every: (_ms, g) => ((f = g), { stop: () => void (f = undefined) }), now: () => now };
  return { t, step: (n = 1) => { for (let i = 0; i < n; i++) { now += CHAT_POLL_MS; f?.(); } }, stopped: () => f === undefined };
}

test("a command line resumes a conversation as --resume <id> or --resume=<id>, never by a word that contains it", () => {
  assert.ok(resumes(["agent", "--output-format", "stream-json", "--resume", ID], ID));
  assert.ok(resumes(["agent", `--resume=${ID}`], ID));
  assert.ok(!resumes(["agent", "--resume", `${ID}x`], ID));
  assert.ok(!resumes(["agent", ID], ID));
  assert.ok(!resumes(["agent", "--resume"], ID));
});

test("the process of a conversation: the lowest pid resuming it, leaving out the ones named; none when none runs", () => {
  const { p } = procs({ 30: ["agent", "--resume", ID], 20: ["agent", "--resume", ID], 10: ["vim", ID] });
  assert.equal(processOf(ID, p), 20);
  assert.equal(processOf(ID, p, new Set([20])), 30);
  assert.equal(processOf("other", p), undefined);
});

test("tmux is never the chat: its server keeps the command line of the first session started in it", () => {
  const server = ["-L", "kton-session", "new-session", "-d", "-s", "lane-b", "claude", "--resume", ID];
  for (const tmux of ["tmux", "/usr/bin/tmux"]) {
    const only: ProcList = { pids: () => [10], argv: () => [tmux, ...server] };
    assert.equal(processOf(ID, only), undefined, `${tmux}: no chat is open`);
    const both: ProcList = { pids: () => [10, 20], argv: (pid) => (pid === 10 ? [tmux, ...server] : ["claude", "--resume", ID]) };
    assert.equal(processOf(ID, both), 20, `${tmux}: the chat's own process, not the lower pid`);
  }
});

test("a chat: its process is found once it starts; it is open while that process runs, and closed by the process when it ends", async () => {
  const ps = procs();
  const tk = ticks();
  const exits: TabExit[] = [];
  const tab = watchChat({ id: ID, tabGone: () => false, closeTab: () => false, kill: () => undefined, procs: ps.p, ticks: tk.t });
  tab.onClosed((e) => void exits.push(e));
  tk.step(3);
  ps.set(77, ["agent", "--resume", ID]);
  tk.step();
  assert.equal(await tab.pid, 77);
  tk.step(5);
  assert.deepEqual(exits, []);
  ps.drop(77);
  tk.step();
  assert.deepEqual(exits, [{ by: "process" }]);
  assert.ok(tk.stopped());
});

test("a chat whose tab the person closes is closed by the person, even while its process is still ending", () => {
  const ps = procs({ 77: ["agent", "--resume", ID] });
  const tk = ticks();
  let gone = false;
  const exits: TabExit[] = [];
  const tab = watchChat({ id: ID, tabGone: () => gone, closeTab: () => false, kill: () => undefined, procs: ps.p, ticks: tk.t });
  tab.onClosed((e) => void exits.push(e));
  tk.step();
  gone = true;
  tk.step();
  assert.deepEqual(exits, [{ by: "closed" }]);
});

test("a chat whose process never starts ends as unstarted after the start time (120 s); the pid stays unknown", async () => {
  const tk = ticks();
  const exits: TabExit[] = [];
  const tab = watchChat({ id: ID, tabGone: () => false, closeTab: () => false, kill: () => undefined, procs: procs().p, ticks: tk.t });
  tab.onClosed((e) => void exits.push(e));
  tk.step(CHAT_START_MS / CHAT_POLL_MS);
  assert.deepEqual(exits, []);
  tk.step(2);
  assert.deepEqual(exits, [{ by: "unstarted" }]);
  assert.equal(await tab.pid, undefined);
});

test("a process that resumed the conversation before the chat opened is never taken for the chat's own", async () => {
  const ps = procs({ 5: ["agent", "--resume", ID] });
  const tk = ticks();
  const tab = watchChat({ id: ID, before: new Set([5]), tabGone: () => false, closeTab: () => false, kill: () => undefined, procs: ps.p, ticks: tk.t });
  tk.step();
  ps.set(9, ["agent", "--resume", ID]);
  tk.step();
  assert.equal(await tab.pid, 9);
});

test("Send back closes the chat's tab; with no tab (a chat a reload kept) it ends the process", () => {
  const killed: number[] = [];
  let closed = 0;
  const a = watchChat({ id: ID, adopt: 41, tabGone: () => false, closeTab: () => (closed++, true), kill: (p) => void killed.push(p), procs: procs({ 41: ["agent", "--resume", ID] }).p, ticks: ticks().t });
  a.close();
  assert.equal(closed, 1);
  assert.equal(killed.length, 0);
  const b = watchChat({ id: ID, adopt: 42, tabGone: () => false, closeTab: () => false, kill: (p) => void killed.push(p), procs: procs({ 42: ["agent", "--resume", ID] }).p, ticks: ticks().t });
  b.close();
  assert.deepEqual(killed, [42]);
});

test("an adopted chat: its pid is known at once, and a pid that now runs something else counts as its end", async () => {
  const ps = procs({ 43: ["agent", "--resume", ID] });
  const tk = ticks();
  const exits: TabExit[] = [];
  const tab = watchChat({ id: ID, adopt: 43, tabGone: () => false, closeTab: () => false, kill: () => undefined, procs: ps.p, ticks: tk.t });
  tab.onClosed((e) => void exits.push(e));
  assert.equal(await tab.pid, 43);
  ps.set(43, ["vim"]);
  tk.step();
  assert.deepEqual(exits, [{ by: "process" }]);
});

test("a chat that starts late in a window that was cut off is ended once: only this window's, only after the window answers again, never one opened here again by a click", async () => {
  const run = async (o: { pid?: number; parent?: number; at?: number; again?: number; tmux?: boolean } = {}) => {
    let now = 0;
    let answered = false;
    const killed: number[] = [];
    const looked: boolean[] = [];
    const up = () => now >= (o.at ?? 5000);
    // 100: this window's process, 200: another window's, 300: tmux started below this window
    const parents: Record<number, number> = { 100: 1, 200: 1, 300: 100, 4242: o.parent ?? 100 };
    const procs: ProcList = {
      self: 100,
      pids: () => (looked.push(answered), up() ? [100, 200, 300, 4242] : [100, 200, 300]),
      argv: (p) => (p === 4242 ? (up() ? ["agent", "--resume", "c0ffee"] : undefined) : p === 300 ? ["tmux"] : ["node"]),
      parent: (p) => parents[p],
    };
    const r = await endLateChat({ id: "c0ffee", session: "s-a", back: async () => void (answered = true), stop: () => now >= (o.again ?? Infinity), kill: (p) => killed.push(p), log: () => undefined, procs, sleep: async (ms) => void (now += ms), now: () => now });
    assert.ok(looked.every((x) => x), "nothing is looked for before the window answers");
    return [r, killed, now];
  };
  assert.deepEqual(await run(), ["ended", [4242], 5000 + LATE_MORE_MS], "one signal, also when it takes a while to end");
  assert.deepEqual(await run({ parent: 200 }), ["none", [], LATE_CHAT_MS], "another window's chat");
  assert.deepEqual(await run({ parent: 300 }), ["none", [], LATE_CHAT_MS], "the session's own process in tmux");
  assert.deepEqual(await run({ again: 4000 }), ["opened again", [], 4000], "opened here again: that chat is wanted");
  assert.deepEqual(await run({ at: LATE_CHAT_MS + 5000 }), ["none", [], LATE_CHAT_MS]);
});

test("two chats that start late are both ended, the second one a few seconds after the first", async () => {
  let now = 0;
  const killed: string[] = [];
  const up: Record<number, number> = { 11: 3000, 12: 3000, 13: 9000 };
  const procs: ProcList = { self: 100, pids: () => Object.keys(up).map(Number).filter((p) => now >= (up[p] ?? 0)), argv: () => ["agent", "--resume", "c0ffee"], parent: (p) => (p === 100 ? 1 : 100) };
  assert.equal(await endLateChat({ id: "c0ffee", session: "s-a", back: async () => undefined, stop: () => false, kill: (p) => killed.push(`${p}@${now}`), log: () => undefined, procs, sleep: async (ms) => void (now += ms), now: () => now }), "ended");
  assert.deepEqual(killed, ["11@3000", "12@3000", "13@9000"]);
});

test("this window's own chats on a conversation: below its process, not another window's, another conversation's or the session's own in tmux", () => {
  const argv: Record<number, string[]> = { 100: ["node"], 200: ["node"], 300: ["tmux"], 1: ["agent", "--resume", "c0ffee"], 2: ["agent", "--resume=c0ffee"], 3: ["agent", "--resume", "c0ffee"], 4: ["agent", "--resume", "beef"], 5: ["agent", "--resume", "c0ffee"], 150: ["sh"] };
  const parents: Record<number, number> = { 2: 150, 150: 100, 1: 100, 3: 200, 4: 100, 5: 300, 300: 100 };
  const procs: ProcList = { self: 100, pids: () => [5, 4, 3, 2, 1, 100, 150, 200, 300], argv: (p) => argv[p], parent: (p) => parents[p] };
  assert.deepEqual(ownChats("c0ffee", procs), [1, 2]);
  assert.deepEqual(ownChats(undefined, procs), [1, 2, 4], "on any conversation");
  assert.equal(runsElsewhere("c0ffee", procs), true);
  const only = (...pids: number[]): ProcList => ({ ...procs, pids: () => pids });
  assert.equal(runsElsewhere("c0ffee", only(1, 2, 4, 100, 150)), false, "this window's own, and another conversation");
  assert.equal(runsElsewhere("c0ffee", only(1, 3)), true);
  assert.deepEqual([["x", "--resume", "a"], ["x", "--resume=b"], ["x"], ["x", "--resume"], ["tmux", "--resume", "a"]].map(resumedId), ["a", "b", undefined, undefined, undefined]);
});

test("a chat whose window shows its tab and waits for the person's message is not given up; the time to start runs from when nobody waits", async () => {
  let now = 0;
  let waits = true;
  let tick = (): void => undefined;
  const ended: unknown[] = [];
  watchChat({ id: "c0ffee", tabGone: () => false, closeTab: () => false, kill: () => undefined, waits: () => waits, procs: { pids: () => [], argv: () => undefined }, ticks: { every: (_ms, f) => ((tick = f), { stop: () => undefined }), now: () => now } }).onClosed((e) => void ended.push(e));
  now = CHAT_START_MS * 5;
  tick();
  waits = false;
  now += CHAT_START_MS;
  tick();
  assert.deepEqual(ended, []);
  now += 1;
  tick();
  assert.deepEqual(ended, [{ by: "unstarted", waited: true }]);
});
