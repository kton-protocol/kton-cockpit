// The terminals' records survive an abrupt host exit and two windows on one folder: one file per kind, folder and activation,
// written synchronously (a temp file renamed over it); a window writes only its own file, reads all of the folder's at a start,
// and changes another's only to drop a record. An empty file is deleted.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { activationRecords, recordPath } from "../src/sessions/record-file.js";

type R = { pid: number };

test("records files: each activation writes only its own file, at once; another window's set never touches it; an empty file is deleted", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-rec-")), "session-records");
  const one = activationRecords<R>(() => dir, () => "/w/repo", "attach", "act1");
  const two = activationRecords<R>(() => dir, () => "/w/repo", "attach", "act2");
  one.set({ a: { pid: 1946 } });
  assert.deepEqual(JSON.parse(readFileSync(recordPath(dir, "/w/repo", "attach", "act1"), "utf8")), { a: { pid: 1946 } }, "on disk when set returns");
  two.set({});
  two.set({ b: { pid: 6831 } });
  two.set({});
  assert.deepEqual(one.get(), { a: { pid: 1946 } }, "the second window's writes leave the first's file alone");
  assert.equal(existsSync(recordPath(dir, "/w/repo", "attach", "act2")), false, "an empty file is deleted");
  assert.deepEqual(readdirSync(dir).filter((f) => f.endsWith(".tmp")), [], "no temp file left");
});

test("records files: a start reads the other activations' records of its folder and kind; it drops one from another's file, which goes when empty", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-rec-")), "session-records");
  const old1 = activationRecords<R>(() => dir, () => "/w/repo", "attach", "old1");
  const old2 = activationRecords<R>(() => dir, () => "/w/repo", "attach", "old2");
  old1.set({ a: { pid: 1 }, b: { pid: 2 } });
  old2.set({ c: { pid: 3 } });
  activationRecords<R>(() => dir, () => "/w/other", "attach", "x").set({ z: { pid: 9 } });
  activationRecords<R>(() => dir, () => "/w/repo", "tabs", "old1").set({ t: { pid: 8 } });
  const now = activationRecords<R>(() => dir, () => "/w/repo", "attach", "now");
  now.set({ mine: { pid: 4 } });
  assert.deepEqual(now.earlier(), [{ from: "old1", key: "a", value: { pid: 1 } }, { from: "old1", key: "b", value: { pid: 2 } }, { from: "old2", key: "c", value: { pid: 3 } }], "its own, another folder's and another kind's are not earlier");
  now.dropEarlier("old2", "c");
  assert.equal(existsSync(recordPath(dir, "/w/repo", "attach", "old2")), false, "empty: deleted");
  now.dropEarlier("old1", "a");
  assert.deepEqual(old1.get(), { b: { pid: 2 } });
  now.dropEarlier("now", "mine");
  assert.deepEqual(now.get(), { mine: { pid: 4 } }, "its own records are not dropped as earlier");
  const logs: string[] = [];
  const file = join(dir, "..", "a-file");
  writeFileSync(file, "");
  activationRecords<R>(() => join(file, "under"), () => "/w/repo", "attach", "y", (l) => void logs.push(l)).set({ a: { pid: 1 } });
  assert.equal(logs.length, 1, "a write that fails is logged, never thrown");
  assert.deepEqual(activationRecords<R>(() => dir, () => undefined, "attach", "y").get(), {}, "no folder: none");
});
