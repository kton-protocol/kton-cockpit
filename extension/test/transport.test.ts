import { test } from "node:test";
import assert from "node:assert/strict";
import { fakeCockpit, probe, CLAIM, SUBJECT } from "./helpers.js";
import { chmodSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { CliTransport, cockpitHasBatch } from "../src/transport/cli.js";
import { BATCH_UNSUPPORTED, OperatorConfirmation, TransportError, TransportTimeout } from "../src/transport/port.js";

test("say uses the flag form with a sha256 subject and returns the claim id", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "say", stdout: JSON.stringify({ claimId: CLAIM, confirmation: "ok" }) }]);
  const out = await transport.say({ template: "approves", subject: SUBJECT, fields: { meaning: "approved", note: "a b" }, as: "person-a" });
  assert.ok(out.ok);
  assert.equal(out.value.claimId, CLAIM);
  assert.deepEqual(argvLog()[0], ["say", "approves", SUBJECT, "meaning=approved", "note=a b", "--as", "person-a", "--json"]);
});

test("say and lineage asks refuse paths before calling the cockpit (the resolution line problem)", async () => {
  const { transport, argvLog } = fakeCockpit([]);
  const s = await transport.say({ template: "working-on", subject: "data.txt" });
  assert.ok(!s.ok);
  const a = await transport.ask({ query: "about", ref: "data.txt" });
  assert.ok(!a.ok);
  const f = await transport.say({ template: "working-on", subject: SUBJECT, fields: { "--as": "x" } });
  assert.ok(!f.ok);
  assert.equal(argvLog().length, 0);
});

test("recorded: say with a file path prints a line before the JSON, so it is not parsed", async () => {
  const { transport } = fakeCockpit([{ argv0: "say", stdout: probe("say-sign-json.stdout") }]);
  await assert.rejects(transport.say({ template: "working-on", subject: SUBJECT, fields: { step: "probe" } }), TransportError);
});

test("recorded: say's JSON without the resolution line is read", async () => {
  const raw = probe("say-sign-json.stdout");
  const { transport } = fakeCockpit([{ argv0: "say", stdout: raw.slice(raw.indexOf("{")) }]);
  const out = await transport.say({ template: "working-on", subject: SUBJECT, fields: { step: "probe" } });
  assert.ok(out.ok);
  assert.match(out.value.claimId, /^sha256:7d8958cb/);
});

test("recorded refusals: text on stderr with exit 2", async () => {
  for (const [file, argv0] of [["say-unknown-template-json.stderr", "say"], ["ask-refuse-json.stderr", "ask"], ["sparql-service-refused.stderr", "ask"]] as const) {
    const { transport } = fakeCockpit([{ argv0, exit: 2, stderr: probe(file) }]);
    const out = argv0 === "say" ? await transport.say({ template: "nosuch", subject: SUBJECT }) : await transport.ask({ query: "sparql", sparql: "SELECT * {}" });
    assert.ok(!out.ok, file);
    assert.equal(out.refusal.code, "refused");
    assert.equal(out.refusal.reason, probe(file).trim());
  }
});

test("recorded: doctor --json, ask producer and SPARQL results parse", async () => {
  const { transport } = fakeCockpit([
    { argv0: "doctor", stdout: probe("doctor-json.stdout") },
    { argv0: "ask", stdout: probe("ask-producer-json.stdout") },
  ]);
  const d = await transport.doctor();
  assert.equal(d.ready, true);
  assert.equal(d.fields["mode"], "git");
  const a = await transport.ask({ query: "producer", ref: SUBJECT });
  assert.ok(a.ok);
  assert.equal(a.value.query, "producer");
  const sp = JSON.parse(probe("sparql-results-json.stdout")) as { head: unknown; results: unknown };
  const { transport: t2 } = fakeCockpit([{ argv0: "ask", stdout: JSON.stringify({ query: "sparql", ref: "", raw: "", results: sp }) }]);
  const r = await t2.ask({ query: "sparql", sparql: "SELECT * {}", format: "sparql-results+json" });
  assert.ok(r.ok);
  assert.equal(r.value.results?.results.bindings.length, (sp as { results: { bindings: unknown[] } }).results.bindings.length);
});

