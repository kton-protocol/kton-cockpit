// A synthetic Playwright trace archive for the e2e seed: no real run, host or test. trace.trace holds a context-options line,
// three calls (the second fails) and two screencast frames; resources/ holds two tiny JPEGs that differ in a comment. Run with
// node make-trace.mjs <out.zip>.
import { deflateRawSync } from "node:zlib";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { dirname } from "node:path";

const crcTable = Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});
const crc32 = (b) => {
  let c = 0xffffffff;
  for (const x of b) c = crcTable[(c ^ x) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
};

function zip(files) {
  const parts = [];
  const central = [];
  let off = 0;
  for (const f of files) {
    const raw = Buffer.from(f.data);
    const data = deflateRawSync(raw);
    const name = Buffer.from(f.name);
    const lh = Buffer.alloc(30);
    lh.writeUInt32LE(0x04034b50, 0);
    lh.writeUInt16LE(20, 4);
    lh.writeUInt16LE(8, 8);
    lh.writeUInt32LE(crc32(raw), 14);
    lh.writeUInt32LE(data.length, 18);
    lh.writeUInt32LE(raw.length, 22);
    lh.writeUInt16LE(name.length, 26);
    parts.push(lh, name, data);
    const ch = Buffer.alloc(46);
    ch.writeUInt32LE(0x02014b50, 0);
    ch.writeUInt16LE(20, 4);
    ch.writeUInt16LE(20, 6);
    ch.writeUInt16LE(8, 10);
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
  end.writeUInt16LE(files.length, 8);
  end.writeUInt16LE(files.length, 10);
  end.writeUInt32LE(cd.length, 12);
  end.writeUInt32LE(off, 16);
  return Buffer.concat([...parts, cd, end]);
}

// a 1x1 baseline JPEG: one-code Huffman tables, a DC difference of 0 and an end of block; `comment` makes the bytes differ
function jpeg(comment) {
  const com = Buffer.from(comment);
  const seg = (marker, body) => Buffer.concat([Buffer.from([0xff, marker, (body.length + 2) >> 8, (body.length + 2) & 255]), body]);
  const table = (cls) => Buffer.concat([Buffer.from([cls]), Buffer.from([1, ...new Array(15).fill(0)]), Buffer.from([0])]);
  return Buffer.concat([
    Buffer.from([0xff, 0xd8]),
    seg(0xfe, com),
    seg(0xdb, Buffer.concat([Buffer.from([0]), Buffer.alloc(64, 1)])),
    seg(0xc0, Buffer.from([8, 0, 1, 0, 1, 1, 1, 0x11, 0])),
    seg(0xc4, table(0x00)),
    seg(0xc4, table(0x10)),
    seg(0xda, Buffer.from([1, 1, 0x00, 0, 63, 0])),
    Buffer.from([0x3f]),
    Buffer.from([0xff, 0xd9]),
  ]);
}

const line = (o) => JSON.stringify(o);
const snap = (callId, snapshotName, timestamp, html) => line({ type: "frame-snapshot", snapshot: { callId, snapshotName, pageId: "page@1", frameId: "frame@1", timestamp, html } });
const trace = [
  line({ version: 8, type: "context-options", origin: "library", wallTime: 1700000000000, monotonicTime: 1000 }),
  line({ type: "before", callId: "c1", startTime: 1100, class: "Frame", method: "click", params: { selector: "button#save" } }),
  line({ type: "after", callId: "c1", endTime: 1112 }),
  line({ type: "before", callId: "c2", startTime: 1200, class: "Frame", method: "expect", title: 'Expect "toHaveText"', params: { selector: "#status", expression: "to.have.text" } }),
  line({ type: "after", callId: "c2", endTime: 1400, error: { name: "Error", message: "Expected: Saved\nReceived: Draft" } }),
  line({ type: "screencast-frame", pageId: "page@1", sha1: "frame-1.jpeg", width: 1, height: 1, timestamp: 1250 }),
  line({ type: "before", callId: "c3", startTime: 2200, class: "Page", method: "screenshot", params: {} }),
  line({ type: "after", callId: "c3", endTime: 2210 }),
  line({ type: "screencast-frame", pageId: "page@1", sha1: "frame-2.jpeg", width: 1, height: 1, timestamp: 2230 }),
  // four snapshots of one frame. Literal nodes of the first, in pre-order: 0 HTML, 1 BODY, 2 BUTTON, 3 "Save", 4 INPUT, 5 DIV, 6 "Draft".
  // The second reuses the button and the password input by reference; the third reuses the input two snapshots back; the last has no input.
  snap("c1", "before@c1", 1100, ["HTML", {}, ["BODY", {}, ["BUTTON", { id: "save" }, "Save"], ["INPUT", { type: "password", "data-testid": "pw", "aria-label": "Password", __playwright_value_: "hunter2" }], ["DIV", { id: "status" }, "Draft"]]]),
  snap("c2", "before@c2", 1200, ["HTML", {}, ["BODY", {}, [[1, 2]], [[1, 4]], ["DIV", { id: "status" }, "Draft"]]]),
  snap("c2", "after@c2", 1400, ["HTML", {}, ["BODY", {}, ["BUTTON", { id: "save", "aria-pressed": "true" }, "Save"], [[2, 4]], ["DIV", { id: "status" }, "Draft"]]]),
  snap("c3", "before@c3", 2200, ["HTML", {}, ["BODY", {}, ["BUTTON", { id: "save", "aria-pressed": "true", disabled: "" }, "Save"], ["DIV", { id: "status" }, "Saved"]]]),
].join("\n") + "\n";

const out = process.argv[2];
mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, zip([{ name: "trace.trace", data: trace }, { name: "resources/frame-1.jpeg", data: jpeg("one") }, { name: "resources/frame-2.jpeg", data: jpeg("two") }]));

// the run's assertions record (one failing locator expect on the second call, one passing value expect) and the mapping beside it
const sha = (b) => createHash("sha256").update(b).digest("hex");
const wall = 1700000000000;
const at = (monotonic) => new Date(wall + (monotonic - 1000)).toISOString();
const assertions = JSON.stringify({ test: "synthetic", file: "synthetic.spec.ts", assertions: [
  { index: 1, site: "synthetic.spec.ts:10", text: "await expect(page.locator('#status')).toHaveText('Saved')", matcher: "toHaveText", negated: false, soft: false, at: at(1200), outcome: "fail" },
  { index: 2, site: "synthetic.spec.ts:11", text: "expect(saved).toBeTruthy()", matcher: "toBeTruthy", negated: false, soft: false, at: at(1500), outcome: "pass" },
] }, null, 1) + "\n";
const dir = dirname(out);
writeFileSync(`${dir}/assertions-1.json`, assertions);
writeFileSync(`${dir}/assertions-trace.json`, JSON.stringify({ version: 1, test: "synthetic", assertions: "assertions-1.json", assertionsSha256: sha(assertions), trace: "trace.zip", traceSha256: sha(readFileSync(out)), wallTime: wall, monotonicTime: 1000, toleranceMs: 50,
  rule: "traceMonotonic = monotonicTime + (at - wallTime); traceCall only for an expect call at the same file:line within toleranceMs",
  map: [{ index: 1, site: "synthetic.spec.ts:10", traceMonotonic: 1200, traceCall: "c2", traceStep: "", deltaMs: 0 }, { index: 2, site: "synthetic.spec.ts:11", traceMonotonic: 1500, traceCall: "", traceStep: "", deltaMs: null }] }, null, 1) + "\n");
