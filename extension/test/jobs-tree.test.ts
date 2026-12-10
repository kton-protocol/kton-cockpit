// The job monitor's tree builder (JOB-MONITOR-PLAN.md PR 2): the tree below a root, runs and requests placed by origin keys, the badge, the words.
import { test } from "node:test";
import assert from "node:assert/strict";
import { badgeOf, formatJobsTree, jobsTree, placeRuns, stateWord, type Job, type JobNode, type RequestRow, type RunRow } from "../src/jobs/tree.js";
import { jobsFixture } from "./jobs-fixture.js";

const L = jobsFixture();
const tree = (root: string, depth = 2): JobNode => {
  const t = jobsTree(L, root, depth);
  assert.ok(!("why" in t), "why" in t ? t.why : "");
  return t as JobNode;
};
const names = (n: JobNode): string[] => n.children.map((c) => `${c.name}:${c.kind}`);
const find = (n: JobNode, id: string): JobNode | undefined => (n.id === id ? n : n.children.map((c) => find(c, id)).find(Boolean));

test("tree: a composition's children are its parts, then the packages its acts reach; keys, nested part paths and the acts each part can start", () => {
  const t = tree("p1/c1", 3);
  assert.deepEqual(t.keys, { package: "p1", composition: "c1" });
  assert.deepEqual(names(t), ["a:part", "b:part", "c:part", "p2:reached"]);
  const a = find(t, "p1/c1/a") as JobNode;
  assert.deepEqual(a.keys, { package: "p1", composition: "c1", part: "a" });
  assert.deepEqual(a.acts.map((x) => [x.kind, x.act, x.label]), [["run", "render", "Render"], ["request", "ask-control", "Ask"], ["run", "each-ray", "Each"]], "a decision act and an open act are no jobs; eachPart's acts are on every part");
  const req = a.acts[1];
  assert.deepEqual([req?.template, req?.answers, req?.control], ["ask-thing", "ask-thing-result", { package: "p1", name: "ask-control" }]);
  const a1 = find(t, "p1/c1/a/a1") as JobNode;
  assert.deepEqual(a1.keys, { package: "p1", composition: "c1", part: "a/a1" }, "a nested part is its ids joined with /");
  assert.deepEqual(a1.acts.map((x) => x.act), ["each-ray"]);
});

test("tree: a part with a nested composition has it as a child; an act on another package's control reaches that package; a part path is a root too", () => {
  const t = tree("p1/c1", 4);
  const b = find(t, "p1/c1/b") as JobNode;
  assert.deepEqual(b.acts.map((x) => [x.kind, x.control?.package]), [["request", "p2"], ["run", undefined]]);
  assert.deepEqual(names(b), ["c2:composition"]);
  assert.deepEqual(names(b.children[0] as JobNode), ["x:part"]);
  assert.deepEqual(t.children.find((c) => c.kind === "reached")?.keys, { package: "p2" });
  const sub = tree("p1/c1/a/a1");
  assert.deepEqual([sub.kind, sub.id, sub.keys.part], ["part", "p1/c1/a/a1", "a/a1"]);
});

test("tree: a package's children are its compositions and the packages it requires; a cycle in requires is shown once more and not opened", () => {
  const t = tree("p1", 4);
  assert.deepEqual(names(t), ["c1:composition", "c3:composition", "p2:requires"]);
  const p2 = find(t, "p1~p2") as JobNode;
  assert.deepEqual(names(p2), ["c2:composition", "p1:requires"]);
  const back = p2.children.find((c) => c.name === "p1") as JobNode;
  assert.equal(back.cycle, true);
  assert.deepEqual(back.children, []);
});

test("tree: a composition that nests itself is shown once more and not opened", () => {
  const t = tree("p1/c1", 4);
  const c = find(t, "p1/c1/c") as JobNode;
  assert.deepEqual(names(c), ["c1:composition"]);
  assert.equal(c.children[0]?.cycle, true);
  assert.deepEqual(c.children[0]?.children, []);
});

