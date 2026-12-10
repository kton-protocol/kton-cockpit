// The jobs block's model (src/jobs/model.ts): what the shell hands the block, from the tree and the runs placed in it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { jobsFixture } from "./jobs-fixture.js";
import { ALL_PACKAGES, claimHex, jobsModel, resultOf, type JobsModel } from "../src/jobs/model.js";
import type { RunRow } from "../src/jobs/tree.js";

const NOW = Date.parse("2026-12-10T12:00:00Z");
const ORIGIN = { kind: "act", package: "p1", composition: "c1", part: "a", act: "render", identity: "qa" };
const run = (id: string, state: string, extra: Partial<RunRow> & { steps?: string[]; stepCount?: number; result?: unknown } = {}): RunRow => ({ id, state, origin: ORIGIN, start: "2026-12-10T11:58:00Z", ...extra }) as RunRow;
const model = (runs: RunRow[], options: Record<string, unknown> = { root: "p1/c1" }, mine: (id: string) => boolean = () => true): JobsModel => {
  const m = jobsModel({ loaded: jobsFixture(), runs, options, defaultRoot: "p1/c1", now: NOW, me: "qa", mine });
  assert.ok(m.ok, m.ok ? "" : m.why);
  return m as JobsModel;
};
const HEX = "a".repeat(64);

test("the tree is flattened with its depth and path; a node with no jobs has no badge", () => {
  const m = model([]);
  assert.equal(m.nodes[0]?.name, "c1");
  assert.deepEqual(m.nodes.find((n) => n.name === "a")?.path, ["c1", "a"]);
  assert.equal(m.nodes.find((n) => n.name === "a")?.parent, m.nodes[0]?.id);
  assert.ok(m.nodes.every((n) => n.badge === undefined && n.jobs === 0), "no jobs, no badge");
  assert.equal(m.header, "No jobs yet");
  assert.deepEqual(m.nodes.find((n) => n.name === "a")?.acts.map((a) => `${a.kind}:${a.label}`).slice(0, 1), ["run:Render"], "the acts the node offers");
});

test("a job: state word, D26 age, target, who, the answer line and the CLI line; the badge climbs to every node above", () => {
  const m = model([run("run-1", "running", { steps: ["s1", "s2", "s3"], stepCount: 5 })]);
  const j = m.jobs[0];
  assert.equal(j?.state, "running");
  assert.equal(j?.word, "running");
  assert.equal(j?.when, "2 min");
  assert.equal(j?.target, "Render");
  assert.equal(j?.by, "by qa");
  assert.equal(j?.other, false);
  assert.equal(j?.answer, "Render · running · step 3 of 5");
  assert.equal(j?.cli, "cockpit run status run-1");
  assert.equal(j?.result, undefined);
  const badge = (name: string) => m.nodes.find((n) => n.name === name)?.badge;
  assert.deepEqual(badge("a"), { state: "running", word: "running", count: 1 });
  assert.deepEqual(badge("c1"), { state: "running", word: "running", count: 1 }, "the strongest state below, at the root too");
  assert.equal(badge("b"), undefined, "a node without jobs shows nothing");
  assert.equal(m.header, "1 running");
});

test("each state's answer line: failed at a step with the reason, cancelled with its reason, queued, done; the first line of a reason only", () => {
  assert.equal(model([run("r", "failed", { error: "boom\nsecond line", steps: ["s1", "s2", "s3"], stepCount: 5 })]).jobs[0]?.answer, "Render · failed at step 3 of 5: boom");
  assert.equal(model([run("r", "failed", { error: "boom", steps: ["s1"] })]).jobs[0]?.answer, "Render · failed at step 1: boom", "no total known: no 'of'");
  assert.equal(model([run("r", "failed", { error: "boom" })]).jobs[0]?.answer, "Render · failed: boom");
  assert.equal(model([run("r", "cancelled", { error: "window closed" })]).jobs[0]?.answer, "Render · cancelled: window closed");
  assert.equal(model([run("r", "queued")]).jobs[0]?.answer, "Render · queued");
  assert.equal(model([run("r", "succeeded")]).jobs[0]?.answer, "Render · done");
  assert.equal(model([run("r", "cancelled", { error: "window closed" })]).jobs[0]?.word, "cancelled: window closed");
});

