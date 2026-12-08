// Follow an element (B5, step 3): the snapshot data, node references, selector kinds, password masking, the table's marks. Synthetic
// snapshots only. Nothing here renders markup: a snapshot is arrays and strings, and the table is plain strings.
import { test } from "node:test";
import assert from "node:assert/strict";
import { deflateRawSync, crc32 } from "node:zlib";
import { MAX_NODES, SnapshotStore, parseSelector, roleOf, type RawSnapshot, type SnapNode } from "../src/trace/snapshot.js";
import { ABSENT, MASKED, TOO_LARGE, elementTable, selectorFromInput } from "../src/trace/element.js";
import { parseTraceLines, parseTraceZip, TraceSource } from "../src/trace/reader.js";
import { tracePage } from "../src/trace/view.js";

const snap = (name: string, timestamp: number, html: SnapNode, callId?: string, frame = "f1"): RawSnapshot => ({ frame, name, timestamp, html, ...(callId ? { callId } : {}) });
// literal nodes of S0 in pre-order: 0 HTML, 1 BODY, 2 BUTTON, 3 "Save", 4 INPUT, 5 DIV, 6 "Draft", 7 UL, 8 LI, 9 "one", 10 LI, 11 "two"
const S0: SnapNode = ["HTML", {}, ["BODY", {}, ["BUTTON", { id: "save", "aria-label": "Save", class: "go big" }, "Save"], ["INPUT", { type: "password", "data-testid": "pw", "aria-label": "Password", __playwright_value_: "hunter2" }], ["DIV", { id: "status" }, "Draft"], ["UL", {}, ["LI", {}, "one"], ["LI", {}, "two"]]]];
// S1 reuses the button and the password input of S0 by reference, and has its own status
const S1: SnapNode = ["HTML", {}, ["BODY", {}, [[1, 2]], [[1, 4]], ["DIV", { id: "status" }, "Saving"], [[1, 7]]]];
// S2: the button is disabled and carries aria-pressed; the input is gone
const S2: SnapNode = ["HTML", {}, ["BODY", {}, ["BUTTON", { id: "save", "aria-label": "Save", class: "go big", disabled: "", "aria-pressed": "true" }, "Save"], ["DIV", { id: "status" }, "Saved"]]];
// S3: no button; a reference two back reaches S1's literal DIV (S1's literal nodes: 0 HTML, 1 BODY, 2 DIV, 3 "Saving") through S2's own
const S3: SnapNode = ["HTML", {}, ["BODY", {}, [[2, 2]]]];

function store(): SnapshotStore {
  const s = new SnapshotStore();
  s.add(snap("before@c1", 100, S0, "c1"));
  s.add(snap("before@c2", 200, S1, "c2"));
  s.add(snap("after@c2", 300, S2, "c2"));
  s.add(snap("before@c3", 400, S3, "c3"));
  return s;
}
const follow = (sel: string) => {
  const r = store().follow(sel);
  assert.ok(Array.isArray(r), JSON.stringify(r));
  return r;
};

test("references: a node of an earlier snapshot is found where the later one points, and a referenced subtree's own references count from its snapshot", () => {
  const r = follow('internal:role=button[name="Save"i]');
  assert.deepEqual(r.map((h) => [h.name, h.state?.name ?? null]), [["before@c1", "Save"], ["before@c2", "Save"], ["after@c2", "Save"], ["before@c3", null]]);
  // S3 reaches S1's status node two snapshots back: S1 is the second before S3 in the frame
  assert.deepEqual(follow("#status").map((h) => h.state?.text ?? null), ["Draft", "Saving", "Saved", "Saving"]);
  // a reference to a subtree that holds a reference itself (S1's UL is a reference to S0's): followed through
  assert.deepEqual(follow("ul li").map((h) => h.state?.text ?? null), ["one", "one", null, null]);
  // a reference that points nowhere leaves the node out, never invents one
  const bad = new SnapshotStore();
  bad.add(snap("a", 1, ["HTML", {}, ["BODY", {}, [[5, 9]], ["P", {}, "x"]]]));
  assert.deepEqual((bad.follow("p") as Array<{ state?: { text: string } }>).map((h) => h.state?.text), ["x"]);
});

