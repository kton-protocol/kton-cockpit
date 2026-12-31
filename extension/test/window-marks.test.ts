// What windows tell each other about conversations (src/sessions/window-marks.ts): the mark of one that lost its connection, and the
// claim of the one that ends a conversation.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { handoffFiles } from "../src/sessions/chat-handoff.js";
import { AWAY_FRESH_MS, AwayMark, claimEnd, endedChat, EndedChats, EndedGuard, endedHereText, endedText, endsAtStart, liveAgainText, OPENS_ELSEWHERE_MS, type KeptEnds, type RanHere, MARKS_KEPT_MS, pruneMarks, tabToClose, tellEnded, WAITS_EVERY_MS, WaitsForMessage, windowAway, windowWaits } from "../src/sessions/window-marks.js";

const folder = (): string => mkdtempSync(join(tmpdir(), "marks-"));

test("a window that does not answer leaves a mark for its conversations while that lasts; an old mark, or one of an earlier process with its number, says nothing", () => {
  const root = folder();
  const files = handoffFiles(root);
  let t = 1_000_000;
  // the chat 30 runs under a helper 20 of the window's process 10; 40 runs in another window
  const parents: Record<number, number> = { 30: 20, 20: 10, 10: 1, 40: 11, 11: 1 };
  const starts: Record<number, string> = { 10: "77", 11: "78" };
  const procs = { parent: (p: number) => parents[p], start: (p: number) => starts[p] };
  const away = (pid: number) => windowAway(files, pid, procs, t);
  const m = new AwayMark(files, 10, "77", () => t);
  m.tell(true);
  assert.deepEqual(readdirSync(root), [], "an answer alone writes nothing");
  assert.equal(away(30), false);
  m.tell(false);
  assert.equal(away(30), true);
  assert.equal(away(40), false, "the other window's");
  t += AWAY_FRESH_MS;
  assert.equal(away(30), true);
  t += 1;
  assert.equal(away(30), false, "not written again: its process is gone or hangs");
  m.tell(false);
  assert.equal(away(30), true);
  starts[10] = "99";
  assert.equal(away(30), false, "a later process with the number");
  starts[10] = "77";
  m.tell(true);
  assert.equal(away(30), false);
  assert.deepEqual(readdirSync(root), []);
  writeFileSync(join(root, "window-10.away.json"), "{");
  assert.equal(away(30), false, "not readable");
  new AwayMark(files, 12, undefined, () => t).tell(false);
  assert.ok(!existsSync(join(root, "window-12.away.json")), "a process without a start time leaves none");
  rmSync(root, { recursive: true });
});

test("the end of a conversation is claimed by one window; without a start time, or with a folder that cannot be written, every window may", () => {
  const root = join(folder(), "new");
  assert.equal(claimEnd(root, 30, "5"), true);
  assert.equal(claimEnd(root, 30, "5"), false);
  assert.equal(claimEnd(root, 30, "6"), true, "a later process with the number");
  assert.equal(claimEnd(root, 31, undefined), true);
  assert.equal(claimEnd(root, 31, undefined), true);
  const file = join(root, "a-file");
  writeFileSync(file, "");
  assert.equal(claimEnd(join(file, "x"), 30, "5"), true, "handed back twice rather than never");
  rmSync(root, { recursive: true });
});

test("marks and claims older than a day go at a window's start; the hand-offs beside them stay", () => {
  const root = folder();
  const now = Date.now();
  for (const n of ["window-1.away.json", "ended-2-3.json", "ended-4-5.json", "0123456789abcdef.json"]) writeFileSync(join(root, n), "{}");
  const old = (now - MARKS_KEPT_MS - 60_000) / 1000;
  for (const n of ["window-1.away.json", "ended-2-3.json", "0123456789abcdef.json"]) utimesSync(join(root, n), old, old);
  utimesSync(join(root, "ended-4-5.json"), (now - 3600_000) / 1000, (now - 3600_000) / 1000);
  pruneMarks(root, now);
  assert.deepEqual(readdirSync(root).sort(), ["0123456789abcdef.json", "ended-4-5.json"]);
  pruneMarks(join(root, "none"), now);
  rmSync(root, { recursive: true });
});

