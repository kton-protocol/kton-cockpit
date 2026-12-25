// Told when a lane gets a message: a toast per new message for a lane (after the first read), Open opens its terminal; a lane brought
// forward opens at once; a burst of more than 3 is one toast with Open Inbox; a message outside the window's surface is not told.
import { test } from "node:test";
import assert from "node:assert/strict";
import { BURST, ConversationNotices, conversationNoticeText, LaneNotices, noticeText, type ConversationRow } from "../src/sessions/lane-notices.js";

/** the messages by the lane each names in `to` (here a stand-in for its area's route) */
function laneMessages(ms: ReadonlyArray<Record<string, string>>): Map<string, Array<Record<string, string>>> {
  const out = new Map<string, Array<Record<string, string>>>();
  for (const m of ms) out.set(m["to"] ?? "", [...(out.get(m["to"] ?? "") ?? []), m]);
  return out;
}

function harness(forward: string[] = [], tells?: boolean) {
  const toasts: Array<{ text: string; button: string; run: () => void }> = [];
  const opened: string[] = [];
  const logs: string[] = [];
  let inbox = 0;
  const n = new LaneNotices({ toast: (text, button, run) => void toasts.push({ text, button, run }), openLane: (l) => void opened.push(l), openInbox: () => void inbox++, bringForward: () => forward, ...(tells === undefined ? {} : { tells: () => tells }), log: (l) => void logs.push(l) });
  return { n, toasts, opened, logs, inbox: () => inbox };
}
const msg = (id: string, to: string, extra: Record<string, string> = {}) => ({ msg: id, to, title: `t${id}`, from: "lane-x", area: "qa", ...extra });

test("lane messages: nothing for the first read; a new one is a toast '<lane>: <title> (from <x>)' whose Open opens the lane's terminal; at most once", () => {
  const h = harness();
  assert.equal(h.n.update(laneMessages([msg("1", "core-1")])), 0);
  assert.equal(h.toasts.length, 0, "the first read is the baseline");
  assert.equal(h.n.update(laneMessages([msg("1", "core-1"), msg("2", "core-1")])), 1);
  assert.deepEqual(h.toasts.map((t) => [t.text, t.button]), [["core-1: t2 (from lane-x)", "Open"]]);
  h.toasts[0]?.run();
  assert.deepEqual(h.opened, ["core-1"]);
  h.n.update(laneMessages([msg("1", "core-1"), msg("2", "core-1")]));
  assert.equal(h.toasts.length, 1, "never twice");
  assert.ok(h.logs.some((l) => /lane message for core-1: t2 \(2\): toast/.test(l)));
  assert.equal(noticeText("a", {}), "a: (no title) (from ?)");
  // a reply post without a title is told by its text's first line
  assert.equal(noticeText("a", { text: "Merged it.\nDetails below", from: "helper" }), "a: Merged it. (from helper)");
});

test("lane messages: a lane in bringForward opens its terminal at once (once per lane), no toast", () => {
  const h = harness(["ops-1"]);
  h.n.update(new Map());
  h.n.update(laneMessages([msg("1", "ops-1"), msg("2", "ops-1"), msg("3", "core-1")]));
  assert.deepEqual(h.opened, ["ops-1"]);
  assert.deepEqual(h.toasts.map((t) => t.text), ["core-1: t3 (from lane-x)"]);
  assert.ok(h.logs.some((l) => /\(bringForward\)/.test(l)));
});

