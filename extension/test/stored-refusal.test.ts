// A say refused after its claim was stored (cockpit v0.5.16, SPEC §6): the refusal's stored fields decide, never its code alone.
import { test } from "node:test";
import assert from "node:assert/strict";
import { DialogConsent, plan, planBatch, sign, signBatch, storeState, type ControlInfo, type SignPlan } from "../src/sign.js";
import { cockpitReportsStored, refusalOf, type Outcome, type Refusal, type SayBatchResult, type SayRequest, type SayResult, type TemplateInfo, type Transport } from "../src/transport/port.js";
import type { WindowIdentity } from "../src/identity.js";

const sha = (c: string) => `sha256:${c.repeat(64)}`;
const TPL: TemplateInfo[] = [{ name: "rank", package: "rk", hash: sha("e"), revision: sha("f"), fields: { item: { type: "string", required: true }, grade: { type: "enum", required: true, values: ["a", "b", "c"] } } }];
const control: ControlInfo = { package: "rk", name: "rank", template: "rank", kind: "decision", title: "Rank an item" };
const identity: WindowIdentity = { hintName: "pers", person: { role: "person", keyName: "pers", keyId: "1111222233334444" }, agent: { role: "agent", keyName: "pers-agent", keyId: "aaaabbbbccccdddd" } };
const plans = (n: number): SignPlan[] =>
  Array.from({ length: n }, (_, i) => {
    const p = plan({ kind: "sign", about: sha(String(i + 1)), fields: { item: `i${i}`, grade: "a" } }, control, TPL, identity);
    assert.ok(p.ok);
    return (p as { value: SignPlan }).value;
  });
const refusal = (r: Partial<Refusal> & { code: string }): Outcome<never> => ({ ok: false, refusal: { reason: `refused: ${r.code}`, ...r } });

class T {
  says = 0;
  batches = 0;
  sayAnswers: Array<Outcome<SayResult>> = [];
  batchAnswers: Array<Outcome<SayBatchResult>> = [];
  async say(_r: SayRequest): Promise<Outcome<SayResult>> {
    this.says++;
    return this.sayAnswers.shift() ?? { ok: true, value: { claimId: sha(String(this.says)), confirmation: "x" } };
  }
  async sayBatch(r: readonly SayRequest[]): Promise<Outcome<SayBatchResult>> {
    this.batches++;
    return this.batchAnswers.shift() ?? { ok: true, value: { claims: r.map((_, i) => ({ claimId: sha(String(i + 1)), confirmation: "x" })) } };
  }
}
const asT = (t: T) => t as unknown as Transport;

test("single say: a refusal with stored:[id] is signed and stored, not 'not signed', and never retried", async () => {
  const [p] = plans(1);
  for (const code of ["anchor", "store.busy", "kernel"]) {
    const t = new T();
    t.sayAnswers = [refusal({ code, stored: [sha("9")] })];
    const out = await sign(asT(t), p as SignPlan, DialogConsent.fromDialog(p as SignPlan));
    assert.ok(out.ok, `${code} with stored is an outcome, not a refusal`);
    assert.equal(out.value.id, sha("9"));
    assert.equal(out.value.afterStore?.code, code);
    assert.equal(out.value.afterStore?.waiting, false);
    assert.equal(t.says, 1);
  }
});

test("single say: claim.unconfirmed is stored and waiting", async () => {
  const [p] = plans(1);
  const t = new T();
  t.sayAnswers = [refusal({ code: "claim.unconfirmed", stored: [sha("9")] })];
  const out = await sign(asT(t), p as SignPlan, DialogConsent.fromDialog(p as SignPlan));
  assert.ok(out.ok && out.value.id === sha("9") && out.value.afterStore?.waiting === true);
  assert.deepEqual(storeState({ code: "claim.unconfirmed", reason: "r", stored: [sha("9")], waiting: [sha("9")] }), { kind: "stored", stored: [sha("9")], waiting: [sha("9")], hanging: [], refused: [] });
  assert.equal(storeState({ code: "claim.unconfirmed", reason: "r" }).kind, "unknown", "no id told: never 'not signed'");
});

test("batch (one write): stored [1,2] and refused 3 -> two signed (hanging named), the third is the stop; nothing is said again", async () => {
  const b = planBatch(plans(3));
  assert.ok(b.ok);
  const t = new T();
  t.batchAnswers = [refusal({ code: "kernel", stored: [sha("1"), sha("2")], hanging: [sha("2")], refused: "3" })];
  const r = await signBatch(asT(t), b.value, DialogConsent.fromBatchDialog(b.value));
  assert.ok(r.ok);
  assert.deepEqual(r.value.signed, [{ index: 0, id: sha("1") }, { index: 1, id: sha("2"), hanging: true }]);
  assert.deepEqual(r.value.stopped, { index: 2, code: "kernel", reason: "refused: kernel", unknown: false, afterStore: true });
  assert.equal(t.batches, 1);
  assert.equal(t.says, 0, "not said one by one after a refusal that stored");
});