test("state: role, name, text, value, visible, enabled and the aria attributes; text of an input is empty, its value is its value", () => {
  const a = follow('internal:role=button[name="Save"i]');
  assert.deepEqual([a[0]?.state?.role, a[0]?.state?.visible, a[0]?.state?.enabled, a[0]?.state?.aria], ["button", true, true, { "aria-label": "Save" }]);
  assert.deepEqual([a[2]?.state?.enabled, a[2]?.state?.aria], [false, { "aria-label": "Save", "aria-pressed": "true" }]);
  const st = new SnapshotStore();
  st.add(snap("n", 1, ["HTML", {}, ["BODY", {}, ["LABEL", { for: "u" }, "User name"], ["INPUT", { id: "u", __playwright_value_: "ann" }], ["DIV", { style: "display: none" }, ["BUTTON", {}, "Hidden"]], ["FIELDSET", { disabled: "" }, ["BUTTON", {}, "Off"]]]]));
  const i = (st.follow("#u") as Array<{ state: { role: string; name: string; value: string; text: string } }>)[0]?.state;
  assert.deepEqual([i?.role, i?.name, i?.value, i?.text], ["textbox", "User name", "ann", ""]);
  const h = (st.follow("div button") as Array<{ state: { visible: boolean } }>)[0]?.state;
  assert.equal(h?.visible, false);
  assert.equal((st.follow("fieldset button") as Array<{ state: { enabled: boolean } }>)[0]?.state.enabled, false);
  assert.equal(roleOf({ tag: "A", attrs: {}, kids: [] }), "", "a link without href has no role");
});

test("masking: a password input's value is never read out, in a literal node or in a referenced subtree", () => {
  const r = follow("internal:testid=[data-testid=\"pw\"s]");
  assert.deepEqual(r.map((h) => [h.state?.masked ?? null, h.state?.value ?? null]), [[true, ""], [true, ""], [null, null], [null, null]]);
  assert.ok(!JSON.stringify(r).includes("hunter2"), "the value is nowhere in what is returned");
  const table = elementTable("pw", r, [], 100);
  assert.ok(!JSON.stringify(table).includes("hunter2"));
  assert.ok(table.unchanged.includes(`value ${MASKED}`) || table.rows.some((x) => x.cells.some((c) => c.text === MASKED)));
});

test("selectors: role+name, testid, attribute, text, nth and a chain, css with id, class, tag, attribute and the two combinators", () => {
  const texts = (sel: string) => follow(sel).map((h) => h.state?.role ?? null);
  assert.deepEqual(texts('internal:role=button[name="sav"i]')[0], "button");
  assert.deepEqual(texts('internal:role=button[name="sav"s]')[0], null, "exact is case-sensitive and whole");
  assert.deepEqual(texts('internal:role=button[name="Save"s]')[0], "button");
  assert.equal(texts('internal:role=textbox')[0], "textbox");
  assert.equal(texts('internal:attr=[aria-label="password"i]')[0], "textbox");
  assert.equal(follow('internal:text="draft"i')[0]?.state?.text, "Draft");
  assert.equal(follow('text="Draft"')[0]?.state?.text, "Draft");
  assert.equal(follow('text=draf')[0]?.state?.text, "Draft");
  assert.equal(follow('text="draft"')[0]?.state, undefined, "quoted text is case-sensitive");
  assert.equal(follow("ul >> li >> nth=1")[0]?.state?.text, "two");
  assert.equal(follow("ul >> li >> nth=-1")[0]?.state?.text, "two");
  assert.equal(follow("ul >> li")[0]?.matches, 2);
  assert.equal(follow("button.go.big")[0]?.state?.role, "button");
  assert.equal(follow("[aria-label=Save]")[0]?.state?.role, "button");
  assert.equal(follow('input[type="password"][data-testid^=p]')[0]?.state?.role, "textbox");
  assert.equal(follow("body > div")[0]?.state?.text, "Draft");
  assert.equal(follow("html div")[0]?.state?.text, "Draft");
  assert.equal(follow("css=#save")[0]?.state?.name, "Save");
  assert.equal(follow("#nothing")[0]?.state, undefined);
});

