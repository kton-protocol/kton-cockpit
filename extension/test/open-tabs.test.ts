import { test } from "node:test";
import assert from "node:assert/strict";
import { OpenTabs, QUICK_EXIT_S, keptWakes, refusedOpenText, type Ended, type OpenedTab, type SessionTabCalls, type TabExit, type TabHost, type TabRecords } from "../src/sessions/open-tabs.js";
import { endIfMarked, startOf, startOfStat, type ProcAccess } from "../src/sessions/end-process.js";
import { parseSessionOpened, sessionHelpHasOpen, sessionRefusal } from "../src/transport/cli.js";
import { SESSION_OPEN_UNAVAILABLE, cockpitHasSessionOpen, type Outcome, type SessionOpened } from "../src/transport/port.js";

const OPENED: SessionOpened = { dir: "/work/lane-a", id: "c0ffee", program: "agent", args: ["--resume", "c0ffee"] };

function fake(over: Partial<{ open: Outcome<SessionOpened>; release: Outcome<unknown>; records: TabRecords; ends: Record<number, Ended>; chat: "opens" | "none" | "throws"; adopt: boolean }> = {}) {
  const calls: string[] = [];
  const c: SessionTabCalls = {
    sessionTake: async (node, as) => (calls.push(`take ${node} --as ${as}`), { ok: true, value: { take: "t1", node, by: as, since: "now" } }),
    sessionOpen: async (name) => (calls.push(`open ${name}`), over.open ?? { ok: true, value: OPENED }),
    sessionHandover: async (name, pid) => (calls.push(`handover ${name}${pid !== undefined ? ` --wait-pid ${pid}` : ""}`), { ok: true, value: {} }),
    sessionRelease: async (node) => (calls.push(`release ${node}`), over.release ?? { ok: true, value: [] }),
  };
  const warned: string[] = [];
  const status: string[] = [];
  const tabs: Array<{ o: Parameters<TabHost["openTab"]>[0]; close: () => void; exit: (e: TabExit) => void; closed: boolean }> = [];
  const logs: string[] = [];
  const ended: string[] = [];
  const chats: Array<{ id: string; title: string; dir: string }> = [];
  const adopted: string[] = [];
  let records: TabRecords = over.records ?? {};
  let clock = 1_000_000;
  const host: TabHost = {
    openTab(o): OpenedTab {
      let onClosed: ((e: TabExit) => void) | undefined;
      const t = { o, closed: false, exit: (e: TabExit) => (t.closed = true, onClosed?.(e)), close: () => t.exit({ by: "closed" }) };
      tabs.push(t);
      return { pid: Promise.resolve(4242), close: () => t.close(), onClosed: (f) => (onClosed = f) };
    },
    warn: (s) => warned.push(s),
    status: (s) => status.push(s),
    log: (l) => logs.push(l),
    endProcess: (pid, mark, start) => (ended.push(`${pid} ${mark}${start !== undefined ? ` @${start}` : ""}`), over.ends?.[pid] ?? "ended"),
    startOf: (pid) => (pid === 4242 ? "9001" : undefined),
    records: { get: () => records, set: (v) => void (records = v) },
    ...(over.chat ? {
      openChat: async (o: { id: string; title: string; dir: string }) => {
        chats.push(o);
        if (over.chat === "throws") throw new Error("no such command");
        if (over.chat === "none") return undefined;
        let onClosed: ((e: TabExit) => void) | undefined;
        const t = { o: { title: o.title, tooltip: "", cwd: o.dir, program: "(chat)", args: [] as string[] }, closed: false, exit: (e: TabExit) => (t.closed = true, onClosed?.(e)), close: () => t.exit({ by: "closed" }) };
        tabs.push(t);
        return { pid: Promise.resolve(5151), close: () => t.close(), onClosed: (f: (e: TabExit) => void) => (onClosed = f) };
      },
    } : {}),
    ...(over.adopt !== undefined ? {
      adoptChat: (id: string, pid: number) => {
        adopted.push(`${id} ${pid}`);
        if (!over.adopt) return undefined;
        let onClosed: ((e: TabExit) => void) | undefined;
        const t = { o: { title: id, tooltip: "", cwd: "", program: "(chat)", args: [] as string[] }, closed: false, exit: (e: TabExit) => (t.closed = true, onClosed?.(e)), close: () => t.exit({ by: "closed" }) };
        tabs.push(t);
        return { pid: Promise.resolve(pid), close: () => t.close(), onClosed: (f: (e: TabExit) => void) => (onClosed = f) };
      },
    } : {}),
  };
  let changes = 0;
  const ct = new OpenTabs(() => c, host, () => "window-a", () => changes++, () => clock);
  return { ct, calls, warned, status, tabs, logs, ended, chats, adopted, records: () => records, tick: (s: number) => void (clock += s * 1000), changes: () => changes };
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

test("the feature word session.open; the old alias session-open no longer counts (cleanup 15.12.)", () => {
  assert.equal(cockpitHasSessionOpen(JSON.stringify({ features: ["runs", "session.open"] })), true);
  assert.equal(cockpitHasSessionOpen(JSON.stringify({ features: ["runs", "session-open"] })), false);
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
  // the module's real help (kton-cockpit main c96c0886): each line names the full command
  assert.equal(sessionHelpHasOpen({ stdout: "cockpit session — operator commands\n\n  cockpit session list       [--home H]: every session\n  cockpit session open       <name> [--home H]: hand its conversation to a window (JSON: dir, id, program, args)\n  cockpit session handover   <name> [--wait-pid P]\n", stderr: "" }), true);
  assert.equal(sessionHelpHasOpen({ stdout: "  cockpit session list   [--home H]: every session, running or not\n  cockpit session handover <name>: continue it in tmux; the window may open it later\n", stderr: "" }), false);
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

// the module says no as an error line (kton-cockpit main c96c0886: exit 1, "cockpit: session.busy: ..." on stderr)
test("a session module error line is a refusal with its code; other errors are not", () => {
  assert.deepEqual(sessionRefusal("cockpit: session.busy: lane-a is in a turn; left running\n"), { code: "session.busy", reason: "lane-a is in a turn; left running" });
  assert.deepEqual(sessionRefusal("cockpit: session.node-unknown: \"x\" is not a node of the tree (session tree lists them)"), { code: "session.node-unknown", reason: "\"x\" is not a node of the tree (session tree lists them)" });
  assert.equal(sessionRefusal("cockpit: open /x: permission denied"), undefined);
  assert.equal(sessionRefusal(""), undefined);
});

test("a take that throws warns and opens nothing", async () => {
  const calls: string[] = [];
  const warns: string[] = [];
  const c: SessionTabCalls = {
    sessionTake: async () => { calls.push("take"); throw new Error("cockpit timed out"); },
    sessionOpen: async (n) => (calls.push(`open ${n}`), { ok: true, value: { dir: "/d", id: "i", program: "p", args: [] } }),
    sessionRelease: async (n) => (calls.push(`release ${n}`), { ok: true, value: {} }),
  };
  const h: TabHost = { openTab: () => { throw new Error("no tab expected"); }, warn: (t) => void warns.push(t), status: () => {}, log: () => {} };
  await new OpenTabs(() => c, h, () => "window-a", () => {}).openTab("lane-x", "lane-x");
  assert.deepEqual(calls, ["take"]);
  assert.deepEqual(warns, ["Can't open lane-x now: cockpit timed out"]);
});

// against the module's real words (kton-cockpit main c96c0886): its help, its version, and a no as an error line
test("the CLI transport finds session open in the real help and turns the module's error line into the refusal words", async () => {
  const { mkdtempSync, writeFileSync, chmodSync } = await import("node:fs");
  const { join } = await import("node:path");
  const { tmpdir } = await import("node:os");
  const { CliTransport } = await import("../src/transport/cli.js");
  const { probe } = await import("./helpers.js");
  const dir = mkdtempSync(join(tmpdir(), "sessopen-"));
  writeFileSync(join(dir, "help.txt"), probe("session-help-c96c0886.stdout"));
  writeFileSync(join(dir, "version.json"), probe("version-json-c96c0886.stdout"));
  const bin = join(dir, "cockpit");
  writeFileSync(bin, [
    "#!/bin/sh",
    'd=$(dirname "$0")',
    'case "$1 $2" in',
    '  "version --json") cat "$d/version.json" ;;',
    '  "session help") cat "$d/help.txt" ;;',
    '  "session take") printf \'{"take":"t1","node":"%s","by":"%s","since":"now"}\\n\' "$3" "$5" ;;',
    '  "session open") echo "cockpit: session.busy: $3 is in a turn; left running" >&2; exit 1 ;;',
    '  "session release") printf \'{"released":"%s","free":["%s"]}\\n\' "$3" "$3" ;;',
    '  *) echo "cockpit: unknown $*" >&2; exit 1 ;;',
    "esac",
  ].join("\n") + "\n");
  chmodSync(bin, 0o755);
  const t = new CliTransport({ executable: bin, cwd: dir });
  assert.equal(await t.sessionOpenAvailable(), true);
  const opened = await t.sessionOpen("lane-a");
  assert.deepEqual(opened, { ok: false, refusal: { code: "session.busy", reason: "lane-a is in a turn; left running" } });
  const warns: string[] = [];
  const h: TabHost = { openTab: () => { throw new Error("no tab expected"); }, warn: (x) => void warns.push(x), status: () => {}, log: () => {} };
  await new OpenTabs(() => t, h, () => "window-a", () => {}).openTab("lane-a", "lane-a");
  assert.deepEqual(warns, [refusedOpenText("lane-a", "session.busy", "lane-a is in a turn; left running")]);
  assert.match(warns[0] ?? "", /it is working/);
});

// v0.5.31 (kton-cockpit #617): the session build lists session.open among its feature words, the release build has no session module.
// The word decides; session help is only the fallback for a build without it, so a word-listing build is never asked help.
test("v0.5.31: the session build's feature word offers session open without asking help; the release build offers none", async () => {
  const { mkdtempSync, writeFileSync, chmodSync, readFileSync, existsSync } = await import("node:fs");
  const { join } = await import("node:path");
  const { tmpdir } = await import("node:os");
  const { CliTransport } = await import("../src/transport/cli.js");
  const { probe } = await import("./helpers.js");
  const run = async (fixture: string) => {
    const dir = mkdtempSync(join(tmpdir(), "sessword-"));
    writeFileSync(join(dir, "version.json"), probe(fixture));
    const bin = join(dir, "cockpit");
    writeFileSync(bin, [
      "#!/bin/sh",
      'd=$(dirname "$0")',
      'echo "$*" >> "$d/calls.log"',
      'case "$1 $2" in',
      '  "version --json") cat "$d/version.json" ;;',
      // the release build: no session module, so the session verb prints its usage and fails
      '  "session help") echo "cockpit: unknown command session" >&2; exit 2 ;;',
      '  *) echo "cockpit: unknown $*" >&2; exit 1 ;;',
      "esac",
    ].join("\n") + "\n");
    chmodSync(bin, 0o755);
    const offered = await new CliTransport({ executable: bin, cwd: dir }).sessionOpenAvailable();
    const calls = existsSync(join(dir, "calls.log")) ? readFileSync(join(dir, "calls.log"), "utf8").split("\n").filter(Boolean) : [];
    return { offered, calls };
  };
  const session = await run("version-json-session-v0.5.31.stdout");
  assert.equal(session.offered, true, "cockpit-session v0.5.31 lists session.open");
  assert.deepEqual(session.calls, ["version --json"], "the word decides: session help is not asked");
  const release = await run("version-json-v0.5.31.stdout");
  assert.equal(release.offered, false, "the release build has no session module");
  assert.deepEqual(release.calls, ["version --json", "session help"], "without the word, help is the fallback, and it has none");
});

// kton-review #628: the module's `session handover` prints nothing on success; the transport takes that as done
test("a handover that prints nothing is done, not 'the answer is not JSON'; its error line is still a refusal", async () => {
  const { mkdtempSync, writeFileSync, chmodSync } = await import("node:fs");
  const { join } = await import("node:path");
  const { tmpdir } = await import("node:os");
  const { CliTransport } = await import("../src/transport/cli.js");
  const { probe } = await import("./helpers.js");
  const dir = mkdtempSync(join(tmpdir(), "handover-"));
  writeFileSync(join(dir, "help.txt"), probe("session-help-c96c0886.stdout"));
  writeFileSync(join(dir, "version.json"), probe("version-json-c96c0886.stdout"));
  const bin = join(dir, "cockpit");
  writeFileSync(bin, [
    "#!/bin/sh",
    'd=$(dirname "$0")',
    'case "$1 $2 $3" in',
    '  "version --json "*) cat "$d/version.json" ;;',
    '  "session help "*) cat "$d/help.txt" ;;',
    '  "session handover lane-a") exit 0 ;;',
    '  "session handover lane-b") echo "cockpit: session.held: lane-b is held by the editor (pid 7)" >&2; exit 1 ;;',
    '  *) echo "cockpit: unknown $*" >&2; exit 1 ;;',
    "esac",
  ].join("\n") + "\n");
  chmodSync(bin, 0o755);
  const t = new CliTransport({ executable: bin, cwd: dir });
  assert.deepEqual(await t.sessionHandover("lane-a", 42), { ok: true, value: {} });
  assert.deepEqual(await t.sessionHandover("lane-b"), { ok: false, refusal: { code: "session.held", reason: "lane-b is held by the editor (pid 7)" } });
});

// four faults seen in a real window: logging, re-reading after a hand back, the processes a reload leaves, a tab that ends at once

test("every act and the tab's end are logged: take, open, its process, closed (how, exit, seconds open), handed back, released", async () => {
  const f = fake({ release: { ok: true, value: { released: "s-a", free: ["s-a"], kept: { "s-a": 2 } } } });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  f.tick(42);
  f.tabs[0]?.close();
  await settle();
  await settle();
  assert.deepEqual(f.logs, [
    "session s-a: taken as window-a",
    "session s-a: open in a tab here (agent in /work/lane-a)",
    "session s-a: the tab runs as process 4242",
    "session s-a: the tab was closed (exit unknown, 42 s open)",
    "session s-a: handed back to tmux (after process 4242)",
    "session s-a: released (2 kept wakes follow)",
  ]);
});

test("a refused take and a refused open are logged with their codes", async () => {
  const f = fake({ open: { ok: false, refusal: { code: "session.input", reason: "unsent input" } } });
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.logs, ["session s-a: taken as window-a", "session s-a: open refused (session.input): unsent input", "session s-a: released"]);
  assert.equal(f.changes(), 1, "the rows are read again after the refused open's release");
});

test("a tab whose program ends by itself at once with an error warns (the terminal is gone); a closed tab, exit 0 or a long run do not", async () => {
  const quick = fake();
  await quick.ct.openTab("s-a", "lane-a");
  quick.tick(2);
  quick.tabs[0]?.exit({ code: 127, by: "process" });
  await settle();
  await settle();
  assert.deepEqual(quick.warned, ["lane-a's tab ended right after it opened (exit 127): it is back in tmux. The kton log has the details."]);
  assert.ok(quick.logs.includes("session s-a: the tab ended by itself (exit 127, 2 s open)"));
  for (const [e, secs] of [[{ code: 1, by: "closed" }, 2], [{ code: 0, by: "process" }, 2], [{ code: 1, by: "process" }, QUICK_EXIT_S + 1]] as const) {
    const f = fake();
    await f.ct.openTab("s-a", "lane-a");
    f.tick(secs);
    f.tabs[0]?.exit(e);
    await settle();
    await settle();
    assert.deepEqual(f.warned, [], JSON.stringify(e));
  }
});

test("the tab's process is remembered in the window while it is open, and forgotten when it is handed back", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.deepEqual(f.records(), { "s-a": { pid: 4242, mark: "c0ffee", start: "9001" } });
  f.tabs[0]?.close();
  await settle();
  await settle();
  assert.deepEqual(f.records(), {});
});

test("on start, a process a reload left is ended (still its conversation), handed back after it, and its take released", async () => {
  const f = fake({ records: { "s-left": { pid: 777, mark: "c0ffee" } } });
  await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, ["777 c0ffee"]);
  assert.deepEqual(f.calls, ["handover s-left --wait-pid 777", "release s-left"]);
  assert.deepEqual(f.records(), {});
  assert.ok(f.logs.includes("session s-left: the tab process 777 a reload left was ended"));
  assert.ok(f.changes() > 0, "the rows are read again");
});

