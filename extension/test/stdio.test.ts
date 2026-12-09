// The StdioTransport (cockpit serve --stdio, SPEC §12.5) against a stand-in server (test/fixtures/fake-serve.mjs).
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { StdioTransport } from "../src/transport/stdio.js";
import { TransportNotSent, TransportTimeout } from "../src/transport/port.js";
import { lateNotice } from "../src/transport/late.js";
import { sparqlResultsOf } from "../src/ui/queries.js";

const FAKE = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
function transport(timeoutMs = 5000, env: Record<string, string> = {}) {
  chmodSync(FAKE, 0o755);
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-"));
  const log = join(dir, "log.jsonl");
  const t = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_LOG: log, ...env }, timeoutMs });
  const sent = () => (existsSync(log) ? readFileSync(log, "utf8").trim().split("\n").filter(Boolean).map((l) => JSON.parse(l) as { method: string; params?: Record<string, unknown>; id?: number }) : []);
  return { t, sent, dir };
}

test("stdio: initialize first, with the folder and the timeout; answers are the command line's JSON (ask: sparql.results)", async () => {
  const { t, sent, dir } = transport();
  try {
    const out = await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
    assert.ok(out.ok);
    assert.deepEqual(sparqlResultsOf(out.value).results.bindings.map((b) => b["n"]?.value), ["7"]);
    const m = sent();
    assert.equal(m[0]?.method, "initialize");
    assert.deepEqual(m[0]?.params, { root: dir, requestTimeoutMs: 5000 });
    assert.equal(m[1]?.method, "ask");
    const tpl = await t.templates();
    assert.ok(tpl.ok && tpl.value[0]?.name === "note");
  } finally {
    t.dispose();
  }
});

test("stdio: a refusal (-32001 {code, clause, reason}) is the same refusal the command line gives", async () => {
  const { t } = transport();
  try {
    const out = await t.ask({ query: "sparql", name: "nope", format: "sparql-results+json" });
    assert.deepEqual(out, { ok: false, refusal: { code: "query.unknown", clause: "SPEC §9", reason: "no allowed package brings the query nope" } });
  } finally {
    t.dispose();
  }
});

