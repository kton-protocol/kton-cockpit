// A session shown in a terminal of this window (a click on its row): `cockpit session attach <name>` itself in a terminal named
// after the session, opened at once (no round trip first), one per session, a failed attach said in the status bar, and detach
// before Open in a tab.
import { test } from "node:test";
import assert from "node:assert/strict";
import { SessionTerminals, attachCli, attachShell, attachKey, splitAttachKey, type AttachCalls, type AttachExit, type AttachedTerminal, type AttachRecords } from "../src/sessions/attach.js";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { attachRuns, attachState, endOwnAttach, groupOfStat, ownRecordKept, parentOfStat, type ProcAccess } from "../src/sessions/end-process.js";
import { activationRecords } from "../src/sessions/record-file.js";
import { sessionHelpHasAttach } from "../src/transport/cli.js";
import { cockpitHasSessionAttach } from "../src/transport/port.js";

const lineOf = (name: string) => ({ argv: ["/opt/bin/cockpit", "session", "attach", name], env: { KTON_HOME: "/h" }, cwd: "/w" });

function harness(calls: AttachCalls) {
  const opened: Array<{ name: string; argv: readonly string[]; env: Readonly<Record<string, string>>; cwd?: string }> = [];
  const terms: Array<{ shown: number; closed: number; end(exit: AttachExit): void }> = [];
  const statuses: string[] = [];
  const errors: string[] = [];
  const logs: string[] = [];
  let changed = 0;
  const t = new SessionTerminals(() => calls, lineOf, {
    openTerminal: (o) => {
      opened.push(o);
      const fs: Array<(e: AttachExit) => void> = [];
      const rec = { shown: 0, closed: 0, end: (e: AttachExit) => fs.forEach((f) => f(e)) };
      terms.push(rec);
      const term: AttachedTerminal = { show: () => void rec.shown++, close: () => void (rec.closed++, rec.end({ by: "closed" })), onClosed: (f) => void fs.push(f) };
      return term;
    },
    status: (x) => void statuses.push(x),
    error: (x) => void errors.push(x),
    log: (l) => void logs.push(l),
  }, () => void changed++, async () => undefined);
  return { t, opened, terms, statuses, errors, logs, changed: () => changed };
}

test("attach: only offered when the module has attach; the terminal opens at once, named after the session, running the cockpit's own attach with its env and folder (nothing asked first)", async () => {
  let asked = 0;
  const h = harness({ sessionAttachAvailable: async () => (asked++, true) });
  assert.equal(h.t.available(), false, "not before the answer");
  assert.equal(await h.t.init(), true);
  assert.equal(h.t.available(), true);
  assert.equal(asked, 1);
  const p = h.t.attach("a", "a");
  // synchronously: the terminal is there before anything is awaited
  assert.deepEqual(h.opened, [{ name: "a", argv: ["/opt/bin/cockpit", "session", "attach", "a"], env: { KTON_HOME: "/h" }, cwd: "/w" }]);
  await p;
  assert.equal(asked, 1, "no call per click");
  assert.equal(h.t.isAttached("a"), true);
  assert.ok(h.changed() >= 1, "the rows say attached");
  assert.equal(attachCli("a"), "cockpit session attach a");
  const none = harness({ sessionAttachAvailable: async () => false });
  assert.equal(await none.t.init(), false);
  assert.match(none.logs[0] ?? "", /not offered/);
  const old = harness({});
  assert.equal(await old.t.init(), false, "a transport without the check: not offered");
});

test("attach: a second click shows the terminal already attached, never a second one", async () => {
  const h = harness({ sessionAttachAvailable: async () => true });
  await h.t.init();
  await h.t.attach("a", "a");
  await h.t.attach("a", "a");
  assert.equal(h.opened.length, 1);
  assert.equal(h.terms[0]?.shown, 1);
});

test("attach: a line that ends with an error (a stopped session: can't find session) says its error in the status bar and closes the terminal; a person closing it says nothing", async () => {
  const h = harness({ sessionAttachAvailable: async () => true });
  await h.t.init();
  await h.t.attach("a", "a");
  h.terms[0]?.end({ by: "process", code: 1, error: "can't find session: a" });
  assert.deepEqual(h.statuses, ["Can't attach a: can't find session: a"]);
  assert.equal(h.terms[0]?.closed, 1);
  assert.equal(h.t.isAttached("a"), false);
  await h.t.attach("a", "a");
  h.terms[1]?.end({ by: "closed" });
  assert.equal(h.statuses.length, 1);
  assert.equal(h.t.isAttached("a"), false);
  await h.t.attach("a", "a");
  h.terms[2]?.end({ by: "process", code: 2 });
  assert.equal(h.statuses[1], "Can't attach a: exit code 2");
});