test("tree: depth counts the levels below the root; what it leaves out is a count", () => {
  const zero = tree("p1/c1", 0);
  assert.deepEqual([zero.children.length, zero.hidden], [0, 4]);
  const one = tree("p1/c1", 1);
  assert.deepEqual(names(one), ["a:part", "b:part", "c:part", "p2:reached"]);
  assert.deepEqual([find(one, "p1/c1/a")?.children.length, find(one, "p1/c1/a")?.hidden], [0, 1]);
  assert.equal(find(tree("p1/c1", 2), "p1/c1/a")?.hidden, undefined, "nothing left out when the depth reaches the leaves");
  assert.equal(tree("p1", 2.9).children.length, 3, "depth is a whole number");
});

test("tree: a root that names nothing says why", () => {
  assert.deepEqual(jobsTree(L, "nope"), { why: "no admitted package nope" });
  assert.deepEqual(jobsTree(L, "p1/zz"), { why: "p1 has no composition zz" });
  assert.deepEqual(jobsTree(L, "p1/c1/a/nope"), { why: "p1/c1 has no part a/nope" });
  assert.deepEqual(jobsTree(L, ""), { why: "no admitted package (none)" });
});

const T = tree("p1/c1", 4);
const run = (id: string, state: string, origin: unknown, extra: Partial<RunRow> = {}): RunRow => ({ id, state, origin, start: "2026-12-09T10:00:00Z", ...extra });
const act = (part: string | undefined, a = "render", pkg = "p1", comp = "c1") => ({ kind: "act", package: pkg, composition: comp, ...(part ? { part } : {}), act: a });

test("place: runs go to the node their origin keys name, the deepest one that exists; other origins and unknown states are left out", () => {
  const p = placeRuns(T, [
    run("r1", "running", act("a")),
    run("r2", "succeeded", act("a/a1", "each-ray")),
    run("r3", "failed", act("a/zz")), // an unknown nested part: the part above it
    run("r4", "queued", act(undefined)), // no part: the composition
    run("r5", "running", act("x", "far-ray", "p2", "c2")), // the nested composition's part
    run("r6", "running", act("a", "render", "p9", "c9")), // another package: outside
    run("r7", "running", { kind: "cli" }),
    run("r8", "running", { kind: "schedule", job: "j" }),
    run("r9", "running", undefined),
    run("r10", "running", "not json"),
    run("r11", "weird", act("a")),
    run("r12", "running", JSON.stringify(act("b"))), // an origin as JSON text
  ]);
  const at = (id: string) => (p.byNode.get(id) ?? []).map((j) => j.id);
  assert.deepEqual(at("p1/c1/a"), ["r1"].concat(at("p1/c1/a").includes("r3") ? ["r3"] : []).sort());
  assert.deepEqual(at("p1/c1/a/a1"), ["r2"]);
  assert.ok(p.byNode.get("p1/c1/a")?.some((j) => j.id === "r3"), "a part this tree does not hold goes to the nearest part above it");
  assert.deepEqual(at("p1/c1"), ["r4"]);
  assert.deepEqual(at("p1/c1/b>p2/c2/x"), ["r5"]);
  assert.deepEqual(at("p1/c1/b"), ["r12"]);
  assert.deepEqual(p.outside.map((r) => r.id).sort(), ["r11", "r6"]);
  assert.deepEqual(p.elsewhere.map((r) => r.id), ["r7", "r8", "r9", "r10"], "cli, schedule, none and unreadable origins: not placed");
  assert.deepEqual(p.byNode.get("p1/c1/a")?.find((j) => j.id === "r1"), { id: "r1", kind: "ray", state: "running", node: "p1/c1/a", act: "render", run: run("r1", "running", act("a")), at: "2026-12-09T10:00:00Z" });
});

test("place: newest first within a node; a failed or cancelled run carries its error as the reason", () => {
  const p = placeRuns(T, [
    run("old", "succeeded", act("a"), { start: "2026-12-01T00:00:00Z" }),
    run("new", "cancelled", act("a"), { start: "2026-12-09T00:00:00Z", error: "window closed" }),
    run("mid", "failed", act("a"), { start: "2026-12-05T00:00:00Z", error: "step 3 failed" }),
  ]);
  const jobs = p.byNode.get("p1/c1/a") as Job[];
  assert.deepEqual(jobs.map((j) => j.id), ["new", "mid", "old"]);
  assert.deepEqual(jobs.map((j) => [j.state, j.why]), [["cancelled", "window closed"], ["failed", "step 3 failed"], ["done", undefined]]);
});

