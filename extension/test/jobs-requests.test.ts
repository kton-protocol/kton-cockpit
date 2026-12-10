// Request jobs (src/jobs/requests.ts): which claims are read, the join of a request with its answer, the states, junk, and what the person cannot read.
import { test } from "node:test";
import assert from "node:assert/strict";
import { jobsFixture } from "./jobs-fixture.js";
import { answersQuery, joinRequests, requestPredicates, requestsQuery, startedQuery } from "../src/jobs/requests.js";
import { jobsModel, type JobsModel } from "../src/jobs/model.js";
import type { MirrorPackage } from "../src/packages/model.js";

const NOW = Date.parse("2026-12-10T12:00:00Z");
const hex = (c: string) => c.repeat(64);
const iri = (c: string) => `https://kton.dev/o/${hex(c)}`;
const id = (c: string) => `sha256:${hex(c)}`;
const ABOUT = "https://kton.dev/v/about";
const ORIGIN = JSON.stringify({ kind: "act", package: "p1", composition: "c1", part: "a", act: "ask-control", identity: "qa" });

/** The fixture with the vocabulary a request needs: predicates on the request and answer templates. */
function packages(): Record<string, MirrorPackage> {
  const f = jobsFixture().packages;
  const p1 = f["p1"] as unknown as { templates: Record<string, { decl: Record<string, unknown> }> };
  p1.templates["ask-thing"] = { decl: { predicate: "https://example.org/v/askThing", fields: { text: { type: "string" } } } };
  p1.templates["ask-thing-result"] = { decl: { predicate: "https://example.org/v/askThingResult", answers: "ask-thing" } };
  p1.templates["orig-ask"] = { decl: { predicate: "https://example.org/v/origAsk", fields: { origin: { type: "string" } } } };
  p1.templates["decides"] = { decl: { predicate: "https://example.org/v/decides" } };
  return f;
}

