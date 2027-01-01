// Every PR 1 webview carries the host-owned CSP: default-src 'none', style and script by nonce,
// connect-src 'none', no 'unsafe-inline' and no style= attributes.
import { test } from "node:test";
import assert from "node:assert/strict";
import { composePage, csp, decisionPage, hashChip, notADecision, LINKED_TOOLTIP, resultsPage, shortenHashes, signDialogPage, threadPage } from "../src/ui/pages.js";

const N = "n0nce";
const row = { msg: `https://kton.dev/o/${"1".repeat(64)}`, title: "T", text: "x", options: JSON.stringify([{ id: "a", label: "A" }]) };
const pages: Record<string, string> = {
  decision: decisionPage(row, N, { records: [{ by: "agent-claims", byTier: "agent", choice: "a" }] }),
  decisionDisabled: decisionPage(row, N, { cannotSign: "no person key" }),
  thread: threadPage(row, [], N, { answerable: true, draft: "d", error: "e" }),
  threadAnswered: threadPage(row, [{ by: "a", byTier: "self", outcome: "ok" }], N),
  compose: composePage({ name: "requests", fields: { title: { type: "string", required: true } } }, N, { values: { title: "t" }, missing: ["about"], error: "x" }),
  results: resultsPage("ask x", [{ a: "1" }], N),
  signDialog: signDialogPage("Sign", "detail", "person", N),
};

test("every PR 1 page: host-owned CSP, no 'unsafe-inline', connect-src 'none', no style attributes", () => {
  for (const [name, html] of Object.entries(pages)) {
    const metas = [...html.matchAll(/<meta http-equiv="Content-Security-Policy" content="([^"]*)">/g)].map((m) => m[1]);
    assert.equal(metas.length, 1, `${name}: one CSP`);
    const policy = metas[0] ?? "";
    assert.equal(policy, csp(N), name);
    assert.ok(!policy.includes("unsafe-inline"), `${name}: no 'unsafe-inline'`);
    assert.match(policy, /(^|; )default-src 'none'(;|$)/, name);
    assert.match(policy, /(^|; )connect-src 'none'(;|$)/, name);
    assert.match(policy, /(^|; )style-src 'nonce-n0nce'(;|$)/, name);
    assert.match(policy, /(^|; )script-src 'nonce-n0nce'(;|$)/, name);
    assert.ok(!/\sstyle=/.test(html), `${name}: no style= attribute`);
    for (const tag of html.matchAll(/<(style|script)\b([^>]*)>/g)) assert.match(tag[2] ?? "", /nonce="n0nce"/, `${name}: <${tag[1]}> carries the nonce`);
  }
});

test("a 64-hex hash is shown as 8 hex with the full value in the tooltip and for copying; the decision head uses it", () => {
  const full = `sha256:${"ab".repeat(32)}`;
  const c = hashChip(full);
  assert.match(c, /class="hash mono"[^>]*title="sha256:(ab){32}"[^>]*data-copy="sha256:(ab){32}">sha256:abababab…</);
  assert.equal(hashChip("not a hash"), "not a hash");
  const t = shortenHashes(`run-artifact:r/x.png@${full} and https://kton.dev/o/${"cd".repeat(32)}`);
  assert.equal((t.match(/class="hash mono"/g) ?? []).length, 2);
  assert.doesNotMatch(t.replace(/<span class="hide">[^<]*<\/span>/g, "").replace(/title="[^"]*"|data-copy="[^"]*"/g, ""), /[0-9a-f]{64}/, "no 64-hex in the visible text");
  assert.match(decisionPage(row, N), /class="hash mono"[^>]*>sha256:11111111…/);
});

test("a record box says why it is no decision: with the signer and the proposal's decider named, else the rule; linked in the tooltip", () => {
  const rec = [{ by: "agent-claims", byTier: "agent", choice: "a" }];
  const named = decisionPage({ msg: "sha256:" + "1".repeat(64), title: "T", options: "", decider: "lead-claims" }, N, { records: rec });
  assert.match(named, /Not a decision: agent-claims is not a person key, and not lead-claims or a key linked to it\./);
  assert.match(named, /title="linked = both keys signed that they belong together, not withdrawn"/);
  const general = decisionPage({ msg: "sha256:" + "1".repeat(64), title: "T", options: "" }, N, { records: rec });
  assert.match(general, /Not a decision: only a person key, the decider, or a key linked to the decider decides\./);
  assert.equal(notADecision(undefined, "lead-claims"), "Not a decision: only a person key, the decider, or a key linked to the decider decides.");
  assert.ok(LINKED_TOOLTIP.includes("not withdrawn"));
});