const req = (claim: string, extra: Partial<RequestRow> = {}): RequestRow => ({ claim, at: "2026-12-07T10:00:00Z", origin: act("a", "ask-control"), ...extra });
const reqRun = (id: string, state: string, claim: string, extra: Partial<RunRow> = {}) => run(id, state, { ...act("a", "ask-control"), kind: "request", claim }, extra);

test("place: a run whose origin is a request is joined with that request by its claim: one job, the run's state while it runs, then the answer's", () => {
  const at = (rs: RunRow[], rq: RequestRow[]) => placeRuns(T, rs, rq).byNode.get("p1/c1/a") ?? [];
  // running: the run's state; queued likewise
  assert.deepEqual(at([reqRun("r1", "running", "sha256:q1")], [req("sha256:q1")]).map((j) => [j.id, j.kind, j.state]), [["sha256:q1", "request", "running"]]);
  assert.equal(at([reqRun("r1", "queued", "sha256:q1")], [req("sha256:q1")])[0]?.state, "queued");
  // finished and answered: done; finished and not yet answered: waiting; failed: failed with the run's error
  assert.equal(at([reqRun("r1", "succeeded", "sha256:q1")], [req("sha256:q1", { answered: { claim: "sha256:ans", outcome: "ok" } })])[0]?.state, "done");
  assert.equal(at([reqRun("r1", "succeeded", "sha256:q1")], [req("sha256:q1")])[0]?.state, "waiting");
  const failed = at([reqRun("r1", "failed", "sha256:q1", { error: "boom" })], [req("sha256:q1")])[0];
  assert.deepEqual([failed?.state, failed?.why], ["failed", "boom"]);
  // the run is one job with its request, never two
  assert.equal(at([reqRun("r1", "running", "sha256:q1")], [req("sha256:q1")]).length, 1);
  // a run that names a request this list does not hold is a job of its own, placed by its keys
  const alone = at([reqRun("r2", "running", "sha256:other")], []);
  assert.deepEqual(alone.map((j) => [j.id, j.kind]), [["r2", "ray"]]);
});

test("place: a request with no run is placed by its own origin: waiting, answered, declined; one without an origin in this tree is left out", () => {
  const p = placeRuns(T, [], [
    req("sha256:w"),
    req("sha256:a", { answered: { claim: "sha256:ans", outcome: "ok" } }),
    req("sha256:d", { declined: true }),
    req("sha256:x", { origin: act("a", "ask-control", "p9", "c9") }),
    req("sha256:n", { origin: undefined }),
  ]);
  const jobs = p.byNode.get("p1/c1/a") as Job[];
  assert.deepEqual(jobs.map((j) => [j.id, j.state, j.why]).sort(), [["sha256:a", "done", undefined], ["sha256:d", "cancelled", "declined"], ["sha256:w", "waiting", undefined]]);
  assert.equal(p.byNode.size, 1);
});

test("badge: the strongest state at the node and below (failed > waiting for answer > running > queued > cancelled > done), with its count; nothing without jobs", () => {
  const job = (id: string, state: Job["state"], node: string): Job => ({ id, kind: "ray", state, node });
  const by = (js: Job[]) => new Map([...js.reduce((m, j) => m.set(j.node, [...(m.get(j.node) ?? []), j]), new Map<string, Job[]>())]);
  const a = find(T, "p1/c1/a") as JobNode;
  assert.equal(badgeOf(a, new Map()), undefined);
  const order: Array<Job["state"]> = ["failed", "waiting", "running", "queued", "cancelled", "done"];
  for (let i = 0; i < order.length; i++) {
    // every weaker state below as well: the strongest wins
    const js = order.slice(i).map((s, k) => job(`j${k}`, s, k % 2 ? "p1/c1/a/a1" : "p1/c1/a"));
    assert.equal(badgeOf(a, by(js))?.state, order[i], order[i]);
  }
  const two = badgeOf(a, by([job("1", "running", "p1/c1/a"), job("2", "running", "p1/c1/a/a1"), job("3", "done", "p1/c1/a")]));
  assert.deepEqual(two, { state: "running", count: 2, mark: "$(sync~spin)" });
  assert.equal(badgeOf(a, by([job("1", "cancelled", "p1/c1/a"), job("2", "done", "p1/c1/a")]))?.state, "cancelled", "a cancelled job outranks done (ui-design 09.12.)");
  assert.equal(badgeOf(find(T, "p1/c1/c") as JobNode, by([job("1", "failed", "p1/c1/a")])), undefined, "jobs elsewhere do not count");
  assert.equal(badgeOf(T, by([job("1", "failed", "p1/c1/a/a1")]))?.mark, "$(error)", "a node counts what is below it");
});