test("attach: a session whose tmux session is gone (exit 1, can't find session) is an error message the person sees, not only the log", async () => {
  const h = harness({ sessionAttachAvailable: async () => true });
  await h.t.init();
  await h.t.attach("g6", "g6");
  h.terms[0]?.end({ by: "process", code: 1, error: "can't find session: g6" });
  assert.deepEqual(h.errors, ["Can't attach g6: can't find session: g6"]);
  assert.ok(h.logs.includes("session g6: attach failed: Can't attach g6: can't find session: g6"));
});

test("detach: closes this window's terminal of the session and says whether there was one", async () => {
  const h = harness({ sessionAttachAvailable: async () => true });
  await h.t.init();
  assert.equal(await h.t.detach("a"), false);
  await h.t.attach("a", "a");
  assert.equal(await h.t.detach("a"), true);
  assert.equal(h.terms[0]?.closed, 1);
  assert.equal(h.t.isAttached("a"), false);
  assert.deepEqual(h.statuses, [], "closing it is no error");
});

test("the session module's attach: found in session help", () => {
  assert.equal(sessionHelpHasAttach({ stdout: "  attach <name> [--print] [--home H]: show it in this terminal\n", stderr: "" }), true);
  assert.equal(sessionHelpHasAttach({ stdout: "  cockpit session attach     <name> [--print]\n", stderr: "" }), true);
  assert.equal(sessionHelpHasAttach({ stdout: "  list\n  open <name>: … attached …\n", stderr: "" }), false);
});

test("the feature words session.attach or session.open say the module has attach (no session help asked then)", () => {
  assert.equal(cockpitHasSessionAttach(JSON.stringify({ features: ["session.attach"] })), true);
  assert.equal(cockpitHasSessionAttach(JSON.stringify({ features: ["runs", "session.open"] })), true);
  assert.equal(cockpitHasSessionAttach(JSON.stringify({ features: ["runs"] })), false);
});

test("recorded attach terminals at a start: never ended; one a reload reconnected here is adopted, a gone one dropped, one running elsewhere left; each logged", async () => {
  let records: AttachRecords = { back: { pid: 900, start: "5", window: "w-old" }, gone: { pid: 901, window: "w-old" }, away: { pid: 903, window: "w-old" }, mine: { pid: 902, window: "w-now" } };
  const logs: string[] = [];
  const checked: string[] = [];
  const ended: string[] = [];
  const fs: Array<(e: AttachExit) => void> = [];
  let shown = 0;
  let closed = 0;
  const term = (pid: number): AttachedTerminal => ({ pid: Promise.resolve(pid), show: () => void shown++, close: () => void (closed++, fs.forEach((f) => f({ by: "closed" }))), onClosed: (f) => void fs.push(f) });
  let changed = 0;
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => term(4321),
    status: () => undefined,
    log: (l) => void logs.push(l),
    window: "w-now",
    records: { get: () => records, set: (v) => void (records = v) },
    terminalState: (pid, session, start) => (checked.push(`${pid} ${session}${start ? ` @${start}` : ""}`), pid !== 901 ? "runs" : "gone"),
    reconnected: async (pid) => (pid === 900 ? term(900) : undefined),
    endOwn: (pid, session) => (ended.push(`${pid} ${session}`), "ended"),
    startOf: (pid) => (pid === 4321 ? "77" : undefined),
  }, () => void changed++, async () => undefined);
  await t.init();
  await t.takenUp;
  assert.deepEqual(checked, ["900 back @5", "901 gone", "903 away"], "this window's own record is not an earlier window's");
  assert.deepEqual(ended, [], "nothing of an earlier window is ended");
  assert.ok(logs.includes("session terminals: 3 recorded from earlier windows: back (process 900), gone (process 901), away (process 903)"));
  assert.ok(logs.includes("session back: attach terminal, process 900: alive, reconnected in this window: adopted"));
  assert.ok(logs.includes("session gone: attach terminal, process 901: gone (record dropped)"));
  assert.ok(logs.includes("session away: left running: attach terminal, process 903, alive but not in this window (another window may hold it)"));
  assert.deepEqual(Object.keys(records).sort(), ["away", "back", "mine"]);
  assert.equal(records["back"]?.window, "w-now", "adopted: this window's now");
  assert.equal(t.isAttached("back"), true);
  assert.ok(changed > 0);
  await t.attach("back", "back");
  assert.equal(shown, 1, "a click shows the adopted terminal");
  assert.equal(await t.detach("back"), true, "Background closes it");
  assert.equal(closed, 1);
  assert.equal(records["back"], undefined);
});

