// Assertion marks on the trace (B5, step 4): the mapping used only when its hashes match the claims, the time fallback, the marks on
// call rows and on the time strip, and where t starts. Synthetic records only.
import { test } from "node:test";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { join } from "node:path";
import { assertionMarks, assertionsOf, MISMATCH_NOTE, parseAssertions, parseMapping, startWithMarks, type Assertion } from "../src/trace/assertions.js";
import { parseTraceLines } from "../src/trace/reader.js";
import { tracePage } from "../src/trace/view.js";
import { artifactTarget } from "../src/ui/artifacts.js";

const line = (o: object) => JSON.stringify(o);
// calls at 1100 (click), 1200 (expect, fails), 2200 (expect); the trace clock: monotonic 1000 at wall 1700000000000
const T = parseTraceLines([
  line({ version: 8, type: "context-options", wallTime: 1700000000000, monotonicTime: 1000 }),
  line({ type: "before", callId: "c1", startTime: 1100, method: "click", params: { selector: "b" } }),
  line({ type: "after", callId: "c1", endTime: 1110 }),
  line({ type: "before", callId: "c2", startTime: 1200, method: "expect", title: 'Expect "toHaveText"', params: { selector: "#s" } }),
  line({ type: "after", callId: "c2", endTime: 1300, error: { message: "Expected: a" } }),
  line({ type: "before", callId: "c3", startTime: 2200, method: "expect", title: 'Expect "toBeVisible"', params: { selector: "#t" } }),
  line({ type: "after", callId: "c3", endTime: 2210 }),
].join("\n"));
const TRACE = { sha256: `sha256:${"a".repeat(64)}`, ...T };
const AH = "b".repeat(64);
const at = (monotonic: number) => new Date(1700000000000 + (monotonic - 1000)).toISOString();
const ASSERTIONS = JSON.stringify({ test: "t", file: "f.spec.ts", assertions: [
  { index: 1, site: "f.spec.ts:10", text: "await expect(page.locator('#s')).toHaveText('a')", matcher: "toHaveText", soft: false, at: at(1200), outcome: "fail" },
  { index: 2, site: "f.spec.ts:11", text: "expect(ok).toBeTruthy()", matcher: "toBeTruthy", soft: false, at: at(1500), outcome: "pass" },
  { index: 3, site: "f.spec.ts:12", text: "await expect(page.locator('#t')).toBeVisible()", matcher: "toBeVisible", soft: false, at: at(2200), outcome: "pass" },
] });
const mapping = (over: Record<string, unknown> = {}) => JSON.stringify({ version: 1, test: "t", assertions: "assertions-x.json", assertionsSha256: AH, trace: "trace-x.zip", traceSha256: "a".repeat(64), wallTime: 1700000000000, monotonicTime: 1000, toleranceMs: 50, rule: "r", map: [
  { index: 1, site: "f.spec.ts:10", traceMonotonic: 1200, traceCall: "c2", traceStep: "", deltaMs: 0 },
  { index: 2, site: "f.spec.ts:11", traceMonotonic: 1500, traceCall: "", traceStep: "", deltaMs: null },
  { index: 3, site: "f.spec.ts:12", traceMonotonic: 2200, traceCall: "c3", traceStep: "", deltaMs: 0 },
], ...over });
const claimed = { assertions: `sha256:${AH}`, trace: TRACE.sha256 };
const list = parseAssertions(ASSERTIONS) as Assertion[];

test("records: the assertions record and the mapping are read; a bad one says why", () => {
  assert.ok(Array.isArray(list));
  assert.deepEqual(list.map((a) => [a.index, a.outcome]), [[1, "fail"], [2, "pass"], [3, "pass"]]);
  assert.equal(parseAssertions("nope"), "the assertions record is not JSON");
  assert.equal(parseAssertions("{}"), "the assertions record has no assertions");
  assert.equal((parseAssertions(JSON.stringify({ assertions: [{ index: "x" }, { index: 1, outcome: "pass" }] })) as unknown[]).length, 1, "an entry without an index and outcome is left out");
  assert.equal(parseMapping(mapping({ version: 2 })), "the mapping is not version 1");
  assert.equal(parseMapping("x"), "the mapping is not JSON");
  assert.equal(parseMapping(JSON.stringify({ version: 1 })), "the mapping lacks its hashes or its map");
  const m = parseMapping(mapping());
  assert.ok(typeof m !== "string" && m.map.length === 3 && m.map[0]?.traceCall === "c2");
});