test("the predicates to read: the templates another template answers (any package) and those with the field origin; the answer templates; nothing else", () => {
  const p = requestPredicates(packages());
  assert.deepEqual(p.requests, ["https://example.org/v/askThing", "https://example.org/v/origAsk"]);
  assert.deepEqual(p.answers, ["https://example.org/v/askThingResult"]);
  assert.ok(!p.requests.includes("https://example.org/v/decides"), "a plain template is no request");
  // a predicate that is no IRI is never spliced into a query
  const f = packages();
  (f["p1"] as unknown as { templates: Record<string, { decl: Record<string, unknown> }> }).templates["bad"] = { decl: { predicate: "x> } . ?s ?p ?o #", answers: "ask-thing" } };
  assert.ok(requestPredicates(f).answers.every((x) => /^https?:\/\//.test(x)));
});

test("the queries: VALUES of the predicates, the claims the window can read, no splice of anything else", () => {
  const q = requestsQuery(["https://example.org/v/askThing"]);
  assert.match(q, /VALUES \?pred \{ <https:\/\/example\.org\/v\/askThing> \}/);
  assert.match(q, /\?c a nk:Claim ; nk:predicate \?pred/);
  assert.match(answersQuery(["https://example.org/v/askThingResult"]), /STRSTARTS\(STR\(\?r\), "https:\/\/kton\.dev\/o\/"\)/);
});

test("the join: a request with no answer is open; the newest answer that points at it answers it; declined when its outcome says so; a duplicate row (a second scope) is one request", () => {
  const rows = joinRequests(
    [{ c: iri("1"), when: "2026-12-08T10:00:00Z", origin: ORIGIN }, { c: iri("1"), when: "2026-12-08T10:00:00Z", origin: ORIGIN }, { c: iri("2"), when: "2026-12-09T10:00:00Z" }, { c: iri("3"), when: "2026-12-09T11:00:00Z" }],
    [{ a: iri("a"), ap: ABOUT, r: iri("2"), when: "2026-12-09T12:00:00Z", out: "done" }, { a: iri("b"), ap: ABOUT, r: iri("3"), when: "2026-12-09T12:00:00Z", out: "Declined: not now" }, { a: iri("c"), ap: ABOUT, r: iri("3"), when: "2026-12-09T11:30:00Z", out: "done" }],
  );
  assert.equal(rows.length, 3);
  const by = (c: string) => rows.find((r) => r.claim === id(c));
  assert.equal(by("1")?.answered, undefined);
  assert.equal(by("1")?.origin, ORIGIN);
  assert.deepEqual(by("2")?.answered, { claim: id("a"), outcome: "done" });
  assert.equal(by("3")?.declined, true, "the newest answer decides: declined");
  assert.equal(by("3")?.answered?.claim, id("b"));
});

test("the visibility rule: an answer that points at a request the window cannot read is dropped, never shown or counted; junk rows are ignored", () => {
  const rows = joinRequests([{ c: iri("1") }, { c: "not a claim" }, { c: "https://kton.dev/o/abc" }], [{ a: iri("a"), ap: ABOUT, r: iri("9"), out: "done" }, { a: "x", r: iri("1") }, { a: iri("b"), ap: ABOUT, r: "x" }]);
  assert.deepEqual(rows.map((r) => r.claim), [id("1")]);
  assert.equal(rows[0]?.answered, undefined, "an answer to a claim nobody here can read says nothing about the one that is readable");
});

const model = (requests: ReturnType<typeof joinRequests>, runs: object[] = []): JobsModel => {
  const m = jobsModel({ loaded: { packages: packages() } as never, runs: runs as never, requests, options: { root: "p1/c1" }, defaultRoot: "p1/c1", now: NOW, me: "qa", mine: () => true });
  assert.ok(m.ok);
  return m as JobsModel;
};

test("states: waiting for answer with its age (no answer, no run); done once answered; declined; a junk origin is not placed; the node's badge follows", () => {
  const waiting = model(joinRequests([{ c: iri("1"), when: "2026-12-08T12:00:00Z", origin: ORIGIN }], []));
  assert.equal(waiting.jobs.length, 1);
  assert.equal(waiting.jobs[0]?.state, "waiting");
  assert.equal(waiting.jobs[0]?.word, "waiting for answer · 2 d");
  assert.equal(waiting.jobs[0]?.when, "2 d");
  assert.equal(waiting.jobs[0]?.kind, "request");
  assert.deepEqual(waiting.nodes.find((n) => n.name === "a")?.badge, { state: "waiting", word: "waiting for answer", count: 1 });
  assert.equal(waiting.header, "1 waiting for answer");
  const done = model(joinRequests([{ c: iri("1"), when: "2026-12-08T12:00:00Z", origin: ORIGIN }], [{ a: iri("a"), ap: ABOUT, r: iri("1"), out: "done" }]));
  assert.equal(done.jobs[0]?.state, "done");
  assert.equal(done.jobs[0]?.answered, id("a"));
  assert.equal(done.jobs[0]?.request, id("1"));
  const declined = model(joinRequests([{ c: iri("1"), when: "2026-12-08T12:00:00Z", origin: ORIGIN }], [{ a: iri("a"), ap: ABOUT, r: iri("1"), out: "declined" }]));
  assert.equal(declined.jobs[0]?.state, "cancelled");
  assert.equal(declined.jobs[0]?.word, "declined");
  for (const junk of ["not json", "[1,2]", '"x"', "null", JSON.stringify({ kind: "act", package: "nope" }), ""]) {
    const m = model(joinRequests([{ c: iri("1"), origin: junk }], []));
    assert.equal(m.jobs.length, 0, `junk origin ${JSON.stringify(junk)} is not placed`);
  }
});

test("a run whose origin names the request (kind request, claim) is the request's job while it runs, then the answer's state", () => {
  const origin = { kind: "request", claim: id("1"), package: "p1", composition: "c1", part: "a", act: "ask-control" };
  const req = joinRequests([{ c: iri("1"), when: "2026-12-08T12:00:00Z", origin: ORIGIN }], []);
  const running = model(req, [{ id: "run-1", state: "running", origin, start: "2026-12-10T11:59:00Z" }]);
  assert.equal(running.jobs.length, 1, "one job per request");
  assert.equal(running.jobs[0]?.state, "running");
  assert.equal(running.jobs[0]?.runId, "run-1");
  assert.equal(running.jobs[0]?.request, id("1"));
});

const o = (h: string) => `https://kton.dev/o/${h.repeat(64)}`;

test("an answer is joined only to the request it answers, not to one it cites (kton-review F1)", () => {
  const reqs = [{ c: o("1"), when: "2026-12-10T10:00:00Z" }, { c: o("2"), when: "2026-12-10T10:01:00Z" }];
  // the rows the old query returned: the answer's link was not selected, so a cited request looked answered
  const old = joinRequests(reqs, [{ a: o("a"), when: "2026-12-10T10:05:00Z", r: o("2"), out: "ok" }, { a: o("a"), when: "2026-12-10T10:05:00Z", r: o("1"), out: "ok" }]);
  assert.equal(old.find((r) => r.claim === id("1"))?.answered, undefined, "rows with no answering link answer nothing");
  // with the link selected: about and an answers field answer; any other field (cites, replaces, evidence) does not
  const rows = joinRequests(reqs, [
    { a: o("a"), when: "2026-12-10T10:05:00Z", r: o("2"), ap: "https://kton.dev/v/about", out: "ok" },
    { a: o("a"), when: "2026-12-10T10:05:00Z", r: o("1"), ap: "https://kton.dev/v/lab/cites", out: "ok" },
    { a: o("b"), when: "2026-12-10T10:06:00Z", r: o("1"), ap: "https://kton.dev/v/replaces", out: "ok" },
  ]);
  assert.equal(rows.find((r) => r.claim === id("1"))?.answered, undefined, "R1 is only cited");
  assert.equal(rows.find((r) => r.claim === id("2"))?.answered?.claim, id("a"));
  const viaField = joinRequests(reqs, [{ a: o("c"), r: o("1"), ap: "https://kton.dev/v/lab/answers" }]);
  assert.equal(viaField.find((r) => r.claim === id("1"))?.answered?.claim, id("c"), "a field called answers is the link too");
});

test("the answers query selects the link and restricts it to about and answers (pinned)", () => {
  const q = answersQuery(["https://example.org/v/askThingResult"]);
  assert.match(q, /SELECT \?a \?when \?r \?ap \?out/);
  assert.match(q, /FILTER\(\?ap = nk:about \|\| STRENDS\(STR\(\?ap\), "\/answers"\)\)/);
});

const STARTED = "https://example.org/v/askStarted";

test("the rule: a template with a `started` field that answers nothing says a request started; an answer template with a started field does not, nor one without the field", () => {
  const f = packages();
  const p1 = f["p1"] as unknown as { templates: Record<string, { decl: Record<string, unknown> }> };
  p1.templates["ask-started"] = { decl: { predicate: STARTED, fields: { started: { type: "string" }, run: { type: "string" } } } };
  p1.templates["ask-thing-result"] = { decl: { predicate: "https://example.org/v/askThingResult", answers: "ask-thing", fields: { started: { type: "string" } } } };
  p1.templates["plain-note"] = { decl: { predicate: "https://example.org/v/plainNote", fields: { text: { type: "string" } } } };
  const p = requestPredicates(f);
  assert.deepEqual(p.started, [STARTED], "only the one with started and no answers:");
  assert.ok(p.answers.includes("https://example.org/v/askThingResult"), "the answer template stays an answer");
  assert.ok(!p.started.includes("https://example.org/v/askThingResult") && !p.started.includes("https://example.org/v/plainNote"));
});

test("the started query: about a claim, a field started, the signer's label and an optional run", () => {
  const q = startedQuery([STARTED]);
  assert.match(q, /VALUES \?pred \{ <https:\/\/example\.org\/v\/askStarted> \}/);
  assert.match(q, /nk:predicate \?pred ; nk:about \?r/);
  assert.match(q, /STRENDS\(STR\(\?sp\), "\/started"\)/);
  assert.match(q, /STRENDS\(STR\(\?rp\), "\/run"\)/);
});

test("the join of started claims: the newest by started counts, the others are earlier; a started claim about a non-request (or a claim nobody here reads) is ignored", () => {
  const reqs = [{ c: iri("1"), when: "2026-12-08T12:00:00Z", origin: ORIGIN }];
  const rows = joinRequests(reqs, [], [
    { s: iri("a"), r: iri("1"), started: "2026-12-10T09:00:00Z", by: "qa-runner", run: "slug-1" },
    { s: iri("b"), r: iri("1"), started: "2026-12-10T10:30:00Z", by: "qa-runner", run: "slug-2" },
    { s: iri("c"), r: iri("9"), started: "2026-12-10T11:00:00Z" },
    { s: iri("d"), r: "not a claim", started: "x" },
  ]);
  assert.deepEqual(rows[0]?.started, { claim: id("b"), at: "2026-12-10T10:30:00Z", by: "qa-runner", run: "slug-2", earlier: 1 });
  assert.equal(rows.length, 1, "a started claim about a non-request makes no request");
  assert.equal(joinRequests(reqs, [])[0]?.started, undefined);
});

test("states: started and no answer is running since the started time (state word running, the age from started); answered is done or declined as before; the detail has who, when and the slug", () => {
  const reqs = [{ c: iri("1"), when: "2026-12-08T12:00:00Z", origin: ORIGIN }];
  const started = [{ s: iri("a"), r: iri("1"), started: "2026-12-10T10:00:00Z", by: "qa-runner", run: "slug-1" }];
  const running = model(joinRequests(reqs, [], started));
  const j = running.jobs[0];
  assert.equal(j?.state, "running");
  assert.equal(j?.when, "2 h", "aged from started, not from the request");
  assert.equal(j?.answer, "Render · running · since 2 h".replace("Render", j?.target ?? ""));
  assert.equal(j?.start, "2026-12-10T10:00:00Z");
  assert.equal(j?.startedBy, "qa-runner");
  assert.equal(j?.slug, "slug-1");
  assert.deepEqual(running.nodes.find((n) => n.name === "a")?.badge, { state: "running", word: "running", count: 1 });
  const done = model(joinRequests(reqs, [{ a: iri("b"), ap: ABOUT, r: iri("1"), out: "done" }], started));
  assert.equal(done.jobs[0]?.state, "done", "an answer ends it");
  assert.equal(done.jobs[0]?.slug, undefined);
  const declined = model(joinRequests(reqs, [{ a: iri("b"), ap: ABOUT, r: iri("1"), out: "declined" }], started));
  assert.equal(declined.jobs[0]?.state, "cancelled");
  assert.equal(model(joinRequests(reqs, [])).jobs[0]?.state, "waiting", "no started claim: waiting for answer as before");
});

test("a request template that also declares started is no started template (a request about another request must not mark it running)", () => {
  const f = packages();
  const p1 = f["p1"] as unknown as { templates: Record<string, { decl: Record<string, unknown> }> };
  p1.templates["ask-thing"] = { decl: { predicate: "https://example.org/v/askThing", fields: { text: { type: "string" }, started: { type: "string" } } } };
  p1.templates["orig-ask"] = { decl: { predicate: "https://example.org/v/origAsk", fields: { origin: { type: "string" }, started: { type: "string" } } } };
  p1.templates["ask-started"] = { decl: { predicate: STARTED, fields: { started: { type: "string" } } } };
  const p = requestPredicates(f);
  assert.deepEqual(p.started, [STARTED], "ask-thing (answered by another) and orig-ask (origin) are requests, not started claims");
  assert.ok(p.requests.includes("https://example.org/v/askThing") && p.requests.includes("https://example.org/v/origAsk"));
});

import { DEFAULT_STALE_MS, parseStaleAfter } from "../src/jobs/model.js";

test("staleAfter: '90m', '12h', '3d' parse; anything else is ignored and the default (24 h) stands", () => {
  assert.equal(parseStaleAfter("90m"), 90 * 60_000);
  assert.equal(parseStaleAfter("12h"), 12 * 3600_000);
  assert.equal(parseStaleAfter(" 3D "), 3 * 86_400_000);
  for (const bad of ["", "3", "d", "0d", "-1d", "1.5d", "3 days", "3w", "9999d", "1e3d", undefined, null, 3, {}, ["3d"]]) assert.equal(parseStaleAfter(bad), undefined, `${JSON.stringify(bad)} is ignored`);
  assert.equal(DEFAULT_STALE_MS, 24 * 3600_000);
});

const startedRow = (startedAt: string) => joinRequests([{ c: iri("1"), when: "2026-12-01T12:00:00Z", origin: ORIGIN }], [], [{ s: iri("a"), r: iri("1"), started: startedAt, by: "qa-runner" }]);
const modelWith = (requests: ReturnType<typeof joinRequests>, options: Record<string, unknown>): JobsModel => {
  const m = jobsModel({ loaded: { packages: packages() } as never, runs: [], requests, options: { root: "p1/c1", ...options }, defaultRoot: "p1/c1", now: NOW, me: "qa", mine: () => true });
  assert.ok(m.ok);
  return m as JobsModel;
};

test("stale: running with no update past the limit says 'no update for <age>' (24 h by default, the block's staleAfter otherwise), the badge stays running, a started claim within the limit is not stale", () => {
  const fresh = modelWith(startedRow("2026-12-10T10:00:00Z"), {}).jobs[0];
  assert.equal(fresh?.stale, undefined, "2 h old: within 24 h");
  const old = modelWith(startedRow("2026-12-08T12:00:00Z"), {});
  assert.deepEqual(old.jobs[0]?.stale, { for: "2 d" });
  assert.equal(old.jobs[0]?.state, "running");
  assert.equal(old.jobs[0]?.answer.endsWith("· running · no update for 2 d"), true);
  assert.equal(old.jobs[0]?.startedClaim, id("a"));
  assert.deepEqual(old.nodes.find((n) => n.name === "a")?.badge, { state: "running", word: "running", count: 1 }, "the badge stays running");
  assert.equal(modelWith(startedRow("2026-12-08T12:00:00Z"), { staleAfter: "3d" }).jobs[0]?.stale, undefined, "within the block's own limit");
  assert.deepEqual(modelWith(startedRow("2026-12-10T08:00:00Z"), { staleAfter: "3h" }).jobs[0]?.stale, { for: "4 h" });
  assert.deepEqual(modelWith(startedRow("2026-12-08T12:00:00Z"), { staleAfter: "garbage" }).jobs[0]?.stale, { for: "2 d" }, "a bad value is ignored: the default");
  // an answered request is no longer running: nothing is stale
  const answered = joinRequests([{ c: iri("1"), origin: ORIGIN }], [{ a: iri("b"), ap: ABOUT, r: iri("1"), out: "done" }], [{ s: iri("a"), r: iri("1"), started: "2026-12-01T00:00:00Z" }]);
  assert.equal(modelWith(answered, {}).jobs[0]?.stale, undefined);
});
