#!/usr/bin/env node
// A stand-in for `cockpit serve --stdio` (SPEC §12.5) for the StdioTransport's unit tests: Content-Length framing,
// initialize first, refusals as -32001 {code, clause, reason}, a method that never answers until $/cancelRequest.
// FAKE_SERVE_LOG: every message received, one JSON per line.
import { spawn } from "node:child_process";
import { appendFileSync, closeSync } from "node:fs";
if (process.argv[2] !== "serve" || process.argv[3] !== "--stdio") process.exit(9);
const log = (m) => process.env.FAKE_SERVE_LOG && appendFileSync(process.env.FAKE_SERVE_LOG, JSON.stringify(m) + "\n");
let buf = Buffer.alloc(0);
let as = null;
let initialized = false;
const slow = new Map();
// answers still to come (name "later", say text "late"): exit waits for them, as §12.5's exit does
let later = 0;
let exiting = false;
const settle = () => exiting && later === 0 && process.exit(0);
const after = (ms, fn) => {
  later++;
  setTimeout(() => {
    fn();
    later--;
    settle();
  }, ms);
};
const ASK = (v) => ({ query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["n"] }, results: { bindings: [{ n: { type: "literal", value: v } }] } } } });
const send = (m) => {
  const b = Buffer.from(JSON.stringify({ jsonrpc: "2.0", ...m }));
  process.stdout.write(`Content-Length: ${b.length}\r\n\r\n`);
  process.stdout.write(b);
};
const refuse = (id, code, reason) => send({ id, error: { code: -32001, message: reason, data: { code, clause: "SPEC §9", reason } } });
function handle(m) {
  log(m);
  const { id, method, params } = m;
  if (method === "$/cancelRequest") {
    const s = slow.get(params.id);
    if (s !== undefined) send({ id: params.id, error: { code: -32800, message: "cancelled" } });
    return;
  }
  if (method === "initialize") {
    if (initialized) return refuse(id, "initialize", "initialized twice");
    initialized = true;
    as = params.as ?? null;
    if (process.env.FAKE_SERVE_REPO_DIR_LOG) appendFileSync(process.env.FAKE_SERVE_REPO_DIR_LOG, `${process.env.COCKPIT_REPO_DIR ?? "(unset)"}\n`);
    // FAKE_SERVE_GRANDCHILD: a file the fake serve writes the pid of a long-running child of its own into (the test
    // checks that dropping the connection takes that grandchild with it)
    if (process.env.FAKE_SERVE_GRANDCHILD) {
      const g = spawn("sleep", ["30"], { stdio: "ignore" });
      appendFileSync(process.env.FAKE_SERVE_GRANDCHILD, `${g.pid}\n`);
    }
    // S1: a process that closes its stdin after initialize and stays: every later write to it is EPIPE. Closed
    // before the answer: a request the client writes once it has the answer is never taken in silently.
    // FAKE_SERVE_STOP_READING: alive, but it stops reading its stdin once initialized: the client's pipe fills
    if (process.env.FAKE_SERVE_STOP_READING) {
      send({ id, result: { repoRoot: params.root } });
      setImmediate(() => process.stdin.pause());
      setInterval(() => {}, 1000); // paused stdin no longer keeps the process up
      return;
    }
    if (process.env.FAKE_SERVE_CLOSE_STDIN) {
      process.stdin.destroy(); // not enough: the fd stays open until it is closed
      closeSync(0);
      setInterval(() => {}, 1000);
    }
    // FAKE_SERVE_MISMATCH=init: initialize itself is refused as a branch mismatch (cockpit SPEC §5.2)
    if (process.env.FAKE_SERVE_MISMATCH === "init") {
      initialized = false;
      return send({ id, error: { code: -32001, message: "cockpit: refusing to act - branch mismatch", data: { code: "binding.branch-mismatch", clause: "SPEC §5.2", reason: "cockpit: refusing to act - branch mismatch: cockpit.config.json names the branch main", branch: { written: "main", checkout: process.env.FAKE_SERVE_DETACHED ? "" : "other" } } } });
    }
    // events: a cockpit without them refuses the field as params it does not take (FAKE_SERVE_NO_EVENTS); with them
    // (FAKE_SERVE_EVENTS: a JSON list of indexMoved params) it sends each as a notification after the answer
    if (params.events !== undefined && process.env.FAKE_SERVE_NO_EVENTS) {
      initialized = false;
      return send({ id, error: { code: -32602, message: "initialize: unknown field events" } });
    }
    // an older cockpit decodes events strictly: {pullMs} is a field it does not know (FAKE_SERVE_NO_PULLMS)
    if (params.events && typeof params.events === "object" && "pullMs" in params.events && process.env.FAKE_SERVE_NO_PULLMS) {
      initialized = false;
      return send({ id, error: { code: -32602, message: "initialize: unknown field pullMs" } });
    }
    send({ id, result: { repoRoot: params.root, ...(process.env.FAKE_SERVE_METHODS ? { methods: process.env.FAKE_SERVE_METHODS.split(",") } : {}), ...(process.env.FAKE_SERVE_FEATURES !== undefined ? { cockpit: { features: process.env.FAKE_SERVE_FEATURES.split(",").filter(Boolean) } } : {}) } });
    if (params.events !== undefined && process.env.FAKE_SERVE_EVENTS) {
      JSON.parse(process.env.FAKE_SERVE_EVENTS).forEach((p, i) => setTimeout(() => send({ method: p.run ? `events/run${p.run[0].toUpperCase()}${p.run.slice(1)}` : p.pullFailed ? "events/sourcePullFailed" : p.pulled ? "events/sourcePulled" : p.said ? "events/said" : "events/indexMoved", params: p }), 30 * (i + 1)));
    }
    return;
  }
  if (!initialized) return send({ id, error: { code: -32002, message: "not initialized" } });
  switch (method) {
    case "ask":
      // FAKE_SERVE_MISMATCH=later: the checkout moved after initialize; every request refuses
      if (process.env.FAKE_SERVE_MISMATCH === "later") return send({ id, error: { code: -32001, message: "cockpit: refusing to act - branch mismatch", data: { code: "binding.branch-mismatch", clause: "SPEC §5.2", reason: "cockpit: refusing to act - branch mismatch: cockpit.config.json names the branch main", branch: { written: "main", checkout: process.env.FAKE_SERVE_DETACHED ? "" : "other" } } } });
      // `ask kept` (cockpit SPEC §9.12): one shared record with one unchanged, signed file
      if (params.query === "kept") return send({ id, result: { query: "kept", ref: "", raw: "", kept: { claim: params.ref, record: "shared", files: [{ path: "a.txt", hash: `sha256:${"a".repeat(64)}`, size: 3, where: "shared", current: "same", here: true, signed: true }] } } });
      if (params.name === "slow") return slow.set(id, true);
      if (params.name === "garbage") return process.stdout.write("Content-Length: 16\r\n\r\nthis is not json");
      if (params.name === "noheader") return process.stdout.write("this is not json\r\n\r\n");
      if (params.name === "die") return process.exit(137);
      if (params.name === "later") return after(300, () => send({ id, result: ASK("later") }));
      if (params.name === "split") {
        // one answer in pieces: the header split, the body split inside a multi-byte character
        const b = Buffer.from(JSON.stringify({ jsonrpc: "2.0", id, result: ASK("Grüße – 検査 ✓ 𝄞") }));
        const all = Buffer.concat([Buffer.from(`Content-Length: ${b.length}\r\n\r\n`), b]);
        const cut = [7, 20, all.indexOf(Buffer.from("検")) + 1, all.indexOf(Buffer.from("𝄞")) + 2, all.length];
        const pieces = [];
        let at = 0;
        for (const c of cut) {
          pieces.push(all.subarray(at, c));
          at = c;
        }
        pieces.forEach((piece, i) => setTimeout(() => process.stdout.write(piece), 20 * i));
        return;
      }
      if (params.name === "orphan") {
        // Y2, deterministic: this process exits at once; a child that shares its stdout writes the answer 200 ms
        // later. 'exit' comes before the answer; stdout closes ('close') only after it.
        const b = JSON.stringify({ jsonrpc: "2.0", id, result: ASK("after exit") });
        const frame = `Content-Length: ${Buffer.byteLength(b)}\r\n\r\n${b}`;
        spawn(process.execPath, ["-e", `setTimeout(() => process.stdout.write(${JSON.stringify(frame)}), 200)`], { stdio: ["ignore", "inherit", "inherit"] });
        return process.exit(0);
      }
      if (params.name === "bigexit") {
        // a large answer written, then exit at once: 'exit' can come before stdout is drained (Y2)
        const b = Buffer.from(JSON.stringify({ jsonrpc: "2.0", id, result: { ...ASK("big"), raw: "x".repeat(4 << 20) } }));
        // exit as soon as the bytes are handed to the pipe (stdout is asynchronous here), before the client read them
        return process.stdout.write(Buffer.concat([Buffer.from(`Content-Length: ${b.length}\r\n\r\n`), b]), () => process.exit(0));
      }
      if (params.name === "stray") {
        // parsable answers that name no request of the client's: an unknown number id, the same id as a string
        send({ id: 99999, result: { stray: true } });
        send({ id: String(id), error: { code: -32000, message: "not yours", data: { code: "error" } } });
        send({ method: "$/progress", params: { id } });
      }
      if (params.name === "warned") return send({ id, result: { ...ASK("1"), warnings: ["this checkout's own claims (key abcdef0123456789, .kton/keys/self/me.pub) are left out of every answer here: no trust tier holds its public half", 7] } });
      // a narrowed plain ask (kton-cockpit #386): the answer names what it was narrowed to and the claim graphs it read; FAKE_SERVE_NO_GRAPHS: a cockpit that does not take the field
      if (params.graphs !== undefined) {
        if (process.env.FAKE_SERVE_NO_GRAPHS) return send({ id, error: { code: -32602, message: 'json: unknown field "graphs"' } });
        const a = ASK("1");
        return send({ id, result: { ...a, sparql: { ...a.sparql, graphs: params.graphs, claimGraphs: [{ graph: "urn:kton:view:s1:scope:aa", label: "qm-a", claims: 2 }, { graph: "urn:kton:view:s1:unscoped", unscoped: true, claims: 1 }] } } });
      }
      if (params.name === "nope") return refuse(id, "query.unknown", "no allowed package brings the query nope");
      return send({ id, result: { query: "sparql", ref: "", raw: "", sparql: { results: { head: { vars: ["n"] }, results: { bindings: [{ n: { type: "literal", value: "7" } }] } } } } });
    case "say":
      // FAKE_SERVE_CLOSE_STDIN_ON_SAY: it takes the say, closes its stdin and stays, the say unanswered (S7.10)
      if (process.env.FAKE_SERVE_CLOSE_STDIN_ON_SAY) {
        process.stdin.destroy();
        closeSync(0);
        return setInterval(() => {}, 1000);
      }
      if (as && params.as && params.as !== as) return refuse(id, "identity.as", `this connection signs as ${as}`);
      if (params.fields?.text === "late") return after(400, () => send({ id, result: { claimId: `sha256:${"d".repeat(64)}`, confirmation: "signed late" } }));
      return send({ id, result: { claimId: `sha256:${"c".repeat(64)}`, confirmation: `signed as ${params.as ?? as}` } });
    case "say/batch":
      // FAKE_SERVE_BAD_PARAMS: an invalid-params refusal that has nothing to do with unlessSaid
      if (process.env.FAKE_SERVE_BAD_PARAMS) return send({ id, error: { code: -32602, message: "json: cannot unmarshal number into Go struct field SayBatchRequest.claims of type string" } });
      // FAKE_SERVE_NO_UNLESS_SAID: a cockpit before unlessSaid: its strict decoding refuses the field as invalid params (nothing runs)
      if (params.unlessSaid !== undefined && process.env.FAKE_SERVE_NO_UNLESS_SAID) return send({ id, error: { code: -32602, message: 'json: unknown field "unlessSaid"' } });
      // unlessSaid on a cockpit that has it: every claim a repeat, none signed again
      if (params.unlessSaid === true) return send({ id, result: { claims: params.claims.map((_, i) => ({ claimId: `sha256:${String(i + 1).repeat(64)}`, confirmation: "not said again", skipped: true, repeatOf: `sha256:${String(i + 1).repeat(64)}` })), repeated: params.claims.length, skipped: params.claims.length } });
      // a batch that answers after the client's timeout: "late" signed, "late-refused" refused after storing two claims
      if (params.claims.some((c) => c.fields?.text === "late")) return after(600, () => send({ id, result: { claims: params.claims.map((_, i) => ({ claimId: `sha256:${String(i + 1).repeat(64)}`, confirmation: "late batch" })) } }));
      // a cancelled batch answers -32800: with the refusal's data (stored two claims), or plain
      if (params.claims.some((c) => c.fields?.text === "late-cancelled")) return after(600, () => send({ id, error: { code: -32800, message: "cancelled", data: { code: "store.refused", clause: "SPEC §8.9", reason: "cancelled after claim 2 was stored", stored: [`sha256:${"1".repeat(64)}`, `sha256:${"2".repeat(64)}`] } } }));
      if (params.claims.some((c) => c.fields?.text === "late-cancelled-plain")) return after(600, () => send({ id, error: { code: -32800, message: "cancelled" } }));
      if (params.claims.some((c) => c.fields?.text === "late-refused")) return after(600, () => send({ id, error: { code: -32001, message: "store", data: { code: "store.refused", clause: "SPEC §8.9", reason: "the substrate refused claim 3", stored: [`sha256:${"1".repeat(64)}`, `sha256:${"2".repeat(64)}`] } } }));
      if (params.claims.some((c) => c.fields?.text === "refuse")) return refuse(id, "argument", `claim ${1 + params.claims.findIndex((c) => c.fields?.text === "refuse")}: refused`);
      return send({ id, result: { claims: params.claims.map((_, i) => ({ claimId: `sha256:${String(i + 1).repeat(64)}`, confirmation: "one batch" })) } });
    case "identity": {
      // FAKE_SERVE_IDENTITY: {"<as>": <result>} or {"<as>": {"refuse": "<code>"}} (verb.disabled: verbs.identity is off)
      const table = JSON.parse(process.env.FAKE_SERVE_IDENTITY ?? "{}");
      const hit = table[params?.as ?? ""];
      if (!hit) return send({ id, error: { code: -32001, message: "identity.as", data: { code: "identity.as", clause: "SPEC §12.8", reason: `${params?.as} is no key of the keyring` } } });
      if (hit.refuse) return refuse(id, hit.refuse, `identity is disabled by this repo's cockpit.config.json (verbs.identity)`);
      return send({ id, result: hit });
    }
    // runs (kton-cockpit #562): workflow/run answers its id at once; FAKE_SERVE_RUNS is run/list's rows (a JSON list), run/status takes one of them
    case "workflow/run":
      return send({ id, result: { runId: process.env.FAKE_SERVE_RUNID ?? "run-20261209T100000Z-aaaaaaaaaaaaaaaa" } });
    case "run/list":
      return send({ id, result: { runs: JSON.parse(process.env.FAKE_SERVE_RUNS ?? "[]") } });
    case "run/status": {
      const hit = JSON.parse(process.env.FAKE_SERVE_RUNS ?? "[]").find((r) => r.id === params?.id);
      return hit ? send({ id, result: hit }) : refuse(id, "run.unknown", `no run ${params?.id} in this checkout's jobs journal`);
    }
    case "say/templates":
      return send({ id, result: [{ name: "note", about: "either", fields: { text: { type: "string", required: true } }, hash: `sha256:${"1".repeat(64)}` }] });
    case "ui/cat":
      return send({ id, result: { package: params.package, name: "p", dir: ".kton/packages/p@1", members: params.hashes.map((h) => ({ hash: h, bytes: Buffer.from(`bytes of ${h.slice(7, 15)}`).toString("base64") })) } });
    case "federation/list":
      return send({ id, result: [{ name: "peer", kind: "git", url: "https://example.org/peer.git", readAt: "abc123", records: 4, claims: 3, verifiedRecords: 4, verifiedClaims: 2 }] });
    case "session/wakes":
      return send({ id, result: [{ wake: "w1", session: "alpha", state: "delivered", deliveredAt: "2026-12-08T10:00:00Z", how: "typed" }, { wake: "w2", session: "beta", state: "kept", keptAt: "2026-12-08T10:01:00Z", why: "busy" }, { nope: 1 }] });
    case "session/tree":
      // FAKE_SERVE_TREE: the answer as JSON; without it the root alone
      return send({ id, result: process.env.FAKE_SERVE_TREE ? JSON.parse(process.env.FAKE_SERVE_TREE) : { root: "local", nodes: [{ node: "local", label: "local", kind: "group" }], problems: [] } });
    case "trust/list":
      return send({ id, result: [{ name: "self", dir: ".kton/trust/self", keys: [{ file: "a.pub", keyId: "deadbeef" }, { file: "b.pub", problem: "not a key" }] }] });
    case "config/get":
      return send({ id, result: { path: "/r/.kton/cockpit.config.json", sessionId: "s1", config: { claims: { scopes: { main: "sha256:" + "a".repeat(64) } } } } });
    case "index/status":
      return send({ id, result: { kind: "oxigraph", daemon: { url: "http://127.0.0.1:1", container: "c", answering: true, registries: 2 }, building: null } });
    case "index/registries":
      return send({ id, result: { kind: "oxigraph", answering: true, registries: [{ id: "r1", records: 5, keys: [], cursor: 0, readBy: [], stale: false }], roots: [{ root: "/r", packages: [{ name: "p", package: "sha256:" + "b".repeat(64), revision: "sha256:" + "c".repeat(64) }] }, { root: "/q", packages: null, problem: "unreadable" }] } });
    case "shutdown":
      return send({ id, result: null });
    case "exit":
      exiting = true;
      return settle();
    default:
      return send({ id, error: { code: -32601, message: `unknown method ${method}` } });
  }
}
process.stdin.on("data", (d) => {
  buf = Buffer.concat([buf, d]);
  for (;;) {
    const end = buf.indexOf("\r\n\r\n");
    if (end < 0) return;
    const len = Number(/Content-Length: (\d+)/i.exec(buf.subarray(0, end).toString())[1]);
    if (buf.length < end + 4 + len) return;
    const body = buf.subarray(end + 4, end + 4 + len).toString();
    buf = buf.subarray(end + 4 + len);
    handle(JSON.parse(body));
  }
});