test("the badge order is failed > waiting for answer > running > queued > cancelled > done, and the header names what needs a look", () => {
  const runs = [run("r1", "succeeded"), run("r2", "cancelled"), run("r3", "queued"), run("r4", "running"), run("r5", "failed", { error: "x" })];
  const m = model(runs);
  assert.deepEqual(m.nodes.find((n) => n.name === "a")?.badge, { state: "failed", word: "failed", count: 1 });
  assert.equal(m.header, "1 failed · 1 running · 1 queued");
  const m2 = model([run("r1", "succeeded"), run("r2", "cancelled")]);
  assert.equal(m2.nodes.find((n) => n.name === "a")?.badge?.state, "cancelled", "cancelled shows over done");
  assert.equal(m2.header, "2 jobs, none needs a look");
});

test("newest first; who: a schedule origin is cron, the same person in another window is marked", () => {
  const m = model(
    [run("old", "succeeded", { start: "2026-12-10T09:00:00Z" }), run("new", "running", { start: "2026-12-10T11:59:00Z" }), run("cron", "succeeded", { start: "2026-12-10T10:00:00Z", origin: { ...ORIGIN, kind: "schedule" } })].filter((r) => r.id !== "cron"),
    { root: "p1/c1" },
    (id) => id === "new",
  );
  assert.deepEqual(m.jobs.map((j) => j.id), ["new", "old"]);
  assert.equal(m.jobs[0]?.other, false);
  assert.equal(m.jobs[1]?.other, true, "qa started it, in another window");
  assert.equal(m.jobs[1]?.by, "by qa");
  // an origin of kind schedule is not placed in a node (it is "started elsewhere"): counted there
  const m2 = model([run("cron", "succeeded", { origin: { kind: "schedule", package: "p1" } })]);
  assert.equal(m2.jobs.length, 0);
  assert.equal(m2.elsewhere, 1);
});

test("the result: only a claim id a run names opens (a string, or claim / foton / id of an object); anything else is none", () => {
  assert.equal(resultOf(`sha256:${HEX}`), `sha256:${HEX}`);
  assert.equal(resultOf(`https://kton.dev/o/${HEX}`), `sha256:${HEX}`);
  assert.equal(resultOf({ foton: `sha256:${HEX}` }), `sha256:${HEX}`);
  assert.equal(resultOf({ claim: "x" }), undefined);
  assert.equal(resultOf("done"), undefined);
  assert.equal(claimHex("sha256:abc"), undefined);
  assert.equal(model([run("r", "succeeded", { result: `sha256:${HEX}` })]).jobs[0]?.result, `sha256:${HEX}`);
  assert.equal(model([run("r", "succeeded")]).jobs[0]?.result, undefined);
  assert.equal(model([run("r", "running", { result: `sha256:${HEX}` })]).jobs[0]?.result, undefined, "a running job has no result yet");
});

test("kinds filter the jobs; the root can be every package; a root that names nothing is why, not a guess", () => {
  const m = model([run("r", "running")], { root: "p1/c1", kinds: ["request"] });
  assert.equal(m.jobs.length, 0);
  assert.deepEqual(m.kinds, ["request"]);
  const all = model([run("r", "running")], { root: ALL_PACKAGES, depth: "3" });
  assert.equal(all.nodes[0]?.name, "All packages");
  assert.ok(all.nodes.some((n) => n.name === "p1") && all.nodes.some((n) => n.name === "p2"));
  assert.equal(all.jobs.length, 1, "the run is placed under its own package's tree");
  const bad = jobsModel({ loaded: jobsFixture(), runs: [], options: { root: "nope/c1" }, defaultRoot: "p1/c1", now: NOW, me: "qa", mine: () => true });
  assert.deepEqual(bad, { ok: false, why: "no admitted package nope" });
  const dflt = jobsModel({ loaded: jobsFixture(), runs: [], options: {}, defaultRoot: "p1/c1", now: NOW, me: "qa", mine: () => true });
  assert.ok(dflt.ok && dflt.root === "p1/c1", "no root: the composition the block sits in");
});

test("order: newest start first; runs with the same start keep the order the list gave them (run/list is newest first)", () => {
  const same = "2026-12-10T11:00:00Z";
  const m = model([run("first", "running", { start: same }), run("second", "queued", { start: same }), run("older", "succeeded", { start: "2026-12-10T10:00:00Z" }), run("newest", "failed", { start: "2026-12-10T11:30:00Z", error: "x" })]);
  assert.deepEqual(m.jobs.map((j) => j.id), ["newest", "first", "second", "older"]);
});

test("acts: a ray with holes or fields, and every request, needs values; a ray with neither does not", () => {
  const m = model([]);
  const acts = m.nodes.flatMap((n) => n.acts);
  assert.ok(acts.some((a) => a.kind === "run" && !a.needs), "a hole-free ray");
  assert.ok(acts.filter((a) => a.kind === "request").every((a) => a.needs), "requests ask their fields");
});