test("on start, a take still held after a reload is handed back whatever became of the process: after it when it was gone, without waiting on a reused pid", async () => {
  for (const [ends, call] of [["gone", "handover s-left --wait-pid 777"], ["other", "handover s-left"]] as const) {
    const f = fake({ records: { "s-left": { pid: 777, mark: "c0ffee" } }, ends: { 777: ends } });
    await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
    assert.deepEqual(f.calls, [call, "release s-left"], ends);
    assert.deepEqual(f.records(), {}, ends);
  }
});

test("on start, a remembered process whose take is gone already (the closing window finished) is only ended: no hand back, no release", async () => {
  const f = fake({ records: { "s-done": { pid: 779, mark: "c0ffee" } }, ends: { 779: "gone" } });
  await f.ct.releaseStale(new Map());
  assert.deepEqual(f.calls, []);
  assert.deepEqual(f.records(), {});
  assert.ok(f.logs.includes("session s-done: the tab process 779 a reload left was gone already"));
});

test("on start, a remembered process whose take is no longer this window's is ended but not handed back or released", async () => {
  const f = fake({ records: { "s-x": { pid: 778, mark: "c0ffee" } } });
  await f.ct.releaseStale(new Map([["s-x", { by: "someone", state: "held" }]]));
  assert.deepEqual(f.ended, ["778 c0ffee"]);
  assert.deepEqual(f.calls, []);
  assert.deepEqual(f.records(), {});
});

