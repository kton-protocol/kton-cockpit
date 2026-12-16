// A session shown in a terminal of this window (a click on its row): `cockpit session attach <name>` itself in a terminal named
// after the session, opened at once (no round trip first), one per session, a failed attach said in the status bar, and detach
// before Open in a tab.
import { test } from "node:test";
import assert from "node:assert/strict";
import { SessionTerminals, attachCli, type AttachCalls, type AttachExit, type AttachedTerminal } from "../src/sessions/attach.js";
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
