// The run reads, the run events and the run start over the transports (kton-cockpit #562: the feature word `runs`). Without the word no run method is called.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeCockpit } from "./helpers.js";
import { StdioTransport } from "../src/transport/stdio.js";
import { RUNS_UNAVAILABLE, cockpitHasRuns, type EventsListener } from "../src/transport/port.js";
import { parseRunEvent, parseRunRecord, type RunEvent } from "../src/events.js";

const ORIGIN = { kind: "act", package: "p1", composition: "c1", part: "a", act: "render", identity: "qa" };
const versionWith = (features: string[] | undefined) => ({ argv0: "version", stdout: JSON.stringify({ cockpit: "v0.5.30", ...(features ? { features } : {}) }) });

// ---- the command line

test("cli: the feature word decides: with `runs` the run is started with --origin and the list and status are read; without it (or with no feature list) none of that is sent", async () => {
  const withRuns = fakeCockpit([versionWith(["say.batch", "runs"]), { argv0: "workflow", argv1: "run", stdout: JSON.stringify({ name: "render", runId: "run-1" }) }]);
  assert.equal(await withRuns.transport.runsAvailable(), true);
  const out = await withRuns.transport.workflowRun({ workflow: "render", bind: { a: "b" }, origin: ORIGIN });
  assert.ok(out.ok);
  assert.deepEqual(withRuns.argvLog().find((a) => a[0] === "workflow"), ["workflow", "run", "render", "--origin", JSON.stringify(ORIGIN), "--bind", "a=b", "--json"]);
  for (const features of [["say.batch"], undefined]) {
    const none = fakeCockpit([versionWith(features), { argv0: "workflow", argv1: "run", stdout: JSON.stringify({ name: "render", runId: "run-1" }) }]);
    assert.equal(await none.transport.runsAvailable(), false);
    await none.transport.workflowRun({ workflow: "render", bind: {}, origin: ORIGIN });
    assert.ok(!none.argvLog().some((a) => a.includes("--origin")), "an older cockpit would refuse the flag");
    const list = await none.transport.runList();
    assert.deepEqual(list.ok ? undefined : list.refusal.code, RUNS_UNAVAILABLE);
    const st = await none.transport.runStatus("run-1");
    assert.deepEqual(st.ok ? undefined : st.refusal.code, RUNS_UNAVAILABLE);
    assert.ok(!none.argvLog().some((a) => a[1] === "runs" || a[1] === "status"), "no run call without the feature");
  }
  assert.equal(cockpitHasRuns(JSON.stringify({ features: ["runs"] })), true);
  assert.equal(cockpitHasRuns("cockpit v9.9.9"), false, "plain text: no list, no feature");
});

test("cli: run list and run status read the cockpit's JSON: origin and limit as flags, rows with no id or state left out", async () => {
  const rows = { runs: [{ id: "run-2", kind: "workflow", state: "running", start: "2026-12-09T10:00:00Z", origin: ORIGIN, ray: { package: "p1", revision: "sha256:1" } }, { id: "", state: "x" }, { state: "failed" }, { id: "run-1", state: "failed", start: "2026-12-09T09:00:00Z", end: "2026-12-09T09:05:00Z", error: "step 3" }] };
  const t = fakeCockpit([versionWith(["runs"]), { argv0: "workflow", argv1: "runs", stdout: JSON.stringify(rows) }, { argv0: "workflow", argv1: "status", stdout: JSON.stringify(rows.runs[3]) }]);
  const l = await t.transport.runList({ origin: { kind: "act", package: "p1" }, limit: 5 });
  assert.ok(l.ok);
  assert.deepEqual(l.value.map((r) => [r.id, r.state, r.end, r.error]), [["run-2", "running", undefined, undefined], ["run-1", "failed", "2026-12-09T09:05:00Z", "step 3"]]);
  assert.deepEqual(l.value[0]?.ray, { package: "p1", revision: "sha256:1" });
  assert.deepEqual(t.argvLog().find((a) => a[1] === "runs"), ["workflow", "runs", "--origin", JSON.stringify({ kind: "act", package: "p1" }), "--limit", "5", "--json"]);
  const s = await t.transport.runStatus("run-1");
  assert.ok(s.ok && s.value.error === "step 3");
  assert.deepEqual(t.argvLog().find((a) => a[1] === "status"), ["workflow", "status", "run-1", "--json"]);
  const bad = await t.transport.runStatus("--evil");
  assert.ok(!bad.ok);
});

// ---- serve

const FAKE = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
function serve(env: Record<string, string>, events?: true) {
  chmodSync(FAKE, 0o755);
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-runs-"));
  const log = join(dir, "log.jsonl");
  const t = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_LOG: log, ...env }, timeoutMs: 5000, ...(events ? { events } : {}) });
  const sent = () => (existsSync(log) ? readFileSync(log, "utf8").trim().split("\n").filter(Boolean).map((l) => JSON.parse(l) as { method: string; params?: Record<string, unknown> }) : []);
  return { t, sent };
}
const RUN_METHODS = "workflow/run,run/list,run/status";

test("serve: with `runs` among the features a run starts with workflow/run, origin and bindings, and the answer is the id at once", async () => {
  const { t, sent } = serve({ FAKE_SERVE_FEATURES: "say.batch,runs", FAKE_SERVE_METHODS: RUN_METHODS, FAKE_SERVE_RUNID: "run-x" });
  try {
    assert.equal(await t.runsAvailable(), true);
    const out = await t.workflowRun({ workflow: "render", bind: { a: "b" }, origin: ORIGIN });
    assert.ok(out.ok);
    assert.deepEqual(out.value, { runId: "run-x" });
    assert.deepEqual(sent().find((m) => m.method === "workflow/run")?.params, { name: "render", bindings: { a: "b" }, origin: ORIGIN });
  } finally {
    t.dispose();
  }
});