test("stdio: one connection per window; each say names its own identity (initialize names none)", async () => {
  const { t, sent } = transport();
  try {
    const a = await t.say({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" }, as: "qa-decider-agent" });
    const p = await t.say({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" }, as: "qa-decider" });
    assert.ok(a.ok && p.ok);
    const m = sent();
    assert.deepEqual(m.filter((x) => x.method === "initialize").map((x) => x.params?.["as"]), [undefined], "one initialize, no identity");
    assert.deepEqual(m.filter((x) => x.method === "say").map((x) => x.params?.["as"]), ["qa-decider-agent", "qa-decider"]);
  } finally {
    t.dispose();
  }
});

test("stdio: ui/cat answers the member's bytes (base64 in the JSON)", async () => {
  const { t } = transport();
  try {
    const h = `sha256:${"d".repeat(64)}`;
    const b = await t.uiCat(`sha256:${"9".repeat(64)}`, h);
    assert.equal(Buffer.from(b).toString(), `bytes of ${"d".repeat(8)}`);
  } finally {
    t.dispose();
  }
});

test("stdio: a request past the timeout is cancelled ($/cancelRequest) and reported as a timeout; the connection goes on", async () => {
  const { t, sent } = transport(400);
  try {
    await assert.rejects(t.ask({ query: "sparql", name: "slow", format: "sparql-results+json" }), (e: Error) => e instanceof TransportTimeout && /timed out .*\(cancelled\)/.test(e.message));
    await new Promise((r) => setTimeout(r, 200));
    const cancel = sent().find((m) => m.method === "$/cancelRequest");
    const slow = sent().find((m) => m.method === "ask" && (m.params as { name?: string })?.["name"] === "slow");
    assert.equal(cancel?.params?.["id"], slow?.id, "the cancel names the request");
    const out = await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
    assert.ok(out.ok, "the same connection answers the next request");
  } finally {
    t.dispose();
  }
});

test("stdio: an answer that is not JSON fails the waiting request at once, as the command line's non-JSON stdout does; the connection goes on", async () => {
  const { t, sent } = transport(5000);
  try {
    const t0 = Date.now();
    await assert.rejects(t.ask({ query: "sparql", name: "garbage", format: "sparql-results+json" }), (e: Error) => !(e instanceof TransportTimeout) && /^ask: the answer is not JSON$/.test(e.message));
    assert.ok(Date.now() - t0 < 2000, "not left to the timeout");
    const out = await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
    assert.ok(out.ok, "the same connection answers the next request");
    assert.equal(sent().filter((m) => m.method === "initialize").length, 1);
  } finally {
    t.dispose();
  }
});

test("stdio: output without a Content-Length header loses the framing: the request fails and the next one starts a new process", async () => {
  const { t, sent } = transport(5000);
  try {
    await assert.rejects(t.ask({ query: "sparql", name: "noheader", format: "sparql-results+json" }), (e: Error) => /^ask: the answer is not the protocol/.test(e.message));
    const out = await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
    assert.ok(out.ok, "a new process answers");
    assert.equal(sent().filter((m) => m.method === "initialize").length, 2);
  } finally {
    t.dispose();
  }
});

test("stdio: the process gone mid-request: the request fails (not a timeout) and the next one starts a new process", async () => {
  const { t, sent } = transport(5000);
  try {
    await assert.rejects(t.ask({ query: "sparql", name: "die", format: "sparql-results+json" }), (e: Error) => !(e instanceof TransportTimeout) && /cockpit serve --stdio ended \(exit 137\)/.test(e.message));
    const out = await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
    assert.ok(out.ok, "a new process answers");
    assert.equal(sent().filter((m) => m.method === "initialize").length, 2);
  } finally {
    t.dispose();
  }
});

test("stdio: a parsable message with an unknown id is ignored (SPEC §12.5): no failure, the request gets its own answer", async () => {
  const { t, sent } = transport(5000);
  try {
    const out = await t.ask({ query: "sparql", name: "stray", format: "sparql-results+json" });
    assert.ok(out.ok, "the stray answers (id 99999, the id as a string, a notification) fail nothing");
    assert.deepEqual(sparqlResultsOf(out.value).results.bindings.map((b) => b["n"]?.value), ["7"]);
    const next = await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
    assert.ok(next.ok, "the connection goes on");
    assert.equal(sent().filter((m) => m.method === "initialize").length, 1, "not restarted");
  } finally {
    t.dispose();
  }
});

test("stdio: a process that closed its stdin (EPIPE): the request fails at once, no uncaught exception, the next request starts a new process (S1)", async () => {
  const uncaught: Error[] = [];
  const onUncaught = (e: Error) => uncaught.push(e);
  process.on("uncaughtException", onUncaught);
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-"));
  chmodSync(FAKE, 0o755);
  const t = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_CLOSE_STDIN: "1" }, timeoutMs: 5000 });
  try {
    for (const round of [1, 2]) {
      const t0 = Date.now();
      await assert.rejects(t.ask({ query: "sparql", name: "count", format: "sparql-results+json" }), (e: Error) => !(e instanceof TransportTimeout) && /EPIPE/.test(e.message), `round ${round}`);
      assert.ok(Date.now() - t0 < 2000, `round ${round}: not left to the timeout`);
    }
    await new Promise((r) => setTimeout(r, 200));
    assert.deepEqual(uncaught.map((e) => e.message), [], "no uncaught exception");
  } finally {
    t.dispose();
    process.off("uncaughtException", onUncaught);
  }
});

test("stdio: an answer split across chunks, inside the header and inside multi-byte characters, is read whole", async () => {
  const { t } = transport();
  try {
    const out = await t.ask({ query: "sparql", name: "split", format: "sparql-results+json" });
    assert.ok(out.ok);
    assert.deepEqual(sparqlResultsOf(out.value).results.bindings.map((b) => b["n"]?.value), ["Grüße – 検査 ✓ 𝄞"]);
  } finally {
    t.dispose();
  }
});

test("stdio: an answer written after the process exited, while its stdout is still open, is read (the end is 'close', not 'exit') (Y2)", async () => {
  const { t } = transport();
  try {
    const out = await t.ask({ query: "sparql", name: "orphan", format: "sparql-results+json" });
    assert.ok(out.ok, "the answer that came after 'exit' arrives");
    assert.deepEqual(sparqlResultsOf(out.value).results.bindings.map((b) => b["n"]?.value), ["after exit"]);
  } finally {
    t.dispose();
  }
});

test("stdio: a 4 MB answer written just before exit is read whole (Y2)", async () => {
  const { t } = transport();
  try {
    const out = await t.ask({ query: "sparql", name: "bigexit", format: "sparql-results+json" });
    assert.ok(out.ok, "the 4 MB answer written just before exit arrives");
    assert.equal((out.value as { raw?: string }).raw?.length, 4 << 20);
  } finally {
    t.dispose();
  }
});

test("stdio: dispose sends shutdown and exit; an answer serve still gives is delivered; what has none is unknown (TransportTimeout), never 'not sent' (Y1)", async () => {
  const { t, sent } = transport(5000);
  const later = t.ask({ query: "sparql", name: "later", format: "sparql-results+json" });
  const never = t.ask({ query: "sparql", name: "slow", format: "sparql-results+json" });
  await new Promise((r) => setTimeout(r, 100));
  t.dispose();
  const out = await later;
  assert.ok(out.ok, "the answer that came after dispose is delivered");
  assert.deepEqual(sparqlResultsOf(out.value).results.bindings.map((b) => b["n"]?.value), ["later"]);
  await assert.rejects(never, (e: Error) => e instanceof TransportTimeout && !(e instanceof TransportNotSent) && /the cockpit ended before it answered/.test(e.message));
  const m = sent().map((x) => x.method);
  assert.ok(m.indexOf("shutdown") > m.indexOf("ask") && m.indexOf("exit") > m.indexOf("shutdown"), `shutdown, then exit: ${m.join(", ")}`);
});

test("stdio: a say failed by another request's non-JSON answer, then answered after all, is reported with its claim id (W1)", async () => {
  const { t } = transport(5000);
  const late: Array<{ method: string; result?: unknown }> = [];
  t.onLateAnswer = (a) => late.push(a);
  try {
    const say = t.say({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "late" }, as: "qa-decider" });
    await new Promise((r) => setTimeout(r, 100));
    await assert.rejects(t.ask({ query: "sparql", name: "garbage", format: "sparql-results+json" }), /the answer is not JSON/);
    await assert.rejects(say, (e: Error) => /^say: the answer is not JSON$/.test(e.message) && !(e instanceof TransportNotSent));
    await new Promise((r) => setTimeout(r, 600));
    assert.deepEqual(late.map((a) => [a.method, (a.result as { claimId?: string })?.claimId]), [["say", `sha256:${"d".repeat(64)}`]]);
  } finally {
    t.dispose();
  }
});

