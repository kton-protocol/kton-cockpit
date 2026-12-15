import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { HANDOFF_FRESH_MS, HANDOFF_POLL_MS, awaitHandedChat, handoffFiles, handoffName, takeHandoff, writeHandoff, type HandoffFiles } from "../src/sessions/chat-handoff.js";
import type { Ticks } from "../src/sessions/chat-tab.js";

function mem() {
  const m = new Map<string, string>();
  const f: HandoffFiles = { write: (n, t) => void m.set(n, t), read: (n) => m.get(n), remove: (n) => void m.delete(n) };
  return { f, m };
}
function ticks(start = 1_000_000) {
  let now = start;
  let g: (() => void) | undefined;
  const t: Ticks = { every: (_ms, h) => ((g = h), { stop: () => void (g = undefined) }), now: () => now };
  return { t, step: (n = 1) => { for (let i = 0; i < n; i++) { now += HANDOFF_POLL_MS; g?.(); } }, stopped: () => g === undefined, now: () => now };
}
const settle = () => new Promise((r) => setImmediate(r));

test("a hand-off file is named by the first 16 hex of the sha256 of the folder; a trailing slash is the same folder", () => {
  assert.match(handoffName("/work/lane-a"), /^[0-9a-f]{16}\.json$/);
  assert.equal(handoffName("/work/lane-a/"), handoffName("/work/lane-a"));
  assert.notEqual(handoffName("/work/lane-b"), handoffName("/work/lane-a"));
});

test("a hand-off: read fresh once (it is deleted as it is read); stale after 120 s; none for another folder", () => {
  const { f, m } = mem();
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, 1000);
  assert.equal(takeHandoff(f, "/work/lane-b", 1000).kind, "none", "another folder has none");
  assert.deepEqual(takeHandoff(f, "/work/lane-a", 1000 + HANDOFF_FRESH_MS), { kind: "fresh", h: { v: 1, session: "s-a", id: "c0ffee", dir: "/work/lane-a", at: 1000 } });
  assert.equal(m.size, 0);
  assert.equal(takeHandoff(f, "/work/lane-a", 1000).kind, "none", "used once");
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, 1000);
  assert.deepEqual(takeHandoff(f, "/work/lane-a", 1001 + HANDOFF_FRESH_MS), { kind: "stale", why: "120 s old" });
  assert.equal(m.size, 0, "a stale one is deleted too");
  m.set(handoffName("/work/lane-a"), "{");
  assert.deepEqual(takeHandoff(f, "/work/lane-a", 1000), { kind: "stale", why: "not readable" });
  m.set(handoffName("/work/lane-a"), JSON.stringify({ v: 1, session: "s-a", id: "c0ffee", dir: "/work/other", at: 1000 }));
  assert.deepEqual(takeHandoff(f, "/work/lane-a", 1000), { kind: "stale", why: "for another folder (/work/other)" });
  writeHandoff(f, { session: "s-a", dir: "/work/lane-a", refused: "it is working" }, 1000);
  assert.deepEqual(takeHandoff(f, "/work/lane-a", 1000), { kind: "fresh", h: { v: 1, session: "s-a", dir: "/work/lane-a", at: 1000, refused: true, why: "it is working" } });
});

test("hand-off files on disk: written through a temporary file and renamed, read back, removed", () => {
  const root = mkdtempSync(join(tmpdir(), "handoff-"));
  try {
    const f = handoffFiles(join(root, "chat-handoff"));
    const name = writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, 5);
    assert.deepEqual(readdirSync(join(root, "chat-handoff")), [name]);
    assert.equal(takeHandoff(f, "/work/lane-a", 5).kind, "fresh");
    assert.deepEqual(readdirSync(join(root, "chat-handoff")), []);
    assert.equal(f.read("missing.json"), undefined);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("the new window: a hand-off there at its start opens the chat on the conversation id, once", async () => {
  const { f } = mem();
  const tk = ticks();
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, tk.now());
  const opened: string[] = [];
  const logs: string[] = [];
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async (id) => void opened.push(id), say: () => assert.fail(), log: (l) => logs.push(l), ticks: tk.t });
  assert.equal(await w.done, "opened");
  assert.deepEqual(opened, ["c0ffee"]);
  assert.ok(tk.stopped());
  assert.deepEqual(logs, ["chat hand-off for session s-a: opening its chat on c0ffee here"]);
});

