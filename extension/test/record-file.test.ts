// The terminals' records survive an abrupt host exit: written synchronously (a temp file renamed over the file) the moment they
// change, one file per window folder under the extension's storage.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileRecords, recordPath } from "../src/sessions/record-file.js";

test("records file: a set is on disk when it returns (no await), by rename; a get reads the file; one file per folder and kind", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-rec-")), "session-records");
  const p = recordPath(dir, "/w/repo", "attach");
  assert.notEqual(p, recordPath(dir, "/w/other", "attach"));
  assert.notEqual(p, recordPath(dir, "/w/repo", "tabs"));
  const r = fileRecords<Record<string, { pid: number }>>(() => p);
  assert.deepEqual(r.get(), {}, "no file yet: none");
  r.set({ a: { pid: 42 } });
  assert.deepEqual(JSON.parse(readFileSync(p, "utf8")), { a: { pid: 42 } }, "on disk at once");
  assert.deepEqual(readdirSync(dir).filter((f) => f.endsWith(".tmp")), [], "no temp file left");
  writeFileSync(p, JSON.stringify({ b: { pid: 7 } }));
  assert.deepEqual(r.get(), { b: { pid: 7 } }, "read from the file each time (another activation wrote it)");
  writeFileSync(p, "not json");
  assert.deepEqual(r.get(), {});
  const logs: string[] = [];
  const file = join(dir, "..", "a-file");
  writeFileSync(file, "");
  fileRecords(() => join(file, "under", "x.json"), (l) => void logs.push(l)).set({});
  assert.equal(logs.length, 1, "a write that fails is logged, never thrown");
  assert.deepEqual(fileRecords(() => undefined).get(), {}, "no folder: none");
});