test("batch: the refused position in the middle is skipped when the ids are paired", async () => {
  const b = planBatch(plans(3));
  assert.ok(b.ok);
  const t = new T();
  t.batchAnswers = [refusal({ code: "kernel", stored: [sha("1"), sha("3")], refused: "2" })];
  const r = await signBatch(asT(t), b.value, DialogConsent.fromBatchDialog(b.value));
  assert.ok(r.ok);
  assert.deepEqual(r.value.signed.map((s) => [s.index, s.id]), [[0, sha("1")], [2, sha("3")]]);
  assert.equal(r.value.stopped?.index, 1);
});

test("batch: every claim stored and the cockpit refused afterwards (anchor, store.busy): all signed, waiting named, no retry", async () => {
  const b = planBatch(plans(2));
  assert.ok(b.ok);
  const t = new T();
  t.batchAnswers = [refusal({ code: "store.busy", stored: [sha("1"), sha("2")], waiting: [sha("2")] })];
  const r = await signBatch(asT(t), b.value, DialogConsent.fromBatchDialog(b.value), { attempts: 3, delayMs: 0, wait: async () => undefined });
  assert.ok(r.ok);
  assert.deepEqual(r.value.signed, [{ index: 0, id: sha("1") }, { index: 1, id: sha("2"), waiting: true }]);
  assert.equal(r.value.stopped, undefined);
  assert.equal(r.value.afterStore?.code, "store.busy");
  assert.equal(t.batches, 1, "never retried");
});

test("batch: stored ids whose positions are not told (count does not fit) are unknown, never 'not signed'", async () => {
  const b = planBatch(plans(3));
  assert.ok(b.ok);
  const t = new T();
  t.batchAnswers = [refusal({ code: "claim.not-registered", stored: [sha("1")] })];
  const r = await signBatch(asT(t), b.value, DialogConsent.fromBatchDialog(b.value));
  assert.ok(r.ok && r.value.stopped?.unknown === true && r.value.stopped.whole === true);
});

test("per-claim fallback: a stored refusal at claim 2 signs it, ends the run and is not retried", async () => {
  const b = planBatch(plans(3));
  assert.ok(b.ok);
  const t = new T();
  t.sayAnswers = [{ ok: true, value: { claimId: sha("1"), confirmation: "x" } }, refusal({ code: "anchor", stored: [sha("2")] })];
  const r = await signBatch({ say: (q: SayRequest) => t.say(q) } as unknown as Transport, b.value, DialogConsent.fromBatchDialog(b.value));
  assert.ok(r.ok);
  assert.deepEqual(r.value.signed.map((s) => s.id), [sha("1"), sha("2")]);
  assert.equal(r.value.stopped?.index, 2);
  assert.equal(r.value.stopped?.afterStore, true);
  assert.equal(t.says, 2);
});

test("no fields: an older cockpit keeps the BEFORE_STORING rule; a cockpit that sends the fields and sent none wrote nothing", async () => {
  // old cockpit: only a pre-store code is clean
  assert.equal(storeState({ code: "argument", reason: "r" }).kind, "clean");
  assert.equal(storeState({ code: "anchor", reason: "r" }).kind, "unknown");
  assert.equal(storeState({ code: "store.busy", reason: "r" }).kind, "clean");
  // new cockpit (stamped by the transport): none of the fields means nothing was stored, whatever the code
  assert.equal(storeState({ code: "anchor", reason: "r", reportsStored: true }).kind, "clean");
  // a refusal naming only refused positions: the store refused them all, nothing is stored
  assert.equal(storeState({ code: "kernel", reason: "r", refused: "1, 2" }).kind, "clean");
  // old cockpit through signBatch: unknown, as before
  const b = planBatch(plans(2));
  assert.ok(b.ok);
  const t = new T();
  t.batchAnswers = [refusal({ code: "anchor" })];
  const r = await signBatch(asT(t), b.value, DialogConsent.fromBatchDialog(b.value));
  assert.ok(r.ok && r.value.stopped?.unknown === true && r.value.signed.length === 0);
  const n = new T();
  n.batchAnswers = [refusal({ code: "anchor", reportsStored: true })];
  const r2 = await signBatch(asT(n), b.value, DialogConsent.fromBatchDialog(b.value));
  assert.ok(r2.ok && r2.value.stopped?.unknown === false && r2.value.signed.length === 0);
});

