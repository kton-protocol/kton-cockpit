// W8 phase 2: the element marker's decisions, over a real temp git repository (two commits) and a fake lines query.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { elementMark, isElementIri, LINES_TEXT, type LinesDeps } from "../src/approval-lines.js";
import { approvalLinesOf, linesOf, refOf, sameRepo } from "../src/ui/annotate.js";
import { headCommit, textAtCommit } from "../src/ui/sources.js";

const ELEMENT = "https://example.org/spec/req-7";
const CFG = { package: "spec.lines", query: "element-lines", repo: "spec-repo" };

function repo(): { mirrors: string; c0: string; c1: string; c2: string } {
  const mirrors = mkdtempSync(join(tmpdir(), "mirrors-"));
  const dir = join(mirrors, "spec-repo");
  mkdirSync(dir);
  const git = (...a: string[]) => execFileSync("git", ["-C", dir, "-c", "user.email=q@example.org", "-c", "user.name=q", ...a], { encoding: "utf8" }).trim();
  git("init", "-q");
  writeFileSync(join(dir, "a.md"), "title\nreq text one\nreq text two\nend\n");
  git("add", "-A");
  git("commit", "-qm", "first");
  const c0 = git("rev-parse", "HEAD");
  // the same lines, moved down by two lines
  writeFileSync(join(dir, "a.md"), "title\nnew intro\nmore intro\nreq text one\nreq text two\nend\n");
  git("commit", "-qam", "moved");
  const c1 = git("rev-parse", "HEAD");
  // the lines changed
  writeFileSync(join(dir, "a.md"), "title\nnew intro\nmore intro\nreq text ONE\nreq text two\nend\n");
  git("commit", "-qam", "changed");
  return { mirrors, c0, c1, c2: git("rev-parse", "HEAD") };
}

/** The lines query as the package would answer it for these commits. */
const linesAt = (at: Record<string, Array<Record<string, string>>>) => async (_p: string, _q: string, _e: string, commit: string) => at[commit] ?? [];

test("changed: the lines differ at HEAD from the approved commit; unchanged: nothing; moved but the same text: nothing", async () => {
  const r = repo();
  const deps = (lines: LinesDeps["lines"]): LinesDeps => ({ lines, head: (repoName) => headCommit(r.mirrors, repoName), text: (repoName, c, p) => textAtCommit(r.mirrors, repoName, c, p) });
  const day = async () => "05.12.";
  // HEAD is c2; the approver read c0 where the element was on lines 2-3, now on 4-5 with "ONE" changed
  const changed = await elementMark(deps(linesAt({ [r.c0]: [{ path: "a.md", line: "2", lineEnd: "3" }], [r.c2]: [{ path: "a.md", line: "4", lineEnd: "5" }] })), CFG, { ref: `spec-repo@${r.c0}`, about: ELEMENT, signer: "alice", day });
  assert.deepEqual(changed, { text: "changed since", tip: LINES_TEXT.tip("alice", r.c0.slice(0, 7), "05.12.", "a.md", 4, 5) });
  assert.equal(changed?.tip, `Changed since alice approved it at ${r.c0.slice(0, 7)} on 05.12.: a.md lines 4-5 · open the approval`);
  // the head is c1, where the same two lines are on 4-5 (moved down, not changed)
  const same = await elementMark({ ...deps(linesAt({ [r.c0]: [{ path: "a.md", line: "2", lineEnd: "3" }], [r.c1]: [{ path: "a.md", line: "4", lineEnd: "5" }] })), head: async () => r.c1 }, CFG, { ref: `spec-repo@${r.c0}`, about: ELEMENT, signer: "alice", day });
  assert.equal(same, undefined, "the lines moved but read the same: nothing");
  // unchanged: the head is the commit that was read
  assert.equal(await elementMark(deps(linesAt({})), CFG, { ref: `spec-repo@${r.c2}`, about: ELEMENT, signer: "a", day }), undefined);
});

