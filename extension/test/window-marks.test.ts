// What windows tell each other about conversations (src/sessions/window-marks.ts): the mark of one that lost its connection, and the
// claim of the one that ends a conversation.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { handoffFiles } from "../src/sessions/chat-handoff.js";
import { AWAY_FRESH_MS, AwayMark, claimEnd, MARKS_KEPT_MS, pruneMarks, windowAway } from "../src/sessions/window-marks.js";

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
  pruneMarks(root, now);
  assert.deepEqual(readdirSync(root).sort(), ["0123456789abcdef.json", "ended-4-5.json"]);
  pruneMarks(join(root, "none"), now);
  rmSync(root, { recursive: true });
});
