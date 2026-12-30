// The read-only Claim page: title rules, meta line, closed line, references, the All fields fold, the subject link, escaping.
import { test } from "node:test";
import assert from "node:assert/strict";
import { fileCandidates, pickDigits, pickLabel, claimPage, claimTitle, dayMonth, inWords, hexOfId, type ClaimView } from "../src/ui/claim.js";

const H = (c: string) => c.repeat(64);
const I = (c: string) => `https://kton.dev/o/${H(c)}`;
const NOW = Date.parse("2026-12-08T12:00:00Z");
const meta = { c: I("5"), s: "https://kton.dev/agent/aaaa", pred: "https://example.org/v/done", tpl: "https://example.org/v/done", from: "lab-signer", fromTier: "self", when: "2026-12-06T12:00:00Z", scopeLabel: "demo" };
const F = "https://kton.dev/v/lab/";
const view = (over: Partial<ClaimView> = {}): ClaimView => ({ id: `sha256:${H("5")}`, meta, fields: [], related: [], now: NOW, ...over });
const page = (v: ClaimView) => claimPage(v, "n0nce");

test("title: the title field, else the template in words by the signer; never the raw predicate", () => {
  assert.match(page(view({ fields: [{ p: `${F}title`, o: "My title" }] })), /<h1[^>]*>My title<\/h1>/);
  assert.match(page(view()), /<h1[^>]*>Done by lab-signer<\/h1>/);
  assert.equal(claimTitle(undefined, "https://example.org/v/doesThing", "x"), "Does thing by x");
  assert.equal(claimTitle(undefined, "https://example.org/v/has-more", undefined), "Has more by an unknown signer");
  assert.equal(inWords("https://example.org/v/proposes"), "Proposes");
  assert.ok(!page(view()).includes("<h1 data-testid=\"claim-title\">https://"), "no raw predicate");
  assert.match(page(view()), /<title>Claim 55555555<\/title>/);
});

test("meta line: signer, tier, age and scope, the full date in a tooltip; no signature wording for a verified claim", () => {
  const html = page(view());
  assert.match(html, /data-testid="claim-meta">lab-signer · self · <span title="2026-12-06T12:00:00Z">2 d ago<\/span> · <span class="nw">scope demo<\/span></);
  assert.doesNotMatch(html, /not verified/i);
});

test("withdrawn or closed line comes first, from what the packages' queries say", () => {
  // ADR-035: withdrawn is the withdrawals query's row with byProposer true, whatever the withdrawing template is called
  const w = page(view({ withdrawals: [{ x: I("6"), byProposer: true, from: "x-signer", when: "2026-12-08T09:00:00Z" }] }));
  assert.match(w, /data-testid="closed">Withdrawn by its proposer, x-signer · 08\.12\.</);
  assert.ok(w.indexOf("data-testid=\"closed\"") < w.indexOf("data-testid=\"claim-body\"") || !w.includes("claim-body"));
  // by another key: no withdrawal, and the page says who signed it
  const other = page(view({ withdrawals: [{ x: I("6"), byProposer: false, from: "bob", when: "2026-12-08T09:00:00Z" }] }));
  assert.doesNotMatch(other, /data-testid="closed"/, "a withdraws by another key withdraws nothing");
  assert.match(other, /data-testid="withdrawal-other">A withdrawal by bob, who is not its proposer · 08\.12\.: it stays as it was</);
  // a predicate ending in withdraws is no withdrawal by itself
  assert.doesNotMatch(page(view({ related: [{ x: I("6"), p: `${F}about`, pred: "https://example.org/v/withdraws", s: "https://kton.dev/agent/aaaa", from: "x-signer" }] })), /data-testid="closed"/);
  // closed is what the packages' answers query says closes it, whatever its template is called
  assert.match(page(view({ closers: [{ x: I("6"), p: "answers", from: "y", when: "2026-12-07T09:00:00Z" }] })), /Closed by y · 07\.12\./);
  assert.doesNotMatch(page(view({ related: [{ x: I("6"), p: `${F}answers`, pred: "https://example.org/v/done", from: "y", when: "2026-12-07T09:00:00Z" }] })), /data-testid="closed"/, "a template name closes nothing");
  assert.doesNotMatch(page(view()), /data-testid="closed"/);
  assert.equal(dayMonth(undefined), "");
});

