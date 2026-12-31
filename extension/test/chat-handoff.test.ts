import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { HANDOFF_FRESH_MS, HANDOFF_POLL_MS, REFUSED_CLOSE_MS, awaitHandedChat, carriedOf, chatViewTypes, chatWindow, resolveSettings, settingsReader, WindowSettings, handoffFiles, LateHandoffs, handoffName, openChatWhenReady, openingName, releasedName, releasedSince, takeHandoff, takeOpening, writeHandoff, writeOpening, writeReleased, type HandoffFiles } from "../src/sessions/chat-handoff.js";
import { EndedGuard, WaitsForMessage } from "../src/sessions/window-marks.js";
import type { ProcList, Ticks } from "../src/sessions/chat-tab.js";

/** a window that carries no settings */
const noSettings = { carry: () => ({}) };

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

test("a hand-off that says an old window may still be open: said in the new window once its chat opened, or did not; never of a usual one", async () => {
  for (const old of [true, false]) for (const fails of [false, true]) {
    const { f } = mem();
    const tk = ticks();
    const did: string[] = [];
    writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a", ...(old ? { old: true as const } : {}) }, tk.now());
    const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async () => { did.push("open"); if (fails) throw new Error("no"); }, oldWindow: (s) => void did.push(`old ${s}`), say: () => undefined, log: () => undefined, ticks: tk.t });
    assert.equal(await w.done, fails ? "failed" : "opened");
    await settle();
    assert.deepEqual(did, old ? ["open", "old s-a"] : ["open"]);
  }
});

test("a conversation window that is open already takes a hand-off written in its own VS Code, never one for the folder's window on another computer; a hand back after it is told once", async () => {
  const { f, m } = mem();
  let now = 1_000_000;
  let listens = true;
  let answers = async () => true;
  let closes = 2;
  const did: string[] = [];
  const late = new LateHandoffs({ folder: "/work/lane-a", files: f, by: () => "desk-1", listens: () => listens, answers: () => answers(), now: () => now, open: (h) => void did.push(`open ${h.id}`), closes: () => closes, released: (h, tabThere) => void did.push(`released ${h.session} ${tabThere}`), log: () => undefined });
  const from = (by: string | undefined) => chatWindow({ files: f, settings: noSettings, openFolder: async () => undefined, kill: () => undefined, log: () => undefined, now: () => now, ...(by !== undefined ? { by: () => by } : {}) });
  const h = { session: "s-a", id: "c0ffee", dir: "/work/lane-a" };
  await late.look();
  for (const other of ["desk-2", undefined]) {
    from(other).handOff(h);
    await late.look();
    assert.deepEqual(did, []);
    assert.equal(m.size, 1, "left for the window it is for");
  }
  from("desk-1").handOff({ session: "s-a", dir: "/work/lane-a", refused: "it is working" });
  await late.look();
  assert.deepEqual(did, []);
  from("desk-1").handOff(h);
  listens = false;
  await late.look();
  assert.deepEqual(did, [], "it waits for its first hand-off itself, or is no conversation window");
  listens = true;
  for (const no of [async () => false, async () => Promise.reject(new Error("gone"))]) {
    answers = no;
    await late.look();
    assert.deepEqual([did.length, m.size], [0, 1], "a closed window that runs on leaves it to the new one");
  }
  let say: (yes: boolean) => void = () => undefined;
  let asked = 0;
  answers = () => (asked++, new Promise((r) => (say = r)));
  const look = late.look();
  await late.look();
  assert.equal(asked, 1, "one question at a time");
  const text = m.get(handoffName("/work/lane-a")) as string;
  from("desk-2").handOff(h);
  say(true);
  await look;
  assert.deepEqual([did.length, m.size], [0, 1], "one for another computer came in its place meanwhile");
  m.set(handoffName("/work/lane-a"), text);
  answers = async () => true;
  await late.look();
  await late.look();
  assert.deepEqual(did, ["open c0ffee"]);
  assert.equal(m.size, 0);
  now += 5000;
  writeReleased(f, h, now);
  await late.look();
  await late.look();
  assert.deepEqual(did, ["open c0ffee", "released s-a true"]);
  now += 5000;
  from("desk-1").handOff(h);
  now += HANDOFF_FRESH_MS + 1;
  await late.look();
  assert.equal(did.length, 2, "an old one is not used");
  from("desk-1").handOff(h);
  await late.look();
  assert.deepEqual(did.slice(2), ["open c0ffee"], "again");
  closes++;
  now += 5000;
  writeReleased(f, h, now);
  await late.look();
  assert.deepEqual(did.splice(3), ["released s-a false"], "a chat tab was closed since: maybe its own");
  m.set(handoffName("/work/lane-a"), "{");
  await late.look();
  assert.equal(did.length, 3);
});

