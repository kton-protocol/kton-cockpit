// Host sources: the window config's "sources", the reader (rows, text, columns, timeout, failure), one read at a time
// with ONE follow-up, and the read policy (open, focus, afterAct, refresh, interval only while shown) on a fake clock.
import { test } from "node:test";
import assert from "node:assert/strict";
import { captureCommand, parseHostConfig, type CaptureResult, type HostConfig } from "../src/host-actions.js";
import { frameAnswer, HostSources, parseRows, readsOf, type Clock, type SourceRef } from "../src/host-sources.js";

const ref = (o: Partial<SourceRef> = {}): SourceRef => ({ package: "p", id: "sessions", format: "rows", columns: ["name", "state"], ...o });
const cfg = (...ids: string[]): HostConfig => ({ actions: new Map(), sources: new Map(ids.map((i) => [i, { argv: ["/bin/true"], env: {} }])) });

class FakeClock implements Clock {
  t = 0;
  private n = 0;
  private q = new Map<number, { at: number; fn: () => void }>();
  setTimeout(fn: () => void, ms: number): unknown {
    this.q.set(++this.n, { at: this.t + ms, fn });
    return this.n;
  }
  clearTimeout(h: unknown): void {
    this.q.delete(h as number);
  }
  get pending(): number {
    return this.q.size;
  }
  advance(ms: number): void {
    const end = this.t + ms;
    for (;;) {
      const next = [...this.q].filter(([, v]) => v.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
      if (!next) break;
      this.q.delete(next[0]);
      this.t = next[1].at;
      next[1].fn();
    }
    this.t = end;
  }
}
const tick = () => new Promise<void>((r) => setImmediate(r));

function rig(stdout: () => CaptureResult | Promise<CaptureResult>, config = cfg("p/sessions")) {
  const calls: number[] = [];
  const clock = new FakeClock();
  const logs: string[] = [];
  const s = new HostSources({ config: () => config, capture: async (_c, ms) => (calls.push(ms), stdout()), clock, log: (l) => logs.push(l) });
  return { s, calls, clock, logs };
}

test("the window config maps sources beside actions; a bad entry is left out with a line", () => {
  const r = parseHostConfig(JSON.stringify({ sources: { "p/a": { argv: ["x", "y"], env: { K: "v" } }, "p/b": { argv: [] } }, actions: { "p/go": { argv: ["go"] } } }));
  assert.deepEqual([...(r.config.sources?.keys() ?? [])], ["p/a"]);
  assert.deepEqual([...r.config.actions.keys()], ["p/go"]);
  assert.match(r.log ?? "", /"p\/b" not mapped/);
  assert.equal(parseHostConfig(JSON.stringify({ actions: {} })).config.sources?.size, 0);
  assert.match(parseHostConfig(JSON.stringify({ sources: [] })).log ?? "", /sources must be an object/);
});

test("rows: a JSON array or {rows}; only the declared columns; every cell is a string", () => {
  const cols = ["name", "up", "n", "gone", "meta", "off"];
  const row = { name: "a", up: true, n: 3, gone: null, meta: { x: [1, true] }, off: false, extra: "dropped" };
  for (const text of [JSON.stringify([row]), JSON.stringify({ rows: [row] })]) {
    const r = parseRows(text, cols);
    assert.deepEqual("rows" in r ? r.rows : r, [{ name: "a", up: "true", n: "3", gone: "", meta: '{"x":[1,true]}', off: "false" }]);
  }
  // a missing column is ""
  assert.deepEqual("rows" in parseRows("[{}]", ["a"]) ? (parseRows("[{}]", ["a"]) as { rows: unknown }).rows : null, [{ a: "" }]);
  assert.ok("why" in parseRows("not json", cols));
  assert.ok("why" in parseRows('{"a":1}', cols));
  assert.ok("why" in parseRows("[1]", cols));
});

test("a rows source answers its rows; text answers as is; timeouts are 60 s and 300 s", async () => {
  const a = rig(() => ({ ok: true, stdout: '[{"name":"a","state":"idle","x":1}]' }));
  const r = await a.s.read(ref());
  assert.deepEqual(r, { ok: true, format: "rows", columns: ["name", "state"], rows: [{ name: "a", state: "idle" }] });
  const t = rig(() => ({ ok: true, stdout: "line 1\nline 2\n" }), cfg("p/status"));
  assert.deepEqual(await t.s.read(ref({ id: "status", format: "text", columns: [] })), { ok: true, format: "text", text: "line 1\nline 2\n" });
  assert.deepEqual([a.calls[0], t.calls[0]], [60_000, 300_000]);
});

test("an unmapped source is not offered: no failure row, no run, nothing logged; a missing host.json maps nothing", async () => {
  const unmapped = rig(() => ({ ok: true, stdout: "[]" }), cfg());
  assert.equal(unmapped.s.mapped(ref()), false);
  const u = await unmapped.s.read(ref());
  assert.deepEqual(u, { ok: false, why: "not mapped in .kton/local/host.json", unmapped: true });
  assert.equal(unmapped.calls.length, 0);
  assert.equal(unmapped.logs.length, 0);
  // the frame is served an empty answer, never a failure row
  assert.deepEqual(frameAnswer(ref(), u), { head: { vars: ["name", "state"] }, results: { bindings: [] } });
  assert.deepEqual(frameAnswer(ref({ id: "status", format: "text" }), u), { text: "" });
  // a missing file is NO_HOST_CONFIG: nothing is mapped
  const none = new HostSources({ config: () => parseHostConfig(undefined).config, capture: async () => ({ ok: true, stdout: "[]" }) });
  assert.equal(none.mapped(ref()), false);
  const mapped = rig(() => ({ ok: true, stdout: "[]" }));
  assert.equal(mapped.s.mapped(ref()), true);
});

test("a MAPPED source that fails is one row naming the source and the first reason: exit, no JSON, timeout", async () => {
  const rows = (a: Awaited<ReturnType<HostSources["read"]>>) => (frameAnswer(ref(), a) as { results: { bindings: Array<Record<string, { value: string }>> } }).results.bindings;
  for (const [out, why] of [[{ ok: false, line: "boom" }, "boom"], [{ ok: true, stdout: "oops" }, "the output is not JSON"], [{ ok: false, line: "timed out after 60 s" }, "timed out after 60 s"]] as const) {
    const g = rig(() => out);
    const a = await g.s.read(ref());
    assert.deepEqual(a, { ok: false, why });
    assert.equal(rows(a).length, 1);
    assert.match(rows(a)[0]?.["name"]?.value ?? "", /^sessions could not be read: /);
    assert.equal(g.logs.length, 1, "a failure is logged once");
  }
  assert.equal((frameAnswer(ref({ id: "status", format: "text" }), { ok: false, why: "x" }) as { text: string }).text, "status could not be read: x");
});

test("the frame gets rows as a query's SPARQL JSON, text as {text}", () => {
  const a = frameAnswer(ref(), { ok: true, format: "rows", columns: ["name", "state"], rows: [{ name: "a", state: "idle" }] }) as { head: { vars: string[] }; results: { bindings: unknown[] } };
  assert.deepEqual(a.head.vars, ["name", "state"]);
  assert.deepEqual(a.results.bindings, [{ name: { type: "literal", value: "a" }, state: { type: "literal", value: "idle" } }]);
  assert.deepEqual(frameAnswer(ref({ format: "text" }), { ok: true, format: "text", text: "hi" }), { text: "hi" });
});

test("one read at a time; a read asked while one runs is folded into ONE follow-up", async () => {
  const gates: Array<() => void> = [];
  let n = 0;
  const g = rig(() => new Promise<CaptureResult>((res) => gates.push(() => res({ ok: true, stdout: `[{"name":"r${++n}"}]` }))));
  const p1 = g.s.read(ref());
  const p2 = g.s.read(ref());
  const p3 = g.s.read(ref());
  await tick();
  assert.equal(gates.length, 1, "one read runs");
  gates[0]?.();
  await tick();
  await tick();
  assert.equal(gates.length, 2, "ONE follow-up");
  gates[1]?.();
  const [a, b, c] = await Promise.all([p1, p2, p3]);
  assert.equal(g.calls.length, 2);
  assert.deepEqual([JSON.stringify(a).includes("r1"), JSON.stringify(b).includes("r2"), JSON.stringify(c).includes("r2")], [true, true, true]);
});

test("read policy: default occasions; an interval below 10 s is dropped", () => {
  assert.deepEqual(readsOf({}), ["open", "focus", "afterAct", "refresh"]);
  assert.deepEqual(readsOf({ read: ["open", { interval: 5 }, { interval: 30 }] }), ["open", { interval: 30 }]);
});

test("open: the first view shows the first read; focus, afterAct and refresh read again when somebody sees it", async () => {
  let n = 0;
  const g = rig(() => ({ ok: true, stdout: `[{"name":"r${++n}"}]` }));
  let changed = 0;
  const w = g.s.watch(ref(), { changed: () => void changed++ }, false);
  await tick();
  assert.equal(g.calls.length, 0, "nothing is read while nobody shows it");
  w.visible(true);
  await tick();
  assert.equal(g.calls.length, 1, "open");
  g.s.trigger("focus");
  await tick();
  g.s.trigger("afterAct", "p");
  await tick();
  g.s.trigger("afterAct", "other");
  await tick();
  g.s.trigger("refresh");
  await tick();
  assert.equal(g.calls.length, 4, "focus, afterAct of its package, refresh; not another package's act");
  assert.equal(changed, 4);
  w.dispose();
  g.s.trigger("refresh");
  await tick();
  assert.equal(g.calls.length, 4);
});

test("a source whose policy leaves an occasion out is not read on it", async () => {
  const g = rig(() => ({ ok: true, stdout: "[]" }));
  g.s.watch(ref({ read: ["open", "refresh"] }), { changed: () => undefined }, true);
  await tick();
  g.s.trigger("focus");
  g.s.trigger("afterAct", "p");
  await tick();
  assert.equal(g.calls.length, 1);
  g.s.trigger("refresh");
  await tick();
  assert.equal(g.calls.length, 2);
});

test("a read due while the view is hidden is made when it is shown again", async () => {
  const g = rig(() => ({ ok: true, stdout: "[]" }));
  const w = g.s.watch(ref({ read: ["open", "refresh"] }), { changed: () => undefined }, true);
  await tick();
  w.visible(false);
  g.s.trigger("refresh");
  await tick();
  assert.equal(g.calls.length, 1);
  w.visible(true);
  await tick();
  assert.equal(g.calls.length, 2);
});

test("interval: every N s only while shown (fake clock); never below 10 s", async () => {
  const g = rig(() => ({ ok: true, stdout: "[]" }));
  const w = g.s.watch(ref({ read: ["open", { interval: 30 }] }), { changed: () => undefined }, true);
  await tick();
  assert.equal(g.calls.length, 1);
  g.clock.advance(29_000);
  await tick();
  assert.equal(g.calls.length, 1);
  g.clock.advance(1_000);
  await tick();
  assert.equal(g.calls.length, 2);
  g.clock.advance(60_000);
  await tick();
  assert.equal(g.calls.length, 4);
  w.visible(false);
  assert.equal(g.clock.pending, 0, "no timer while hidden");
  g.clock.advance(120_000);
  await tick();
  assert.equal(g.calls.length, 4);
  w.visible(true);
  await tick();
  g.clock.advance(30_000);
  await tick();
  assert.equal(g.calls.length, 5, "shown again: the timer runs from then");
  w.dispose();
  assert.equal(g.clock.pending, 0);
});

test("answer: the first ask reads, later asks are served from the last read", async () => {
  const g = rig(() => ({ ok: true, stdout: "[]" }));
  await g.s.answer(ref());
  await g.s.answer(ref());
  assert.equal(g.calls.length, 1);
});

test("a real process: stdout is kept whole, a failure is its first stderr line, a timeout says so", async () => {
  const ok = await captureCommand({ argv: ["/bin/echo", "[1]"], env: {} }, { timeoutMs: 5000, cwd: process.cwd() });
  assert.deepEqual(ok, { ok: true, stdout: "[1]\n" });
  const bad = await captureCommand({ argv: ["/bin/sh", "-c", "echo oops >&2; exit 3"], env: {} }, { timeoutMs: 5000, cwd: process.cwd() });
  assert.deepEqual(bad, { ok: false, line: "oops" });
  const slow = await captureCommand({ argv: ["/bin/sleep", "5"], env: {} }, { timeoutMs: 200, cwd: process.cwd() });
  assert.deepEqual(slow, { ok: false, line: "timed out after 0 s" });
  const gone = await captureCommand({ argv: ["/nonexistent/x"], env: {} }, { timeoutMs: 1000, cwd: process.cwd() });
  assert.match((gone as { line: string }).line, /not found/);
});

test("the session list (workgroup/sessions): the module's status and pending are kept beside the declared columns when a row has them; another source keeps the declared ones only; the frame gets the declared columns", async () => {
  const out = JSON.stringify([{ name: "a", state: "idle", status: "conversation", pending: 2, id: "x" }, { name: "b", state: "idle" }]);
  const s = new HostSources({ config: () => cfg("workgroup/sessions", "p/sessions"), capture: async () => ({ ok: true, stdout: out }) });
  const wg = ref({ package: "workgroup" });
  const a = await s.read(wg);
  assert.ok(a.ok && a.format === "rows");
  assert.deepEqual(a.rows, [{ name: "a", state: "idle", status: "conversation", pending: "2" }, { name: "b", state: "idle" }], "an older cockpit's row has no status: none is made up");
  assert.deepEqual(a.columns, ["name", "state"]);
  assert.deepEqual((frameAnswer(wg, a) as { head: { vars: string[] } }).head.vars, ["name", "state"]);
  const other = await s.read(ref());
  assert.ok(other.ok && other.format === "rows");
  assert.deepEqual(other.rows[0], { name: "a", state: "idle" });
  assert.deepEqual("rows" in parseRows(out, ["name", "pending"], ["status", "pending"]) ? (parseRows(out, ["name", "pending"], ["status", "pending"]) as { rows: unknown[] }).rows[0] : null, { name: "a", pending: "2", status: "conversation" }, "a declared column is not doubled");
});