test("a window closing ends its open tabs' processes and closes the tabs", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  f.ct.dispose();
  assert.deepEqual(f.ended, ["4242 c0ffee @9001"]);
  assert.equal(f.tabs[0]?.closed, true);
  assert.ok(f.logs.includes("session s-a: the window closes: its tab process 4242 was ended"));
});

test("ending a remembered process: only while its command line names the conversation", () => {
  const killed: number[] = [];
  const proc = (lines: Record<number, string>, readable = true): ProcAccess => ({ cmdline: (pid) => lines[pid], readable: () => readable, kill: (pid) => void killed.push(pid), start: () => "100" });
  const p = proc({ 10: "node\0/usr/bin/agent\0--resume\0c0ffee\0", 11: "vim\0notes-c0ffee\0" });
  assert.equal(endIfMarked(10, "c0ffee", p), "ended");
  assert.equal(endIfMarked(11, "c0ffee", p), "other", "a word containing the id is not the id");
  assert.equal(endIfMarked(12, "c0ffee", p), "gone");
  assert.equal(endIfMarked(1, "c0ffee", p), "other");
  assert.equal(endIfMarked(10, "", p), "other");
  assert.equal(endIfMarked(10, "c0ffee", proc({ 10: "agent\0c0ffee\0" }, false)), "other", "no /proc: nothing is ended");
  assert.deepEqual(killed, [10]);
});

