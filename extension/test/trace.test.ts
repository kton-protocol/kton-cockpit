// The trace reader and the trace tab (B5, step 1): synthetic archives built here, with no real run, host or test names.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { crc32, deflateRawSync } from "node:zlib";
import { listZip, readEntry } from "../src/trace/zip.js";
import { frameAt, isJpeg, MAX_FRAME_BYTES, isRemovedTrace, isTrace, parseTraceLines, parseTraceZip, REMOVED_TEXT, TraceReader, TraceSource } from "../src/trace/reader.js";
import { answerLine, durationText, moveT, nearestIndex, startIndex, tracePage, traceTitle } from "../src/trace/view.js";
import { csp } from "../src/ui/pages.js";
import { artifactTarget, type ArtifactTarget } from "../src/ui/artifacts.js";

function zip(files: Array<{ name: string; data: string | Buffer; stored?: boolean; flags?: number }>): Buffer {
  const parts: Buffer[] = [];
  const central: Buffer[] = [];
  let off = 0;
  for (const f of files) {
    const raw = Buffer.from(f.data);
    const data = f.stored ? raw : deflateRawSync(raw);
    const name = Buffer.from(f.name);
    const lh = Buffer.alloc(30);
    lh.writeUInt32LE(0x04034b50, 0);
    lh.writeUInt16LE(f.stored ? 0 : 8, 8);
    lh.writeUInt32LE(crc32(raw), 14);
    lh.writeUInt32LE(data.length, 18);
    lh.writeUInt32LE(raw.length, 22);
    lh.writeUInt16LE(name.length, 26);
    parts.push(lh, name, data);
    const ch = Buffer.alloc(46);
    ch.writeUInt32LE(0x02014b50, 0);
    ch.writeUInt16LE(f.flags ?? 0, 8);
    ch.writeUInt16LE(f.stored ? 0 : 8, 10);
    ch.writeUInt32LE(crc32(raw), 16);
    ch.writeUInt32LE(data.length, 20);
    ch.writeUInt32LE(raw.length, 24);
    ch.writeUInt16LE(name.length, 28);
    ch.writeUInt32LE(off, 42);
    central.push(ch, name);
    off += 30 + name.length + data.length;
  }
  const cd = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(files.length, 10);
  end.writeUInt32LE(cd.length, 12);
  end.writeUInt32LE(off, 16);
  return Buffer.concat([...parts, cd, end]);
}

const line = (o: object) => JSON.stringify(o);
const LINES = [
  line({ version: 8, type: "context-options", origin: "library", wallTime: 1700000000000, monotonicTime: 1000 }),
  line({ type: "before", callId: "c1", startTime: 1100, class: "Frame", method: "click", params: { selector: "button.go" }, stepId: "s1" }),
  line({ type: "frame-snapshot", snapshot: { html: ["HTML", {}, ["SCRIPT", {}, "alert(1)"]], frameUrl: "http://example.invalid/x" } }),
  line({ type: "after", callId: "c1", endTime: 1112 }),
  line({ type: "before", callId: "c2", startTime: 1200, class: "Frame", method: "expect", title: 'Expect "toHaveText"', params: { selector: "#out", expression: "to.have.text" } }),
  line({ type: "after", callId: "c2", endTime: 9400, error: { name: "Error", message: "Expected: ok\nReceived: no" } }),
  line({ type: "before", callId: "c3", startTime: 9500, class: "Page", method: "screenshot", params: {} }),
  "not json at all",
  line({ type: "after", callId: "c3", endTime: 9520 }),
  line({ type: "after", callId: "unknown", endTime: 1 }),
].join("\n");