test("a proposal for another decider says whose it is, before its text; a withdrawn or closed one says only that", () => {
  const html = page(view({ decider: "a<b", fields: [{ p: `${F}text`, o: "The text" }] }));
  assert.match(html, /class="for" data-testid="for-another">This is for <span class="mono">a&lt;b<\/span> to decide\./);
  assert.ok(html.indexOf('data-testid="for-another"') < html.indexOf('data-testid="claim-body"'));
  assert.doesNotMatch(page(view()), /for-another/);
  for (const over of [{ withdrawals: [{ x: I("6"), byProposer: true, from: "x" }] }, { closers: [{ x: I("6"), p: "answers", from: "y" }] }]) assert.doesNotMatch(page(view({ decider: "ab", ...over })), /for-another/);
});

test("a proposal's options are a list to read, the recommended one marked; what cannot be read as one stays as it is", () => {
  const opts = [{ id: "a", label: "Build <39>", consequence: `tested, see sha256:${H("7")}` }, { id: "b", label: "Build 41" }];
  const of = (options: string, recommended?: string, over: Partial<ClaimView> = {}) => page(view({ fields: [{ p: `${F}text`, o: "The text" }, { p: `${F}options`, o: options }, ...(recommended ? [{ p: `${F}recommended`, o: recommended }] : [])], ...over }));
  const main = (html: string) => html.slice(html.indexOf("<h1"), html.indexOf('data-testid="all-fields"'));
  const html = of(JSON.stringify(opts), "b");
  assert.match(main(html), /data-testid="option-a"><b>a · Build &lt;39&gt;<\/b><div class="muted">tested, see <span class="hash mono"/);
  assert.match(main(html), /data-testid="option-b"><b>b · Build 41<\/b><span class="rec" data-testid="recommended">recommended<\/span><\/div>/);
  assert.equal(main(html).split('data-testid="recommended"').length, 2, "one is marked");
  assert.ok(html.indexOf('data-testid="claim-body"') < html.indexOf('data-testid="options"'));
  assert.doesNotMatch(main(html), /&quot;consequence&quot;|<span class="k">Recommended|<button data-choice|type="radio"/, "no raw text, no second word for the mark, nothing to choose");
  assert.ok(html.slice(html.indexOf('data-testid="all-fields"')).includes("&quot;id&quot;:&quot;a&quot;"), "the raw text stays under All fields");
  // what a package's check says about the options stands under them, about a recommendation without a line in the checks' section
  const checked = of(JSON.stringify(opts), "b", { checks: { entries: [{ label: "L", state: { status: "ok", total: 2, rows: [{ problem: "too-few", field: "options" }, { problem: "odd-choice", field: "recommended" }] } }] } });
  const under = checked.indexOf('data-field="options"');
  assert.ok(under > 0 && under < checked.indexOf('data-testid="options"') && checked.indexOf('data-testid="option-b"') < checked.search(/too.few/i), "under the list");
  assert.match(main(checked), /odd.choice/i);
  // a recommendation that names no option keeps its line
  assert.match(main(of(JSON.stringify(opts), "z")), /<span class="k">Recommended<\/span><span class="v">z</);
  // never less than the claim says: one entry that is no option, and the whole value is shown as it is
  for (const raw of [JSON.stringify([...opts, { id: "c" }]), JSON.stringify([...opts, "c"]), JSON.stringify([...opts, 5]), JSON.stringify([...opts, null]), JSON.stringify([...opts, { id: "c", label: "x", cost: "EUR 5000" }]), JSON.stringify([...opts, { id: "c", label: "x", consequence: ["one", "two"] }]), "a or b", "[]", '{"id":"a","label":"x"}']) {
    const other = main(of(raw, "a"));
    assert.doesNotMatch(other, /data-testid="options"/, raw);
    assert.match(other, /<span class="k">Options<\/span>/, raw);
    assert.match(other, /<span class="k">Recommended<\/span><span class="v">a</, raw);
  }
});

