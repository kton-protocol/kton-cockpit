// A session shown in a terminal of this window (a click on its row): `cockpit session attach <name>` itself in a terminal named
// after the session, opened at once (no round trip first), one per session, a failed attach said in the status bar, and detach
// before Open in a tab.
import { test } from "node:test";
import assert from "node:assert/strict";
import { SessionTerminals, attachCli, type AttachCalls, type AttachExit, type AttachedTerminal, type AttachRecords } from "../src/sessions/attach.js";
import { attachRuns, endOwnAttach, groupOfStat, type ProcAccess } from "../src/sessions/end-process.js";
import { sessionHelpHasAttach } from "../src/transport/cli.js";
import { cockpitHasSessionAttach } from "../src/transport/port.js";

const lineOf = (name: string) => ({ argv: ["/opt/bin/cockpit", "session", "attach", name], env: { KTON_HOME: "/h" }, cwd: "/w" });

function harness(calls: AttachCalls) {
  const opened: Array<{ name: string; argv: readonly string[]; env: Readonly<Record<string, string>>; cwd?: string }> = [];
  const terms: Array<{ shown: number; closed: number; end(exit: AttachExit): void }> = [];
  const statuses: string[] = [];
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
    log: (l) => void logs.push(l),
  }, () => void changed++, async () => undefined);
  return { t, opened, terms, statuses, logs, changed: () => changed };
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
    terminalRuns: (pid, session, start) => (checked.push(`${pid} ${session}${start ? ` @${start}` : ""}`), pid !== 901),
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

test("the window closes: the attach terminals this activation started are closed and their processes ended (the pid is ours); an adopted one is only closed", async () => {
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
    terminalRuns: () => true,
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
  assert.ok(logs.includes("session a: the window closes: its attach terminal (process 4321) was ended (the lane keeps running)"));
  assert.ok(logs.includes("session back: the window closes: its attach terminal was closed"));
  assert.deepEqual(records, {});
  assert.equal(t.isAttached("a"), false);
});

test("attach terminal processes: runs only while its command line is that session's attach line; this window's own is ended with its process group when it leads one", () => {
  const killed: string[] = [];
  const proc = (line: string | undefined, group: number | undefined, start = "5"): ProcAccess => ({ cmdline: () => line, readable: () => true, kill: (pid) => void killed.push(`pid ${pid}`), killGroup: (g) => void killed.push(`group ${g}`), group: () => group, start: () => start });
  const wrapper = ["/bin/sh", "-c", "script", "/opt/bin/cockpit", "session", "attach", "core-1"].join("\0");
  assert.equal(attachRuns(900, "core-1", proc(wrapper, 900)), true);
  assert.equal(attachRuns(900, "core-2", proc(wrapper, 900)), false, "another session's attach");
  assert.equal(attachRuns(900, "core-1", proc("vim\0core-1", 900)), false, "a reused pid");
  assert.equal(attachRuns(900, "core-1", proc(wrapper, 900, "6"), "5"), false, "another start time");
  assert.equal(attachRuns(900, "core-1", proc(undefined, undefined)), false);
  assert.deepEqual(killed, [], "the check ends nothing");
  assert.equal(endOwnAttach(900, "core-1", proc(wrapper, 900)), "ended");
  assert.equal(endOwnAttach(900, "core-1", proc(wrapper, 12)), "ended");
  assert.deepEqual(killed, ["group 900", "pid 900"], "the group (wrapper and client) when the wrapper leads it, else the wrapper");
  assert.equal(endOwnAttach(900, "core-1", proc("vim\0", 900)), "other");
  assert.equal(endOwnAttach(900, "core-1", proc(undefined, undefined)), "gone");
  assert.equal(groupOfStat("900 (sh) S 1 900 900 0"), 900);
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
  assert.deepEqual(order, ["end 4321", "end 4322", "records none", "log", "log", "close a", "close b"]);
});
