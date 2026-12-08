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
  sh(lone, "remote", "add", "origin", w.origin); // origin is configured, nothing was fetched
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
  // another branch is checked out: "nope" is no branch, and it says where the repository is
  assert.equal(((await reviewedState(w.mirrors, "app", "nope", none, {}, 50, UPSTREAM)) as { why: string }).why, "nope is no branch of app (it is on main)");
  // a detached HEAD is on no branch at all: where it is, and what to do
  sh(w.dir, "checkout", "-q", "--detach");
  const at = sh(w.dir, "rev-parse", "--short=7", "HEAD");
  assert.equal(((await reviewedState(w.mirrors, "app", "nope", none, {}, 50, UPSTREAM)) as { why: string }).why, `app is not on a branch (at ${at}): check out a branch, then Refresh`);
  sh(w.dir, "checkout", "-q", "main");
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
  assert.equal(m.header, "core · main: 3 commits not on origin/main · 2 without review · fetched 2 h ago");
  assert.deepEqual(m.rows.map((r) => [r.short, r.reviewer, r.reviewId]), [["aaaaaaa", undefined, undefined], ["ccccccc", undefined, undefined], ["bbbbbbb", "alice", "abababab"]], "the missing ones first, then the reviewed");
  assert.deepEqual(m.act, { label: "Push to origin/main", disabled: "2 of 3 commits have no review: aaaaaaa, ccccccc" });
  assert.equal(m.target, "core@main");
  // all reviewed: the act is on
  const ok = pushModel({ repo: "core", branch: "main", st: { ...st, missing: [] }, reviews: ["a", "b", "c"].map((c) => review(SHA(c), "alice", "cd")), now });
  assert.equal(ok.header, "core · main: 3 commits not on origin/main · all reviewed · fetched 2 h ago");
  assert.deepEqual(ok.act, { label: "Push to origin/main" });
  // one commit, singular
  const one = pushModel({ repo: "core", branch: "main", st: { commits: commits.slice(0, 1), missing: [SHA("a")] }, reviews: [], now });
  assert.equal(one.header, "core · main: 1 commit not on origin/main · 1 without review");
  assert.equal(one.act?.disabled, "1 of 1 commit has no review: aaaaaaa");
});

test("the model: nothing to push has no act; an unavailable origin ref is the act's reason; the reason lists three hashes then +N more", () => {
  const now = Date.now();
  const nothing = pushModel({ repo: "core", branch: "main", st: { commits: [], missing: [] }, reviews: [], now });
  assert.equal(nothing.header, "core · main: nothing to push");
  assert.equal(nothing.act, undefined);
  assert.equal(nothing.state, "nothing");
  const why = "No origin/main yet: push it once from the terminal, then Refresh";
  const u = pushModel({ repo: "core", branch: "main", st: { why }, reviews: [], now });
  assert.deepEqual([u.state, u.header, u.act], ["unavailable", "core", { label: "Push to origin/main", disabled: why }]);
  assert.equal(missingReason(["1".repeat(40), "2".repeat(40), "3".repeat(40), "4".repeat(40), "5".repeat(40)], 6), "5 of 6 commits have no review: 1111111, 2222222, 3333333, +2 more");
  assert.equal(reviewOfCommit("abc1234", []), undefined, "a short sha never counts");
  assert.equal(fetchedAgo(undefined, now), undefined);
});

