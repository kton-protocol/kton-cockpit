import { test } from "node:test";
import assert from "node:assert/strict";
import { CHAT_POLL_MS, CHAT_START_MS, processOf, resumes, watchChat, type ProcList, type Ticks } from "../src/sessions/chat-tab.js";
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