// DESIGN §6.10: a clean success shows "Closing… · Keep open", asks to close after 2000 ms, and Keep open, a click or a selection stops it
test("sign dialog: an outcome with close shows the closing line and asks to close after 2000 ms; Keep open, a click or a selection keeps it", () => {
  const html = signDialogPage("Sign", "detail", "person", N);
  assert.match(html, /<div id="closing" class="muted" data-testid="sign-closing" hidden>Closing… · <button id="keep-open" type="button" class="keep" data-testid="sign-keep-open">Keep open<\/button><\/div>/);
  const script = new RegExp(`<script nonce="${N}">([\\s\\S]*)</script>`).exec(html)?.[1] ?? "";
  const run = () => {
    type El = { id: string; hidden: boolean; listeners: Record<string, () => void>; [k: string]: unknown };
    const els: Record<string, El> = {};
    const el = (id: string): El => {
      const listeners: Record<string, () => void> = {};
      return (els[id] ??= { id, hidden: id === "closing", textContent: "", dataset: {}, listeners, append: () => undefined, focus: () => undefined, setAttribute: () => undefined, addEventListener: (n: string, f: () => void) => void (listeners[n] = f) });
    };
    const doc: Record<string, (e: unknown) => void> = {};
    let selection = "";
    const document = { getElementById: el, createElement: () => el("x" + Math.random()), getSelection: () => ({ toString: () => selection }), addEventListener: (n: string, f: (e: unknown) => void) => { doc[n] = doc[n] ? ((p) => (e: unknown) => (p(e), f(e)))(doc[n]) : f; } };
    const messages: Array<(e: unknown) => void> = [];
    const window = { addEventListener: (n: string, f: (e: unknown) => void) => void (n === "message" && messages.push(f)) };
    const posted: unknown[] = [];
    const timers = new Map<number, { f: () => void; ms: number }>();
    let next = 1;
    const setTimeout = (f: () => void, ms: number) => (timers.set(next, { f, ms }), next++);
    const clearTimeout = (id: number) => void timers.delete(id);
    new Function("document", "window", "acquireVsCodeApi", "setTimeout", "clearTimeout", "navigator", script)(document, window, () => ({ postMessage: (m: unknown) => posted.push(m) }), setTimeout, clearTimeout, {});
    const outcome = (m: Record<string, unknown>) => messages.forEach((f) => f({ data: { type: "outcome", ...m } }));
    const fire = () => { const all = [...timers.values()]; timers.clear(); all.forEach((t) => t.f()); };
    return { els, el, doc, posted, timers, outcome, fire, select: (s: string) => { selection = s; doc["selectionchange"]?.({}); } };
  };
  const sha = `sha256:${"a".repeat(64)}`;
  // clean success: the line shows, one 2000 ms timer, and when it fires the page asks to close
  let p = run();
  p.outcome({ ok: true, text: `Signed ${sha}`, close: true });
  assert.equal(p.el("closing").hidden, false, "Closing… · Keep open shows");
  assert.deepEqual([...p.timers.values()].map((t) => t.ms), [2000]);
  p.fire();
  assert.deepEqual(p.posted, [{ type: "close" }]);
  // without close (pending, stored but refused, unknown, failed): no line, no timer
  for (const m of [{ ok: true, text: `Signed ${sha}, not yet committed` }, { ok: false, text: "Unknown whether signed", close: true }]) {
    p = run();
    p.outcome(m);
    assert.equal(p.el("closing").hidden, true, JSON.stringify(m));
    assert.equal(p.timers.size, 0, JSON.stringify(m));
  }
  // Keep open
  p = run();
  p.outcome({ ok: true, text: `Signed ${sha}`, close: true });
  p.el("keep-open").listeners["click"]?.();
  assert.equal(p.timers.size, 0, "Keep open stops the timer");
  assert.equal(p.el("closing").hidden, true, "and the line goes");
  p.fire();
  assert.deepEqual(p.posted, []);
  // any click in the tab
  p = run();
  p.outcome({ ok: true, text: `Signed ${sha}`, close: true });
  p.doc["click"]?.({ target: {} });
  assert.equal(p.timers.size, 0, "a click stops the timer");
  assert.equal(p.el("closing").hidden, true);
  // a selection (copying the id): an empty one does not count
  p = run();
  p.outcome({ ok: true, text: `Signed ${sha}`, close: true });
  p.select("");
  assert.equal(p.timers.size, 1, "an empty selection keeps the close");
  p.select("sha256:aaaa");
  assert.equal(p.timers.size, 0, "a selection stops the timer");
  assert.equal(p.el("closing").hidden, true);
  assert.deepEqual(p.posted, []);
});