test("exit 2 is a refusal: v0.5.0 JSON on stdout", async () => {
  const { transport } = fakeCockpit([
    { argv0: "say", exit: 2, stdout: JSON.stringify({ code: "template.not-allowed", clause: "SPEC §8.1", reason: "not allowed" }) },
  ]);
  const out = await transport.say({ template: "x", subject: SUBJECT });
  assert.ok(!out.ok);
  assert.deepEqual(out.refusal, { code: "template.not-allowed", clause: "SPEC §8.1", reason: "not allowed" });
});

test("exit 2 is a refusal: reason on stderr before v0.5.0", async () => {
  const { transport } = fakeCockpit([{ argv0: "ask", exit: 2, stderr: "filter names an unknown tier\n" }]);
  const out = await transport.ask({ query: "about", ref: SUBJECT });
  assert.ok(!out.ok);
  assert.equal(out.refusal.code, "refused");
  assert.equal(out.refusal.reason, "filter names an unknown tier");
});

test("exit 1 is a failure, not a refusal", async () => {
  const { transport } = fakeCockpit([{ argv0: "say", exit: 1, stderr: "cockpit: git commit failed\n" }]);
  await assert.rejects(transport.say({ template: "x", subject: SUBJECT }), (e: unknown) => e instanceof TransportError && e.exitCode === 1);
});

test("a missing executable is a TransportError", async () => {
  const { transport } = fakeCockpit([], { executable: "/nonexistent/cockpit" });
  await assert.rejects(transport.doctor(), TransportError);
});

test("doctor: exit 3 is a report with ready=false, not an error", async () => {
  const { transport } = fakeCockpit([
    { argv0: "doctor", exit: 3, stdout: JSON.stringify({ ready: false, steps: [{ must: true, text: "make a key" }], fields: {} }) },
  ]);
  const r = await transport.doctor();
  assert.equal(r.ready, false);
  assert.equal(r.steps[0]?.text, "make a key");
});

test("install without a person's confirmation never reaches the cockpit", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "install", stdout: "{}" }]);
  const out = await transport.install({ packageDir: "pkg", allow: true }, undefined);
  assert.ok(!out.ok);
  assert.equal(out.refusal.code, "operator.unconfirmed");
  assert.equal(argvLog().length, 0);
  const ok = await transport.install({ packageDir: "pkg", allow: true }, OperatorConfirmation.fromPerson("install pkg and allow it"));
  assert.ok(ok.ok);
  assert.deepEqual(argvLog()[0], ["install", "pkg", "--allow", "--json"]);
});

test("a confirmation cannot be forged outside the UI path", () => {
  const Ctor = OperatorConfirmation as unknown as new (s: string, d: Date, t: symbol) => unknown;
  assert.throws(() => new Ctor("x", new Date(), Symbol("confirmation")));
});

test("workflow run binds holes as argv pairs and refuses odd hole names", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "workflow", argv1: "run", stdout: "{}" }]);
  const out = await transport.workflowRun({ workflow: "render", bind: { source: "docs/report 01.Rmd" } });
  assert.ok(out.ok);
  assert.deepEqual(argvLog()[0], ["workflow", "run", "render", "--bind", "source=docs/report 01.Rmd", "--json"]);
  const bad = await transport.workflowRun({ workflow: "render", bind: { "--dir": "/" } });
  assert.ok(!bad.ok);
  assert.equal(argvLog().length, 1);
});