test("a window whose conversation another one ended tells its person once, when it answers again; one that ended by itself is not told", () => {
  const root = folder();
  const files = handoffFiles(root);
  let chats: Array<{ pid: number; start: string | undefined; id: string | undefined }> = [{ pid: 30, start: "5", id: "c-30" }, { pid: 31, start: "5", id: "c-31" }, { pid: 32, start: "5", id: "c-32" }, { pid: 33, start: undefined, id: undefined }];
  const told: unknown[] = [];
  let closes = 0;
  const at: number[] = [];
  const ids: unknown[] = [];
  const c = new EndedChats({ chats: () => chats, ended: (pid, start) => endedChat(files, pid, start), closes: () => closes, tell: (e, n, id) => void (told.push(e), at.push(n), ids.push(id)), store: { get: () => ({}), set: () => undefined } });
  c.look(true);
  assert.deepEqual(told, []);
  claimEnd(root, 30, "5", { session: "lane-a", to: "window" }, 0);
  claimEnd(root, 31, "5");
  c.look(true);
  assert.deepEqual(told, [], "it still runs");
  chats = [{ pid: 32, start: "5", id: "c-32" }, { pid: 30, start: "6", id: "c-30" }];
  closes = 2;
  c.look(false);
  assert.deepEqual(told, [], "nobody is there to read it");
  c.look(true);
  c.look(true);
  assert.deepEqual(told, [{ session: "lane-a", to: "window", at: 0 }]);
  assert.deepEqual(ids, ["c-30"]);
  assert.deepEqual(at, [-1], "another conversation runs here: the only tab may be its own, none is closed");
  // started and ended while the window did not answer
  chats = [{ pid: 40, start: "7", id: "c-40" }];
  c.look(false);
  chats = [];
  claimEnd(root, 40, "7", { session: "lane-b", to: "terminal" }, 0);
  c.look(false);
  c.look(true);
  assert.deepEqual(told.slice(1), [{ session: "lane-b", to: "terminal", at: 0 }]);
  // the only one here, started again by its restored tab: it is no other conversation
  chats = [{ pid: 60, start: "8", id: "c-60" }];
  closes = 4;
  c.look(true);
  claimEnd(root, 60, "8", { session: "lane-c", to: "window" }, 0);
  chats = [{ pid: 61, start: "9", id: "c-60" }];
  closes = 5;
  c.look(true);
  assert.deepEqual(at.slice(2), [4], "the tabs closed until it was last seen running, not since");
  for (const [n, text] of [["50", "{"], ["51", "null"], ["52", '{"session":"x","to":"y"}']] as const) writeFileSync(join(root, `ended-${n}-1.json`), text);
  for (const pid of [50, 51, 52, 53]) assert.equal(endedChat(files, pid, "1"), undefined);
  rmSync(root, { recursive: true });
});

test("a chat that starts an ended conversation again in the old window is ended, one signal each, and its person is told again; one opened here again is wanted", () => {
  const e = { session: "lane-a", to: "window" } as const;
  let own: Record<string, number[]> = {};
  let tick: (() => void) | undefined;
  const did: string[] = [];
  const g = new EndedGuard({ own: (id) => own[id] ?? [], elsewhere: () => false, end: (pid, id) => void did.push(`end ${pid} ${id}`), again: (x, n) => void did.push(`tell ${x.session} ${n}`), every: (f) => ((tick = f), { stop: () => void (tick = undefined) }), log: () => undefined, store: { get: () => ({}), set: () => undefined }, now: () => 0 });
  own = { c0ffee: [5], live: [6] };
  g.watch("c0ffee", e, 3);
  assert.deepEqual(did, ["end 5 c0ffee", "tell lane-a 3"], "one that started before the message, at once; the other conversation runs on");
  tick?.();
  assert.equal(did.length, 2, "it takes a moment to end");
  own = { live: [6] };
  tick?.();
  own = { c0ffee: [5], live: [6] };
  tick?.();
  assert.equal(did.length, 4, "a later process, its number used again");
  g.wanted("live");
  assert.ok(tick, "still looked for");
  assert.deepEqual([g.watches(), g.watches("lane-a"), g.watches("lane-b")], [true, true, false]);
  own = {};
  g.wanted("c0ffee");
  assert.deepEqual([g.watches(), g.watches("lane-a")], [false, false]);
  assert.equal(tick, undefined, "nothing to look for");
  g.watch("c0ffee", e, 3);
  assert.ok(tick);
});

test("an ended conversation that runs nowhere else any more may go on in the old window, also when its session starts again later; one that is just being opened elsewhere may not", () => {
  let now = 0;
  let elsewhere = false;
  let own = [5];
  let tick = (): void => undefined;
  const did: number[] = [];
  const g = new EndedGuard({ own: () => own, elsewhere: () => elsewhere, end: (pid) => void did.push(pid), again: () => undefined, every: (f) => ((tick = f), { stop: () => undefined }), log: () => undefined, store: { get: () => ({}), set: () => undefined }, now: () => now });
  g.watch("c0ffee", { session: "lane-a", to: "window" }, 0);
  assert.deepEqual(did, [5], "its new window is still starting");
  own = [6];
  now = OPENS_ELSEWHERE_MS;
  tick();
  assert.deepEqual(did, [5, 6]);
  own = [7];
  now += 1;
  tick();
  elsewhere = true;
  tick();
  assert.deepEqual(did, [5, 6], "left alone for good: it may be at work");
  own = [7, 8];
  tick();
  assert.deepEqual(did, [5, 6, 8]);
});