test("selectors: what cannot be followed is said so, never guessed", () => {
  for (const sel of ["button:has(.x)", "internal:has=\".x\"", "internal:has-text=\"a\"i", "internal:and=\"[a]\"", "xpath=//a", "a, b", "li:nth-child(2)", "role=button", "internal:label=\"x\"i", "", "table.x tbody tr:not(.y)"]) {
    const r = parseSelector(sel);
    assert.ok("unsupported" in r, `unsupported: ${sel}`);
  }
  for (const sel of ["internal:role=button[name=\"x\"i]", "internal:testid=[data-testid=\"x\"s]", "ul >> li >> nth=0", "input[role=\"combobox\"]", "#a .b > c"]) assert.ok("steps" in parseSelector(sel), sel);
  assert.deepEqual(parseSelector("internal:role=button[checked]"), { unsupported: "a role selector with an option other than name" });
});

test("field input: a selector as typed, or a role and a name", () => {
  assert.equal(selectorFromInput("button Save"), 'internal:role=button[name="Save"i]');
  assert.equal(selectorFromInput("textbox  User name "), 'internal:role=textbox[name="User name"i]');
  assert.equal(selectorFromInput("tab"), "internal:role=tab");
  assert.equal(selectorFromInput("#status"), "#status");
  assert.equal(selectorFromInput("button.go"), "button.go");
  assert.equal(selectorFromInput("table td"), "table td", "two tags are CSS");
  assert.equal(selectorFromInput("button save"), 'internal:role=button[name="save"i]', "a word that is no tag is a name");
  assert.equal(selectorFromInput("button #x"), "button #x");
  assert.equal(selectorFromInput("  "), undefined);
  assert.equal(selectorFromInput('button He said "hi"'), 'internal:role=button[name="He said \\"hi\\""i]');
});

const calls = parseTraceLines([
  JSON.stringify({ type: "before", callId: "c1", startTime: 100, method: "click", params: { selector: "button" } }),
  JSON.stringify({ type: "after", callId: "c1", endTime: 150 }),
  JSON.stringify({ type: "before", callId: "c2", startTime: 200, method: "click", params: {} }),
  JSON.stringify({ type: "before", callId: "c3", startTime: 400, method: "click", params: {} }),
].join("\n")).calls;

test("table: one row per snapshot with its time and call; a changed cell is marked with the previous value; unchanged columns fold into one line", () => {
  const t = elementTable('internal:role=button[name="Save"i]', follow('internal:role=button[name="Save"i]'), calls, 100);
  assert.deepEqual(t.rows.map((r) => [r.at, r.call, r.phase, r.absent]), [["0.0 s", 1, "before", false], ["0.1 s", 2, "before", false], ["0.2 s", 2, "after", false], ["0.3 s", 3, "before", true]]);
  assert.deepEqual(t.columns.map((c) => c.key), ["enabled", "aria-pressed"], "only what varies is a column");
  assert.deepEqual(t.unchanged, ["role button", "name Save", "text Save", "visible true", "aria-label Save"]);
  const enabled = t.rows.map((r) => r.cells[0]);
  assert.deepEqual(enabled.map((c) => [c?.text, c?.changed]), [["true", false], ["true", false], ["false", true], [undefined, undefined]]);
  assert.equal(enabled[2]?.prev, "was true");
  const pressed = t.rows[2]?.cells[1];
  assert.deepEqual([pressed?.text, pressed?.kind, pressed?.changed, pressed?.prev], ["true", "value", true, "was —"]);
  assert.equal(t.rows[0]?.cells[1]?.kind, "empty");
});