test("parse: calls with method, selector, label, times and error; the clocks; the first failing call; snapshots and bad lines skipped", () => {
  const t = parseTraceLines(LINES);
  assert.equal(t.wallTime, 1700000000000);
  assert.equal(t.monotonicTime, 1000);
  assert.deepEqual(t.calls.map((c) => [c.index, c.label, c.selector, c.durationMs, c.error]), [
    [1, "click", "button.go", 12, undefined],
    [2, "expect toHaveText", "#out", 8200, "Expected: ok"],
    [3, "screenshot", undefined, 20, undefined],
  ]);
  assert.equal(t.firstFailing, 2);
  assert.equal(t.durationMs, 9520 - 1100);
  assert.ok(!JSON.stringify(t).includes("alert") && !JSON.stringify(t).includes("example.invalid"), "no snapshot data is kept");
  assert.deepEqual(parseTraceLines(""), { calls: [], frames: [], durationMs: 0 });
  // an expect without a title falls back to its expression; an error given as text counts
  const x = parseTraceLines([line({ type: "before", callId: "a", startTime: 1, method: "expect", params: { expression: "to.be.visible" } }), line({ type: "after", callId: "a", endTime: 2, error: "boom" })].join("\n"));
  assert.deepEqual([x.calls[0]?.label, x.calls[0]?.error], ["expect to.be.visible", "boom"]);
});

test("zip: stored and deflated entries are read; a missing trace.trace, junk, zip64, encryption and a size cap are refused with a reason", () => {
  const z = zip([{ name: "a.txt", data: "stored", stored: true }, { name: "trace.trace", data: LINES }]);
  const l = listZip(z);
  assert.ok(Array.isArray(l));
  assert.equal(readEntry(z, l[0] as never, 1000).toString(), "stored");
  assert.equal(readEntry(z, l[1] as never, 1_000_000).toString(), LINES);
  assert.match(String(readEntry(z, l[1] as never, 10)), /bytes \(more than 10\)/);
  assert.match(String(listZip(Buffer.from("not a zip"))), /not a zip archive/);
  assert.match(String(listZip(zip([{ name: "x", data: "y", flags: 1 }]))), /encrypted/);
  const big = zip([{ name: "x", data: "y" }]);
  big.writeUInt16LE(0xffff, big.length - 22 + 10);
  assert.match(String(listZip(big)), /zip64/);
  assert.match(String((parseTraceZip(zip([{ name: "other", data: "y" }]), "sha256:x") as { why: string }).why), /no trace\.trace/);
  const cut = z.subarray(0, 40);
  assert.equal(typeof listZip(cut), "string");
  // an entry that inflates to more than its header says is refused
  const lie = zip([{ name: "t", data: "abcdef" }]);
  lie.writeUInt32LE(3, lie.indexOf(Buffer.from([0x50, 0x4b, 0x01, 0x02])) + 24);
  const le = listZip(lie);
  assert.ok(Array.isArray(le));
  assert.match(String(readEntry(lie, le[0] as never, 100)), /size does not match|Cannot create a Buffer|too large|exceed/i);
});

test("zip: a stored entry whose size does not match its header is refused", () => {
  const z = zip([{ name: "trace.trace", data: "abcdef", stored: true }]);
  const l = listZip(z) as Array<{ name: string; method: number; compressedSize: number; size: number; offset: number }>;
  assert.ok(Array.isArray(l));
  const e = l[0] as (typeof l)[number];
  assert.match(String(readEntry(z, { ...e, size: e.size + 3, compressedSize: e.compressedSize }, 100)), /size does not match/);
  // declared 3 bytes more than it holds: the central header says 9, the data is 6
  const lie = Buffer.from(z);
  lie.writeUInt32LE(9, lie.indexOf(Buffer.from([0x50, 0x4b, 0x01, 0x02])) + 24);
  const le = listZip(lie) as typeof l;
  assert.match(String(readEntry(lie, le[0] as never, 100)), /size does not match/);
  assert.equal(parseTraceZip(lie, "sha256:x") && "why" in (parseTraceZip(lie, "sha256:x") as object), true);
});