test("another chat tab closed while a conversation opened again waits: handed back with no message, and the next message in its tab is ended and told", () => {
  const { f } = mem();
  let now = 1_000_000;
  let closes = 0;
  let own: number[] = [];
  const did: string[] = [];
  let look = (): void => undefined;
  let kept = {};
  const g = new EndedGuard({ own: () => own, elsewhere: () => true, end: (pid) => void did.push(`end ${pid}`), again: (e, c) => void did.push(`say ${e.session} ${c}`), every: (l) => ((look = l), { stop: () => undefined }), log: () => undefined, store: { get: () => kept, set: (v) => void (kept = v) }, now: () => now });
  const late = new LateHandoffs({
    folder: "/work/lane-a",
    files: f,
    by: () => "desk-1",
    listens: () => true,
    answers: async () => true,
    closes: () => closes,
    now: () => now,
    open: (h) => g.wanted(h.id),
    released: (h, tabThere) => {
      if (tabThere) did.push("say at once");
      g.watch(h.id, { session: h.session, to: "terminal" }, -1);
    },
    log: () => undefined,
  });
  const h = { session: "s-a", id: "c0ffee", dir: "/work/lane-a" };
  g.watch(h.id, { session: "s-a", to: "terminal" }, 0);
  chatWindow({ files: f, settings: noSettings, openFolder: async () => undefined, kill: () => undefined, log: () => undefined, now: () => now, by: () => "desk-1" }).handOff(h);
  return late.look().then(async () => {
    assert.equal(g.watches("s-a"), false);
    closes++;
    now += 130_000;
    writeReleased(f, h, now);
    await late.look();
    assert.deepEqual(did, [], "which tab was closed is not known");
    now += 600_000;
    own = [901];
    look();
    assert.deepEqual(did, ["end 901", "say s-a -1"]);
  });
});

test("the first window does not give a chat up while the window that shows its tab says that it waits for a message", async () => {
  const { f } = mem();
  let now = 1_000_000;
  let tick = (): void => undefined;
  const ended: unknown[] = [];
  const cw = chatWindow({ files: f, settings: noSettings, openFolder: async () => undefined, kill: () => undefined, log: () => undefined, now: () => now, procs: { pids: () => [], argv: () => undefined }, ticks: { every: (_ms, g) => ((tick = g), { stop: () => undefined }), now: () => now } });
  cw.watch("c0ffee").onClosed((e) => void ended.push(e));
  const w = new WaitsForMessage({ files: f, now: () => now, over: () => false, closes: () => 0, there: () => true });
  w.start("c0ffee", 0);
  now += 1_000_000;
  w.look();
  tick();
  assert.deepEqual(ended, []);
  w.stop();
  now += 120_001;
  tick();
  assert.deepEqual(ended, [{ by: "unstarted", waited: true }]);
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

test("the new window: a fresh hand-off (opening or refused) tells the window it is a chat window, before it is used; none: it is still waiting", async () => {
  const { f } = mem();
  const tk = ticks();
  const seen: string[] = [];
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async () => void seen.push("open"), say: () => undefined, log: () => undefined, onHanded: () => seen.push("handed"), ticks: tk.t });
  assert.equal(w.waiting(), true);
  tk.step(2);
  assert.deepEqual(seen, []);
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, tk.now());
  tk.step();
  assert.equal(await w.done, "opened");
  assert.deepEqual(seen, ["handed", "open"]);
  assert.equal(w.waiting(), false);
  writeHandoff(f, { session: "s-a", dir: "/work/lane-a", refused: "busy" }, tk.now());
  let refused = 0;
  const w2 = awaitHandedChat({ folder: "/work/lane-a", files: f, open: undefined, say: () => undefined, log: () => undefined, onHanded: () => refused++, ticks: tk.t });
  assert.equal(await w2.done, "refused");
  assert.equal(refused, 1);
  assert.equal(awaitHandedChat({ folder: "/work/lane-b", files: f, open: undefined, say: () => undefined, log: () => undefined, onHanded: () => assert.fail(), ticks: tk.t }).waiting(), false, "no open command: it looked once and is not waiting");
});