test("the window closes: the attach terminals this activation started are closed and their processes ended (the pid is ours), each step said before and after; an adopted one is only closed; the records stay", async () => {
  let records: AttachRecords = { back: { pid: 900, window: "w-old" } };
  const logs: string[] = [];
  const ended: string[] = [];
  let closed = 0;
  const term = (pid: number): AttachedTerminal => {
    const fs: Array<(e: AttachExit) => void> = [];
    return { pid: Promise.resolve(pid), show: () => undefined, close: () => void (closed++, fs.forEach((f) => f({ by: "closed" }))), onClosed: (f) => void fs.push(f) };
  };
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => term(4321),
    status: () => undefined,
    log: (l) => void logs.push(l),
    window: "w-now",
    records: { get: () => records, set: (v) => void (records = v) },
    terminalState: () => "runs",
    reconnected: async (pid) => term(pid),
    endOwn: (pid, session, start) => (ended.push(`${pid} ${session}${start ? ` @${start}` : ""}`), "ended"),
    startOf: (pid) => (pid === 4321 ? "77" : undefined),
  }, () => undefined, async () => undefined);
  await t.init();
  await t.takenUp;
  await t.attach("a", "a");
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(records["a"], { pid: 4321, start: "77", window: "w-now", name: "a" });
  assert.ok(logs.includes("session a: its terminal runs as process 4321 (recorded)"));
  t.dispose();
  assert.deepEqual(ended, ["4321 a @77"], "only the terminal this activation started");
  assert.equal(closed, 2);
  assert.ok(logs.includes("session a: the window closes: ending process 4321"), "said before");
  assert.ok(logs.includes("session a: the window closes: process 4321: ended"), "and after");
  assert.ok(logs.includes("session back: the window closes: its attach terminal (adopted) was closed"));
  assert.ok(logs.includes("session terminals: the window closes: records written"));
  assert.ok(logs.includes("session terminals: the window closes: done (a 4321 ended)"));
  assert.deepEqual(Object.keys(records).sort(), ["a", "back"], "kept: the next start drops each one whose process is gone");
  assert.equal(t.isAttached("a"), false);
});

test("attach terminal processes: the wrapper's exact argv is its session's attach line; this window's own is ended without a command-line check, by its group, else it and its children", () => {
  const killed: string[] = [];
  const proc = (line: string | undefined, o: { group?: boolean; start?: string; children?: number[] } = {}): ProcAccess => ({
    cmdline: () => line,
    readable: () => true,
    kill: (pid) => void killed.push(`pid ${pid}`),
    killGroup: (g) => {
      if (o.group === false) throw new Error("ESRCH");
      killed.push(`group ${g}`);
    },
    children: () => o.children ?? [],
    start: () => (line === undefined ? undefined : (o.start ?? "5")),
  });
  // exactly what ps showed for the wrapper in the window's container
  const wrapper = ["/bin/sh", "-c", '"$0" "$@" 2>"$KTON_ATTACH_ERR"; echo $? >"$KTON_ATTACH_ERR.code"; exit 0', "/opt/kton/bin/cockpit", "session", "attach", "g6-throwaway", ""].join("\0");
  assert.equal(attachRuns(1946, "g6-throwaway", proc(wrapper)), true, "the NUL-separated argv, with its trailing NUL");
  assert.equal(attachRuns(1946, "g6-other", proc(wrapper)), false);
  assert.equal(attachRuns(1946, "g6-throwaway", proc("vim\0g6-throwaway\0")), false, "a reused pid");
  assert.deepEqual(killed, [], "the check ends nothing");
  assert.deepEqual(endOwnAttach(1946, proc(wrapper), "5"), { ended: "ended", signalled: ["group 1946"] });
  assert.deepEqual(endOwnAttach(1946, proc("anything\0at all\0"), "5").ended, "ended", "its own pid: the command line is not checked");
  killed.length = 0;
  assert.deepEqual(endOwnAttach(1946, proc(wrapper, { group: false, children: [1948] })), { ended: "ended", signalled: ["1946", "1948"], error: "group 1946: ESRCH" }, "no group: the wrapper, then its child (the attach client); the group's error is kept for the log");
  assert.deepEqual(killed, ["pid 1946", "pid 1948"]);
  killed.length = 0;
  assert.deepEqual(endOwnAttach(1946, proc(wrapper, { start: "6" }), "5"), { ended: "other", signalled: [] }, "another start time: a reused pid, left alone");
  assert.deepEqual(endOwnAttach(1946, proc(undefined), "5").ended, "gone");
  assert.deepEqual(killed, []);
  assert.equal(groupOfStat("1946 (sh) S 1900 1946 1946 0"), 1946);
  assert.equal(parentOfStat("1948 (tmux: client) S 1946 1946 1946 0"), 1946, "a name with spaces and parentheses");
});