test("zip: a deflated entry that inflates past the bound is refused while inflating, whatever size it declares", () => {
  const data = deflateRawSync(Buffer.alloc(4096 + 1));
  const lh = Buffer.alloc(30);
  lh.writeUInt32LE(0x04034b50, 0);
  lh.writeUInt16LE(8, 8);
  const buf = Buffer.concat([lh, data]);
  const r = readEntry(buf, { name: "trace.trace", method: 8, compressedSize: data.length, size: 1024, offset: 0 }, 4096);
  assert.equal(typeof r, "string");
  assert.doesNotMatch(r as string, /size does not match/, "stopped by the bound, not after inflating it all");
});

const sha = (b: Buffer) => `sha256:${createHash("sha256").update(b).digest("hex")}`;
function artifactsRoot(name: string, bytes: Buffer): { root: string; target: ArtifactTarget } {
  const root = mkdtempSync(join(tmpdir(), "trace-art-"));
  mkdirSync(join(root, "r1", "x"), { recursive: true });
  writeFileSync(join(root, "r1", name), bytes);
  return { root, target: { run: "r1", name, sha256: sha(bytes), mediaType: "application/zip", test: "adds a row" } };
}

test("reader: bytes that do not hash to the claim are refused and nothing is parsed; hashed bytes are read", async () => {
  const z = zip([{ name: "trace.trace", data: LINES }]);
  const { root, target } = artifactsRoot("x/trace.zip", z);
  const r = new TraceReader();
  const ok = await r.read(root, target);
  assert.ok("trace" in ok);
  assert.equal(ok.trace.calls.length, 3);
  const bad = await new TraceReader().read(root, { ...target, sha256: `sha256:${"0".repeat(64)}` });
  assert.ok("why" in bad);
  assert.match(bad.why, /does not hash to/);
  assert.match(((await new TraceReader().read("", target)) as { why: string }).why, /no artifacts root/);
  const junk = artifactsRoot("x/trace.zip", Buffer.from("garbage"));
  assert.match(((await new TraceReader().read(junk.root, junk.target)) as { why: string }).why, /not a zip archive/);
});

test("reader: a removed trace is a muted row with the fixed text and its bytes are never read; a file that is no trace is refused", async () => {
  let reads = 0;
  const r = new TraceReader(async () => (reads++, { bytes: Buffer.from("x") }));
  const removed: ArtifactTarget = { run: "r1", name: "x/trace.zip.REMOVED", sha256: `sha256:${"a".repeat(64)}` };
  assert.ok(isRemovedTrace(removed) && !isTrace(removed));
  assert.deepEqual(await r.read("/root", removed), { why: REMOVED_TEXT });
  assert.equal(REMOVED_TEXT, "Trace removed: it held a secret that couldn't be cleaned");
  assert.match(((await r.read("/root", { ...removed, name: "x/notes.txt" })) as { why: string }).why, /not a trace archive/);
  assert.equal(reads, 0);
  assert.ok(isTrace({ name: "trace.zip" }) && isTrace({ name: "attachments/trace-ab12.zip" }) && !isTrace({ name: "a/other.zip" }));
});

test("reader: the parse is cached by sha256 (one read for two opens); the oldest goes beyond the limit", async () => {
  const z = zip([{ name: "trace.trace", data: LINES }]);
  let reads = 0;
  const r = new TraceReader(async () => (reads++, { bytes: z }), 2);
  const t = (n: number): ArtifactTarget => ({ run: "r1", name: "trace.zip", sha256: `sha256:${String(n).repeat(64)}` });
  const a = await r.read("/r", t(1));
  const b = await r.read("/r", t(1));
  assert.ok("trace" in a && "trace" in b && a.trace === b.trace);
  assert.equal(reads, 1);
  await r.read("/r", t(2));
  await r.read("/r", t(3));
  assert.equal(reads, 3);
  await r.read("/r", t(1));
  assert.equal(reads, 4, "the first was dropped");
});

