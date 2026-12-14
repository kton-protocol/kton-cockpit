import { test } from "node:test";
import assert from "node:assert/strict";
import { OpenTabs, keptWakes, refusedOpenText, type OpenedTab, type SessionTabCalls, type TabHost } from "../src/sessions/open-tabs.js";
import { parseSessionOpened, sessionHelpHasOpen } from "../src/transport/cli.js";
import { SESSION_OPEN_UNAVAILABLE, cockpitHasSessionOpen, type Outcome, type SessionOpened } from "../src/transport/port.js";

const OPENED: SessionOpened = { dir: "/work/lane-a", id: "c0ffee", program: "agent", args: ["--resume", "c0ffee"] };

function fake(over: Partial<{ open: Outcome<SessionOpened>; release: Outcome<unknown> }> = {}) {
  const calls: string[] = [];
  const c: SessionTabCalls = {
    sessionTake: async (node, as) => (calls.push(`take ${node} --as ${as}`), { ok: true, value: { take: "t1", node, by: as, since: "now" } }),
    sessionOpen: async (name) => (calls.push(`open ${name}`), over.open ?? { ok: true, value: OPENED }),
    sessionHandover: async (name, pid) => (calls.push(`handover ${name}${pid !== undefined ? ` --wait-pid ${pid}` : ""}`), { ok: true, value: {} }),
    sessionRelease: async (node) => (calls.push(`release ${node}`), over.release ?? { ok: true, value: [] }),
  };
  const warned: string[] = [];
  const status: string[] = [];
  const tabs: Array<{ o: Parameters<TabHost["openTab"]>[0]; close: () => void; closed: boolean }> = [];
  const host: TabHost = {
    openTab(o): OpenedTab {
      let onClosed: (() => void) | undefined;
      const t = { o, closed: false, close: () => (t.closed = true, onClosed?.()) };
      tabs.push(t);
      return { pid: Promise.resolve(4242), close: () => t.close(), onClosed: (f) => (onClosed = f) };
    },
    warn: (s) => warned.push(s),
    status: (s) => status.push(s),
    log: () => undefined,
  };
  let changes = 0;
  const ct = new OpenTabs(() => c, host, () => "window-a", () => changes++);
  return { ct, calls, warned, status, tabs, changes: () => changes };
}
const settle = () => new Promise((r) => setImmediate(r));

test("open: take as the window, then open; the tab runs the module's command line in its folder, titled with the lane", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a"]);
  assert.equal(f.tabs.length, 1);
  assert.deepEqual(f.tabs[0]?.o, { title: "lane-a", tooltip: "lane-a · agent · /work/lane-a", cwd: "/work/lane-a", program: "agent", args: ["--resume", "c0ffee"] });
  assert.ok(f.ct.isOpen("s-a"));
  assert.equal(f.warned.length, 0);
});

test("a refused open releases the take and says why in the person's words; no tab", async () => {
  const f = fake({ open: { ok: false, refusal: { code: "session.busy", reason: "busy" } } });
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a", "release s-a"]);
  assert.equal(f.tabs.length, 0);
  assert.deepEqual(f.warned, ["Can't open lane-a now: it is working, try again when it's idle"]);
  assert.ok(!f.ct.isOpen("s-a"));
});

test("closing the tab hands it back with the tab's process, then releases; the status says so, once", async () => {
  const f = fake({ release: { ok: true, value: [{ session: "s-a", kept: 3 }] } });
  await f.ct.openTab("s-a", "lane-a");
  f.tabs[0]?.close();
  await settle();
  await settle();
  assert.deepEqual(f.calls.slice(2), ["handover s-a --wait-pid 4242", "release s-a"]);
  assert.deepEqual(f.status, ["lane-a handed back · 3 posts waited, it wakes once"]);
  assert.ok(!f.ct.isOpen("s-a"));
});

test("Hand back to tmux closes the tab, which hands it back; nothing kept says only handed back", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  f.ct.sendBack("s-a");
  await settle();
  await settle();
  assert.equal(f.tabs[0]?.closed, true);
  assert.deepEqual(f.status, ["lane-a handed back"]);
});

test("a cockpit without session open: nothing is taken, the person is told", async () => {
  const f = fake();
  const ct = new OpenTabs(
    () => ({ sessionTake: async () => ({ ok: false, refusal: { code: SESSION_OPEN_UNAVAILABLE, reason: "no" } }), sessionOpen: async () => ({ ok: true, value: OPENED }), sessionRelease: async () => ({ ok: true, value: [] }) }),
    { openTab: () => assert.fail("no tab"), warn: (s) => f.warned.push(s), status: () => undefined, log: () => undefined },
    () => "w",
    () => undefined,
  );
  await ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.warned, ["Can't open lane-a in a tab: this cockpit has no session open"]);
});