test("an end that a window hears of hours later is as old as its claim: a chat that runs nowhere else goes on", () => {
  for (const [ago, left] of [[OPENS_ELSEWHERE_MS, false], [5 * 3600_000, true]] as const) {
    const root = folder();
    const now = 10 * 3600_000;
    claimEnd(root, 700, "5", { session: "lane-a", to: "terminal" }, now - ago);
    let kept: KeptEnds = {};
    const did: number[] = [];
    const chats = new EndedChats({ chats: () => [], ended: (pid, st) => endedChat(handoffFiles(root), pid, st), closes: () => 0, tell: () => undefined, store: { get: () => ({ c0ffee: { pid: 700, start: "5" } }), set: () => undefined } });
    const guard = new EndedGuard({ own: () => [900], elsewhere: () => false, end: (pid) => void did.push(pid), again: () => undefined, every: () => ({ stop: () => undefined }), log: () => undefined, store: { get: () => kept, set: (v) => void (kept = v) }, now: () => now });
    endsAtStart(chats, guard, () => undefined)(undefined);
    assert.deepEqual(did, left ? [] : [900]);
    assert.equal(kept["c0ffee"]?.at, now - ago);
  }
});

test("a new window on the folder finds what the old one there remembers: the chat its restored tab starts is the conversation it was opened for, and is left alone", () => {
  // the old window ran 700, which the first window ended to open the session anew; `told`: it still heard that before it was closed
  for (const told of [false, true]) for (const opened of ["lane-a", "lane-b", undefined]) {
    const root = folder();
    claimEnd(root, 700, "5", { session: "lane-a", to: "window" }, 0);
    let ran: RanHere = told ? {} : { c0ffee: { pid: 700, start: "5" } };
    let kept: KeptEnds = told ? { c0ffee: { session: "lane-a", to: "window", at: 0 } } : {};
    let tick = (): void => undefined;
    const did: string[] = [];
    const chats = new EndedChats({ chats: () => [{ pid: 900, start: "9", id: "c0ffee" }], ended: (pid, st) => endedChat(handoffFiles(root), pid, st), closes: () => 0, tell: () => assert.fail(), store: { get: () => ran, set: (v) => void (ran = v) } });
    const guard = new EndedGuard({ own: (id) => (id === "c0ffee" ? [900] : []), elsewhere: () => true, end: (pid) => void did.push(`end ${pid}`), again: (e) => void did.push(`tell ${e.session}`), every: (f) => ((tick = f), { stop: () => undefined }), log: () => undefined, store: { get: () => kept, set: (v) => void (kept = v) }, now: () => 1000 });
    const known = endsAtStart(chats, guard, () => chats.look(true));
    assert.deepEqual(ran, { c0ffee: { pid: 900, start: "9" } });
    assert.deepEqual(did, [], "the window does not know yet what it was opened for");
    known(opened);
    tick();
    assert.deepEqual(did, opened === "lane-a" ? [] : ["end 900", "tell lane-a"]);
    assert.deepEqual(Object.keys(kept), opened === "lane-a" ? [] : ["c0ffee"]);
  }
});

test("a window that was never told, its extensions cut off for good: loaded again, it knows which chat of its own another window ended", () => {
  const files = handoffFiles(folder());
  const root = folder();
  let ran: RanHere = {};
  let sets = 0;
  let chats = [{ pid: 30, start: "5", id: "c0ffee" }, { pid: 31, start: "6", id: "live" }];
  const start = (from = files) => new EndedChats({ chats: () => chats, ended: (pid, st) => endedChat(from, pid, st), closes: () => 0, tell: () => undefined, store: { get: () => ran, set: (v) => (sets++, void (ran = v)) } });
  const c = start();
  c.look(true);
  c.look(true);
  assert.equal(sets, 1, "written when it changes");
  const both = chats;
  chats = both.slice(0, 1);
  c.look(true);
  assert.deepEqual(Object.keys(ran), ["c0ffee"], "one that ended goes at once");
  chats = both;
  c.look(true);
  chats = [];
  c.look(false);
  assert.equal(Object.keys(ran).length, 2, "nothing is written while the window does not answer");
  assert.deepEqual(start().restore(), [], "nobody ended one");
  claimEnd(root, 30, "5", { session: "lane-a", to: "window" }, 0);
  const again = start(handoffFiles(root));
  assert.deepEqual(again.restore(), [{ id: "c0ffee", e: { session: "lane-a", to: "window", at: 0 } }]);
  again.look(true);
  assert.deepEqual(ran, {});
});