test("templates come from the cockpit's listing (say --json, v0.5.0), shape-checked", async () => {
  const listing = [
    { name: "decides", about: "either", predicate: "https://example.org/v/decides", fields: { answers: { type: "ref", required: true }, choice: { type: "string" } } },
  ];
  const { transport, argvLog } = fakeCockpit([{ argv0: "say", argv1: "--json", stdout: JSON.stringify(listing) }]);
  const out = await transport.templates();
  assert.ok(out.ok);
  assert.deepEqual(out.value, [{ name: "decides", fields: listing[0]!.fields, target: "either", predicate: "https://example.org/v/decides" }]);
  assert.deepEqual(argvLog()[0], ["say", "--json"]);
  const { transport: bad } = fakeCockpit([{ argv0: "say", argv1: "--json", stdout: JSON.stringify([{ name: "x", fields: { a: {} } }]) }]);
  await assert.rejects(bad.templates(), TransportError);
});

test("list: templates (say --json), queries (ask --json) and workflows", async () => {
  const { transport } = fakeCockpit([
    { argv0: "say", argv1: "--json", stdout: JSON.stringify([{ name: "approves", fields: { meaning: { type: "string", values: ["approved"] } } }]) },
    { argv0: "ask", argv1: "--json", stdout: JSON.stringify([{ name: "record", arg: "<run|file|sha256:id>", what: "x" }, { name: "inbox-open", params: ["LANE"], package: "lanes" }]) },
    { argv0: "workflow", argv1: "list", stdout: JSON.stringify([{ name: "render" }]) },
  ]);
  const out = await transport.list();
  assert.ok(out.ok);
  assert.deepEqual(out.value.workflows, ["render"]);
  assert.equal(out.value.templates[0]?.name, "approves");
  assert.deepEqual(out.value.queries[1], { name: "inbox-open", parameters: ["LANE"], package: "lanes" });
});

test("list: a folder whose packages bring no workflows (workflow list refused, query.unknown) keeps its templates and queries; another refusal is one", async () => {
  const listing = (code: string) =>
    fakeCockpit([
      { argv0: "say", argv1: "--json", stdout: JSON.stringify([{ name: "approves", fields: {} }]) },
      { argv0: "ask", argv1: "--json", stdout: JSON.stringify([{ name: "one/items", package: "one" }, { name: "two/items", package: "two" }]) },
      { argv0: "workflow", argv1: "list", exit: 2, stdout: JSON.stringify({ code, clause: "SPEC §9.9", reason: "no allowed package brings the query \"workflows\"" }) },
    ]).transport.list();
  const none = await listing("query.unknown");
  assert.ok(none.ok);
  assert.deepEqual(none.value.workflows, []);
  assert.deepEqual(none.value.templates.map((t) => t.name), ["approves"]);
  assert.deepEqual(none.value.queries.map((q) => q.name), ["one/items", "two/items"]);
  const other = await listing("config.invalid");
  assert.ok(!other.ok);
  assert.equal(other.refusal.code, "config.invalid");
});

test("version reads version --json (cockpit, revision); non-JSON is a TransportError", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "version", argv1: "--json", stdout: JSON.stringify({ cockpit: "v0.5.1", revision: "e88adfba36a24a93", modified: false, go: "go1.25", kernels: [] }) }]);
  const out = await transport.version();
  assert.ok(out.ok);
  assert.equal(out.value.text, "cockpit v0.5.1 e88adfba36a2");
  assert.deepEqual(argvLog()[0], ["version", "--json"]);
  const { transport: bad } = fakeCockpit([{ argv0: "version", argv1: "--json", stdout: "cockpit (devel)" }]);
  await assert.rejects(bad.version(), TransportError);
});

test("a call that takes longer than its timeout is a TransportTimeout: nothing is claimed about the registry", async () => {
  const d = (await import("node:fs")).mkdtempSync((await import("node:path")).join((await import("node:os")).tmpdir(), "slow-"));
  const f = (await import("node:path")).join(d, "cockpit");
  (await import("node:fs")).writeFileSync(f, "#!/bin/sh\nsleep 5\n");
  (await import("node:fs")).chmodSync(f, 0o755);
  const { CliTransport } = await import("../src/transport/cli.js");
  const t = new CliTransport({ executable: f, cwd: d, timeoutMs: 300 });
  await assert.rejects(t.say({ template: "x", subject: SUBJECT }), (e: unknown) => e instanceof TransportTimeout && /say timed out after 0 s/.test((e as Error).message));
});