test("the window closes: the processes are ended first, before the records file, the log and the close (the host may exit at once)", async () => {
  const order: string[] = [];
  let records: AttachRecords = {};
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: (o) => ({ pid: Promise.resolve(o.name === "a" ? 4321 : 4322), show: () => undefined, close: () => void order.push(`close ${o.name}`), onClosed: () => undefined }),
    status: () => undefined,
    log: (l) => void (/window closes/.test(l) ? order.push("log") : undefined),
    window: "w",
    records: { get: () => records, set: (v) => void (order.push(`records ${Object.keys(v).join(",") || "none"}`), (records = v)) },
    endOwn: (pid) => (order.push(`end ${pid}`), "ended"),
  }, () => undefined, async () => undefined);
  await t.init();
  await t.attach("a", "a");
  await t.attach("b", "b");
  await new Promise((r) => setImmediate(r));
  order.length = 0;
  const r = t.dispose() as unknown;
  assert.equal(r, undefined, "synchronous: nothing to await");
  const at = (x: string) => order.indexOf(x);
  assert.ok(at("end 4321") >= 0 && at("end 4322") >= 0);
  assert.ok(at("records a,b") > at("end 4322"), `the records after every end: ${order.join(", ")}`);
  assert.ok(at("close a") > at("records a,b") && at("close b") > at("close a"), "the terminals close last");
  assert.equal(order[0], "log", "the step is said before it is done");
  assert.equal(order.at(-1), "log", "and done is said at the end");
});

test("recorded attach terminals in other activations' files: a gone one is dropped from its file, an adopted one moves into this window's own, one left running stays where it is", async () => {
  const files: Record<string, AttachRecords> = { old: { back: { pid: 900, window: "old" }, gone: { pid: 901, window: "old" } }, tab1: { live: { pid: 6831, window: "tab1" } }, now: {} };
  const alive: Record<string, string> = { old: new Date(1000).toISOString(), tab1: new Date(1000).toISOString() };
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ show: () => undefined, close: () => undefined, onClosed: () => undefined }),
    status: () => undefined,
    log: () => undefined,
    window: "now",
    records: {
      get: () => files["now"] ?? {},
      set: (v) => void (files["now"] = v),
      earlier: () => Object.entries(files).filter(([f]) => f !== "now").flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: alive[from] }))),
      dropEarlier: (from, key) => {
        const { [key]: _gone, ...rest } = files[from] ?? {};
        if (Object.keys(rest).length) files[from] = rest;
        else delete files[from];
      },
    },
    terminalState: (pid) => (pid !== 901 ? "runs" : "gone"),
    reconnected: async (pid) => (pid === 900 ? { show: () => undefined, close: () => undefined, onClosed: () => undefined } : undefined),
    now: () => 1000,
  }, () => undefined, async () => undefined);
  await t.init();
  await t.takenUp;
  assert.deepEqual(files, { tab1: { live: { pid: 6831, window: "tab1" } }, now: { back: { pid: 900, window: "now" } } }, "the other window's live record is left in its own file");
  assert.equal(t.isAttached("back"), true);
  assert.equal(t.isAttached("live"), false);
});

test("a terminal of this activation closed while its process may run on (a window that goes closes its terminals first): its process is ended and its record kept until a start sees it gone", async () => {
  let records: AttachRecords = {};
  const ended: string[] = [];
  const fs: Array<(e: AttachExit) => void> = [];
  const logs: string[] = [];
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ pid: Promise.resolve(1946), show: () => undefined, close: () => undefined, onClosed: (f) => void fs.push(f) }),
    status: () => undefined,
    log: (l) => void logs.push(l),
    window: "w",
    records: { get: () => records, set: (v) => void (records = v) },
    endOwn: (pid, session) => (ended.push(`${pid} ${session}`), "ended"),
    startOf: () => "5",
  }, () => undefined, async () => undefined);
  await t.init();
  await t.attach("g6", "g6", "Core · g6");
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(records, { g6: { pid: 1946, start: "5", window: "w", name: "Core · g6" } }, "recorded once the process id is known");
  fs.forEach((f) => f({ by: "closed" }));
  assert.deepEqual(ended, ["1946 g6"]);
  assert.ok(logs.includes("session g6: its terminal was closed: process 1946 signalled"));
  assert.deepEqual(Object.keys(records), ["g6"], "kept: the next start drops it once the process is gone");
  t.dispose();
  assert.deepEqual(ended, ["1946 g6"], "nothing of its own is left to end");
});

