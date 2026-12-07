// The "push OK per branch" block: requireReviewed with base "@upstream" (sources.reviewedState), and its model (src/push.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, mkdirSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { UPSTREAM, reviewedState } from "../src/ui/sources.js";
import { fetchedAgo, missingReason, pushModel, reviewOfCommit } from "../src/push.js";

const ENV = { ...process.env, GIT_AUTHOR_NAME: "Dev One", GIT_AUTHOR_EMAIL: "d@example.org", GIT_COMMITTER_NAME: "Dev One", GIT_COMMITTER_EMAIL: "d@example.org" };
const sh = (dir: string, ...a: string[]) => execFileSync("git", ["-C", dir, ...a], { encoding: "utf8", env: ENV }).trim();

/** A bare origin and a clone of it as the mirror "app", with one commit pushed to main. */
function world() {
  const root = mkdtempSync(join(tmpdir(), "push-"));
  const origin = join(root, "origin.git");
  const mirrors = join(root, "mirrors");
  mkdirSync(mirrors);
  execFileSync("git", ["init", "--bare", "-b", "main", origin], { env: ENV });
  const dir = join(mirrors, "app");
  execFileSync("git", ["clone", "-q", origin, dir], { env: ENV });
  sh(dir, "checkout", "-q", "-b", "main");
  const commit = (name: string, msg = name) => {
    writeFileSync(join(dir, name), name);
    sh(dir, "add", name);
    sh(dir, "commit", "-q", "-m", msg);
    return sh(dir, "rev-parse", "HEAD");
  };
  const c0 = commit("a", "first");
  sh(dir, "push", "-q", "origin", "main");
  return { root, origin, mirrors, dir, commit, c0 };
}
const none = () => undefined;

test("@upstream: head's commits that are not on origin/<branch>, newest first; the ones origin has are not listed", async () => {
  const w = world();
  const c1 = w.commit("b", "second");
  const c2 = w.commit("c", "third");
  const s = await reviewedState(w.mirrors, "app", "main", none, {}, 50, UPSTREAM);
  assert.ok(!("why" in s));
  if ("why" in s) return;
  assert.deepEqual(s.commits.map((c) => c.sha), [c2, c1]);
  assert.equal(s.base, w.c0, "measured against origin/main");
  assert.equal(s.upstream?.ref, "origin/main");
  assert.deepEqual(s.missing, [c2, c1]);
  // pushed: nothing is left
  sh(w.dir, "push", "-q", "origin", "main");
  const after = await reviewedState(w.mirrors, "app", "main", none, {}, 50, UPSTREAM);
  assert.ok(!("why" in after) && after.commits.length === 0);
});

test("@upstream: the side commits of a merge are included (everything head has and origin/<branch> has not)", async () => {
  const w = world();
  sh(w.dir, "checkout", "-q", "-b", "side");
  const s1 = w.commit("side1", "side one");
  const s2 = w.commit("side2", "side two");
  sh(w.dir, "checkout", "-q", "main");
  const m1 = w.commit("m1", "on main");
  sh(w.dir, "merge", "-q", "--no-ff", "-m", "merge side", "side");
  const merge = sh(w.dir, "rev-parse", "HEAD");
  const s = await reviewedState(w.mirrors, "app", "main", none, {}, 50, UPSTREAM);
  assert.ok(!("why" in s));
  if ("why" in s) return;
  assert.deepEqual(new Set(s.commits.map((c) => c.sha)), new Set([merge, m1, s1, s2]), "the merge, its first parent's commit and both side commits");
});

test("@upstream: no origin/<branch> yet (other origin branches are known): said, with what to do; never guessed", async () => {
  const w = world();
  sh(w.dir, "checkout", "-q", "-b", "feature");
  w.commit("f", "feature work");
  const s = await reviewedState(w.mirrors, "app", "feature", none, {}, 50, UPSTREAM);
  assert.deepEqual(s, { why: "No origin/feature yet: push it once from the terminal, then Refresh" });
});

test("@upstream: not fetched: a repository that knows no origin branch at all, or whose origin ref's commit is missing", async () => {
  const w = world();
  // a repository with no remote-tracking refs: the fetch never happened
  const lone = join(w.mirrors, "lone");
  mkdirSync(lone);
  execFileSync("git", ["init", "-q", "-b", "main", lone], { env: ENV });
  writeFileSync(join(lone, "x"), "x");
  sh(lone, "add", "x");
  sh(lone, "commit", "-q", "-m", "x");
  assert.deepEqual(await reviewedState(w.mirrors, "lone", "main", none, {}, 50, UPSTREAM), { why: "origin/main not fetched: fetch, then Refresh" });
  // the ref is there, its commit is not
  mkdirSync(join(lone, ".git", "refs", "remotes", "origin"), { recursive: true });
  writeFileSync(join(lone, ".git", "refs", "remotes", "origin", "main"), "0123456789012345678901234567890123456789\n");
  const broken = await reviewedState(w.mirrors, "lone", "main", none, {}, 50, UPSTREAM);
  assert.deepEqual(broken, { why: "origin/main not fetched: fetch, then Refresh" });
});