test("ui cat: one argv per call, the member's bytes from stdout unchanged; a bad hash or a flag-like package never runs", async () => {
  const dir = mkdtempSync(join(tmpdir(), "uicat-"));
  const bin = join(dir, "cockpit");
  writeFileSync(bin, "#!/bin/sh\nprintf 'a\\000b' ; echo \"$@\" > \"$0.argv\"\n");
  chmodSync(bin, 0o755);
  const t = new CliTransport({ executable: bin, cwd: dir });
  const b = await t.uiCat("pkg-a", `sha256:${"a".repeat(64)}`);
  assert.deepEqual([...b], [97, 0, 98], "binary bytes, a NUL included");
  assert.equal(readFileSync(`${bin}.argv`, "utf8").trim(), `ui cat pkg-a sha256:${"a".repeat(64)}`);
  await assert.rejects(t.uiCat("pkg-a", "sha256:x"), /not sha256/);
  await assert.rejects(t.uiCat("--as", `sha256:${"a".repeat(64)}`), /not a package/);
});

test("ui cat refusals (cockpit v0.5.4): ui.package and ui.member each say what is wrong", async () => {
  for (const [code, re] of [["ui.package", /package pkg-a is not usable here/], ["ui.member", /package pkg-a has no member sha256:a{64}/]] as const) {
    const dir = mkdtempSync(join(tmpdir(), "uicatr-"));
    const bin = join(dir, "cockpit");
    writeFileSync(bin, `#!/bin/sh\necho '{"code":"${code}","reason":"x"}'\nexit 2\n`);
    chmodSync(bin, 0o755);
    const t = new CliTransport({ executable: bin, cwd: dir });
    await assert.rejects(t.uiCat("pkg-a", `sha256:${"a".repeat(64)}`), re);
  }
});

test("an answer larger than the transport reads is reported as too large, not as cannot run", async () => {
  const dir = mkdtempSync(join(tmpdir(), "wb-big-"));
  const exe = join(dir, "cockpit");
  writeFileSync(exe, "#!/bin/sh\nhead -c 5000 /dev/zero\n");
  chmodSync(exe, 0o755);
  const t = new CliTransport({ executable: exe, cwd: dir, maxBufferBytes: 1000 });
  await assert.rejects(t.uiList(), (e: Error) => /cockpit ui list: the answer is larger than 1000 bytes/.test(e.message) && !/cannot run/.test(e.message));
});

test("say with an IRI subject passes expectHead in the JSON form; a non-sha256 expectHead is still refused", async () => {
  const head = `sha256:${"f".repeat(64)}`;
  const { transport, argvLog } = fakeCockpit([{ argv0: "say", stdout: JSON.stringify({ claimId: `sha256:${"e".repeat(64)}` }) }]);
  const out = await transport.say({ template: "review-rule-case", subject: "https://example.org/qa/cases#rule-case-9", fields: { answer: "asserted" }, expectHead: head });
  assert.ok(out.ok);
  assert.deepEqual(argvLog()[0], ["say", JSON.stringify({ template: "review-rule-case", subject: "https://example.org/qa/cases#rule-case-9", fields: { answer: "asserted" }, expectHead: head })]);
  const bad = await transport.say({ template: "t", subject: "https://example.org/x", expectHead: "-x" });
  assert.deepEqual(bad, { ok: false, refusal: { code: "argument", reason: "expectHead is not a sha256 id" } });
  assert.equal(argvLog().length, 1, "the refused one never reached the cockpit");
});