test("words: the mark and the word; a cancelled one with its reason when known; a waiting one with its age", () => {
  const now = Date.parse("2026-12-09T12:00:00Z");
  assert.equal(stateWord({ state: "running" }, now).text, "$(sync~spin) running");
  assert.equal(stateWord({ state: "queued" }, now).text, "$(circle-outline) queued");
  assert.equal(stateWord({ state: "done" }, now).text, "$(check) done");
  assert.equal(stateWord({ state: "failed", why: "step 3" }, now).text, "$(error) failed", "the reason of a failure is the detail's, not the word's");
  assert.equal(stateWord({ state: "cancelled" }, now).text, "$(circle-slash) cancelled");
  assert.equal(stateWord({ state: "cancelled", why: "window closed" }, now).text, "$(circle-slash) cancelled: window closed");
  assert.equal(stateWord({ state: "waiting", at: "2026-12-07T12:00:00Z" }, now).text, "$(question) waiting for answer · 2 d");
  assert.equal(stateWord({ state: "waiting" }, now).text, "$(question) waiting for answer", "no time: no age");
  assert.deepEqual(stateWord({ state: "done" }, now), { icon: "$(check)", word: "done", text: "$(check) done" });
});

test("format: one line per node with its kind, acts, hidden count, cycle mark and badge", () => {
  const t = tree("p1", 2);
  const placed = placeRuns(t, [run("r1", "failed", act("a"))]);
  const text = formatJobsTree(t, placed);
  const lines = text.split("\n");
  assert.equal(lines[0], "p1 [package] $(error) 1");
  assert.ok(lines.includes("  c1 [composition] $(error) 1"));
  assert.ok(lines.some((l) => /^ {4}a \[part\] \(\+1 below\) \$\(error\) 1 · run render; request Ask \(ask-thing -> ask-thing-result\); run each-ray$/.test(l)), text);
  assert.ok(lines.some((l) => /^ {4}c \[part\] \(\+1 below\)/.test(l)), "depth 2: the nested composition of c is left out");
  assert.ok(lines.some((l) => /p2 \[requires\]/.test(l)));
  assert.equal(formatJobsTree(tree("p1", 4)).includes("(already above)"), true);
});

test("place: several runs of one request (a retry) are one job with the newest run's state, the earlier runs kept as its history (kton-review on #561)", () => {
  const at = (rs: RunRow[]) => placeRuns(T, rs, [req("sha256:q1")]).byNode.get("p1/c1/a") ?? [];
  // their input: a failed run and a running one of the same claim
  const jobs = at([reqRun("r1", "failed", "sha256:q1", { start: "2026-12-09T10:00:00Z" }), reqRun("r2", "running", "sha256:q1", { start: "2026-12-09T10:05:00Z" })]);
  assert.deepEqual(jobs.map((j) => [j.id, j.state, j.run?.id]), [["sha256:q1", "running", "r2"]]);
  assert.deepEqual(jobs[0]?.history?.map((r) => r.id), ["r1"]);
  assert.equal(badgeOf(T, placeRuns(T, [reqRun("r1", "failed", "sha256:q1", { start: "2026-12-09T10:00:00Z" }), reqRun("r2", "running", "sha256:q1", { start: "2026-12-09T10:05:00Z" })], [req("sha256:q1")]).byNode)?.state, "running", "the retry runs: no failed badge");
  // the other way round: the newest failed
  assert.equal(at([reqRun("r1", "running", "sha256:q1", { start: "2026-12-09T10:00:00Z" }), reqRun("r2", "failed", "sha256:q1", { start: "2026-12-09T10:05:00Z" })])[0]?.state, "failed");
  // with equal start times the list order decides (run/list is newest first)
  const noStart = at([reqRun("r2", "running", "sha256:q1"), reqRun("r1", "failed", "sha256:q1"), reqRun("r0", "succeeded", "sha256:q1")]);
  assert.deepEqual([noStart[0]?.run?.id, noStart[0]?.history?.map((r) => r.id)], ["r2", ["r1", "r0"]]);
  assert.equal(at([reqRun("r1", "failed", "sha256:q1")]).length, 1);
  assert.equal(at([reqRun("r1", "failed", "sha256:q1")])[0]?.history, undefined, "one run: no history");
  // a run in a state this shell does not know is not a retry
  assert.deepEqual(at([reqRun("r1", "running", "sha256:q1"), reqRun("r9", "weird", "sha256:q1")]).map((j) => j.run?.id), ["r1"]);
});

