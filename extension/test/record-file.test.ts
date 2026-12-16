// The terminals' records survive an abrupt host exit and two windows on one folder: one file per kind, folder and activation,
// written synchronously (a temp file renamed over it); a window writes only its own file, reads all of the folder's at a start,
// and changes another's only to drop a record. An empty file is deleted.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { activationRecords, recordPath, windowGone, windowLeft } from "../src/sessions/record-file.js";

type R = { pid: number };

test("records files: each activation writes only its own file, at once, with its heartbeat (also with no records); another window's set never touches it", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-rec-")), "session-records");
  let now = Date.parse("2026-12-16T10:00:00.000Z");
  const one = activationRecords<R>(() => dir, () => "/w/repo", "attach", "act1", undefined, undefined, () => now);
  const two = activationRecords<R>(() => dir, () => "/w/repo", "attach", "act2", undefined, undefined, () => now);
  one.set({ a: { pid: 1946 } });
  assert.deepEqual(JSON.parse(readFileSync(recordPath(dir, "/w/repo", "attach", "act1"), "utf8")), { alive: "2026-12-16T10:00:00.000Z", records: { a: { pid: 1946 } } }, "on disk when set returns");
  two.set({ b: { pid: 6831 } });
  two.set({});
  assert.deepEqual(one.get(), { a: { pid: 1946 } }, "the second window's writes leave the first's file alone");
  assert.deepEqual(JSON.parse(readFileSync(recordPath(dir, "/w/repo", "attach", "act2"), "utf8")).records, {}, "kept with no records: its heartbeat");
  now += 10_000;
  one.beat();
  assert.equal(JSON.parse(readFileSync(recordPath(dir, "/w/repo", "attach", "act1"), "utf8")).alive, "2026-12-16T10:00:10.000Z");
  assert.deepEqual(one.get(), { a: { pid: 1946 } }, "the beat keeps the records");
  one.close();
  assert.deepEqual(JSON.parse(readFileSync(recordPath(dir, "/w/repo", "attach", "act1"), "utf8")), { alive: "2026-12-16T10:00:10.000Z", closing: true, records: { a: { pid: 1946 } } });
  assert.deepEqual(readdirSync(dir).filter((f) => f.endsWith(".tmp")), [], "no temp file left");
});

test("records files: a window is gone when it said closing or its heartbeat is older than 30 s (or missing)", () => {
  const t = Date.parse("2026-12-16T10:00:30.000Z");
  assert.equal(windowGone({ alive: "2026-12-16T10:00:01.000Z" }, t), false, "29 s: alive");
  assert.equal(windowGone({ alive: "2026-12-16T09:59:59.000Z" }, t), true, "31 s: gone");
  assert.equal(windowGone({ alive: "2026-12-16T10:00:30.000Z", closing: true }, t), true, "closing: gone at once");
  assert.equal(windowGone({}, t), true, "a file written before heartbeats");
});