/** A fake clock whose sleep moves it on, and a process list where the chat's process shows after `runsUntilResume` runs. */
function opening(o: { extension?: string; installed?: boolean; commandAfter?: number; resumeOnRun?: number; settleMs?: number }) {
  let now = 0;
  const steps: string[] = [];
  const logs: string[] = [];
  const said: string[] = [];
  let runs = 0;
  let pids: number[] = [];
  const procs = { pids: () => pids, argv: (p: number) => (p === 4242 ? ["agent", "--resume", "c0ffee-1234-5678"] : undefined) };
  const r = openChatWhenReady({
    id: "c0ffee-1234-5678",
    session: "s-a",
    extension: o.extension ?? "",
    activate: async (x) => (steps.push(`activate ${x}`), o.installed ?? true),
    command: "agent.open",
    commands: async () => (steps.push(`commands@${now}`), now >= (o.commandAfter ?? 0) ? ["other", "agent.open"] : ["other"]),
    run: async () => {
      runs++;
      steps.push(`run@${now}`);
      if (runs === (o.resumeOnRun ?? 1)) pids = [4242];
    },
    log: (l) => logs.push(l),
    say: (t) => said.push(t),
    procs,
    timings: { settleMs: o.settleMs ?? 3000 },
    sleep: async (ms) => void (now += ms),
    now: () => now,
  });
  return { r, steps, logs, said, runs: () => runs };
}

test("opening a handed chat: the agent extension is activated before anything, the open command is waited for, the settle delay passes, then it runs once and the chat resumes", async () => {
  const x = opening({ extension: "agent.ext", commandAfter: 1500 });
  assert.equal(await x.r, "resumed");
  assert.deepEqual(x.steps, ["activate agent.ext", "commands@0", "commands@500", "commands@1000", "commands@1500", "commands@4500", "run@4500"], "the window is asked once more right before the run");
  assert.deepEqual(x.logs, [
    "chat hand-off for session s-a: activating agent.ext",
    "chat hand-off for session s-a: agent.ext is active",
    "chat hand-off for session s-a: the command agent.open is registered (after 1500 ms)",
    "chat hand-off for session s-a: waiting 3000 ms for the agent extension to settle",
    "chat hand-off for session s-a: running agent.open on c0ffee-1234-5678",
    "chat hand-off for session s-a: the chat resumed c0ffee-1234-5678 (process 4242)",
  ]);
  assert.deepEqual(x.said, []);
  // no settle delay set, no extension set: run as soon as the command is there
  const y = opening({ settleMs: 0 });
  assert.equal(await y.r, "resumed");
  assert.deepEqual(y.steps, ["commands@0", "commands@0", "run@0"]);
});

test("opening a handed chat: no process resumes it within 20 s, it asks once more; a second miss says so in one line", async () => {
  const x = opening({ resumeOnRun: 2 });
  assert.equal(await x.r, "resumed");
  assert.equal(x.runs(), 2);
  assert.ok(x.logs.includes("chat hand-off for session s-a: the chat did not resume on the first try: asking again"));
  assert.deepEqual(x.steps.filter((s) => s.startsWith("run")), ["run@3000", "run@23000"]);
  assert.deepEqual(x.said, []);
  const y = opening({ resumeOnRun: 99 });
  assert.equal(await y.r, "not resumed");
  assert.equal(y.runs(), 2, "never a third time");
  assert.deepEqual(y.said, ["The chat did not resume c0ffee-1; open it from the chat's history."]);
});

test("opening a handed chat: an agent extension not installed, or a command never registered within 60 s: nothing runs, one line says so", async () => {
  const x = opening({ extension: "agent.ext", installed: false });
  assert.equal(await x.r, "no extension");
  assert.deepEqual(x.steps, ["activate agent.ext"]);
  assert.ok(x.logs.includes("chat hand-off for session s-a: agent.ext is not installed in this window; no chat opened"));
  assert.deepEqual(x.said, ["The chat did not resume c0ffee-1; open it from the chat's history."]);
  const y = opening({ commandAfter: Infinity });
  assert.equal(await y.r, "no command");
  assert.equal(y.runs(), 0);
  assert.equal(y.steps.at(-1), "commands@60000");
  assert.deepEqual(y.said, ["The chat did not resume c0ffee-1; open it from the chat's history."]);
});