test("nothing is said when a row, the ref, the checkout, the repo or the path is missing or wrong", async () => {
  const r = repo();
  const ok: LinesDeps = { lines: linesAt({ [r.c0]: [{ path: "a.md", line: "2", lineEnd: "3" }], [r.c2]: [{ path: "a.md", line: "4", lineEnd: "5" }] }), head: (n) => headCommit(r.mirrors, n), text: (n, c, p) => textAtCommit(r.mirrors, n, c, p) };
  const day = async () => "";
  const input = { ref: `spec-repo@${r.c0}`, about: ELEMENT, signer: "a", day };
  assert.ok(await elementMark(ok, CFG, input), "the baseline says it changed");
  assert.equal(await elementMark({ ...ok, lines: linesAt({ [r.c2]: [{ path: "a.md", line: "4", lineEnd: "5" }] }) }, CFG, input), undefined, "no row at the approved commit: no set then");
  // the approver read lines and the element is not found at HEAD (a not-found row): rewritten or removed, which is the change
  const gone = await elementMark({ ...ok, lines: linesAt({ [r.c0]: [{ path: "a.md", line: "2", lineEnd: "3" }], [r.c2]: [{ path: "a.md" }] }) }, CFG, input);
  assert.equal(gone?.text, LINES_TEXT.changed, "a not-found row at HEAD after lines at the approved commit: changed since");
  assert.match(gone?.tip ?? "", /no longer found in a\.md at [0-9a-f]{7} \(rewritten or removed\)/);
  assert.equal(await elementMark({ ...ok, lines: linesAt({ [r.c0]: [{ path: "a.md", line: "2", lineEnd: "3" }] }) }, CFG, input), undefined, "no row at HEAD at all: no set read there, nothing can be said");
  assert.equal(await elementMark({ ...ok, lines: linesAt({ [r.c0]: [{ path: "a.md" }], [r.c2]: [{ path: "a.md", line: "4", lineEnd: "5" }] }) }, CFG, input), undefined, "not found at the approved commit: nothing");
  assert.equal(await elementMark(ok, CFG, { ...input, ref: undefined }), undefined, "no ref");
  assert.equal(await elementMark(ok, CFG, { ...input, ref: "spec-repo@abc" }), undefined, "a malformed ref");
  assert.equal(await elementMark(ok, CFG, { ...input, ref: `other-repo@${r.c0}` }), undefined, "a ref for another repository is no guess");
  assert.equal(await elementMark({ ...ok, head: async () => undefined }, CFG, input), undefined, "no checkout");
  assert.equal(await elementMark(ok, CFG, { ...input, about: "https://kton.dev/o/" + "a".repeat(64) }), undefined, "a claim is no element");
  assert.equal(await elementMark(ok, CFG, { ...input, about: undefined }), undefined);
  // a path with ".." is refused by the source reader: no text, nothing said
  assert.equal(await elementMark({ ...ok, lines: linesAt({ [r.c0]: [{ path: "../a.md", line: "2" }], [r.c2]: [{ path: "a.md", line: "4" }] }) }, CFG, input), undefined);
  assert.equal(await textAtCommit(r.mirrors, "spec-repo", r.c0, "../a.md"), undefined);
  assert.equal(await textAtCommit(r.mirrors, "spec-repo", r.c0, "/etc/passwd"), undefined);
});

test("the option, the ref and the lines are parsed strictly", () => {
  assert.deepEqual(approvalLinesOf({ approvalLines: "spec.lines/element-lines|spec-repo" }), { package: "spec.lines", query: "element-lines", repo: "spec-repo" });
  for (const bad of ["spec.lines|spec-repo", "spec.lines/q", "a/b|", "a/b|../x", 7, undefined]) assert.equal(approvalLinesOf({ approvalLines: bad }), undefined, String(bad));
  assert.deepEqual(refOf("org/repo@" + "a".repeat(40)), { repo: "org/repo", commit: "a".repeat(40) });
  assert.equal(refOf("repo@" + "a".repeat(39)), undefined);
  assert.equal(sameRepo("org/Spec-Repo", "spec-repo"), true);
  assert.equal(sameRepo("other", "spec-repo"), false);
  assert.deepEqual(linesOf("a\nb\nc\n", 2, 3), ["b", "c"]);
  assert.equal(linesOf("a\nb\n", 3), undefined);
  assert.equal(isElementIri("https://example.org/x"), true);
  assert.equal(isElementIri("https://kton.dev/o/" + "a".repeat(64)), false);
});

test("a broken lines answer is not a not-found one: a malformed `line` says nothing, an absent or empty one says changed, a malformed lineEnd is as before", async () => {
  const r = repo();
  const base: LinesDeps = { lines: linesAt({}), head: (n) => headCommit(r.mirrors, n), text: (n, c, p) => textAtCommit(r.mirrors, n, c, p) };
  const day = async () => "";
  const input = { ref: `spec-repo@${r.c0}`, about: ELEMENT, signer: "a", day };
  const was: Array<Record<string, string>> = [{ path: "a.md", line: "2", lineEnd: "3" }];
  const at = (head: Array<Record<string, string>>, then = was): LinesDeps => ({ ...base, lines: linesAt({ [r.c0]: then, [r.c2]: head }) });
  for (const bad of ["x", "0", "-3", "2.5"]) {
    assert.equal(await elementMark(at([{ path: "a.md", line: bad }]), CFG, input), undefined, `a head row with line ${JSON.stringify(bad)} says nothing`);
    assert.equal(await elementMark(at([{ path: "a.md", line: bad }, { path: "b.md", line: "" }]), CFG, input), undefined, "one broken row among not-found rows: nothing is concluded");
    assert.equal(await elementMark(at([{ path: "a.md", line: "4", lineEnd: "5" }], [{ path: "a.md", line: bad }]), CFG, input), undefined, `a malformed line at the approved commit ${JSON.stringify(bad)} is not read as not-found`);
  }
  assert.equal((await elementMark(at([{ path: "a.md" }]), CFG, input))?.text, LINES_TEXT.changed, "a head row with the line absent: changed");
  assert.equal((await elementMark(at([{ path: "a.md", line: "" }]), CFG, input))?.text, LINES_TEXT.changed, "an empty line is unbound too");
  // a malformed lineEnd keeps today's handling: the element is the one line
  assert.equal((await elementMark(at([{ path: "a.md", line: "4", lineEnd: "zz" }]), CFG, input))?.text, LINES_TEXT.changed, "read as the one line 4, which differs from the approved lines");
});
