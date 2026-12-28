import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { test } from "node:test";
import { linuxProcs, processOf, watchChat, type ProcList } from "../src/sessions/chat-tab.js";
import { endIfMarked, processState, type ProcAccess } from "../src/sessions/end-process.js";
import { inTmux, isTmux } from "../src/sessions/in-tmux.js";

const ID = "0b5e1d2c-0000-4000-8000-00000000c0de";
const RESUME = ["agent", "--resume", ID];
const SERVER = ["tmux", "-L", "kton-session", "new-session", "-d", "-s", "lane-b", ...RESUME];

/** pid: [parent, ...command line]. 100 is the editor's server, 110 this window's process, 210 a second window's. */
type Table = Record<number, [number, ...string[]]>;
const EDITOR: Table = { 100: [1, "node", "server"], 110: [100, "node", "host"], 210: [100, "node", "host"] };
function machine(t: Table) {
  const table: Table = { ...t };
  const killed: number[] = [];
  const argv = (pid: number) => table[pid]?.slice(1) as string[] | undefined;
  const parent = (pid: number) => table[pid]?.[0];
  const procs: ProcList = { pids: () => Object.keys(table).map(Number), argv, parent, self: 110 };
  const access: ProcAccess = { cmdline: (pid) => argv(pid)?.join("\0"), readable: () => true, kill: (pid) => void killed.push(pid), start: () => "7", parent, self: 110 };
  return { table, procs, access, killed };
}

test("tmux by the first word of a command line, with a path or a title; a name that only contains it is not", () => {
  for (const p of ["tmux", "/usr/bin/tmux", "tmux: server"]) assert.ok(isTmux(p), p);
  for (const p of ["tmuxinator", "my-tmux", "/opt/tmux/agent", "", undefined]) assert.ok(!isTmux(p), String(p));
});

test("a session's own process inside tmux is not its chat: with the chat closed none is found, beside it the chat's is", () => {
  const m = machine({ ...EDITOR, 50: [1, ...SERVER], 60: [50, ...RESUME], 70: [50, "sh", "-c", "agent"], 71: [70, ...RESUME] });
  assert.equal(processOf(ID, m.procs), undefined, "directly below the server, or below a shell of it");
  m.table[220] = [210, ...RESUME];
  assert.equal(processOf(ID, m.procs), 220);
});

test("a chat being watched for is not found in the process the session gets in tmux meanwhile", async () => {
  const m = machine({ ...EDITOR, 50: [1, ...SERVER] });
  let look = (): void => undefined;
  const tab = watchChat({ id: ID, before: new Set(), tabGone: () => false, closeTab: () => false, kill: () => undefined, procs: m.procs, ticks: { every: (_ms, f) => ((look = f), { stop: () => undefined }), now: () => 0 } });
  m.table[60] = [50, ...RESUME];
  look();
  m.table[220] = [210, ...RESUME];
  look();
  assert.equal(await tab.pid, 220);
});

test("a record that names tmux or a session's own process inside it is another's: never running here, never ended", () => {
  const m = machine({ ...EDITOR, 50: [1, ...SERVER], 60: [50, ...RESUME], 220: [210, ...RESUME] });
  for (const pid of [50, 60]) {
    assert.equal(processState(pid, ID, m.access, "7"), "other", `process ${pid}`);
    assert.equal(endIfMarked(pid, ID, m.access, "7"), "other", `process ${pid}`);
  }
  assert.deepEqual(m.killed, []);
  assert.equal(processState(220, ID, m.access, "7"), "runs");
  assert.equal(endIfMarked(220, ID, m.access, "7"), "ended");
  assert.deepEqual(m.killed, [220]);
});

test("an editor started inside tmux: the chats of its windows are found and ended, a session in the same tmux is not", () => {
  const m = machine({ ...EDITOR, 50: [1, ...SERVER], 90: [50, "bash"], 100: [90, "node", "server"], 60: [50, ...RESUME], 220: [210, ...RESUME] });
  assert.equal(processOf(ID, m.procs), 220);
  assert.equal(processState(220, ID, m.access), "runs");
  assert.equal(processState(60, ID, m.access), "other");
  assert.equal(processState(50, ID, m.access), "other", "the tmux this window runs in itself");
});

test("parents that cannot be read, or that form a loop, end the look; nothing is taken for tmux", () => {
  const a = (parent: (n: number) => number | undefined) => ({ program: () => "agent", parent, self: 110 });
  assert.equal(inTmux(60, a(() => undefined)), false);
  assert.equal(inTmux(60, a((n) => (n === 60 ? 61 : 60))), false);
});

test("real processes: one below a program called tmux is not found and not ended; the same one below another program is", { skip: process.platform !== "linux" }, async () => {
  const child = "setInterval(() => {}, 1000)";
  const run = async (argv0: string, id: string): Promise<{ pid: number; stop: () => void }> => {
    const top = spawn(process.execPath, ["-e", `const c = require("node:child_process").spawn(process.execPath, ["-e", ${JSON.stringify(child)}, "--", "--resume", ${JSON.stringify(id)}], { argv0: "agent", stdio: "ignore" }); c.on("spawn", () => console.log(c.pid)); process.on("SIGTERM", () => { c.kill("SIGKILL"); process.exit(0); }); setInterval(() => {}, 1000);`], { argv0, stdio: ["ignore", "pipe", "inherit"] });
    const pid = await new Promise<number>((r) => top.stdout.once("data", (d: Buffer) => r(Number(String(d)))));
    // the new process has its own command line only after its exec
    for (let i = 0; i < 200 && linuxProcs.argv(pid)?.[0] !== "agent"; i++) await new Promise((r) => setTimeout(r, 10));
    return { pid, stop: () => void top.kill("SIGTERM") };
  };
  // new ids each time: another run of these tests on this machine has such processes too
  const [laneId, chatId] = [randomUUID(), randomUUID()];
  const [lane, chat] = await Promise.all([run("tmux", laneId), run("editor", chatId)]);
  try {
    assert.equal(processOf(laneId), undefined);
    assert.equal(processState(lane.pid, laneId), "other");
    assert.equal(endIfMarked(lane.pid, laneId), "other");
    assert.ok(linuxProcs.argv(lane.pid), "it still runs");
    assert.equal(processOf(chatId), chat.pid);
    assert.equal(processState(chat.pid, chatId), "runs");
    assert.equal(endIfMarked(chat.pid, chatId), "ended");
  } finally {
    lane.stop();
    chat.stop();
  }
});