test("stdio: the command line's local checks run before any request; COCKPIT_REPO_DIR is not passed to serve", async () => {
  const { t, sent, dir } = transport();
  const repoLog = join(dir, "repo-dir.log");
  const before = process.env["COCKPIT_REPO_DIR"];
  process.env["COCKPIT_REPO_DIR"] = "/somewhere/else";
  try {
    const bad = await t.say({ template: "note", subject: "./a/path", fields: { text: "x" }, as: "qa-decider" });
    assert.deepEqual(bad, { ok: false, refusal: { code: "argument", reason: "say takes a sha256 id or an http(s) IRI as its subject, never a path" } });
    const lineage = await t.ask({ query: "lineage", ref: "../x" });
    assert.equal(lineage.ok, false);
    assert.equal(sent().length, 0, "nothing was sent: no process started");
    const t2 = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_REPO_DIR_LOG: repoLog }, timeoutMs: 5000 });
    try {
      assert.ok((await t2.ask({ query: "sparql", name: "count", format: "sparql-results+json" })).ok);
      assert.equal(readFileSync(repoLog, "utf8").trim(), "(unset)");
    } finally {
      t2.dispose();
    }
  } finally {
    if (before === undefined) delete process.env["COCKPIT_REPO_DIR"];
    else process.env["COCKPIT_REPO_DIR"] = before;
    t.dispose();
  }
});