test("opening a handed chat: a window that was closed answers nothing: each call to it ends after its limit, nothing more is run, and the log says which", async () => {
  const never = () => new Promise<never>(() => undefined);
  const timings = { activateMaxMs: 20, commandPollMs: 1, commandMaxMs: 20, settleMs: 0, resumePollMs: 1, resumeMaxMs: 5, runMaxMs: 20, askMaxMs: 20 };
  const go = async (over: Partial<Parameters<typeof openChatWhenReady>[0]>) => {
    const logs: string[] = [];
    let runs = 0;
    const count = over.run;
    const r = openChatWhenReady({
      id: "c0ffee-1234-5678", session: "s-a", extension: "agent.ext", activate: async () => true, command: "agent.open", commands: async () => ["agent.open"],
      log: (l) => logs.push(l), say: () => undefined, procs: { pids: () => [], argv: () => undefined }, timings, ...over,
      run: () => (runs++, count ? count() : Promise.resolve()),
    });
    // a hang fails the test here, not after the runner's own limit
    const got = await Promise.race([r, new Promise<string>((res) => setTimeout(() => res("still waiting"), 2000))]);
    return { got, runs, last: logs.at(-1) ?? "" };
  };
  const a = await go({ activate: never });
  assert.deepEqual([a.got, a.runs], ["no answer", 0]);
  assert.match(a.last, /activating agent\.ext gave no answer/);
  const c = await go({ commands: never });
  assert.deepEqual([c.got, c.runs], ["no answer", 0]);
  assert.match(c.last, /the window's list of commands gave no answer/);
  // cut off after the command was found, and after a first run: nothing is run (again), it would start at the reconnection
  for (const [answered, runs] of [[1, 0], [2, 1]] as const) {
    let asked = 0;
    const cut = await go({ commands: () => (++asked > answered ? never() : Promise.resolve(["agent.open"])) });
    assert.deepEqual([cut.got, cut.runs], ["no answer", runs]);
    assert.match(cut.last, /the window gave no answer/);
  }
  const r = await go({ run: never });
  assert.deepEqual([r.got, r.runs], ["no answer", 1], "never a second run");
  assert.match(r.last, /agent\.open gave no answer/);
  // a restored tab's chat runs already, in a window that was cut off since: no open conversation
  let looks = 0;
  const restored = await go({ commands: () => (++looks > 1 ? never() : Promise.resolve(["agent.open"])), procs: { pids: () => [4242], argv: () => ["agent", "--resume", "c0ffee-1234-5678"] } });
  assert.deepEqual([restored.got, restored.runs], ["no answer", 0]);
  // a command that does not answer but did open the chat: the chat is there
  let up = false;
  const open = await go({ run: () => ((up = true), never()), procs: { pids: () => (up ? [4242] : []), argv: () => ["agent", "--resume", "c0ffee-1234-5678"] } });
  assert.deepEqual([open.got, open.runs], ["resumed", 1]);
});

test("the released marker: written beside the hand-off, counts for the same session from the hand-off's time on; a new hand-off for the folder removes it", () => {
  const { f, m } = mem();
  assert.equal(releasedName("/work/lane-a"), handoffName("/work/lane-a").replace(/\.json$/, ".released.json"));
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, 1000);
  assert.equal(releasedSince(f, "/work/lane-a", "s-a", 1000), false, "none written");
  writeReleased(f, { session: "s-a", dir: "/work/lane-a" }, 1500);
  assert.equal(releasedSince(f, "/work/lane-a", "s-a", 1000), true);
  assert.equal(releasedSince(f, "/work/lane-a", "s-b", 1000), false, "another session");
  assert.equal(releasedSince(f, "/work/lane-a", "s-a", 2000), false, "a release before this hand-off");
  assert.equal(releasedSince(f, "/work/lane-b", "s-a", 1000), false, "another folder");
  writeHandoff(f, { session: "s-a", id: "c0ffee", dir: "/work/lane-a" }, 3000);
  assert.equal(m.has(releasedName("/work/lane-a")), false, "cleaned up by the next hand-off");
  m.set(releasedName("/work/lane-a"), "{");
  assert.equal(releasedSince(f, "/work/lane-a", "s-a", 0), false, "unreadable: not released");
});

test("the opening window's chat window writes the released marker (logged)", () => {
  const { f } = mem();
  const logs: string[] = [];
  const cw = chatWindow({ files: f, settings: noSettings, openFolder: async () => undefined, kill: () => undefined, log: (l) => logs.push(l), now: () => 4000 });
  cw.released({ session: "s-a", dir: "/work/lane-a" });
  assert.equal(releasedSince(f, "/work/lane-a", "s-a", 4000), true);
  assert.deepEqual(logs, [`session s-a: released marker for the second window written (chat-handoff/${releasedName("/work/lane-a")})`]);
});

test("opening a handed chat: a process that already resumes the conversation here (a restored tab) is the chat: the command does not run", async () => {
  const logs: string[] = [];
  let runs = 0;
  const r = await openChatWhenReady({
    id: "c0ffee", session: "s-a", extension: "", activate: async () => true, command: "agent.open", commands: async () => ["agent.open"],
    run: async () => void runs++, log: (l) => logs.push(l), say: () => assert.fail(),
    procs: { pids: () => [17075], argv: () => ["agent", "--resume", "c0ffee"] },
    timings: { settleMs: 0 }, sleep: async () => undefined, now: () => 0,
  });
  assert.equal(r, "already open");
  assert.equal(runs, 0);
  assert.equal(logs.at(-1), "chat hand-off for session s-a: the chat is already open here (process 17075, a restored tab)");
});