test("lane messages: kton.sessions.notifyNewMessages off: no toast for one, for many, only a log line; a lane brought forward still opens; on: as before", () => {
  const h = harness(["ops-1"], false);
  h.n.update(new Map());
  assert.equal(h.n.update(laneMessages([msg("1", "core-1"), msg("2", "ops-1")])), 1 + 1);
  assert.deepEqual(h.opened, ["ops-1"]);
  h.n.update(laneMessages(Array.from({ length: BURST + 1 }, (_x, i) => msg(`n${i}`, `l${i}`))));
  assert.equal(h.toasts.length, 0);
  const off = h.logs.filter((l) => /no toast \(kton\.sessions\.notifyNewMessages is off\)/.test(l));
  assert.equal(off.length, 2);
  assert.match(off[0] ?? "", /1 new \(core-1: 1\)/);
  const forwardOnly = harness(["ops-1"], false);
  forwardOnly.n.update(new Map());
  forwardOnly.n.update(laneMessages([msg("1", "ops-1")]));
  assert.ok(!forwardOnly.logs.some((l) => /notifyNewMessages/.test(l)), "nothing was left untold: no line");
  const on = harness([], true);
  on.n.update(new Map());
  on.n.update(laneMessages([msg("1", "core-1")]));
  assert.equal(on.toasts.length, 1);
});

test("lane messages: more than 3 new at once are one toast 'N new messages' with Open Inbox", () => {
  const h = harness();
  h.n.update(new Map());
  h.n.update(laneMessages(Array.from({ length: BURST + 1 }, (_x, i) => msg(String(i), `l${i}`))));
  assert.deepEqual(h.toasts.map((t) => [t.text, t.button]), [["4 new messages", "Open Inbox"]]);
  h.toasts[0]?.run();
  assert.equal(h.inbox(), 1);
  const three = harness();
  three.n.update(new Map());
  three.n.update(laneMessages(Array.from({ length: BURST }, (_x, i) => msg(String(i), `l${i}`))));
  assert.equal(three.toasts.length, 3, "three are three toasts");
});

