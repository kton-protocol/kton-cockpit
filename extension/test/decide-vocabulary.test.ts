// Which template a decision signs (a guard counts a decision only in the vocabulary it expects), ADR-035: a package's
// decision control when its review view applies (only the fields that template has), else the one control of kind
// decision of the package the proposal came from; never another package's, never one of several by order. The dialog
// says which and why.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chooseDecideControl } from "../src/ui/controller.js";
import type { TemplateInfo } from "../src/transport/port.js";

const fields = { answers: "sha256:" + "a".repeat(64), outcome: "https://schema.org/AcceptAction", choice: "b", conditions: "[]" };
const tpl = (name: string, predicate: string, f: string[], pkg?: string) => ({ name, predicate, hash: "h", ...(pkg ? { package: pkg, revision: "r" } : {}), fields: Object.fromEntries(f.map((k) => [k, { type: "string" }])) }) as unknown as TemplateInfo;
const templates = [
  tpl("decides", "https://kton.dev/v/decisions/decides", ["outcome", "choice", "text", "via", "thread"], "decisions"),
  tpl("older/decides", "https://example.org/older/decides", ["answers", "outcome", "choice", "text"], "older"),
  tpl("review-decides", "https://example.org/review#decides", ["choice", "lookedAt"], "review.pkg"),
];
const DECIDE = { package: "decisions", name: "decide", template: "decides", kind: "decision" as const };
const THREAD = `https://kton.dev/o/${"5".repeat(64)}`;

test("ADR-035: a proposal is decided with the one decision control of the package it came from, with that template's fields and the proposal's thread", () => {
  const r = chooseDecideControl({ thread: THREAD }, fields, templates, undefined, { package: "decisions", controls: [DECIDE] });
  assert.deepEqual([r.control?.package, r.control?.name, r.control?.template], ["decisions", "decide", "decides"]);
  assert.deepEqual(r.fields, { outcome: fields.outcome, choice: "b", thread: `sha256:${"5".repeat(64)}` }, "answers and conditions are no fields of decisions' decides; thread is the proposal's");
  assert.match(r.why ?? "", /this proposal comes from decisions, and its decisions are counted in decides/);
  assert.equal(r.control?.why, r.why, "the why goes into the dialog with the control");
});

test("ADR-035: another package's control signs its own template with its own fields", () => {
  const r = chooseDecideControl({}, fields, templates, undefined, { package: "older", controls: [{ package: "older", name: "decide", template: "decides", kind: "decision" }] });
  assert.deepEqual([r.control?.package, r.control?.template], ["older", "decides"]);
  assert.deepEqual(r.fields, { answers: fields.answers, outcome: fields.outcome, choice: "b" });
});

test("a proposal with a package review view is decided with that package's control, with the fields its template has", () => {
  const r = chooseDecideControl({}, fields, templates, { package: "review.pkg", name: "decides", template: "review-decides", kind: "decision" }, { package: "decisions", controls: [DECIDE] });
  assert.deepEqual([r.control?.package, r.control?.name, r.control?.template], ["review.pkg", "decides", "review-decides"]);
  assert.deepEqual(r.fields, { choice: "b" });
  assert.match(r.why ?? "", /review\.pkg's review view applies to this proposal/);
});

test("ADR-035: a package with no decision control, or several, offers none; a proposal from no package neither", () => {
  const none = chooseDecideControl({}, fields, templates, undefined, { package: "older", controls: [] });
  assert.equal(none.control, undefined, "never another package's decides");
  assert.match(none.cannot ?? "", /older, which this proposal comes from, declares no control of kind decision/);
  const two = chooseDecideControl({}, fields, templates, undefined, { package: "decisions", controls: [DECIDE, { ...DECIDE, name: "approve" }] });
  assert.equal(two.control, undefined);
  assert.match(two.cannot ?? "", /several controls of kind decision \(decide, approve\): none of them is chosen by order/);
  const orphan = chooseDecideControl({}, fields, templates, undefined, { package: undefined, controls: [] });
  assert.match(orphan.cannot ?? "", /comes from no admitted package/);
});
