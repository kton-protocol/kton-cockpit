// Told when a lane gets a message: a toast per new message for a lane (after the first read), Open opens its terminal; a lane brought
// forward opens at once; a burst of more than 3 is one toast with Open Inbox; a message outside the window's surface is not told.
import { test } from "node:test";
import assert from "node:assert/strict";
import { BURST, LaneNotices, noticeText } from "../src/sessions/lane-notices.js";

/** the messages by the lane each names in `to` (here a stand-in for its area's route) */
function laneMessages(ms: ReadonlyArray<Record<string, string>>): Map<string, Array<Record<string, string>>> {
  const out = new Map<string, Array<Record<string, string>>>();
  for (const m of ms) out.set(m["to"] ?? "", [...(out.get(m["to"] ?? "") ?? []), m]);
  return out;
}

function harness(forward: string[] = []) {
  const toasts: Array<{ text: string; button: string; run: () => void }> = [];
  const opened: string[] = [];
  const logs: string[] = [];
  let inbox = 0;
  const n = new LaneNotices({ toast: (text, button, run) => void toasts.push({ text, button, run }), openLane: (l) => void opened.push(l), openInbox: () => void inbox++, bringForward: () => forward, log: (l) => void logs.push(l) });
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
});

test("lane messages: a lane in bringForward opens its terminal at once (once per lane), no toast", () => {
  const h = harness(["ops-1"]);
  h.n.update(new Map());
  h.n.update(laneMessages([msg("1", "ops-1"), msg("2", "ops-1"), msg("3", "core-1")]));
  assert.deepEqual(h.opened, ["ops-1"]);
  assert.deepEqual(h.toasts.map((t) => t.text), ["core-1: t3 (from lane-x)"]);
  assert.ok(h.logs.some((l) => /\(bringForward\)/.test(l)));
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
