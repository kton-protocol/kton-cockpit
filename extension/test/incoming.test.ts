// Incoming claims (transport step 2): the feed from a cursor, what the window saw, and the join with listen-ran.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Incoming, CHUNK, KEEP, detailQuery, ranQuery } from "../src/incoming.js";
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
      return { ok: true as const, value: { query: "sparql", ref: "", raw: "", sparql: { rows: (req.sparql ?? "").includes("SELECT ?c ?pred") ? detail : ran } } };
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

test("rows: one detail ask and one listen-ran ask for the batch (one chunk); the title, 'no listener', and an unreadable claim is not listed", async () => {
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
  assert.ok(ranQuery([]).includes("/listen-ran") && detailQuery([]).includes("LIMIT"));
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

test("the arrived ids are named in the query, validated as 64 hex: a claim made long ago that arrives now is asked for and listed; a non-hex id never reaches the text", async () => {
  const f = fake([{ records: [], cursor: "c0" }, { records: [{ kind: "claim", id: id("1"), registry: "peer" }, { kind: "claim", id: "sha256:zz\" } } INJECT {", registry: "peer" }, { kind: "claim", id: "sha256:abc", registry: "peer" }, { kind: "claim", id: `https://kton.dev/o/${"2".repeat(64)}`, registry: "peer" }], cursor: "c1" }],
    [{ c: iri("1"), tpl: "https://example.org/v/note", from: "alice", when: "2019-01-01T00:00:00Z" }, { c: iri("2"), tpl: "https://example.org/v/note", from: "bob", when: "2018-05-05T00:00:00Z" }], []);
  const inc = new Incoming(f.t);
  await inc.refresh();
  await inc.refresh();
  const rows = await inc.rows();
  assert.deepEqual(rows.map((r) => r.title).sort(), ["Note by alice", "Note by bob"], "claims made years ago are listed: the ask names them, it does not read the newest");
  const sparql = f.asked.filter((a) => a.query === "sparql").map((a) => a.sparql ?? "");
  assert.equal(sparql.length, 2);
  for (const q of sparql) {
    assert.ok(q.includes(`<${iri("1")}>`) && q.includes(`<${iri("2")}>`), "the validated ids are in the VALUES block");
    assert.ok(!/INJECT|zz|sha256:abc|<https:\/\/kton\.dev\/o\/abc>/.test(q), "an id that is not 64 hex is never put into the query text");
    assert.equal((q.match(/<https:\/\/kton\.dev\/o\/[^>]*>/g) ?? []).every((x) => /^<https:\/\/kton\.dev\/o\/[0-9a-f]{64}>$/.test(x)), true);
  }
});

test("the ids are asked in chunks of CHUNK: two asks per chunk, each naming at most CHUNK claims", async () => {
  const n = CHUNK * 2 + 5;
  const ids = Array.from({ length: n }, (_, i) => `sha256:${i.toString(16).padStart(64, "0")}`);
  const f = fake([{ records: [], cursor: "c0" }, { records: ids.map((x) => ({ kind: "claim", id: x, registry: "peer" })), cursor: "c1" }], ids.map((x) => ({ c: `https://kton.dev/o/${x.slice(7)}`, tpl: "https://example.org/v/note", from: "x" })), []);
  const inc = new Incoming(f.t);
  await inc.refresh();
  await inc.refresh();
  const rows = await inc.rows();
  const asks = f.asked.filter((a) => a.query === "sparql");
  assert.equal(asks.length, 6, "three chunks, a detail and a listen-ran ask each");
  assert.deepEqual([...new Set(asks.map((a) => (a.sparql ?? "").match(/<https:\/\/kton\.dev\/o\//g)?.length))].sort((x, y) => (x ?? 0) - (y ?? 0)), [5, CHUNK]);
  assert.equal(rows.length, Math.min(n, KEEP), "every readable claim is listed (the log keeps the newest KEEP)");
});

const claimsOf = (prefix: string, n: number, registry = "peer") => Array.from({ length: n }, (_, i) => ({ kind: "claim", id: `sha256:${prefix.repeat(60)}${i.toString(16).padStart(4, "0")}`, registry }));

test("the baseline pages until the feed says there is no more: a feed longer than the old cap of 50 pages is all baseline, none of it listed, and a later arrival is", async () => {
  const pages = Array.from({ length: 60 }, (_, i) => ({ records: claimsOf("a", 2), cursor: `c${i}`, more: i < 59 }));
  const f = fake([...pages, { records: [{ kind: "claim", id: id("9"), registry: "peer" }], cursor: "late" }], [{ c: iri("9"), tpl: "https://example.org/v/note", from: "x" }], []);
  const inc = new Incoming(f.t);
  await inc.refresh();
  assert.equal(f.asked.filter((a) => a.query === "feed").length, 60, "every page of the baseline was taken in one read");
  assert.equal(inc.entries.length, 0, "nothing of it is listed as incoming");
  assert.equal(f.asked.filter((a) => a.query === "feed").at(-1)?.cursor, "c58", "each page was asked from the one before");
  await inc.refresh();
  assert.deepEqual(inc.entries.map((e) => e.id), [id("9")], "a later real arrival is listed");
});

test("a safety cap that stops a baseline keeps it open: the next reads go on from the cursor and still list none of the old claims", async () => {
  const logs: string[] = [];
  const pages = [...Array.from({ length: 7 }, (_, i) => ({ records: claimsOf("b", 2), cursor: `c${i}`, more: i < 6 })), { records: [{ kind: "claim", id: id("8"), registry: "peer" }], cursor: "late" }];
  const f = fake(pages, [], []);
  const inc = new Incoming(f.t, () => 5, (l) => logs.push(l));
  inc.maxPages = 3;
  await inc.refresh();
  assert.equal(inc.entries.length, 0);
  assert.ok(logs.some((l) => /baseline stopped after 3 pages/.test(l)), "the cap says so");
  await inc.refresh();
  assert.equal(inc.entries.length, 0, "the second read is baseline too");
  await inc.refresh();
  assert.equal(inc.entries.length, 0, "the last page of the old feed is baseline too: nothing old is listed");
  assert.deepEqual(f.asked.filter((a) => a.query === "feed").map((a) => a.cursor), [undefined, "c0", "c1", "c2", "c3", "c4", "c5"], "each read went on from where the last stopped");
  await inc.refresh();
  assert.deepEqual(inc.entries.map((e) => e.id), [id("8")], "only the arrival after the baseline is listed");
});

test("a read that fails in the baseline keeps its progress and stays baseline", async () => {
  let n = 0;
  const asked: Array<string | undefined> = [];
  const t = {
    ask: async (req: { query: string; cursor?: string }) => {
      asked.push(req.cursor);
      n++;
      if (n === 3) return { ok: false as const, refusal: { code: "x", reason: "feed unavailable" } };
      if (n < 3) return { ok: true as const, value: { query: "feed", ref: "", raw: "", feed: { records: claimsOf("c", 1), cursor: `c${n}`, more: true } } };
      return { ok: true as const, value: { query: "feed", ref: "", raw: "", feed: { records: n === 4 ? claimsOf("d", 1) : [], cursor: `c${n}`, more: false } } };
    },
  } as unknown as Transport;
  const inc = new Incoming(t, () => 1, () => undefined);
  await inc.refresh();
  assert.equal(inc.entries.length, 0);
  await inc.refresh();
  assert.deepEqual(asked, [undefined, "c1", "c2", "c2"], "the second read goes on from where the failed one got to, not from the beginning");
  assert.equal(inc.entries.length, 0, "and it is baseline: the claims of the rest of the old feed are not listed");
});

// kton-cockpit #608: an `ask feed` past an unreadable source exits 0 and names it in `unreadSources`; each page hands them on, with whether it read
// the sources now (a page from a kept index did not), and only source.unreadable rows
test("a feed page's unread sources are handed on (only source.unreadable), with whether the page read the sources now", async () => {
  const answers = [
    { feed: { records: [], cursor: "c0" }, unreadSources: [{ name: "peer", code: "source.unreadable", reason: "no such directory" }, { name: "x", code: "other" }] },
    { feed: { records: [], cursor: "c1" }, index: { kept: true }, unreadSources: [{ name: "peer", code: "source.unreadable", reason: "no such directory" }] },
    { feed: { records: [], cursor: "c2" } },
  ];
  let at = 0;
  const t = { ask: async () => ({ ok: true as const, value: { query: "feed", ref: "", raw: "", ...answers[Math.min(at++, answers.length - 1)] } }) } as unknown as Transport;
  const seen: Array<[string[], boolean]> = [];
  const inc = new Incoming(t, Date.now, () => undefined, (list, read) => void seen.push([list.map((u) => `${u.name}: ${u.reason}`), read]));
  await inc.refresh();
  await inc.refresh();
  await inc.refresh();
  assert.deepEqual(seen, [[["peer: no such directory"], true], [["peer: no such directory"], false], [[], true]]);
});

// the area wires it: a feed page's unread source is a problem of the window (D15), cleared by a page that read every source
test("in the area, a source the feed went past is a window problem, and a later full page clears it", async () => {
  const { join } = await import("node:path");
  const { PackagesArea } = await import("../src/composition/area.js");
  const { Problems } = await import("../src/problems.js");
  const { loadBuiltin } = await import("../src/packages/vendored.js");
  const answers = [{ feed: { records: [], cursor: "c0" }, unreadSources: [{ name: "peer", code: "source.unreadable", reason: "no such directory" }] }, { feed: { records: [], cursor: "c1" } }];
  let at = 0;
  const t = { ask: async () => ({ ok: true as const, value: { query: "feed", ref: "", raw: "", ...answers[Math.min(at++, answers.length - 1)] } }) } as unknown as Transport;
  const logs: string[] = [];
  const ui = { log: (l: string) => void logs.push(l), showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [] } as never;
  const area = new PackagesArea(t, ui, { act: async () => "signed", open: async () => "opened", identityName: () => "qa" } as never, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  area.problems = new Problems();
  await area.incoming.refresh();
  assert.match(area.problems.visible().find((p) => p.key === "unread:peer")?.message ?? "", /Source peer couldn't be read: no such directory/);
  assert.ok(logs.some((l) => /source peer can't be read: no such directory/.test(l)), "said once in the log");
  await area.incoming.refresh();
  assert.equal(area.problems.visible().find((p) => p.key === "unread:peer"), undefined, "a page that read every source clears it");
});
