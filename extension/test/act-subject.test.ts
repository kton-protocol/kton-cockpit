// The rows act option `subject`: what an act on a row is about when the row's target is not a claim id (a git commit, say).
// Decided by the host from its plan and the rows it served, never from what the frame sends.
import { test } from "node:test";
import assert from "node:assert/strict";
import { CompositionHost, ROW_ONLY, type Backend, type Plan } from "../src/composition/host.js";
import type { Control, Loaded } from "../src/packages/model.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const HEX = (c: string) => c.repeat(64);
const COMMIT = "0123456789abcdef0123456789abcdef01234567";
const SCOPE = "https://kton.dev/scope/d19.waiting%2Fwaiting";
const control: Control = { package: "p", name: "review", template: "review", kind: "decision" } as Control;

function world(options: Record<string, unknown>, subject: { iri: string; claim?: string } = { iri: SCOPE, claim: ROW_ONLY }, twin = false) {
  const posted: Array<Record<string, Any>> = [];
  const abouts: Array<{ about: string; proposed?: Readonly<Record<string, string>> }> = [];
  const plan = {
    root: { package: "p", composition: "c" },
    subject,
    uses: [{ key: "r#q", block: "@workbench/rows", requires: ["query@1"], optional: ["sign@1"], query: { package: "p", name: "q", hash: "h" }, params: {}, options: { target: "commit", propose: ["approvedCommit=commit"], ...options },
      acts: [{ intent: "sign", label: "Review", control: { package: "p", name: "review" }, about: ROW_ONLY, fields: {} }] }],
  } as unknown as Plan;
  const loaded = { controls: new Map([["p/review", control]]), byHash: new Map(), packages: {} } as unknown as Loaded;
  const backend = {
    query: async () => ({ head: { vars: ["commit", "claim"] }, results: { bindings: [{ commit: { type: "literal", value: COMMIT }, claim: { type: "uri", value: `https://kton.dev/o/${HEX("c")}` } }, { commit: { type: "literal", value: "feed" + COMMIT.slice(4) }, claim: { type: "literal", value: "not a subject" } }, ...(twin ? [{ commit: { type: "literal", value: COMMIT }, claim: { type: "uri", value: `https://kton.dev/o/${HEX("e")}` } }] : [])] } }),
    act: async (_c: Control, about: string, _f: unknown, _t: string, proposed?: Readonly<Record<string, string>>) => {
      abouts.push({ about, ...(proposed ? { proposed } : {}) });
      return "signed" as const;
    },
  } as unknown as Backend;
  const h = new CompositionHost(plan, loaded, backend, { post: (m) => posted.push(m as Record<string, Any>), log: () => undefined });
  const serve = () => h.onMessage({ type: "kton:request", id: "q1", cap: "query@1", args: { use: "r#q" } });
  const sign = async (extra: Record<string, unknown> = {}) => {
    const from = posted.length;
    await h.onMessage({ type: "kton:intent", intent: { id: `s${posted.length}`, kind: "sign", from: "r#q", about: ROW_ONLY, control: { package: "p", name: "review" }, fields: { approvedCommit: COMMIT }, target: COMMIT, ...extra } });
    return posted.slice(from);
  };
  return { serve, sign, abouts, posted };
}

test("subject: 'view' is the plan's own scope IRI (never the row-only sentinel), with the fields still from the row", async () => {
  const w = world({ subject: "view" });
  await w.serve();
  await w.sign();
  assert.deepEqual(w.abouts.map((a) => a.about), [SCOPE]);
  assert.equal(w.abouts[0]?.proposed?.["approvedCommit"], COMMIT, "the row's field is proposed as before");
  // a view that is about a claim: that claim
  const c = world({ subject: "view" }, { iri: `https://kton.dev/o/${HEX("9")}`, claim: `sha256:${HEX("9")}` });
  await c.serve();
  await c.sign();
  assert.deepEqual(c.abouts.map((a) => a.about), [`sha256:${HEX("9")}`]);
});

test("subject: a column is that column of the served row (a claim's node IRI is said as its id); a literal is that literal", async () => {
  const col = world({ subject: "claim" });
  await col.serve();
  await col.sign();
  assert.deepEqual(col.abouts.map((a) => a.about), [`sha256:${HEX("c")}`]);
  const lit = world({ subject: "https://example.org/place" });
  await lit.serve();
  await lit.sign();
  assert.deepEqual(lit.abouts.map((a) => a.about), ["https://example.org/place"]);
  const id = world({ subject: `sha256:${HEX("d")}` });
  await id.serve();
  await id.sign();
  assert.deepEqual(id.abouts.map((a) => a.about), [`sha256:${HEX("d")}`]);
});

test("subject: a result that is neither a claim id nor an IRI is refused before anything is signed, saying so", async () => {
  const bad = world({ subject: "claim" });
  await bad.serve();
  const r = await bad.sign({ target: "feed" + COMMIT.slice(4) });
  assert.match(String(JSON.stringify(r)), /This act's subject not a subject is neither a claim id nor an IRI/);
  const noCol = world({ subject: "nosuchcolumn" });
  await noCol.serve();
  assert.match(JSON.stringify(await noCol.sign()), /This act's subject \(empty\) is neither a claim id nor an IRI/);
  assert.equal(bad.abouts.length + noCol.abouts.length, 0, "nothing reached the sign flow");
});

test("subject: without the option the act is about the row's target, as before (a git sha is then refused by say, not here); the row-only sentinel still needs a row", async () => {
  const w = world({});
  await w.serve();
  await w.sign();
  assert.deepEqual(w.abouts.map((a) => a.about), [COMMIT]);
  const noRow = world({});
  await noRow.serve();
  assert.match(JSON.stringify(await noRow.sign({ target: undefined })), /this view has no record of its own/);
});

test("subject: the frame cannot inject one: a subject or about in the intent is ignored, and a target that was not served is refused", async () => {
  const w = world({ subject: "view" });
  await w.serve();
  await w.sign({ subject: `sha256:${HEX("e")}`, about: ROW_ONLY, fields: { approvedCommit: COMMIT, subject: "x" } });
  assert.deepEqual(w.abouts.map((a) => a.about), [SCOPE], "the plan's subject, not the frame's");
  assert.match(JSON.stringify(await w.sign({ target: "deadbeef" })), /not a row this block was shown/);
  assert.equal(w.abouts.length, 1);
});

test("subject: a column of several served rows that share one target must agree; if they differ the act is refused (which row was meant is unknown)", async () => {
  const w = world({ subject: "claim" }, undefined, true);
  await w.serve();
  assert.match(JSON.stringify(await w.sign()), /the rows shown for 0123456789abcdef0123456789abcdef01234567 name 2 different claim values/);
  assert.equal(w.abouts.length, 0);
  // the same value in both rows is one subject
  const same = world({ subject: "commit" }, undefined, true);
  await same.serve();
  await same.sign();
  assert.equal(same.abouts.length, 0, "a commit sha is no subject: refused by the shape check, not by the disagreement");
});

test("subject: an act with no target and subject 'view' is about the view's place; with a column it must name a row", async () => {
  const w = world({ subject: "view" });
  await w.serve();
  await w.sign({ target: undefined });
  assert.deepEqual(w.abouts.map((a) => a.about), [SCOPE]);
  const col = world({ subject: "claim" });
  await col.serve();
  assert.match(JSON.stringify(await col.sign({ target: undefined })), /its subject is the column claim of a row/);
  assert.equal(col.abouts.length, 0);
});
