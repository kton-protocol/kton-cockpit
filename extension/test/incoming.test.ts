// Incoming claims (transport step 2): the feed from a cursor, what the window saw, and the join with listen-ran.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Incoming, DETAIL_QUERY, RAN_QUERY, KEEP } from "../src/incoming.js";
import { parseSourcePulled } from "../src/events.js";
import { archTargetOf } from "../src/arch/reveal.js";
import type { Transport } from "../src/transport/port.js";

const id = (c: string) => `sha256:${c.repeat(64)}`;
const iri = (c: string) => `https://kton.dev/o/${c.repeat(64)}`;

/** A cockpit with a feed of pages and two SPARQL answers; every ask is kept. */
function fake(pages: Array<{ records: Array<{ kind: string; id: string; registry: string }>; cursor: string; more?: boolean; reread?: string[] }>, detail: Array<Record<string, string>>, ran: Array<Record<string, string>>, wakes?: unknown) {
  const wakeAsks: number[] = [];
  const asked: Array<{ query: string; cursor?: string; sparql?: string }> = [];
  let at = 0;
  const t = {
    ask: async (req: { query: string; cursor?: string; sparql?: string }) => {
      asked.push(req);
      if (req.query === "feed") {
        const page = pages[Math.min(at++, pages.length - 1)];
        return { ok: true as const, value: { query: "feed", ref: "", raw: "", feed: page } };
      }
      return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: req.sparql === DETAIL_QUERY ? detail : ran } } };
    },
    ...(wakes === undefined ? {} : { sessionWakes: async () => (wakeAsks.push(1), wakes) }),
  } as unknown as Transport;
  return { t, asked, wakeAsks };
}

test("sourcePulled params: a source is required; the count and head are kept when well formed", () => {
  assert.deepEqual(parseSourcePulled({ source: "peer", newIds: 3, head: "abc", cursor: "c1" }), { source: "peer", newIds: 3, head: "abc", cursor: "c1" });
  assert.deepEqual(parseSourcePulled({ source: "peer", newIds: "x" }), { source: "peer", newIds: 0 });
  assert.equal(parseSourcePulled({ newIds: 1 }), undefined);
  assert.equal(parseSourcePulled(null), undefined);
});

test("the first read fixes the present: nothing that was there is incoming; later reads list what came from a source, never the own registry or a registry read again from its start", async () => {
  let now = 1000;
  const f = fake([
    { records: [{ kind: "claim", id: id("0"), registry: "peer" }], cursor: "c0" },
    { records: [{ kind: "claim", id: id("1"), registry: "peer" }, { kind: "claim", id: id("2"), registry: "own" }, { kind: "foton", id: id("3"), registry: "peer" }, { kind: "claim", id: id("4"), registry: "late" }], cursor: "c1", reread: ["late"] },
    { records: [{ kind: "claim", id: id("1"), registry: "peer" }, { kind: "claim", id: id("5"), registry: "other" }], cursor: "c2" },
  ], [], []);
  const inc = new Incoming(f.t, () => now);
  await inc.refresh();
  assert.equal(inc.entries.length, 0, "the claims already there are not incoming");
  now = 2000;
  await inc.refresh();
  assert.deepEqual(inc.entries, [{ id: id("1"), source: "peer", seenAt: 2000 }]);
  now = 3000;
  await inc.refresh();
  assert.deepEqual([...inc.entries].map((e: { id: string; source: string; seenAt: number }) => [e.id, e.source, e.seenAt]), [[id("5"), "other", 3000], [id("1"), "peer", 2000]], "newest first; the same claim from the same source is kept once");
  assert.deepEqual(f.asked.filter((a) => a.query === "feed").map((a) => a.cursor), [undefined, "c0", "c1"], "each read starts at the last cursor");
});

test("the log keeps at most KEEP entries, newest first", async () => {
  const many = Array.from({ length: KEEP + 20 }, (_, i) => ({ kind: "claim", id: `sha256:${i.toString(16).padStart(64, "0")}`, registry: "peer" }));
  const f = fake([{ records: [], cursor: "c0" }, { records: many, cursor: "c1" }], [], []);
  const inc = new Incoming(f.t);
  await inc.refresh();
  await inc.refresh();
  assert.equal(inc.entries.length, KEEP);
  assert.equal(inc.entries[0]?.id, many[many.length - 1]?.id);
});

