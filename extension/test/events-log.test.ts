// The session records' events log: each line appended at once (the host may exit right after), its folder made when missing,
// the file cut to its newer half past the cap, and a log that cannot be written never fails the window.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { eventsLog } from "../src/sessions/events-log.js";
import { activationRecords } from "../src/sessions/record-file.js";

const at = () => new Date("2026-12-16T10:00:00.000Z");

test("events log: a line is in the file when the call returns; the missing folder is made", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-ev-")), "global", "session-records");
  const p = join(dir, "events.log");
  const log = eventsLog(() => p, at);
  log("deactivate entered (workbench set)");
  log("session g6: SIGTERM to group 1946 (ended)");
  assert.deepEqual(readFileSync(p, "utf8").split("\n"), [`2026-12-16T10:00:00.000Z pid ${process.pid} deactivate entered (workbench set)`, `2026-12-16T10:00:00.000Z pid ${process.pid} session g6: SIGTERM to group 1946 (ended)`, ""]);
});

test("events log: past the cap the file keeps its newer half from a line start; nothing written when there is no path or it cannot be written", () => {
  const dir = mkdtempSync(join(tmpdir(), "kton-ev-"));
  const p = join(dir, "events.log");
  writeFileSync(p, Array.from({ length: 100 }, (_x, i) => `old line ${i}`).join("\n") + "\n");
  const log = eventsLog(() => p, at, 500);
  log("new");
  const text = readFileSync(p, "utf8");
  assert.ok(statSync(p).size < 1000);
  assert.ok(!text.includes("old line 0\n") && text.includes("old line 99\n"), "the newer half stays");
  assert.match(text.split("\n")[0] ?? "", /^old line \d+$/, "from a line start");
  assert.ok(text.endsWith(" new\n"));
  eventsLog(() => undefined)("nothing");
  const file = join(dir, "a-file");
  writeFileSync(file, "");
  eventsLog(() => join(file, "under", "events.log"))("never thrown");
});

test("the records folder is made when the first record is written (the storage folder may not exist yet), and the write is traced", () => {
  const base = mkdtempSync(join(tmpdir(), "kton-ev-"));
  const dir = join(base, "global-storage", "session-records");
  const lines: string[] = [];
  const r = activationRecords<{ pid: number }>(() => dir, () => "/w/repo", "attach", "act1", undefined, (l) => void lines.push(l));
  assert.equal(existsSync(dir), false);
  r.set({ g6: { pid: 1946 } });
  assert.deepEqual(r.get(), { g6: { pid: 1946 } });
  assert.match(lines[0] ?? "", /^records attach: written .*attach-[0-9a-f]{16}-act1\.json: g6=1946$/);
  activationRecords<{ pid: number }>(() => dir, () => "/w/repo", "attach", "act2", undefined, (l) => void lines.push(l)).earlier();
  assert.ok(lines.some((l) => /^records attach: read attach-[0-9a-f]{16}-act1\.json: alive \S+: g6=1946$/.test(l)), lines.join("\n"));
  assert.ok(lines.includes(`records attach: 1 from earlier activations in ${dir}`));
});
