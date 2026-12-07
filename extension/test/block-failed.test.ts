// A block whose query fails or times out says so (never an empty block): the host posts the structured failure of that use,
// the block shows "Timed out after N s" with Retry (one helper, design/failed.js), Retry asks that use's query again and
// nothing else, an empty answer is the empty text, and a failure after good data keeps the data marked stale.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { CompositionHost, failureOf, type Backend, type Plan } from "../src/composition/host.js";
import { TransportTimeout } from "../src/transport/port.js";
import type { Loaded } from "../src/packages/model.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);
const tick = () => new Promise((r) => setTimeout(r, 0));
const esc = (x: unknown) => String(x).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
const BLOCKS = ["estimate", "figures", "cards", "evidence", "rules", "throughput", "requests", "rows", "queue"];

function hostWith(query: Backend["query"]) {
  const posted: Array<Record<string, Any>> = [];
  const plan = {
    root: { package: "p", composition: "c" },
    subject: { iri: `https://kton.dev/o/${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` },
    uses: ["a#one", "b#two"].map((key) => ({ key, block: "@workbench/rows", requires: ["query@1"], optional: [], query: { package: "p", name: `q-${key}`, hash: "h" }, params: {}, options: {} })),
  } as unknown as Plan;
  const loaded = { controls: new Map(), byHash: new Map(), packages: {} } as unknown as Loaded;
  const h = new CompositionHost(plan, loaded, { query } as unknown as Backend, { post: (m) => posted.push(m as Record<string, Any>), log: () => undefined });
  return { h, posted };
}

test("a use whose ask times out gets {failed, reason, timedOutAfterS} posted before the refusal; Retry re-asks only that use", async () => {
  const asked: string[] = [];
  let slow = true;
  const { h, posted } = hostWith(async (_p, name) => {
    asked.push(name);
    if (slow && name === "q-a#one") throw new TransportTimeout("query timed out after 120 s (cancelled)", "");
    return { head: { vars: [] }, results: { bindings: [] } };
  });
  await h.onMessage({ type: "kton:request", id: "r1", cap: "query@1", args: { use: "a#one" } });
  const failed = posted.find((m) => m["type"] === "kton-workbench:failed");
  assert.deepEqual(failed, { type: "kton-workbench:failed", use: "a#one", failed: true, reason: "query timed out after 120 s", timedOutAfterS: 120 });
  assert.equal(posted.at(-1)?.["type"], "kton:refused", "the ask is still rejected, after the structured failure");
  posted.length = 0;
  slow = false;
  await h.onMessage({ type: "kton:request", id: "r2", cap: "query@1", args: { use: "a#one" } });
  assert.deepEqual(asked, ["q-a#one", "q-a#one"], "Retry asked that use's query again, no other");
  assert.deepEqual(posted.map((m) => m["type"]), ["kton:data"], "the retry answers; no failure");
});

test("a failure that is no timeout carries its reason only; a use outside the plan gets no failure message", async () => {
  assert.deepEqual(failureOf(new Error("the store is busy")), { failed: true, reason: "the store is busy" });
  assert.equal(failureOf(new Error("x timed out after 30 s")).timedOutAfterS, 30);
  const { h, posted } = hostWith(async () => {
    throw new Error("the cockpit is gone");
  });
  await h.onMessage({ type: "kton:request", id: "r1", cap: "query@1", args: { use: "b#two" } });
  assert.deepEqual(posted.find((m) => m["type"] === "kton-workbench:failed"), { type: "kton-workbench:failed", use: "b#two", failed: true, reason: "the cockpit is gone" });
  posted.length = 0;
  await h.onMessage({ type: "kton:request", id: "r2", cap: "query@1", args: { use: "nope#x" } });
  assert.equal(posted.some((m) => m["type"] === "kton-workbench:failed"), false);
});

function fakeEl() {
  const listeners: Array<() => void> = [];
  const el: Any = {
    innerHTML: "",
    clientWidth: 0,
    insertAdjacentHTML() {},
    addEventListener() {},
    querySelectorAll: () => [],
    querySelector(sel: string) {
      return sel === "[data-retry]" && /data-retry/.test(el.innerHTML) ? { addEventListener: (_: string, f: () => void) => listeners.push(f) } : null;
    },
  };
  return { el, click: () => listeners.at(-1)?.() };
}

test("every block shows 'Timed out after N s' with Retry on a timeout, and Retry shows loading and asks that block's query again", async () => {
  const f = await media("design/failed.js");
  const takes: string[] = [];
  const store = f.failureStore();
  (globalThis as Any).ktonWorkbench = { failed: (el: Any, e: Any, o: Any) => (takes.push(o.use), f.showFailed(el, e, { ...o, note: store.take(o.use) })) };
  try {
    for (const v of BLOCKS) {
      const m = await media(`viewers/${v}/${v}.js`);
      let calls = 0;
      let fail = true;
      const { el, click } = fakeEl();
      const key = `${v}#use`;
      m.mount(el, { use: { key, options: { group: "x" } }, kit: { esc }, request: async () => {
        calls += 1;
        if (fail) {
          store.put({ use: key, failed: true, reason: "ask timed out after 120 s", timedOutAfterS: 120 });
          throw new Error("ask timed out after 120 s");
        }
        return { head: { vars: [] }, results: { bindings: [] } };
      }, intent: async () => ({}), setState: () => {} });
      await tick();
      assert.match(el.innerHTML, /data-area-error data-failed role="alert"><p>Timed out after 120 s<\/p><button type="button" class="ghost small" data-retry/, `${v}: failed state`);
      assert.doesNotMatch(el.innerHTML, /data-area-empty/, `${v}: a timeout is not empty`);
      const before = calls;
      fail = false;
      click();
      assert.match(el.innerHTML, /data-area-loading/, `${v}: Retry shows loading at once`);
      await tick();
      assert.equal(calls, before + 1, `${v}: Retry asked once`);
      assert.doesNotMatch(el.innerHTML, /data-failed/, `${v}: answered`);
    }
  } finally {
    delete (globalThis as Any).ktonWorkbench;
  }
});

