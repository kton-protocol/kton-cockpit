// What windows tell each other about conversations (src/sessions/window-marks.ts): the mark of one that lost its connection, and the
// claim of the one that ends a conversation.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { handoffFiles } from "../src/sessions/chat-handoff.js";
import { AWAY_FRESH_MS, AwayMark, claimEnd, endedChat, EndedChats, endedText, MARKS_KEPT_MS, pruneMarks, tabToClose, windowAway } from "../src/sessions/window-marks.js";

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
  const c = new EndedChats({ chats: () => chats, ended: (pid, start) => endedChat(files, pid, start), tell: (e) => void told.push(e) });
  c.look(true);
  assert.deepEqual(told, []);
  claimEnd(root, 30, "5", { session: "lane-a", to: "window" });
  claimEnd(root, 31, "5");
  c.look(true);
  assert.deepEqual(told, [], "it still runs");
  chats = [{ pid: 32, start: "5" }, { pid: 30, start: "6" }];
  c.look(false);
  assert.deepEqual(told, [], "nobody is there to read it");
  c.look(true);
  c.look(true);
  assert.deepEqual(told, [{ session: "lane-a", to: "window" }]);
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

test("the words in the old window, and the tab its button closes: the only chat tab, or of several the one in front", () => {
  assert.equal(endedText({ session: "lane-a", to: "window" }), "This tab of lane-a is no longer live: the conversation was opened in another window. Do not send anything here. Copy any unsent text, then close the tab.");
  assert.equal(endedText({ session: "lane-a", to: "terminal" }), "This tab of lane-a is no longer live: the conversation went back to its terminal. Do not send anything here. Copy any unsent text, then close the tab.");
  assert.equal(tabToClose(["a"], "file"), "a");
  assert.equal(tabToClose(["a", "b"], "b"), "b");
  assert.equal(tabToClose(["a", "b"], "file"), undefined);
  assert.equal(tabToClose([], "file"), undefined);
});