test("the reopen race: the restored tab's process appears, ends, the opening window hands back and writes the marker; the delayed open is skipped, on the first try and on the retry", async () => {
  for (const when of ["settle", "retry"] as const) {
    const { f } = mem();
    let now = 10_000;
    const host = chatWindow({ files: f, settings: noSettings, openFolder: async () => undefined, kill: () => undefined, log: () => undefined, now: () => now });
    host.handOff({ session: "s-a", id: "c0ffee", dir: "/work/lane-a" });
    const t = takeHandoff(f, "/work/lane-a", now);
    assert.ok(t.kind === "fresh" && "id" in t.h);
    const at = t.kind === "fresh" ? t.h.at : 0;
    let pids: number[] = [];
    const logs: string[] = [];
    const runs: number[] = [];
    let slept = 0;
    const r = await openChatWhenReady({
      id: "c0ffee", session: "s-a", extension: "", activate: async () => true, command: "agent.open", commands: async () => ["agent.open"],
      run: async () => void runs.push(now), log: (l) => logs.push(l), say: () => undefined,
      handedBack: () => releasedSince(f, "/work/lane-a", "s-a", at),
      procs: { pids: () => pids, argv: () => ["agent", "--resume", "c0ffee"] },
      sleep: async (ms) => {
        now += ms;
        slept++;
        // the settle delay (or, for "retry", the first resume wait): the restored tab's process runs, its tab is closed, the session handed back
        if ((when === "settle" && slept === 1) || (when === "retry" && slept === 3)) {
          pids = [17075];
          pids = [];
          host.released({ session: "s-a", dir: "/work/lane-a" });
        }
      },
      now: () => now,
    });
    assert.equal(r, "handed back", when);
    assert.equal(runs.length, when === "settle" ? 0 : 1, when);
    assert.equal(logs.at(-1), "chat hand-off for session s-a: the session was handed back meanwhile; no chat opened");
  }
});

test("the new window: a refused hand-off closes the window it was opened for, after the reason was shown for 3 s; an opened chat does not", async () => {
  const { f } = mem();
  const tk = ticks();
  const said: string[] = [];
  const logs: string[] = [];
  const closes: number[] = [];
  const w = awaitHandedChat({ folder: "/work/lane-a", files: f, open: async () => assert.fail(), say: (x) => void said.push(x), log: (l) => void logs.push(l), close: (ms) => void closes.push(ms), ticks: tk.t });
  writeHandoff(f, { session: "s-a", dir: "/work/lane-a", refused: "it is working" }, tk.now());
  tk.step();
  assert.equal(await w.done, "refused");
  assert.deepEqual(said, ["This session could not be opened here: it is working."]);
  assert.deepEqual(closes, [REFUSED_CLOSE_MS]);
  assert.equal(REFUSED_CLOSE_MS, 3000);
  assert.ok(logs.some((l) => /this window closes in 3 s/.test(l)));
  const { f: f2 } = mem();
  const tk2 = ticks();
  const closes2: number[] = [];
  const w2 = awaitHandedChat({ folder: "/work/lane-a", files: f2, open: async () => undefined, say: () => undefined, log: () => undefined, close: (ms) => void closes2.push(ms), ticks: tk2.t });
  writeHandoff(f2, { session: "s-a", dir: "/work/lane-a", id: "c-1" }, tk2.now());
  tk2.step();
  assert.equal(await w2.done, "opened");
  assert.deepEqual(closes2, []);
});

test("the new window is told the hand-off's session (its quiet status names it)", async () => {
  const { f } = mem();
  const tk = ticks();
  const seen: string[] = [];
  writeHandoff(f, { session: "s-q", id: "c0ffee", dir: "/work/one" }, tk.now());
  const w = awaitHandedChat({ folder: "/work/one", files: f, open: async () => undefined, say: () => undefined, log: () => undefined, onHanded: (s) => seen.push(s), ticks: tk.t });
  assert.equal(await w.done, "opened");
  assert.deepEqual(seen, ["s-q"]);
});