test("stdio: a cockpit that cannot be started is 'cannot run' and not sent (Not signed), as on the command line", async () => {
  const t = new StdioTransport({ executable: "/nonexistent/cockpit", cwd: tmpdir(), timeoutMs: 2000 });
  await assert.rejects(t.say({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" }, as: "qa-decider" }), (e: Error) => e instanceof TransportNotSent && /cannot run \/nonexistent\/cockpit/.test(e.message));
  t.dispose();
});

test("stdio: say/batch is used once initialize lists it; params {claims}; claims answered in order; a refusal is the cockpit's", async () => {
  const { t, sent } = transport(5000, { FAKE_SERVE_METHODS: "say,say/batch" });
  try {
    const reqs = ["a", "b"].map((x) => ({ template: "note", subject: `sha256:${x.repeat(64)}`, fields: { text: x }, as: "k" }));
    const out = await t.sayBatch(reqs);
    assert.ok(out.ok);
    assert.deepEqual(out.value.claims.map((c) => c.claimId), [`sha256:${"1".repeat(64)}`, `sha256:${"2".repeat(64)}`]);
    const m = sent().filter((x) => x.method === "say/batch");
    assert.equal(m.length, 1);
    assert.deepEqual((m[0]?.params as { claims: unknown[] }).claims, reqs);
    const bad = await t.sayBatch([reqs[0] as (typeof reqs)[number], { ...(reqs[1] as (typeof reqs)[number]), fields: { text: "refuse" } }]);
    assert.ok(!bad.ok && bad.refusal.reason === "claim 2: refused");
  } finally {
    t.dispose();
  }
});

test("stdio: without say/batch among the initialized methods it is not offered: BATCH_UNSUPPORTED, nothing sent", async () => {
  const { t, sent } = transport();
  try {
    const out = await t.sayBatch([{ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" } }]);
    assert.ok(!out.ok && out.refusal.code === "batch.unsupported");
    assert.equal(sent().filter((x) => x.method === "say/batch").length, 0);
  } finally {
    t.dispose();
  }
});

test("stdio: ui/cat with several hashes is one request", async () => {
  const { t, sent } = transport();
  try {
    const hs = ["d", "e", "f"].map((c) => `sha256:${c.repeat(64)}`);
    const m = await t.uiCatMany(`sha256:${"9".repeat(64)}`, hs);
    assert.deepEqual(hs.map((h) => Buffer.from(m.get(h) as Uint8Array).toString()), ["d", "e", "f"].map((c) => `bytes of ${c.repeat(8)}`));
    assert.equal(sent().filter((x) => x.method === "ui/cat").length, 1);
    assert.deepEqual(sent().find((x) => x.method === "ui/cat")?.params?.["hashes"], hs);
  } finally {
    t.dispose();
  }
});

test("stdio: a process that closes its stdin after taking a say: the say ends on its timeout with the closed input (EPIPE) named, unknown whether signed, never sent again; the next request starts a new process (S7.10)", async () => {
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-"));
  const log = join(dir, "log.jsonl");
  chmodSync(FAKE, 0o755);
  const t = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_CLOSE_STDIN_ON_SAY: "1", FAKE_SERVE_LOG: log }, timeoutMs: 500 });
  try {
    const t0 = Date.now();
    await assert.rejects(t.say({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" }, as: "k" }), (e: Error) => e instanceof TransportTimeout && !(e instanceof TransportNotSent) && /EPIPE/.test(e.message) && /timed out/.test(e.message));
    assert.ok(Date.now() - t0 < 2000, "within its timeout, not later");
    const sent = () => readFileSync(log, "utf8").trim().split("\n").map((l) => JSON.parse(l) as { method: string });
    assert.equal(sent().filter((m) => m.method === "say").length, 1, "the say is never sent again");
    // the dropped process is replaced by the next request
    const tpl = await t.templates();
    assert.ok(tpl.ok);
    assert.equal(sent().filter((m) => m.method === "initialize").length, 2, "a new connection");
    assert.equal(sent().filter((m) => m.method === "say").length, 1);
  } finally {
    t.dispose();
  }
});

test("stdio: a cockpit that is alive but stopped reading its stdin (the pipe is full, no write ever calls back): the say still ends on its timeout, about a second late at most, once, with the plain timeout text", { timeout: 5000 }, async () => {
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-"));
  chmodSync(FAKE, 0o755);
  const t = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_STOP_READING: "1" }, timeoutMs: 500 });
  try {
    await t.templates().catch(() => undefined); // initialize answers; then it reads no more (this request is never answered: it times out too)
    const t0 = Date.now();
    await assert.rejects(t.say({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x".repeat(1 << 20) }, as: "k" }), (e: Error) => e instanceof TransportTimeout && /timed out after/.test(e.message) && !/EPIPE|closed/.test(e.message));
    const ms = Date.now() - t0;
    assert.ok(ms >= 400 && ms < 500 + 1500, `rejected at the timeout plus the guard, not never: ${ms} ms`);
  } finally {
    t.dispose();
  }
  // the late callback (the process is killed, the writes fail) settles nothing again
  await new Promise((r) => setTimeout(r, 300));
});

test("stdio: ask kept goes over serve's ask with query kept and the claim id, and the answer's kept is read", async () => {
  const { t, sent } = transport();
  try {
    const id = `sha256:${"c".repeat(64)}`;
    const out = await t.ask({ query: "kept", ref: id });
    assert.ok(out.ok);
    assert.deepEqual(sent().find((m) => m.method === "ask")?.params, { query: "kept", ref: id });
    assert.equal(out.value.kept?.record, "shared");
    assert.equal(out.value.kept?.files[0]?.current, "same");
  } finally {
    t.dispose();
  }
});

test("stdio: a say/batch that timed out and then answers after all is told with its ids and asks for a refresh; one refused after storing says so; one with nothing stored only says why", async () => {
  const batch = (text: string) => [1, 2, 3].map(() => ({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text }, as: "qa-decider" }));
  for (const [text, want] of [["late", { info: /^The earlier batch was signed after all: 3 claims \(11111111, 22222222, 33333333\)$/, refresh: true }], ["late-refused", { info: /^The earlier batch stopped after 2 of 3 claims: the substrate refused claim 3\. Stored: 11111111, 22222222$/, refresh: true }]] as const) {
    const { t } = transport(250, { FAKE_SERVE_METHODS: "say,say/batch" });
    const late: Array<Parameters<typeof lateNotice>[0]> = [];
    t.onLateAnswer = (a) => late.push(a);
    try {
      await assert.rejects(t.sayBatch(batch(text)), (e: Error) => e instanceof TransportTimeout);
      await new Promise((r) => setTimeout(r, 700));
      assert.equal(late.length, 1, text);
      const n = lateNotice(late[0] as Parameters<typeof lateNotice>[0]);
      assert.match(n.info ?? "", want.info);
      assert.equal(n.refresh, want.refresh);
      assert.equal(n.warn === true, text === "late-refused", "a batch stopped part way is a warning; one signed whole is info");
      assert.match(n.log, /^say\/batch answered after all/);
    } finally {
      t.dispose();
    }
  }
  const plain = lateNotice({ method: "say/batch", id: 1, failed: "timed out", error: { code: -32001, message: "no", data: { reason: "claim 2: refused" } } });
  assert.deepEqual([plain.info, plain.refresh], ["The earlier batch was refused: claim 2: refused", false]);
  const say = lateNotice({ method: "say", id: 1, failed: "timed out", result: { claimId: `sha256:${"d".repeat(64)}` } });
  assert.deepEqual([say.info, say.refresh], [`The say that failed (timed out) was signed after all: sha256:${"d".repeat(64)}`, true], "a late say is as before");
  assert.deepEqual([lateNotice({ method: "ask", id: 1, failed: "x" }).info, lateNotice({ method: "ask", id: 1, failed: "x" }).refresh], [undefined, false]);
});

test("late notice: a batch stopped part way says how far, with plurals right with and without the size; nothing stored is info, never a warning", () => {
  const stopped = (stored: number, size?: number) => lateNotice({ method: "say/batch", id: 1, failed: "timed out", ...(size !== undefined ? { size } : {}), error: { code: -32001, message: "no", data: { reason: "claim 3 refused", stored: Array.from({ length: stored }, (_, i) => `sha256:${String(i + 1).repeat(64)}`) } } });
  assert.equal(stopped(2).info, "The earlier batch stopped after 2 claims: claim 3 refused. Stored: 11111111, 22222222");
  assert.equal(stopped(1).info, "The earlier batch stopped after 1 claim: claim 3 refused. Stored: 11111111");
  assert.equal(stopped(2, 3).info, "The earlier batch stopped after 2 of 3 claims: claim 3 refused. Stored: 11111111, 22222222");
  assert.equal(stopped(1, 3).info, "The earlier batch stopped after 1 of 3 claims: claim 3 refused. Stored: 11111111");
  assert.deepEqual([stopped(2, 3).warn, stopped(2, 3).refresh], [true, true]);
  const none = stopped(0, 3);
  assert.deepEqual([none.info, none.warn, none.refresh], ["The earlier batch was refused: claim 3 refused", undefined, false]);
});

test("stdio: a batch that timed out and is then answered -32800 with what it stored is told as 'stopped after 2 of 3' (warning, refresh); a plain -32800 stays silent", async () => {
  const batch = (text: string) => [1, 2, 3].map(() => ({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text }, as: "qa-decider" }));
  const run = async (text: string) => {
    const { t } = transport(250, { FAKE_SERVE_METHODS: "say,say/batch" });
    const late: Array<Parameters<typeof lateNotice>[0]> = [];
    t.onLateAnswer = (a) => late.push(a);
    try {
      await assert.rejects(t.sayBatch(batch(text)), (e: Error) => e instanceof TransportTimeout);
      await new Promise((r) => setTimeout(r, 700));
      return late;
    } finally {
      t.dispose();
    }
  };
  const kept = await run("late-cancelled");
  assert.equal(kept.length, 1);
  const n = lateNotice(kept[0] as Parameters<typeof lateNotice>[0]);
  assert.equal(n.info, "The earlier batch stopped after 2 of 3 claims: cancelled after claim 2 was stored. Stored: 11111111, 22222222");
  assert.deepEqual([n.warn, n.refresh], [true, true]);
  assert.deepEqual(await run("late-cancelled-plain"), [], "a cancel without stored claims is the cancel this client asked for");
});

test("stdio: say/batch sends unlessSaid only when asked; a cockpit that refuses the field gets the batch without it, once learned never again; the answer says whether repeats were skipped", async () => {
  const reqs = [1, 2].map(() => ({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" }, as: "qa-decider" }));
  const batches = (sent: () => Array<{ method: string; params?: Record<string, unknown> }>) => sent().filter((m) => m.method === "say/batch").map((m) => m.params);
  // a cockpit that has it
  const a = transport(5000, { FAKE_SERVE_METHODS: "say,say/batch" });
  try {
    const plain = await a.t.sayBatch(reqs);
    assert.ok(plain.ok && plain.value.unlessSaid === undefined);
    const again = await a.t.sayBatch(reqs, { unlessSaid: true });
    assert.ok(again.ok);
    if (again.ok) assert.deepEqual([again.value.unlessSaid, again.value.skipped, again.value.claims.every((c) => c.skipped === true)], [true, 2, true]);
    const p = batches(a.sent);
    assert.equal("unlessSaid" in (p[0] ?? {}), false, "not sent unless asked");
    assert.equal(p[1]?.["unlessSaid"], true);
  } finally {
    a.t.dispose();
  }
  // a cockpit before unlessSaid: refused as an unknown field before anything ran; the batch goes without it
  const b = transport(5000, { FAKE_SERVE_METHODS: "say,say/batch", FAKE_SERVE_NO_UNLESS_SAID: "1" });
  try {
    const first = await b.t.sayBatch(reqs, { unlessSaid: true });
    assert.ok(first.ok && first.value.unlessSaid === undefined && first.value.claims.length === 2, "signed as before, not refused");
    await b.t.sayBatch(reqs, { unlessSaid: true });
    const p = batches(b.sent);
    assert.deepEqual(p.map((x) => "unlessSaid" in (x ?? {})), [true, false, false], "tried once with the field, then never again on this connection");
  } finally {
    b.t.dispose();
  }
});

test("stdio: an unrelated invalid-params refusal of a batch is thrown, not resent, and does not mark the connection as lacking unlessSaid", async () => {
  const reqs = [1, 2].map(() => ({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" }, as: "qa-decider" }));
  const { t, sent } = transport(5000, { FAKE_SERVE_METHODS: "say,say/batch", FAKE_SERVE_BAD_PARAMS: "1" });
  try {
    await assert.rejects(t.sayBatch(reqs, { unlessSaid: true }), (e: Error) => /cannot unmarshal/.test(e.message));
    await assert.rejects(t.sayBatch(reqs, { unlessSaid: true }), (e: Error) => /cannot unmarshal/.test(e.message));
    const p = sent().filter((m) => m.method === "say/batch").map((m) => m.params);
    assert.equal(p.length, 2, "each call sent once, never resent without the field");
    assert.ok(p.every((x) => x?.["unlessSaid"] === true), "and the second still asks: the connection was not marked");
  } finally {
    t.dispose();
  }
});

test("stdio: initialize's feature list decides unlessSaid: with the word it is sent at once (no probe); a list without it is never sent; no list keeps the probe", async () => {
  const reqs = [1, 2].map(() => ({ template: "note", subject: `sha256:${"a".repeat(64)}`, fields: { text: "x" }, as: "qa-decider" }));
  const batches = (sent: () => Array<{ method: string; params?: Record<string, unknown> }>) => sent().filter((m) => m.method === "say/batch").map((m) => m.params);
  const withWord = transport(5000, { FAKE_SERVE_METHODS: "say,say/batch", FAKE_SERVE_FEATURES: "say.batch,say.unless-said" });
  try {
    const r = await withWord.t.sayBatch(reqs, { unlessSaid: true });
    assert.ok(r.ok && r.value.unlessSaid === true);
    assert.deepEqual(batches(withWord.sent).map((p) => p?.["unlessSaid"]), [true], "one send, with the field");
  } finally {
    withWord.t.dispose();
  }
  const without = transport(5000, { FAKE_SERVE_METHODS: "say,say/batch", FAKE_SERVE_FEATURES: "say.batch,say.stored-fields" });
  try {
    const r = await without.t.sayBatch(reqs, { unlessSaid: true });
    assert.ok(r.ok && r.value.unlessSaid === undefined);
    assert.deepEqual(batches(without.sent).map((p) => "unlessSaid" in (p ?? {})), [false], "a list without the word: never sent, though this fake would take it");
  } finally {
    without.t.dispose();
  }
  const noList = transport(5000, { FAKE_SERVE_METHODS: "say,say/batch", FAKE_SERVE_NO_UNLESS_SAID: "1" });
  try {
    const r = await noList.t.sayBatch(reqs, { unlessSaid: true });
    assert.ok(r.ok && r.value.unlessSaid === undefined);
    assert.deepEqual(batches(noList.sent).map((p) => "unlessSaid" in (p ?? {})), [true, false], "no list: the probe, as before");
  } finally {
    noList.t.dispose();
  }
});