test("table: absent says so and the row after it is all changes; the narrow layout keeps role, name, text and value; the row's tooltip has the rest", () => {
  const t = elementTable("ul li", follow("ul li"), calls, 100);
  assert.equal(t.rows[2]?.absent, true);
  assert.match(t.rows[2]?.tip ?? "", new RegExp(ABSENT));
  const u = elementTable("#status", follow("#status"), calls, 100);
  assert.deepEqual(u.columns.map((c) => [c.key, c.core]), [["text", true]]);
  assert.deepEqual(u.rows.map((r) => [r.cells[0]?.text, r.cells[0]?.changed]), [["Draft", false], ["Saving", true], ["Saved", true], ["Saving", true]]);
  const wide = elementTable('internal:role=button[name="Save"i]', follow('internal:role=button[name="Save"i]'), calls, 100);
  assert.deepEqual(wide.columns.map((c) => c.core), [false, false], "enabled and aria-* are extra columns: hidden when narrow");
  assert.match(wide.rows[0]?.tip ?? "", /role button · name Save · text Save · value — · visible true · enabled true/);
  const after = elementTable("internal:role=button", [{ name: "x", timestamp: 1, matches: 0 }, ...follow('internal:role=button[name="Save"i]').slice(0, 1)], [], 0);
  assert.deepEqual(after.rows[1]?.cells.map((c) => c.changed) ?? [], [], "all folded: no columns, no marks");
  const gone = elementTable("x", [{ name: "x", timestamp: 1, matches: 0 }], [], 0);
  assert.deepEqual([gone.rows[0]?.absent, gone.columns, gone.unchanged], [true, [], []]);
});

// ---- through the archive: the reader, the page, and markup that never reaches it

const line = (o: object) => JSON.stringify(o);
function zipOf(text: string): Buffer {
  const raw = Buffer.from(text);
  const data = deflateRawSync(raw);
  const name = Buffer.from("trace.trace");
  const lh = Buffer.alloc(30);
  lh.writeUInt32LE(0x04034b50, 0); lh.writeUInt16LE(8, 8); lh.writeUInt32LE(crc32(raw), 14); lh.writeUInt32LE(data.length, 18); lh.writeUInt32LE(raw.length, 22); lh.writeUInt16LE(name.length, 26);
  const ch = Buffer.alloc(46);
  ch.writeUInt32LE(0x02014b50, 0); ch.writeUInt16LE(8, 10); ch.writeUInt32LE(crc32(raw), 16); ch.writeUInt32LE(data.length, 20); ch.writeUInt32LE(raw.length, 24); ch.writeUInt16LE(name.length, 28);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(1, 8); end.writeUInt16LE(1, 10); end.writeUInt32LE(46 + name.length, 12); end.writeUInt32LE(30 + name.length + data.length, 16);
  return Buffer.concat([lh, name, data, ch, name, end]);
}
const HOSTILE = '<img src=x onerror="alert(1)"><script>alert(2)</script>';
const TRACE = [
  line({ version: 8, type: "context-options", wallTime: 1, monotonicTime: 0 }),
  line({ type: "before", callId: "c1", startTime: 100, class: "Frame", method: "click", params: { selector: "button" } }),
  line({ type: "frame-snapshot", snapshot: { callId: "c1", snapshotName: "before@c1", frameId: "f", timestamp: 100, html: ["HTML", {}, ["BODY", {}, ["BUTTON", { "aria-label": HOSTILE }, HOSTILE], ["INPUT", { type: "password", __playwright_value_: "s3cret" }]]] } }),
  line({ type: "after", callId: "c1", endTime: 120 }),
  line({ type: "frame-snapshot", snapshot: { callId: "c1", snapshotName: "after@c1", frameId: "f", timestamp: 120, html: ["HTML", {}, ["BODY", {}, [[1, 2]], [[1, 4]]]] } }),
].join("\n");

test("reader: an element is followed from the archive; a selector that cannot be followed says so with the selector; markup stays strings", () => {
  const s = parseTraceZip(zipOf(TRACE), `sha256:${"5".repeat(64)}`);
  assert.ok(s instanceof TraceSource);
  const ok = s.follow("button");
  assert.ok("table" in ok);
  assert.equal(ok.table.rows.length, 2);
  assert.ok(JSON.stringify(ok.table).includes("&lt;") === false && JSON.stringify(ok.table).includes(HOSTILE.slice(0, 8)), "the hostile text is data, as it is");
  assert.ok(!JSON.stringify(s.follow("input")).includes("s3cret"), "a password's value is nowhere in the answer");
  assert.deepEqual(s.follow("button:has(.x)"), { error: "Can't follow this selector here: button:has(.x) (this selector uses a CSS feature that is not followed)" });
  assert.deepEqual(s.follow("   "), { error: "Type a selector, or a role and a name" });
  assert.equal((s.follow("button") as { table: unknown }).table, (s.follow("button") as { table: unknown }).table, "a followed selector is cached");
  const none = parseTraceZip(zipOf(line({ type: "before", callId: "c", startTime: 1, method: "click", params: {} })), "sha256:x");
  assert.ok(none instanceof TraceSource);
  assert.deepEqual(none.follow("a"), { error: "This trace has no snapshots" });
});

