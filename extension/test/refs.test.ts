// References in prose (D25): finding ids in a text, resolving them against what the window knows, the pick's groups, the compose page's button and
// live check, and the sign dialog's section.
import { test } from "node:test";
import assert from "node:assert/strict";
import { ageWords, insertionOf, isProseField, refLineText, refLinesHtml, refPickItems, refsSectionHtml, resolveFieldRefs, resolveRefs, scanRefs, type Known } from "../src/ui/refs.js";
import { composePage, signDialogBody, signDialogDetail } from "../src/ui/pages.js";
import type { SignPlan } from "../src/sign.js";

const H = (c: string) => c.repeat(64);

test("scanRefs: the forms of an id, in text order, each once; short runs only when they look like an attempt at an id", () => {
  const t = `see sha256:${H("a")} and https://kton.dev/o/${H("b")} and ${H("c")} again ${H("a")}; also abc1234 and 1a2b3c4d5e and sha256:ab12cd3`;
  assert.deepEqual(scanRefs(t).map((r) => [r.hex.slice(0, 7), r.short]), [["aaaaaaa", false], ["bbbbbbb", false], ["ccccccc", false], ["abc1234", true], ["1a2b3c4", true], ["ab12cd3", true]]);
  // never flagged: words made of hex letters, numbers and dates, 6 characters, a hex run touching a word, a 40-hex git commit id
  const quiet = `decade deadbeef 2026120912 2026-12-09 abc123 deadbeefx x1234abc ${"0123456789abcdef0123456789abcdef01234567"} version v1.2.3`;
  assert.deepEqual(scanRefs(quiet), []);
  assert.deepEqual(scanRefs(`${H("A")}`).map((r) => r.hex), [H("a")], "upper case is the same id");
  assert.deepEqual(scanRefs(`${"a".repeat(65)}`), [], "longer than an id: none of the forms");
});

test("resolveRefs: known (title and kind), unknown, and short; chips are the first 8", () => {
  const known: Known = new Map([[H("a"), { title: "Release notes", kind: "decision" }]]);
  const lines = resolveRefs(`sha256:${H("a")} ${H("b")} abc1234`, known);
  assert.deepEqual(lines, [{ chip: "aaaaaaaa", state: "known", title: "Release notes", kind: "decision" }, { chip: "bbbbbbbb", state: "unknown" }, { chip: "abc1234", state: "short" }]);
  assert.deepEqual(lines.map(refLineText), ["[aaaaaaaa] Release notes · decision", "[bbbbbbbb] not a claim or artifact this window knows", "abc1234 · too short to be an id"]);
  const html = refLinesHtml([{ chip: "aaaaaaaa", state: "known", title: "<b>x</b>", kind: "a & b" }, { chip: "bbbbbbbb", state: "unknown" }, { chip: "abc1234", state: "short" }]);
  assert.match(html, /<span class="chip" title="sha256:aaaaaaaa">\[aaaaaaaa\]<\/span> <span>&lt;b&gt;x&lt;\/b&gt;<\/span> <span class="muted">· a &amp; b<\/span>/, "escaped");
  assert.match(html, /<div class="ref-line warn" data-ref="unknown">/);
  assert.match(html, /<div class="ref-line muted" data-ref="short">abc1234 · too short to be an id<\/div>/);
  assert.equal(refsSectionHtml([]), "");
  assert.equal(refsSectionHtml(undefined), "");
  assert.match(refsSectionHtml(lines), /<h2>References in this text<\/h2>/);
});

test("the prose rule: a string field named text, note or why; the check covers those fields only, one line per distinct id in field then text order", () => {
  assert.deepEqual(["text", "note", "why", "title", "area", "lookedAt", "about"].map((n) => isProseField(n, { type: "string" })), [true, true, true, false, false, false, false]);
  assert.equal(isProseField("text", { type: "string", values: ["a"] }), false, "a field with fixed values is not prose");
  assert.equal(isProseField("text", { type: "ref" }), false);
  const known: Known = new Map([[H("a"), { title: "T", kind: "k" }]]);
  const tpl = { fields: { text: { type: "string" }, why: { type: "string" }, title: { type: "string" } } };
  const lines = resolveFieldRefs({ text: `${H("a")} ${H("b")}`, why: `${H("b")} ${H("c")}`, title: H("d") }, tpl, known);
  assert.deepEqual(lines.map((l) => l.chip), ["aaaaaaaa", "bbbbbbbb", "cccccccc"], "the title field is not scanned; b once");
});

test("refPickItems: groups in order, newest first within each, empty groups left out; label, description 'kind · age', detail 'sha256 <8>'", () => {
  const now = Date.parse("2026-12-09T12:00:00Z");
  const items = refPickItems([
    { hex: H("1"), title: "old claim", kind: "message", at: "2026-12-08T12:00:00Z", group: "claims" },
    { hex: H("2"), title: "new claim", kind: "proposal", at: "2026-12-09T10:00:00Z", group: "claims" },
    { hex: H("3"), title: "trace.zip", kind: "trace · run 1a2b3c4d", at: "2026-12-09T11:30:00Z", group: "opened" },
    { hex: H("2"), title: "dup", kind: "x", at: "2026-12-09T09:00:00Z", group: "claims" },
  ], now);
  assert.deepEqual(items.map((i) => [i.kind, i.label]), [["separator", "Opened in this view"], ["item", "trace.zip"], ["separator", "Claims here"], ["item", "new claim"], ["item", "old claim"]], "no Run artifacts group: it is empty");
  assert.deepEqual([items[1]?.description, items[1]?.detail, items[1]?.hex], ["trace · run 1a2b3c4d · 30 min", "sha256 33333333", H("3")]);
  assert.equal(items[3]?.description, "proposal · 2 h");
  assert.deepEqual([ageWords("2026-12-09T11:59:40Z", now), ageWords("2026-12-07T12:00:00Z", now), ageWords(undefined, now)], ["now", "2 d", ""]);
  assert.equal(insertionOf(H("a")), `sha256:${H("a")} `, "the full id and a space");
});