test("on start, the takes this identity left with no tab are released; others' and this window's open ones are not", async () => {
  const f = fake();
  await f.ct.openTab("s-open", "lane-o");
  f.calls.length = 0;
  await f.ct.releaseStale(new Map([
    ["s-left", { by: "window-a", state: "held" }],
    ["s-other", { by: "someone", state: "held" }],
    ["s-open", { by: "window-a", state: "held" }],
    ["s-below", { by: "window-a", state: "below" }],
  ]));
  assert.deepEqual(f.calls, ["release s-left"]);
});

test("refusal words for each module code; an unknown code keeps the module's reason", () => {
  assert.equal(refusedOpenText("x", "session.input", ""), "Can't open x now: it has unsent input, try again when it's idle");
  assert.equal(refusedOpenText("x", "session.held", ""), "Can't open x now: it is already open in a tab");
  assert.equal(refusedOpenText("x", "session.other", "a reason"), "Can't open x now: a reason");
});

test("kept wakes from a release answer: a count, a list, sessions; nothing said is 0", () => {
  assert.equal(keptWakes({ kept: 2 }), 2);
  assert.equal(keptWakes([{ kept: 1 }, { wakes: ["a", "b"] }]), 3);
  assert.equal(keptWakes({ sessions: [{ pending: 4 }] }), 4);
  assert.equal(keptWakes(null), 0);
  assert.equal(keptWakes({}), 0);
});

test("session open's answer is checked: missing fields are an error, never a tab on a guess", () => {
  assert.deepEqual(parseSessionOpened(OPENED), OPENED);
  assert.throws(() => parseSessionOpened({ dir: "/d", id: "x", program: "p" }));
  assert.throws(() => parseSessionOpened({ dir: "", id: "x", program: "p", args: [] }));
});

test("the feature word session-open", () => {
  assert.equal(cockpitHasSessionOpen(JSON.stringify({ features: ["runs", "session-open"] })), true);
  assert.equal(cockpitHasSessionOpen(JSON.stringify({ features: ["runs", "federation.pull"] })), false);
});

test("the module's release answer: kept is a map of session to the wakes it kept", () => {
  assert.equal(keptWakes({ released: "s-a", free: ["s-a"], kept: { "s-a": 3 } }), 3);
  assert.equal(keptWakes({ released: "g", free: ["s-a", "s-b"], kept: {} }), 0);
});

test("session open is found by the feature word, or by a line starting with open in session help", () => {
  assert.equal(cockpitHasSessionOpen(JSON.stringify({ features: ["session.open"] })), true);
  assert.equal(sessionHelpHasOpen({ stdout: "commands:\n  list ...\n  open <name> [--home H]: ...\n", stderr: "" }), true);
  assert.equal(sessionHelpHasOpen({ stdout: "", stderr: "usage:\n  take <node>\n  release <node>\n" }), false);
});

// kton-review #611: a take the window did not make is not released by it
test("another window holds the session in a tab: our refused open does not release its take", async () => {
  const calls: string[] = [];
  const c: SessionTabCalls = {
    // the module answers the take that already covers the node, whoever made it (recorder/sessionmod/tree.go)
    sessionTake: async (n, as) => (calls.push(`take ${n} ${as}`), { ok: true, value: { take: "t-other", node: n, by: "window-b", since: "earlier" } }),
    sessionOpen: async (n) => (calls.push(`open ${n}`), { ok: false, refusal: { code: "session.held", reason: "open in a tab" } }),
    sessionRelease: async (n) => (calls.push(`release ${n}`), { ok: true, value: { released: n, free: [n] } }),
  };
  const warns: string[] = [];
  const h: TabHost = { openTab: () => { throw new Error("no tab expected"); }, warn: (t) => void warns.push(t), status: () => {}, log: () => {} };
  await new OpenTabs(() => c, h, () => "window-a", () => {}).openTab("lane-x", "lane-x");
  assert.deepEqual(calls.filter((x) => !x.startsWith("take")), [], `window-a opened or released window-b's session: ${calls.join(", ")}`);
  assert.deepEqual(warns, ["Can't open lane-x now: it is held by window-b"]);
});