test("closed windows' attach terminals: after the adoption window, one whose window's heartbeat is stale (or that said closing) is ended and dropped; a live window's is left; looked at again at most once a minute", async () => {
  const files: Record<string, AttachRecords> = { gone: { g6: { pid: 1946, window: "gone" } }, shut: { s2: { pid: 1950, window: "shut" } }, live: { l1: { pid: 6831, window: "live" } } };
  const alive: Record<string, string> = { gone: new Date(100_000 - 31_000).toISOString(), shut: new Date(100_000 - 31_000).toISOString(), live: new Date(100_000 - 5_000).toISOString() };
  const ended: string[] = [];
  const logs: string[] = [];
  let now = 100_000;
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ show: () => undefined, close: () => undefined, onClosed: () => undefined }),
    status: () => undefined,
    log: (l) => void logs.push(l),
    window: "now",
    records: {
      get: () => ({}),
      set: () => undefined,
      earlier: () => Object.entries(files).flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: alive[from], ...(from === "shut" ? { closing: true } : {}) }))),
      dropEarlier: (from, key) => {
        const { [key]: _gone, ...rest } = files[from] ?? {};
        if (Object.keys(rest).length) files[from] = rest;
        else delete files[from];
      },
    },
    terminalState: () => "runs",
    reconnected: async () => undefined,
    endOwn: (pid, session) => (ended.push(`${pid} ${session}`), "ended"),
    now: () => now,
  }, () => undefined, async () => undefined);
  t.sweep(true);
  assert.deepEqual(ended, [], "not before the adoption window passed");
  await t.init();
  await t.takenUp;
  assert.deepEqual(ended, ["1946 g6", "1950 s2"]);
  assert.deepEqual(files, { live: { l1: { pid: 6831, window: "live" } } });
  assert.ok(logs.some((l) => l.startsWith("session g6: ended an attach terminal left by a closed window (process 1946, window gone, heartbeat")));
  assert.ok(logs.some((l) => l.startsWith("session s2: ended an attach terminal left by a closed window (process 1950, window shut, closing)")));
  assert.ok(logs.some((l) => l.startsWith("session l1: left running: attach terminal, process 6831: window live is alive")));
  alive["live"] = new Date(0).toISOString();
  t.sweep();
  assert.deepEqual(ended.length, 2, "within the minute: not looked at again");
  now += 60_000;
  t.sweep();
  assert.deepEqual(ended.at(-1), "6831 l1", "its heartbeat went stale: ended at the next look");
});

test("a closing window's attach terminal is not ended while a reload may still adopt it: 5 s after its closing write it is left, 31 s after it is ended", async () => {
  const files: Record<string, AttachRecords> = { shut: { s2: { pid: 1950, window: "shut" } } };
  const closedAt = 100_000;
  const ended: string[] = [];
  const logs: string[] = [];
  let now = closedAt + 5_000;
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ show: () => undefined, close: () => undefined, onClosed: () => undefined }),
    status: () => undefined,
    log: (l) => void logs.push(l),
    window: "now",
    records: {
      get: () => ({}),
      set: () => undefined,
      earlier: () => Object.entries(files).flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: new Date(closedAt).toISOString(), closing: true }))),
      dropEarlier: (from) => void delete files[from],
    },
    terminalState: () => "runs",
    reconnected: async () => undefined,
    endOwn: (pid, session) => (ended.push(`${pid} ${session}`), "ended"),
    lookMs: () => 1_000,
    now: () => now,
  }, () => undefined, async () => undefined);
  await t.init();
  await t.takenUp;
  assert.deepEqual(ended, [], "closing 5 s ago");
  assert.ok(logs.some((l) => l.startsWith("session s2: left running: attach terminal, process 1950: window shut closed at")));
  now = closedAt + 6_000;
  t.sweep();
  assert.deepEqual(ended, [], "6 s, looked at again after 1 s: still left");
  now = closedAt + 31_000;
  t.sweep();
  assert.deepEqual(ended, ["1950 s2"], "31 s: ended");
});