test("answer line: failed at call n of m with the call, or passed with the count; both with the duration", () => {
  const t = parseTraceLines(LINES);
  assert.equal(answerLine("adds a row", t), "adds a row · failed at call 2 of 3: expect toHaveText · 8.4 s");
  assert.equal(answerLine(undefined, t), "failed at call 2 of 3: expect toHaveText · 8.4 s");
  const ok = parseTraceLines(LINES.split("\n").filter((l) => !l.includes("Expected")).join("\n").replace('"endTime":9400,', ""));
  const passed = { calls: ok.calls.map(({ error: _e, ...c }) => c), durationMs: 8400 };
  assert.equal(answerLine("adds a row", passed), "passed · 3 calls · 8.4 s");
  assert.equal(answerLine("x", { calls: [passed.calls[0] as never], durationMs: 12 }), "passed · 1 call · 12 ms");
  assert.equal(durationText(125_000), "2 min 5 s");
});

test("t: starts at the first failing call, else at the end; up and down move it one call and stop at the ends", () => {
  const t = parseTraceLines(LINES);
  assert.equal(startIndex(t), 2);
  assert.equal(startIndex({ calls: t.calls }), 3, "a passing trace starts at its end");
  assert.equal(moveT(2, "ArrowDown", 3), 3);
  assert.equal(moveT(3, "ArrowDown", 3), 3);
  assert.equal(moveT(2, "ArrowUp", 3), 1);
  assert.equal(moveT(1, "ArrowUp", 3), 1);
  assert.equal(moveT(2, "a", 3), 2);
  assert.equal(moveT(0, "ArrowDown", 0), 0);
});

