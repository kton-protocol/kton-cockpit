// The window's one ask queue (against a flood of parallel asks): at most 2 reads in flight, a cold
// index awaited by one ask, writes mark it cold and are not queued; polls back off; a re-ask shares a running one.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { AskGate, gated, MAX_IN_FLIGHT, READS, WRITES } from "../src/transport/gate.js";
import { MAX_BACKOFF_MS, nextDelay } from "../src/poll.js";
import type { Transport } from "../src/transport/port.js";

const tick = () => new Promise((r) => setTimeout(r, 5));
function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((a, b) => ((resolve = a), (reject = b)));
  return { promise, resolve, reject };
}

test("gate: cold, one ask runs alone and the others wait for it; warm, at most 2 at a time, first come first served", async () => {
  const g = new AskGate();
  assert.equal(MAX_IN_FLIGHT, 2);
  let running = 0, peak = 0;
  const order: number[] = [];
  const gates = Array.from({ length: 8 }, () => deferred<void>());
  const all = gates.map((d, i) => g.run(async () => { running++; peak = Math.max(peak, running); order.push(i); await d.promise; running--; return i; }));
  await tick();
  assert.equal(running, 1, "cold: the first ask alone");
  assert.equal(g.queued, 7);
  gates[0]?.resolve();
  await tick();
  assert.equal(g.isCold, false, "the first answer warms it");
  assert.equal(running, 2, "warm: two at a time");
  for (const d of gates.slice(1)) { d.resolve(); await tick(); }
  assert.deepEqual(await Promise.all(all), [0, 1, 2, 3, 4, 5, 6, 7]);
  assert.deepEqual(order, [0, 1, 2, 3, 4, 5, 6, 7], "in order of asking");
  assert.equal(peak, 2);
  assert.equal(g.peak, 2);
});

test("gate: a failed ask leaves it cold (the next runs alone); a write passes the queue and marks it cold", async () => {
  const g = new AskGate();
  await assert.rejects(g.run(async () => { throw new Error("index not built"); }));
  assert.equal(g.isCold, true);
  await g.run(async () => 1);
  assert.equal(g.isCold, false);
  const slow = deferred<unknown>();
  let says = 0, asks = 0;
  const t = { ask: () => { asks++; return slow.promise; }, say: async () => { says++; return { ok: true }; } } as unknown as Transport;
  const w = gated(t, g);
  const a1 = w.ask({} as never), a2 = w.ask({} as never), a3 = w.ask({} as never);
  await tick();
  assert.equal(asks, 2, "two reads in flight, the third waits");
  await w.say({} as never);
  assert.equal(says, 1, "the say did not wait behind the reads");
  assert.equal(g.isCold, true, "a write marks the index cold");
  slow.resolve({ ok: true });
  await Promise.all([a1, a2, a3]);
  assert.equal(asks, 3);
});

test("poll backoff: the interval while quick; x2 per slow run up to 5 min; back to the interval when quick again", () => {
  assert.equal(nextDelay(30_000, 30_000, 2_000), 30_000);
  assert.equal(nextDelay(30_000, 30_000, 40_000), 60_000);
  assert.equal(nextDelay(30_000, 60_000, 70_000), 120_000);
  assert.equal(nextDelay(30_000, 240_000, 250_000), MAX_BACKOFF_MS);
  assert.equal(nextDelay(30_000, MAX_BACKOFF_MS, 400_000), MAX_BACKOFF_MS);
  assert.equal(nextDelay(30_000, MAX_BACKOFF_MS, 1_000), 30_000);
});

test("requests block: no poll while hidden (no layout box, page hidden, gone); its delay backs off the same way", async () => {
  const m = await import(pathToFileURL(join(process.cwd(), "media", "workbench", "viewers", "requests", "requests.js")).href);
  assert.equal(m.hidden({ isConnected: false }), true);
  assert.equal(m.hidden({ isConnected: true, getClientRects: () => [] }), true, "a hidden tab or collapsed part");
  assert.equal(m.hidden({ isConnected: true, getClientRects: () => [{}] }), false);
  assert.equal(m.pollDelay(10_000, 0, 3_000), 10_000);
  assert.equal(m.pollDelay(10_000, 10_000, 12_000), 20_000);
  assert.equal(m.pollDelay(10_000, 200_000, 250_000), 300_000);
});

test("gate: a newer ask of the same key drops the older one still waiting; one running is not touched", async () => {
  const g = new AskGate();
  await g.run(async () => 0); // warm
  const hold = [deferred<void>(), deferred<void>()];
  const r1 = g.run(async () => { await hold[0]?.promise; return "a"; }, "x");
  const r2 = g.run(async () => { await hold[1]?.promise; return "b"; }, "y");
  const w1 = g.run(async () => "item 1", "q");
  const w2 = g.run(async () => "item 2", "q");
  const w3 = g.run(async () => "item 3", "q");
  await assert.rejects(w1, /superseded/);
  await assert.rejects(w2, /superseded/);
  hold[0]?.resolve();
  hold[1]?.resolve();
  assert.deepEqual(await Promise.all([r1, r2, w3]), ["a", "b", "item 3"], "the running ones finish; only the last of q runs");
});