test("the opening marker: beside the hand-off, read fresh once (deleted as it is read) with its session; stale after 120 s; another folder's is not this one's", () => {
  const { f, m } = mem();
  assert.equal(openingName("/work/one"), handoffName("/work/one").replace(/\.json$/, ".opening.json"));
  assert.deepEqual(takeOpening(f, "/work/one", 1000), { kind: "none" });
  writeOpening(f, { session: "s-q", dir: "/work/one" }, 1000);
  assert.deepEqual(takeOpening(f, "/work/one/", 1000 + HANDOFF_FRESH_MS), { kind: "fresh", session: "s-q", settings: {} });
  assert.equal(m.size, 0, "used once");
  assert.deepEqual(takeOpening(f, "/work/one", 1000), { kind: "none" });
  writeOpening(f, { session: "s-q", dir: "/work/one" }, 1000);
  assert.deepEqual(takeOpening(f, "/work/one", 1001 + HANDOFF_FRESH_MS), { kind: "stale", why: "120 s old" });
  assert.equal(m.size, 0, "a stale one is removed");
  m.set(openingName("/work/one"), "{");
  assert.deepEqual(takeOpening(f, "/work/one", 1000), { kind: "stale", why: "not readable" });
  m.set(openingName("/work/one"), JSON.stringify({ v: 1, session: "s-q", dir: "/work/two", at: 1000 }));
  assert.deepEqual(takeOpening(f, "/work/one", 1000), { kind: "stale", why: "for another folder (/work/two)" });
  // the marker never counts as a hand-off, nor the hand-off as a marker
  writeOpening(f, { session: "s-q", dir: "/work/one" }, 1000);
  assert.deepEqual(takeHandoff(f, "/work/one", 1000), { kind: "none" });
});

test("the opening marker carries the opening window's cockpit and chat settings; the new window reads only well-formed ones", () => {
  const { f, m } = mem();
  const settings = { cockpitPath: "/opt/kton/cockpit", chat: { extension: "x.chat", openCommand: "x.chat.open", viewType: "xchat", settleMs: 900 } };
  writeOpening(f, { session: "s-q", dir: "/work/one", settings }, 1000);
  assert.deepEqual(takeOpening(f, "/work/one", 1000), { kind: "fresh", session: "s-q", settings });
  m.set(openingName("/work/one"), JSON.stringify({ v: 1, session: "s-q", dir: "/work/one", at: 1000, settings: { cockpitPath: 7, chat: { extension: "", openCommand: "x.open", viewType: ["v"], settleMs: -1 } } }));
  assert.deepEqual(takeOpening(f, "/work/one", 1000), { kind: "fresh", session: "s-q", settings: { chat: { openCommand: "x.open" } } }, "a wrong type, an empty text or a negative number is left out");
  m.set(openingName("/work/one"), JSON.stringify({ v: 1, session: "s-q", dir: "/work/one", at: 1000, settings: "all" }));
  assert.deepEqual(takeOpening(f, "/work/one", 1000), { kind: "fresh", session: "s-q", settings: {} });
  assert.deepEqual(carriedOf(undefined), {});
});

// a settings section with the package defaults (kton.cockpit.path "cockpit", settleMs 3000, the chat texts ""): get() gives them when nothing is set
const DEFAULTS: Record<string, unknown> = { "cockpit.path": "cockpit", extension: "", openCommand: "", viewType: "", settleMs: 3000 };
const section = (set: Record<string, unknown>) => ({ here: (k: string) => set[k], dflt: (k: string) => (k in set ? set[k] : DEFAULTS[k]) });

test("resolveSettings: nothing set here, the carried values win over the package defaults (the cockpit too) and are named", () => {
  const carried = { cockpitPath: "/opt/kton/cockpit", chat: { openCommand: "x.chat.open", settleMs: 900 } };
  const r = resolveSettings(section({}), section({}), carried);
  assert.equal(r.cockpitPath, "/opt/kton/cockpit", "not the default cockpit on PATH");
  assert.deepEqual(r.chat, { extension: "", open: "x.chat.open", viewType: "", settleMs: 900 });
  assert.deepEqual(r.used, ["kton.cockpit.path /opt/kton/cockpit", "kton.sessions.chat.openCommand x.chat.open", "kton.sessions.chat.settleMs 900"]);
  assert.deepEqual(r.carry, carried, "carried on as they came");
});

