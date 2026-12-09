// Evidence picked from a run's artifacts (B12, step 1): the option's declarations and the items of the pick. Synthetic rows only.
import { test } from "node:test";
import assert from "node:assert/strict";
import { escapeIcons, humanSize, parsePickArtifact, pickItems, PICK_CAP, REMOVED_NOTE, runLabel } from "../src/ui/evidence.js";

const sha = (c: string) => `sha256:${c.repeat(64)}`;
const row = (name: string, o: Record<string, string> = {}) => ({ name, kind: "screenshot", test: "t-a", sha256: sha("a"), bytes: "2200000", status: "current", ...o });

test("pickArtifact: a declaration names the field, the query, the param bound to a column of the act's row, and many", () => {
  const { decls, errors } = parsePickArtifact(["evidence|runs.pkg/artifacts-of-run|run=run", "record:proof|runs.pkg/artifacts-of-test|test=test|many", "other:x|p/q|a=b"], "record");
  assert.deepEqual(errors, []);
  assert.deepEqual(decls, [
    { field: "evidence", package: "runs.pkg", query: "artifacts-of-run", param: "run", column: "run", many: false },
    { field: "proof", package: "runs.pkg", query: "artifacts-of-test", param: "test", column: "test", many: true },
  ], "another control's declaration is not this one's");
  assert.deepEqual(parsePickArtifact("evidence|p/q|run=run", "c").decls.length, 1, "a single text");
  assert.deepEqual(parsePickArtifact(undefined, "c"), { decls: [], errors: [] });
});

test("pickArtifact: a malformed declaration is refused with what is wrong and the shape", () => {
  for (const [bad, why] of [["evidence", "not that shape"], ["evidence|p|run=run", "the query is not <package>/<query>"], ["1x|p/q|run=run", "the field is not a name"], ["evidence|p/q|run", "the binding is not <param>=<column>"], ["evidence|p/q|run=run|several", "not that shape"], ["evidence|a/b/c|run=run", "the query is not <package>/<query>"]] as const) {
    const r = parsePickArtifact([bad], "c");
    assert.equal(r.decls.length, 0, bad);
    assert.match(r.errors[0] ?? "", new RegExp(why.replace(/[.*+?^${}()|[\]\\<>]/g, "\\$&")), bad);
    assert.match(r.errors[0] ?? "", /it reads "\[control:\]<field>\|<package>\/<query>\|<param>=<column>\[\|many\]"/);
  }
  assert.match(parsePickArtifact([7 as never], "c").errors[0] ?? "", /is not a text/);
});

test("items: label is the name and 8 hex, the description kind, test and size; the row's own test first, then by name; removed last under a separator", () => {
  const rows = [
    row("b.png", { sha256: sha("b") }),
    row("a.png", { sha256: sha("c"), test: "t-other" }),
    row("z.png", { sha256: sha("d") }),
    row("trace-1.zip.REMOVED", { sha256: sha("e"), kind: "run-file" }),
    row("a.png", { sha256: sha("f"), test: "t-a", bytes: "812" }),
  ];
  const p = pickItems(rows, { field: "evidence", run: "r1", many: false, optional: false, test: "t-a" });
  assert.deepEqual(p.items.map((i) => i.label), ["a.png · ffffffff", "b.png · bbbbbbbb", "z.png · dddddddd", "a.png · cccccccc", "Removed", "trace-1.zip.REMOVED · eeeeeeee"]);
  assert.equal(p.items[0]?.description, "screenshot · t-a · 812 B");
  assert.equal(p.items[1]?.description, "screenshot · t-a · 2.1 MB");
  assert.equal(p.items[0]?.value, sha("f"));
  assert.equal(p.items[0]?.detail, undefined, "no detail line: the hash is in the label");
  assert.deepEqual([p.items[4]?.kind, p.items[5]?.removed, p.items[5]?.description], ["separator", true, REMOVED_NOTE]);
  assert.equal(p.title, "Evidence for evidence · run r1");
  assert.equal(p.placeholder, "Type to filter by name");
});

test("items: two artifacts of one name differ by their hash in the label; every kind is listed", () => {
  const p = pickItems([row("shot.png", { sha256: sha("1") }), row("shot.png", { sha256: sha("2") }), row("map.json", { sha256: sha("3"), kind: "assertions-trace" })], { field: "f", run: "r", many: false, optional: false });
  assert.deepEqual(p.items.map((i) => i.label), ["map.json · 33333333", "shot.png · 11111111", "shot.png · 22222222"]);
  assert.equal(p.items[0]?.description, "assertions-trace · t-a · 2.1 MB");
});

test("items: replaced artifacts and rows without a name or a sha256 are left out; an optional field starts with (none); a list field says so", () => {
  const p = pickItems([row("old.png", { status: "replaced" }), row("", {}), row("x.png", { sha256: "nope" }), row("new.png", { sha256: sha("9") })], { field: "evidence", run: "0123456789abcdef", many: true, optional: true });
  assert.deepEqual(p.items.map((i) => [i.kind, i.label]), [["none", "(none)"], ["item", "new.png · 99999999"]]);
  assert.equal(p.title, "Evidence for evidence · run 01234567 · pick several");
});

test("items: capped at 500 with the number said; fewer than the cap says nothing of it", () => {
  const many = Array.from({ length: 812 }, (_, i) => row(`f${String(i).padStart(4, "0")}.png`, { sha256: `sha256:${i.toString(16).padStart(64, "0")}` }));
  const p = pickItems(many, { field: "e", run: "r", many: false, optional: false });
  assert.equal(p.items.length, PICK_CAP);
  assert.equal(p.placeholder, "500 of 812 shown; type to filter");
  assert.equal(pickItems(many.slice(0, 500), { field: "e", run: "r", many: false, optional: false }).placeholder, "Type to filter by name");
});

test("sizes and runs: human sizes, and a run named by its first 8 hex when it is one", () => {
  assert.deepEqual([812, 1024, 2_200_000, 5e9, -1].map(humanSize), ["812 B", "1.0 KB", "2.1 MB", "4.7 GB", ""]);
  assert.equal(runLabel("1a2b3c4d5e6f"), "1a2b3c4d");
  assert.equal(runLabel("sha256:" + "ab".repeat(32)), "abababab");
  assert.equal(runLabel("run-1"), "run-1");
});

test("pick items escape '$(' in text from other people's artifacts: VS Code would draw an icon; the backslash form shows the text as written", () => {
  const rows = [row("$(trash) shot.png", { sha256: sha("1"), kind: "$(warning) screenshot", test: "plain" })];
  const p = pickItems(rows, { field: "evidence", run: "r1", many: false, optional: false });
  const item = p.items[0] as { label: string; description?: string; name: string };
  assert.ok(item.label.startsWith("\\$(trash) shot.png · "), item.label);
  assert.equal(item.description, "\\$(warning) screenshot · plain · 2.1 MB");
  assert.equal(item.name, "$(trash) shot.png", "the name itself, which the dialog shows, is untouched");
  assert.equal(escapeIcons("a $(b) $(c)"), "a \\$(b) \\$(c)");
  assert.equal(escapeIcons("no icon (here) $ ("), "no icon (here) $ (");
});