test("lane messages: a window hears only its surface's areas; a message it did not hear is never told later (a surface switch makes nothing new)", () => {
  const h = harness();
  h.n.update(new Map());
  const all = laneMessages([msg("1", "core-1", { area: "qa" }), msg("2", "ops-1", { area: "ops" })]);
  h.n.update(all, (m) => m["area"] === "qa");
  assert.deepEqual(h.toasts.map((t) => t.text), ["core-1: t1 (from lane-x)"]);
  assert.ok(h.logs.some((l) => /1 new outside this window's surface/.test(l)));
  h.n.update(all, () => true);
  assert.equal(h.toasts.length, 1);
});

test("lane messages: every open message is seen, a lane's or not: one whose route comes later is never told as new", () => {
  const h = harness();
  const late = { msg: "9", title: "t9", from: "x", area: "new-area" };
  h.n.update(laneMessages([msg("1", "core-1")]), () => true, [msg("1", "core-1"), late]);
  assert.equal(h.n.update(laneMessages([msg("1", "core-1"), { ...late, to: "ops-1" }]), () => true, [msg("1", "core-1"), late]), 0);
  assert.equal(h.toasts.length, 0, "known at the first read: no toast when its area routes later");
  const g = harness();
  g.n.update(new Map(), () => true, []);
  g.n.update(new Map(), () => true, [late]);
  g.n.update(laneMessages([{ ...late, to: "ops-1" }]), () => true, [late]);
  assert.equal(g.toasts.length, 0, "seen while it was no lane's: not told when its route comes");
});

/** a window whose Sessions rows say each lane's state; `startable`: each lane whose row offers Start */
function stateHarness(states: Record<string, "running" | "not-started">, forward: string[] = [], startable: string[] = Object.keys(states)) {
  const toasts: Array<{ text: string; button: string; run: () => void }> = [];
  const opened: string[] = [];
  const started: string[] = [];
  const infos: string[] = [];
  const logs: string[] = [];
  const n = new LaneNotices({
    toast: (text, button, run) => void toasts.push({ text, button, run }),
    openLane: (l) => void opened.push(l),
    stateOfLane: (l) => states[l],
    canStart: (l) => startable.includes(l),
    startLane: (l) => void started.push(l),
    info: (t) => void infos.push(t),
    openInbox: () => undefined,
    bringForward: () => forward,
    log: (l) => void logs.push(l),
  });
  return { n, toasts, opened, started, infos, logs };
}

test("lane messages: Open on a running lane opens its terminal", () => {
  const h = stateHarness({ "core-1": "running" });
  h.n.update(new Map());
  h.n.update(laneMessages([msg("1", "core-1")]));
  assert.deepEqual(h.toasts.map((t) => [t.text, t.button]), [["core-1: t1 (from lane-x)", "Open"]]);
  h.toasts[0]?.run();
  assert.deepEqual(h.opened, ["core-1"]);
  assert.equal(h.toasts.length, 1, "no further message");
});

test("lane messages: Open on a stopped lane says '<lane> is stopped' with Start (the row's Start) and never attaches", () => {
  const s = stateHarness({ "core-1": "not-started" });
  s.n.open("core-1");
  assert.deepEqual(s.opened, [], "never attached");
  assert.deepEqual(s.toasts.map((t) => [t.text, t.button]), [["core-1 is stopped", "Start"]]);
  assert.ok(s.logs.some((l) => /lane core-1: Open: stopped: message with Start/.test(l)));
  s.toasts[0]?.run();
  assert.deepEqual(s.started, ["core-1"]);
  assert.deepEqual(s.opened, []);
  // its row offers no Start: the message alone (no refused act shown)
  const bare = stateHarness({ "core-1": "not-started" }, [], []);
  bare.n.open("core-1");
  assert.deepEqual(bare.toasts, []);
  assert.deepEqual(bare.infos, ["core-1 is stopped"]);
  assert.deepEqual(bare.opened, []);
  assert.ok(bare.logs.some((l) => /stopped, and its row offers no Start/.test(l)));
});

test("lane messages: a new message for a lane that is not started has Start in place of Open", () => {
  const h = stateHarness({ "core-1": "not-started" });
  h.n.update(new Map());
  h.n.update(laneMessages([msg("1", "core-1")]));
  assert.deepEqual(h.toasts.map((t) => [t.text, t.button]), [["core-1: t1 (from lane-x)", "Start"]]);
  h.toasts[0]?.run();
  assert.deepEqual(h.started, ["core-1"]);
  assert.deepEqual(h.opened, []);
});

test("lane messages: bringForward with a lane that is not started opens nothing and toasts with Start (logged); a running one opens its terminal", () => {
  const h = stateHarness({ "ops-1": "not-started", "ops-2": "running" }, ["ops-1", "ops-2"]);
  h.n.update(new Map());
  h.n.update(laneMessages([msg("1", "ops-1"), msg("2", "ops-2")]));
  assert.deepEqual(h.opened, ["ops-2"], "only the running lane's terminal opens");
  assert.deepEqual(h.toasts.map((t) => [t.text, t.button]), [["ops-1: t1 (from lane-x)", "Start"]]);
  assert.ok(h.logs.some((l) => /lane message for ops-1 \(bringForward\): t1 \(1\): stopped: toast with Start/.test(l)));
  assert.ok(!h.logs.some((l) => /ops-1.*its terminal opens/.test(l)), "never says its terminal opens");
  h.toasts[0]?.run();
  assert.deepEqual(h.started, ["ops-1"]);
  assert.deepEqual(h.opened, ["ops-2"]);
});

// ---- the conversation notice: a lane open in this window's conversation view with new kept wakes (status conversation, pending)

function conv(tells?: boolean) {
  const infos: string[] = [];
  const logs: string[] = [];
  const n = new ConversationNotices({ info: (t) => void infos.push(t), ...(tells === undefined ? {} : { tells: () => tells }), log: (l) => void logs.push(l) });
  const row = (pending: number, o: Partial<ConversationRow> = {}): ConversationRow => ({ session: "lane-a", lane: "lane-a", status: "conversation", pending, here: true, ...o });
  return { n, infos, logs, row };
}

test("conversation notice: pending 2 in this window's conversation view is one toast 'lane-a: 2 new, type check'; the same 2 again is none; 3 is one more", () => {
  const c = conv();
  assert.equal(c.n.update([c.row(2)]), 1);
  assert.deepEqual(c.infos, ["lane-a: 2 new, type check"]);
  assert.equal(c.n.update([c.row(2)]), 0, "not on every read");
  assert.equal(c.n.update([c.row(3)]), 1);
  assert.deepEqual(c.infos, ["lane-a: 2 new, type check", "lane-a: 3 new, type check"]);
  assert.equal(c.n.update([c.row(3)]), 0);
  assert.equal(c.n.update([c.row(2)]), 0, "not when it drops");
  assert.equal(conversationNoticeText("x", 1), "x: 1 new, type check");
});

test("conversation notice: pending 0, a status other than conversation or held, or another window's view is no toast", () => {
  const c = conv();
  assert.equal(c.n.update([c.row(0)]), 0);
  for (const status of ["idle", "running", "attached", "stopped", ""]) assert.equal(c.n.update([c.row(2, { status })]), 0, status);
  assert.equal(c.n.update([c.row(2, { here: false })]), 0, "another window's conversation view: the row text only");
  assert.deepEqual(c.infos, []);
});

test("conversation notice: a lane that leaves the conversation and comes back with 1 is told; one whose count dropped is told at its next rise; the label names it", () => {
  const c = conv();
  c.n.update([c.row(2)]);
  c.n.update([c.row(2, { status: "running" })]);
  assert.equal(c.n.update([c.row(1)]), 1);
  assert.deepEqual(c.infos.slice(1), ["lane-a: 1 new, type check"]);
  c.n.update([c.row(0)]);
  assert.equal(c.n.update([c.row(1)]), 1, "given its messages (0), the next new one is told");
  assert.equal(c.n.update([c.row(1, { session: "s9", lane: "Core 9" })]), 1);
  assert.equal(c.infos[c.infos.length - 1], "Core 9: 1 new, type check");
});

test("conversation notice: two session trees reading disjoint rows in turn toast a lane once, not on every poll (kton-review 928 F2)", () => {
  const c = conv();
  for (let i = 0; i < 3; i++) {
    c.n.update([c.row(2, { session: "A", lane: "A" })]);
    c.n.update([c.row(0, { session: "B", lane: "B", status: "idle", here: false })]);
  }
  assert.deepEqual(c.infos, ["A: 2 new, type check"], "the other tree's read keeps A's mark");
  c.n.update([c.row(3, { session: "A", lane: "A" })]);
  assert.deepEqual(c.infos, ["A: 2 new, type check", "A: 3 new, type check"], "a rise is still told");
});

test("conversation notice: held (the module's word for a view in a terminal tab) with this window's tab is told; held elsewhere is not", () => {
  const c = conv();
  assert.equal(c.n.update([c.row(1, { status: "held" })]), 1);
  assert.deepEqual(c.infos, ["lane-a: 1 new, type check"]);
  assert.equal(c.n.update([c.row(1, { status: "held" })]), 0, "the same count: no toast");
  assert.equal(c.n.update([c.row(2, { status: "held", session: "b", lane: "b", here: false })]), 0, "another window's take: no toast");
});

test("conversation notice: kton.sessions.notifyNewMessages off: no toast, one log line per rise; on: told", () => {
  const c = conv(false);
  assert.equal(c.n.update([c.row(2)]), 0);
  c.n.update([c.row(2)]);
  assert.equal(c.infos.length, 0);
  assert.equal(c.logs.filter((l) => /2 new .*no toast \(kton\.sessions\.notifyNewMessages is off\)/.test(l)).length, 1);
  const on = conv(true);
  assert.equal(on.n.update([on.row(2)]), 1);
});
