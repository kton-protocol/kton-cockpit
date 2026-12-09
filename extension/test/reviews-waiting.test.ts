// Reviews waiting: the commits not on origin/<branch> without a review, over several repositories, as the rows of a host source.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { reviewedState } from "../src/ui/sources.js";
import { REVIEWS_WAITING_COLUMNS, parseReviewsWaiting, reviewsWaitingRows, whyInWords, type ReviewsWaitingSpec } from "../src/reviews-waiting.js";
import { parseHostConfig } from "../src/host-actions.js";
import { HostSources } from "../src/host-sources.js";

const ENV = { ...process.env, GIT_AUTHOR_NAME: "Dev One", GIT_AUTHOR_EMAIL: "d@example.org", GIT_COMMITTER_NAME: "Dev One", GIT_COMMITTER_EMAIL: "d@example.org" };
let tick = 0;
const stamp = () => new Date(Date.UTC(2026, 11, 1, 10, 0, 0) + 60_000 * ++tick).toISOString();
const sh = (dir: string, ...a: string[]) => execFileSync("git", ["-C", dir, ...a], { encoding: "utf8", env: { ...ENV, GIT_AUTHOR_DATE: stamp(), GIT_COMMITTER_DATE: stamp() } }).trim();

/** A mirror `name` under `mirrors`, cloned from its own bare origin, with one commit pushed to main. */
function repo(root: string, mirrors: string, name: string) {
  const origin = join(root, `${name}.git`);
  execFileSync("git", ["init", "--bare", "-b", "main", origin], { env: ENV });
  const dir = join(mirrors, name);
  execFileSync("git", ["clone", "-q", origin, dir], { env: ENV });
  sh(dir, "checkout", "-q", "-b", "main");
  const commit = (file: string, msg: string) => {
    writeFileSync(join(dir, file), file);
    sh(dir, "add", file);
    sh(dir, "commit", "-q", "-m", msg);
    return sh(dir, "rev-parse", "HEAD");
  };
  commit("base", "base");
  sh(dir, "push", "-q", "origin", "main");
  return { dir, commit };
}

const reviewRow = (sha: string, by: string, hex: string) => ({ approvedCommit: { value: sha }, by: { value: by }, claim: { value: `https://kton.dev/o/${hex.repeat(64)}` } });

async function world() {
  const root = mkdtempSync(join(tmpdir(), "rw-"));
  const mirrors = join(root, "mirrors");
  mkdirSync(mirrors);
  const app = repo(root, mirrors, "app");
  // a side branch merged into main: its commits are not on origin either
  sh(app.dir, "checkout", "-q", "-b", "side");
  const s1 = app.commit("side1", "side one");
  sh(app.dir, "checkout", "-q", "main");
  const m1 = app.commit("m1", "on main");
  sh(app.dir, "merge", "-q", "--no-ff", "-m", "merge side", "side");
  const merge = sh(app.dir, "rev-parse", "HEAD");
  const tools = repo(root, mirrors, "tools");
  const t1 = tools.commit("t1", "tool change");
  repo(root, mirrors, "quiet"); // nothing ahead
  const deps = (reviews: ReadonlyArray<Record<string, { value?: string }>> | { why: string }) => ({
    reviews: async () => ("why" in reviews ? reviews : { rows: reviews }),
    reviewedState: (r: string, head: string, reviewOf: (sha: string) => string | undefined, base: string) => reviewedState(mirrors, r, head, reviewOf, {}, 50, base),
  });
  return { root, mirrors, s1, m1, merge, t1, deps };
}
const spec = (repos: ReviewsWaitingSpec["repos"], extra: Partial<ReviewsWaitingSpec> = {}): ReviewsWaitingSpec => ({ reviews: "qa/reviews", repos, ...extra });

test("rows: the commits waiting (merge side commits included), oldest first; a reviewed one is no row; a repo with nothing ahead adds none", async () => {
  const w = await world();
  const rows = (await reviewsWaitingRows(spec([{ lane: "alpha", repo: "app", head: "main" }, { lane: "beta", repo: "tools", head: "main" }, { lane: "gamma", repo: "quiet", head: "main" }]), w.deps([reviewRow(w.m1, "rev-a", "a")]))).rows;
  const byCommit = (c: string) => rows.find((r) => r.commit === c);
  assert.deepEqual(new Set(rows.map((r) => r.commit)), new Set([w.s1, w.merge, w.t1]), "the main commit with a review is not a row; nothing from quiet");
  assert.deepEqual(rows.map((r) => r.since), [...rows.map((r) => r.since)].sort(), "oldest first");
  assert.ok(rows.every((r) => /^\d{4}-\d\d-\d\dT/.test(r.since)), "ISO time");
  const side = byCommit(w.s1);
  assert.deepEqual({ ...side }, { lane: "alpha", repo: "app", branch: "main", commit: w.s1, title: "side one", author: "Dev One", since: side?.since, review: "not reviewed", reviewed: "no", status: "", reason: "", reviewMuted: "yes", where: "" });
  assert.deepEqual(Object.keys(side ?? {}), [...REVIEWS_WAITING_COLUMNS]);
  assert.equal(byCommit(w.t1)?.lane, "beta");
});

