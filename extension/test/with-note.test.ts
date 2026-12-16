import { test } from "node:test";
import assert from "node:assert/strict";
import { plan, withNote, type ControlInfo, type SignPlan } from "../src/sign.js";
import type { TemplateInfo } from "../src/transport/port.js";
import type { WindowIdentity } from "../src/identity.js";

const sha = (c: string) => `sha256:${c.repeat(64)}`;
const TPL: TemplateInfo[] = [
  { name: "decides", package: "decisions", hash: sha("e"), revision: sha("f"), fields: { answers: { type: "string", required: true }, outcome: { type: "enum", required: true, values: ["accept", "reject"] }, choice: { type: "string", required: false }, text: { type: "string", required: false } } },
  { name: "approval", package: "ap", hash: sha("a"), revision: sha("b"), fields: { meaning: { type: "string", required: true }, text: { type: "string", required: false } } },
];
const decide: ControlInfo = { package: "decisions", name: "decide", template: "decides", kind: "decision", title: "Decide" };
const approve: ControlInfo = { package: "ap", name: "approve", template: "approval", kind: "decision", meaning: "approved" };
const identity: WindowIdentity = { hintName: "pers", person: { role: "person", keyName: "pers", keyId: "1111222233334444" }, agent: { role: "agent", keyName: "pers-agent", keyId: "aaaabbbbccccdddd" } };
const ok = <T>(o: { ok: boolean; value?: T }): T => (assert.ok(o.ok, JSON.stringify(o)), o.value as T);

test("withNote gives the digest plan() gives with the note in its field, and a new one", () => {
  const base = { kind: "sign" as const, about: sha("1"), fields: { answers: sha("1"), outcome: "accept", choice: "b" } };
  const p = ok<SignPlan>(plan(base, decide, TPL, identity));
  const direct = ok<SignPlan>(plan({ ...base, fields: { ...base.fields, text: "ship it" } }, decide, TPL, identity));
  const noted = ok<SignPlan>(withNote(p, "text", "  ship it  ", TPL));
  assert.equal(noted.fields["text"], "ship it");
  assert.notEqual(noted.digest, p.digest);
  assert.equal(noted.digest, direct.digest);
  assert.deepEqual(noted.shown, direct.shown);
  assert.equal(ok<SignPlan>(withNote(p, "text", "   ", TPL)), p);
});

test("withNote refuses a field the template does not have, and the field the meaning fixes", () => {
  const p = ok<SignPlan>(plan({ kind: "sign", about: sha("1"), fields: { answers: sha("1"), outcome: "accept" } }, decide, TPL, identity));
  assert.ok(!withNote(p, "comment", "x", TPL).ok);
  const a = ok<SignPlan>(plan({ kind: "sign", about: sha("2"), fields: {} }, approve, TPL, identity));
  assert.equal(a.meaningField, "meaning");
  assert.ok(!withNote(a, "meaning", "rejected", TPL).ok);
  assert.ok(withNote(a, "text", "fine", TPL).ok);
});