test("an old window that is loaded again still ends the chat its restored tab starts; not after a day, nor once the conversation was opened here again", () => {
  let kept: KeptEnds = {};
  let now = 1000;
  const start = () => {
    const did: string[] = [];
    const g = new EndedGuard({ own: () => [5], elsewhere: () => true, end: (pid, id) => void did.push(`end ${pid} ${id}`), again: (e, n) => void did.push(`tell ${e.session} ${e.to} ${n}`), every: () => ({ stop: () => undefined }), log: () => undefined, store: { get: () => kept, set: (v) => void (kept = v) }, now: () => now });
    g.restore([], undefined);
    return { g, did };
  };
  const first = start();
  assert.deepEqual(first.did, []);
  first.g.watch("c0ffee", { session: "lane-a", to: "terminal" }, 3);
  now += MARKS_KEPT_MS;
  assert.deepEqual(start().did, ["end 5 c0ffee", "tell lane-a terminal -1"]);
  first.g.restore([{ id: "c0ffee", e: { session: "lane-a", to: "terminal" } }], undefined);
  now += 1;
  assert.deepEqual(start().did, [], "a reload does not make it younger");
  assert.deepEqual(kept, {});
  first.g.watch("c0ffee", { session: "lane-a", to: "terminal" }, 3);
  start().g.wanted("c0ffee");
  assert.deepEqual(kept, {});
  assert.deepEqual(start().did, []);
});

test("a window that shows a conversation opened there again says so while its tab is there, it answers, and no message started it", () => {
  const root = folder();
  const files = handoffFiles(root);
  let now = 1_000_000;
  let there = true;
  let over = false;
  let writes = 0;
  let closes = 1;
  const w = new WaitsForMessage({ files: { ...files, write: (n, t) => (writes++, files.write(n, t)) }, now: () => now, over: () => over, closes: () => closes, there: () => there });
  const waits = () => windowWaits(files, "c0ffee", now);
  w.look();
  assert.equal(waits(), false);
  w.start("c0ffee", closes);
  assert.equal(waits(), true);
  assert.equal(windowWaits(files, "other", now), false);
  now += WAITS_EVERY_MS - 1;
  w.look();
  assert.equal(writes, 1);
  now += 1;
  w.look();
  assert.equal(writes, 2);
  there = false;
  now += AWAY_FRESH_MS;
  w.look();
  assert.equal(waits(), true);
  now += 1;
  w.look();
  assert.equal(waits(), false, "nobody is there");
  there = true;
  w.look();
  assert.equal(waits(), true);
  over = true;
  w.look();
  assert.deepEqual(readdirSync(root), []);
  over = false;
  w.look();
  assert.deepEqual(readdirSync(root), [], "over for good");
  w.start("c0ffee", closes);
  closes++;
  w.look();
  assert.deepEqual(readdirSync(root), [], "a chat tab was closed, maybe its own, and another one is there still");
  w.start("c0ffee", closes - 1);
  assert.deepEqual(readdirSync(root), [], "closed before the wait began");
  w.start("c0ffee", closes);
  utimesSync(join(root, readdirSync(root)[0] as string), new Date(0), new Date(0));
  pruneMarks(root, now + MARKS_KEPT_MS * 1000);
  assert.deepEqual(readdirSync(root), []);
  assert.equal(liveAgainText("lane-a"), "lane-a is live here again. Send a message to go on.");
});

test("the words in the old window, and the tab its button closes: the one that was the only chat tab when the message came, never another", () => {
  assert.equal(endedText("lane-a"), "This tab of lane-a is no longer live: its conversation runs in another window or in its terminal. Go on there. A message sent here may be missing there. Copy any text you still need, then close this tab.");
  assert.equal(tabToClose("old", ["old"], false), "old");
  assert.equal(tabToClose("old", ["new", "old"], false), "old", "another chat opened since");
  assert.equal(tabToClose("old", ["old again"], false), "old again", "the same tab under a new object");
  assert.equal(tabToClose("old", ["new"], true), undefined, "the old one was closed and another chat opened");
  assert.equal(tabToClose("old", ["new", "old again"], false), undefined, "it cannot be told");
  assert.equal(tabToClose("old", [], true), undefined);
});