test("session open's env (kton-cockpit #655): a map of names to strings goes to the tab; absent or empty: none; anything else is an error", async () => {
  assert.deepEqual(parseSessionOpened({ ...OPENED, env: { HOME: "/home/x", PATH: "/home/x/bin:/usr/bin" } }), { ...OPENED, env: { HOME: "/home/x", PATH: "/home/x/bin:/usr/bin" } });
  assert.deepEqual(parseSessionOpened({ ...OPENED, env: {} }), OPENED);
  assert.deepEqual(parseSessionOpened({ ...OPENED, env: null }), OPENED);
  assert.deepEqual(parseSessionOpened({ ...OPENED, env: { "BAD NAME": "x", "-x": "y", OK: "z" } }), { ...OPENED, env: { OK: "z" } }, "names that are not variable names are left out");
  assert.throws(() => parseSessionOpened({ ...OPENED, env: { HOME: 3 } }), /env is not a map/);
  assert.throws(() => parseSessionOpened({ ...OPENED, env: ["HOME=/x"] }), /env is not a map/);
  const f = fake({ open: { ok: true, value: { ...OPENED, env: { HOME: "/home/x" } } } });
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.tabs[0]?.o.env, { HOME: "/home/x" });
  const g = fake();
  await g.ct.openTab("s-a", "lane-a");
  assert.equal(g.tabs[0]?.o.env, undefined, "no env: nothing is set");
});