test("resolveSettings: a value set here wins and is carried on; nothing set or carried: the package defaults run, and nothing is carried", () => {
  const own = resolveSettings(section({ "cockpit.path": "/usr/bin/cockpit" }), section({ openCommand: "own.open", settleMs: 500 }), { cockpitPath: "/opt/cockpit", chat: { openCommand: "x.open", settleMs: 900, viewType: "xv" } });
  assert.equal(own.cockpitPath, "/usr/bin/cockpit");
  assert.deepEqual(own.chat, { extension: "", open: "own.open", viewType: "xv", settleMs: 500 });
  assert.deepEqual(own.used, ["kton.sessions.chat.viewType xv"]);
  assert.deepEqual(own.carry, { cockpitPath: "/usr/bin/cockpit", chat: { openCommand: "own.open", viewType: "xv", settleMs: 500 } });
  const none = resolveSettings(section({}), section({}), {});
  assert.equal(none.cockpitPath, "cockpit");
  assert.deepEqual(none.chat, { extension: "", open: "", viewType: "", settleMs: 3000 });
  assert.deepEqual(none.used, []);
  assert.deepEqual(none.carry, {}, "a default is never carried");
  const empty = resolveSettings(section({ "cockpit.path": "" }), section({ openCommand: "", settleMs: 0 }), { cockpitPath: "/opt/cockpit", chat: { openCommand: "x.open" } });
  assert.equal(empty.cockpitPath, "/opt/cockpit", "an empty value set here counts as none");
  assert.equal(empty.chat.open, "x.open");
});

test("resolveSettings: a settleMs of 0 or null set here is set (no wait): it wins over a carried one, is not named, and is carried on as 0; a carried 0 wins over the default", () => {
  for (const none of [0, null]) {
    const r = resolveSettings(section({}), section({ settleMs: none }), { chat: { settleMs: 900 } });
    assert.equal(r.chat.settleMs, 0, String(none));
    assert.deepEqual(r.used, [], String(none));
    assert.deepEqual(r.carry, { chat: { settleMs: 0 } }, String(none));
  }
  const from = resolveSettings(section({}), section({}), { chat: { settleMs: 0 } });
  assert.equal(from.chat.settleMs, 0, "not the default 3000");
  assert.deepEqual(from.used, ["kton.sessions.chat.settleMs 0"]);
  const negative = resolveSettings(section({}), section({ settleMs: -5 }), { chat: { settleMs: 900 } });
  assert.equal(negative.chat.settleMs, 900, "a negative number is not a wait: not set");
});

test("settingsReader: the nearest value set, folder before workspace before user, null included; never the package default", () => {
  const at = (i: object | undefined) => settingsReader({ get: () => 3000, inspect: () => i });
  assert.equal(at({ defaultValue: 3000, globalValue: 1, workspaceValue: 2, workspaceFolderValue: 3 }).here("settleMs"), 3);
  assert.equal(at({ defaultValue: 3000, globalValue: 1, workspaceValue: 2 }).here("settleMs"), 2);
  assert.equal(at({ defaultValue: 3000, globalValue: 1 }).here("settleMs"), 1);
  assert.equal(at({ defaultValue: 3000, globalValue: 1, workspaceFolderValue: null }).here("settleMs"), null, "null set in the folder hides the user's value");
  assert.equal(at({ defaultValue: 3000 }).here("settleMs"), undefined);
  assert.equal(at(undefined).here("settleMs"), undefined);
  assert.equal(at({ defaultValue: 3000 }).dflt("settleMs"), 3000);
});

test("WindowSettings: from the opening window through the marker into the new one: its settings are used there, a no-wait too, and a stale marker's are not", async () => {
  const window = (kton: Record<string, unknown>, chat: Record<string, unknown>) => new WindowSettings((name) => section(name === "kton" ? kton : chat));
  const { f } = mem();
  const from = window({ "cockpit.path": "/opt/kton/cockpit" }, { openCommand: "x.chat.open", settleMs: 0 });
  const open = async () => chatWindow({ files: f, settings: from, openFolder: async () => undefined, kill: () => undefined, log: () => undefined, now: () => 5000 }).openWindow("/work/one", "s-q");
  await open();
  const to = window({}, { viewType: "own" });
  assert.equal(to.now().cockpitPath, "cockpit", "before the marker: its own and the defaults");
  assert.equal(to.takeOpening(f, "/work/one", 5000).kind, "fresh");
  assert.equal(to.now().cockpitPath, "/opt/kton/cockpit");
  assert.deepEqual(to.now().chat, { extension: "", open: "x.chat.open", viewType: "own", settleMs: 0 });
  assert.deepEqual(to.carry(), { cockpitPath: "/opt/kton/cockpit", chat: { openCommand: "x.chat.open", viewType: "own", settleMs: 0 } }, "carried on into a window it opens itself");
  assert.equal(to.takeOpening(f, "/work/one", 5000).kind, "none", "the marker is used once");
  assert.equal(to.now().cockpitPath, "/opt/kton/cockpit", "and its settings stay");
  await open();
  const late = window({}, {});
  assert.equal(late.takeOpening(f, "/work/one", 5001 + HANDOFF_FRESH_MS).kind, "stale");
  assert.equal(late.now().cockpitPath, "cockpit");
});