test("rows: 'all' also lists the reviewed commits with '<reviewer> · <8 hex of the review claim>' and reviewed yes", async () => {
  const w = await world();
  const rows = (await reviewsWaitingRows(spec([{ lane: "alpha", repo: "app", head: "main" }], { all: true }), w.deps([reviewRow(w.m1, "rev-a", "b")]))).rows;
  const m = rows.find((r) => r.commit === w.m1);
  assert.deepEqual([m?.review, m?.reviewed, m?.reviewMuted], ["reviewed by rev-a · bbbbbbbb", "yes", ""]);
  assert.equal(rows.filter((r) => r.reviewed === "no").length, 2);
});

test("rows: a repository the window cannot read is one row (status unavailable, the reason in words in reason), first, with no commit, a line 1 naming the repo and a status; the others still list; unreadable reviews make every repo a row", async () => {
  const w = await world();
  const rows = (await reviewsWaitingRows(spec([{ lane: "alpha", repo: "tools", head: "main" }, { lane: "omega", repo: "missing", head: "main" }]), w.deps([]))).rows;
  assert.equal(rows.length, 2);
  assert.deepEqual([rows[0]?.lane, rows[0]?.commit, rows[0]?.title, rows[0]?.since, rows[0]?.status], ["omega", "", "missing · can't be read", "", "unavailable"], "line 1 names the repo; status marks the row");
  assert.match(rows[0]?.reason ?? "", /\S/, "line 2 says why in words");
  assert.equal(rows[0]?.review, "");
  assert.deepEqual([rows[0]?.repo, rows[0]?.branch, rows[0]?.where], ["", "", "missing"], "repo and branch stay empty (so the details have no chevron); where keeps the name for the problem");
  assert.equal(rows[1]?.commit, w.t1);
  const down = (await reviewsWaitingRows(spec([{ lane: "alpha", repo: "tools", head: "main" }, { lane: "beta", repo: "app", head: "main" }]), w.deps({ why: "the cockpit refused qa/reviews" }))).rows;
  assert.deepEqual(down.map((r) => [r.lane, r.reason]), [["alpha", "the reviews cannot be read: the cockpit refused qa/reviews"], ["beta", "the reviews cannot be read: the cockpit refused qa/reviews"]]);
});

test("rows: nothing waiting anywhere is no rows", async () => {
  const w = await world();
  assert.deepEqual((await reviewsWaitingRows(spec([{ lane: "g", repo: "quiet", head: "main" }]), w.deps([]))).rows, []);
});

test("host.json: reviewsWaiting maps a source id; a bad entry is left out with a line; the source is mapped and read through the built-in, never a command", async () => {
  const text = JSON.stringify({ reviewsWaiting: { "qa/waiting": { reviews: "qa/reviews", repos: [{ lane: "a", repo: "app", head: "main" }] }, "qa/bad": { reviews: "", repos: [] }, "qa/nolane": { reviews: "q", repos: [{ repo: "x", head: "main" }] } } });
  const { config, log } = parseHostConfig(text);
  assert.deepEqual([...(config.reviewsWaiting?.keys() ?? [])], ["qa/waiting", "qa/nolane"]);
  assert.match(log ?? "", /reviewsWaiting "qa\/bad": reviews must name a query: left out/);
  assert.equal(config.reviewsWaiting?.get("qa/nolane")?.repos[0]?.lane, "");
  assert.equal(parseReviewsWaiting({ reviews: "q", repos: [{ lane: 1, repo: "x", head: "m" }] }), "every repo needs repo and head (strings) and may have a lane");
  const src = new HostSources({ config: () => config, capture: async () => { throw new Error("no command is run"); } });
  const ref = { package: "qa", id: "waiting", format: "rows" as const, columns: ["lane", "commit"] };
  assert.equal(src.mapped(ref), true);
  assert.equal(src.mapped({ package: "qa", id: "other" }), false);
  assert.deepEqual(await src.read(ref), { ok: false, why: "this host cannot read repositories" });
  src.setReviewsWaiting(async (s) => ({ ok: true, format: "rows", columns: ["lane", "commit"], rows: [{ lane: s.repos[0]?.lane ?? "", commit: "c" }] }));
  assert.deepEqual(await src.read(ref), { ok: true, format: "rows", columns: ["lane", "commit"], rows: [{ lane: "a", commit: "c" }] });
});

test("whyInWords: the git side's reasons as a person says them; anything else as it was said", () => {
  assert.equal(whyInWords("main is no branch of app-x"), "no branch main in app-x");
  assert.equal(whyInWords("main is no branch of app-x (it is on feature)"), "no branch main in app-x (it is on feature)");
  assert.equal(whyInWords("app-x has no remote origin"), "no remote origin in app-x");
  assert.equal(whyInWords("source not available on this host (no mirrors configured: kton.sources.dir)"), "no mirrors configured (kton.sources.dir)");
  assert.equal(whyInWords("something else"), "something else");
});