test("an attach terminal adopted here stays in its live window's file (that file is not rewritten): the sweep never ends it as that window's", async () => {
  const files: Record<string, AttachRecords> = { old: { back: { pid: 900, window: "old" } }, now: {} };
  let alive = new Date(1000).toISOString();
  const ended: string[] = [];
  let now = 1000;
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ show: () => undefined, close: () => undefined, onClosed: () => undefined }),
    status: () => undefined,
    log: () => undefined,
    window: "now",
    records: {
      get: () => files["now"] ?? {},
      set: (v) => void (files["now"] = v),
      earlier: () => Object.entries(files).filter(([f]) => f !== "now").flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive }))),
      // a live window's file: left as it is
      dropEarlier: (from, key) => {
        if (now - Date.parse(alive) <= 30_000) return;
        const { [key]: _gone, ...rest } = files[from] ?? {};
        files[from] = rest;
      },
    },
    terminalState: () => "runs",
    reconnected: async (pid) => (pid === 900 ? { show: () => undefined, close: () => undefined, onClosed: () => undefined } : undefined),
    endOwn: (pid, session) => (ended.push(`${pid} ${session}`), "ended"),
    now: () => now,
  }, () => undefined, async () => undefined);
  await t.init();
  await t.takenUp;
  assert.equal(t.isAttached("back"), true);
  assert.deepEqual(files["old"], { back: { pid: 900, window: "old" } }, "left in the live window's file");
  alive = new Date(0).toISOString();
  now += 120_000;
  t.sweep();
  assert.deepEqual(ended, [], "this window's own terminal is not ended");
  assert.deepEqual(files["old"], {}, "its stale copy dropped once that window is gone");
});

test("attach: a terminal whose process exits at once with an error shows the error (an error message, the status bar and the log), whatever its exit code; a later end with code 0 is a detach", async () => {
  const errors: string[] = [];
  const statuses: string[] = [];
  const logs: string[] = [];
  let now = 1000;
  const terms: Array<{ closed: number; end(e: AttachExit): void }> = [];
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => {
      const fs: Array<(e: AttachExit) => void> = [];
      const rec = { closed: 0, end: (e: AttachExit) => fs.forEach((f) => f(e)) };
      terms.push(rec);
      return { show: () => undefined, close: () => void (rec.closed++, rec.end({ by: "closed" })), onClosed: (f) => void fs.push(f) };
    },
    status: (x) => void statuses.push(x),
    error: (x) => void errors.push(x),
    log: (l) => void logs.push(l),
    now: () => now,
  }, () => undefined, async () => undefined);
  await t.init();
  await t.attach("a", "a");
  now += 300;
  terms[0]?.end({ by: "process", code: 1, error: "no session a (stopped)" });
  assert.deepEqual(errors, ["Can't attach a: no session a (stopped)"]);
  assert.deepEqual(statuses, ["Can't attach a: no session a (stopped)"]);
  assert.ok(logs.some((l) => l === "session a: attach failed: Can't attach a: no session a (stopped)"));
  assert.equal(terms[0]?.closed, 1, "no dead terminal left");
  assert.equal(t.isAttached("a"), false);
  // exit code 0 but an error line at once: failed too
  await t.attach("a", "a");
  now += 200;
  terms[1]?.end({ by: "process", code: 0, error: "can't find session: a" });
  assert.equal(errors[1], "Can't attach a: can't find session: a");
  // a terminal that ran a while and ends with 0 (a detach): nothing said
  await t.attach("a", "a");
  now += 60_000;
  terms[2]?.end({ by: "process", code: 0, error: "[detached]" });
  assert.equal(errors.length, 2);
});

// A host without /proc (macOS): no process can be read, so a recorded attach process is "unknown": kept, never ended, never idle.
const NO_PROC: ProcAccess = { cmdline: () => undefined, readable: () => false, kill: () => assert.fail("nothing is ended by a check"), start: () => undefined };
const WRAPPER = (session: string): string => ["/bin/sh", "-c", "x", "/opt/kton/bin/cockpit", "session", "attach", session, ""].join("\0");