test("gated: every method of Transport is a read through the queue or a write that marks it cold; none bypasses the queue", async () => {
  // a Record over keyof Transport: a method added to Transport later does not compile here until it is listed
  const methods: Record<keyof Transport, true> = { sessionOpenAvailable: true, sessionAttachAvailable: true, sessionMachinesAvailable: true, sessionOpenRequestAvailable: true, sessionOpenRequest: true, sessionOpenRequestClaim: true, sessionTakeRefreshAvailable: true, sessionTakeRefresh: true, sessionTake: true, sessionOpen: true, sessionHandover: true, sessionRelease: true, federationPull: true, federationServed: true, runsAvailable: true, runsInBackground: true, runList: true, runStatus: true, ask: true, say: true, sayBatch: true, publish: true, workflowRun: true, install: true, templates: true, list: true, doctor: true, version: true, uiList: true, uiCat: true, uiCatMany: true, graph: true, federationList: true, sessionWakes: true, sessionTree: true, trustList: true, configGet: true, indexStatus: true, indexRegistries: true, identity: true };
  // and at the type level: no key of Transport is outside READS and WRITES
  type Gated = (typeof READS)[number] | (typeof WRITES)[number];
  const none: [Exclude<keyof Transport, Gated>] extends [never] ? true : false = true;
  assert.equal(none, true);
  const reads = new Set<string>(READS), writes = new Set<string>(WRITES);
  for (const m of Object.keys(methods)) assert.ok(reads.has(m) !== writes.has(m), `${m} is in exactly one of READS and WRITES`);
  assert.deepEqual([...reads, ...writes].sort(), Object.keys(methods).sort(), "READS and WRITES name no method Transport does not have");
  // and gated() wraps each one
  const calls: string[] = [];
  const t = Object.fromEntries(Object.keys(methods).map((m) => [m, async () => (calls.push(m), { ok: true })])) as unknown as Transport;
  const w = gated(t, new AskGate()) as unknown as Record<string, (...a: unknown[]) => Promise<unknown>>;
  for (const m of Object.keys(methods)) await w[m]?.({});
  assert.deepEqual(calls.sort(), Object.keys(methods).sort());
});

test("gate: a read running across a write leaves the index cold; the next read that starts after the write warms it", async () => {
  const g = new AskGate();
  await g.run(async () => 0);
  assert.equal(g.isCold, false);
  const slow = deferred<void>();
  const across = g.run(async () => { await slow.promise; return "old"; });
  await tick();
  g.markCold(); // a write lands while the read runs
  slow.resolve();
  assert.equal(await across, "old");
  assert.equal(g.isCold, true, "the read started before the write: it does not warm the index");
  // while cold, one at a time: the next read runs alone and warms it
  let running = 0, peak = 0;
  const hold = deferred<void>();
  const next = [0, 1].map(() => g.run(async () => { running++; peak = Math.max(peak, running); await hold.promise; running--; }));
  await tick();
  assert.equal(running, 1, "cold: one read alone");
  hold.resolve();
  await Promise.all(next);
  assert.equal(peak, 1);
  assert.equal(g.isCold, false, "a read started after the write warms it");
});

test("gate: a missing cockpit executable and a missing file are failures of their own, not 'index not reachable'; a missing socket is still down", async () => {
  const g = new AskGate();
  await assert.rejects(g.run(async () => { throw new Error("cannot run /opt/none/cockpit: spawn /opt/none/cockpit ENOENT"); }));
  assert.equal(g.state().lastError?.unreachable, undefined, "not unreachable");
  assert.match(g.state().lastError?.message ?? "", /^cockpit not found: /);
  const f = new AskGate();
  const r = await f.run(async () => ({ ok: false as const, refusal: { code: "x", reason: "open views/q.rq: no such file or directory" } }));
  assert.equal(r.ok, false);
  assert.equal(f.state().lastError, undefined, "a refusal about the query's file is the query's, answered by the index");
  await assert.rejects(f.run(async () => { throw new Error("read views/q.rq: no such file or directory"); }));
  assert.equal(f.state().lastError?.unreachable, undefined);
  assert.equal(f.state().lastError?.message, "read views/q.rq: no such file or directory");
  const d = new AskGate();
  await d.run(async () => ({ ok: false as const, refusal: { code: "x", reason: "dial unix /run/x.sock: connect: no such file or directory" } }));
  assert.equal(d.state().lastError?.unreachable, true, "a socket that is gone: down");
});

