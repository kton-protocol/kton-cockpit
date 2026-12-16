// A recorded terminal found again after a reload: one there at the start, or one that reconnects later (onDidOpenTerminal),
// matched by its process, the recorded process' parent or child, or by name when it runs the recorded line.
import { test } from "node:test";
import assert from "node:assert/strict";
import { findReconnected, matches, type Reconnecting } from "../src/sessions/reconnect.js";

type T = { name: string; pid: number };
function host(now: T[], parents: Record<number, number> = {}, runs: number[] = []) {
  const logs: string[] = [];
  let open: ((t: T) => void) | undefined;
  let fire: (() => void) | undefined;
  const r: Reconnecting<T> = {
    terminals: () => now,
    pidOf: async (t) => t.pid,
    nameOf: (t) => t.name,
    onOpen: (f) => ((open = f), { dispose: () => void (open = undefined) }),
    parentOf: (p) => parents[p],
    runsLine: (p) => runs.includes(p),
    setTimer: (f) => ((fire = f), { cancel: () => void (fire = undefined) }),
    log: (l) => void logs.push(l),
  };
  return { r, logs, open: (t: T) => open?.(t), timeout: () => fire?.(), listening: () => open !== undefined };
}
const tick = () => new Promise((r) => setImmediate(r));

test("reconnect: a terminal there at the start whose process is the recorded one matches", async () => {
  const h = host([{ name: "x", pid: 5 }, { name: "Core · a", pid: 900 }]);
  assert.deepEqual(await findReconnected({ pid: 900, what: "a" }, h.r), { name: "Core · a", pid: 900 });
  assert.equal(h.listening(), false, "stops listening once found");
});

test("reconnect: a terminal that reconnects after the start (onDidOpenTerminal) matches; nothing by the timeout logs the pids compared", async () => {
  const h = host([{ name: "x", pid: 5 }]);
  const p = findReconnected({ pid: 900, what: "session a: attach terminal" }, h.r);
  await tick();
  h.open({ name: "Core · a", pid: 900 });
  assert.deepEqual(await p, { name: "Core · a", pid: 900 });
  const g = host([{ name: "x", pid: 5 }]);
  const q = findReconnected({ pid: 900, name: "Core · a", what: "session a: attach terminal" }, g.r);
  await tick();
  g.open({ name: "y", pid: 6 });
  await tick();
  g.timeout();
  assert.equal(await q, undefined);
  assert.deepEqual(g.logs, ["session a: attach terminal: no terminal of this window matched process 900 (Core · a) within 30 s; compared: x=5, y=6"]);
});

test("reconnect: the recorded process' parent or child matches, and a terminal of the recorded name whose process runs the recorded line", () => {
  const r = { parentOf: (p: number) => ({ 901: 900, 900: 800 } as Record<number, number>)[p], runsLine: (p: number) => p === 77 };
  assert.equal(matches({ pid: 900 }, 901, "t", r), true, "the terminal's process is the recorded one's child");
  assert.equal(matches({ pid: 900 }, 800, "t", r), true, "the terminal's process is the recorded one's parent");
  assert.equal(matches({ pid: 900, name: "Core · a" }, 77, "Core · a", r), true, "by name, running the line");
  assert.equal(matches({ pid: 900, name: "Core · a" }, 78, "Core · a", r), false, "by name, another line");
  assert.equal(matches({ pid: 900, name: "Core · a" }, 77, "other", r), false);
  assert.equal(matches({ pid: 900 }, undefined, "t", r), false);
});