test("request acts: an answer template of ANOTHER package answers a request template (p1's ask-two, p2's ask-two-result); with no answer template anywhere the act counts only when it declares the optional origin field", () => {
  const z = find(tree("p1/c3", 3), "p1/c3/z") as JobNode;
  assert.deepEqual(z.acts.map((a) => [a.label, a.kind, a.template, a.answers]), [
    ["Ask two", "request", "ask-two", "ask-two-result"],
    ["With origin", "request", "orig-ask", undefined],
  ], "the bare template (no answer anywhere, no origin field) is no request");
  const text = formatJobsTree(tree("p1/c3", 3));
  assert.match(text, /request Ask two \(ask-two -> ask-two-result\); request With origin \(orig-ask, no answer template\)/);
  // the answer template is found whichever package holds it: take it away and the request is no request any more
  const without = jobsFixture();
  delete (without.packages["p2"] as { templates: Record<string, unknown> }).templates["ask-two-result"];
  const t2 = jobsTree(without, "p1/c3", 3) as JobNode;
  assert.deepEqual((find(t2, "p1/c3/z") as JobNode).acts.map((a) => a.label), ["With origin"]);
});

test("a control declares its template as {say: {template}} (the Control format): its act is a request like one that declares {template}", async () => {
  const { jobsFixture } = await import("./jobs-fixture.js");
  const f = jobsFixture();
  const p1 = f.packages["p1"] as unknown as { controls: Record<string, { decl: unknown }> };
  p1.controls["ask-control"] = { decl: { kind: "record", say: { template: "ask-thing" } } };
  const tree = jobsTree(f as never, "p1/c1/a", 1);
  assert.ok(!("why" in tree));
  const acts = ("why" in tree ? [] : tree.acts).filter((a) => a.kind === "request").map((a) => `${a.label}:${a.template}->${a.answers ?? ""}`);
  assert.ok(acts.includes("Ask:ask-thing->ask-thing-result"), String(acts));
});

test("the list form {say: {templates: [...]}}: the first listed template that another template answers is the request act's", async () => {
  const { jobsFixture } = await import("./jobs-fixture.js");
  const f = jobsFixture();
  const p1 = f.packages["p1"] as unknown as { controls: Record<string, { decl: unknown }> };
  p1.controls["ask-control"] = { decl: { kind: "record", say: { templates: ["decides", "ask-thing"] } } };
  const tree = jobsTree(f as never, "p1/c1/a", 1);
  const acts = ("why" in tree ? [] : tree.acts).filter((a) => a.act === "ask-control");
  assert.equal(acts.length, 1, "one act for the control");
  assert.equal(acts[0]?.template, "ask-thing", "decides is answered by nothing: the listed template another answers");
  assert.equal(acts[0]?.answers, "ask-thing-result");
  // no listed template is answered or carries origin: no request act
  p1.controls["ask-control"] = { decl: { kind: "record", say: { templates: ["decides", "ask-two-nothing"] } } };
  const none = jobsTree(f as never, "p1/c1/a", 1);
  assert.ok(!("why" in none) && !none.acts.some((a) => a.act === "ask-control"));
});
