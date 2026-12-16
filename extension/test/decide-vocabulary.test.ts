// Which template a decision signs (a guard counts a decision only in the vocabulary it expects), ADR-035 §5: the control a
// review view names when its when.type is the proposal's type (only the fields that template has), else the control of
// kind decision whose template answers the proposal's template, the proposal's own package's first; never one of several
// by order. The dialog says which and why.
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

test("ADR-035: a proposal is decided with the decision control whose template answers proposes, with that template's fields and the proposal's thread", () => {
  const r = chooseDecideControl({ thread: THREAD }, fields, templates, undefined, { template: "proposes", package: "decisions", controls: [DECIDE] });
  assert.deepEqual([r.control?.package, r.control?.name, r.control?.template], ["decisions", "decide", "decides"]);
  assert.deepEqual(r.fields, { outcome: fields.outcome, choice: "b", thread: `sha256:${"5".repeat(64)}` }, "answers and conditions are no fields of decisions' decides; thread is the proposal's");
  assert.match(r.why ?? "", /the decide control of decisions signs decides, which answers proposes, and its decisions are counted there/);
  assert.equal(r.control?.why, r.why, "the why goes into the dialog with the control");
});

test("ADR-035: the proposal's own package's answering control comes first, and signs its own template with its own fields", () => {
  const r = chooseDecideControl({}, fields, templates, undefined, { template: "proposes", package: "older", controls: [DECIDE, { package: "older", name: "decide", template: "decides", kind: "decision" }] });
  assert.deepEqual([r.control?.package, r.control?.template], ["older", "decides"]);
  assert.deepEqual(r.fields, { answers: fields.answers, outcome: fields.outcome, choice: "b" });
});

test("a proposal with a package review view is decided with that package's control, with the fields its template has", () => {
  const r = chooseDecideControl({}, fields, templates, { package: "review.pkg", name: "decides", template: "review-decides", kind: "decision" }, { template: "proposes", package: "decisions", controls: [DECIDE] });
  assert.deepEqual([r.control?.package, r.control?.name, r.control?.template], ["review.pkg", "decides", "review-decides"]);
  assert.deepEqual(r.fields, { choice: "b" });
  assert.match(r.why ?? "", /review\.pkg's review view applies to this proposal/);
});

test("ADR-035: no control answers the proposal's template, or several from other packages, or no template is known: none is offered, and why", () => {
  const none = chooseDecideControl({}, fields, templates, undefined, { template: "proposes", package: "older", controls: [] });
  assert.equal(none.control, undefined, "never another vocabulary's decides");
  assert.match(none.cannot ?? "", /No admitted package declares a control of kind decision whose template answers proposes/);
  const two = chooseDecideControl({}, fields, templates, undefined, { template: "proposes", package: "decisions", controls: [DECIDE, { ...DECIDE, name: "approve" }] });
  assert.equal(two.control, undefined);
  assert.match(two.cannot ?? "", /Several controls of kind decision answer proposes \(decisions\/decide, decisions\/approve\): none of them is chosen by order/);
  const other = chooseDecideControl({}, fields, templates, undefined, { template: "proposes", package: "older", controls: [DECIDE] });
  assert.equal(other.control, undefined, "another package's control answers its own package's proposes, not this one");
  assert.match(other.cannot ?? "", /No admitted package declares a control of kind decision whose template answers proposes/);
  const unknown = chooseDecideControl({}, fields, templates, undefined, { template: undefined, package: "decisions", controls: [] });
  assert.match(unknown.cannot ?? "", /declares the template this proposal is a claim of/);
});
