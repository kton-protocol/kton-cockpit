// A session shown in a terminal of this window (a click on its row): the module's attach line in a terminal named after the
// session, one per session, a refusal or a failed line said in the status bar, and detach before Open in a tab.
import { test } from "node:test";
import assert from "node:assert/strict";
import { SessionTerminals, attachCli, type AttachCalls, type AttachExit, type AttachedTerminal } from "../src/sessions/attach.js";
import { parseAttachArgv, sessionHelpHasAttach } from "../src/transport/cli.js";
import { SESSION_ATTACH_UNAVAILABLE, TransportError, cockpitHasSessionAttach } from "../src/transport/port.js";

function harness(calls: AttachCalls) {
  const opened: Array<{ name: string; argv: readonly string[]; env: Readonly<Record<string, string>>; cwd?: string }> = [];
  const terms: Array<{ shown: number; closed: number; end(exit: AttachExit): void }> = [];
  const statuses: string[] = [];
  const logs: string[] = [];
  let changed = 0;
  const t = new SessionTerminals(() => calls, {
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
const line = { argv: ["tmux", "-L", "kton", "attach", "-t", "=a"], env: { KTON_HOME: "/h" }, cwd: "/w" };

test("attach: only offered when the module has attach; the line it prints runs in a terminal named after the session, with the cockpit's env and folder", async () => {
  const asked: string[] = [];
  const h = harness({ sessionAttachAvailable: async () => true, sessionAttach: async (n) => (asked.push(n), { ok: true, value: line }) });
  assert.equal(h.t.available(), false, "not before the answer");
  assert.equal(await h.t.init(), true);
  assert.equal(h.t.available(), true);
  await h.t.attach("a", "a");
  assert.deepEqual(asked, ["a"]);
  assert.deepEqual(h.opened, [{ name: "a", ...line }]);
  assert.equal(h.t.isAttached("a"), true);
  assert.ok(h.changed() >= 1, "the rows say attached");
  assert.equal(attachCli("a"), "cockpit session attach a");
  const none = harness({ sessionAttachAvailable: async () => false, sessionAttach: async () => ({ ok: true, value: line }) });
  assert.equal(await none.t.init(), false);
  assert.match(none.logs[0] ?? "", /not offered/);
});

test("attach: a second click shows the terminal already attached, never a second one", async () => {
  const h = harness({ sessionAttachAvailable: async () => true, sessionAttach: async () => ({ ok: true, value: line }) });
  await h.t.init();
  await h.t.attach("a", "a");
  await h.t.attach("a", "a");
  assert.equal(h.opened.length, 1);
  assert.equal(h.terms[0]?.shown, 1);
});

test("attach: a refusal or an error of the module is said in the status bar and opens nothing", async () => {
  const h = harness({ sessionAttachAvailable: async () => true, sessionAttach: async () => ({ ok: false, refusal: { code: "session.unknown", reason: "no session x" } }) });
  await h.t.init();
  await h.t.attach("x", "x");
  assert.deepEqual(h.statuses, ["Can't attach x: no session x"]);
  assert.equal(h.opened.length, 0);
  const e = harness({ sessionAttachAvailable: async () => true, sessionAttach: async () => { throw new TransportError("session.tmux: tmux is not on PATH", 1, ""); } });
  await e.t.init();
  await e.t.attach("x", "x");
  assert.deepEqual(e.statuses, ["Can't attach x: session.tmux: tmux is not on PATH"]);
  const u = harness({ sessionAttachAvailable: async () => true, sessionAttach: async () => ({ ok: false, refusal: { code: SESSION_ATTACH_UNAVAILABLE, reason: "-" } }) });
  await u.t.attach("x", "x");
  assert.deepEqual(u.statuses, ["Can't attach x: this cockpit has no session attach"]);
});

test("attach: a line that ends with an error (a stopped session: can't find session) says its error in the status bar and closes the terminal; a person closing it says nothing", async () => {
  const h = harness({ sessionAttachAvailable: async () => true, sessionAttach: async () => ({ ok: true, value: line }) });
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
  const h = harness({ sessionAttachAvailable: async () => true, sessionAttach: async () => ({ ok: true, value: line }) });
  await h.t.init();
  assert.equal(await h.t.detach("a"), false);
  await h.t.attach("a", "a");
  assert.equal(await h.t.detach("a"), true);
  assert.equal(h.terms[0]?.closed, 1);
  assert.equal(h.t.isAttached("a"), false);
  assert.deepEqual(h.statuses, [], "closing it is no error");
});

test("the session module's attach: found in session help; --print's answer must be a non-empty list of strings", () => {
  assert.equal(sessionHelpHasAttach({ stdout: "  attach <name> [--print] [--home H]: show it in this terminal\n", stderr: "" }), true);
  assert.equal(sessionHelpHasAttach({ stdout: "  cockpit session attach     <name> [--print]\n", stderr: "" }), true);
  assert.equal(sessionHelpHasAttach({ stdout: "  list\n  open <name>: … attached …\n", stderr: "" }), false);
  assert.deepEqual(parseAttachArgv(["tmux", "attach", "-t", "=a"]), ["tmux", "attach", "-t", "=a"]);
  for (const bad of [[], [""], "tmux attach", [1], null]) assert.throws(() => parseAttachArgv(bad));
});

test("the feature words session.attach or session.open say the module has attach (no session help asked then)", () => {
  assert.equal(cockpitHasSessionAttach(JSON.stringify({ features: ["session.attach"] })), true);
  assert.equal(cockpitHasSessionAttach(JSON.stringify({ features: ["runs", "session.open"] })), true);
  assert.equal(cockpitHasSessionAttach(JSON.stringify({ features: ["runs"] })), false);
});