test("say with an IRI subject goes in the JSON form; a sha256 id in the word form; anything else is refused", async () => {
  const { transport, argvLog } = fakeCockpit([{ argv0: "say", stdout: JSON.stringify({ claimId: `sha256:${"e".repeat(64)}` }) }]);
  const out = await transport.say({ template: "review-rule-case", subject: "https://example.org/qa/cases#rule-case-9", fields: { answer: "asserted" }, as: "qa-decider", scope: "qa.review" });
  assert.ok(out.ok);
  assert.deepEqual(argvLog()[0], ["say", JSON.stringify({ template: "review-rule-case", subject: "https://example.org/qa/cases#rule-case-9", fields: { answer: "asserted" }, as: "qa-decider", scope: "qa.review" })]);
  for (const subject of ["/etc/passwd", "--as=x", "https://x/ y", "file:///x"]) {
    const r = await transport.say({ template: "t", subject });
    assert.ok(!r.ok, subject);
  }
});

test("say --batch: one request per line on stdin, the claims answered in order, one process", async () => {
  const ids = ["1", "2", "3"].map((c) => `sha256:${c.repeat(64)}`);
  const { transport, argvLog, stdinSeen } = fakeCockpit([{ argv0: "say", argv1: "--batch", stdout: JSON.stringify({ claims: ids.map((claimId) => ({ claimId, confirmation: "one commit" })), pending: { code: "store.busy", reason: "next write commits" } }) }]);
  const reqs = ids.map((_, i) => ({ template: "approves", subject: `sha256:${String(i + 4).repeat(64)}`, fields: { note: `n${i}` }, as: "person-a", expectTemplate: `sha256:${"e".repeat(64)}` }));
  assert.ok(transport.sayBatch);
  const out = await transport.sayBatch(reqs);
  assert.ok(out.ok);
  assert.deepEqual(out.value.claims.map((c) => c.claimId), ids);
  assert.equal(out.value.pending?.code, "store.busy");
  assert.deepEqual(argvLog().filter((a) => a[0] === "say"), [["say", "--batch", "-"]], "one batch call");
  const lines = stdinSeen().trimEnd().split("\n").map((l) => JSON.parse(l) as Record<string, unknown>);
  assert.equal(lines.length, 3);
  assert.deepEqual(lines[1], { template: "approves", subject: `sha256:${"5".repeat(64)}`, fields: { note: "n1" }, as: "person-a", expectTemplate: `sha256:${"e".repeat(64)}` });
});

test("say --batch: a refusal (exit 2, JSON) is a refusal that names the claim; a bad request never leaves; a short or unreadable answer throws", async () => {
  const req = { template: "approves", subject: SUBJECT, fields: {} };
  const r = fakeCockpit([{ argv0: "say", exit: 2, stdout: JSON.stringify({ code: "argument", clause: "SPEC §8.9", reason: "claim 2: template nosuch is not allowed" }) }]);
  const out = await r.transport.sayBatch?.([req, req]);
  assert.deepEqual(out, { ok: false, refusal: { code: "argument", clause: "SPEC §8.9", reason: "claim 2: template nosuch is not allowed" } });
  const none = fakeCockpit([]);
  const local = await none.transport.sayBatch?.([req, { ...req, subject: "data.txt" }]);
  assert.ok(local && !local.ok && /^claim 2: /.test(local.refusal.reason));
  assert.equal(none.argvLog().length, 0);
  const short = fakeCockpit([{ argv0: "say", stdout: JSON.stringify({ claims: [{ claimId: CLAIM, confirmation: "x" }] }) }]);
  await assert.rejects(() => short.transport.sayBatch?.([req, req]) as Promise<unknown>, /asked, the answer holds 1/);
  const junk = fakeCockpit([{ argv0: "say", stdout: "not json" }]);
  await assert.rejects(() => junk.transport.sayBatch?.([req]) as Promise<unknown>, TransportError);
  const died = fakeCockpit([{ argv0: "say", exit: 1, stderr: "cockpit: git commit failed\n" }]);
  await assert.rejects(() => died.transport.sayBatch?.([req]) as Promise<unknown>, TransportError);
});

