// A closed window's conversation is ended only after two idle looks in a row at the same record (window, session, process): a
// count never carries over to another record of the session. And not while the reload that follows its closing may adopt it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { OpenTabs, type SessionTabCalls, type TabHost, type TabRecords } from "../src/sessions/open-tabs.js";

function harness(start: number) {
  const ended: string[] = [];
  const logs: string[] = [];
  const t = { clock: start };
  const files: Record<string, TabRecords> = {};
  // when each file said closing (its last alive); a file not in here is live (alive now)
  const closedAt: Record<string, number> = {};
  const states: Record<number, "runs" | "gone"> = { 779: "runs" };
  const c: SessionTabCalls = {
    sessionTake: async () => ({ ok: true, value: {} }),
    sessionOpen: async () => ({ ok: false, error: "x" }) as never,
    sessionHandover: async () => ({ ok: true, value: {} }),
    sessionRelease: async () => ({ ok: true, value: [] }),
  };
  let own: TabRecords = {};
  const host: TabHost = {
    openTab: () => {
      throw new Error("no");
    },
    warn: () => undefined,
    status: () => undefined,
    log: (l) => void logs.push(l),
    endProcess: (pid, mark) => (ended.push(`${pid} ${mark}`), "ended"),
    records: {
      get: () => own,
      set: (v) => void (own = v),
      earlier: () =>
        Object.entries(files).flatMap(([from, rs]) =>
          Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: new Date(closedAt[from] ?? t.clock).toISOString(), ...(from in closedAt ? { closing: true } : {}) })),
        ),
      dropEarlier: (from, key) => {
        const { [key]: _g, ...rest } = files[from] ?? {};
        if (Object.keys(rest).length) files[from] = rest;
        else delete files[from];
      },
    },
    wait: async () => undefined,
    window: "b",
    processState: (pid) => states[pid] ?? "gone",
    reconnected: async () => undefined,
    lookMs: () => 1_000,
  };
  const ct = new OpenTabs(() => c, host, () => "window-a", () => undefined, () => t.clock);
  return { ended, logs, t, files, closedAt, ct };
}

test("an idle look at a record that went does not count toward a later closed window record", async () => {
  const h = harness(1_000_000);
  h.files["a1"] = { "s-r": { pid: 779, mark: "c0ffee" } };
  h.closedAt["a1"] = h.t.clock - 31_000;
  await h.ct.releaseStale(new Map());
  assert.ok(h.logs.includes("session s-r: idle 1 of 2 (process 779): looked at again later"));
  // another window adopted it into its own (live) file
  delete h.files["a1"];
  h.files["a2"] = { "s-r": { pid: 779, mark: "c0ffee" } };
  h.t.clock += 60_000;
  await h.ct.sweepClosed(new Map());
  // that window reloads: its closing record is a new record, counted from 1
  h.t.clock += 600_000;
  h.closedAt["a2"] = h.t.clock - 31_000;
  await h.ct.sweepClosed(new Map());
  assert.deepEqual(h.ended, []);
  assert.equal(h.logs.filter((l) => l === "session s-r: idle 1 of 2 (process 779): looked at again later").length, 2);
});

test("a closing window's conversation is not ended while a reload may still adopt it: 5 s after its closing write it is left, from 31 s it is counted and ended", async () => {
  const h = harness(1_000_000);
  h.files["a1"] = { "s-r": { pid: 779, mark: "c0ffee" } };
  h.closedAt["a1"] = h.t.clock - 5_000;
  await h.ct.releaseStale(new Map());
  h.t.clock += 1_000;
  await h.ct.sweepClosed(new Map());
  assert.deepEqual(h.ended, [], "5 and 6 s after its closing write, looked at every second: left");
  assert.ok(h.logs.some((l) => l.startsWith("session s-r: left running: conversation, process 779: window a1 closed at")));
  assert.ok(!h.logs.some((l) => l.includes("idle 1 of 2")), "not counted either");
  h.t.clock = h.closedAt["a1"] + 31_000;
  await h.ct.sweepClosed(new Map());
  h.t.clock += 1_000;
  await h.ct.sweepClosed(new Map());
  assert.deepEqual(h.ended, ["779 c0ffee"], "31 s: idle twice, ended");
});