test("no /proc: an attach process is unknown, never runs; with /proc its state is as before", () => {
  assert.equal(attachState(1946, "g6", NO_PROC), "unknown");
  assert.equal(attachState(1946, "g6", NO_PROC, "5"), "unknown");
  assert.equal(attachRuns(1946, "g6", NO_PROC), false, "never said to run");
  assert.equal(attachState(1, "g6", NO_PROC), "other");
  assert.equal(attachState(1946, "", NO_PROC), "other");
  const linuxLike = (line: string | undefined, start = "5"): ProcAccess => ({ cmdline: () => line, readable: () => true, kill: () => undefined, start: () => (line === undefined ? undefined : start) });
  assert.equal(attachState(1946, "g6", linuxLike(WRAPPER("g6"))), "runs");
  assert.equal(attachState(1946, "g6", linuxLike(WRAPPER("g6")), "5"), "runs");
  assert.equal(attachState(1946, "g6", linuxLike(WRAPPER("g6"), "6"), "5"), "other", "a reused pid");
  assert.equal(attachState(1946, "g6", linuxLike("vim\0g6\0")), "other");
  assert.equal(attachState(1946, "g6", linuxLike(undefined)), "gone");
});

test("the heartbeat keeps this window's attach records while their process runs or cannot be read; a gone or reused pid drops them", () => {
  const dir = join(mkdtempSync(join(tmpdir(), "kton-attrec-")), "session-records");
  const own = activationRecords<{ pid: number; start?: string; window: string }>(() => dir, () => "/w/repo", "attach", "act1");
  own.set({ g6: { pid: 1946, window: "act1" }, h7: { pid: 1947, window: "act1" } });
  // the beat as the extension runs it, on a host without /proc
  own.beat((session, r) => ownRecordKept(attachState(r.pid, session, NO_PROC, r.start)));
  assert.deepEqual(Object.keys(own.get()), ["g6", "h7"], "no /proc: every record stays");
  const linuxLike: ProcAccess = { cmdline: (pid) => (pid === 1946 ? WRAPPER("g6") : undefined), readable: () => true, kill: () => undefined, start: () => undefined };
  own.beat((session, r) => ownRecordKept(attachState(r.pid, session, linuxLike, r.start)));
  assert.deepEqual(Object.keys(own.get()), ["g6"], "with /proc, as before");
});

test("no /proc: earlier windows' attach terminals are never ended; a reconnected one is adopted, one not here is kept while its window lives, a closed window's record is dropped once the adoption window passed", async () => {
  const files: Record<string, AttachRecords> = { prev: { back: { pid: 900, window: "prev" } }, live: { l1: { pid: 6831, window: "live" } }, gone: { g6: { pid: 1946, window: "gone" } }, now: {} };
  let now = 100_000;
  const alive: Record<string, string> = { prev: new Date(now).toISOString(), live: new Date(now - 5_000).toISOString(), gone: new Date(now - 31_000).toISOString() };
  const ended: string[] = [];
  const logs: string[] = [];
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ show: () => undefined, close: () => undefined, onClosed: () => undefined }),
    status: () => undefined,
    log: (l) => void logs.push(l),
    window: "now",
    records: {
      get: () => files["now"] ?? {},
      set: (v) => void (files["now"] = v),
      earlier: () => Object.entries(files).filter(([f]) => f !== "now").flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: alive[from], ...(from === "prev" ? { closing: true } : {}) }))),
      dropEarlier: (from, key) => {
        const { [key]: _gone, ...rest } = files[from] ?? {};
        if (Object.keys(rest).length) files[from] = rest;
        else delete files[from];
      },
    },
    terminalState: (pid, session, start) => attachState(pid, session, NO_PROC, start),
    reconnected: async (pid) => (pid === 900 ? { show: () => undefined, close: () => undefined, onClosed: () => undefined } : undefined),
    endOwn: (pid, session) => (ended.push(`${pid} ${session}`), "ended"),
    now: () => now,
  }, () => undefined, async () => undefined);
  await t.init();
  await t.takenUp;
  assert.equal(t.isAttached("back"), true, "a reload's reconnected terminal is adopted");
  assert.ok(logs.includes("session back: attach terminal, process 900: its state cannot be read here, reconnected in this window: adopted"));
  assert.ok(logs.includes("session l1: left running: attach terminal, process 6831, its state cannot be read here, not in this window: left as it is"));
  assert.deepEqual(ended, [], "nothing ended");
  assert.deepEqual(files, { live: { l1: { pid: 6831, window: "live" } }, now: { back: { pid: 900, window: "now" } } }, "the live window's record stays; the closed one's goes, unended");
  assert.ok(logs.includes("session g6: left as it is: attach terminal, process 1946 (window gone): its state cannot be read here; its record is dropped"));
  // the live window goes silent: its record goes the same way at a later look, still never ended
  alive["live"] = new Date(0).toISOString();
  now += 60_000;
  t.sweep();
  assert.deepEqual(ended, []);
  assert.deepEqual(files, { now: { back: { pid: 900, window: "now" } } });
});

