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

const lone = (): Record<number, P> => ({ 1: { ppid: 0, ticks: 5 }, 9640: { ppid: 1, ticks: 1000, io: { rchar: 500, wchar: 300 } } });

test("activity: the idle numbers of a real conversation (wchar +64, rchar +652, cpu +1, no children) are idle", () => {
  const a = sampleTree(9640, reader(lone()))!;
  const b = lone();
  b[9640] = { ppid: 1, ticks: 1001, io: { rchar: 500 + 652, wchar: 300 + 64 } };
  assert.deepEqual(activityBetween(a, sampleTree(9640, reader(b))!), { busy: false, text: "io +716 bytes (wchar +64, rchar +652), cpu +1 ticks, children 0 (new 0)" });
});

test("activity: busy when the process has any child now (not only a new one), CPU is over 20 ticks, or io over 4096 bytes", () => {
  const a = sampleTree(9640, reader(base()))!;
  assert.deepEqual(activityBetween(a, sampleTree(9640, reader(base()))!), { busy: true, text: "io +0 bytes (wchar +0, rchar +0), cpu +0 ticks, children 2 (new 0)" }, "children present the whole time: busy");
  const l = sampleTree(9640, reader(lone()))!;
  const io = lone();
  io[9640]!.io = { rchar: 500 + 3000, wchar: 300 + 1097 };
  assert.equal(activityBetween(l, sampleTree(9640, reader(io))!).busy, true, "4097 bytes");
  io[9640]!.io = { rchar: 500 + 3000, wchar: 300 + 1096 };
  assert.equal(activityBetween(l, sampleTree(9640, reader(io))!).busy, false, "4096 bytes: not yet");
  const t = lone();
  t[9640]!.ticks += CPU_BUSY_TICKS;
  assert.equal(activityBetween(l, sampleTree(9640, reader(t))!).busy, false, `${CPU_BUSY_TICKS} ticks: not yet`);
  t[9640]!.ticks += 1;
  assert.equal(activityBetween(l, sampleTree(9640, reader(t))!).busy, true);
});

test("activity: io that cannot be read falls back to CPU and children", () => {
  const noIo = (): Record<number, P> => {
    const b = lone();
    for (const p of Object.values(b)) delete p.io;
    return b;
  };
  const a = sampleTree(9640, reader(noIo()))!;
  assert.equal(a.wchar, undefined);
  assert.deepEqual(activityBetween(a, sampleTree(9640, reader(noIo()))!), { busy: false, text: "io not readable, cpu +0 ticks, children 0 (new 0)" });
  const hot = noIo();
  hot[9640]!.ticks += 50;
  assert.equal(activityBetween(a, sampleTree(9640, reader(hot))!).busy, true);
});

test("activity: /proc fields: ppid and utime+stime from stat (a name with spaces and parentheses), rchar and wchar from io", () => {
  assert.deepEqual(statFields("9640 (agent (x) y) S 1 9640 9640 0 -1 4194560 100 0 0 0 70 30 0 0 20 0 1 0 555"), { ppid: 1, ticks: 100 });
  assert.deepEqual(ioFields("rchar: 12\nwchar: 34\nsyscr: 1\n"), { rchar: 12, wchar: 34 });
  assert.equal(ioFields("nothing"), undefined);
});