test("kton-review 649: on start, a remembered process under a take shown below is ended, not handed back or released", async () => {
  const f = fake({ records: { "s-b": { pid: 780, mark: "c0ffee" } }, ends: { 780: "gone" } });
  await f.ct.releaseStale(new Map([["s-b", { by: "window-a", state: "below" }]]));
  assert.deepEqual(f.calls, []);
  assert.deepEqual(f.records(), {});
});

test("a recorded start time goes with the pid to the next start's check", async () => {
  const f = fake({ records: { "s-left": { pid: 777, mark: "c0ffee", start: "4711" } } });
  await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, ["777 c0ffee @4711"]);
});

test("ending a remembered process: a pid on the same conversation that started at another time is another process, left alone", () => {
  const killed: number[] = [];
  let startNow = "4711";
  const p: ProcAccess = { cmdline: () => "agent\0--resume\0c0ffee\0", readable: () => true, kill: (pid) => void killed.push(pid), start: () => startNow };
  assert.equal(endIfMarked(10, "c0ffee", p, "1234"), "other");
  assert.equal(killed.length, 0);
  assert.equal(endIfMarked(10, "c0ffee", p, "4711"), "ended");
  assert.equal(endIfMarked(11, "c0ffee", p), "ended", "no start recorded (an older record): the command line alone decides");
  startNow = "x";
  assert.deepEqual(killed, [10, 11]);
  assert.equal(startOf(10, { ...p, readable: () => false }), undefined);
  assert.equal(startOf(10, { ...p, start: () => "55" }), "55");
});