const TPL = { name: "posts", fields: { text: { type: "string" as const, required: true }, why: { type: "string" as const }, title: { type: "string" as const }, kind: { type: "enum" as const, values: ["info"] } } };

test("compose page: Insert reference… and a live-check area under each prose field only; the script checks after 600 ms and asks the host for the pick; no inline style", () => {
  const html = composePage(TPL, "N", { values: {} });
  assert.deepEqual([...html.matchAll(/data-insert="([^"]+)"/g)].map((m) => m[1]), ["text", "why"]);
  assert.match(html, /<button type="button" class="ghost small" data-insert="text" data-testid="insert-text">Insert reference…<\/button>/);
  assert.match(html, /data-refs-for="text"/);
  assert.doesNotMatch(html, /data-refs-for="title"|data-refs-for="about"|data-refs-for="kind"/);
  assert.match(html, /setTimeout\(\(\)=>vscode\.postMessage\(\{kind:'refs'[\s\S]*?\}\),600\)/);
  assert.match(html, /kind:'insert'/);
  assert.doesNotMatch(html.replace(/<style[\s\S]*?<\/style>|<script[\s\S]*?<\/script>/g, ""), / style=/);
  const withRefs = composePage(TPL, "N", { values: { text: "x" }, refs: { text: [{ chip: "aaaaaaaa", state: "unknown" }] } });
  assert.match(withRefs, /data-refs-for="text"[^>]*><div class="ref-line warn"/, "a re-drawn page shows the lines at once");
});

const PLAN = { control: { package: "p", name: "c", title: "Post" }, template: "posts", subject: `sha256:${H("9")}`, fields: { text: "x" }, as: "me", keyRole: "person", needsDialog: true, footer: "f", rules: "r", expect: {}, digest: "d", shown: {} } as unknown as SignPlan;
const SIGNER = { verified: true as const, keyId: "k", name: "me", tier: "self" };

test("the sign dialog: 'References in this text' under the text, one line per id, in the detail and the page; none without ids; the plan's digest is not touched", () => {
  const refs = [{ chip: "aaaaaaaa", state: "known" as const, title: "Release notes", kind: "decision" }, { chip: "bbbbbbbb", state: "unknown" as const }, { chip: "abc1234", state: "short" as const }];
  const withRefs = { ...PLAN, references: refs };
  const detail = signDialogDetail(withRefs, SIGNER);
  assert.match(detail, /References in this text:\n {2}\[aaaaaaaa\] Release notes · decision\n {2}\[bbbbbbbb\] not a claim or artifact this window knows\n {2}abc1234 · too short to be an id\nSigns with:/);
  assert.match(signDialogBody(withRefs, SIGNER, "t"), /<section class="blk" data-testid="references"><h2>References in this text<\/h2>/);
  assert.doesNotMatch(signDialogDetail(PLAN, SIGNER), /References in this text/);
  assert.doesNotMatch(signDialogBody(PLAN, SIGNER, "t"), /data-testid="references"/);
  assert.equal(withRefs.digest, PLAN.digest);
});

test("compose page: a ref field has Pick… beside it, its picked name before it, and a check area; the name shows when the page is drawn with one; about and prose fields have no Pick…", () => {
  const tpl = { name: "posts", fields: { text: { type: "string" as const, required: true }, cites: { type: "ref" as const } } };
  const html = composePage(tpl, "N", { values: { cites: `sha256:${H("a")}` }, picked: { cites: "Release notes" } });
  assert.deepEqual([...html.matchAll(/data-pick="([^"]+)"/g)].map((m) => m[1]), ["cites"]);
  assert.match(html, /<span class="evlabel" data-picked-for="cites" data-testid="picked-cites">Release notes<\/span><input type="text" data-field="cites" data-reffield/, "the name first, then the field");
  assert.match(html, /data-testid="pick-cites">Pick…<\/button>/);
  assert.match(html, /data-refs-for="cites"/);
  assert.match(html, /m\.type==='fill'/, "the page fills the field from the host's answer");
  assert.doesNotMatch(html, /data-pick="about"|data-refs-for="about"/);
  assert.doesNotMatch(html.replace(/<style[\s\S]*?<\/style>|<script[\s\S]*?<\/script>/g, ""), / style=/);
});

test("OpenedRefs: newest first, one per id, capped, in memory; the pick escapes '$(' in titles and kinds from others' text", async () => {
  const { OpenedRefs, escapeIcons } = await import("../src/ui/refs.js");
  const s = new OpenedRefs(3);
  for (const c of ["1", "2", "3", "4", "2"]) s.add({ hex: H(c), title: `t${c}`, kind: "k", group: "opened" });
  assert.deepEqual(s.items().map((x) => x.title), ["t2", "t4", "t3"], "newest first, 2 once, the oldest dropped at 3");
  const items = refPickItems([{ hex: H("1"), title: "$(trash) notes", kind: "$(warning) decision", group: "claims" }], 0);
  assert.equal(items[1]?.label, "\\$(trash) notes");
  assert.equal(items[1]?.description, "\\$(warning) decision");
  assert.equal(items[1]?.detail, `sha256 ${"1".repeat(8)}`);
  assert.equal(escapeIcons("a $(b)"), "a \\$(b)");
});
