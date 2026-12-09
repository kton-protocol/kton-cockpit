// What the window knows of runs: the origin it sends, the runs it started, the journal's rows and the events, and the status item they feed.
import { test } from "node:test";
import assert from "node:assert/strict";
import { RunMonitor, actOrigin } from "../src/jobs/monitor.js";
import type { RunEvent, RunRecord } from "../src/events.js";

const ACT = { kind: "act", package: "p1", composition: "c1", part: "a", act: "render", identity: "qa" };
const row = (id: string, state: string, extra: Partial<RunRecord> = {}): RunRecord => ({ id, kind: "workflow", state, origin: ACT, start: "2026-12-09T10:00:00Z", ...extra });
const ev = (phase: RunEvent["phase"], id: string, state: string, extra: Partial<RunRecord> = {}): RunEvent => ({ ...row(id, state, extra), phase });

test("origin: {kind, package, composition, part, act, identity}; an empty part is left out; one over 4 KiB is not sent", () => {
  assert.deepEqual(actOrigin({ package: "p1", composition: "c1", part: "a/a1", act: "render", identity: "qa" }), { kind: "act", package: "p1", composition: "c1", part: "a/a1", act: "render", identity: "qa" });
  assert.deepEqual(actOrigin({ package: "p1", composition: "c1", part: "", act: "ask", identity: "qa" }), { kind: "act", package: "p1", composition: "c1", act: "ask", identity: "qa" });
  assert.equal(actOrigin({ package: "p1", composition: "c1", part: "x".repeat(5000), act: "render", identity: "qa" }), undefined);
});

test("status: running runs the shell started are counted (queued too); nothing running and nothing failed: no item", () => {
  const m = new RunMonitor();
  assert.equal(m.status(), undefined);
  m.started("r1", ACT, "render");
  assert.equal(m.status()?.text, "$(sync~spin) 1 job running", "known at once, queued");
  m.apply(ev("state", "r1", "running"));
  m.apply(ev("started", "r2", "running"));
  assert.equal(m.status()?.text, "$(sync~spin) 2 jobs running");
  m.apply(ev("finished", "r1", "succeeded", { end: "2026-12-09T10:01:00Z" }));
  assert.equal(m.status()?.text, "$(sync~spin) 1 job running");
  m.apply(ev("finished", "r2", "succeeded"));
  assert.equal(m.status(), undefined);
});

test("status: only runs the shell started count (cli, schedule, observed and origin-less runs are not), and a cancelled run is never counted", () => {
  const m = new RunMonitor();
  m.seed([row("a", "running"), row("b", "running", { origin: { kind: "cli" } }), row("c", "running", { origin: { kind: "schedule", job: "j" } }), row("d", "running", { origin: { kind: "observed" } }), row("e", "running", { origin: undefined }), row("f", "cancelled"), row("g", "queued", { origin: { kind: "request", claim: "sha256:q" } }), row("h", "running", { origin: JSON.stringify(ACT) })]);
  assert.equal(m.running(), 3, "a, g (a request's run) and h (an origin as JSON text)");
  m.seed([row("a", "cancelled"), row("g", "cancelled"), row("h", "cancelled")]);
  assert.equal(m.status(), undefined, "cancelled: not running, and no failure to announce");
});