test("transport: the fields are parsed into the refusal; v0.5.16 is where a cockpit sends them", () => {
  assert.deepEqual(refusalOf({ code: "kernel", clause: "SPEC §8.9", reason: "r", stored: [sha("1"), 7], waiting: [], hanging: [sha("2")], refused: "3, 4" }), { code: "kernel", clause: "SPEC §8.9", reason: "r", stored: [sha("1")], waiting: [], hanging: [sha("2")], refused: "3, 4" });
  assert.deepEqual(refusalOf({ code: "argument", reason: "r" }), { code: "argument", reason: "r" });
  assert.equal(refusalOf({ code: 1 }), undefined);
  assert.equal(cockpitReportsStored("cockpit v0.5.15 abc"), false);
  assert.equal(cockpitReportsStored("cockpit v0.5.16 abc"), true);
  // version --json is one line; its kernels carry their own versions, which never count
  assert.equal(cockpitReportsStored(JSON.stringify({ cockpit: "main-b33cc05", kernels: [{ name: "kton-rdf", version: "v0.9.4" }] })), false);
  assert.equal(cockpitReportsStored(JSON.stringify({ cockpit: "v0.5.16", kernels: [{ name: "kton-rdf", version: "v0.9.4" }] })), true);
  // the cockpit field of a branch build names a linked package's version; that is not the cockpit's release
  assert.equal(cockpitReportsStored(JSON.stringify({ cockpit: "main-b33cc05+ktonpkg-v0.9.13", kernels: [{ path: "kton.dev/kton", version: "v0.4.2" }] })), false);
  assert.equal(cockpitReportsStored("cockpit main-b33cc05+ktonpkg-v0.9.13\n  go1.25.14\n  kton.dev/kton        v0.4.2"), false);
  assert.equal(cockpitReportsStored(JSON.stringify({ cockpit: "v0.5.16+ktonpkg-v0.10.0" })), true);
  assert.equal(cockpitReportsStored("cockpit v0.6.0"), true);
  assert.equal(cockpitReportsStored("cockpit dev"), false);
  // a build from a branch names its revision, and the kernel lines below carry newer numbers: still an older cockpit
  assert.equal(cockpitReportsStored("cockpit main-b33cc05\n  built from b33cc05\n  go1.24.0\n  kton-rdf             v0.9.3\n"), false);
  assert.equal(cockpitReportsStored("cockpit (devel)\n  kton-rdf             v1.2.3\n"), false);
  assert.equal(cockpitReportsStored("cockpit v0.5.16\n  kton-rdf             v0.1.0\n"), true);
});

test("the cockpit's own feature list (version --json 'features') decides when present: a devel build that sends it reads the stored fields and has the batch", async () => {
  const { cockpitFeatures } = await import("../src/transport/port.js");
  const { cockpitHasBatch } = await import("../src/transport/cli.js");
  const devel = (features?: unknown) => JSON.stringify({ cockpit: "(devel)", kernels: [{ path: "kton.dev/kton", version: "v0.9.9" }], ...(features !== undefined ? { features } : {}) });
  assert.deepEqual(cockpitFeatures(devel(["say.batch", "say.stored-fields"])), ["say.batch", "say.stored-fields"]);
  assert.equal(cockpitReportsStored(devel(["say.batch", "say.stored-fields"])), true);
  assert.equal(cockpitHasBatch(devel(["say.batch", "say.stored-fields"])), true);
  // a list that is present is the whole answer, even for a release number that would say otherwise
  assert.equal(cockpitReportsStored(JSON.stringify({ cockpit: "v0.6.0", features: ["say.batch"] })), false);
  assert.equal(cockpitHasBatch(JSON.stringify({ cockpit: "v0.6.0", features: [] })), false);
  // no list: the release decides as before (a devel build: no stored fields, batch assumed)
  assert.equal(cockpitFeatures(devel()), undefined);
  assert.equal(cockpitReportsStored(devel()), false);
  assert.equal(cockpitHasBatch(devel()), true);
  assert.equal(cockpitFeatures("cockpit v0.5.16"), undefined);
  assert.equal(cockpitReportsStored("cockpit v0.5.16"), true);
  // a malformed list is no list of features: non-strings are dropped
  assert.equal(cockpitReportsStored(devel([1, null, "say.stored-fields"])), true);
});

test("a sign refused with binding.branch-mismatch is nothing signed (an older cockpit's word too), never 'unknown'; the say is not retried", async () => {
  const [p] = plans(1);
  assert.equal(storeState({ code: "binding.branch-mismatch", reason: "r" }).kind, "clean", "before storing: the checkout is refused when the configuration loads");
  assert.equal(storeState({ code: "binding.branch-mismatch", reason: "r", branch: { written: "main", checkout: "other" } }).kind, "clean");
  const t = new T();
  t.sayAnswers = [refusal({ code: "binding.branch-mismatch", branch: { written: "main", checkout: "" } })];
  const out = await sign(asT(t), p as SignPlan, DialogConsent.fromDialog(p as SignPlan));
  assert.ok(!out.ok, "a refusal, not a stored claim");
  assert.equal(out.refusal.code, "binding.branch-mismatch");
  assert.equal(storeState(out.refusal).kind, "clean", "so the shell says 'Not signed', not 'Unknown whether signed'");
  assert.equal(t.says, 1);
});
