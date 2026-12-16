// A conversation process is in a turn when, between two samples, its tree reads or writes, computes more than a few ticks, or
// gets a new child; the samples come from /proc (fake readers here).
import { test } from "node:test";
import assert from "node:assert/strict";
import { activityBetween, CPU_BUSY_TICKS, ioFields, sampleTree, statFields, type ProcReader } from "../src/sessions/activity.js";

type P = { ppid: number; ticks: number; io?: { rchar: number; wchar: number } };
const reader = (procs: Record<number, P>): ProcReader => ({
  pids: () => Object.keys(procs).map(Number),
  stat: (pid) => (procs[pid] ? { ppid: procs[pid].ppid, ticks: procs[pid].ticks } : undefined),
  io: (pid) => procs[pid]?.io,
});
const base = (): Record<number, P> => ({
  1: { ppid: 0, ticks: 5 },
  9640: { ppid: 1, ticks: 1000, io: { rchar: 500, wchar: 300 } },
  9700: { ppid: 9640, ticks: 10, io: { rchar: 50, wchar: 30 } },
  9800: { ppid: 9700, ticks: 2, io: { rchar: 5, wchar: 3 } },
  7000: { ppid: 1, ticks: 99999, io: { rchar: 9, wchar: 9 } },
});

test("activity: the tree is the process and every descendant (not its parent or others)", () => {
  const s = sampleTree(9640, reader(base()));
  assert.deepEqual([...(s?.pids ?? [])].sort(), [9640, 9700, 9800]);
  assert.equal(s?.ticks, 1012);
  assert.equal(s?.wchar, 333);
  assert.equal(sampleTree(4242, reader(base())), undefined, "gone");
});

test("activity: an idle tree is idle; rising wchar is busy; a new child is busy; CPU over the threshold is busy", () => {
  const a = sampleTree(9640, reader(base()))!;
  const idle = activityBetween(a, sampleTree(9640, reader(base()))!);
  assert.deepEqual(idle, { busy: false, text: "wchar +0, rchar +0, cpu +0 ticks, new children 0" });
  const w = base();
  w[9700]!.io = { rchar: 50, wchar: 4030 };
  assert.deepEqual(activityBetween(a, sampleTree(9640, reader(w))!), { busy: true, text: "wchar +4000, rchar +0, cpu +0 ticks, new children 0" });
  const c = base();
  c[9900] = { ppid: 9640, ticks: 0, io: { rchar: 0, wchar: 0 } };
  assert.equal(activityBetween(a, sampleTree(9640, reader(c))!).text, "wchar +0, rchar +0, cpu +0 ticks, new children 1");
  assert.equal(activityBetween(a, sampleTree(9640, reader(c))!).busy, true);
  const t = base();
  t[9640]!.ticks += CPU_BUSY_TICKS;
  assert.equal(activityBetween(a, sampleTree(9640, reader(t))!).busy, false, `${CPU_BUSY_TICKS} ticks: not yet`);
  t[9640]!.ticks += 1;
  assert.equal(activityBetween(a, sampleTree(9640, reader(t))!).busy, true);
});

test("activity: io that cannot be read falls back to CPU and new children", () => {
  const noIo = (): Record<number, P> => {
    const b = base();
    for (const p of Object.values(b)) delete p.io;
    return b;
  };
  const a = sampleTree(9640, reader(noIo()))!;
  assert.equal(a.wchar, undefined);
  assert.deepEqual(activityBetween(a, sampleTree(9640, reader(noIo()))!), { busy: false, text: "io not readable, cpu +0 ticks, new children 0" });
  const hot = noIo();
  hot[9800]!.ticks += 50;
  assert.deepEqual(activityBetween(a, sampleTree(9640, reader(hot))!), { busy: true, text: "io not readable, cpu +50 ticks, new children 0" });
});

test("activity: /proc fields: ppid and utime+stime from stat (a name with spaces and parentheses), rchar and wchar from io", () => {
  assert.deepEqual(statFields("9640 (agent (x) y) S 1 9640 9640 0 -1 4194560 100 0 0 0 70 30 0 0 20 0 1 0 555"), { ppid: 1, ticks: 100 });
  assert.deepEqual(ioFields("rchar: 12\nwchar: 34\nsyscr: 1\n"), { rchar: 12, wchar: 34 });
  assert.equal(ioFields("nothing"), undefined);
});