test("records files: a start reads the other activations' records with their heartbeats; a dropped record leaves a live window's file, deletes a closed window's empty one", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-rec-")), "session-records");
  let now = Date.parse("2026-12-16T10:00:00.000Z");
  const at = (a: string) => activationRecords<R>(() => dir, () => "/w/repo", "attach", a, undefined, undefined, () => now);
  at("old1").set({ a: { pid: 1 }, b: { pid: 2 } });
  at("old2").set({ c: { pid: 3 } });
  at("empty").set({});
  activationRecords<R>(() => dir, () => "/w/other", "attach", "x").set({ z: { pid: 9 } });
  activationRecords<R>(() => dir, () => "/w/repo", "tabs", "old1").set({ t: { pid: 8 } });
  writeFileSync(recordPath(dir, "/w/repo", "attach", "legacy"), JSON.stringify({ l: { pid: 5 } }));
  const nowR = at("now");
  nowR.set({ mine: { pid: 4 } });
  const alive = "2026-12-16T10:00:00.000Z";
  assert.deepEqual(nowR.earlier(), [
    { from: "legacy", key: "l", value: { pid: 5 }, alive: undefined },
    { from: "old1", key: "a", value: { pid: 1 }, alive },
    { from: "old1", key: "b", value: { pid: 2 }, alive },
    { from: "old2", key: "c", value: { pid: 3 }, alive },
  ], "its own, another folder's and another kind's are not earlier; a file from before heartbeats has none");
  assert.equal(nowR.dropEarlier("old2", "c"), false, "a live window's file is not rewritten by another window");
  assert.deepEqual(JSON.parse(readFileSync(recordPath(dir, "/w/repo", "attach", "old2"), "utf8")).records, { c: { pid: 3 } }, "its record stays: that window drops its own");
  now += 31_000;
  nowR.dropEarlier("old1", "a");
  nowR.dropEarlier("old1", "b");
  assert.equal(existsSync(recordPath(dir, "/w/repo", "attach", "old1")), false, "a closed window's empty file is deleted");
  nowR.pruneClosed();
  assert.equal(existsSync(recordPath(dir, "/w/repo", "attach", "empty")), false, "closed and empty: pruned");
  assert.equal(existsSync(recordPath(dir, "/w/repo", "attach", "legacy")), true, "a closed window's file with records stays");
  nowR.dropEarlier("now", "mine");
  assert.deepEqual(nowR.get(), { mine: { pid: 4 } }, "its own records are not dropped as earlier");
  const logs: string[] = [];
  const file = join(dir, "..", "a-file");
  writeFileSync(file, "");
  activationRecords<R>(() => join(file, "under"), () => "/w/repo", "attach", "y", (l) => void logs.push(l)).set({ a: { pid: 1 } });
  assert.equal(logs.length, 1, "a write that fails is logged, never thrown");
  assert.deepEqual(activationRecords<R>(() => dir, () => undefined, "attach", "y").get(), {}, "no folder: none");
});

test("records files: a closing window's records may be ended only once its closing write is older than the adoption window (30 s); a silent window's once its heartbeat is stale", () => {
  const t = Date.parse("2026-12-16T10:00:30.000Z");
  assert.equal(windowLeft({ alive: "2026-12-16T10:00:25.000Z", closing: true }, t), false, "closing 5 s ago: a reload may still adopt");
  assert.equal(windowLeft({ alive: "2026-12-16T09:59:59.000Z", closing: true }, t), true, "closing 31 s ago");
  assert.equal(windowLeft({ alive: "2026-12-16T10:00:01.000Z" }, t), false, "a heartbeat 29 s old: alive");
  assert.equal(windowLeft({ alive: "2026-12-16T09:59:59.000Z" }, t), true, "a heartbeat 31 s old: gone");
  assert.equal(windowLeft({ closing: true }, t), true, "closing with no time");
});

test("records files: another window drops a record only from a closed or silent window's file; a live window drops its own gone records on its heartbeat", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-rec-")), "session-records");
  let now = Date.parse("2026-12-16T10:00:00.000Z");
  const at = (a: string) => activationRecords<R>(() => dir, () => "/w/repo", "attach", a, undefined, undefined, () => now);
  const live = at("live");
  const other = at("other");
  live.set({ gone: { pid: 1 }, runs: { pid: 2 } });
  assert.equal(other.dropEarlier("live", "gone"), false);
  // the live window records a fresh terminal: nothing another window did is written over it
  live.set({ ...live.get(), fresh: { pid: 3 } });
  assert.deepEqual(Object.keys(live.get()).sort(), ["fresh", "gone", "runs"]);
  now += 10_000;
  live.beat((_k, v) => v.pid !== 1);
  assert.deepEqual(live.get(), { runs: { pid: 2 }, fresh: { pid: 3 } }, "its heartbeat dropped its own gone record");
  live.close();
  assert.equal(other.dropEarlier("live", "runs"), true, "a closing window's file: dropped");
  assert.deepEqual(live.get(), { fresh: { pid: 3 } });
  const silent = at("silent");
  silent.set({ s: { pid: 4 } });
  now += 31_000;
  assert.equal(other.dropEarlier("silent", "s"), true, "a silent window's (heartbeat 31 s old): dropped");
  assert.equal(existsSync(recordPath(dir, "/w/repo", "attach", "silent")), false, "and its empty file deleted");
});