test("status: a job this window started that failed since the jobs were opened is announced in plain words until they are opened; others' failures are not", () => {
  const m = new RunMonitor();
  m.started("mine", ACT, "render");
  m.apply(ev("state", "mine", "running"));
  m.apply(ev("finished", "mine", "failed", { error: "step 3: boom\nmore" }));
  m.apply(ev("started", "theirs", "running"));
  m.apply(ev("finished", "theirs", "failed", { error: "not mine" }));
  const s = m.status();
  assert.equal(s?.text, "$(error) 1 job failed");
  assert.match(s?.tooltip ?? "", /step 3: boom/);
  assert.doesNotMatch(s?.tooltip ?? "", /not mine|more/);
  // a running job shows before a failure
  m.apply(ev("started", "next", "running"));
  assert.equal(m.status()?.text, "$(sync~spin) 1 job running");
  m.apply(ev("finished", "next", "succeeded"));
  assert.equal(m.status()?.text, "$(error) 1 job failed", "until opened");
  m.opened();
  assert.equal(m.status(), undefined);
  // the same failure heard again (a list after an event) is not new
  m.seed([row("mine", "failed")]);
  assert.equal(m.status(), undefined);
  // two failures
  m.started("m2", ACT, "render");
  m.started("m3", ACT, "render");
  m.apply(ev("finished", "m2", "failed"));
  m.apply(ev("finished", "m3", "failed"));
  assert.equal(m.status()?.text, "$(error) 2 jobs failed");
});

test("status: a failure found by the list (no events: the poll) is as good as one an event named; a failed run that is cancelled is not a failure", () => {
  const m = new RunMonitor();
  m.started("r1", ACT, "render");
  m.seed([row("r1", "running")]);
  m.seed([row("r1", "failed", { error: "x" })]);
  assert.equal(m.status()?.text, "$(error) 1 job failed");
  const c = new RunMonitor();
  c.started("r2", ACT, "render");
  c.seed([row("r2", "cancelled", { error: "the serve connection ended" })]);
  assert.equal(c.status(), undefined);
});

test("rows: newest first by start; an event keeps the origin the start had; seed does not forget a run it was not listed", () => {
  const m = new RunMonitor();
  m.seed([row("old", "succeeded", { start: "2026-12-01T00:00:00Z" }), row("new", "running", { start: "2026-12-09T00:00:00Z" })]);
  m.apply({ id: "new", kind: "workflow", state: "succeeded", phase: "finished", end: "2026-12-09T01:00:00Z" });
  assert.deepEqual(m.rows().map((r) => r.id), ["new", "old"]);
  assert.deepEqual(m.rows()[0]?.origin, ACT, "the finished event has no origin: the known one stays");
  assert.equal(m.rows()[0]?.end, "2026-12-09T01:00:00Z");
  m.seed([row("other", "running")]);
  assert.equal(m.rows().length, 3);
});

test("status tooltip: the count is split into here (runs this window started) and in another window; one side alone says only that side; the failed count stays this window's", () => {
  const first = (m: RunMonitor) => m.status()?.tooltip.split("\n")[0];
  const m = new RunMonitor();
  m.started("h1", ACT, "render");
  m.apply(ev("started", "o1", "running"));
  assert.equal(first(m), "2 jobs running: 1 here, 1 in another window");
  m.apply(ev("started", "o2", "running"));
  assert.equal(first(m), "3 jobs running: 1 here, 2 in another window");
  m.apply(ev("finished", "o1", "succeeded"));
  m.apply(ev("finished", "o2", "succeeded"));
  assert.equal(first(m), "1 job running here");
  m.started("h2", ACT, "render");
  assert.equal(first(m), "2 jobs running here");
  m.apply(ev("finished", "h1", "succeeded"));
  m.apply(ev("finished", "h2", "succeeded"));
  m.apply(ev("started", "o3", "running"));
  assert.equal(first(m), "1 job running in another window");
  m.apply(ev("started", "o4", "queued"));
  assert.equal(first(m), "2 jobs running in another window");
  assert.match(m.status()?.tooltip ?? "", /Click to see the jobs tree in the output channel/);
  assert.equal(m.status()?.text, "$(sync~spin) 2 jobs running", "the item's own text is the total, as before");
  // failures: this window's only, as before
  const f = new RunMonitor();
  f.started("mine", ACT, "render");
  f.apply(ev("finished", "mine", "failed", { error: "boom" }));
  f.apply(ev("started", "theirs", "running"));
  f.apply(ev("finished", "theirs", "failed"));
  assert.equal(f.status()?.text, "$(error) 1 job failed");
  assert.doesNotMatch(f.status()?.tooltip ?? "", /here|another window/);
});
