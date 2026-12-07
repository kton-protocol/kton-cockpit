// The identity verb (cockpit #410, SPEC §12.8) in the window: three states over both transports, the tooltip, the agent
// key's failure, and the fallback when the cockpit has no verb.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeCockpit } from "./helpers.js";
import { StdioTransport } from "../src/transport/stdio.js";
import { FULL_TEXT_POINTER, checkKey, failingFact, identityShown, type KeyCheck } from "../src/identity.js";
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
const FAILED = result("dev", { verified: false, tier: "", keys: [key("claims", "1a2b3c4d5e6f7a8b"), key("fotons", "9988776655443322", { verified: false, tier: "", facts: [fact("public", false, "the public half of fotons.key is not beside it: open /home/dev/.kton-keys/x/fotons.pub: no such file or directory; write its public half 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef into /home/dev/.kton-keys/x/fotons.pub")] })] });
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
  assert.match(s.tooltip, /\n  fotons key: public half missing or wrong; write its public half into (?:\/home\/dev|~)\/\.kton-keys\/x\/fotons\.pub \(full text and key: Output › kton workbench\)/);
  assert.ok(!/no such file|0123456789abcdef/.test(s.tooltip), "no OS error text and no hex in the tooltip");
});

test("cli: the agent key fails, the person key does not: the line adds `· agent key not verified`; the facts are in the tooltip", async () => {
  const { p, a } = await pair(ok(result("dev")), { exit: 3, stdout: JSON.stringify(AGENT_FAILED) });
  const s = identityShown(await checkKey(p.t, "dev"), await checkKey(a.t, "dev-agent"), NAMES);
  assert.equal(s.state, "verified");
  assert.equal(s.text, "as dev · person · agent key not verified");
  assert.equal(s.tone, "warning");
  assert.match(s.tooltip, /agent: dev-agent · tier agent · key aaaabbbb · not verified/);
  assert.match(s.tooltip, /agent fotons key: no trust tier holds it \(full text and key: Output › kton workbench\)/, "a why with no action: the fact in words alone, with the pointer");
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

test("failingFact: the action is the last `; ` part, hex runs dropped, the home folder written ~, a path outside home kept as it is; no action: the fact in words alone", () => {
  const hex = "0123456789abcdef".repeat(4);
  const home = "/home/dev";
  // the exact format of the cockpit's public fact (cockpit/identity.go: "the public half of %s is not beside it: %v; write its public half %s into %s")
  const why = `the public half of fotons.key is not beside it: open ${home}/.kton-keys/x/fotons.pub: no such file or directory; write its public half ${hex} into ${home}/.kton-keys/x/fotons.pub`;
  assert.equal(failingFact("fotons key", "public", why, home), "fotons key: public half missing or wrong; write its public half into ~/.kton-keys/x/fotons.pub " + FULL_TEXT_POINTER);
  // the other format of that fact: replace its content with the key's public half <hex>
  assert.equal(failingFact("claims key", "public", `me.pub is not the public half of me.key: replace its content with the key's public half ${hex}`, home), "claims key: public half missing or wrong; replace its content with the key's public half " + FULL_TEXT_POINTER);
  // a path outside the home folder stays as written
  assert.match(failingFact("claims key", "tier", `x is in no trust tier; copy x.pub into /srv/keys/tiers/self/ and commit it`, home), /^claims key: no trust tier holds it; copy x\.pub into \/srv\/keys\/tiers\/self\/ and commit it \(full/);
  // no `; `: the fact in words alone, and the pointer
  assert.equal(failingFact("fotons key", "tier", "not checked: no trust tier holds the key", home), "fotons key: no trust tier holds it " + FULL_TEXT_POINTER);
  // an unknown fact keeps its raw name
  assert.match(failingFact("claims key", "new-fact", undefined, home), /^claims key: new-fact /);
});

test("checkKey: the cockpit's whole why goes to the log once per check, with the hex, unchanged", async () => {
  const hex = "0123456789abcdef".repeat(4);
  const why = `the public half of fotons.key is not beside it: x; write its public half ${hex} into /home/dev/f.pub`;
  const bad = result("dev", { verified: false, keys: [key("claims", "1a2b3c4d5e6f7a8b"), key("fotons", "9988776655443322", { verified: false, facts: [fact("public", false, why)] })] });
  const { p } = await pair({ exit: 3, stdout: JSON.stringify(bad) }, ok(result("dev-agent")));
  const lines: string[] = [];
  const c = await checkKey(p.t, "dev", (l) => lines.push(l), "/home/dev");
  assert.deepEqual(lines, [`identity dev: fotons key: public: ${why}`]);
  assert.ok(c.kind === "checked" && c.failing.length === 1 && !c.failing[0]?.includes(hex));
  // a check that fails nothing logs nothing
  const { p: q } = await pair(ok(result("dev")), ok(result("dev-agent")));
  const none: string[] = [];
  await checkKey(q.t, "dev", (l) => none.push(l), "/home/dev");
  assert.deepEqual(none, []);
});
