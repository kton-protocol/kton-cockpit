// The identity verb (cockpit #410, SPEC §12.8) in the window: three states over both transports, the tooltip, the agent
// key's failure, and the fallback when the cockpit has no verb.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeCockpit } from "./helpers.js";
import { StdioTransport } from "../src/transport/stdio.js";
import { checkKey, identityShown, type KeyCheck } from "../src/identity.js";
import { IDENTITY_UNAVAILABLE, type Transport } from "../src/transport/port.js";

const fact = (f: string, ok = true, why?: string) => ({ fact: f, ok, ...(why ? { why } : {}) });
const key = (role: string, id: string, o: { verified?: boolean; tier?: string; facts?: unknown[] } = {}) => ({
  role, path: `/repo/.kton/keys/${role}.key`, publicPath: `/repo/.kton/keys/${role}.pub`, keyId: id, encrypted: false,
  tier: o.tier ?? "person", trustedAs: ".kton/trust/person/dev.pub", name: "dev", verified: o.verified ?? true, facts: o.facts ?? [fact("key"), fact("tier")],
});
const result = (name: string, o: { verified?: boolean; tier?: string; keys?: unknown[]; facts?: unknown[] } = {}) => ({
  name, own: false, verified: o.verified ?? true, tier: o.tier ?? "person", facts: o.facts ?? [fact("one-tier")],
  keys: o.keys ?? [key("claims", "1a2b3c4d5e6f7a8b"), key("fotons", "9988776655443322")],
});
const FAILED = result("dev", { verified: false, tier: "", keys: [key("claims", "1a2b3c4d5e6f7a8b"), key("fotons", "9988776655443322", { verified: false, tier: "", facts: [fact("public", false, "public key not found")] })] });
const AGENT_FAILED = result("dev-agent", { verified: false, tier: "agent", keys: [key("claims", "aaaabbbbccccdddd", { tier: "agent" }), key("fotons", "0000111122223333", { verified: false, tier: "agent", facts: [fact("tier", false, "no trust tier holds the public half")] })] });

const NAMES = { person: "dev", agent: "dev-agent" };
async function cli(version: Record<string, unknown>, id: Record<string, { exit?: number; stdout: string }>) {
  const [reply] = Object.values(id);
  const { transport, argvLog } = fakeCockpit([
    { argv0: "version", argv1: "--json", stdout: JSON.stringify({ revision: "abc", modified: false, go: "go1.25", kernels: [], ...version }) },
    ...(reply ? [{ argv0: "identity", argv1: "--as", ...(reply.exit !== undefined ? { exit: reply.exit } : {}), stdout: reply.stdout }] : []),
  ]);
  return { t: transport as Transport, argvLog };
}
const VERB = { cockpit: "main-abc", features: ["say.batch", "say.stored-fields", "identity"] };

// fakeCockpit answers by argv0/argv1 only, so the person and the agent key get one answer each from separate cockpits
async function pair(person: { exit?: number; stdout: string }, agent: { exit?: number; stdout: string }, version: Record<string, unknown> = VERB) {
  const p = await cli(version, { dev: person });
  const a = await cli(version, { "dev-agent": agent });
  return { p, a };
}
const ok = (r: unknown) => ({ stdout: JSON.stringify(r) });

test("cli: verified: `as <name> · <tier>`, the tooltip one line per key with the 8-hex key id, no file path", async () => {
  const { p, a } = await pair(ok(result("dev")), ok(result("dev-agent", { tier: "agent" })));
  const [pc, ac] = [await checkKey(p.t, "dev"), await checkKey(a.t, "dev-agent")];
  assert.deepEqual(p.argvLog().slice(-1)[0], ["identity", "--as", "dev", "--json"]);
  const s = identityShown(pc, ac, NAMES);
  assert.equal(s.state, "verified");
  assert.equal(s.text, "as dev · person");
  assert.equal(s.tone, undefined);
  assert.deepEqual(s.tooltip.split("\n"), ["person: dev · tier person · key 1a2b3c4d · verified", "agent: dev-agent · tier agent · key 1a2b3c4d · verified"]);
  assert.ok(!/\/repo\/|\.key|\.pub/.test(s.tooltip), "the file path is not on the line");
});

test("cli: checked and failed (exit 3, verified false): `as <name> · not verified` in the warning colour, each failing fact as words with its why", async () => {
  const { p, a } = await pair({ exit: 3, stdout: JSON.stringify(FAILED) }, ok(result("dev-agent", { tier: "agent" })));
  const s = identityShown(await checkKey(p.t, "dev"), await checkKey(a.t, "dev-agent"), NAMES);
  assert.equal(s.state, "failed");
  assert.equal(s.text, "as dev · not verified");
  assert.equal(s.tone, "warning");
  assert.match(s.tooltip, /^person: dev · tier person · key 1a2b3c4d · not verified/);
  assert.match(s.tooltip, /\n  fotons key: public key not found/);
});