test("gate: background work (package members) runs with one slot at most, and a view's ask queued meanwhile goes before the rest", async () => {
  const g = new AskGate();
  await g.run(async () => 0); // warm
  const order: string[] = [];
  const hold = Array.from({ length: 3 }, () => deferred<void>());
  const bg = hold.map((d, i) => g.run(async () => { order.push(`m${String(i)}`); await d.promise; }, undefined, true));
  await tick();
  assert.deepEqual(order, ["m0"], "one background batch at a time, the other slot stays free");
  assert.equal(g.pending, 0, "background work is not pending for the views");
  // a view ask takes the free slot at once
  const v1 = g.run(async () => { order.push("v1"); return 1; });
  await v1;
  assert.deepEqual(order, ["m0", "v1"]);
  // two view asks while the batch runs and the slot is taken: they run before the next batch
  const gv = deferred<void>();
  const v2 = g.run(async () => { order.push("v2"); await gv.promise; });
  const v3 = g.run(async () => { order.push("v3"); });
  await tick();
  assert.equal(g.pending > 0, true);
  hold[0]?.resolve();
  await tick();
  assert.deepEqual(order, ["m0", "v1", "v2", "v3", "m1"], "the queued view ask ran before the next member batch");
  gv.resolve();
  hold[1]?.resolve();
  await tick();
  hold[2]?.resolve();
  await Promise.all([v2, v3, ...bg]);
  assert.deepEqual(order.slice(5), ["m2"]);
});

test("gate: an ask with background: true (a marker's kept ask, the lines of an element) runs behind the views' asks and is not one the views wait for", async () => {
  const asked: string[] = [];
  const hold = Array.from({ length: 5 }, () => deferred<void>());
  const inner = { ask: async (req: { query: string }) => { asked.push(req.query); await (hold[asked.length - 1] as { promise: Promise<void> }).promise; return { ok: true, value: { query: req.query, ref: "", raw: "" } }; } } as unknown as Transport;
  const g = new AskGate();
  const t = gated(inner, g);
  await g.run(async () => 0); // warm
  // the background ask takes one slot at most; the views' asks queue as ever
  const b1 = t.ask({ query: "kept", ref: "r" }, { background: true });
  const b2 = t.ask({ query: "kept", ref: "s" }, { background: true });
  await tick();
  assert.deepEqual(asked, ["kept"], "one background ask at a time");
  assert.equal(g.pending, 0, "not pending for the views: the banner never counts it");
  const v1 = t.ask({ query: "about", ref: "a" });
  const v2 = t.ask({ query: "scope", ref: "b" });
  const v3 = t.ask({ query: "uses", ref: "c" });
  await tick();
  assert.deepEqual(asked, ["kept", "about"], "a view ask takes the free slot at once");
  assert.equal(g.queued, 2, "only the views' asks are counted as waiting");
  hold[0]?.resolve();
  hold[1]?.resolve();
  await tick();
  assert.deepEqual(asked.slice(0, 4), ["kept", "about", "scope", "uses"], "the waiting view asks go before the next background ask");
  for (const h of hold) h.resolve();
  await Promise.all([b1, b2, v1, v2, v3]);
  assert.deepEqual(asked.at(-1), "kept");
});

test("gate: with both slots taken, a waiting view ask starts before an offered background ask when a slot frees", async () => {
  const g = new AskGate();
  await g.run(async () => 0); // warm
  const order: string[] = [];
  const d1 = deferred<void>();
  const d2 = deferred<void>();
  const r1 = g.run(async () => { await d1.promise; });
  const r2 = g.run(async () => { await d2.promise; });
  await tick();
  const view = g.run(async () => { order.push("view"); });
  const bg = g.run(async () => { order.push("background"); }, undefined, true);
  await tick();
  assert.deepEqual(order, [], "both slots are taken: neither has started");
  d1.resolve();
  await tick();
  assert.equal(order[0], "view", "the view ask took the slot that freed: it started first");
  d2.resolve();
  await Promise.all([r1, r2, view, bg]);
  assert.deepEqual(order, ["view", "background"], "the background ask after it");
});

test("gate: a background ask is never started while a view ask waits, even in a moment a slot is free (the rule the markers' priority rests on)", async () => {
  const g = new AskGate();
  await g.run(async () => 0); // warm
  // a view ask waiting while a slot is free: the moment between a slot freeing and the queue being drained
  const internals = g as unknown as { inFlight: number; waiting: Array<{ go: () => void; drop: (e: unknown) => void }> };
  internals.inFlight = 1;
  internals.waiting.push({ go: () => undefined, drop: () => undefined });
  let started = false;
  const bg = g.run(async () => { started = true; }, undefined, true);
  await tick();
  assert.equal(started, false, "it waits behind the view ask");
  // the view ask goes: the background ask may now run
  internals.waiting.length = 0;
  internals.inFlight = 0;
  (g as unknown as { release(): void }).release();
  await bg;
  assert.equal(started, true);
});