test("marks: a mapping whose two hashes are the claims' attaches the assertions to their calls; a value expect has a time and no call", () => {
  const r = assertionMarks(TRACE, list, parseMapping(mapping()), claimed);
  assert.equal(r.note, undefined);
  assert.deepEqual(r.marks.map((m) => [m.index, m.call, m.ms, m.failed]), [[1, 2, 1200, true], [2, undefined, 1500, false], [3, 3, 2200, false]]);
  // the prefix of a claimed hash does not matter
  assert.equal(assertionMarks(TRACE, list, parseMapping(mapping({ assertionsSha256: `sha256:${AH}` })), claimed).marks[0]?.call, 2);
});

test("marks: a mapping that does not match is ignored and said so; the time still comes from the trace's own clock and no call is guessed", () => {
  for (const bad of [{ assertionsSha256: "c".repeat(64) }, { traceSha256: "d".repeat(64) }]) {
    const r = assertionMarks(TRACE, list, parseMapping(mapping(bad)), claimed);
    assert.equal(r.note, MISMATCH_NOTE);
    assert.deepEqual(r.marks.map((m) => [m.call, m.ms]), [[undefined, 1200], [undefined, 1500], [undefined, 2200]]);
  }
  assert.equal(assertionMarks(TRACE, list, "the mapping is not version 1", claimed).note, MISMATCH_NOTE);
});

test("fallback: no mapping file: monotonic = monotonicTime + (at - wallTime), no call attached, nothing said", () => {
  const r = assertionMarks(TRACE, list, undefined, claimed);
  assert.equal(r.note, undefined);
  assert.deepEqual(r.marks.map((m) => [m.ms, m.call]), [[1200, undefined], [1500, undefined], [2200, undefined]]);
  const noClock = assertionMarks({ ...TRACE, wallTime: undefined as never, monotonicTime: undefined as never }, list, undefined, claimed);
  assert.deepEqual(noClock.marks.map((m) => m.ms), [undefined, undefined, undefined], "without the trace's clock there is no time either");
});

test("t starts at the first failing call or failing assertion, whichever comes first; a value expect's time picks the call that had started", () => {
  const withMap = assertionMarks(TRACE, list, parseMapping(mapping()), claimed);
  assert.equal(startWithMarks(T, withMap), 2, "the failing call and the failing assertion are call 2");
  // a failing value expect at 1500: the call that started last by then is call 2; a failing call later does not move it earlier
  const value = { marks: [{ index: 9, text: "x", site: "", outcome: "fail", failed: true, ms: 1150 }] };
  assert.equal(startWithMarks({ calls: T.calls }, value), 1, "the click had started last by 1150");
  assert.equal(startWithMarks(T, value), 1, "earlier than the failing call 2");
  assert.equal(startWithMarks({ calls: T.calls }, undefined), 3, "nothing fails: the end");
  assert.equal(startWithMarks({ calls: T.calls }, { marks: withMap.marks.filter((m) => !m.failed) }), 3);
});

test("assertionsOf: from the texts of the two files; nothing given is no marks; an unreadable file is said", () => {
  assert.equal(assertionsOf(undefined, undefined, false, TRACE, { sha256: TRACE.sha256 }), undefined);
  assert.match(assertionsOf(undefined, undefined, false, TRACE, { sha256: TRACE.sha256, assertions: { sha256: claimed.assertions } })?.note ?? "", /could not be read/);
  assert.match(assertionsOf("nope", undefined, false, TRACE, { sha256: TRACE.sha256, assertions: { sha256: claimed.assertions } })?.note ?? "", /not JSON/);
  const ok = assertionsOf(ASSERTIONS, mapping(), true, TRACE, { sha256: TRACE.sha256, assertions: { sha256: claimed.assertions } });
  assert.equal(ok?.marks[0]?.call, 2);
  assert.equal(assertionsOf(ASSERTIONS, undefined, true, TRACE, { sha256: TRACE.sha256, assertions: { sha256: claimed.assertions } })?.note, MISMATCH_NOTE, "a mapping that was claimed and could not be read");
  assert.equal(assertionsOf(ASSERTIONS, undefined, false, TRACE, { sha256: TRACE.sha256, assertions: { sha256: claimed.assertions } })?.note, undefined);
});