test("the new window waits for the hand-off (every second, up to 120 s): found after a delay, it is used; a stale one on the way is ignored", async () => {
  const { f, m } = mem();
  const tk = ticks();
  const opened: string[] = [];
  const logs: string[] = [];
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async (id) => void opened.push(id), say: () => assert.fail(), log: (l) => logs.push(l), ticks: tk.t });
  tk.step(5);
  writeHandoff(f, { session: "s-a", id: "old", dir: "/work/lane-a" }, tk.now() - HANDOFF_FRESH_MS - 1000);
  tk.step();
  assert.equal(m.size, 0);
  assert.ok(logs.includes("chat hand-off for /work/lane-a: 122 s old, removed and ignored"));
  tk.step(10);
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, tk.now());
  tk.step();
  assert.equal(await w.done, "opened");
  assert.deepEqual(opened, ["c0ffee"]);
  assert.ok(tk.stopped());
});

test("the new window: no hand-off within 120 s, it stops looking and does nothing; a closing window stops it at once", async () => {
  const { f } = mem();
  const tk = ticks();
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async () => assert.fail(), say: () => assert.fail(), log: () => assert.fail(), ticks: tk.t });
  tk.step(HANDOFF_FRESH_MS / HANDOFF_POLL_MS - 1);
  assert.ok(!tk.stopped());
  tk.step();
  assert.equal(await w.done, "none");
  assert.ok(tk.stopped());
  const tk2 = ticks();
  const w2 = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async () => assert.fail(), say: () => assert.fail(), log: () => undefined, ticks: tk2.t });
  w2.stop();
  assert.equal(await w2.done, "none");
  assert.ok(tk2.stopped());
});

test("the new window: a refused hand-off stops the wait and says why in one line; no chat", async () => {
  const { f } = mem();
  const tk = ticks();
  const said: string[] = [];
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async () => assert.fail(), say: (x) => void said.push(x), log: () => undefined, ticks: tk.t });
  tk.step(3);
  writeHandoff(f, { session: "s-a", dir: "/work/lane-a", refused: "it is working, try again when it's idle" }, tk.now());
  tk.step();
  assert.equal(await w.done, "refused");
  assert.deepEqual(said, ["This session could not be opened here: it is working, try again when it's idle."]);
  assert.ok(tk.stopped());
});

test("the new window: no open command set, it looks once only; a hand-off found is used up and logged, no chat; no folder: nothing", async () => {
  const { f, m } = mem();
  const tk = ticks();
  const logs: string[] = [];
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: undefined, say: () => assert.fail(), log: (l) => logs.push(l), ticks: tk.t });
  assert.equal(await w.done, "none");
  assert.ok(tk.stopped());
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, tk.now());
  const w2 = awaitHandedChat({ folder: "/work/lane-a", files: f, open: undefined, say: () => assert.fail(), log: (l) => logs.push(l), ticks: tk.t });
  assert.equal(await w2.done, "failed");
  assert.equal(m.size, 0);
  assert.deepEqual(logs, ["chat hand-off for session s-a: no chat open command is set in this window; no chat opened"]);
  assert.equal(await awaitHandedChat({ folder: undefined, files: f, open: undefined, say: () => undefined, log: () => undefined, ticks: tk.t }).done, "none");
});

test("the new window: an open command that throws is logged, nothing else", async () => {
  const { f } = mem();
  const tk = ticks();
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, tk.now());
  const logs: string[] = [];
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async () => { throw new Error("command not found"); }, say: () => assert.fail(), log: (l) => logs.push(l), ticks: tk.t });
  assert.equal(await w.done, "failed");
  await settle();
  assert.deepEqual(logs, ["chat hand-off for session s-a: opening its chat on c0ffee here", "chat hand-off for session s-a: the chat did not open: command not found"]);
});
