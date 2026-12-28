// The change events over cockpit serve --stdio (SPEC §12.5) against the stand-in server (test/fixtures/fake-serve.mjs).
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { StdioTransport, type StdioOptions } from "../src/transport/stdio.js";
import type { EventsListener } from "../src/transport/port.js";
import type { IndexMoved } from "../src/events.js";

const FAKE = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
function transport(env: Record<string, string>, events?: StdioOptions["events"]) {
  chmodSync(FAKE, 0o755);
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-ev-"));
  const log = join(dir, "log.jsonl");
  const t = new StdioTransport({ executable: FAKE, cwd: dir, env: { FAKE_SERVE_LOG: log, ...env }, timeoutMs: 5000, ...(events !== undefined ? { events } : {}) });
  const inits = () => (existsSync(log) ? readFileSync(log, "utf8").trim().split("\n").filter(Boolean).map((l) => JSON.parse(l) as { method: string; params?: Record<string, unknown> }) : []).filter((m) => m.method === "initialize");
  return { t, inits, dir };
}
/** a listener that keeps what it heard and lets a test wait for the n-th event, no sleeping */
function listener() {
  const heard: IndexMoved[] = [];
  const states: boolean[] = [];
  const waiting: Array<{ n: number; go: () => void }> = [];
  const l: EventsListener = {
    moved: (e) => {
      heard.push(e);
      for (const w of waiting.filter((x) => heard.length >= x.n)) w.go();
    },
    state: (s) => states.push(s),
  };
  const events = (n: number) => (heard.length >= n ? Promise.resolve() : new Promise<void>((go) => waiting.push({ n, go })));
  return { l, heard, states, events };
}
const MOVED = [
  { slot: "s1", key: "k1", graphs: ["urn:kton:view:s1:rest"], removed: [], scopes: [{ seed: "x", label: "study", graph: "urn:kton:view:s1:scope:aa" }] },
  { slot: "s1", said: true, ids: [], claims: [], cursor: "c" },
  { slot: "s1", key: "k2", all: true, scopes: [] },
];

test("events: initialize asks for them (events: true); indexMoved reaches the listener; any other notification is ignored", async () => {
  const { t, inits } = transport({ FAKE_SERVE_EVENTS: JSON.stringify(MOVED) }, true);
  const h = listener();
  try {
    assert.equal(await t.events(h.l), true);
    assert.deepEqual(h.states, [true]);
    assert.equal(inits()[0]?.params?.["events"], true);
    await h.events(2);
    assert.deepEqual(h.heard.map((e) => e.key), ["k1", "k2"], "events/said is not an indexMoved");
    assert.deepEqual(h.heard[0]?.graphs, ["urn:kton:view:s1:rest"]);
    assert.equal(h.heard[1]?.all, true);
    assert.equal(h.heard[1]?.graphs, undefined);
    // requests go on as before beside the events
    assert.ok((await t.templates()).ok);
  } finally {
    t.dispose();
  }
});

test("events: a listener that comes after a request started the connection hears no state, but events() answers true", async () => {
  const { t, inits } = transport({ FAKE_SERVE_EVENTS: JSON.stringify([]) }, true);
  const h = listener();
  try {
    assert.ok((await t.templates()).ok);
    assert.equal(await t.events(h.l), true);
    assert.deepEqual(h.states, []);
    assert.equal(inits().length, 1, "one connection");
  } finally {
    t.dispose();
  }
});

test("events: an interval is asked as {intervalMs}, never under 500 ms", async () => {
  const { t, inits } = transport({}, { intervalMs: 100 });
  try {
    await t.events(listener().l);
    assert.deepEqual(inits()[0]?.params?.["events"], { intervalMs: 500 });
  } finally {
    t.dispose();
  }
  const b = transport({}, { intervalMs: 3000 });
  try {
    await b.t.events(listener().l);
    assert.deepEqual(b.inits()[0]?.params?.["events"], { intervalMs: 3000 });
  } finally {
    b.t.dispose();
  }
});

test("events: without the option initialize is what it was, and the window polls (events() is false, nothing is delivered)", async () => {
  const { t, inits, dir } = transport({ FAKE_SERVE_EVENTS: JSON.stringify(MOVED) });
  const h = listener();
  try {
    assert.equal(await t.events(h.l), false);
    assert.deepEqual(inits()[0]?.params, { root: dir, requestTimeoutMs: 5000 });
    assert.deepEqual(h.states, []);
    assert.deepEqual(h.heard, []);
  } finally {
    t.dispose();
  }
});

test("events: a cockpit that refuses the events field is asked again without it: no events, requests work, the window polls", async () => {
  const { t, inits } = transport({ FAKE_SERVE_NO_EVENTS: "1" }, true);
  const h = listener();
  try {
    assert.equal(await t.events(h.l), false);
    const i = inits();
    assert.equal(i.length, 2);
    assert.equal(i[0]?.params?.["events"], true);
    assert.equal("events" in (i[1]?.params ?? {}), false);
    assert.deepEqual(h.states, []);
    assert.ok((await t.templates()).ok);
    assert.equal(inits().length, 2, "no third try");
  } finally {
    t.dispose();
  }
});