test("serve: without the feature word (or without the methods) no run method is sent, and the reads are refused locally", async () => {
  for (const env of [{ FAKE_SERVE_FEATURES: "say.batch", FAKE_SERVE_METHODS: RUN_METHODS }, { FAKE_SERVE_FEATURES: "runs", FAKE_SERVE_METHODS: "ask" }, { FAKE_SERVE_METHODS: RUN_METHODS }]) {
    const { t, sent } = serve(env);
    try {
      assert.equal(await t.runsAvailable(), false);
      const l = await t.runList();
      assert.deepEqual(l.ok ? undefined : l.refusal.code, RUNS_UNAVAILABLE);
      const s = await t.runStatus("run-1");
      assert.deepEqual(s.ok ? undefined : s.refusal.code, RUNS_UNAVAILABLE);
      assert.ok(!sent().some((m) => /^(run\/|workflow\/run)/.test(m.method)), JSON.stringify(env));
    } finally {
      t.dispose();
    }
  }
});

test("serve: run/list takes origin and limit, run/status one run; a run the cockpit does not know is a refusal", async () => {
  const RUNS = [{ id: "run-2", kind: "workflow", state: "running", start: "2026-12-09T10:00:00Z", origin: ORIGIN }, { id: "run-1", kind: "workflow", state: "succeeded", start: "2026-12-09T09:00:00Z", end: "2026-12-09T09:01:00Z" }];
  const { t, sent } = serve({ FAKE_SERVE_FEATURES: "runs", FAKE_SERVE_METHODS: RUN_METHODS, FAKE_SERVE_RUNS: JSON.stringify(RUNS) });
  try {
    const l = await t.runList({ origin: { kind: "act", package: "p1", composition: "c1" }, limit: 50 });
    assert.ok(l.ok);
    assert.deepEqual(l.value.map((r) => r.id), ["run-2", "run-1"]);
    assert.deepEqual(sent().find((m) => m.method === "run/list")?.params, { origin: { kind: "act", package: "p1", composition: "c1" }, limit: 50 });
    const s = await t.runStatus("run-1");
    assert.ok(s.ok && s.value.end === "2026-12-09T09:01:00Z");
    const none = await t.runStatus("run-9");
    assert.ok(!none.ok && none.refusal.code === "run.unknown");
  } finally {
    t.dispose();
  }
});

test("serve: the run events reach the listener with start and end, in order; other notifications are not runs", async () => {
  const EVENTS = [
    { run: "started", id: "run-1", kind: "workflow", state: "queued", start: "2026-12-09T10:00:00Z", origin: ORIGIN },
    { run: "state", id: "run-1", kind: "workflow", state: "running", start: "2026-12-09T10:00:00Z" },
    { run: "finished", id: "run-1", kind: "workflow", state: "failed", start: "2026-12-09T10:00:00Z", end: "2026-12-09T10:02:00Z", error: "step 2: boom" },
  ];
  const { t } = serve({ FAKE_SERVE_FEATURES: "runs", FAKE_SERVE_METHODS: RUN_METHODS, FAKE_SERVE_EVENTS: JSON.stringify(EVENTS) }, true);
  const heard: RunEvent[] = [];
  const waiting: Array<() => void> = [];
  const l: EventsListener = { moved: () => undefined, run: (e) => { heard.push(e); if (heard.length === 3) waiting.forEach((w) => w()); } };
  try {
    assert.equal(await t.events(l), true);
    if (heard.length < 3) await new Promise<void>((go) => waiting.push(go));
    assert.deepEqual(heard.map((e) => [e.phase, e.state]), [["started", "queued"], ["state", "running"], ["finished", "failed"]]);
    assert.equal(heard[0]?.start, "2026-12-09T10:00:00Z");
    assert.deepEqual(heard[0]?.origin, ORIGIN);
    assert.deepEqual([heard[2]?.end, heard[2]?.error], ["2026-12-09T10:02:00Z", "step 2: boom"]);
  } finally {
    t.dispose();
  }
});

test("run events and rows: params that name no run are ignored; a run without a kind is a workflow", () => {
  assert.equal(parseRunEvent("events/runStarted", { state: "queued" }), undefined);
  assert.equal(parseRunEvent("events/runStarted", null), undefined);
  assert.equal(parseRunEvent("events/indexMoved", { id: "x", state: "queued" }), undefined);
  assert.deepEqual(parseRunEvent("events/runFinished", { id: "r", state: "succeeded" }), { id: "r", kind: "workflow", state: "succeeded", phase: "finished" });
  assert.equal(parseRunRecord([]), undefined);
});

test("serve: runs go in the background only with the feature word and the method; the command line never says so", async () => {
  const yes = serve({ FAKE_SERVE_FEATURES: "runs", FAKE_SERVE_METHODS: RUN_METHODS });
  const no = serve({ FAKE_SERVE_FEATURES: "say.batch", FAKE_SERVE_METHODS: RUN_METHODS });
  try {
    assert.equal(await yes.t.runsInBackground(), true);
    assert.equal(await no.t.runsInBackground(), false);
  } finally {
    yes.t.dispose();
    no.t.dispose();
  }
  const cli = fakeCockpit([versionWith(["runs"])]);
  assert.equal((cli.transport as unknown as { runsInBackground?: unknown }).runsInBackground, undefined, "the command line waits for the run: no such answer");
});
