// D25 Q2: a commit field (reviews.ref, opens.ref) holds <repo>@<40 hex> and is picked, never typed: the declaration, the pick, the check, and
// the read-only git behind them. Names are neutral.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { checkCommitRef, commitLabel, commitLineHtml, commitLineText, commitPickItems, commitPickTitle, commitSectionHtml, COMMIT_REF, FREE_HEX, FREE_TEXT_ITEM, isCommitField, openedCommits, parseCommitRef, parsePickCommit, type CommitCand } from "../src/ui/commits.js";
import { commitFact, recentCommits } from "../src/ui/sources.js";

const H = (c: string) => c.repeat(40);

test("the commit reference is <repo>@<40 hex> in one place: a short id, a URL, a path and an upper-case id are not one", () => {
  assert.deepEqual(parseCommitRef(`x-core@${H("a")}`), { repo: "x-core", sha: H("a") });
  assert.deepEqual(parseCommitRef(`  app@${H("0")}  `), { repo: "app", sha: H("0") });
  for (const bad of ["app@abc1234", `https://host/app@${H("a")}`, `app@${H("A")}`, "docs/spec.md", `@${H("a")}`, `app@${H("a")}0`, ""]) assert.equal(parseCommitRef(bad), undefined, bad);
  assert.equal(COMMIT_REF.test(`a.b_c-d@${H("1")}`), true);
});

test("pickCommit: the declaration reads field, repo=, commit=, recent, free; a control prefix limits it; a bad one says what is wrong", () => {
  assert.deepEqual(parsePickCommit(["ref|repo=repo|commit=commit|recent|free"], "reviews").decls, [{ field: "ref", repo: "repo", commit: "commit", recent: true, free: true }]);
  assert.deepEqual(parsePickCommit("ref", "reviews").decls, [{ field: "ref", recent: false, free: false }]);
  assert.deepEqual(parsePickCommit(["reviews:ref|repo=r", "opens:ref"], "reviews").decls.map((d) => d.field + (d.repo ?? "")), ["refr"], "another control's entry is not ours");
  assert.match(parsePickCommit(["ref|nonsense"], "c").errors[0] ?? "", /repo=<column>, commit=<column>, recent or free/);
  assert.match(parsePickCommit(["1bad"], "c").errors[0] ?? "", /not a name/);
  assert.match(parsePickCommit([5], "c").errors[0] ?? "", /not a text/);
  assert.deepEqual(parsePickCommit(undefined, "c"), { decls: [], errors: [] });
});

const C = (group: CommitCand["group"], repo: string, c: string, subject: string, date: string, review?: string): CommitCand => ({ group, repo, sha: H(c), subject, author: "dev", date, ...(review ? { review } : {}) });
const NOW = Date.parse("2026-12-03T12:00:00Z");

test("pick items: On this row, Waiting for review, Opened in this view, then Recent in <repo>; newest first, a commit once, empty groups left out, the item layout", () => {
  const { items, preselect } = commitPickItems([
    C("recent", "app", "a", "same as row", "2026-12-01T00:00:00Z"),
    C("recent", "app", "d", "older", "2026-11-01T00:00:00Z"),
    C("recent", "app", "e", "newer", "2026-12-02T00:00:00Z"),
    C("opened", "app", "c", "opened one", "2026-12-01T00:00:00Z"),
    C("waiting", "app", "b", "wait old", "2026-11-30T10:00:00Z", "not reviewed"),
    C("waiting", "app", "f", "wait new", "2026-12-03T10:00:00Z", "reviewed"),
    C("row", "app", "a", "on the row", "2026-12-01T00:00:00Z"),
  ], NOW);
  assert.deepEqual(items.map((i) => (i.kind === "separator" ? `== ${i.label}` : i.label)), ["== On this row", "on the row", "== Waiting for review", "wait new", "wait old", "== Opened in this view", "opened one", "== Recent in app", "newer", "older"]);
  const wn = items.find((i) => i.label === "wait new");
  assert.equal(wn?.description, "app · dev · 2 h");
  assert.equal(wn?.detail, "app@fffffff · reviewed");
  assert.equal(wn?.hex, `app@${H("f")}`);
  assert.equal(preselect, `app@${H("a")}`, "one commit on the row: preselected");
});

