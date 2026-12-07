// Home's rows for installed packages that are not admitted: other versions stay installed under the same name, and a
// tree id may be registered only once (VS Code shows "Element with id … is already registered" on every load).
import { test } from "node:test";
import assert from "node:assert/strict";
import { notAdmittedRows } from "../src/composition/area.js";

test("not admitted: one row per name, with the number of installed versions when there are several; ids are unique", () => {
  const rows = notAdmittedRows(["threads", "gamma", "threads", "threads"]);
  assert.deepEqual(rows.map((r) => r.id), ["na:threads", "na:gamma"]);
  assert.equal(new Set(rows.map((r) => r.id)).size, rows.length, "no id twice");
  assert.deepEqual(rows.map((r) => r.description), ["installed, not admitted · 3 versions", "installed, not admitted"]);
  assert.deepEqual(notAdmittedRows([]), []);
});

test("a name that is also an admitted package: its not-admitted versions are other versions (older or newer: the shell can't tell), and the row says so", () => {
  const rows = notAdmittedRows(["threads", "threads", "threads", "gamma", "alpha"], ["threads", "alpha"]);
  assert.deepEqual(rows.map((r) => [r.label, r.description]), [
    ["threads", "3 other versions installed, not admitted"],
    ["gamma", "installed, not admitted"],
    ["alpha", "another version installed, not admitted"],
  ]);
  assert.deepEqual(notAdmittedRows(["gamma"], ["threads"]).map((r) => r.description), ["installed, not admitted"], "a name no admitted package has: as before");
});