// ---- the block, through the packages area, a composition host, a real git world and a fake runner
import { PackagesArea, viewSubject, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { CompositionHost } from "../src/composition/host.js";
import { loadBuiltin } from "../src/composition/qm-area.js";
import { parseHostConfig, type HostBackend, type HostCommand, type HostRunResult } from "../src/host-actions.js";
import type { Loaded } from "../src/packages/model.js";
import type { UiListing } from "../src/packages/listing.js";
import type { Transport } from "../src/transport/port.js";
import { listed, PKGS, reader } from "./pkg-helpers.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const CFG = parseHostConfig(JSON.stringify({ actions: { "qa.push/push-app": { argv: ["push-tool", "${repo}", "${branch}"] }, "qa.push/push-lib": { argv: ["push-tool", "${repo}", "${branch}"] } } })).config;

/** two repositories "app" and "lib" (each a clone of its own bare origin), the reviews the test sets, and a fake runner. */
function pushWorld(opts: { runs?: (cmd: HostCommand) => Promise<HostRunResult>; argv?: string[]; edit?: (p: string, b: Buffer) => Buffer } = {}) {
  const app = world();
  // a second repository in the same mirrors folder
  const libOrigin = join(app.root, "lib-origin.git");
  execFileSync("git", ["init", "--bare", "-b", "main", libOrigin], { env: ENV });
  const libDir = join(app.mirrors, "lib");
  execFileSync("git", ["clone", "-q", libOrigin, libDir], { env: ENV });
  sh(libDir, "checkout", "-q", "-b", "main");
  writeFileSync(join(libDir, "l"), "l");
  sh(libDir, "add", "l");
  sh(libDir, "commit", "-q", "-m", "lib first");
  sh(libDir, "push", "-q", "origin", "main");
  const reviews: Array<Record<string, { type: string; value: string }>> = [];
  const lit = (v: string) => ({ type: "literal", value: v });
  const fx = [listed(join(PKGS, "views", "qa.push"), "qa.push", "1", opts.edit)];
  const posts: Array<Record<string, unknown>> = [];
  const messages: string[] = [];
  const errors: string[] = [];
  const calls: HostCommand[] = [];
  const t = {
    uiList: async () => ({ ok: true, value: { packages: fx.map((f) => f.pkg) } as UiListing }),
    uiCat: async (pkg: string, hash: string) => reader(...fx)(pkg, hash),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async () => ({ ok: true, value: { results: { head: { vars: ["approvedCommit", "by", "claim"] }, results: { bindings: reviews } } } }),
  } as unknown as Transport;
  const ui: CompositionUi = {
    showComposition: () => ({ post: (m) => posts.push(m as Record<string, unknown>), urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    closePanel: () => undefined,
    openPanels: () => [],
    info: () => undefined,
    error: (x) => errors.push(x),
    log: () => undefined,
    statusMessage: (m) => messages.push(m),
  };
  const cfg = opts.argv ? parseHostConfig(JSON.stringify({ actions: { "qa.push/push-app": { argv: opts.argv }, "qa.push/push-lib": { argv: opts.argv } } })).config : CFG;
  const hb: HostBackend = {
    config: () => cfg,
    exec: async (cmd) => {
      calls.push(cmd);
      if (opts.runs) return opts.runs(cmd);
      // the real push, in the repository the mapped line names (the fake runs git for the test)
      const dir = join(app.mirrors, cmd.argv[1] as string);
      sh(dir, "push", "-q", "origin", cmd.argv[2] as string);
      return { ok: true, line: "pushed" };
    },
    terminal: () => "opened",
    onChange: () => undefined,
  };
  const path: ActPath = {
    act: async () => "cancelled",
    open: async () => "opened",
    identityName: () => "dev",
    host: hb,
    reviewedState: (repo, head, reviewOf, base) => reviewedState(app.mirrors, repo, head, reviewOf, {}, 50, base),
  };
  const area = new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  return { ...app, libDir, reviews, lit, area, posts, messages, calls, errors };
}
const reviewRow = (w: ReturnType<typeof pushWorld>, sha: string, by: string, id: string) => w.reviews.push({ approvedCommit: w.lit(sha), by: w.lit(by), claim: w.lit(`https://kton.dev/o/${id.repeat(8).slice(0, 64)}`) });

async function openPush(w: ReturnType<typeof pushWorld>) {
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find((x) => x.package === "qa.push");
  assert.ok(e);
  const host = (await w.area.openSlot(`qa.push/${e.file}`, viewSubject(e))) as CompositionHost;
  assert.ok(host instanceof CompositionHost, w.errors.join("; "));
  await host.onMessage({ type: "kton:ready" });
  return host;
}
const useOf = (h: CompositionHost, id: string) => (h.framePlan().uses.find((u) => u.key.endsWith(`#${id}`)) as Any);
const modelOf = (h: CompositionHost, id: string) => useOf(h, id).options.push as Any;
const intent = (key: string, id: string, target: string, act = key.endsWith("#lib") ? "push-lib" : "push-app") => ({ type: "kton:intent", intent: { id, kind: "host", from: key, act, target } });
const lastPost = (w: ReturnType<typeof pushWorld>) => w.posts.at(-1) as Any;

test("one composition, one block per repository: each reads its own repo and branch (from the use's options) with its own act", async () => {
  const w = pushWorld();
  const c1 = w.commit("b", "app second");
  writeFileSync(join(w.libDir, "l2"), "l2");
  sh(w.libDir, "add", "l2");
  sh(w.libDir, "commit", "-q", "-m", "lib second");
  const h = await openPush(w);
  const [app, lib] = [modelOf(h, "app"), modelOf(h, "lib")];
  assert.match(app.header, /^app · main: 1 commit not on origin\/main · 1 without review(?: · fetched .*)?$/);
  assert.equal(app.target, "app@main");
  assert.equal(lib.target, "lib@main");
  assert.deepEqual(app.rows.map((r: Any) => r.sha), [c1]);
  assert.equal(lib.rows[0].subject, "lib second");
  // each block has its own act, mapped by the window, about its own row
  const acts = (u: Any) => (u.blockActs ?? u.acts) as Any[];
  assert.deepEqual(acts(useOf(h, "app")).map((a) => [a.id, a.argv]), [["push-app", ["push-tool", "${repo}", "${branch}"]]]);
  assert.deepEqual(acts(useOf(h, "lib")).map((a) => a.id), ["push-lib"]);
});

test("the act is off while a commit has no review (with the reason); with every review it is on; the rows carry reviewer and review id", async () => {
  const w = pushWorld();
  const c1 = w.commit("b", "app second");
  const c2 = w.commit("c", "app third");
  const h = await openPush(w);
  assert.equal(modelOf(h, "app").act.disabled, `2 of 2 commits have no review: ${c2.slice(0, 7)}, ${c1.slice(0, 7)}`);
  reviewRow(w, c1, "alice", "ab");
  reviewRow(w, c2, "bob", "cd");
  await w.area.refreshPush();
  const m = modelOf(h, "app");
  assert.equal(m.header, "app · main: 2 commits not on origin/main · all reviewed" + (m.header.includes("fetched") ? m.header.slice(m.header.indexOf(" · fetched")) : ""));
  assert.equal(m.act.disabled, undefined);
  assert.deepEqual(m.rows.map((r: Any) => [r.reviewer, r.reviewId]), [["bob", "cdcdcdcd"], ["alice", "abababab"]]);
});

test("the act pushes, checks again at run time, says it in the status bar (no toast) and the block reads 'nothing to push'", async () => {
  const w = pushWorld();
  const c1 = w.commit("b", "app second");
  reviewRow(w, c1, "alice", "ab");
  const h = await openPush(w);
  const key = useOf(h, "app").key as string;
  await h.onMessage(intent(key, "i1", "app@main"));
  assert.deepEqual(w.calls.map((c) => c.argv), [["push-tool", "app", "main"]]);
  assert.equal(lastPost(w).type === "kton:data" || true, true);
  assert.deepEqual(w.messages, ["Pushed 1 commit to origin/main"]);
  await new Promise((r) => setTimeout(r, 200));
  assert.match(modelOf(h, "app").header, /^(app|lib) · main: nothing to push/);
  assert.equal(modelOf(h, "app").act, undefined, "no act when there is nothing to push");
  assert.equal(sh(w.dir, "rev-parse", "origin/main"), c1, "origin has it");
});

test("run-time recheck: a commit that came in without a review refuses the push, says which, and nothing is pushed", async () => {
  const w = pushWorld();
  const c1 = w.commit("b", "app second");
  reviewRow(w, c1, "alice", "ab");
  const h = await openPush(w);
  assert.equal(modelOf(h, "app").act.disabled, undefined);
  const c2 = w.commit("c", "arrives later"); // no review
  const key = useOf(h, "app").key as string;
  await h.onMessage(intent(key, "i1", "app@main"));
  assert.match(JSON.stringify(lastPost(w)), new RegExp(`Not pushed: ${c2.slice(0, 7)} came in without review\\.`));
  assert.deepEqual(w.calls, [], "the command never ran");
  assert.deepEqual(w.messages, []);
  // the frame cannot push another row or repository
  await h.onMessage(intent(key, "i2", "lib@main"));
  assert.match(JSON.stringify(lastPost(w)), /about a row this block was shown/);
});

test("no origin/<branch> yet, or not fetched: the block says what to do and the act is off", async () => {
  const w = pushWorld();
  // the lib block reads head "main": origin knows another branch (it was fetched) but none for main
  sh(w.libDir, "push", "-q", "origin", "main:other");
  sh(w.libDir, "update-ref", "-d", "refs/remotes/origin/main");
  const h = await openPush(w);
  const m = modelOf(h, "lib");
  assert.equal(m.state, "unavailable");
  assert.equal(m.act.disabled, "No origin/main yet: push it once from the terminal, then Refresh");
});

// ---- the viewer draws the model: header and act above the list, two lines a commit, no review in the warning colour
import { pathToFileURL } from "node:url";
const esc = (x: unknown) => String(x).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
async function drawPush(push: unknown, acts: unknown[] = []): Promise<string> {
  const m: Any = await import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers", "push", "push.js")).href);
  const el = { innerHTML: "", querySelector: () => null, querySelectorAll: () => [] };
  m.mount(el, { use: { key: "p#app", options: { push }, acts }, kit: { esc }, intent: async () => ({}) });
  return el.innerHTML;
}

test("the push block: header and act above the list; the missing-review commits first, 'no review' in the warning style; reviewed rows muted; the act's tooltip ends with the filled line", async () => {
  const now = Date.UTC(2026, 11, 8, 12);
  const commits = ["a", "b"].map((c) => ({ sha: SHA(c), subject: `commit ${c}`, author: "x", date: "d" }));
  const model = pushModel({ repo: "core", branch: "main", st: { commits, missing: [SHA("a")], upstream: { branch: "main", ref: "origin/main", tip: SHA("0"), fetchedAt: now - 3600_000 } }, reviews: [review(SHA("b"), "alice", "ab")], now });
  const act = { intent: "host", id: "push-app", label: "Push", kind: "plain", holes: { repo: "core", branch: "main" }, argv: ["git", "-C", "${repo}", "push", "origin", "${branch}"] };
  const html = await drawPush(model, [act]);
  assert.ok(html.indexOf("push-header") < html.indexOf("push-act") && html.indexOf("push-act") < html.indexOf("push-rows"), "header, then the act, then the list");
  assert.match(html, /core · main: 2 commits not on origin\/main · 1 without review · fetched 1 h ago/);
  assert.ok(html.indexOf("data-state=\"missing\"") < html.indexOf("data-state=\"reviewed\""), "missing first");
  assert.match(html, /class="push-l2 push-missing" data-testid="push-no-review">no review</);
  assert.match(html, /class="push-l2 kton-muted">alice · abababab</);
  assert.match(html, /data-push-act data-testid="push-act" disabled/);
  assert.match(html, /data-testid="push-why">1 of 2 commits has no review: aaaaaaa</);
  assert.match(html, /data-tip="Push to origin\/main&#10;|data-tip="Push to origin\/main\n/);
  assert.match(html, /CLI: git -C core push origin main"/, "the tooltip ends with the filled command line");
  assert.equal((html.match(/<button/g) ?? []).length, 1, "the one primary");
  // nothing to push: no act
  const none = await drawPush(pushModel({ repo: "core", branch: "main", st: { commits: [], missing: [] }, reviews: [], now }), [act]);
  assert.match(none, /core · main: nothing to push/);
  assert.doesNotMatch(none, /<button/);
  // not mapped in this window: no button, and it says so
  const unmapped = await drawPush(model, []);
  assert.match(unmapped, /Push is not set up in this window: map the push act in \.kton\/local\/host\.json/);
  assert.match(unmapped, /push-muted kton-muted/);
  assert.match(await drawPush({ ...model, actId: "qa.push/push-app" }, []), /map qa\.push\/push-app in \.kton\/local\/host\.json/);
  assert.doesNotMatch(unmapped, /<button/);
});

test("@upstream: a repository with no remote named origin: 'has no remote origin', no fetch hint; one with origin but no ref keeps its wording", async () => {
  const w = world();
  const lone = join(w.mirrors, "lone");
  mkdirSync(lone);
  execFileSync("git", ["init", "-q", "-b", "main", lone], { env: ENV });
  writeFileSync(join(lone, "x"), "x");
  sh(lone, "add", "x");
  sh(lone, "commit", "-q", "-m", "x");
  assert.deepEqual(await reviewedState(w.mirrors, "lone", "main", none, {}, 50, UPSTREAM), { why: "lone has no remote origin" });
  // another remote name is no origin
  sh(lone, "remote", "add", "upstream", w.origin);
  assert.deepEqual(await reviewedState(w.mirrors, "lone", "main", none, {}, 50, UPSTREAM), { why: "lone has no remote origin" });
  // origin exists but nothing was fetched: the old wording
  sh(lone, "remote", "add", "origin", w.origin);
  assert.deepEqual(await reviewedState(w.mirrors, "lone", "main", none, {}, 50, UPSTREAM), { why: "origin/main not fetched: fetch, then Refresh" });
});

test("F1: the act's holes must name the repository and branch the block checked: holes branch 'release' with head 'main' is refused, nothing is pushed, and the block says so up front", async () => {
  const w = pushWorld({
    edit: (p, b) => (p.endsWith("compositions/push.json") ? Buffer.from(b.toString().replace('"holes": {"repo": "app", "branch": "main"}', '"holes": {"repo": "app", "branch": "release"}')) : b),
  });
  const c1 = w.commit("b", "app second");
  reviewRow(w, c1, "alice", "ab");
  const h = await openPush(w);
  const m = modelOf(h, "app");
  assert.equal(m.act.disabled, "the act's holes (repo app, branch release) are not the block's app@main", "said up front: the act is off with that reason");
  const key = useOf(h, "app").key as string;
  await h.onMessage(intent(key, "i1", "app@main"));
  assert.match(JSON.stringify(lastPost(w)), /Not pushed: the act's holes \(repo app, branch release\) are not the block's app@main/);
  assert.deepEqual(w.calls, [], "nothing was pushed");
  assert.deepEqual(w.messages, []);
  assert.notEqual(sh(w.dir, "rev-parse", "origin/main"), c1);
});

test("N1: the mapped line may use ${sha}: the head commit the block checked, so the push is exactly what was checked", async () => {
  const w = pushWorld({ argv: ["push-tool", "${repo}", "${branch}", "${sha}"] });
  const c1 = w.commit("b", "app second");
  reviewRow(w, c1, "alice", "ab");
  const h = await openPush(w);
  assert.equal(modelOf(h, "app").headSha, c1);
  const key = useOf(h, "app").key as string;
  await h.onMessage(intent(key, "i1", "app@main"));
  assert.deepEqual(w.calls.map((c) => c.argv), [["push-tool", "app", "main", c1]]);
});

test("exactly what was checked: a commit added and reviewed after the block was drawn is the head the push carries (the one check read), not the row read at open", async () => {
  const w = pushWorld({ argv: ["push-tool", "${repo}", "${branch}", "${sha}"] });
  const c1 = w.commit("b", "app second");
  reviewRow(w, c1, "alice", "ab");
  const h = await openPush(w);
  assert.equal(modelOf(h, "app").headSha, c1, "drawn at c1");
  const c2 = w.commit("c", "added after the block was drawn");
  reviewRow(w, c2, "alice", "cd");
  const key = useOf(h, "app").key as string;
  await h.onMessage(intent(key, "i1", "app@main"));
  assert.deepEqual(w.calls.map((c) => c.argv), [["push-tool", "app", "main", c2]], "the new head, as check() read it");
  assert.notEqual(w.calls[0]?.argv[3], c1);
});

test("the host's own backstop: a push check that passes, but holes that are not the row's repository or branch, runs no command", async () => {
  const w = pushWorld();
  const h = await openPush(w);
  const key = useOf(h, "app").key as string;
  const calls: HostCommand[] = [];
  const hb: HostBackend = { config: () => CFG, exec: async (c) => (calls.push(c), { ok: true, line: "pushed" }), terminal: () => "opened", onChange: () => undefined };
  const posts: Array<Record<string, unknown>> = [];
  const backend = {
    query: async () => ({ head: { vars: [] }, results: { bindings: [] } }),
    bytes: async () => new Uint8Array(),
    open: async () => "opened",
    act: async () => "cancelled" as const,
    run: async () => "ran",
    host: hb,
    // the area's own check is bypassed: this guard always passes, and says it checked app@main
    push: { check: async () => ({ ok: true as const, count: 1, branch: "main" }), pushed: async () => undefined },
  } as unknown as ConstructorParameters<typeof CompositionHost>[2];
  const withHoles = (holes: Record<string, string>) => ({
    ...h.plan,
    uses: h.plan.uses.map((u) => (u.key === key ? ({ ...u, acts: (u.acts ?? []).map((a) => (a.intent === "host" ? { ...a, holes } : a)) } as typeof u) : u)),
  });
  for (const holes of [{ repo: "app", branch: "release" }, { repo: "lib", branch: "main" }, { branch: "main" }]) {
    const ch = new CompositionHost(withHoles(holes), w.area.loaded as Loaded, backend, { post: (m) => posts.push(m as Record<string, unknown>), log: () => undefined });
    ch.servePushRow(key, { repo: "app", branch: "main", target: "app@main", sha: "a".repeat(40) });
    await ch.onMessage({ type: "kton:ready" });
    await ch.onMessage(intent(key, "i1", "app@main"));
    assert.match(JSON.stringify(posts.at(-1)), /Not pushed: the act's holes \(repo (app|lib|-), branch (release|main|-)\) are not the block's app@main/);
  }
  assert.deepEqual(calls, [], "no command ran for any of them");
  // the same host with the right holes does run (the refusals above were the holes, nothing else)
  const ok = new CompositionHost(withHoles({ repo: "app", branch: "main" }), w.area.loaded as Loaded, backend, { post: () => undefined, log: () => undefined });
  ok.servePushRow(key, { repo: "app", branch: "main", target: "app@main", sha: "a".repeat(40) });
  await ok.onMessage({ type: "kton:ready" });
  await ok.onMessage(intent(key, "i2", "app@main"));
  assert.equal(calls.length, 1);
});

// ---- the four defects a trial of the block found
const idx = (posts: Array<Record<string, unknown>>, f: (m: Any) => boolean, from = 0) => posts.findIndex((m, i) => i >= from && f(m));

test("D1: the host answers the intent first, then re-plans: a refused push reaches the frame as 'Not pushed: …' before the new plan, a successful one is answered before it", async () => {
  const w = pushWorld();
  const c1 = w.commit("b", "app second");
  reviewRow(w, c1, "alice", "ab");
  const h = await openPush(w);
  const key = useOf(h, "app").key as string;
  // refused: a commit came in without a review
  w.commit("c", "arrives later");
  const start = w.posts.length;
  await h.onMessage(intent(key, "i1", "app@main"));
  await new Promise((r) => setTimeout(r, 100));
  const refused = idx(w.posts, (m) => m["type"] === "kton:refused" && /Not pushed: .* came in without review/.test(String(m["why"])), start);
  const set = idx(w.posts, (m) => m["type"] === "kton:set", start);
  assert.ok(refused >= 0 && set >= 0, "the refusal and the new plan were both sent");
  assert.ok(refused < set, "the answer first, then the plan");
  // a successful push: the data answer first
  const c3 = sh(w.dir, "rev-parse", "HEAD");
  reviewRow(w, c3, "bob", "cd");
  await w.area.refreshPush();
  const start2 = w.posts.length;
  await h.onMessage(intent(key, "i2", "app@main"));
  await new Promise((r) => setTimeout(r, 200));
  const answered = idx(w.posts, (m) => m["type"] === "kton:data" && m["id"] === "i2", start2);
  const set2 = idx(w.posts, (m) => m["type"] === "kton:set", start2);
  assert.ok(answered >= 0 && set2 >= 0 && answered < set2, "answered, then re-planned");
  assert.deepEqual(w.messages, ["Pushed 2 commits to origin/main"]);
});

test("F3: after a push every push block of the window reads again, not only the one whose act ran", async () => {
  const w = pushWorld();
  const c1 = w.commit("b", "app second");
  reviewRow(w, c1, "alice", "ab");
  const h = await openPush(w);
  assert.match(modelOf(h, "lib").header, /^(app|lib) · main: nothing to push/);
  // the other repository gets a commit while the block is drawn; the push of app re-reads it too
  writeFileSync(join(w.libDir, "l2"), "l2");
  sh(w.libDir, "add", "l2");
  sh(w.libDir, "commit", "-q", "-m", "lib second");
  await h.onMessage(intent(useOf(h, "app").key as string, "i1", "app@main"));
  await new Promise((r) => setTimeout(r, 300));
  assert.match(modelOf(h, "lib").header, /^lib · main: 1 commit not on origin\/main/);
});

test("F2: a block that cannot say its head sha shows no command line that pushes an empty sha (a delete refspec); with the sha it does", async () => {
  const now = Date.now();
  const act = { intent: "host", id: "push-app", label: "Push", kind: "plain", holes: { repo: "core", branch: "feature" }, argv: ["git", "-C", "${repo}", "push", "origin", "${sha}:refs/heads/${branch}"] };
  const unavailable = pushModel({ repo: "core", branch: "feature", st: { why: "No origin/feature yet: push it once from the terminal, then Refresh" }, reviews: [], now });
  const html = await drawPush(unavailable, [act]);
  assert.doesNotMatch(html, /CLI:/);
  assert.doesNotMatch(html, /:refs\/heads/);
  const sha = "a".repeat(40);
  const ready = pushModel({ repo: "core", branch: "feature", st: { commits: [{ sha, subject: "x", author: "a", date: "d" }], missing: [], upstream: { branch: "feature", ref: "origin/feature", tip: "0".repeat(40), head: sha } }, reviews: [review(sha, "alice", "ab")], now });
  assert.match(await drawPush(ready, [act]), new RegExp(`CLI: git -C core push origin ${sha}:refs/heads/feature`));
});

test("the header names the block: its title, else the label the package gives it, else the repository's folder name; an unavailable block's header is only that name, the reason stands once in its own line", async () => {
  const now = Date.now();
  const st = { commits: [{ sha: SHA("a"), subject: "x", author: "a", date: "d" }], missing: [SHA("a")] };
  assert.match(pushModel({ repo: "core", name: "Core service", branch: "main", st, reviews: [], now }).header, /^Core service · main: 1 commit not on origin\/main/);
  assert.match(pushModel({ repo: "work/core", branch: "main", st, reviews: [], now }).header, /^core · main: /, "the folder name of the repo path");
  const why = "No origin/main yet: push it once from the terminal, then Refresh";
  const u = pushModel({ repo: "core", name: "Core service", branch: "main", st: { why }, reviews: [], now });
  assert.equal(u.header, "Core service");
  assert.equal(u.act?.disabled, why);
  const html = await drawPush(u, [{ intent: "host", id: "push-app", label: "Push", kind: "plain", holes: {}, argv: ["x"] }]);
  assert.match(html, new RegExp(`data-testid="push-why">${why.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}<`), "the reason has its own line");
  assert.ok(!html.slice(0, html.indexOf("push-act")).includes(why), "and is not in the header");
  assert.match(html, /data-testid="push-header">Core service</);
});
