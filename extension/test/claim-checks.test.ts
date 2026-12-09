// A package's check shown on the Claim page: which entries apply, the rows normalized and capped, and the page for each state.
import { test } from "node:test";
import assert from "node:assert/strict";
import { CHECK_SLOT, CHECKS_PER_ENTRY, CHECKS_PER_PAGE, capPage, checkEntriesFor, normalizeCheckRows, type ChecksState } from "../src/ui/claim-checks.js";
import { claimPage, type ClaimView } from "../src/ui/claim.js";
import { claimSubject } from "../src/ui/controller.js";
import type { SlotEntry } from "../src/packages/model.js";

const H = (c: string) => c.repeat(64);
const entry = (o: Partial<SlotEntry> & { file: string }): SlotEntry => ({ package: "p", revision: "r", slot: CHECK_SLOT, label: "L", query: "q", when: { kind: "claim" }, ...o }) as SlotEntry;

test("selection: claim-check entries with when.kind claim and a query; when.type matches as for every entry; ordered", () => {
  const es = [
    entry({ file: "b", package: "z", label: "Z" }),
    entry({ file: "a", package: "a", order: 2 }),
    entry({ file: "t", package: "a", when: { kind: "claim", type: "lab:thing" }, order: 1 }),
    entry({ file: "o", package: "a", when: { kind: "claim", type: "lab:other" } }),
    entry({ file: "s", package: "a", when: { kind: "scope" } }),
    { ...entry({ file: "n", package: "a" }), query: "" },
    entry({ file: "v", package: "a", slot: "record-view" }),
  ];
  assert.deepEqual(checkEntriesFor(es, claimSubject(`https://kton.dev/o/${H("1")}`, "lab:thing")).map((e) => `${e.package}/${e.file}`), ["z/b", "a/t", "a/a"]);
  assert.deepEqual(checkEntriesFor(es, claimSubject(`https://kton.dev/o/${H("1")}`)).map((e) => `${e.package}/${e.file}`), ["z/b", "a/a"], "a typed entry needs a claim of that type; no type applies to every claim");
});

test("rows: problem required; other columns optional; another claim's row dropped; identical rows once; the field by its local name", () => {
  const me = H("a");
  const r = normalizeCheckRows([
    { problem: "wrong-template", detail: "d", field: "https://x/v/runClaim", value: "v", claim: `https://kton.dev/o/${me}`, template: "t" },
    { problem: "wrong-template", detail: "d", field: "runClaim", value: "v", claim: `sha256:${me}` },
    { problem: "", detail: "no problem" },
    { detail: "no problem column" },
    { problem: "other-run", claim: `https://kton.dev/o/${H("b")}` },
    { problem: "not-a-claim", claim: "garbage" },
    { problem: "replaced", label: "Replaced" },
  ], me);
  assert.deepEqual(r.rows, [{ problem: "wrong-template", detail: "d", field: "runClaim", value: "v" }, { problem: "replaced", label: "Replaced" }]);
  assert.equal(r.total, 2);
});

test("caps: 50 per entry with the total kept; 200 per page across entries in order", () => {
  const many = Array.from({ length: 120 }, (_, i) => ({ problem: "p", detail: `d${i}` }));
  const r = normalizeCheckRows(many, H("a"));
  assert.deepEqual([r.rows.length, r.total, CHECKS_PER_ENTRY], [50, 120, 50]);
  const ok = (n: number) => ({ status: "ok" as const, rows: r.rows.slice(0, n), total: 120 });
  const page = capPage({ entries: [{ label: "A", state: ok(50) }, { label: "B", state: ok(50) }, { label: "C", state: ok(50) }, { label: "D", state: ok(50) }, { label: "E", state: ok(50) }] });
  assert.deepEqual(page.entries.map((e) => (e.state.status === "ok" ? e.state.rows.length : -1)), [50, 50, 50, 50, 0]);
  assert.equal(CHECKS_PER_PAGE, 200);
});

const F = "https://kton.dev/v/lab/";
const view = (checks?: ChecksState, over: Partial<ClaimView> = {}): ClaimView => ({
  id: `sha256:${H("5")}`, meta: { c: `https://kton.dev/o/${H("5")}`, tpl: "https://example.org/v/run", from: "s", when: "2026-12-06T12:00:00Z" },
  fields: [{ p: `${F}answers`, o: `sha256:${H("7")}`, ref: true, rt: "A claim" }, { p: `${F}unit`, o: "u1" }, { p: `${F}hidden`, o: "x" }], related: [], now: Date.parse("2026-12-08T12:00:00Z"), ...(checks ? { checks } : {}), ...over,
});
const full = (c?: ChecksState) => claimPage(view(c), "n0nce");
// the page body: no style block, no script (their rules and handlers name the same test ids)
const html = (c?: ChecksState) => full(c).replace(/<style[\s\S]*?<\/style>|<script[\s\S]*?<\/script>/g, "");