test("no /proc: this window's own attach terminal is still ended as the window closes (the pid is its own)", async () => {
  let records: AttachRecords = {};
  const ended: string[] = [];
  const killed: string[] = [];
  const noProcKill: ProcAccess = { ...NO_PROC, kill: (pid) => void killed.push(`pid ${pid}`), killGroup: (g) => void killed.push(`group ${g}`) };
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ pid: Promise.resolve(4321), show: () => undefined, close: () => undefined, onClosed: () => undefined }),
    status: () => undefined,
    log: () => undefined,
    window: "w",
    records: { get: () => records, set: (v) => void (records = v) },
    terminalState: (pid, session, start) => attachState(pid, session, NO_PROC, start),
    endOwn: (pid, session, start) => (ended.push(`${pid} ${session}`), endOwnAttach(pid, noProcKill, start).ended),
  }, () => undefined, async () => undefined);
  await t.init();
  await t.attach("a", "a");
  await new Promise((r) => setImmediate(r));
  t.dispose();
  assert.deepEqual(ended, ["4321 a"]);
  assert.deepEqual(killed, ["group 4321"]);
});

// ---- a session of another machine (the session list with --machines): its own terminal, the module's attach names the machine

test("another machine's session: its terminal runs the attach with --machine, apart from this PC's session of the same name", async () => {
  const opened: Array<readonly string[]> = [];
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), (name, machine) => ({ argv: ["/opt/bin/cockpit", "session", "attach", name, ...(machine !== undefined ? ["--machine", machine] : [])], env: {} }), {
    openTerminal: (o) => (opened.push(o.argv), { show: () => undefined, close: () => undefined, onClosed: () => undefined }),
    status: () => undefined,
    log: () => undefined,
  }, () => undefined, async () => undefined);
  await t.init();
  await t.attach("a", "a", "a @buildhost", "buildhost");
  assert.deepEqual(opened, [["/opt/bin/cockpit", "session", "attach", "a", "--machine", "buildhost"]]);
  assert.equal(t.isAttached("a", "buildhost"), true, "counts as attached, as locally");
  assert.equal(t.isAttached("a"), false, "this PC's session of the same name is not");
  await t.attach("a", "a");
  assert.deepEqual(opened[1], ["/opt/bin/cockpit", "session", "attach", "a"], "this PC's: no flag");
  assert.equal(await t.detach("a", "buildhost"), true);
  assert.equal(t.isAttached("a"), true, "detaching the other machine's leaves this PC's");
  assert.equal(attachCli("a", "buildhost"), "cockpit session attach a --machine buildhost");
  assert.equal(attachCli("a"), "cockpit session attach a");
  assert.equal(attachKey("a", "buildhost"), "a@buildhost");
  assert.deepEqual(splitAttachKey("a@buildhost"), { session: "a", machine: "buildhost" });
  assert.deepEqual(splitAttachKey("a"), { session: "a" });
});

test("attachState reads an other machine's key: its attach must name that machine; this PC's key never matches a remote attach", () => {
  const proc = (line: string): ProcAccess => ({ cmdline: () => line, readable: () => true, kill: () => undefined, start: () => undefined });
  const remote = [...WRAPPER("a").split("\0").slice(0, -1), "--machine", "buildhost", ""].join("\0");
  assert.equal(attachState(1946, "a@buildhost", proc(remote)), "runs");
  assert.equal(attachState(1946, "a@other", proc(remote)), "other");
  assert.equal(attachState(1946, "a", proc(remote)), "other");
  assert.equal(attachState(1946, "a@buildhost", proc(WRAPPER("a"))), "other");
  assert.equal(attachState(1946, "a", proc(WRAPPER("a"))), "runs");
});

test("the attach terminal runs its line through /bin/sh with an error file on POSIX, and directly on Windows", () => {
  const argv = ["/opt/cockpit", "session", "attach", "a", "--machine", "buildhost"];
  const posix = attachShell("linux", argv, "/tmp/x.err");
  assert.equal(posix.shellPath, "/bin/sh");
  assert.equal(posix.shellArgs[0], "-c");
  assert.deepEqual(posix.shellArgs.slice(2), argv);
  assert.equal(posix.errFile, "/tmp/x.err");
  const win = attachShell("win32", ["C:\\kton\\cockpit.exe", "session", "attach", "a", "--machine", "buildhost"], "C:\\t\\x.err");
  assert.deepEqual(win, { shellPath: "C:\\kton\\cockpit.exe", shellArgs: ["session", "attach", "a", "--machine", "buildhost"] });
});
