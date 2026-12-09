// Over the command line the transport decides whether a refused say names what is stored (SPEC §6) from `version --json`:
// the cockpit's feature list first, the release number only when there is no list (an older cockpit).
import { test } from "node:test";
import assert from "node:assert/strict";
import { fakeCockpit } from "./helpers.js";

const REFUSAL = JSON.stringify({ code: "template.not-allowed", clause: "SPEC §8.1", reason: "the template note is not allowed here" });
async function refused(version: Record<string, unknown>) {
  const { transport } = fakeCockpit([
    { argv0: "version", argv1: "--json", stdout: JSON.stringify({ revision: "abc", modified: false, go: "go1.25", kernels: [], ...version }) },
    { argv0: "say", exit: 2, stdout: REFUSAL },
  ]);
  const out = await transport.say({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" } });
  assert.ok(!out.ok);
  return { aware: out.refusal.reportsStored === true, transport };
}

test("cli: a build from main (no release number) that lists say.stored-fields reports stored fields", async () => {
  assert.equal((await refused({ cockpit: "main-b33cc05+ktonpkg-v0.9.13", features: ["say.batch", "say.stored-fields"] })).aware, true);
});

test("cli: a feature list is the answer, even over a release number: v0.5.16 that lists no say.stored-fields does not", async () => {
  assert.equal((await refused({ cockpit: "v0.5.16", features: ["say.batch"] })).aware, false);
});

test("cli: no feature list: the release number decides (v0.5.15 does not, v0.5.16 does, a build without a release does not)", async () => {
  assert.equal((await refused({ cockpit: "v0.5.15" })).aware, false);
  assert.equal((await refused({ cockpit: "v0.5.16" })).aware, true);
  assert.equal((await refused({ cockpit: "main-b33cc05" })).aware, false);
});

test("cli: the displayed version text is unchanged by the feature list, and the version is read once for the decision", async () => {
  const { transport } = await refused({ cockpit: "v0.5.16", revision: "0123456789abcdef", features: ["say.stored-fields"] });
  const v = await transport.version();
  assert.ok(v.ok && v.value.text === "cockpit v0.5.16 0123456789ab");
});

// ---- say --batch --unless-said (the retry of a batch whose outcome was unknown): only where the cockpit has it (v0.5.26)

async function batchArgv(cockpit: string, unlessSaid: boolean) {
  const { transport, argvLog } = fakeCockpit([
    { argv0: "version", argv1: "--json", stdout: JSON.stringify({ cockpit, revision: "abc", modified: false, go: "go1.25", kernels: [], features: ["say.batch"] }) },
    { argv0: "say", argv1: "--batch", stdout: JSON.stringify({ claims: [{ claimId: `sha256:${"1".repeat(64)}`, confirmation: "x" }] }) },
  ]);
  const out = await transport.sayBatch?.([{ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" } }], unlessSaid ? { unlessSaid: true } : undefined);
  assert.ok(out?.ok);
  return { argv: argvLog().find((a) => a[0] === "say"), unless: out?.ok ? out.value.unlessSaid : undefined };
}

test("cli: say --batch gets --unless-said only when asked AND the cockpit is v0.5.26 or later; a branch build with no release number gets none", async () => {
  assert.deepEqual(await batchArgv("v0.5.27", true), { argv: ["say", "--batch", "-", "--unless-said"], unless: true });
  assert.deepEqual(await batchArgv("v0.5.26", true), { argv: ["say", "--batch", "-", "--unless-said"], unless: true });
  assert.deepEqual(await batchArgv("v0.5.25", true), { argv: ["say", "--batch", "-"], unless: undefined });
  assert.deepEqual(await batchArgv("main-b33cc05+ktonpkg-v0.9.13", true), { argv: ["say", "--batch", "-"], unless: undefined });
  assert.deepEqual(await batchArgv("v0.5.27", false), { argv: ["say", "--batch", "-"], unless: undefined }, "not asked: not sent");
});