test("the start time is field 22 of /proc/<pid>/stat, counted after the name's last parenthesis (a name may hold spaces and parentheses)", () => {
  const rest = Array.from({ length: 50 }, (_, i) => String(i + 3)).join(" ");
  assert.equal(startOfStat(`123 (agent) ${rest}`), "22");
  assert.equal(startOfStat(`123 (a (b) c) ${rest}`), "22");
  assert.equal(startOfStat("123 (x) S 1"), undefined);
});

// the chat view (an agent extension's editor-area chat on the conversation id) in place of the terminal tab

test("open in the chat view when the window has one: the chat gets the conversation id; its process is remembered as a chat", async () => {
  const f = fake({ chat: "opens" });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.deepEqual(f.chats, [{ id: "c0ffee", title: "lane-a", dir: "/work/lane-a" }]);
  assert.equal(f.tabs.length, 1);
  assert.equal(f.tabs[0]?.o.program, "(chat)");
  assert.deepEqual(f.records(), { "s-a": { pid: 5151, mark: "c0ffee", chat: true } });
  assert.ok(f.logs.includes("session s-a: open in a tab here (chat view on c0ffee)"));
  assert.ok(f.logs.includes("session s-a: the chat runs as process 5151"));
  // closing the chat hands it back after its process, as a terminal tab does
  f.tabs[0]?.close();
  await settle();
  await settle();
  assert.deepEqual(f.calls.slice(2), ["handover s-a --wait-pid 5151", "release s-a"]);
  assert.deepEqual(f.records(), {});
});

test("no chat view here (none set, not installed) or a chat that failed to open: the terminal tab, as before", async () => {
  for (const chat of ["none", "throws"] as const) {
    const f = fake({ chat });
    await f.ct.openTab("s-a", "lane-a");
    assert.equal(f.tabs.length, 1, chat);
    assert.equal(f.tabs[0]?.o.program, "agent", chat);
    assert.ok(f.logs.includes("session s-a: open in a tab here (agent in /work/lane-a)"), chat);
  }
});

test("a window closing leaves a chat alone (the chat extension keeps it over a reload); a terminal tab is still ended", async () => {
  const f = fake({ chat: "opens" });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  f.ct.dispose();
  assert.deepEqual(f.ended, []);
  assert.equal(f.tabs[0]?.closed, false);
});

test("on start, a chat a reload kept is this window's again while its process runs: not ended, not handed back, not released; its end hands back", async () => {
  const f = fake({ records: { "s-c": { pid: 5151, mark: "c0ffee", chat: true } }, adopt: true });
  await f.ct.releaseStale(new Map([["s-c", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.adopted, ["c0ffee 5151"]);
  assert.deepEqual(f.ended, []);
  assert.deepEqual(f.calls, []);
  assert.ok(f.ct.isOpen("s-c"));
  assert.ok(f.logs.includes("session s-c: the chat a reload kept (process 5151) is open here again"));
  f.tabs[0]?.exit({ by: "process" });
  await settle();
  await settle();
  assert.deepEqual(f.calls, ["handover s-c --wait-pid 5151", "release s-c"]);
});

test("on start, a chat whose process is gone (or another's take) is not adopted: handed back and released as any tab a reload left", async () => {
  const f = fake({ records: { "s-c": { pid: 5151, mark: "c0ffee", chat: true } }, adopt: false, ends: { 5151: "gone" } });
  await f.ct.releaseStale(new Map([["s-c", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.calls, ["handover s-c --wait-pid 5151", "release s-c"]);
  assert.ok(!f.ct.isOpen("s-c"));
  const g = fake({ records: { "s-c": { pid: 5151, mark: "c0ffee", chat: true } }, adopt: true });
  await g.ct.releaseStale(new Map([["s-c", { by: "someone", state: "held" }]]));
  assert.deepEqual(g.adopted, [], "another's take is never adopted");
});