test("pick items: two commits on the row preselect nothing; a repo with no mirror gets the muted note; |free ends with Type something else…; no Recent group unless candidates say so", () => {
  const two = commitPickItems([C("row", "app", "a", "one", ""), C("row", "app", "b", "two", "")], NOW);
  assert.equal(two.preselect, undefined);
  assert.deepEqual(two.items.map((i) => i.label), ["On this row", "one", "two"], "row order is the declared order");
  const o = commitPickItems([C("waiting", "app", "a", "w", "2026-12-03T10:00:00Z")], NOW, { noMirror: ["gone"], free: true });
  assert.deepEqual(o.items.slice(-2).map((i) => [i.kind, i.label]), [["separator", "gone: not on this host, so its recent commits aren't listed"], ["item", FREE_TEXT_ITEM]]);
  assert.equal(o.items.at(-1)?.hex, FREE_HEX);
  assert.equal(o.items.some((i) => /^Recent/.test(i.label)), false);
});

test("pick items: a subject that carries $(icon) is escaped; an empty subject shows repo@7 hex", () => {
  const { items } = commitPickItems([C("waiting", "app", "a", "fix $(alert) now", "2026-12-03T10:00:00Z"), C("waiting", "app", "b", "", "2026-12-03T09:00:00Z")], NOW);
  assert.equal(items.find((i) => i.kind === "item")?.label, "fix \\$(alert) now");
  assert.equal(items.at(-1)?.label, "app@bbbbbbb");
});

test("labels and titles: name first (subject · repo@7 hex), the title from the field, the generic one otherwise", () => {
  assert.equal(commitLabel({ repo: "d19-app", sha: `318ebf9${"0".repeat(33)}`, subject: "app: parse lane config" }), "app: parse lane config · d19-app@318ebf9");
  assert.equal(commitLabel({ repo: "app", sha: H("a") }), "app@aaaaaaa");
  assert.equal(commitPickTitle("reviews", "ref"), "Commit to review");
  assert.equal(commitPickTitle("opens", "ref"), "Commit to open");
  assert.equal(commitPickTitle("other", "ref"), "Pick a commit for ref");
  assert.equal(isCommitField("reviews", "ref") && isCommitField("opens", "ref"), true);
  assert.equal(isCommitField("reviews", "text") || isCommitField("posts", "ref"), false);
});