test("rows: one detail ask and one listen-ran ask for the whole batch; the title, 'no listener', and an unreadable claim is not listed", async () => {
  const f = fake([{ records: [], cursor: "c0" }, { records: [1, 2, 3, 4].map((n) => ({ kind: "claim", id: id(String(n)), registry: n % 2 ? "peer" : "other" })), cursor: "c1" }], [
    { c: iri("1"), title: "A titled claim", tpl: "https://example.org/v/requests", from: "alice" },
    { c: iri("2"), tpl: "https://example.org/v/done", from: "bob" },
    { c: iri("3"), tpl: "https://example.org/v/note", from: "carol" },
    // the fourth is in no answer: this window cannot read it
  ], [
    { claim: iri("1"), workflow: "check", state: "succeeded", listener: "runner" },
    { claim: iri("1"), workflow: "check", state: "succeeded", listener: "runner" },
    { claim: iri("2"), action: "session.wake", state: "queued", listener: "runner" },
  ]);
  const inc = new Incoming(f.t);
  await inc.refresh();
  await inc.refresh();
  const rows = await inc.rows();
  assert.equal(f.asked.filter((a) => a.query === "sparql").length, 2, "one detail ask and one ran ask, whatever the number of rows");
  assert.deepEqual(rows.map((r) => [r.title, r.source, r.ran]), [
    ["Note by carol", "peer", "no listener"],
    ["Done by bob", "other", "ran runner → session.wake · queued"],
    ["A titled claim", "peer", "ran runner → check · succeeded"],
  ]);
  assert.ok(!rows.some((r) => r.id === id("4")), "an unreadable claim is not listed, nor counted");
  assert.ok(RAN_QUERY.includes("/listen-ran") && DETAIL_QUERY.includes("LIMIT"));
});

test("an architecture target for a claim page names a claim by its 64 hex and nothing else", () => {
  assert.deepEqual(archTargetOf({ uri: `arch:claimpage/${"a".repeat(64)}` }), { kind: "claimpage", name: "a".repeat(64) });
  assert.match(String(archTargetOf({ uri: "arch:claimpage/xyz" })), /not a claim id/);
});

test("line 3: ran <listener> -> woke <session> delivered or kept, the plain ran line without a wake, and no listener; the wakes are asked once for the batch", async () => {
  const mk = (wakes?: unknown) => fake([{ records: [], cursor: "c0" }, { records: [1, 2, 3, 4].map((n) => ({ kind: "claim", id: id(String(n)), registry: "peer" })), cursor: "c1" }], [1, 2, 3, 4].map((n) => ({ c: iri(String(n)), tpl: "https://example.org/v/note", from: "x" })), [
    { claim: iri("1"), action: "session.wake", state: "queued", joined: "w1", listener: "runner" },
    { claim: iri("2"), action: "session.wake", state: "queued", joined: "w2", listener: "runner" },
    { claim: iri("3"), workflow: "check", state: "succeeded", listener: "runner" },
  ], wakes);
  const wakes = { ok: true, value: [{ wake: "w1", session: "alpha", state: "delivered" }, { wake: "w2", session: "beta", state: "kept" }] };
  const f = mk(wakes);
  const inc = new Incoming(f.t);
  await inc.refresh();
  await inc.refresh();
  const by = (rows: Awaited<ReturnType<Incoming["rows"]>>) => Object.fromEntries(rows.map((r) => [r.id.slice(7, 8), r.ran]));
  assert.deepEqual(by(await inc.rows()), {
    "1": "ran runner \u2192 woke alpha \u00b7 delivered",
    "2": "ran runner \u2192 woke beta \u00b7 kept (session not running)",
    "3": "ran runner \u2192 check \u00b7 succeeded",
    "4": "no listener",
  });
  assert.equal(f.wakeAsks.length, 1, "one ask for every wake, whatever the number of rows");
  for (const w of [undefined, { ok: false, refusal: { code: "method.unknown", reason: "unknown method" } }]) {
    const g = mk(w);
    const i2 = new Incoming(g.t);
    await i2.refresh();
    await i2.refresh();
    assert.deepEqual(by(await i2.rows()), { "1": "ran runner \u2192 session.wake \u00b7 queued", "2": "ran runner \u2192 session.wake \u00b7 queued", "3": "ran runner \u2192 check \u00b7 succeeded", "4": "no listener" });
  }
});