test("sign dialog: Cancel gets the focus again until it holds (page focus, visible, drawn frames), never taken from what the person chose", () => {
  const html = signDialogPage("Sign", "detail", "person", N);
  const script = new RegExp(`<script nonce="${N}">([\\s\\S]*)</script>`).exec(html)?.[1] ?? "";
  const run = (o: { frames: boolean }) => {
    type El = { id: string; listeners: Record<string, () => void>; [k: string]: unknown };
    const els: Record<string, El> = {};
    let focusable = false;
    const body = { id: "body" };
    const document: Record<string, unknown> = { activeElement: body, body };
    const el = (id: string): El => {
      const listeners: Record<string, () => void> = {};
      return (els[id] ??= { id, hidden: id === "closing", textContent: "", dataset: {}, listeners, append: () => undefined, setAttribute: () => undefined, addEventListener: (n: string, f: () => void) => void (listeners[n] = f), focus: () => { if (focusable) document["activeElement"] = els[id]; } });
    };
    const docOn: Record<string, () => void> = {};
    Object.assign(document, { getElementById: el, createElement: () => el("x" + Math.random()), getSelection: () => ({ toString: () => "" }), addEventListener: (n: string, f: () => void) => void (docOn[n] = f) });
    const winOn: Record<string, () => void> = {};
    const frames: Array<() => void> = [];
    const window: Record<string, unknown> = { addEventListener: (n: string, f: () => void) => void (winOn[n] = f), ...(o.frames ? { requestAnimationFrame: (f: () => void) => void frames.push(f) } : {}) };
    new Function("document", "window", "acquireVsCodeApi", "setTimeout", "clearTimeout", "navigator", script)(document, window, () => ({ postMessage: () => undefined }), () => 0, () => undefined, {});
    const frame = () => frames.splice(0).forEach((f) => f());
    return { document, els, winOn, docOn, frames, frame, show: () => (focusable = true) };
  };
  // hidden at load: the first call does nothing; the page's focus, or its becoming visible, gives Cancel the focus
  for (const ev of ["focus", "visibilitychange"] as const) {
    const p = run({ frames: false });
    assert.equal((p.document["activeElement"] as { id: string }).id, "body", "a hidden frame: the call at load does nothing");
    p.show();
    (ev === "focus" ? p.winOn["focus"] : p.docOn["visibilitychange"])?.();
    assert.equal((p.document["activeElement"] as { id: string }).id, "cancel", ev);
  }
  // drawn frames: tried again on each until it holds, then no more frames are asked
  const p = run({ frames: true });
  p.frame();
  assert.equal((p.document["activeElement"] as { id: string }).id, "body");
  assert.equal(p.frames.length, 1, "still hidden: one more frame asked");
  p.show();
  p.frame();
  assert.equal((p.document["activeElement"] as { id: string }).id, "cancel");
  assert.equal(p.frames.length, 0, "it holds: no more frames");
  // what the person chose keeps the focus: the page's focus does not move it to Cancel
  const q = run({ frames: false });
  q.show();
  q.document["activeElement"] = q.els["iknow"];
  q.winOn["focus"]?.();
  assert.equal((q.document["activeElement"] as { id: string }).id, "iknow");
});

test("the conditions of an answer: Remove stands 8 px beside its condition", () => {
  const html = decisionPage({ msg: "sha256:" + "1".repeat(64), title: "T", options: JSON.stringify([{ id: "a", label: "A" }]) }, N, { conditions: { when: ["before"] } });
  assert.match(html, /#conds button\{margin-left:8px\}/);
  assert.match(html, /x\.textContent='Remove'/);
});