test("cli: the agent key fails, the person key does not: the line adds `· agent key not verified`; the facts are in the tooltip", async () => {
  const { p, a } = await pair(ok(result("dev")), { exit: 3, stdout: JSON.stringify(AGENT_FAILED) });
  const s = identityShown(await checkKey(p.t, "dev"), await checkKey(a.t, "dev-agent"), NAMES);
  assert.equal(s.state, "verified");
  assert.equal(s.text, "as dev · person · agent key not verified");
  assert.equal(s.tone, "warning");
  assert.match(s.tooltip, /agent: dev-agent · tier agent · key aaaabbbb · not verified/);
  assert.match(s.tooltip, /agent fotons key: no trust tier holds the public half/);
});

test("cli: not checked: the verb is off (verb.disabled): `as <name> · not checked`, never verified, the tooltip says why", async () => {
  const off = { exit: 2, stdout: JSON.stringify({ code: "verb.disabled", clause: "SPEC §6", reason: "identity is disabled by this repo's cockpit.config.json (verbs.identity)" }) };
  const { p, a } = await pair(off, off);
  const c = await checkKey(p.t, "dev");
  assert.equal(c.kind, "unchecked");
  const s = identityShown(c, await checkKey(a.t, "dev-agent"), NAMES);
  assert.equal(s.state, "unchecked");
  assert.equal(s.text, "as dev · not checked");
  assert.match(s.tooltip, /the cockpit's identity verb is off \(verbs\.identity/);
  assert.ok(!/verified/.test(s.text.replace("not verified", "")), "never shown as verified");
});

test("cli: not detected (no `identity` in the version's features): not checked, the verb is never run", async () => {
  const { p } = await pair(ok(result("dev")), ok(result("dev")), { cockpit: "v0.5.20", features: ["say.batch", "say.stored-fields"] });
  const out = await p.t.identity?.({ as: "dev" });
  assert.ok(out && !out.ok && out.refusal.code === IDENTITY_UNAVAILABLE);
  assert.equal((await checkKey(p.t, "dev")).kind, "unchecked");
  assert.ok(!p.argvLog().some((a) => a[0] === "identity"), "nothing was sent");
  // a cockpit that sends no feature list at all has none either
  const { p: old } = await pair(ok(result("dev")), ok(result("dev")), { cockpit: "v0.5.15" });
  assert.equal((await checkKey(old.t, "dev")).kind, "unchecked");
});

const FAKE = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
async function stdio(table: Record<string, unknown>, methods = "say,identity") {
  chmodSync(FAKE, 0o755);
  return new StdioTransport({ executable: FAKE, cwd: mkdtempSync(join(tmpdir(), "fake-serve-")), env: { FAKE_SERVE_IDENTITY: JSON.stringify(table), FAKE_SERVE_METHODS: methods }, timeoutMs: 5000 });
}

test("stdio: the three states from serve's identity {as}; the answer of verified:false is an answer, not a refusal", async () => {
  const t = await stdio({ dev: result("dev"), "dev-agent": result("dev-agent", { tier: "agent" }), bad: FAILED, off: { refuse: "verb.disabled" } });
  try {
    const v = identityShown(await checkKey(t, "dev"), await checkKey(t, "dev-agent"), NAMES);
    assert.equal(v.text, "as dev · person");
    const f = await checkKey(t, "bad");
    assert.ok(f.kind === "checked" && !f.verified);
    assert.equal(identityShown(f, undefined, NAMES).text, "as dev · not verified");
    const o = await checkKey(t, "off");
    assert.ok(o.kind === "unchecked" && /verb is off/.test(o.why));
  } finally {
    t.dispose();
  }
});

test("stdio: serve does not list identity: not checked, nothing sent", async () => {
  const t = await stdio({ dev: result("dev") }, "say");
  try {
    const out = await t.identity({ as: "dev" });
    assert.ok(!out.ok && out.refusal.code === IDENTITY_UNAVAILABLE);
    const c: KeyCheck = await checkKey(t, "dev");
    assert.equal(c.kind, "unchecked");
    assert.equal(identityShown(c, undefined, NAMES).text, "as dev · not checked");
  } finally {
    t.dispose();
  }
});

test("a transport without the verb (an old one): not checked, never an error", async () => {
  const c = await checkKey({} as Transport, "dev");
  assert.deepEqual(c, { kind: "unchecked", why: "this cockpit has no identity verb" });
});