test("body is the text or outcome; About links a claim id; references show titles; an unreadable reference is a muted row, the same for a wrong id", () => {
  const fields = [
    { p: `${F}text`, o: "The <b>text</b>" },
    { p: "https://kton.dev/v/about", o: I("7"), ref: true, rt: "Subject title" },
    { p: `${F}answers`, o: I("8"), ref: true, rt: "Asked thing" },
    { p: `${F}evidence`, o: I("9") },
    { p: `${F}closes`, o: I("a") },
  ];
  const html = page(view({ fields, related: [{ x: I("b"), p: `${F}answers`, pred: "https://example.org/v/done", from: "z", title: "Reply" }] }));
  assert.match(html, /data-testid="claim-body">The &lt;b&gt;text&lt;\/b&gt;</, "escaped");
  assert.match(html, /data-testid="about">About: <a href="#" data-open="sha256:7{64}">Subject title<\/a>/);
  assert.match(html, /Answers: <a href="#" data-open="sha256:8{64}">Asked thing<\/a> \(<span[^>]*data-copy="sha256:8{64}">88888888<\/span>\)/);
  assert.match(html, /Answered by: <a href="#" data-open="sha256:b{64}">Reply<\/a>/);
  const row = (c: string) => /<div class="ref muted" data-testid="reference">(Evidence|Closes): <span[^>]*>.{8}<\/span> · no claim with this id that this window can read<\/div>/.exec(html.slice(html.indexOf(`data-copy="sha256:${H(c)}"`) - 200));
  assert.ok(html.includes(`Evidence: <span class="hash mono" tabindex="0" role="button" title="sha256:${H("9")}" data-copy="sha256:${H("9")}">99999999</span> · no claim with this id that this window can read`));
  assert.ok(html.includes(`Closes: <span class="hash mono" tabindex="0" role="button" title="sha256:${H("a")}" data-copy="sha256:${H("a")}">aaaaaaaa</span> · no claim with this id that this window can read`));
  // identical wording and markup for any unreadable id: swap the id and the lines are equal
  const a = page(view({ fields: [{ p: `${F}answers`, o: I("1") }] }));
  const b = page(view({ fields: [{ p: `${F}answers`, o: I("2") }] }));
  assert.equal(a.replaceAll("1".repeat(8), "X").replaceAll("1".repeat(64), "Y"), b.replaceAll("2".repeat(8), "X").replaceAll("2".repeat(64), "Y"));
  assert.doesNotMatch(a, /data-open="sha256:1/, "no link for it");
  void row;
});

test("other fields in words; All fields is a collapsed details with the raw fields; no acts, a Copy id control; values escaped", () => {
  const fields = [{ p: `${F}workItem`, o: "<script>x</script>" }, { p: `${F}title`, o: "T" }];
  const html = page(view({ fields }));
  assert.match(html, /<span class="k">Work item<\/span><span class="v">&lt;script&gt;x&lt;\/script&gt;<\/span>/);
  assert.match(html, /<details data-testid="all-fields"><summary>All fields<\/summary>/);
  assert.doesNotMatch(html, /<details[^>]* open/);
  assert.ok(html.includes("<code>https://kton.dev/v/lab/workItem</code>"), "raw predicate only in All fields");
  assert.doesNotMatch(html, /<script>x/);
  const body = html.slice(html.indexOf("<body>")).replace(/<script[\s\S]*<\/script>/, "");
  assert.doesNotMatch(body, /data-choice|data-testid="answer|data-intent|Sign\b/, "no acts");
  assert.equal((body.match(/<button/g) ?? []).length, 1, "only Copy id");
  assert.match(html, /data-testid="copy-id"/);
  assert.equal(hexOfId(`https://kton.dev/o/${H("c")}`), H("c"));
});

test("package views are listed below and open by index", () => {
  const html = page(view({ slots: [{ label: "Review view", description: "pkg" }] }));
  assert.match(html, /<h2>Package views<\/h2><div class="slot"><button class="secondary" data-slot="0"[^>]*>Review view<\/button> <span class="muted">pkg<\/span>/);
});

test("the rows of two package views stand apart, so that the lower button does not cover the focus ring of the upper one", () => {
  const html = page(view({ slots: [{ label: "Review view" }, { label: "Report view" }] }));
  assert.equal((html.match(/<div class="slot"><button class="secondary" data-slot=/g) ?? []).length, 2);
  // the ring's line stands outside its offset, so the rows need more than both between them
  const [, line, off] = /button:focus-visible,summary:focus-visible\{outline:(\d+)px solid [^;]*;outline-offset:(\d+)px\}/.exec(html) ?? [];
  const ring = Number(line) + Number(off);
  const gap = Number(/\.slot \+ \.slot\{margin-top:(\d+)px\}/.exec(html)?.[1]);
  assert.ok(gap > ring, `a gap of ${gap} px for a ring that ends ${ring} px from its button`);
});

test("the page of a claim decides nothing: none of its buttons is in the strong colour, and the words beside a button stand off its focus ring", () => {
  const html = page(view({ slots: [{ label: "Review view", description: "pkg" }] }));
  const buttons = html.match(/<button[^>]*>/g) ?? [];
  assert.equal(buttons.length, 2, "Package views and Copy id");
  for (const b of buttons) assert.match(b, /class="secondary"/);
  // with the space between them, about 8 px
  assert.match(html, /button\.secondary\{margin-right:4px\}/);
});

test("pick labels name one claim each: more digits when two matches differ only after the 8th", () => {
  const rows = [{ c: `https://kton.dev/o/aaaaaaaa1${"0".repeat(55)}`, from: "s", tpl: "t" }, { c: `https://kton.dev/o/aaaaaaaa2${"0".repeat(55)}`, from: "s", tpl: "t" }];
  assert.equal(pickDigits(rows), 9);
  assert.notEqual(pickLabel(rows[0] ?? {}, NOW, 9), pickLabel(rows[1] ?? {}, NOW, 9));
  assert.equal(pickDigits([rows[0] ?? {}]), 8);
});

test("Signed files rows: escaped, the name a link only when the bytes are here, after the body and before References", () => {
  const html = page(view({
    fields: [{ p: `${F}text`, o: "body" }, { p: `${F}answers`, o: I("8"), ref: true, rt: "R" }],
    signed: [{ name: "<b>x</b>.txt", hex: H("3"), state: "found", work: "changed" }, { name: "y.txt", hex: H("4"), state: "off" }, { name: "z", hex: H("5"), state: "big" }],
  }));
  assert.match(html, /data-signed="0"[^>]*>&lt;b&gt;x&lt;\/b&gt;\.txt<\/a>/);
  assert.match(html, /· changed since · <a href="#" data-compare="0"/);
  assert.match(html, /y\.txt<\/span> · <span[^>]*>signed 44444444<\/span> · <span class="muted">not kept: this repository keeps no copies<\/span>/);
  assert.doesNotMatch(html, /data-signed="1"|data-compare="1"|data-compare="2"/);
  assert.ok(html.indexOf("claim-body") < html.indexOf("Signed files") && html.indexOf("Signed files") < html.indexOf("<h2>References"));
  assert.ok(!html.includes("<b>x</b>"));
});

test("fileCandidates: a hash that is no readable claim, not the claim's own plumbing", () => {
  const c = fileCandidates([
    { p: "https://kton.dev/v/about", o: `sha256:${H("1")}` },
    { p: `${F}file`, o: I("2") },
    { p: `${F}answers`, o: I("3") },
    { p: "https://kton.dev/v/prev", o: I("4") },
    { p: `${F}ref`, o: I("5"), ref: true },
    { p: `${F}note`, o: "no hash" },
  ]);
  assert.deepEqual(c.map((x) => [x.hex[0], x.label, x.reference]), [["1", "Subject", false], ["2", "File", false], ["3", "Answers", true]]);
});

test("a binary signed file keeps its path as text with the size, and offers no link and no compare", () => {
  const html = page(view({ signed: [{ name: "logo.png", hex: H("6"), state: "binary", size: "12 KiB", work: "changed" }] }));
  assert.match(html, /data-testid="signed-name">logo\.png<\/span> · <span[^>]*>signed 66666666<\/span> · changed since · <span class="muted" data-testid="signed-binary">binary file, 12 KiB; not shown as text<\/span>/);
  assert.doesNotMatch(html, /data-signed=|data-compare=/);
});

test("D1: All fields wraps at narrow widths: fixed table layout, break-anywhere cells and code, no fixed widths in px", () => {
  const html = page(view({ fields: [{ p: "https://kton.dev/v/lab/aVeryLongPredicateNameThatHasNoBreakOpportunitiesAtAll", o: "x".repeat(200) }] }));
  assert.match(html, /details table\{table-layout:fixed;width:100%\}/);
  assert.match(html, /details td\{overflow-wrap:anywhere;word-break:break-all\}/);
  assert.match(html, /details code\{overflow-wrap:anywhere;word-break:break-all\}/);
  assert.match(html, /\.ref\{margin:2px 0\}/);
  assert.doesNotMatch(html.slice(html.indexOf("<body>")), /\swidth=|nowrap/, "nothing in the body forces a width or no-wrap");
});

test("F2: a subject that is one of the signed files is not an unreadable claim: no 'no claim' line, it shows under Signed files", () => {
  const html = page(view({ fields: [{ p: "https://kton.dev/v/about", o: `sha256:${H("4")}` }], signed: [{ name: "Subject file", hex: H("4"), state: "notHere" }] }));
  assert.doesNotMatch(html, /no claim with this id/);
  assert.doesNotMatch(html, /data-testid="about"/);
  assert.match(html, /Subject file<\/span> · <span[^>]*>signed 44444444/);
  // a subject that is no signed file stays a reference line
  assert.match(page(view({ fields: [{ p: "https://kton.dev/v/about", o: `sha256:${H("4")}` }] })), /About: .*no claim with this id that this window can read/);
});

test("F3: a withdrawal is not repeated under Answered by, whoever signed it; a claim whose template answers this one's is (G4)", () => {
  const w = { x: I("6"), p: `${F}answers`, pred: "https://example.org/v/withdraws", s: "https://kton.dev/agent/aaaa", from: "x" };
  const ans = { x: I("7"), p: `${F}answers`, pred: "https://example.org/v/done", from: "y" };
  const html = page(view({ related: [w, ans], withdrawals: [{ x: I("6"), byProposer: true, from: "x" }] }));
  assert.match(html, /Withdrawn by its proposer, x/);
  assert.doesNotMatch(html, /Answered by: [^<]*<a[^>]*>Withdraws by/);
  assert.match(html, /Answered by: <a[^>]*>Done by y<\/a>/);
  assert.doesNotMatch(page(view({ related: [w], withdrawals: [{ x: I("6"), byProposer: false, from: "x" }] })), /Answered by/, "another key's withdrawal is said on its own line");
  // a decides about the proposal (its template declares answers: proposes) is answered by, though it refers by about
  const dec = { x: I("8"), p: "https://kton.dev/v/about", pred: "https://kton.dev/v/decisions/decides", from: "z" };
  assert.match(page(view({ related: [dec], answeredBy: [dec] })), /Answered by: <a[^>]*>Decides by z<\/a>/);
});

test("F4: an outcome IRI is shown in words; any other IRI as its last segment with the IRI in a tooltip", () => {
  const body = (o: string) => page(view({ fields: [{ p: `${F}outcome`, o }] }));
  assert.match(body("https://schema.org/AcceptAction"), /data-testid="claim-body">accepted</);
  assert.match(body("https://schema.org/RejectAction"), /data-testid="claim-body">rejected</);
  assert.match(body("https://example.org/v/NeedsMoreWork"), /data-testid="claim-body"><span title="https:\/\/example\.org\/v\/NeedsMoreWork">Needs more work<\/span>/);
  assert.match(body("done and dusted"), /data-testid="claim-body">done and dusted</);
  const other = page(view({ fields: [{ p: `${F}text`, o: "t" }, { p: `${F}outcome`, o: "https://schema.org/AcceptAction" }] }));
  assert.match(other, /<span class="k">Outcome<\/span><span class="v">accepted<\/span>/);
  // the package's words for a value (its controls' input titles) come first, the value in the tooltip
  const labelled = page(view({ fields: [{ p: `${F}outcome`, o: "https://example.org/v/Ok" }], labels: { outcome: { "https://example.org/v/Ok": "fine by us" } } }));
  assert.match(labelled, /data-testid="claim-body"><span title="https:\/\/example\.org\/v\/Ok">fine by us<\/span>/);
});

test("hash chips' screen-reader text stays hidden: the page carries the .hide rule wherever it shows a chip (else the full IRI shows and forces the page wide)", () => {
  const html = page(view({ fields: [{ p: `${F}text`, o: `see sha256:${"a".repeat(64)}` }] }));
  assert.match(html, /class="hide"/, "a chip with its screen-reader text is on the page");
  assert.match(html, /\.hide\{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect\(0 0 0 0\)/, "and the rule that hides it");
});

test("the signed-file intents carry the page's width", () => {
  const html = page(view({ signed: [{ name: "a.txt", hex: H("3"), state: "found", work: "changed" }] }));
  assert.match(html, /kind:'signed',index:Number\(g\.dataset\.signed\),width:document\.documentElement\.clientWidth/);
  assert.match(html, /kind:'compare',index:Number\(c\.dataset\.compare\),width:document\.documentElement\.clientWidth/);
});
