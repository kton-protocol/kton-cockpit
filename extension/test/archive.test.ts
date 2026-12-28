// The Archive (kton.briefing.key): its rows, its two pages, a taken decision read only.
import { test } from "node:test";
import assert from "node:assert/strict";
import { archiveNodes, archivePage, chosen, decisionRows, isKeyId, messageRows, takenPage, PAGE_ROWS, VIEWS_SHOWN_FIRST } from "../src/ui/archive.js";
import { csp } from "../src/ui/pages.js";

const day = (n: number) => `2026-01-${String(n).padStart(2, "0")}T10:00:00Z`;
const P = { msg: "p1", title: "Which one?", from: "asker", fromTier: "self", area: "qa", when: day(1), text: "<b>text</b>", why: "it must go on", options: JSON.stringify([{ id: "a", label: "The first", consequence: "fast" }, { id: "b", label: "The second" }]) };

test("archive: a key id is 16 hex digits, nothing else", () => {
  assert.ok(isKeyId("0123456789abcdef") && isKeyId("0123456789ABCDEF"));
  for (const x of [undefined, "", "0123456789abcde", "0123456789abcdef0", "g123456789abcdef", " 0123456789abcdef"]) assert.ok(!isKeyId(x), String(x));
});

test("archive: the views as given, the newest five in the open and the rest under Older; then the pages, without counts", () => {
  const views = Array.from({ length: VIEWS_SHOWN_FIRST + 2 }, (_x, i) => ({ id: `v${i}`, label: `v${i}` }));
  const n = archiveNodes(views, { decisions: "D", messages: "M" });
  assert.deepEqual(n.map((x) => x.label), ["Briefings", "Decisions", "Messages"]);
  assert.deepEqual(n[0]?.children?.map((x) => x.id), ["v0", "v1", "v2", "v3", "v4", "archive:older"]);
  assert.deepEqual([n[0]?.children?.at(-1)?.collapsed, n[0]?.children?.at(-1)?.children?.map((x) => x.id)], [true, ["v5", "v6"]]);
  assert.deepEqual([n[1]?.command?.id, n[2]?.command?.id], ["D", "M"]);
  assert.ok(n.every((x) => x.description === undefined), "nothing here is counted");
  assert.equal(archiveNodes(views.slice(0, 5), { decisions: "D", messages: "M" })[0]?.children?.length, 5, "five: no Older");
  assert.deepEqual(archiveNodes([], { decisions: "D", messages: "M" }).map((x) => x.label), ["Decisions", "Messages"]);
});

test("archive: messages newest first, a closed thread says so, and which name this person", () => {
  const ms = [{ msg: "1", title: "one", from: "x", when: day(1), to: "me" }, { msg: "3", title: "three", from: "x", when: day(3) }, { msg: "2", title: "two", from: "x", when: day(2) }];
  const r = messageRows(ms, (m) => m["msg"] === "3", (m) => m["to"] === "me");
  assert.deepEqual(r.map((x) => [x.id, x.state, x.first]), [["3", "closed", false], ["2", "open", false], ["1", "open", true]]);
});

test("archive: decisions: the waiting ones first in their order, then the taken ones, the last taken first, with what was chosen", () => {
  const p = (id: string) => ({ ...P, msg: id });
  const r = decisionRows([p("w1"), p("w2")], [{ proposal: p("t1"), decides: { choice: "a", when: day(2) } }, { proposal: p("t2"), decides: { choice: "b", when: day(5) } }]);
  assert.deepEqual(r.map((x) => [x.id, x.state, x.first, x.when]), [["w1", "waiting", true, day(1)], ["w2", "waiting", true, day(1)], ["t2", "b · The second", false, day(5)], ["t1", "a · The first", false, day(2)]]);
  assert.equal(chosen(P, { choice: "zz" }), "zz", "an option the proposal does not list");
  assert.equal(chosen(P, { outcome: "https://schema.org/RejectAction" }), "RejectAction", "no option chosen");
});