test("view: a call with a mapped assertion shows ✓ or ✗ at its start with the assertion's text in the tooltip; a value expect is only a mark on the strip", () => {
  const marks = assertionMarks(TRACE, list, parseMapping(mapping()), claimed);
  const html = tracePage("t", TRACE, "N", undefined, marks);
  const rows = html.split("<li ").slice(1);
  assert.equal(rows.length, 3);
  assert.match(rows[0] as string, /^((?!trace-assertion).)*$/s, "the click has no assertion");
  assert.match(rows[1] as string, /<span class="amark fail" role="img" aria-label="assertion failed" title="✗ await expect\(page\.locator\(&#39;#s&#39;\)\)\.toHaveText\(&#39;a&#39;\)" data-testid="trace-assertion">✗<\/span> #2 expect toHaveText/);
  assert.match(rows[2] as string, /class="amark pass" role="img" aria-label="assertion passed"[^>]*>✓<\/span> #3 expect toBeVisible/);
  assert.equal((html.match(/data-testid="trace-assertion"/g) ?? []).length, 2, "the value expect (assertion 2) has no call row");
  assert.equal((html.match(/<polygon class="amark/g) ?? []).length, 3, "all three assertions are on the strip");
  assert.equal((html.match(/<polygon class="amark fail"/g) ?? []).length, 1);
  assert.match(html, /<title>passed: expect\(ok\)\.toBeTruthy\(\)<\/title>/);
  assert.match(html, /<body data-t="2">/);
  assert.ok(!/Assertion marks not shown/.test(html));
});

test("view: with no mapping the marks are on the strip only, and a mismatch is in the answer line's tooltip", () => {
  const fallback = tracePage("t", TRACE, "N", undefined, assertionMarks(TRACE, list, undefined, claimed));
  assert.equal((fallback.match(/data-testid="trace-assertion"/g) ?? []).length, 0, "no call carries an assertion");
  assert.equal((fallback.match(/<polygon class="amark/g) ?? []).length, 3);
  const bad = tracePage("t", TRACE, "N", undefined, assertionMarks(TRACE, list, parseMapping(mapping({ traceSha256: "e".repeat(64) })), claimed));
  assert.match(bad, /data-testid="trace-answer" title="trace sha256:[0-9a-f]+\nAssertion marks not shown: the mapping doesn&#39;t match this trace"/);
  const none = tracePage("t", TRACE, "N");
  assert.equal((none.match(/<polygon/g) ?? []).length, 0);
  assert.match(none, /<body data-t="2">/);
});

test("view: t starts at a failing assertion when no call failed", () => {
  const passingCalls = parseTraceLines([line({ type: "before", callId: "a", startTime: 10, method: "click", params: {} }), line({ type: "after", callId: "a", endTime: 11 }), line({ type: "before", callId: "b", startTime: 50, method: "click", params: {} }), line({ type: "after", callId: "b", endTime: 51 })].join("\n"));
  const tr = { sha256: TRACE.sha256, ...passingCalls };
  const marks = { marks: [{ index: 1, text: "x", site: "s", outcome: "fail", failed: true, ms: 20 }] };
  assert.match(tracePage("t", tr, "N", undefined, marks), /<body data-t="1">/, "the call that had started last by the failing assertion's time");
});

test("open target: the assertions record and the mapping are artifact refs of the same run with a claimed hash", () => {
  const base = { run: "r1", name: "x/trace-a.zip", sha256: `sha256:${"a".repeat(64)}` };
  const a = { name: "x/assertions-1.json", sha256: `sha256:${"b".repeat(64)}` };
  const m = { name: "x/assertions-trace.json", sha256: `sha256:${"c".repeat(64)}` };
  assert.deepEqual(artifactTarget({ ...base, assertions: a, mapping: m }), { ...base, assertions: a, mapping: m });
  assert.deepEqual(artifactTarget({ ...base, assertions: a }), { ...base, assertions: a });
  assert.equal(artifactTarget({ ...base, assertions: { name: "../x", sha256: a.sha256 } }), "assertions is not {name, sha256}");
  assert.equal(artifactTarget({ ...base, mapping: { name: "x", sha256: "nope" } }), "mapping is not {name, sha256}");
});

test("rows: the four columns of the assertions record and the mapping become the target's refs, each pair only when both have a value", async () => {
  const m = (await import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers", "rows", "rows.js")).href)) as { artifactOf: (c: unknown, r: unknown, v: (b: { value: string } | undefined) => string) => Record<string, unknown> | null; artifactColumns: (o: unknown) => unknown };
  const value = (b: { value: string } | undefined) => b?.value ?? "";
  const row = (extra: Record<string, string>) => Object.fromEntries(Object.entries({ run: "r1", name: "x/trace-a.zip", sha256: "a".repeat(64), ...extra }).map(([k, v]) => [k, { value: v }]));
  const cols = m.artifactColumns([]);
  assert.deepEqual(m.artifactOf(cols, row({ assertionsName: "x/a.json", assertionsSha256: "b".repeat(64), mappingName: "x/assertions-trace.json", mappingSha256: `sha256:${"c".repeat(64)}` }), value), {
    run: "r1", name: "x/trace-a.zip", sha256: `sha256:${"a".repeat(64)}`, assertions: { name: "x/a.json", sha256: `sha256:${"b".repeat(64)}` }, mapping: { name: "x/assertions-trace.json", sha256: `sha256:${"c".repeat(64)}` },
  });
  assert.deepEqual(m.artifactOf(cols, row({ assertionsName: "x/a.json" }), value), { run: "r1", name: "x/trace-a.zip", sha256: `sha256:${"a".repeat(64)}` });
  assert.deepEqual(Object.keys(m.artifactColumns(["mappingName=mname"]) as object).includes("mappingName"), true);
});

const two = (first: string, second: string, third = "pass") => JSON.stringify({ test: "t", file: "f", assertions: [
  { index: 1, site: "f:1", text: "first", matcher: "m", soft: false, at: at(1200), outcome: first },
  { index: 2, site: "f:2", text: "second", matcher: "m", soft: false, at: at(1210), outcome: second },
  { index: 3, site: "f:3", text: "third", matcher: "m", soft: false, at: at(2200), outcome: third },
] });
const twoMap = mapping({ map: [
  { index: 1, site: "f:1", traceMonotonic: 1200, traceCall: "c2", traceStep: "", deltaMs: 0 },
  { index: 2, site: "f:2", traceMonotonic: 1210, traceCall: "c2", traceStep: "", deltaMs: 0 },
  { index: 3, site: "f:3", traceMonotonic: 2200, traceCall: "c3", traceStep: "", deltaMs: 0 },
] });
const pageOf = (assertions: string) => tracePage("t", TRACE, "N", undefined, assertionsOf(assertions, twoMap, true, TRACE, { sha256: TRACE.sha256, assertions: { sha256: claimed.assertions } }));
const rowOf = (html: string, i: number) => html.split("<li ").slice(1)[i - 1] as string;

test("view: a call with several mapped assertions shows ✗ when any failed, and the tooltip lists every one", () => {
  const html = pageOf(two("pass", "fail"));
  const r = rowOf(html, 2);
  assert.equal((r.match(/data-testid="trace-assertion"/g) ?? []).length, 1, "one mark on the row");
  assert.match(r, /<span class="amark fail" role="img" aria-label="assertion failed" title="✓ first\n✗ second" data-testid="trace-assertion">✗<\/span>/);
  assert.match(r, /title="✓ first\n✗ second"/);
  const passing = rowOf(pageOf(two("pass", "pass")), 2);
  assert.match(passing, /class="amark pass"[^>]*title="✓ first\n✓ second"[^>]*>✓<\/span>/);
  // the order of the marks does not matter: a failure after a pass still shows
  assert.match(rowOf(pageOf(two("fail", "pass")), 2), /class="amark fail"[^>]*title="✗ first\n✓ second"/);
});

test("marks: only fail is a failure; any other outcome is unknown: a neutral ? with the value in its tooltip, never a ✗, and it does not start t", () => {
  const html = pageOf(two("skipped", "pass"));
  const r = rowOf(html, 2);
  assert.match(r, /<span class="amark unknown" role="img" aria-label="assertion outcome unknown" title="\? outcome unknown: skipped: first\n✓ second" data-testid="trace-assertion">\?<\/span>/);
  assert.ok(!r.includes("✗"));
  // a fail with an unknown one on the same call is still ✗
  assert.match(rowOf(pageOf(two("skipped", "fail")), 2), /class="amark fail"[^>]*title="\? outcome unknown: skipped: first\n✗ second"/);
  const marks = assertionMarks(TRACE, parseAssertions(two("skipped", "pass")) as Assertion[], parseMapping(twoMap), claimed);
  assert.deepEqual(marks.marks.map((m) => [m.failed, m.unknown]), [[false, true], [false, undefined], [false, undefined]]);
  assert.equal(startWithMarks({ calls: T.calls }, marks), 3, "an unknown outcome is not a failing assertion");
  assert.match(html, /<polygon class="amark unknown"[^>]*><title>outcome unknown: skipped: first<\/title>/);
  assert.match(html, /\.tr \.amark\.unknown\{color:var\(--wb-muted\)\}/);
});