test("events: the connection ending is state(false); the next request starts one again with events and says state(true)", async () => {
  const { t, inits } = transport({}, true);
  const h = listener();
  try {
    assert.equal(await t.events(h.l), true);
    await assert.rejects(t.ask({ query: "sparql", name: "die", format: "sparql-results+json" }));
    assert.deepEqual(h.states, [true, false]);
    assert.ok((await t.templates()).ok);
    assert.deepEqual(h.states, [true, false, true]);
    assert.equal(inits().length, 2);
    assert.equal(inits()[1]?.params?.["events"], true);
  } finally {
    t.dispose();
  }
});

test("events: a connection dropped by the window (its stream cannot be trusted) is state(false) at once; the next request initializes with events again and says state(true)", async () => {
  const { t, inits } = transport({}, true);
  const h = listener();
  try {
    assert.equal(await t.events(h.l), true);
    // an answer that is no protocol (a header without Content-Length): the window drops the process
    await assert.rejects(t.ask({ query: "sparql", name: "noheader", format: "sparql-results+json" }));
    assert.deepEqual(h.states, [true, false], "no connection, no events: the window polls");
    assert.ok((await t.templates()).ok);
    assert.deepEqual(h.states, [true, false, true]);
    const i = inits();
    assert.equal(i.length, 2);
    assert.equal(i[1]?.params?.["events"], true, "every connection asks for events again");
  } finally {
    t.dispose();
  }
});

test("events: events/sourcePulled reaches the listener's pulled with the source, the count, the head and the cursor; a listener without pulled ignores it", async () => {
  const PULLED = [{ pulled: true, source: "peer", newIds: 2, head: "abc123", cursor: "c9" }, { slot: "s1", key: "k1", all: true, scopes: [] }];
  const { t } = transport({ FAKE_SERVE_EVENTS: JSON.stringify(PULLED) }, true);
  const h = listener();
  const got: unknown[] = [];
  try {
    assert.equal(await t.events({ ...h.l, pulled: (ev) => got.push(ev) }), true);
    await h.events(1);
    assert.deepEqual(got, [{ source: "peer", newIds: 2, head: "abc123", cursor: "c9" }]);
  } finally {
    t.dispose();
  }
});

test("session/wakes over stdio: the wakes with a session and a state; an entry without them is left out", async () => {
  const { t } = transport({}, true);
  try {
    const out = await t.sessionWakes();
    assert.ok(out.ok);
    assert.deepEqual(out.value.map((w) => [w.wake, w.session, w.state]), [["w1", "alpha", "delivered"], ["w2", "beta", "kept"]]);
  } finally {
    t.dispose();
  }
});

test("events: events/sourcePullFailed reaches the listener's pullFailed with the source, the error and the time", async () => {
  const FAILED = [{ pullFailed: true, source: "peer", error: "boom", at: "2026-12-08T13:59:00Z" }, { slot: "s1", key: "k1", all: true, scopes: [] }];
  const { t } = transport({ FAKE_SERVE_EVENTS: JSON.stringify(FAILED) }, true);
  const h = listener();
  const got: unknown[] = [];
  try {
    assert.equal(await t.events({ ...h.l, pullFailed: (ev) => got.push(ev) }), true);
    await h.events(1);
    assert.deepEqual(got, [{ source: "peer", error: "boom", at: "2026-12-08T13:59:00Z" }]);
  } finally {
    t.dispose();
  }
});

test("pullMs: asked inside events (at least 10 s) and serve pulling is known only from a cockpit that lists federation.pull; a cockpit that refuses the field is asked again with the events alone", async () => {
  const a = transport({ FAKE_SERVE_FEATURES: "runs,federation.pull" }, { pullMs: 3000 });
  try {
    await a.t.events(listener().l);
    assert.deepEqual(a.inits()[0]?.params?.["events"], { pullMs: 10_000 }, "never under 10 s");
    assert.equal(await a.t.federationServed(), true);
  } finally {
    a.t.dispose();
  }
  const b = transport({ FAKE_SERVE_FEATURES: "runs,federation.pull" }, { intervalMs: 2000, pullMs: 60_000 });
  try {
    await b.t.events(listener().l);
    assert.deepEqual(b.inits()[0]?.params?.["events"], { intervalMs: 2000, pullMs: 60_000 });
  } finally {
    b.t.dispose();
  }
  // asked for but the cockpit lists no federation.pull: serve does not pull for us
  const c = transport({ FAKE_SERVE_FEATURES: "runs" }, { pullMs: 60_000 });
  try {
    await c.t.events(listener().l);
    assert.equal(await c.t.federationServed(), false);
  } finally {
    c.t.dispose();
  }
  // an older cockpit refuses pullMs: initialize is asked again with events: true, the events work, serve does not pull
  const d = transport({ FAKE_SERVE_NO_PULLMS: "1" }, { pullMs: 60_000 });
  try {
    assert.equal(await d.t.events(listener().l), true);
    const i = d.inits();
    assert.equal(i.length, 2);
    assert.deepEqual(i[0]?.params?.["events"], { pullMs: 60_000 });
    assert.equal(i[1]?.params?.["events"], true);
    assert.equal(await d.t.federationServed(), false);
  } finally {
    d.t.dispose();
  }
  // events without pullMs (the setting at 0): nothing about pulls is asked
  const e = transport({ FAKE_SERVE_FEATURES: "federation.pull" }, true);
  try {
    await e.t.events(listener().l);
    assert.equal(e.inits()[0]?.params?.["events"], true);
    assert.equal(await e.t.federationServed(), false);
  } finally {
    e.t.dispose();
  }
});