test("the opening window writes the opening marker before it opens the second window; a window that did not open leaves none", async () => {
  const { f, m } = mem();
  const logs: string[] = [];
  let atOpen: string | undefined;
  const cw = chatWindow({ files: f, settings: noSettings, openFolder: async () => void (atOpen = m.get(openingName("/work/one"))), kill: () => undefined, log: (l) => logs.push(l), now: () => 5000 });
  await cw.openWindow("/work/one", "s-q");
  assert.deepEqual(JSON.parse(atOpen ?? "null"), { v: 1, session: "s-q", dir: "/work/one", at: 5000, settings: {} }, "there when the window opens");
  assert.deepEqual(logs, [`session s-q: opening marker for the second window written (chat-handoff/${openingName("/work/one")})`]);
  const failing = chatWindow({ files: f, settings: noSettings, openFolder: () => Promise.reject(new Error("blocked")), kill: () => undefined, log: () => undefined, now: () => 5000 });
  m.clear();
  await assert.rejects(failing.openWindow("/work/one", "s-q"), /blocked/);
  assert.equal(m.size, 0);
});

test("the opening window writes its settings into the marker for the new window", async () => {
  const { f, m } = mem();
  let atOpen: string | undefined;
  const settings = { cockpitPath: "/opt/kton/cockpit", chat: { openCommand: "x.chat.open" } };
  const cw = chatWindow({ files: f, settings: { carry: () => settings }, openFolder: async () => void (atOpen = m.get(openingName("/work/one"))), kill: () => undefined, log: () => undefined, now: () => 5000 });
  await cw.openWindow("/work/one", "s-q");
  assert.deepEqual(JSON.parse(atOpen ?? "null"), { v: 1, session: "s-q", dir: "/work/one", at: 5000, settings });
});

test("the chat's tab types: the setting first, else what the agent extension declares it restores", () => {
  const events = ["onStartupFinished", "onWebviewPanel:xChatPanel", "onWebviewPanel:", 7, "onView:side", "onWebviewPanel:xSecond"];
  assert.deepEqual(chatViewTypes("own", events), ["own"]);
  assert.deepEqual(chatViewTypes("", events), ["xChatPanel", "xSecond"], "an empty type would fit every tab");
  assert.deepEqual(chatViewTypes("", undefined), []);
  assert.deepEqual(chatViewTypes("", "onWebviewPanel:x"), []);
});

test("a chat opened in this window: one of a restored tab that runs already is it, and its end is the close; another window's never is, nor any for a second window", async () => {
  const id = "c0ffee-1234-5678";
  const agent = ["agent", "--resume", id];
  const world = (table: Record<number, string[]>, here: boolean) => {
    let look: (() => void) | undefined;
    let now = 0;
    const parents: Record<number, number> = { 20: 100, 30: 200, 40: 100 };
    const procs: ProcList = { self: 100, pids: () => Object.keys(table).map(Number), argv: (p) => table[p], parent: (p) => parents[p] };
    const ticks: Ticks = { every: (_ms, g) => ((look = g), { stop: () => void (look = undefined) }), now: () => now };
    const cw = chatWindow({ files: mem().f, settings: noSettings, openFolder: async () => undefined, kill: () => undefined, log: () => undefined, now: () => now, procs, ticks });
    const tab = cw.watch(id, here);
    const ends: string[] = [];
    tab.onClosed((e) => ends.push(e.by));
    return { tab, ends, step: (ms = 1000) => ((now += ms), look?.()) };
  };
  // 20: this window's restored tab; 30: another window's
  const t: Record<number, string[]> = { 30: agent, 20: agent };
  const here = world(t, true);
  here.step();
  assert.equal(await here.tab.pid, 20);
  here.step(200_000);
  assert.deepEqual(here.ends, [], "it runs: open, also after the time a start may take");
  delete t[20];
  here.step();
  assert.deepEqual(here.ends, ["process"]);
  // only another window's runs: never taken, the one that starts here is
  const u: Record<number, string[]> = { 30: agent };
  const other = world(u, true);
  other.step();
  u[40] = agent;
  other.step();
  assert.equal(await other.tab.pid, 40);
  // the chat goes to a second window: what runs here already is not it
  const second = world({ 20: agent }, false);
  second.step(200_000);
  assert.equal(await second.tab.pid, undefined);
  assert.deepEqual(second.ends, ["unstarted"]);
});