test("an empty answer shows the usual empty text, never the failed state; another reason reads 'Could not be read: <reason>'", async () => {
  const f = await media("design/failed.js");
  assert.equal(f.failedText({ failed: true, reason: "the cockpit is gone" }), "Could not be read: the cockpit is gone");
  assert.equal(f.failedText({ failed: true, reason: "x".repeat(300) }).length, "Could not be read: ".length + 140);
  for (const v of ["figures", "estimate", "rows", "evidence", "requests", "cards"]) {
    const m = await media(`viewers/${v}/${v}.js`);
    const { el } = fakeEl();
    m.mount(el, { use: { key: `${v}#u`, options: { emptyText: "Nothing here" } }, kit: { esc }, request: async () => ({ head: { vars: [] }, results: { bindings: [] } }), intent: async () => ({}), setState: () => {} });
    await tick();
    assert.match(el.innerHTML, /data-area-empty/, `${v}: empty`);
    assert.doesNotMatch(el.innerHTML, /data-failed|data-retry/, `${v}: not failed`);
  }
});

test("the frame helper keeps the host's note over the error text, and a note is taken once", async () => {
  const f = await media("design/failed.js");
  const s = f.failureStore();
  assert.equal(s.put({ use: "u", failed: true, reason: "r", timedOutAfterS: 5 }), true);
  assert.equal(s.put({ use: "u", reason: "no failed flag" }), false);
  assert.deepEqual(s.take("u"), { failed: true, reason: "r", timedOutAfterS: 5 });
  assert.equal(s.take("u"), undefined);
  assert.equal(f.failureOf(new Error("whatever"), { failed: true, reason: "r", timedOutAfterS: 7 }).timedOutAfterS, 7);
  assert.equal(f.failureOf(new Error("q timed out after 9 s")).timedOutAfterS, 9, "read from the error's text without a note");
});

test("a failure after good data keeps the data, marked stale with the reason and a Retry on the stale line", async () => {
  // a minimal DOM for the frame decorator's keepShown is heavy: check the pieces it is made of
  const r = await media("design/refresh.js");
  assert.match(r.staleText("Timed out after 120 s", Date.UTC(2026, 0, 1, 12, 0)), /^Not updated: Timed out after 120 s\. Showing the answer from before \d\d:\d\d\.$/);
  const frame = await import("node:fs").then((fs) => fs.readFileSync(join(process.cwd(), "media", "workbench", "design", "frame-design.js"), "utf8"));
  assert.match(frame, /failed\.querySelector\("p"\)\?\.textContent[^\n]*failed\.querySelector\("\[data-retry\]"\)/, "stale line: the reason from the callout's text (not the button), Retry pressing the callout's own");
  assert.match(frame, /routeFailure\(failures, m\)/, "the frame hands every host message to the failure store's router (it keeps a failure, drops an answered use's old one)");
});

test("a failure note no block took is dropped when its use gets a good answer, is refreshed, or the view is set again; a failure note is kept until then", async () => {
  const { failureStore, routeFailure } = await media("design/failed.js");
  const store = failureStore();
  const note = (use: string, reason: string) => ({ type: "kton-workbench:failed", use, failed: true, reason });
  assert.equal(routeFailure(store, note("a#one", "timed out after 120 s")), true);
  // an answer with an error (a stale mark) leaves the note: the block may still draw it
  routeFailure(store, { type: "kton-workbench:answer", use: "a#one", error: "x" });
  assert.equal(store.take("a#one")?.reason, "timed out after 120 s");
  // a good answer drops it: a later failure seen only in the frame shows its own reason, not the old one
  routeFailure(store, note("a#one", "old reason"));
  routeFailure(store, { type: "kton-workbench:answer", use: "a#one" });
  assert.equal(store.take("a#one"), undefined);
  // a new request for the use (a refreshing mark) drops it, and only that use's
  routeFailure(store, note("a#one", "old"));
  routeFailure(store, note("b#two", "other"));
  routeFailure(store, { type: "kton-workbench:refreshing", use: "a#one" });
  assert.equal(store.take("a#one"), undefined);
  assert.equal(store.take("b#two")?.reason, "other");
  // a new set draws the blocks anew: every note goes
  routeFailure(store, note("a#one", "old"));
  routeFailure(store, note("b#two", "old"));
  routeFailure(store, { type: "kton:set", plan: {} });
  assert.equal(store.take("a#one"), undefined);
  assert.equal(store.take("b#two"), undefined);
  // the block's own failure then reads its own text
  const f = (await media("design/failed.js")).failureOf(new Error("the frame saw this"), store.take("a#one"));
  assert.equal(f.reason, "the frame saw this");
});
