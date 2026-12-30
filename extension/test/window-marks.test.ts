// What windows tell each other about conversations (src/sessions/window-marks.ts): the mark of one that lost its connection, and the
// claim of the one that ends a conversation.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { handoffFiles } from "../src/sessions/chat-handoff.js";
import { AWAY_FRESH_MS, AwayMark, claimEnd, endedChat, EndedChats, endedText, MARKS_KEPT_MS, pruneMarks, tabToClose, tellEnded, windowAway } from "../src/sessions/window-marks.js";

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
  let chats: Array<{ pid: number; start: string | undefined }> = [{ pid: 30, start: "5" }, { pid: 31, start: "5" }, { pid: 32, start: "5" }, { pid: 33, start: undefined }];
  const told: unknown[] = [];
  let closes = 0;
  const at: number[] = [];
  const c = new EndedChats({ chats: () => chats, ended: (pid, start) => endedChat(files, pid, start), closes: () => closes, tell: (e, n) => void (told.push(e), at.push(n)) });
  c.look(true);
  assert.deepEqual(told, []);
  claimEnd(root, 30, "5", { session: "lane-a", to: "window" });
  claimEnd(root, 31, "5");
  c.look(true);
  assert.deepEqual(told, [], "it still runs");
  chats = [{ pid: 32, start: "5" }, { pid: 30, start: "6" }];
  closes = 2;
  c.look(false);
  assert.deepEqual(told, [], "nobody is there to read it");
  c.look(true);
  c.look(true);
  assert.deepEqual(told, [{ session: "lane-a", to: "window" }]);
  assert.deepEqual(at, [0], "the tabs closed until it was last seen running, not since");
  // started and ended while the window did not answer
  chats = [{ pid: 40, start: "7" }];
  c.look(false);
  chats = [];
  claimEnd(root, 40, "7", { session: "lane-b", to: "terminal" });
  c.look(false);
  c.look(true);
  assert.deepEqual(told.slice(1), [{ session: "lane-b", to: "terminal" }]);
  for (const [n, text] of [["50", "{"], ["51", "null"], ["52", '{"session":"x","to":"y"}']] as const) writeFileSync(join(root, `ended-${n}-1.json`), text);
  for (const pid of [50, 51, 52, 53]) assert.equal(endedChat(files, pid, "1"), undefined);
  rmSync(root, { recursive: true });
});

test("the words in the old window, and the tab its button closes: the one that was the only chat tab when the message came, never another", () => {
  assert.equal(endedText({ session: "lane-a", to: "window" }), "This tab of lane-a is no longer live: the conversation was opened in another window. What you send here does not arrive. Copy any text you still need, then close the tab.");
  assert.equal(endedText({ session: "lane-a", to: "terminal" }), "This tab of lane-a is no longer live: the conversation went back to its terminal. What you send here does not arrive. Copy any text you still need, then close the tab.");
  assert.equal(tabToClose("old", ["old"], false), "old");
  assert.equal(tabToClose("old", ["new", "old"], false), "old", "another chat opened since");
  assert.equal(tabToClose("old", ["old again"], false), "old again", "the same tab under a new object");
  assert.equal(tabToClose("old", ["new"], true), undefined, "the old one was closed and another chat opened");
  assert.equal(tabToClose("old", ["new", "old again"], false), undefined, "it cannot be told");
  assert.equal(tabToClose("old", [], true), undefined);
});

test("the message in the old window: one chat tab, its button closes that tab; several, none is closed; gone meanwhile, none is closed", async () => {
  const run = async (chats: string[], answer: string | undefined, meanwhile: (closed: () => void) => string[] = () => chats, before = 0) => {
    const got = { asked: [] as string[], closed: [] as string[], logs: 0 };
    let now = chats;
    let closes = 3 + before;
    await tellEnded<string>({ session: "lane-a", to: "window" }, 3, {
      chats: () => now,
      closes: () => closes,
      ask: async (text, button) => (assert.match(text, /^This tab of lane-a is no longer live/), got.asked.push(button), (now = meanwhile(() => closes++)), answer),
      close: async (t) => void got.closed.push(t),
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
});