test("the message in the old window: one chat tab, its button closes that tab; several, none is closed; gone meanwhile, none is closed", async () => {
  let live = false;
  const run = async (chats: string[], answer: string | undefined, meanwhile: (closed: () => void) => string[] = () => chats, before = 0) => {
    const got = { asked: [] as string[], closed: [] as string[], logs: 0 };
    let now = chats;
    let closes = 3 + before;
    await tellEnded<string>({ session: "lane-a", to: "window" }, 3, {
      chats: () => now,
      closes: () => closes,
      ask: async (text, button) => (assert.equal(text, button === "OK" ? endedHereText("lane-a") : endedText("lane-a")), got.asked.push(button), (now = meanwhile(() => closes++)), answer),
      close: async (t) => void got.closed.push(t),
      live: () => live,
      standing: new Map(),
      hide: async () => assert.fail("nothing stands"),
      log: () => void got.logs++,
    });
    return [got.asked, got.closed];
  };
  assert.deepEqual(await run(["old"], "Close this tab"), [["Close this tab"], ["old"]]);
  assert.deepEqual(await run(["old"], undefined), [["Close this tab"], []], "closed with its cross");
  assert.deepEqual(await run(["old", "live"], "OK"), [["OK"], []], "several chat tabs: none is closed");
  assert.deepEqual(await run(["old"], "Close this tab", (closed) => (closed(), ["live"])), [["Close this tab"], []], "the person closed it and opened another chat");
  assert.deepEqual(await run(["live"], "OK", undefined, 1), [["OK"], []], "the old tab was closed while the window was cut off: the one left is another");
  assert.deepEqual(await run([], "OK"), [[], []], "no chat tab: nothing is said");
  live = true;
  assert.deepEqual(await run(["old"], "Close this tab"), [["Close this tab"], []], "it was opened here again while the message was there");
});

test("the text about this tab still stands when the window is not sure any more: it goes to the bell before the one about the window comes", async () => {
  const did: string[] = [];
  const standing = new Map<string, object>();
  const answers: Array<(x: string | undefined) => void> = [];
  let closes = 0;
  const tell = (session: string) =>
    tellEnded<string>({ session, to: "terminal" }, 0, {
      chats: () => ["tab"],
      closes: () => closes,
      ask: (text) => (did.push(text === endedText(session) ? `tab ${session}` : text === endedHereText(session) ? `window ${session}` : text), new Promise((r) => answers.push(r))),
      close: async () => void did.push("close"),
      standing,
      hide: async () => void did.push("hide"),
      log: () => undefined,
    });
  const settle = () => new Promise((r) => setImmediate(r));
  void tell("lane-a");
  closes++;
  void tell("lane-b");
  await settle();
  assert.deepEqual(did.splice(0), ["tab lane-a", "window lane-b"], "another session's says nothing of it");
  void tell("lane-a");
  await settle();
  assert.deepEqual(did.splice(0), ["hide", "window lane-a"]);
  void tell("lane-a");
  await settle();
  assert.deepEqual(did.splice(0), ["window lane-a"], "the same text: VS Code puts it in its place");
  closes = 0;
  void tell("lane-a");
  await settle();
  answers.at(-1)?.(undefined);
  await settle();
  closes++;
  void tell("lane-a");
  await settle();
  assert.deepEqual(did, ["tab lane-a", "window lane-a"], "answered: it does not stand any more");
  assert.equal(endedHereText("lane-a"), "lane-a is no longer live in this window: its conversation runs in another window or in its terminal. Go on there. If its tab is still open here, a message sent in it may be missing there: copy any text you still need, then close that tab.");
});

test("said again before it was answered: VS Code closes the older message, and the newer one still counts as standing", async () => {
  const did: string[] = [];
  const standing = new Map<string, object>();
  let closes = 0;
  let older: (() => void) | undefined;
  const tell = async () => {
    void tellEnded<string>({ session: "lane-a", to: "terminal" }, 0, {
      chats: () => ["tab"],
      closes: () => closes,
      ask: (text) => new Promise((r) => (did.push(text === endedText("lane-a") ? "tab" : "window"), text === endedText("lane-a") && (older?.(), (older = () => r(undefined))))),
      close: async () => assert.fail("closed"),
      standing,
      hide: async () => void did.push("hide"),
      log: () => undefined,
    });
    await new Promise((r) => setImmediate(r));
  };
  await tell();
  await tell();
  closes++;
  await tell();
  assert.deepEqual(did, ["tab", "tab", "hide", "window"]);
});
