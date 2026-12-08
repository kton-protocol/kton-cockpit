// The five setup listings (federation, trust, config, index status, index registries) over both transports.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeCockpit } from "./helpers.js";
import { StdioTransport } from "../src/transport/stdio.js";
import { parseConfigShown, parseFederation, parseIndexRegistries, parseIndexStatus, parseTiers } from "../src/transport/setup.js";
import { TransportError } from "../src/transport/port.js";

const H = (c: string) => `sha256:${c.repeat(64)}`;
const source = { name: "peer", kind: "git", url: "https://example.org/peer.git", readAt: "abc123", records: 4, claims: 3, verifiedRecords: 4, verifiedClaims: 2 };
const tier = { name: "self", dir: ".kton/trust/self", keys: [{ file: "a.pub", keyId: "deadbeef" }, { file: "b.pub", problem: "not a key" }] };
const config = { path: "/r/.kton/cockpit.config.json", sessionId: "s1", config: { claims: { scopes: { main: H("a") } } } };
const status = { kind: "oxigraph", daemon: { url: "http://127.0.0.1:1", container: "c", answering: true, registries: 2 }, building: null };
const regs = { kind: "oxigraph", answering: true, registries: [{ id: "r1", records: 5, keys: [], cursor: 0, readBy: [], stale: false }], roots: [{ root: "/r", packages: [{ name: "p", package: H("b"), revision: H("c") }] }, { root: "/q", packages: null, problem: "unreadable" }] };

test("command line: each listing asks its own --json command and is shape-checked", async () => {
  const { transport, argvLog } = fakeCockpit([
    { argv0: "federation", stdout: JSON.stringify([source]) },
    { argv0: "trust", stdout: JSON.stringify([tier]) },
    { argv0: "config", stdout: JSON.stringify(config) },
    { argv0: "index", argv1: "status", stdout: JSON.stringify(status) },
    { argv0: "index", argv1: "registries", stdout: JSON.stringify(regs) },
  ]);
  const f = await transport.federationList();
  const t = await transport.trustList();
  const c = await transport.configGet();
  const s = await transport.indexStatus();
  const r = await transport.indexRegistries();
  assert.deepEqual(argvLog(), [["federation", "list", "--json"], ["trust", "list", "--json"], ["config", "--json"], ["index", "status", "--json"], ["index", "registries", "--json"]]);
  assert.ok(f.ok && f.value[0]?.name === "peer" && f.value[0].verifiedClaims === 2);
  assert.ok(t.ok && t.value[0]?.keys[1]?.problem === "not a key" && t.value[0].keys[0]?.keyId === "deadbeef");
  assert.ok(c.ok && c.value.sessionId === "s1");
  assert.ok(s.ok && s.value.daemon?.answering === true && s.value.building.length === 0 && s.value.warnings.length === 0);
  assert.ok(r.ok && r.value.roots[1]?.problem === "unreadable" && r.value.roots[1].packages.length === 0 && r.value.registries[0]?.stale === false);
});

test("command line: a refusal of a listing is an outcome, not an error", async () => {
  const { transport } = fakeCockpit([{ argv0: "federation", exit: 2, stdout: JSON.stringify({ code: "config.read", reason: "no repository" }) }]);
  const out = await transport.federationList();
  assert.ok(!out.ok && out.refusal.code === "config.read");
});

test("serve --stdio: the same listings by their methods", async () => {
  const FAKE = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
  chmodSync(FAKE, 0o755);
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-"));
  const log = join(dir, "log.jsonl");
  const t = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_LOG: log }, timeoutMs: 5000 });
  try {
    const f = await t.federationList();
    const tr = await t.trustList();
    const c = await t.configGet();
    const s = await t.indexStatus();
    const r = await t.indexRegistries();
    assert.ok(f.ok && f.value[0]?.readAt === "abc123");
    assert.ok(tr.ok && tr.value[0]?.dir === ".kton/trust/self");
    assert.ok(c.ok && (c.value.config["claims"] as { scopes: Record<string, string> }).scopes["main"] === H("a"));
    assert.ok(s.ok && s.value.daemon?.registries === 2);
    assert.ok(r.ok && r.value.roots.length === 2);
    const methods = (existsSync(log) ? readFileSync(log, "utf8").trim().split("\n") : []).map((l) => (JSON.parse(l) as { method: string }).method);
    assert.deepEqual(methods.slice(1), ["federation/list", "trust/list", "config/get", "index/status", "index/registries"]);
  } finally {
    t.dispose();
  }
});

test("parsers: null lists are empty, a wrong shape is a TransportError naming the field", () => {
  assert.deepEqual(parseFederation(null), []);
  assert.deepEqual(parseTiers([{ name: "x", dir: "d", keys: null }]), [{ name: "x", dir: "d", keys: [] }]);
  assert.throws(() => parseFederation([{ name: "p", kind: "git", records: "3", claims: 0, verifiedRecords: 0, verifiedClaims: 0 }]), (e) => e instanceof TransportError && /records must be a number/.test(e.message));
  assert.throws(() => parseConfigShown({ path: "p", sessionId: "s", config: [] }), TransportError);
  assert.throws(() => parseIndexStatus({ kind: "x", warnings: [1] }), /warnings\[0\]/);
  assert.throws(() => parseIndexRegistries({ kind: "x", roots: [{ packages: [] }] }), /root must be a string/);
  assert.equal(parseIndexStatus({ kind: "none" }).building.length, 0);
});

test("templates: package, signerRoles and scopes are read when listed, left out when absent or not lists of strings", async () => {
  const { parseTemplates } = await import("../src/transport/cli.js");
  const f = { text: { type: "string" } };
  const [a, b, c] = parseTemplates([
    { name: "a", about: "claim", fields: f, package: "pk", signerRoles: ["https://example.org/role/x"], scopes: [`https://example.org/scope/${"a".repeat(64)}`] },
    { name: "b", about: "claim", fields: f },
    { name: "c", about: "claim", fields: f, signerRoles: "x", scopes: [1] },
  ]);
  assert.deepEqual(a?.signerRoles, ["https://example.org/role/x"]);
  assert.equal(a?.package, "pk");
  assert.equal(a?.scopes?.length, 1);
  assert.ok(b && !("signerRoles" in b) && !("scopes" in b));
  assert.ok(c && !("signerRoles" in c) && !("scopes" in c));
});

test("index registries: readBy is read as the list of repository roots (absent from older cockpits)", () => {
  const l = parseIndexRegistries({ kind: "registries", answering: true, registries: [{ id: "a", records: 1, readBy: [{ root: "/r", lastRead: "2026-12-01T10:00Z" }, { nope: 1 }] }, { id: "b", records: 2 }], roots: [] });
  assert.deepEqual(l.registries[0]?.readBy, ["/r"]);
  assert.equal(l.registries[1]?.readBy, undefined);
});

test("federation list: the branch a source reads is kept (the remote is url), absent when the source reads the default branch", () => {
  const row = { name: "b", kind: "git", url: "git@h:o/r.git", branch: "branch-b", readAt: "abc", records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1 };
  const [a, b] = parseFederation([row, { ...row, name: "c", branch: undefined }]);
  assert.equal(a?.branch, "branch-b");
  assert.equal(a?.url, "git@h:o/r.git");
  assert.equal(b?.branch, undefined);
});