test("page: no check applies, no answer line and no section; the page is as before", () => {
  const a = html(), b = html({ entries: [] });
  assert.equal(a, b);
  assert.doesNotMatch(a, /data-testid="checks"|check-answer|check-again/);
});

test("page: a problem with a matching field goes under that field with the bar; the answer line is under the meta; the section follows References", () => {
  const p = html({ entries: [{ label: "Refs", state: { status: "ok", total: 2, rows: [{ problem: "wrong-template", label: "Wrong kind", detail: "needs a run", field: "unit" }, { problem: "not-a-claim", field: "answers" }] } }] });
  assert.match(p, /data-testid="claim-meta"[\s\S]*data-testid="check-answer"><a href="#" data-check-first>2 problems found by Refs<\/a>/);
  assert.match(p, /<div class="chk-field" data-testid="check-field" data-field="unit"><div class="ln">[\s\S]*?<\/div><div class="chk" data-testid="check-problem">⚠ Wrong kind: needs a run<\/div><\/div>/);
  assert.match(p, /data-field="answers"[\s\S]*⚠ <code>not-a-claim<\/code><\/div>/, "no label: the code as given, in mono");
  assert.ok(p.indexOf("<h2>References</h2>") < p.indexOf('data-testid="checks"'), "the section is after References");
  assert.doesNotMatch(p.slice(p.indexOf('data-testid="checks"'), p.indexOf("</section>")), /check-problem/, "both placed: none loose in the section");
  assert.match(p, /data-testid="check-again"/);
});

test("page: rows without a matching field stay in the section, first, before the muted lines; the cut says showing N of M", () => {
  const p = html({ entries: [{ label: "A", state: { status: "ok", total: 9, rows: [{ problem: "x", detail: "nofield" }, { problem: "y", field: "hidden-in-all-fields" }, { problem: "z", field: "missing" }] } }, { label: "B", state: { status: "ok", rows: [], total: 0 } }] });
  const sec = p.slice(p.indexOf('data-testid="checks"'), p.indexOf("</section>"));
  assert.equal((sec.match(/data-testid="check-problem"/g) ?? []).length, 3);
  assert.ok(sec.indexOf("check-problem") < sec.indexOf("check-clean"));
  assert.match(sec, /B: checked, no problems/);
  assert.match(sec, /showing 3 of 9 problems \(A\)/);
});

test("page: a clean check, a failed check and a running check are muted lines, never a problem; no answer line", () => {
  const p = html({ entries: [{ label: "A", state: { status: "ok", rows: [], total: 0 } }, { label: "B", state: { status: "failed", why: "timed out after 20 s" } }, { label: "C", state: { status: "running" } }] });
  assert.match(p, /<div class="muted" data-testid="check-clean">A: checked, no problems/);
  assert.match(p, /<div class="muted" data-testid="check-not-run" title="timed out after 20 s">B: check not run: timed out after 20 s/);
  assert.match(p, /<div class="muted" data-testid="check-running">C: checking…/);
  assert.doesNotMatch(p, /check-problem|check-answer|chk-field/);
});

test("page: everything from a package is escaped and hashes are chips; the click handlers are in the script; no inline style", () => {
  const raw = full({ entries: [{ label: "x", state: { status: "ok", total: 1, rows: [{ problem: "p" }] } }] });
  assert.match(raw, /data-check-first/);
  assert.match(raw, /kind:'check-again'/);
  assert.match(raw, /scrollIntoView/);
  assert.ok(!/ style=/.test(raw));
  const p = html({ entries: [{ label: "<b>L</b>", state: { status: "ok", total: 1, rows: [{ problem: "<i>", label: "<s>x</s>", detail: `see sha256:${H("c")} <u>`, value: "<v>" }] } }] });
  assert.ok(!p.includes("<b>L</b>") && !p.includes("<s>x</s>") && !p.includes("<u>") && !p.includes("<v>"));
  assert.match(p, /&lt;s&gt;x&lt;\/s&gt;: see <span class="hash/);
});

test("rows: the claim column is compared by hex, in the IRI, sha256: or bare form", () => {
  const me = H("a");
  const r = normalizeCheckRows([`https://kton.dev/o/${me}`, `sha256:${me}`, me.toUpperCase(), `https://kton.dev/o/${H("b")}`, `sha256:${H("b")}`, H("b")].map((claim, i) => ({ problem: "p", detail: String(i), claim })), me);
  assert.deepEqual(r.rows.map((x) => x.detail), ["0", "1", "2"]);
});
