// D25 Q2: a commit field (reviews.ref, opens.ref) holds <repo>@<40 hex> and is picked, never typed: the declaration, the pick, the check, and
// the read-only git behind them. Names are neutral.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Problems } from "../src/problems.js";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import type { Transport } from "../src/transport/port.js";
import { FILE_HEX, FILE_ITEM, checkCommitRef, commitLabel, commitLineHtml, commitLineText, commitPickItems, commitPickTitle, noMirrorNote, commitSectionHtml, COMMIT_REF, FREE_HEX, FREE_TEXT_ITEM, isCommitField, openedCommits, parseCommitRef, parsePickCommit, type CommitCand } from "../src/ui/commits.js";
import { commitFact, recentCommits, whyGitRefused } from "../src/ui/sources.js";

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
  assert.deepEqual(o.items.slice(-3).map((i) => [i.kind, i.label]), [["separator", "gone: not on this host, so its recent commits aren't listed"], ["item", FILE_ITEM], ["item", FREE_TEXT_ITEM]]);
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

test("recent commits: a missing mirror, an empty folder and a folder with no git are 'no mirror', never an error and never the parent's history", async () => {
  const { dir } = mirrorsWith();
  for (const [repo, al] of [["missing", {}], ["empty-mirror", {}]] as const) {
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

test("recent commits: with the mirrors folder itself inside a repository, a plain folder in it is 'no mirror', not that repository's history (kton-review on #539)", async () => {
  const { dir } = mirrorsWith();
  const r = await recentCommits(join(dir, "app-mirror"), "nested", undefined, 5);
  assert.ok("why" in r, "a plain folder inside a repository is no mirror");
  assert.equal(await commitFact(join(dir, "app-mirror"), "nested", execFileSync("git", ["-C", join(dir, "app-mirror"), "rev-parse", "HEAD"], { encoding: "utf8" }).trim()), undefined);
});

test("recent commits: a branch that reads as an option is refused and runs nothing (kton-review on #539)", async () => {
  const { dir } = mirrorsWith();
  const out = join(dir, "written-by-git.txt");
  const r = await recentCommits(dir, "app-mirror", `--output=${out}`, 5);
  assert.ok("why" in r && /not plain/.test(r.why));
  assert.equal(existsSync(out), false, "git wrote no file");
});

test("SHA-256 repositories: a commit is 40 or 64 hex, one rule; 41 to 63 hex is neither", async () => {
  const h64 = "a".repeat(64);
  assert.deepEqual(parseCommitRef(`app@${h64}`), { repo: "app", sha: h64 });
  for (const n of [39, 41, 50, 63, 65]) assert.equal(parseCommitRef(`app@${"a".repeat(n)}`), undefined, String(n));
  assert.equal((await checkCommitRef(`app@${h64}`, async () => ({ subject: "s", author: "", date: "" })))?.state, "known");
  assert.equal((await checkCommitRef(`app@${"a".repeat(50)}`, async () => undefined))?.state, "short");
  assert.deepEqual(openedCommits([`kton-src:/app/x.ts?${h64}`]), [{ repo: "app", sha: h64 }]);
  const { dir } = mirrorsWith();
  assert.equal(await commitFact(dir, "app-mirror", h64), undefined, "a 64-hex id is asked for, and this SHA-1 mirror does not have it");
});

test("pick a file: |free has Pick a file… before Type something else…; a path that exists is a muted '<path> · file', anything else says nothing", async () => {
  const { items } = commitPickItems([C("waiting", "app", "a", "w", "2026-12-03T10:00:00Z")], NOW, { free: true });
  assert.deepEqual(items.slice(-2).map((i) => [i.label, i.hex]), [[FILE_ITEM, FILE_HEX], [FREE_TEXT_ITEM, FREE_HEX]]);
  assert.equal(FILE_ITEM, "Pick a file…");
  const exists = async (p: string) => p === "docs/spec a.md";
  const line = await checkCommitRef("docs/spec a.md", async () => undefined, exists);
  assert.deepEqual(line, { state: "file", chip: "docs/spec a.md" });
  assert.equal(commitLineText(line!), "docs/spec a.md · file");
  assert.match(commitLineHtml(line!), /class="ref-line muted" data-ref="file">docs\/spec a\.md · file</);
  assert.equal(await checkCommitRef("docs/missing.md", async () => undefined, exists), undefined, "a path that does not exist");
  assert.equal(await checkCommitRef("free words", async () => undefined, exists), undefined, "other text");
  for (const v of ["/etc/passwd", "../x", "a/../b", "C:\\x"]) assert.equal(await checkCommitRef(v, async () => undefined, async () => true), undefined, v);
  assert.equal(await checkCommitRef("docs/spec a.md", async () => undefined), undefined, "a host with no file check says nothing");
});

test("reviews waiting read for a pick leaves the window's problems alone; two host.json entries both answer (kton-review on #539)", async () => {
  const t = { ask: async () => ({ ok: true, value: { results: { head: { vars: [], }, results: { bindings: [] } } } }) } as unknown as Transport;
  const ui = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [] } as unknown as CompositionUi;
  const spec = (repo: string) => ({ reviews: "p/reviews", repos: [{ lane: "", repo, head: "main" }] });
  const path = {
    act: async () => "signed", open: async () => "opened", identityName: () => "qa",
    host: { config: () => ({ actions: new Map(), sources: new Map(), reviewsWaiting: new Map([["p/one", spec("down")], ["p/two", spec("up")]]) }), exec: async () => ({}), terminal: () => "opened", onChange: () => undefined },
    reviewedState: async (repo: string) => (repo === "down" ? { why: "no mirror" } : { commits: [{ sha: "c".repeat(40), subject: "up one", author: "dev", date: "2026-12-01T00:00:00Z" }], missing: [] }),
  } as unknown as ActPath;
  const area = new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  area.problems = new Problems();
  area.problems.report({ key: "repo:kept", kind: "source", where: "kept", message: "Repository kept can't be read: x", lines: ["x"] });
  const rows = await area.waitingCommits();
  assert.deepEqual(rows.map((r) => `${r.repo}@${r.commit.slice(0, 3)} ${r.title}`), ["up@ccc up one"], "the unreadable repository adds no row; the other entry answers");
  assert.deepEqual(area.problems.visible().map((p) => p.key), ["repo:kept"], "no problem added, none dropped");
});

test("isFullSha: a full id is 40 hex (SHA-1) or 64 (SHA-256), nothing in between (kton-review on #540)", async () => {
  const { isFullSha } = await import("../src/ui/commits.js");
  assert.ok(isFullSha("a".repeat(40)) && isFullSha("b".repeat(64)));
  assert.ok(!isFullSha("a".repeat(39)) && !isFullSha("a".repeat(50)) && !isFullSha("a".repeat(65)) && !isFullSha("A".repeat(40)));
});

test("the short line says the same in the dialog's text and in the page, and does not name 40 (kton-review on #540)", async () => {
  const l = await checkCommitRef("app@abc1234", async () => undefined);
  assert.equal(commitLineText(l!), "app@abc1234 · too short: a commit is the full id");
  assert.match(commitLineHtml(l!), /data-ref="short">app@abc1234 · too short: a commit is the full id<\/div>/);
});

test("multi-root: a picked path is relative to the folder that holds it, so the check looks in every workspace folder (kton-review on #540)", async () => {
  const { existsInAnyFolder } = await import("../src/ui/commits.js");
  const files = new Set(["/second::docs/only-in-second.md", "/first::a.md"]);
  const isFile = async (folder: string, path: string) => files.has(`${folder}::${path}`);
  assert.equal(await existsInAnyFolder(["/first", "/second"], "docs/only-in-second.md", isFile), true);
  assert.equal(await existsInAnyFolder(["/first", "/second"], "a.md", isFile), true);
  assert.equal(await existsInAnyFolder(["/first", "/second"], "nope.md", isFile), false);
  assert.equal(await existsInAnyFolder([], "a.md", isFile), false, "no workspace folder: no file");
});

// ---- the places that mean "a full commit id" take 64 hex too (SHA-256 repositories)

test("SHA-256: the requireReviewed review (reviewedSha) and the push block's review of a commit (reviewOfCommit) match a 64-hex id; a 50-hex one never does", async () => {
  const { reviewedSha } = await import("../src/ui/annotate.js");
  const { reviewOfCommit } = await import("../src/push.js");
  const h64 = "a".repeat(64);
  const rows = [{ approvedCommit: { value: h64.toUpperCase() }, by: { value: "river" }, when: { value: "2026-12-01T10:00:00Z" } }];
  assert.equal(reviewedSha(h64, rows), "approved by river on 2026-12-01");
  assert.equal(reviewedSha("a".repeat(50), [{ approvedCommit: { value: "a".repeat(50) } }]), "no review found");
  assert.equal(reviewOfCommit(h64, rows)?.reviewer, "river");
  assert.equal(reviewOfCommit("a".repeat(50), [{ approvedCommit: { value: "a".repeat(50) }, by: { value: "x" } }]), undefined);
});

test("SHA-256: an approval's ref <repo>@<64 hex> is read; 41 to 63 hex is not", async () => {
  const { refOf } = await import("../src/ui/annotate.js");
  assert.deepEqual(refOf(`spec@${"c".repeat(64)}`), { repo: "spec", commit: "c".repeat(64) });
  assert.deepEqual(refOf(`spec@${"c".repeat(40)}`), { repo: "spec", commit: "c".repeat(40) });
  for (const n of [39, 41, 63, 65]) assert.equal(refOf(`spec@${"c".repeat(n)}`), undefined, String(n));
});

test("SHA-256: the changes answers of full ids (40 or 64 hex) are kept across refreshes; those of a branch name are asked again", async () => {
  const { withChanges } = await import("../src/ui/annotate.js");
  const o = { repo: "repo", from: "from", to: "to", path: "path" };
  const row = (from: string, to: string) => ({ repo: { value: "app" }, from: { value: from }, to: { value: to }, path: { value: "t.ts" } });
  for (const [from, to, kept] of [["a".repeat(64), "b".repeat(64), true], ["a".repeat(40), "b".repeat(40), true], ["main", "b".repeat(64), false]] as const) {
    let calls = 0;
    const fn = async () => (calls++, { commits: [], watched: 0 });
    const answer = { head: { vars: [] }, results: { bindings: [row(from, to)] } };
    await withChanges(answer, o, fn);
    await withChanges({ ...answer, results: { bindings: [row(from, to)] } }, o, fn);
    assert.equal(calls, kept ? 1 : 2, `${from.slice(0, 4)}…`);
  }
});

test("a mirror git refuses as owned by another user is named in the note; every other no-mirror case keeps its words", async () => {
  assert.equal(whyGitRefused("fatal: detected dubious ownership in repository at '/m/app'\nTo add an exception for this directory, call:\n\n\tgit config --global --add safe.directory /m/app"), "ownership");
  assert.equal(whyGitRefused("fatal: not a git repository (or any of the parent directories): .git"), undefined);
  assert.equal(noMirrorNote("app", "ownership"), "app: git refuses this repository: owned by another user (safe.directory)");
  assert.equal(noMirrorNote("app"), "app: not on this host, so its recent commits aren't listed");
  const { items } = commitPickItems([C("waiting", "x", "a", "w", "2026-12-03T10:00:00Z")], NOW, { noMirror: [{ repo: "owned", reason: "ownership" }, { repo: "gone" }, "plain"] });
  assert.deepEqual(items.filter((i) => i.kind === "separator").slice(1).map((i) => i.label), ["owned: git refuses this repository: owned by another user (safe.directory)", "gone: not on this host, so its recent commits aren't listed", "plain: not on this host, so its recent commits aren't listed"]);
});

test("recent commits: a real git refusal for ownership (git's own test switch makes one without root) carries the reason", async () => {
  const { dir } = mirrorsWith();
  const before = process.env["GIT_TEST_ASSUME_DIFFERENT_OWNER"];
  process.env["GIT_TEST_ASSUME_DIFFERENT_OWNER"] = "1";
  try {
    const r = await recentCommits(dir, "app-mirror", undefined, 5);
    if ("commits" in r) return; // a git too old to know the switch cannot make the refusal; the pure test above pins the wording
    assert.equal((r as { reason?: string }).reason, "ownership");
  } finally {
    if (before === undefined) delete process.env["GIT_TEST_ASSUME_DIFFERENT_OWNER"];
    else process.env["GIT_TEST_ASSUME_DIFFERENT_OWNER"] = before;
  }
});

test("commit fields: decides.ref and closes.ref are commit fields beside reviews.ref and opens.ref, with the generic title (coordination 09.12.)", async () => {
  const { isCommitField, commitPickTitle } = await import("../src/ui/commits.js");
  for (const t of ["reviews", "opens", "decides", "closes"]) assert.equal(isCommitField(t, "ref"), true, t);
  assert.equal(isCommitField("decides", "answers") || isCommitField("closes", "outcome") || isCommitField("posts", "ref"), false);
  assert.equal(commitPickTitle("reviews", "ref"), "Commit to review");
  assert.equal(commitPickTitle("opens", "ref"), "Commit to open");
  assert.equal(commitPickTitle("decides", "ref"), "Pick a commit for ref");
  assert.equal(commitPickTitle("closes", "ref"), "Pick a commit for ref");
});
