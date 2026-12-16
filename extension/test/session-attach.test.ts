// A session shown in a terminal of this window (a click on its row): `cockpit session attach <name>` itself in a terminal named
// after the session, opened at once (no round trip first), one per session, a failed attach said in the status bar, and detach
// before Open in a tab.
import { test } from "node:test";
import assert from "node:assert/strict";
import { SessionTerminals, attachCli, type AttachCalls, type AttachExit, type AttachedTerminal, type AttachRecords } from "../src/sessions/attach.js";
import { endAttachTerminal, groupOfStat, untilGone, type ProcAccess } from "../src/sessions/end-process.js";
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

test("orphaned attach terminals: each is recorded with its process and window; the next start ends another window's (its client with it), keeps its own; a closed window ends its own", async () => {
  let records: AttachRecords = { old: { pid: 900, start: "5", window: "w-old" }, gone: { pid: 901, window: "w-old" }, mine: { pid: 902, window: "w-now" } };
  const endedCalls: string[] = [];
  const logs: string[] = [];
  const fs: Array<(e: AttachExit) => void> = [];
  let closed = 0;
  const t = new SessionTerminals(() => ({ sessionAttachAvailable: async () => true }), lineOf, {
    openTerminal: () => ({ pid: Promise.resolve(4321), show: () => undefined, close: () => void (closed++, fs.forEach((f) => f({ by: "closed" }))), onClosed: (f) => void fs.push(f) }),
    status: () => undefined,
    log: (l) => void logs.push(l),
    window: "w-now",
    records: { get: () => records, set: (v) => void (records = v) },
    endTerminal: (pid, session, start) => (endedCalls.push(`${pid} ${session}${start ? ` @${start}` : ""}`), pid === 901 ? "gone" : "ended"),
    startOf: (pid) => (pid === 4321 ? "77" : undefined),
  }, () => undefined, async () => undefined);
  await t.init();
  assert.deepEqual(endedCalls, ["900 old @5", "901 gone"], "this window's own record is left");
  assert.ok(logs.includes("session old: ended an orphaned attach terminal of old left by a closed window (process 900)"));
  assert.ok(logs.includes("session gone: the attach terminal a closed window left (process 901) was gone already"));
  assert.deepEqual(Object.keys(records), ["mine"]);
  await t.attach("a", "a");
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(records["a"], { pid: 4321, start: "77", window: "w-now" });
  t.dispose();
  assert.deepEqual(endedCalls.at(-1), "4321 a @77");
  assert.equal(closed, 1);
  assert.ok(logs.includes("session a: the window closes: ended its attach terminal (process 4321)"));
  assert.equal(records["a"], undefined);
});

test("orphaned attach terminals: only a process still running that session's attach line is ended, with its process group when it leads one", () => {
  const killed: string[] = [];
  const proc = (line: string | undefined, group: number | undefined, start = "5"): ProcAccess => ({ cmdline: () => line, readable: () => true, kill: (pid) => void killed.push(`pid ${pid}`), killGroup: (g) => void killed.push(`group ${g}`), group: () => group, start: () => start });
  const wrapper = ["/bin/sh", "-c", "script", "/opt/bin/cockpit", "session", "attach", "core-1"].join("\0");
  assert.equal(endAttachTerminal(900, "core-1", proc(wrapper, 900)), "ended");
  assert.equal(endAttachTerminal(900, "core-1", proc(wrapper, 12)), "ended");
  assert.deepEqual(killed, ["group 900", "pid 900"], "the group (wrapper and client) when the wrapper leads it, else the wrapper");
  assert.equal(endAttachTerminal(900, "core-2", proc(wrapper, 900)), "other", "another session's attach");
  assert.equal(endAttachTerminal(900, "core-1", proc("vim\0core-1", 900)), "other", "a reused pid");
  assert.equal(endAttachTerminal(900, "core-1", proc(wrapper, 900, "6"), "5"), "other", "another start time");
  assert.equal(endAttachTerminal(900, "core-1", proc(undefined, undefined)), "gone");
  assert.equal(groupOfStat("900 (sh) S 1 900 900 0"), 900);
});

test("a process ended is waited for until it is gone, at most the given time", async () => {
  let alive = 2;
  const p: ProcAccess = { cmdline: () => (alive-- > 0 ? "x" : undefined), readable: () => true, kill: () => undefined, start: () => "1" };
  assert.equal(await untilGone(5, 1000, p, undefined, async () => undefined), true);
  const stuck: ProcAccess = { ...p, cmdline: () => "x" };
  assert.equal(await untilGone(5, 300, stuck, undefined, async () => undefined), false);
});