test("@upstream: head must be a branch of the repository; the age of the last fetch is FETCH_HEAD's mtime", async () => {
  const w = world();
  w.commit("b", "second");
  assert.match(((await reviewedState(w.mirrors, "app", "nope", none, {}, 50, UPSTREAM)) as { why: string }).why, /nope is no branch of app/);
  sh(w.dir, "fetch", "-q", "origin");
  const t = new Date(Date.now() - 2 * 3600_000);
  utimesSync(join(w.dir, ".git", "FETCH_HEAD"), t, t);
  const s = await reviewedState(w.mirrors, "app", "main", none, {}, 50, UPSTREAM);
  assert.ok(!("why" in s));
  if ("why" in s) return;
  assert.ok(Math.abs((s.upstream?.fetchedAt ?? 0) - t.getTime()) < 2000);
  assert.equal(fetchedAgo(s.upstream?.fetchedAt, Date.now()), "fetched 2 h ago");
});

const SHA = (c: string) => c.repeat(40);
const review = (sha: string, by: string, id: string) => ({ approvedCommit: { value: sha }, by: { value: by }, claim: { value: `https://kton.dev/o/${id.repeat(8).slice(0, 64)}` } });

test("the model: row order (missing first), the header, the reviewer and short review id, and the act's reason", () => {
  const now = Date.UTC(2026, 11, 8, 12, 0, 0);
  const commits = ["a", "b", "c"].map((c) => ({ sha: SHA(c), subject: `commit ${c}`, author: "x", date: "d" }));
  const st = { commits, missing: [SHA("a"), SHA("c")], upstream: { branch: "main", ref: "origin/main", tip: SHA("0"), fetchedAt: now - 2 * 3600_000 } };
  const m = pushModel({ repo: "core", branch: "main", st, reviews: [review(SHA("b"), "alice", "ab")], now });
  assert.equal(m.header, "main: 3 commits not on origin/main · 2 without review · fetched 2 h ago");
  assert.deepEqual(m.rows.map((r) => [r.short, r.reviewer, r.reviewId]), [["aaaaaaa", undefined, undefined], ["ccccccc", undefined, undefined], ["bbbbbbb", "alice", "abababab"]], "the missing ones first, then the reviewed");
  assert.deepEqual(m.act, { label: "Push to origin/main", disabled: "2 of 3 commits have no review: aaaaaaa, ccccccc" });
  assert.equal(m.target, "core@main");
  // all reviewed: the act is on
  const ok = pushModel({ repo: "core", branch: "main", st: { ...st, missing: [] }, reviews: ["a", "b", "c"].map((c) => review(SHA(c), "alice", "cd")), now });
  assert.equal(ok.header, "main: 3 commits not on origin/main · all reviewed · fetched 2 h ago");
  assert.deepEqual(ok.act, { label: "Push to origin/main" });
  // one commit, singular
  const one = pushModel({ repo: "core", branch: "main", st: { commits: commits.slice(0, 1), missing: [SHA("a")] }, reviews: [], now });
  assert.equal(one.header, "main: 1 commit not on origin/main · 1 without review");
  assert.equal(one.act?.disabled, "1 of 1 commit has no review: aaaaaaa");
});

test("the model: nothing to push has no act; an unavailable origin ref is the act's reason; the reason lists three hashes then +N more", () => {
  const now = Date.now();
  const nothing = pushModel({ repo: "core", branch: "main", st: { commits: [], missing: [] }, reviews: [], now });
  assert.equal(nothing.header, "main: nothing to push");
  assert.equal(nothing.act, undefined);
  assert.equal(nothing.state, "nothing");
  const why = "No origin/main yet: push it once from the terminal, then Refresh";
  const u = pushModel({ repo: "core", branch: "main", st: { why }, reviews: [], now });
  assert.deepEqual([u.state, u.header, u.act], ["unavailable", `main: ${why}`, { label: "Push to origin/main", disabled: why }]);
  assert.equal(missingReason(["1".repeat(40), "2".repeat(40), "3".repeat(40), "4".repeat(40), "5".repeat(40)], 6), "5 of 6 commits have no review: 1111111, 2222222, 3333333, +2 more");
  assert.equal(reviewOfCommit("abc1234", []), undefined, "a short sha never counts");
  assert.equal(fetchedAgo(undefined, now), undefined);
});
