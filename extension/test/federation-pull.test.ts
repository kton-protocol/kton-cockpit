// What `cockpit federation pull` prints, read (src/transport/pull.ts), and the command line transport's use of it: the exit code is non-zero when one source failed
// though the others were pulled, so the lines are the result.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { firstClause, parsePull } from "../src/transport/pull.js";
import { CliTransport } from "../src/transport/cli.js";

test("parsePull: a good pull names every source, and the ones that moved", () => {
  const r = parsePull("user-a       up to date\nuser-b       now at 7ecb0b1a37d5 (was 324f81fdfa0f)\n", "");
  assert.deepEqual(r.ok, ["user-a", "user-b"]);
  assert.deepEqual(r.changed, ["user-b"]);
  assert.deepEqual(r.failed, []);
});

test("parsePull: a source that failed is named on stderr with its whole reason (git's lines); the others are still read", () => {
  const stderr = "cockpit: source user-b: git fetch: fatal: '/x/nope.git' does not appear to be a git repository\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n";
  const r = parsePull("user-a       now at abc (was def)\n", stderr);
  assert.deepEqual(r.ok, ["user-a"]);
  assert.deepEqual(r.changed, ["user-a"]);
  assert.equal(r.failed.length, 1);
  assert.equal(r.failed[0]?.source, "user-b");
  assert.equal(r.failed[0]?.reason, "git fetch: fatal: '/x/nope.git' does not appear to be a git repository\nfatal: Could not read from remote repository.\nPlease make sure you have the correct access rights\nand the repository exists.");
  assert.equal(firstClause(r.failed[0]?.reason ?? ""), "git fetch: fatal: '/x/nope.git' does not appear to be a git repository");
});

test("parsePull: several failed sources (errors.Join: the later ones without the 'cockpit:' prefix) and one nothing is read from", () => {
  const r = parsePull("", "cockpit: source a: one\nsource b: two\nsecond line of b\n");
  assert.deepEqual(r.failed, [{ source: "a", reason: "one" }, { source: "b", reason: "two\nsecond line of b" }]);
  assert.deepEqual(parsePull("", "cockpit: no source to pull\n").failed, []);
  assert.deepEqual(parsePull("", "").ok, []);
});

test("firstClause: the first line up to a semicolon, cut at 140 characters", () => {
  assert.equal(firstClause("one; two"), "one");
  assert.equal(firstClause("line one\nline two"), "line one");
  assert.equal(firstClause(""), "");
  assert.equal(firstClause("x".repeat(200)).length, 140);
});

function cockpitThatPrints(stdout: string, stderr: string, code: number): { t: CliTransport; argv: () => string } {
  const dir = mkdtempSync(join(tmpdir(), "pull-"));
  const bin = join(dir, "cockpit");
  writeFileSync(`${dir}/out`, stdout);
  writeFileSync(`${dir}/err`, stderr);
  writeFileSync(bin, `#!/bin/sh\necho "$@" > "$0.argv"\ncat "$0.d/../out" 2>/dev/null; cat ${dir}/out; cat ${dir}/err >&2; exit ${code}\n`.replace('cat "$0.d/../out" 2>/dev/null; ', ""));
  chmodSync(bin, 0o755);
  return { t: new CliTransport({ executable: bin, cwd: dir }), argv: () => readFileSync(`${bin}.argv`, "utf8").trim() };
}

test("the command line transport: one source failed (exit 1) and the others moved is a result with both; a name is passed on; no source to pull is a refusal", async () => {
  const mixed = cockpitThatPrints("user-a       now at abc (was def)\n", "cockpit: source user-b: git fetch: fatal: nope\n", 1);
  const r = await mixed.t.federationPull();
  assert.ok(r.ok);
  assert.deepEqual(r.ok && r.value.changed, ["user-a"]);
  assert.deepEqual(r.ok && r.value.failed, [{ source: "user-b", reason: "git fetch: fatal: nope" }]);
  assert.equal(mixed.argv(), "federation pull");
  const one = cockpitThatPrints("user-b       up to date\n", "", 0);
  const o = await one.t.federationPull("user-b");
  assert.ok(o.ok && o.value.ok[0] === "user-b");
  assert.equal(one.argv(), "federation pull user-b");
  const none = cockpitThatPrints("", "cockpit: no source to pull\n", 1);
  const n = await none.t.federationPull();
  assert.ok(!n.ok);
  assert.equal(!n.ok && n.refusal.reason, "cockpit: no source to pull");
});