test("the check: a readable commit is a line with its subject; one this host cannot read is the warning; a short id is too short; other text says nothing", async () => {
  const facts = async (repo: string, sha: string) => (sha === H("a") ? { subject: "parse lane config", author: "dev", date: "2026-12-01T10:00:00Z" } : undefined);
  const ok = await checkCommitRef(`app@${H("a")}`, facts);
  assert.deepEqual(ok, { state: "known", chip: "app@aaaaaaa", subject: "parse lane config", detail: "app · dev · 2026-12-01" });
  assert.equal(commitLineText(ok!), "[app@aaaaaaa] parse lane config · app · dev · 2026-12-01");
  const gone = await checkCommitRef(`app@${H("b")}`, facts);
  assert.equal(gone?.state, "unreadable");
  assert.equal(commitLineText(gone!), "app@bbbbbbb can't be read on this host");
  assert.match(commitLineHtml(gone!), /class="ref-line warn" data-ref="unreadable"><span class="chip">\[app@bbbbbbb\]<\/span> can't be read on this host/);
  assert.equal((await checkCommitRef("app@abc1234", facts))?.state, "short");
  for (const other of ["docs/spec.md", "https://host/x", "free words", ""]) assert.equal(await checkCommitRef(other, facts), undefined, other);
  assert.match(commitSectionHtml(ok), /<h2>Commit referenced<\/h2>.*parse lane config/);
  assert.equal(commitSectionHtml(undefined), "");
});

test("opened commits: only kton-src references at a full commit id, once each", () => {
  const r = [`kton-src:/app/src/a%20b.ts?${H("a")}#L3`, `kton-src:/app/x.ts?${H("a")}&diff`, `kton-src:/lib/y.ts?${H("b")}`, "kton-src:/app/z.ts?abc1234", "kton-art:/run/a.png?sha256:x"];
  assert.deepEqual(openedCommits(r), [{ repo: "app", sha: H("a") }, { repo: "lib", sha: H("b") }]);
});

// ---- the git behind it: a fixture mirror made here, read only

function mirrorsWith(): { dir: string; shas: string[] } {
  const dir = mkdtempSync(join(tmpdir(), "kton-mirrors-"));
  const g = (cwd: string, ...a: string[]) => execFileSync("git", a, { cwd, encoding: "utf8", env: { ...process.env, GIT_AUTHOR_NAME: "dev", GIT_AUTHOR_EMAIL: "d@example.test", GIT_COMMITTER_NAME: "dev", GIT_COMMITTER_EMAIL: "d@example.test", GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_SYSTEM: "/dev/null" } }).trim();
  const repo = join(dir, "app-mirror");
  mkdirSync(repo);
  g(repo, "init", "-q", "-b", "main");
  const shas: string[] = [];
  for (const [i, subject] of ["first", "second", "third"].entries()) {
    writeFileSync(join(repo, "f.txt"), String(i));
    g(repo, "add", "f.txt");
    g(repo, "commit", "-q", "-m", subject, "--date", `2026-12-0${i + 1}T10:00:00Z`);
    shas.push(g(repo, "rev-parse", "HEAD"));
  }
  g(repo, "branch", "side");
  mkdirSync(join(dir, "empty-mirror"));
  // a folder with no git of its own inside another repository: never that repository's history
  mkdirSync(join(repo, "nested"));
  return { dir, shas };
}

test("recent commits: the newest of a mirror, an alias finds the folder, a branch limits it, read only", async () => {
  const { dir, shas } = mirrorsWith();
  const r = await recentCommits(dir, "core", "main", 2, { core: "app-mirror" });
  assert.ok("commits" in r);
  assert.deepEqual(r.commits.map((c) => c.subject), ["third", "second"]);
  assert.equal(r.commits[0]?.sha, shas[2]);
  assert.equal(r.commits[0]?.author, "dev");
  const all = await recentCommits(dir, "app-mirror", undefined, 10);
  assert.ok("commits" in all && all.commits.length === 3);
  const bad = await recentCommits(dir, "app-mirror", "nope", 5);
  assert.ok("why" in bad && /no branch of app-mirror/.test(bad.why));
  assert.ok("why" in (await recentCommits(dir, "app-mirror", "../x", 5)));
});

test("recent commits: a missing mirror, an empty folder and a folder inside another repository are 'no mirror', never an error and never the parent's history", async () => {
  const { dir } = mirrorsWith();
  for (const [repo, al] of [["missing", {}], ["empty-mirror", {}], ["nested", { nested: "app-mirror/nested" }]] as const) {
    const r = await recentCommits(dir, repo, undefined, 5, al);
    assert.ok("why" in r, repo);
    assert.match((r as { why: string }).why, /has no mirror here/, repo);
  }
  assert.ok("why" in (await recentCommits("", "app-mirror", undefined, 5)), "no kton.sources.dir");
  assert.ok("why" in (await recentCommits(dir, "../etc", undefined, 5)), "a plain folder name only");
});

test("commit fact: a full id of the mirror is read; an unknown one, a short one and an empty mirror are undefined", async () => {
  const { dir, shas } = mirrorsWith();
  const f = await commitFact(dir, "app-mirror", shas[1] as string);
  assert.equal(f?.subject, "second");
  assert.equal(await commitFact(dir, "app-mirror", H("e")), undefined);
  assert.equal(await commitFact(dir, "app-mirror", (shas[1] as string).slice(0, 7)), undefined);
  assert.equal(await commitFact(dir, "empty-mirror", shas[1] as string), undefined);
});

test("the rows viewer declares pickCommit as a set of literals (the planner test over every option then plans it)", async () => {
  const { readFileSync } = await import("node:fs");
  const spec = JSON.parse(readFileSync(join(process.cwd(), "media", "workbench", "viewers", "rows", "viewer.json"), "utf8")) as { accepts: Record<string, unknown> };
  assert.deepEqual(spec.accepts["pickCommit"], { set: "literal" });
});