test("tab: titled by test and 8 hex; the answer line first; each call a row with its duration and error; t's start in the page; the frame is a placeholder", () => {
  const sha256 = `sha256:abcdef0123${"0".repeat(54)}`;
  const trace = { sha256, ...parseTraceLines(LINES) };
  assert.equal(traceTitle("adds a row", sha256), "Trace: adds a row (abcdef01)");
  const html = tracePage("adds a row", trace, "N0NCE");
  assert.match(html, /data-testid="trace-answer" title="trace sha256:[0-9a-f]+">adds a row · failed at call 2 of 3: expect toHaveText · 8\.4 s</);
  assert.equal((html.match(/data-testid="trace-call"/g) ?? []).length, 3);
  assert.match(html, /#1 click button\.go<\/span><span class="dur">12 ms/);
  assert.match(html, /data-testid="trace-error">Expected: ok</);
  assert.match(html, /<body data-t="2">/);
  assert.match(html, /data-testid="trace-frame"/);
  assert.match(html, /default-src 'none'/);
  assert.match(html, /connect-src 'none'/);
  assert.match(html, /img-src data:/);
});

test("tab: nothing from a trace is rendered as HTML and nothing is fetched: values are escaped, the script sets text only, and no address appears", () => {
  const hostile = [
    line({ type: "before", callId: "c", startTime: 1, method: "click", params: { selector: '<img src=x onerror="alert(1)">' } }),
    line({ type: "after", callId: "c", endTime: 5, error: { message: "<script>alert(2)</script>" } }),
    line({ type: "frame-snapshot", snapshot: { html: ["HTML", {}, ["IMG", { src: "http://example.invalid/a.png" }]], frameUrl: "http://example.invalid/" } }),
    line({ type: "screencast-frame", sha1: "f.jpeg", width: 1, height: 1, timestamp: 2 }),
  ].join("\n");
  const html = tracePage("t", { sha256: `sha256:${"1".repeat(64)}`, ...parseTraceLines(hostile) }, "N");
  assert.ok(!html.includes("<img src=x") && !html.includes("<script>alert"), "escaped");
  assert.match(html, /&lt;img src=x onerror=&quot;alert\(1\)&quot;&gt;/);
  const script = /<script nonce="N">([\s\S]*)<\/script>/.exec(html)?.[1] ?? "";
  assert.ok(script.length > 0 && !/innerHTML|outerHTML|insertAdjacentHTML|document\.write|fetch|XMLHttpRequest|eval\(|new Function/.test(script), "the script never sets HTML");
  assert.equal((script.match(/\.src\s*=(?!=)/g) ?? []).length, 1, "the one image source");
  assert.match(script, /indexOf\('data:image\/jpeg;base64,'\)===0\)\{img\.src=d\.src/, "set only from a data:image/jpeg URL");
  assert.ok(!/https?:\/\//.test(html), "no address of the trace is in the page");
  assert.ok(!html.includes("example.invalid") && !html.includes("f.jpeg"));
  assert.ok(!/ style=/.test(html), "no style attribute");
});

test("open target: the test name is kept when it is a plain name and refused otherwise", () => {
  const base = { run: "r1", name: "trace.zip", sha256: `sha256:${"a".repeat(64)}` };
  assert.deepEqual(artifactTarget({ ...base, test: "adds a row" }), { ...base, test: "adds a row" });
  assert.equal(artifactTarget({ ...base, test: "a\nb" }), "test is not a test name");
  assert.deepEqual(artifactTarget(base), base);
  const unit = "b".repeat(64);
  assert.deepEqual(artifactTarget({ ...base, unit }), { ...base, unit });
  assert.deepEqual(artifactTarget({ ...base, unit: `sha256:${unit}` }), { ...base, unit }, "kept as the hex");
  assert.deepEqual(artifactTarget({ ...base, unit: `https://kton.dev/o/${unit}` }), { ...base, unit });
  for (const bad of ["abc", "z".repeat(64), `${unit}0`, 7]) assert.equal(artifactTarget({ ...base, unit: bad }), "unit is not a claim id");
});

test("tab: the title carries the run unit's 8 hex when the row gave it, else the trace's; the trace's hash is in the answer line's tooltip", () => {
  const sha256 = `sha256:abcdef0123${"0".repeat(54)}`;
  const unit = "12345678".padEnd(64, "9");
  assert.equal(traceTitle("t", sha256, unit), "Trace: t (12345678)");
  assert.equal(traceTitle("t", sha256), "Trace: t (abcdef01)");
  const html = tracePage("t", { sha256, ...parseTraceLines(LINES) }, "N", unit);
  assert.match(html, /<title>Trace: t \(12345678\)<\/title>/);
  assert.match(html, new RegExp(`data-testid="trace-answer" title="trace ${sha256}"`));
});

// ---- the frame at t and the time strip

const JPEG = Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46, 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xff, 0xd9]);
const frameLine = (ts: number, sha1: string) => line({ type: "screencast-frame", pageId: "p", sha1, width: 1, height: 1, timestamp: ts });
// calls start at 1100, 1200 and 9500; the first call is time 0
const WITH_FRAMES = [LINES, frameLine(1105, "f1.jpeg"), frameLine(1650, "f2.jpeg"), frameLine(9700, "f3.jpeg"), frameLine(1, "early.jpeg")].join("\n");
function source(files: Array<{ name: string; data: Buffer | string }> = [], text = WITH_FRAMES): TraceSource {
  const s = parseTraceZip(zip([{ name: "trace.trace", data: text }, ...files]), `sha256:${"2".repeat(64)}`);
  assert.ok(s instanceof TraceSource);
  return s;
}

test("frames: screencast lines are read as time and resource name, in time order, and nothing else of them", () => {
  const t = parseTraceLines(WITH_FRAMES);
  assert.deepEqual(t.frames.map((f) => [f.timestamp, f.resource]), [[1, "early.jpeg"], [1105, "f1.jpeg"], [1650, "f2.jpeg"], [9700, "f3.jpeg"]]);
  assert.deepEqual(parseTraceLines(frameLine(5, "") + "\n" + line({ type: "screencast-frame", sha1: "x" })).frames, [], "a line without a name or a time is skipped");
});

test("frame at t: the first frame at or after t within 0.5 s; none when the next is further, or there is none after", () => {
  const f = parseTraceLines(WITH_FRAMES).frames;
  assert.equal(frameAt(f, 1105)?.resource, "f1.jpeg", "at t");
  assert.equal(frameAt(f, 1100)?.resource, "f1.jpeg", "after t");
  assert.equal(frameAt(f, 1605)?.resource, "f2.jpeg", "0.5 s away still counts");
  assert.equal(frameAt(f, 1200)?.resource, "f2.jpeg", "450 ms away: within");
  assert.equal(frameAt(f, 1700), undefined, "the next frame is 8 s away");
  assert.equal(frameAt(f, 9701), undefined, "no frame after t");
  assert.equal(frameAt(f, 1651 + 1), undefined);
});

test("frame at t: a call's frame is its jpeg as a data URL; none within 0.5 s says so with the time; only the shown frame is read", () => {
  const s = source([{ name: "resources/f1.jpeg", data: JPEG }, { name: "resources/f2.jpeg", data: "not read" }, { name: "resources/f3.jpeg", data: JPEG }]);
  const one = s.frame(1);
  assert.deepEqual(one, { src: `data:image/jpeg;base64,${JPEG.toString("base64")}` });
  // call 2 starts at 1200: f2 (1650) is 450 ms later; its entry is not a JPEG: refused, and call 1's frame was unaffected
  assert.deepEqual(s.frame(2), { none: "The frame at 0.1 s is not a JPEG: not shown" });
  assert.deepEqual(s.frame(3), { src: `data:image/jpeg;base64,${JPEG.toString("base64")}` });
  const far = source([{ name: "resources/f1.jpeg", data: JPEG }], [LINES, frameLine(5000, "late.jpeg")].join("\n"));
  assert.deepEqual(far.frame(1), { none: "No frame within 0.5 s of 0.0 s" });
  assert.deepEqual(far.frame(3), { none: "No frame within 0.5 s of 8.4 s" });
  assert.deepEqual(far.frame(9), { none: "No such call" });
  assert.deepEqual(source([], WITH_FRAMES).frame(1), { none: "No frame within 0.5 s of 0.0 s" }, "a frame whose jpeg is not in the archive");
  assert.equal(far.timeOf(3), 8400);
});

test("frame at t: a resource that is not a JPEG is refused, whatever its name or media says", () => {
  assert.ok(isJpeg(JPEG) && !isJpeg(Buffer.from("<html>")) && !isJpeg(Buffer.from([0xff, 0xd8])) && !isJpeg(Buffer.from("\x89PNG\r\n\x1a\n")));
  const s = source([{ name: "resources/f1.jpeg", data: Buffer.from("<script>alert(1)</script>") }]);
  const r = s.frame(1);
  assert.ok("none" in r && /not a JPEG/.test(r.none));
});

test("csp: only the trace view allows images, and only data: ones; every other page keeps img-src 'none'", () => {
  const html = tracePage("t", { sha256: `sha256:${"1".repeat(64)}`, ...parseTraceLines(WITH_FRAMES) }, "N");
  assert.match(html, /img-src data:;/);
  assert.ok(!/img-src 'none'/.test(html));
  assert.match(html, /default-src 'none'; style-src 'nonce-N'; script-src 'nonce-N'; connect-src 'none'; img-src data:; form-action 'none'; base-uri 'none'/);
  assert.match(csp("N"), /img-src 'none'/);
});

test("time strip: a tick per call, a failed call's tick is taller and red-classed; the frame and caption are in the page", () => {
  const html = tracePage("t", { sha256: `sha256:${"1".repeat(64)}`, ...parseTraceLines(WITH_FRAMES) }, "N");
  assert.equal((html.match(/<rect class="tick/g) ?? []).length, 3);
  assert.equal((html.match(/<rect class="tick fail"/g) ?? []).length, 1);
  assert.match(html, /<rect class="tick fail" data-i="2" x="\d+\.\d" y="0" width="3" height="20"\/>/);
  assert.match(html, /<rect class="tick" data-i="1" x="0\.0" y="6" width="2" height="8"\/>/);
  assert.match(html, /data-starts="\[0,100,8400\]" data-total="8420"/);
  assert.match(html, /data-caption="#2 expect toHaveText #out · 0\.1 s"/);
  assert.match(html, /id="frame-img"[^>]* hidden/);
});

test("time strip: a click picks the nearest call, with the very function the page runs", () => {
  assert.equal(nearestIndex([0, 100, 8400], 0), 0);
  assert.equal(nearestIndex([0, 100, 8400], 60), 1);
  assert.equal(nearestIndex([0, 100, 8400], 4000), 1);
  assert.equal(nearestIndex([0, 100, 8400], 4300), 2);
  assert.equal(nearestIndex([0, 100, 8400], 9999), 2);
  const html = tracePage("t", { sha256: `sha256:${"1".repeat(64)}`, ...parseTraceLines(WITH_FRAMES) }, "N");
  const m = /function nearestIndex\([^)]*\)\{[\s\S]*?\n?\}\nfunction set/.exec(html) ?? /(function nearestIndex[\s\S]*?)\nfunction set\(/.exec(html);
  assert.ok(m, "the page carries the function");
  const src = (m?.[1] ?? m?.[0] ?? "").replace(/\nfunction set$/, "");
  const run = new Function(`${src}; return nearestIndex;`)() as typeof nearestIndex;
  assert.equal(run([0, 100, 8400], 4300), 2);
  assert.equal(run([0, 100, 8400], 60), 1);
});

test("reader: the cache keeps the verified archive by sha256, and the source of a cached open reads the same frames", async () => {
  const z = zip([{ name: "trace.trace", data: WITH_FRAMES }, { name: "resources/f1.jpeg", data: JPEG }]);
  let reads = 0;
  const r = new TraceReader(async () => (reads++, { bytes: z }));
  const t = { run: "r1", name: "trace.zip", sha256: `sha256:${"4".repeat(64)}` };
  const a = await r.read("/r", t);
  const b = await r.read("/r", t);
  assert.ok("source" in a && "source" in b && a.source === b.source);
  assert.equal(reads, 1);
  assert.ok("src" in a.source.frame(1));
});

test("e2e seed: make-trace.mjs builds an archive the reader reads: three calls (the second fails), two frames that are JPEGs and differ", () => {
  const out = join(mkdtempSync(join(tmpdir(), "mk-trace-")), "t", "trace.zip");
  execFileSync(process.execPath, [join(process.cwd(), "test", "e2e", "make-trace.mjs"), out]);
  const s = parseTraceZip(readFileSync(out), `sha256:${"3".repeat(64)}`);
  assert.ok(s instanceof TraceSource);
  assert.deepEqual(s.trace.calls.map((c) => [c.label, c.selector, c.error !== undefined]), [["click", "button#save", false], ["expect toHaveText", "#status", true], ["screenshot", undefined, false]]);
  assert.equal(answerLine("t", s.trace), "t · failed at call 2 of 3: expect toHaveText · 1.1 s");
  assert.equal(startIndex(s.trace), 2);
  const a = s.frame(2);
  const b = s.frame(3);
  assert.ok("src" in a && "src" in b && a.src !== b.src && a.src.startsWith("data:image/jpeg;base64,"));
  const jpg = Buffer.from((a as { src: string }).src.split(",")[1] as string, "base64");
  assert.ok(isJpeg(jpg) && jpg.at(-2) === 0xff && jpg.at(-1) === 0xd9, "starts with SOI and ends with EOI");
  assert.deepEqual(s.frame(1), (s.frame(2)), "the first call's frame is the one 150 ms later (the same JPEG)");
});

test("frame at t: a frame's jpeg is read up to MAX_FRAME_BYTES, never more", () => {
  assert.equal(MAX_FRAME_BYTES, 4 * 1024 * 1024, "the cap is 4 MiB");
  // sizes by literal, not by the constant: a raised cap must fail here
  const head = Buffer.from([0xff, 0xd8, 0xff, 0xe0]);
  const big = Buffer.concat([head, Buffer.alloc(4 * 1024 * 1024)]);
  const r = source([{ name: "resources/f1.jpeg", data: big }]).frame(1);
  assert.ok("none" in r && /cannot be read/.test(r.none), "over the cap is refused");
  const ok = Buffer.concat([head, Buffer.alloc(4 * 1024 * 1024 - head.length)]);
  assert.ok("src" in source([{ name: "resources/f1.jpeg", data: ok }]).frame(1), "exactly the cap is read");
});

test("page: a frame reply for an index that is no longer selected is ignored; the one for the selected call is shown", () => {
  const html = tracePage("t", { sha256: `sha256:${"1".repeat(64)}`, ...parseTraceLines(WITH_FRAMES) }, "N");
  const script = /<script nonce="N">([\s\S]*)<\/script>/.exec(html)?.[1] ?? "";
  const el = (dataset: Record<string, string> = {}) => {
    const classes = new Set<string>();
    return { dataset, hidden: true, textContent: "", src: "", classList: { toggle: (c: string, on: boolean) => (on ? classes.add(c) : classes.delete(c)) }, setAttribute: () => undefined, removeAttribute: (a: string) => { if (a === "src") (el as unknown as { gone: boolean }).gone = true; }, scrollIntoView: () => undefined, addEventListener: () => undefined };
  };
  const rows = [1, 2, 3].map((i) => el({ i: String(i), caption: `#${i} caption` }));
  const img = el();
  const note = el();
  const caption = el();
  const strip = el({ starts: "[0,100,8400]", total: "8420" });
  const byId: Record<string, ReturnType<typeof el>> = { caption, "frame-img": img, "frame-note": note, strip };
  const handlers: Record<string, (e: unknown) => void> = {};
  const messageListeners: Array<(e: unknown) => void> = [];
  const posted: Array<{ kind: string; index: number }> = [];
  const doc = { body: { dataset: { t: "2" } }, querySelectorAll: (q: string) => (q === "li[data-i]" ? rows : []), getElementById: (id: string) => byId[id] ?? el(), addEventListener: (n: string, f: (e: unknown) => void) => (handlers[n] = f) };
  const win = { addEventListener: (n: string, f: (e: unknown) => void) => (n === "message" ? messageListeners.push(f) : (handlers["w:" + n] = f)) };
  new Function("document", "window", "acquireVsCodeApi", script)(doc, win, () => ({ postMessage: (m: { kind: string; index: number }) => posted.push(m) }));
  assert.deepEqual(posted.map((m) => m.index), [2], "the failing call is asked for first");
  handlers["keydown"]?.({ key: "ArrowDown", preventDefault: () => undefined });
  assert.deepEqual(posted.map((m) => m.index), [2, 3]);
  const reply = (index: number, src: string) => messageListeners.forEach((f) => f({ data: { kind: "frame", index, src } }));
  reply(2, "data:image/jpeg;base64,AAAA");
  assert.equal(img.hidden, true, "the answer for call 2 is stale: call 3 is selected");
  assert.equal(img.src, "");
  reply(3, "data:image/jpeg;base64,BBBB");
  assert.equal(img.src, "data:image/jpeg;base64,BBBB");
  assert.equal(img.hidden, false);
  reply(3, "https://example.invalid/x.jpg");
  assert.equal(img.hidden, true, "anything but a data:image/jpeg URL is not shown");
  assert.equal(img.src, "data:image/jpeg;base64,BBBB", "and the image source is not set from it");
});