test("ui cat with several members: one argv `ui cat <package> <hash>... --json`, the members' bytes by hash", async () => {
  const dir = mkdtempSync(join(tmpdir(), "uicatm-"));
  const bin = join(dir, "cockpit");
  const h1 = `sha256:${"a".repeat(64)}`, h2 = `sha256:${"b".repeat(64)}`;
  writeFileSync(bin, `#!/bin/sh\necho "$@" > "$0.argv"\nprintf '{"package":"p","members":[{"hash":"${h1}","bytes":"YQBi"},{"hash":"${h2}","bytes":"eg=="}]}'\n`);
  chmodSync(bin, 0o755);
  const t = new CliTransport({ executable: bin, cwd: dir });
  const m = await t.uiCatMany("pkg-a", [h1, h2]);
  assert.equal(readFileSync(`${bin}.argv`, "utf8").trim(), `ui cat pkg-a ${h1} ${h2} --json`);
  assert.deepEqual([...(m.get(h1) as Uint8Array)], [97, 0, 98]);
  assert.deepEqual([...(m.get(h2) as Uint8Array)], [122]);
  await assert.rejects(t.uiCatMany("pkg-a", []), /no member hash/);
  await assert.rejects(t.uiCatMany("pkg-a", ["sha256:x"]), /not sha256/);
});

test("say --batch on an old cockpit: the version is read once, the batch is BATCH_UNSUPPORTED and nothing is sent; a new one gets one batch", async () => {
  const req = { template: "approves", subject: SUBJECT, fields: {} };
  const ver = (cockpit: string) => ({ argv0: "version", argv1: "--json", stdout: JSON.stringify({ cockpit, revision: "abc", modified: false, go: "go1.25", kernels: [] }) });
  const old = fakeCockpit([ver("v0.5.9")]);
  for (let i = 0; i < 2; i++) {
    const out = await old.transport.sayBatch?.([req, req]);
    assert.ok(out && !out.ok && out.refusal.code === BATCH_UNSUPPORTED);
  }
  assert.deepEqual(old.argvLog(), [["version", "--json"]], "one version call, no say");
  const ids = [CLAIM, CLAIM];
  const fresh = fakeCockpit([ver("v0.5.10"), { argv0: "say", argv1: "--batch", stdout: JSON.stringify({ claims: ids.map((claimId) => ({ claimId, confirmation: "one commit" })) }) }]);
  const out = await fresh.transport.sayBatch?.([req, req]);
  assert.ok(out?.ok);
  assert.deepEqual(fresh.argvLog(), [["version", "--json"], ["say", "--batch", "-"]]);
  assert.equal(cockpitHasBatch("cockpit v0.5.9 abc"), false);
  assert.equal(cockpitHasBatch("cockpit v0.5.10"), true);
  assert.equal(cockpitHasBatch("cockpit v0.6.0"), true);
  assert.equal(cockpitHasBatch("cockpit (devel)"), true);
});

test("ask kept over the command line: the JSON form with query kept and the claim id; the answer's kept is read", async () => {
  const id = `sha256:${"c".repeat(64)}`;
  const kept = { claim: id, record: "local", files: [{ path: "a.txt", hash: `sha256:${"a".repeat(64)}`, where: "shared", current: "changed", here: true, signed: true }] };
  const { transport, argvLog } = fakeCockpit([{ argv0: "ask", stdout: JSON.stringify({ query: "kept", ref: "", raw: "", kept }) }]);
  const out = await transport.ask({ query: "kept", ref: id });
  assert.ok(out.ok);
  assert.deepEqual(argvLog()[0], ["ask", JSON.stringify({ query: "kept", ref: id })]);
  assert.equal(out.value.kept?.files[0]?.current, "changed");
});