test("archive: the page escapes what others wrote, carries the shell's CSP, marks the filter and caps what it shows at first", () => {
  const rows = [{ id: 'x"y', title: "<img src=x>", from: "<i>", state: "open", when: day(1), first: true }, { id: "z", title: "z", from: "f", state: "closed", first: false }];
  const h = archivePage({ title: "Messages", intro: "All.", columns: ["From", "Thread", "Age"], filter: { first: "To me", all: "All messages", start: "all" }, rows, now: Date.parse(day(3)), asOf: "10:00:00" }, "N");
  assert.ok(h.includes(csp("N").replace(/'/g, "'")) && !h.includes("<img") && !h.includes("<i>"));
  assert.ok(h.includes('data-open="x&quot;y"') && h.includes("&lt;img src=x&gt;"));
  assert.match(h, /<option value="all" selected>All messages/);
  assert.match(h, /data-row="0" data-first="1".*<td title="2026-01-01T10:00:00Z">2 d<\/td>/);
  assert.match(h, /data-row="1" data-first="0".*<td title="">–<\/td>/, "no date: a dash");
  assert.ok(h.includes(`slice(0,${PAGE_ROWS})`) && h.includes("<th>Message</th>") && h.includes("As of 10:00:00 UTC"));
});

test("archive: a taken decision is read only: the choice marked, who and when, no button and no script", () => {
  const h = takenPage(P, [{ choice: "b", by: "me", byTier: "self", when: day(4), text: "because" }], "N");
  assert.ok(takenPage(P, [{ choice: "b", by: "me", when: day(4), text: "one\ntwo" }], "N").includes('<div class="para" data-testid="taken-text">one\ntwo</div>'), "a comment keeps its lines");
  assert.ok(h.includes("&lt;b&gt;text&lt;/b&gt;") && !h.includes("<button") && !h.includes("<script"));
  assert.match(h, /data-testid="option-b"><div><b>b · The second<\/b><span class="rec" data-testid="chosen">/);
  assert.ok(!/data-testid="option-a"><div><b>a · The first<\/b><span/.test(h));
  assert.ok(h.includes("because") && h.includes(day(4)) && h.includes("was taken"));
});

test("archive: the filter, Show all and the place on the page are kept when the tab was hidden or is drawn again; a new tab starts afresh", () => {
  const now = Date.parse(day(9));
  const row = (i: number) => ({ id: `r${i}`, title: `t${i}`, from: "x", state: "s", first: i % 2 === 0, when: day(1) });
  const page = (n: number, start: "first" | "all" = "all") => archivePage({ title: "Decisions", intro: "", columns: ["From", "Answer", "Age"], filter: { first: "Waiting", all: "All", start }, rows: Array.from({ length: n }, (_x, i) => row(i)), now, asOf: "now" }, "n");
  const open = (html: string, kept: { state?: unknown }) => {
    const script = /<script[^>]*>([\s\S]*?)<\/script>/.exec(html)?.[1] ?? "";
    const on: Record<string, () => void> = {};
    const el = (name: string, x: object = {}) => ({ hidden: false, textContent: "", addEventListener: (t: string, f: () => void) => void (on[`${name}.${t}`] = f), ...x });
    const rows = [...html.matchAll(/<tr data-row="\d+" data-first="(\d)"/g)].map((m) => ({ hidden: false, dataset: { first: m[1] } }));
    const ids: Record<string, { value?: string; hidden: boolean }> = { filter: el("filter", { value: /<option value="(\w+)" selected/.exec(html)?.[1] }), more: el("more"), none: el("none") };
    const window = { scrollY: 0, addEventListener: (t: string, f: () => void) => void (on[`window.${t}`] = f), scrollTo: (_x: number, y: number) => void (window.scrollY = y) };
    new Function("acquireVsCodeApi", "document", "window", script)(() => ({ postMessage: () => undefined, getState: () => kept.state, setState: (x: unknown) => void (kept.state = JSON.parse(JSON.stringify(x))) }), { getElementById: (id: string) => ids[id], querySelectorAll: () => rows, addEventListener: () => undefined }, window);
    return { on, window, filter: ids["filter"] as { value: string }, more: ids["more"] as { hidden: boolean }, shown: () => rows.filter((r) => !r.hidden).length };
  };
  const n = 2 * PAGE_ROWS + 20;
  assert.ok(!page(1).includes('href="#"') && !page(1).includes('id="open"'), "a click on a row does not scroll the page away");
  const kept: { state?: unknown } = {};
  const a = open(page(n), kept);
  assert.deepEqual([a.filter.value, a.shown(), a.window.scrollY], ["all", PAGE_ROWS, 0]);
  a.filter.value = "first";
  a.on["filter.change"]?.();
  const filtered = open(page(n), kept);
  assert.deepEqual([filtered.filter.value, filtered.shown(), filtered.more.hidden], ["first", PAGE_ROWS, false]);
  a.on["more.click"]?.();
  assert.equal(open(page(n), kept).shown(), PAGE_ROWS + 10, "without any scrolling");
  a.window.scrollY = 700;
  a.on["window.scroll"]?.();
  // drawn again with one row more
  const b = open(page(n + 1), kept);
  assert.deepEqual([b.filter.value, b.shown(), b.more.hidden, b.window.scrollY], ["first", PAGE_ROWS + 11, true, 700]);
  assert.deepEqual([open(page(n), {}).filter.value, open(page(n), {}).shown()], ["all", PAGE_ROWS]);
  assert.equal(open(page(n), { state: { filter: "x", top: "y" } }).filter.value, "all", "a state it does not know is left");
  // a list that starts with its first filter, where the person chose all
  const mine: { state?: unknown } = {};
  const c = open(page(4, "first"), mine);
  assert.deepEqual([c.filter.value, c.shown()], ["first", 2]);
  c.filter.value = "all";
  c.on["filter.change"]?.();
  const back = open(page(4, "first"), mine);
  assert.deepEqual([back.filter.value, back.shown()], ["all", 4]);
});