test("page: snapshot markup never reaches the page: the page holds no snapshot text, and the table is drawn by textContent only", () => {
  const s = parseTraceZip(zipOf(TRACE), `sha256:${"5".repeat(64)}`) as TraceSource;
  const html = tracePage("t", s.trace, "N");
  assert.ok(!html.includes("alert(") && !html.includes("s3cret") && !html.includes("<img src=x"), "nothing of a snapshot is in the page");
  const script = /<script nonce="N">([\s\S]*)<\/script>/.exec(html)?.[1] ?? "";
  assert.ok(script.includes("trace-el-table") && !/innerHTML|outerHTML|insertAdjacentHTML|document\.write/.test(script), "the table is built with createElement and textContent");
  assert.match(html, /<button type="button" class="fbtn" data-follow="button" aria-label="Follow this element: button" title="Follow this element: button" data-testid="trace-follow-call">Follow<\/button>/);
  assert.match(html, /<datalist id="sels"><option value="button"><\/option><\/datalist>/);
  assert.match(html, /<details class="follow" id="follow"/);
  assert.match(html, /<label for="sel-input">Selector, or role and name<\/label>/);
});

test("page: every call with a selector has a focusable Follow button; it shows on the selected row, on hover and on focus, and is never display:none", () => {
  const trace = parseTraceZip(zipOf(TRACE + "\n" + line({ type: "before", callId: "c9", startTime: 300, method: "screenshot", params: {} }) + "\n" + line({ type: "before", callId: "c8", startTime: 310, method: "click", params: { selector: 'a"b<i>' } })), `sha256:${"5".repeat(64)}`) as TraceSource;
  const html = tracePage("t", trace.trace, "N");
  const rows = html.split("<li ").slice(1);
  assert.equal(rows.length, 3);
  assert.deepEqual(rows.map((r) => /<button type="button" class="fbtn"/.test(r)), [true, false, true], "a button on every row that has a selector");
  assert.ok(!/<button[^>]*tabindex="-1"/.test(html.split("</ol>")[0] ?? ""), "none is taken out of the tab order");
  assert.match(html, /aria-label="Follow this element: a&quot;b&lt;i&gt;" title="Follow this element: a&quot;b&lt;i&gt;"/, "the selector is escaped in the label");
  const css = /<style nonce="N">([\s\S]*?)<\/style>/.exec(html)?.[1] ?? "";
  assert.match(css, /\.tr \.fbtn\{[^}]*opacity:0\}/, "hidden by opacity, so it stays focusable");
  assert.match(css, /\.tr li\.sel \.fbtn,\.tr li:hover \.fbtn,\.tr li:focus-within \.fbtn,\.tr \.fbtn:focus\{opacity:1\}/);
  assert.ok(!/\.fbtn[^{]*\{[^}]*display:\s*none/.test(css) && !/\.fbtn[^{]*\{[^}]*visibility:\s*hidden/.test(css), "never display:none or visibility:hidden");
  assert.match(css, /\.tr \.el-error\{color:var\(--wb-muted\)\}/, "the refusal stays muted");
});

test("snapshots: a document whose references share subtrees is followed within a node budget, not walked in full", () => {
  const levels: unknown[] = [];
  for (let k = 0; k < 40; k++) levels.push(["DIV", {}, [[0, k + 2]], [[0, k + 2]]]);
  const s = new SnapshotStore();
  s.add({ frame: "f", name: "before@c1", callId: "c1", timestamp: 1, html: ["HTML", {}, ...levels] as never });
  const t0 = Date.now();
  const r = s.follow("#nope");
  assert.ok(Array.isArray(r) && r.length === 1);
  assert.ok(Date.now() - t0 < 2000, `took ${Date.now() - t0} ms`);
  assert.ok(MAX_NODES > 0);
});

test("snapshots: a snapshot cut at the budget is too large to follow, never 'not in the page'; an element found in what was read still shows", () => {
  const levels: unknown[] = [];
  for (let k = 0; k < 40; k++) levels.push(["DIV", {}, [[0, k + 2]], [[0, k + 2]]]);
  const html = ["HTML", {}, ["BODY", {}, ["P", { id: "early" }, "here"]], ...levels] as never;
  const s = new SnapshotStore();
  s.add({ frame: "f", name: "before@c1", callId: "c1", timestamp: 1, html });
  const none = s.follow("#late") as Array<{ tooLarge?: boolean; state?: unknown }>;
  assert.deepEqual([none[0]?.tooLarge, none[0]?.state], [true, undefined]);
  const t = elementTable("#late", none as never, [], 0);
  assert.deepEqual([t.rows[0]?.absent, t.rows[0]?.note], [true, TOO_LARGE]);
  assert.match(t.rows[0]?.tip ?? "", /too large to follow/);
  assert.ok(!/not in the page/.test(t.rows[0]?.tip ?? ""));
  const small = new SnapshotStore();
  small.add({ frame: "f", name: "n", timestamp: 1, html: ["HTML", {}, ["BODY", {}, ["P", {}, "x"]]] });
  const gone = elementTable("#no", small.follow("#no") as never, [], 0);
  assert.equal(gone.rows[0]?.note, ABSENT);
  const found = s.follow("#early") as Array<{ tooLarge?: boolean; state?: { text: string } }>;
  assert.deepEqual([found[0]?.tooLarge, found[0]?.state?.text], [undefined, "here"], "found before the cut");
});

test("snapshots: a reference that points at its own ancestor ends there, it does not recurse", () => {
  // literal nodes: 0 HTML, 1 BODY, 2 DIV; the DIV holds a reference to the BODY, which holds the DIV
  const s = new SnapshotStore();
  s.add({ frame: "f", name: "a", timestamp: 1, html: ["HTML", {}, ["BODY", {}, ["DIV", { id: "d" }, [[0, 1]]]]] });
  const r = s.follow("#d") as Array<{ state?: { role: string }; matches: number }>;
  assert.equal(r.length, 1);
  // the reference is expanded once (the DIV, its own BODY and that DIV again, whose reference ends there); without the guard the cycle
  // runs down to the depth limit and matches over a hundred
  assert.equal(r[0]?.matches, 2);
  // a reference to itself, and to a node that comes later in a snapshot not yet seen: nothing is invented
  const t = new SnapshotStore();
  t.add({ frame: "f", name: "a", timestamp: 1, html: ["HTML", {}, [[0, 0]], [[3, 0]], ["P", { id: "p" }, "x"]] });
  const q = t.follow("#p") as Array<{ state?: { text: string } }>;
  assert.equal(q[0]?.state?.text, "x");
});

test("snapshots: a node half-built when one snapshot hit the budget is not reused by the next: that snapshot builds it whole", () => {
  const s = new SnapshotStore();
  const filler = ["DIV", {}, ...Array.from({ length: MAX_NODES - 500 }, () => "x")];
  const p = ["DIV", { id: "p" }, ...Array.from({ length: 1000 }, () => ["SPAN", {}]), ["BUTTON", { id: "b" }, "ok"]];
  const idxP = 2 + (MAX_NODES - 500); // the literal pre-order of the first: HTML, filler, its strings, then P
  s.add({ frame: "f", name: "before@c1", callId: "c1", timestamp: 1, html: ["HTML", {}, filler, [[0, idxP]], p] as never });
  s.add({ frame: "f", name: "after@c1", callId: "c1", timestamp: 2, html: ["HTML", {}, [[1, idxP]]] as never });
  const r = s.follow("#b") as Array<{ name: string; tooLarge?: boolean; state?: { text: string } }>;
  assert.deepEqual([r[0]?.name, r[0]?.tooLarge, r[0]?.state], ["before@c1", true, undefined], "the first is cut");
  assert.deepEqual([r[1]?.name, r[1]?.tooLarge, r[1]?.state?.text], ["after@c1", undefined, "ok"], "the second is not: the button is found");
});
