import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { OpenTabs, QUICK_EXIT_S, AFTER_HANDBACK_TRIES, AFTER_HANDBACK_MS, keptWakes, refusedOpenText, type Ended, type OpenedTab, type SessionTabCalls, type TabExit, type TabHost, type TabRecords } from "../src/sessions/open-tabs.js";
import { chatWindow, handoffName, releasedSince, takeHandoff, type ChatWindow, type HandoffFiles } from "../src/sessions/chat-handoff.js";
import { CHAT_POLL_MS, CHAT_START_MS, type ProcList, type Ticks } from "../src/sessions/chat-tab.js";
import type { ActivitySample } from "../src/sessions/activity.js";
import { endIfMarked, namesMark, ownRecordKept, processState, startOf, startOfStat, type ProcAccess, type ProcessState } from "../src/sessions/end-process.js";
import { activationRecords } from "../src/sessions/record-file.js";
import { parseSessionOpened, sessionHelpHasOpen, sessionRefusal } from "../src/transport/cli.js";
import { SESSION_OPEN_UNAVAILABLE, cockpitHasSessionOpen, type Outcome, type SessionOpened } from "../src/transport/port.js";

const OPENED: SessionOpened = { dir: "/work/lane-a", id: "c0ffee", program: "agent", args: ["--resume", "c0ffee"] };

function fake(over: Partial<{ open: Outcome<SessionOpened>; release: Outcome<unknown>; records: TabRecords; ends: Record<number, Ended>; chat: "window" | "throws" | ChatWindow; chatPid: number | undefined; adopt: boolean; take: Outcome<unknown>; handover: Outcome<unknown> | "throws"; dirs: Record<string, string>; info: boolean; web: boolean; folder: string; chatHere: "ok" | "throws"; answers: boolean; ownChat: number; window: string; states: Record<number, ProcessState>; reconnect: number[]; files: Record<string, TabRecords>; alive: Record<string, string>; closing: string[]; busy: string[]; samples: Array<ActivitySample | undefined>; lookMs: number; reconnectGate: Promise<unknown>; waitGate: Promise<unknown>; opens: Array<Outcome<SessionOpened>>; tab: "throws" }> = {}) {
  const calls: string[] = [];
  const c: SessionTabCalls = {
    sessionTake: async (node, as) => (calls.push(`take ${node} --as ${as}`), over.take ?? { ok: true, value: { take: "t1", node, by: as, since: "now" } }),
    sessionOpen: async (name) => (calls.push(`open ${name}`), over.opens?.shift() ?? over.open ?? { ok: true, value: OPENED }),
    sessionHandover: async (name, pid) => {
      calls.push(`handover ${name}${pid !== undefined ? ` --wait-pid ${pid}` : ""}`);
      if (over.handover === "throws") throw new Error("cockpit: not reached");
      return over.handover ?? { ok: true, value: {} };
    },
    sessionRelease: async (node) => (calls.push(`release ${node}`), over.release ?? { ok: true, value: [] }),
  };
  const warned: string[] = [];
  const status: string[] = [];
  const tabs: Array<{ o: Parameters<TabHost["openTab"]>[0]; close: () => void; exit: (e: TabExit) => void; closed: boolean }> = [];
  const logs: string[] = [];
  const ended: string[] = [];
  const checked: string[] = [];
  const infos: string[] = [];
  const dirs: Record<string, string> = { ...(over.dirs ?? {}) };
  const adopted: string[] = [];
  const lateStops: Array<() => boolean> = [];
  let records: TabRecords = over.records ?? {};
  let clock = 1_000_000;
  const host: TabHost = {
    openTab(o): OpenedTab {
      if (over.tab === "throws") throw new Error("no space left on device");
      let onClosed: ((e: TabExit) => void) | undefined;
      const t = { o, closed: false, exit: (e: TabExit) => (t.closed = true, onClosed?.(e)), close: () => t.exit({ by: "closed" }) };
      tabs.push(t);
      return { pid: Promise.resolve(4242), close: () => t.close(), onClosed: (f) => (onClosed = f), show: () => void calls.push(`show ${o.title}`) };
    },
    warn: (s) => warned.push(s),
    status: (s) => status.push(s),
    log: (l) => logs.push(l),
    endProcess: (pid, mark, start) => {
      ended.push(`${pid} ${mark}${start !== undefined ? ` @${start}` : ""}`);
      const how = over.ends?.[pid] ?? "ended";
      // a process ended goes (the next check sees it gone)
      if (how === "ended" && over.states?.[pid] === "runs") over.states[pid] = "gone";
      return how;
    },
    startOf: (pid) => (pid === 4242 ? "9001" : undefined),
    records: {
      get: () => records,
      set: (v) => void (records = v),
      ...(over.files ? {
        earlier: () => Object.entries(over.files ?? {}).flatMap(([from, rs]) => Object.entries(rs).map(([key, value]) => ({ from, key, value, alive: over.alive?.[from], ...(over.closing?.includes(from) ? { closing: true } : {}) }))),
        dropEarlier: (from: string, key: string) => {
          const files = over.files ?? {};
          const { [key]: _gone, ...rest } = files[from] ?? {};
          if (Object.keys(rest).length) files[from] = rest;
          else delete files[from];
        },
      } : {}),
    },
    ...(over.busy ? { busy: (session: string) => (calls.push(`busy? ${session}`), (over.busy as string[]).includes(session)) } : {}),
    wait: async (ms: number) => {
      calls.push(`wait ${ms}`);
      await over.waitGate;
    },
    ...(over.lookMs !== undefined ? { lookMs: () => over.lookMs as number } : {}),
    ...(over.samples ? { sampleActivity: (pid: number) => (calls.push(`sample ${pid}`), (over.samples as Array<ActivitySample | undefined>).shift()) } : {}),
    ...(over.window !== undefined ? { window: over.window } : {}),
    processState: (pid, mark, start) => (checked.push(`${pid} ${mark}${start !== undefined ? ` @${start}` : ""}`), over.states?.[pid] ?? "gone"),
    reconnected: async (pid) => {
      await over.reconnectGate;
      if (!over.reconnect?.includes(pid)) return undefined;
      let onClosed: ((e: TabExit) => void) | undefined;
      const t = { o: { title: `reconnected ${pid}`, tooltip: "", cwd: "", program: "(reconnected)", args: [] as string[] }, closed: false, exit: (e: TabExit) => (t.closed = true, onClosed?.(e)), close: () => t.exit({ by: "closed" }) };
      tabs.push(t);
      return { pid: Promise.resolve(pid), close: () => t.close(), onClosed: (f: (e: TabExit) => void) => (onClosed = f), show: () => undefined };
    },
    dirs: { get: (session) => dirs[session], set: (session, dir) => void (dirs[session] = dir) },
    ...(over.info ? { info: (x: string) => void infos.push(x) } : {}),
    ...(over.web !== undefined ? { web: () => over.web as boolean } : {}),
    ...(over.folder !== undefined ? { folder: () => over.folder } : {}),
    ...(over.chatHere ? {
      chatHere: async (id: string, session: string): Promise<OpenedTab> => {
        calls.push(`chat here ${id} ${session}`);
        if (over.chatHere === "throws") throw new Error("the chat did not resume it (not resumed)");
        let onClosed: ((e: TabExit) => void) | undefined;
        const t = { o: { title: `chat ${id}`, tooltip: "", cwd: "", program: "(chat)", args: [] as string[] }, closed: false, exit: (e: TabExit) => (t.closed = true, onClosed?.(e)), close: () => t.exit({ by: "closed" }) };
        tabs.push(t);
        return { pid: Promise.resolve(6161), close: () => t.close(), onClosed: (f: (e: TabExit) => void) => (onClosed = f) };
      },
    } : {}),
    ...(over.answers !== undefined ? {
      windowAnswers: async () => (calls.push("answers?"), over.answers as boolean),
      endOwnChat: (id: string) => (calls.push(`end own ${id}`), over.ownChat),
      endLateChat: (id: string, session: string, stop: () => boolean) => void (calls.push(`late? ${id} ${session}`), lateStops.push(stop)),
    } : {}),
    ...(over.chat ? {
      chat: (): ChatWindow => typeof over.chat === "object" ? over.chat : {
        openWindow: async (dir) => {
          calls.push(`window ${dir}`);
          if (over.chat === "throws") throw new Error("no window");
        },
        watch: (id) => {
          calls.push(`watch ${id}`);
          let onClosed: ((e: TabExit) => void) | undefined;
          const t = { o: { title: id, tooltip: "", cwd: "", program: "(chat)", args: [] as string[] }, closed: false, exit: (e: TabExit) => (t.closed = true, onClosed?.(e)), close: () => t.exit({ by: "closed" }) };
          tabs.push(t);
          const pid = "chatPid" in over ? over.chatPid : 5151;
          return { pid: Promise.resolve(pid), close: () => t.close(), onClosed: (f: (e: TabExit) => void) => (onClosed = f) };
        },
        handOff: (h) => void calls.push(`handoff ${h.dir} ${"id" in h ? h.id : `refused: ${h.refused}`}`),
        released: (h) => void calls.push(`released ${h.session} ${h.dir}`),
      },
    } : {}),
    ...(over.adopt !== undefined ? {
      adoptChat: (id: string, pid: number, start?: string) => {
        adopted.push(`${id} ${pid}${start !== undefined ? ` @${start}` : ""}`);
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
  return { lateStops, ct, calls, warned, status, tabs, logs, ended, checked, infos, dirs, adopted, records: () => records, tick: (s: number) => void (clock += s * 1000), changes: () => changes };
}
const settle = () => new Promise((r) => setImmediate(r));

test("a tab that does not open: the session goes back to tmux, its take ends and is no longer refreshed, and the reason is said", async () => {
  const f = fake({ tab: "throws" });
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a", "handover s-a", "release s-a"]);
  assert.deepEqual(f.warned, ["Can't open lane-a in a tab: no space left on device"]);
  assert.ok(f.logs.includes("session s-a: the tab did not open: no space left on device"));
  assert.equal(f.changes(), 1);
  assert.deepEqual(f.records(), {});
  // nothing is left of it in this window: the next click opens it again
  await f.ct.openTab("s-a", "lane-a");
  assert.equal(f.calls.filter((x) => x === "open s-a").length, 2);
});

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
  // s-left: a window that closed with its tab open recorded it (its process is gone)
  const f = fake({ files: { "w-closed": { "s-left": { pid: 71, mark: "m-left" } } } });
  await f.ct.openTab("s-open", "lane-o");
  f.calls.length = 0;
  await f.ct.releaseStale(new Map([
    ["s-left", { by: "window-a", state: "held" }],
    ["s-other", { by: "someone", state: "held" }],
    ["s-open", { by: "window-a", state: "held" }],
    ["s-below", { by: "window-a", state: "below" }],
  ]));
  assert.deepEqual(f.calls, ["handover s-left --wait-pid 71", "release s-left"]);
});

test("on start, a take this identity made outside a window (no window record) is left as it is, logged once", async () => {
  const f = fake({ files: {} });
  const held = new Map([["s-cli", { by: "window-a", state: "held" }]]);
  await f.ct.releaseStale(held);
  await f.ct.releaseStale(held);
  assert.deepEqual(f.calls.filter((c) => c.startsWith("release") || c.startsWith("handover")), []);
  assert.deepEqual(f.logs.filter((l) => l.includes("outside this window")), ["session s-cli: held by window-a outside this window (no window record): left as it is"]);
  assert.ok(!f.logs.some((l) => l.includes("a take this window left was released")));
});

test("on start, a take a closed window's record shows is released when its process is gone; a record of this activation's own counts too", async () => {
  const f = fake({ files: { "w-closed": { "s-rec": { pid: 72, mark: "m-rec" } } }, closing: ["w-closed"] });
  await f.ct.releaseStale(new Map([["s-rec", { by: "window-a", state: "held" }]]));
  assert.ok(f.calls.includes("release s-rec"));
  // no earlier files: the window's own records (this activation's) say a window of this person held it
  const g = fake({ window: "act-1", records: { "s-own": { pid: 73, mark: "m-own", window: "act-1" } } });
  await g.ct.releaseStale(new Map([["s-own", { by: "window-a", state: "held" }], ["s-cli", { by: "window-a", state: "held" }]]));
  assert.deepEqual(g.calls, ["release s-own"]);
  assert.ok(g.logs.includes("session s-own: a take this window left was released"));
  assert.ok(g.logs.includes("session s-cli: held by window-a outside this window (no window record): left as it is"));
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

test("on start, a conversation an earlier window left whose process is gone is handed back after it and its take released; nothing is ended", async () => {
  const f = fake({ records: { "s-left": { pid: 777, mark: "c0ffee" } } });
  await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, [], "the shell never ends an earlier window's process");
  assert.deepEqual(f.checked, ["777 c0ffee"]);
  assert.deepEqual(f.calls, ["handover s-left --wait-pid 777", "release s-left"]);
  assert.deepEqual(f.records(), {});
  assert.ok(f.logs.includes("session tabs: 1 recorded from earlier windows: s-left (process 777)"));
  assert.ok(f.logs.includes("session s-left: conversation, process 777: gone: handed back"));
  assert.ok(f.changes() > 0, "the rows are read again");
});

test("on start, a take still held is handed back whatever became of the process: after it when it was gone, without waiting on a reused pid", async () => {
  for (const [state, call] of [["gone", "handover s-left --wait-pid 777"], ["other", "handover s-left"]] as const) {
    const f = fake({ records: { "s-left": { pid: 777, mark: "c0ffee" } }, states: { 777: state } });
    await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
    assert.deepEqual(f.calls, [call, "release s-left"], state);
    assert.deepEqual(f.records(), {}, state);
  }
});

test("on start, a conversation still running but not in this window is left running: not ended, not handed back, its take not released, its record kept", async () => {
  const f = fake({ records: { "s-x": { pid: 778, mark: "c0ffee" } }, states: { 778: "runs" } });
  await f.ct.releaseStale(new Map([["s-x", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, []);
  assert.deepEqual(f.calls, []);
  assert.deepEqual(Object.keys(f.records()), ["s-x"]);
  assert.ok(f.ct.isOpen("s-x") === false);
  assert.ok(f.logs.includes("session s-x: left running: conversation, process 778, alive but not in this window (another window may hold it)"));
});

test("on start, a conversation whose terminal a reload reconnected into this window is adopted: open here, recorded for this window, its close hands back", async () => {
  const f = fake({ window: "w-new", records: { "s-r": { pid: 779, mark: "c0ffee", window: "w-old" } }, states: { 779: "runs" }, reconnect: [779] });
  await f.ct.releaseStale(new Map([["s-r", { by: "window-a", state: "held" }]]));
  await settle();
  assert.ok(f.ct.isOpen("s-r"));
  assert.deepEqual(f.calls, [], "the take stays: it is this window's again");
  assert.deepEqual(f.records()["s-r"]?.window, "w-new");
  assert.ok(f.logs.includes("session s-r: conversation, process 779: alive, reconnected in this window: adopted"));
  f.tabs[0]?.close();
  await settle();
  await settle();
  assert.deepEqual(f.calls, ["handover s-r --wait-pid 779", "release s-r"]);
});

test("on start, a gone process whose take is no longer this window's is only forgotten: no hand back, no release", async () => {
  const f = fake({ records: { "s-done": { pid: 779, mark: "c0ffee" } } });
  await f.ct.releaseStale(new Map([["s-x", { by: "someone", state: "held" }]]));
  assert.deepEqual(f.calls, []);
  assert.deepEqual(f.records(), {});
});

test("records name the window that opened them; this window's own records are not looked at as an earlier window's", async () => {
  const f = fake({ window: "w-now" });
  await f.ct.openTab("s-a", "lane-a");
  await settle();
  assert.deepEqual(f.records(), { "s-a": { pid: 4242, mark: "c0ffee", start: "9001", window: "w-now" } });
  const g = fake({ window: "w-new", records: { "s-mine": { pid: 778, mark: "beef", window: "w-new" } } });
  await g.ct.releaseStale(new Map());
  assert.deepEqual(g.checked, []);
  assert.ok(g.logs.includes("session tabs: 0 recorded from earlier windows"));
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

test("an agent extension's chat starts its process with --resume=<id> in one word: it is ended and seen running; look-alikes are not", () => {
  const killed: number[] = [];
  const p: ProcAccess = {
    cmdline: (pid) => ({
      20: "/ext/native-binary/agent\0--output-format\0stream-json\0--resume=c0ffee\0--setting-sources=user,project,local\0",
      21: "agent\0--resume=c0ffee-2\0",
      22: "agent\0x=--resume=c0ffee\0",
      23: "agent\0--note=a=c0ffee\0",
      24: "agent\0notes=c0ffee\0",
    } as Record<number, string>)[pid],
    readable: () => true,
    kill: (pid) => void killed.push(pid),
    start: () => "100",
  };
  assert.equal(processState(20, "c0ffee", p), "runs");
  assert.equal(endIfMarked(20, "c0ffee", p), "ended");
  for (const pid of [21, 22, 23, 24]) {
    assert.equal(processState(pid, "c0ffee", p), "other", `process ${pid}`);
    assert.equal(endIfMarked(pid, "c0ffee", p), "other", `process ${pid}`);
  }
  assert.deepEqual(killed, [20]);
  assert.equal(namesMark("agent\0--resume\0c0ffee\0", "c0ffee"), true, "two words, as before");
  assert.equal(namesMark("agent\0--resume=c0ffee\0", "c0ffee"), true);
  assert.equal(namesMark("agent\0--resume=c0ffee\0", ""), false, "an empty mark names nothing");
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
  const f = fake({ records: { "s-b": { pid: 780, mark: "c0ffee" } } });
  await f.ct.releaseStale(new Map([["s-b", { by: "window-a", state: "below" }]]));
  assert.deepEqual(f.calls, []);
  assert.deepEqual(f.records(), {});
});

test("a recorded start time goes with the pid to the next start's check", async () => {
  const f = fake({ records: { "s-left": { pid: 777, mark: "c0ffee", start: "4711" } } });
  await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.checked, ["777 c0ffee @4711"]);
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

// the chat (an agent extension's chat on the conversation id) in a second window on the lane's folder, in place of the terminal tab

test("chat set in a browser, folder on the row: the second tab opens first (at the click), then take, open, watch, hand-off; the folder is remembered", async () => {
  const f = fake({ chat: "window", web: true });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a");
  await settle();
  assert.deepEqual(f.calls, ["window /work/lane-a", "take s-a --as window-a", "open s-a", "watch c0ffee", "handoff /work/lane-a c0ffee"]);
  assert.equal(f.tabs[0]?.o.program, "(chat)");
  assert.deepEqual(f.records(), { "s-a": { pid: 5151, mark: "c0ffee", chat: true } });
  assert.deepEqual(f.dirs, { "s-a": "/work/lane-a" });
  assert.ok(f.ct.isOpen("s-a"));
  assert.ok(f.logs.includes("session s-a: /work/lane-a opens in a second window, before the take"));
  assert.ok(f.logs.includes("session s-a: open in a second window (chat on c0ffee in /work/lane-a)"));
  assert.ok(f.logs.includes("session s-a: the chat runs as process 5151"));
  // the chat's process gone: handed back after it, as a terminal tab
  f.tabs[0]?.exit({ by: "process" });
  await settle();
  await settle();
  // and the second window is told: a chat it has not opened yet never opens
  assert.deepEqual(f.calls.slice(5), ["handover s-a --wait-pid 5151", "release s-a", "released s-a /work/lane-a"]);
  assert.ok(f.logs.includes("session s-a: the chat ended by itself (exit unknown, 0 s open)"));
  assert.deepEqual(f.records(), {});
});

test("chat set in a browser, no folder on the row: the one remembered from an earlier open; none known: take and open first, then the tab (logged)", async () => {
  const f = fake({ chat: "window", web: true, dirs: { "s-a": "/work/lane-a" } });
  await f.ct.openTab("s-a", "lane-a");
  assert.equal(f.calls[0], "window /work/lane-a");
  const g = fake({ chat: "window", web: true });
  await g.ct.openTab("s-a", "lane-a");
  assert.deepEqual(g.calls, ["take s-a --as window-a", "open s-a", "window /work/lane-a", "watch c0ffee", "handoff /work/lane-a c0ffee"]);
  assert.ok(g.logs.includes("session s-a: its folder is not known before the take: the second window opens after it, and the browser may block it"));
});

test("chat set in a browser, the take or the open refused: the second tab gets a refused hand-off (it stops waiting and says why); nothing stays taken", async () => {
  const f = fake({ chat: "window", web: true, take: { ok: false, refusal: { code: "session.held", reason: "held by window-b" } } });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(f.calls, ["window /work/lane-a", "take s-a --as window-a", "handoff /work/lane-a refused: held by window-b"]);
  const g = fake({ chat: "window", web: true, open: { ok: false, refusal: { code: "session.busy", reason: "working" } } });
  await g.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(g.calls, ["window /work/lane-a", "take s-a --as window-a", "open s-a", "handoff /work/lane-a refused: it is working, try again when it's idle", "release s-a"]);
  assert.ok(!g.ct.isOpen("s-a"));
});

test("chat set in a browser, the folder moved since: the early tab is told why, the right folder opens after the open", async () => {
  const f = fake({ chat: "window", web: true, dirs: { "s-a": "/old/lane-a" } });
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.calls, ["window /old/lane-a", "take s-a --as window-a", "open s-a", "handoff /old/lane-a refused: its folder is /work/lane-a", "window /work/lane-a", "watch c0ffee", "handoff /work/lane-a c0ffee"]);
});

test("the chat never starts: handed back without a pid and one info line says so", async () => {
  const f = fake({ chat: "window", chatPid: undefined, info: true });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a");
  f.tick(121);
  f.tabs[0]?.exit({ by: "unstarted" });
  await settle();
  await settle();
  assert.deepEqual(f.calls.slice(5), ["handover s-a", "release s-a", "released s-a /work/lane-a"]);
  assert.deepEqual(f.infos, ["lane-a's chat did not start in the second window: it is back in tmux. The kton log has the details."]);
  assert.deepEqual(f.warned, []);
  assert.ok(f.logs.includes("session s-a: the chat did not start in the second window (no process resumed its conversation within 121 s)"));
  const g = fake({ chat: "window", chatPid: undefined, info: true });
  await g.ct.openTab("s-a", "lane-a", "/work/lane-a");
  g.tabs[0]?.exit({ by: "unstarted", waited: true });
  await settle();
  await settle();
  assert.deepEqual(g.infos, ["lane-a is back in its terminal: no message was sent in its conversation window."]);
});

test("no chat set (or its window did not open): the terminal tab, as before", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a"]);
  assert.equal(f.tabs[0]?.o.program, "agent");
  assert.ok(f.logs.includes("session s-a: open in a tab here (agent in /work/lane-a)"));
  const g = fake({ chat: "throws" });
  await g.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(g.calls, ["take s-a --as window-a", "open s-a", "window /work/lane-a"], "the desktop: the window after the open");
  assert.equal(g.tabs[0]?.o.program, "agent");
});

test("a window closing leaves a chat alone (it runs in its own window); a terminal tab is still ended", async () => {
  const f = fake({ chat: "window" });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a");
  await settle();
  f.ct.dispose();
  assert.deepEqual(f.ended, []);
  assert.equal(f.tabs[0]?.closed, false);
});

test("a refused hand back (a module that starts the session back in tmux itself) is no error: logged, the take released; a transport failure is logged as before", async () => {
  for (const chat of [undefined, "window"] as const) {
    const f = fake({ ...(chat ? { chat } : {}), handover: { ok: false, refusal: { code: "session.notheld", reason: "the host restarts it" } } });
    await f.ct.openTab("s-a", "lane-a", "/work/lane-a");
    await settle();
    f.tabs[0]?.exit({ by: "process" });
    await settle();
    await settle();
    assert.deepEqual(f.calls.slice(chat ? -3 : -2), [`handover s-a --wait-pid ${chat ? 5151 : 4242}`, "release s-a", ...(chat ? ["released s-a /work/lane-a"] : [])], String(chat));
    assert.ok(f.logs.includes("session s-a: handover refused (session.notheld): the host starts it back itself"), String(chat));
    assert.deepEqual(f.warned, [], String(chat));
    assert.ok(!f.ct.isOpen("s-a"));
  }
  const g = fake({ handover: "throws" });
  await g.ct.openTab("s-a", "lane-a");
  await settle();
  g.tabs[0]?.exit({ by: "process" });
  await settle();
  await settle();
  assert.ok(g.logs.includes("session s-a: hand back to tmux was refused: cockpit: not reached"));
  assert.deepEqual(g.calls.slice(-1), ["release s-a"]);
});

test("the whole flow with the real chat window: take, hand-off file, folder opened, the chat's process appears, ends, hand back with its pid", async () => {
  const files = new Map<string, string>();
  const hf: HandoffFiles = { write: (n, t) => void files.set(n, t), read: (n) => files.get(n), remove: (n) => void files.delete(n) };
  const table = new Map<number, string[]>([[7, ["agent", "--resume", "c0ffee"]]]);
  const procs: ProcList = { pids: () => [...table.keys()], argv: (p) => table.get(p) };
  let now = 5_000_000;
  let tick: (() => void) | undefined;
  const ticks: Ticks = { every: (_ms, g) => ((tick = g), { stop: () => void (tick = undefined) }), now: () => now };
  const step = (n = 1): void => { for (let i = 0; i < n; i++) { now += CHAT_POLL_MS; tick?.(); } };
  const opened: string[] = [];
  const logs: string[] = [];
  const cw = chatWindow({ files: hf, settings: { carry: () => ({}) }, openFolder: async (d) => void opened.push(d), kill: () => undefined, log: (l) => logs.push(l), now: () => now, procs, ticks });
  const f = fake({ chat: cw });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(opened, ["/work/lane-a"]);
  const taken = takeHandoff(hf, "/work/lane-a", now);
  assert.equal(taken.kind, "fresh");
  assert.deepEqual(taken.kind === "fresh" ? taken.h : undefined, { v: 1, session: "s-a", id: "c0ffee", dir: "/work/lane-a", at: 5_000_000 });
  assert.ok(logs.includes(`session s-a: hand-off for the second window written (chat-handoff/${handoffName("/work/lane-a")})`));
  step(3);
  table.set(90, ["agent", "--resume", "c0ffee"]);
  step();
  await settle();
  assert.ok(f.logs.includes("session s-a: the chat runs as process 7") === false, "a process that resumed the conversation before is never the chat's");
  assert.ok(f.logs.includes("session s-a: the chat runs as process 90"));
  table.delete(90);
  step();
  await settle();
  await settle();
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a", "handover s-a --wait-pid 90", "release s-a"]);
  // the second window, if it has not opened the chat yet, finds the session handed back
  assert.equal(releasedSince(hf, "/work/lane-a", "s-a", 5_000_000), true);
  assert.ok(CHAT_START_MS >= 120_000);
});

test("on start, a chat a reload kept is this window's again while its process runs: not ended, not handed back, not released; its end hands back", async () => {
  const f = fake({ records: { "s-c": { pid: 5151, mark: "c0ffee", start: "4711", chat: true } }, adopt: true });
  await f.ct.releaseStale(new Map([["s-c", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.adopted, ["c0ffee 5151 @4711"]);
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
  const f = fake({ records: { "s-c": { pid: 5151, mark: "c0ffee", chat: true } }, adopt: false });
  await f.ct.releaseStale(new Map([["s-c", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.calls, ["handover s-c --wait-pid 5151", "release s-c"]);
  assert.ok(!f.ct.isOpen("s-c"));
  const g = fake({ records: { "s-c": { pid: 5151, mark: "c0ffee", chat: true } }, adopt: true });
  await g.ct.releaseStale(new Map([["s-c", { by: "someone", state: "held" }]]));
  assert.deepEqual(g.adopted, [], "another's take is never adopted");
});

// kton-review on #682 (639abc10): a chat a reload did not keep writes the released marker, so its second window never opens it.
test("review682: on start, a chat the reload did not keep is marked released for its second window", async () => {
  const f = fake({ chat: "window", adopt: false, dirs: { "s-c": "/w/lane-c" }, records: { "s-c": { pid: 7, mark: "conv-c", chat: true } } });
  await f.ct.releaseStale(new Map([["s-c", { by: "window-a", state: "held" }]]));
  assert.ok(f.calls.includes("released s-c /w/lane-c"), `calls: ${f.calls.join(", ")}`);
});

const settled = () => new Promise((r) => setImmediate(r));

test("in a browser (code-server) a session in this window's folder opens its chat here: no second tab", async () => {
  const f = fake({ chat: "window", web: true, folder: "/work/lane-a", chatHere: "ok" });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a", "Core");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a", "chat here c0ffee s-a"], "no window, no hand-off");
  assert.equal(f.ct.isOpen("s-a"), true);
  assert.ok(f.logs.some((l) => /its conversation opens in the chat here \(c0ffee in \/work\/lane-a/.test(l)));
  // closing the chat hands it back as a tab does
  f.tabs[0]?.close();
  await settled();
  await settled();
  assert.deepEqual(f.calls.slice(3), ["handover s-a --wait-pid 6161", "release s-a"]);
  // its folder not known before the take: still no second tab, once the open says it is this window's
  const g = fake({ chat: "window", web: true, folder: "/work/lane-a", chatHere: "ok" });
  await g.ct.openTab("s-a", "lane-a", undefined, "Core");
  assert.deepEqual(g.calls, ["take s-a --as window-a", "open s-a", "chat here c0ffee s-a"]);
});

test("in a browser, a session in another folder opens in a second browser tab on its folder, as on the desktop: the tab before the take, then the hand-off", async () => {
  const f = fake({ chat: "window", web: true, folder: "/work/other", chatHere: "ok" });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a", "Core");
  assert.deepEqual(f.calls, ["window /work/lane-a", "take s-a --as window-a", "open s-a", "watch c0ffee", "handoff /work/lane-a c0ffee"]);
  assert.ok(!f.calls.some((c) => c.startsWith("chat here")));
  assert.equal(f.ct.isOpen("s-a"), true);
  // closing it hands it back
  f.tabs[0]?.close();
  await settled();
  await settled();
  assert.deepEqual(f.calls.slice(5), ["handover s-a --wait-pid 5151", "release s-a", "released s-a /work/lane-a"], "its second tab is told it was released");
});

test("in a browser with no chat set, or a second tab that does not open, a session in another folder opens in a terminal tab here, named '<surface> conversation', in its folder; a chat that does not resume here falls back to it", async () => {
  const f = fake({ web: true, folder: "/work/other", chatHere: "ok" });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a", "Core");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a"]);
  assert.equal(f.tabs[0]?.o.title, "Core conversation");
  assert.equal(f.tabs[0]?.o.cwd, "/work/lane-a");
  assert.equal(f.tabs[0]?.o.program, "agent");
  const h = fake({ chat: "throws", web: true, folder: "/work/other", chatHere: "ok" });
  await h.ct.openTab("s-a", "lane-a", "/work/lane-a", "Core");
  assert.deepEqual(h.calls, ["window /work/lane-a", "take s-a --as window-a", "open s-a"]);
  assert.equal(h.tabs.at(-1)?.o.title, "Core conversation");
  const g = fake({ web: true, folder: "/work/lane-a", chatHere: "throws" });
  await g.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(g.calls, ["take s-a --as window-a", "open s-a", "chat here c0ffee s-a"]);
  assert.equal(g.tabs.at(-1)?.o.title, "lane-a conversation", "no surface known: the lane's name");
  assert.ok(g.logs.some((l) => /the chat did not open here, a terminal tab instead/.test(l)));
});

test("on the desktop the second window path stays: a window on the session's folder, opened once the module opened the session", async () => {
  const f = fake({ chat: "window", web: false, folder: "/work/other", chatHere: "ok" });
  await f.ct.openTab("s-a", "lane-a", "/work/lane-a", "Core");
  assert.deepEqual(f.calls.slice(0, 5), ["take s-a --as window-a", "open s-a", "window /work/lane-a", "watch c0ffee", "handoff /work/lane-a c0ffee"]);
  assert.ok(!f.calls.some((c) => c.startsWith("chat here")));
  assert.ok(!f.logs.some((l) => l.includes("before the take") || l.includes("browser may block")), f.logs.join(" | "));
});

test("on the desktop a refused open (the lane is working, held, a refused take) opens no window and gives no hand-off: the person's window says why", async () => {
  const busy = fake({ chat: "window", web: false, open: { ok: false, refusal: { code: "session.busy", reason: "working" } } });
  await busy.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(busy.calls, ["take s-a --as window-a", "open s-a", "release s-a"]);
  assert.deepEqual(busy.warned, ["Can't open lane-a now: it is working, try again when it's idle"]);
  const held = fake({ chat: "window", web: false, take: { ok: false, refusal: { code: "session.held", reason: "held by window-b" } } });
  await held.ct.openTab("s-a", "lane-a", "/work/lane-a");
  assert.deepEqual(held.calls, ["take s-a --as window-a"]);
  assert.deepEqual(held.warned, ["Can't open lane-a now: held by window-b"]);
  const remembered = fake({ chat: "window", web: false, dirs: { "s-a": "/work/lane-a" }, open: { ok: false, refusal: { code: "session.input", reason: "unsent" } } });
  await remembered.ct.openTab("s-a", "lane-a");
  assert.ok(!remembered.calls.some((c) => c.startsWith("window") || c.startsWith("handoff")), remembered.calls.join(" | "));
});

test("a recorded conversation process: runs while its command line names the conversation (and the start time matches); never ended by the check", () => {
  const killed: number[] = [];
  const p: ProcAccess = { cmdline: (pid) => (pid === 10 ? "agent\0--resume\0c0ffee\0" : pid === 11 ? "vim\0" : undefined), readable: () => true, kill: (pid) => void killed.push(pid), start: () => "5" };
  assert.equal(processState(10, "c0ffee", p), "runs");
  assert.equal(processState(10, "c0ffee", p, "5"), "runs");
  assert.equal(processState(10, "c0ffee", p, "6"), "other");
  assert.equal(processState(11, "c0ffee", p), "other");
  assert.equal(processState(12, "c0ffee", p), "gone");
  assert.deepEqual(killed, []);
});

test("conversation records in other activations' files: a gone one is dropped from its file after the hand back, an adopted one moves into this window's own, one running elsewhere stays", async () => {
  const files: Record<string, TabRecords> = { old: { "s-gone": { pid: 777, mark: "c0ffee" }, "s-back": { pid: 779, mark: "beef" } }, tab1: { "s-live": { pid: 6831, mark: "f00d" } } };
  const f = fake({ window: "now", files, states: { 779: "runs", 6831: "runs" }, reconnect: [779], alive: { tab1: new Date(1_000_000).toISOString(), old: new Date(1_000_000).toISOString() } });
  await f.ct.releaseStale(new Map([["s-gone", { by: "window-a", state: "held" }]]));
  await settle();
  assert.deepEqual(files, { tab1: { "s-live": { pid: 6831, mark: "f00d" } } });
  assert.deepEqual(Object.keys(f.records()), ["s-back"], "adopted: in this window's own records");
  assert.deepEqual(f.calls, ["handover s-gone --wait-pid 777", "release s-gone"]);
  assert.ok(f.ct.isOpen("s-back") && !f.ct.isOpen("s-live"));
});

const OLD = new Date(1_000_000 - 31_000).toISOString();
const NOW = new Date(1_000_000).toISOString();

test("closed window's conversation: a stale heartbeat and no terminal here within the adoption window: ended, waited for, handed back and released; a live window's is left", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-orphan": { pid: 9640, mark: "c0ffee" } }, live: { "s-live": { pid: 6831, mark: "f00d" } } };
  const f = fake({ window: "now", files, states: { 9640: "runs", 6831: "runs" }, alive: { gone: OLD, live: NOW } });
  await f.ct.releaseStale(new Map([["s-orphan", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, [], "one idle look ends nothing");
  assert.ok(f.logs.includes("session s-orphan: idle 1 of 2 (process 9640): looked at again later"));
  f.tick(60);
  await f.ct.sweepClosed(new Map([["s-orphan", { by: "window-a", state: "held" }]]));
  assert.ok(f.logs.includes("session s-orphan: idle 2 of 2: ending (process 9640)"));
  assert.deepEqual(f.ended, ["9640 c0ffee"], "only the closed window's");
  assert.deepEqual(f.calls, ["release s-orphan", "handover s-orphan"]);
  assert.deepEqual(files, { live: { "s-live": { pid: 6831, mark: "f00d" } } });
  assert.ok(f.logs.includes("session s-orphan: ended a conversation left by a closed window (process 9640), handed back"));
  assert.ok(f.logs.some((l) => l.startsWith("session s-live: left running: conversation, process 6831: window live is alive")));
});

test("closed window's conversation: a window that said closing but whose terminal a reload reconnects is adopted, never ended", async () => {
  const files: Record<string, TabRecords> = { prev: { "s-r": { pid: 779, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 779: "runs" }, alive: { prev: NOW }, closing: ["prev"], reconnect: [779] });
  await f.ct.releaseStale(new Map([["s-r", { by: "window-a", state: "held" }]]));
  await settle();
  assert.deepEqual(f.ended, []);
  assert.deepEqual(f.calls, []);
  assert.ok(f.ct.isOpen("s-r"));
  assert.deepEqual(files, {});
  const g = fake({ window: "now", files: { prev: { "s-c": { pid: 780, mark: "beef" } } }, states: { 780: "runs" }, alive: { prev: NOW }, closing: ["prev"] });
  await g.ct.releaseStale(new Map());
  g.tick(60);
  await g.ct.sweepClosed(new Map());
  assert.deepEqual(g.ended, [], "closing: its closing write is not older than the adoption window at the start; idle 1 of 2 a minute later");
  g.tick(60);
  await g.ct.sweepClosed(new Map());
  assert.deepEqual(g.ended, ["780 beef"], "closing and not adopted: ended (after two idle looks)");
});

test("closed window's conversation: never ended while busy: it waits, and the next look (a minute later) ends and hands it back once idle", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-turn": { pid: 9640, mark: "c0ffee" } } };
  const busy = ["s-turn"];
  const f = fake({ window: "now", files, states: { 9640: "runs" }, alive: { gone: OLD }, busy });
  await f.ct.releaseStale(new Map([["s-turn", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, [], "busy: not ended");
  assert.ok(f.logs.includes("session s-turn: waiting: busy (process 9640; its row says busy), left by a closed window; looked at again later"));
  assert.ok(f.calls.every((c) => !c.startsWith("handover") && !c.startsWith("release")), "its take stays");
  await f.ct.sweepClosed(new Map());
  assert.deepEqual(f.ended, [], "within the minute: not looked at again");
  busy.length = 0;
  f.tick(60);
  await f.ct.sweepClosed(new Map([["s-turn", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, [], "idle 1 of 2");
  f.tick(60);
  await f.ct.sweepClosed(new Map([["s-turn", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, ["9640 c0ffee"]);
  assert.deepEqual(f.calls.filter((c) => !c.startsWith("busy?")), ["release s-turn", "handover s-turn"]);
  assert.ok(f.logs.includes("session s-turn: ended a conversation left by a closed window (process 9640), handed back"));
});

test("closed window's conversation: two samples 5 s apart decide each look; a child or heavy io waits; two idle looks in a row end it; a busy look in between resets the count", async () => {
  const sample = (o: { wchar?: number; ticks?: number; pids?: number[] } = {}): ActivitySample => ({ pids: new Set(o.pids ?? [9640]), ticks: o.ticks ?? 100, ...(o.wchar !== undefined ? { wchar: o.wchar, rchar: 10 } : {}) });
  const files: Record<string, TabRecords> = { gone: { "s-x": { pid: 9640, mark: "c0ffee" } } };
  const samples: Array<ActivitySample | undefined> = [sample({ wchar: 100 }), sample({ wchar: 9000 })];
  const f = fake({ window: "now", files, states: { 9640: "runs" }, alive: { gone: OLD }, samples });
  const held = new Map([["s-x", { by: "window-a", state: "held" }]]);
  const look = async (...next: ActivitySample[]) => {
    samples.push(...next);
    f.tick(60);
    await f.ct.sweepClosed(held);
  };
  await f.ct.releaseStale(held);
  assert.deepEqual(f.calls.filter((c) => /^(sample|wait)/.test(c)), ["sample 9640", "wait 5000", "sample 9640"], "two samples 5 s apart");
  assert.ok(f.logs.includes("session s-x: waiting: busy (process 9640; io +8900 bytes (wchar +8900, rchar +0), cpu +0 ticks, children 0 (new 0)), left by a closed window; looked at again later"));
  await look(sample(), sample());
  assert.ok(f.logs.includes("session s-x: idle 1 of 2 (process 9640): looked at again later"));
  await look(sample({ pids: [9640, 9700] }), sample({ pids: [9640, 9700] }));
  assert.ok(f.logs.some((l) => l.includes("children 1 (new 0)), left by a closed window; looked at again later")), "a child present: busy");
  await look(sample(), sample({ ticks: 101 }));
  assert.deepEqual(f.ended, [], "the busy look reset the count: this is idle 1 of 2 again");
  assert.equal(f.logs.filter((l) => l === "session s-x: idle 1 of 2 (process 9640): looked at again later").length, 2);
  await look(sample(), sample());
  assert.ok(f.logs.includes("session s-x: idle 2 of 2: ending (process 9640)"));
  assert.deepEqual(f.ended, ["9640 c0ffee"]);
  assert.ok(f.calls.indexOf("release s-x") >= 0 && f.calls.indexOf("release s-x") < f.calls.findIndex((c) => c.startsWith("handover s-x")));
});

test("closed window's conversation: the look interval follows the setting (kton.sessions.orphanLookSeconds)", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-y": { pid: 9640, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 9640: "runs" }, alive: { gone: OLD }, lookMs: 1000 });
  const held = new Map([["s-y", { by: "window-a", state: "held" }]]);
  await f.ct.releaseStale(held);
  await f.ct.sweepClosed(held);
  assert.deepEqual(f.ended, [], "within the interval: no second look");
  f.tick(1);
  await f.ct.sweepClosed(held);
  assert.deepEqual(f.ended, ["9640 c0ffee"], "1 s later: the second idle look ends it");
});

// A host without /proc (macOS): no process can be read, so a recorded process is "unknown": never gone and never idle.
const NO_PROC: ProcAccess = { cmdline: () => undefined, readable: () => false, kill: () => assert.fail("nothing is ended here"), start: () => undefined };

test("no /proc: a recorded process is unknown, not other or gone; nothing is ended and no start time is recorded", () => {
  assert.equal(processState(4242, "c0ffee", NO_PROC), "unknown");
  assert.equal(processState(4242, "c0ffee", NO_PROC, "9001"), "unknown");
  assert.equal(processState(1, "c0ffee", NO_PROC), "other", "a record that cannot be a tab's stays other");
  assert.equal(processState(4242, "", NO_PROC), "other");
  assert.equal(endIfMarked(4242, "c0ffee", NO_PROC), "other");
  assert.equal(startOf(4242, NO_PROC), undefined);
});

test("the heartbeat keeps this window's tab records while their process runs or cannot be read; a gone or reused pid drops them", () => {
  assert.deepEqual((["runs", "unknown", "gone", "other"] as const).map(ownRecordKept), [true, true, false, false]);
  const dir = join(mkdtempSync(join(tmpdir(), "kton-tabrec-")), "session-records");
  const own = activationRecords<{ pid: number; mark: string; start?: string }>(() => dir, () => "/w/repo", "tabs", "act1");
  own.set({ "s-a": { pid: 4242, mark: "c0ffee" }, "s-b": { pid: 4343, mark: "beef" } });
  // the beat as the extension runs it, on a host without /proc
  own.beat((_s, r) => ownRecordKept(processState(r.pid, r.mark, NO_PROC, r.start)));
  assert.deepEqual(Object.keys(own.get()), ["s-a", "s-b"], "no /proc: every record stays");
  // and with /proc, as before: only the one whose process runs stays
  const linuxLike: ProcAccess = { cmdline: (pid) => (pid === 4242 ? "agent\0--resume\0c0ffee\0" : undefined), readable: () => true, kill: () => undefined, start: () => undefined };
  own.beat((_s, r) => ownRecordKept(processState(r.pid, r.mark, linuxLike, r.start)));
  assert.deepEqual(Object.keys(own.get()), ["s-a"]);
});

test("no /proc, at a start: an earlier window's record is looked for among this window's terminals and adopted; one not here is left as it is, never handed back or released", async () => {
  const files: Record<string, TabRecords> = { prev: { "s-r": { pid: 779, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 779: "unknown" }, alive: { prev: NOW }, closing: ["prev"], reconnect: [779] });
  await f.ct.releaseStale(new Map([["s-r", { by: "window-a", state: "held" }]]));
  await settle();
  assert.ok(f.ct.isOpen("s-r"), "a reload's reconnected terminal is this window's again");
  assert.deepEqual(f.calls, []);
  assert.deepEqual(files, {});
  assert.ok(f.logs.includes("session s-r: conversation, process 779: its state cannot be read here, reconnected in this window: adopted"));
  const gfiles: Record<string, TabRecords> = { other: { "s-x": { pid: 880, mark: "beef" } } };
  const g = fake({ window: "now", files: gfiles, states: { 880: "unknown" }, alive: { other: NOW } });
  await g.ct.releaseStale(new Map([["s-x", { by: "window-a", state: "held" }]]));
  assert.deepEqual(g.calls, [], "no hand back and no release under a conversation that may still run");
  assert.deepEqual(gfiles, { other: { "s-x": { pid: 880, mark: "beef" } } }, "its record stays");
  assert.equal(g.ct.orphan("s-x"), undefined, "not said to run");
  assert.ok(!g.logs.some((l) => /has ended/.test(l)), "and not said to have ended");
  assert.ok(g.logs.includes("session s-x: left running: conversation, process 880, its state cannot be read here, not in this window: left as it is"));
});

test("no /proc: a closed window's conversation is never sampled, counted idle, ended, handed back or released; its record is dropped once the adoption window passed", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-o": { pid: 9640, mark: "c0ffee" } }, live: { "s-l": { pid: 6831, mark: "f00d" } } };
  const f = fake({ window: "now", files, states: { 9640: "unknown", 6831: "unknown" }, alive: { gone: OLD, live: NOW }, samples: [], busy: [] });
  // the start ends with a look at the closed windows (after the adoption window): there a running one would be sampled and counted
  await f.ct.releaseStale(new Map([["s-o", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, []);
  assert.deepEqual(f.calls.filter((c) => !c.startsWith("busy?")), [], "no sample, no hand back, no release");
  assert.ok(!f.calls.some((c) => c.startsWith("busy?") && c.endsWith("s-o")), "not even asked whether busy");
  assert.ok(!f.logs.some((l) => /idle|ending/.test(l)));
  assert.deepEqual(files, { live: { "s-l": { pid: 6831, mark: "f00d" } } }, "a live window's record is left; the closed one's goes");
  assert.ok(f.logs.includes("session s-o: left as it is: conversation, process 9640 (closed window gone): its state cannot be read here; its record is dropped"));
});

test("Open in terminal on a session a closed window's idle conversation holds: that one is looked at now, ended, handed back, released and its record dropped (no second idle look); the row said so until then", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD } });
  await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  assert.deepEqual(f.ended, [], "the sweep's first idle look ends nothing");
  assert.equal(f.ct.heldByLeft("s-left"), true, "the row says a closed window's conversation holds it");
  assert.equal(await f.ct.freeLeft("s-left", "lane-x"), true, "the terminal opens after it");
  assert.deepEqual(f.ended, ["6225 c0ffee"]);
  assert.deepEqual(f.calls, ["release s-left", "handover s-left"], "ended, then released, then handed back");
  assert.ok(f.logs.includes("session s-left: idle: ending (process 6225) (asked to open)"), f.logs.join("\n"));
  assert.ok(f.logs.includes("session s-left: ended a conversation left by a closed window (process 6225), handed back (asked to open)"));
  assert.deepEqual(files, {}, "its record dropped");
  assert.equal(f.ct.heldByLeft("s-left"), false);
  assert.deepEqual(f.warned, []);
});

test("Open in terminal on a session a closed window's busy conversation holds: nothing is ended or attached, the person is told and it is logged", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD }, busy: ["s-left"] });
  await f.ct.releaseStale(new Map());
  assert.equal(await f.ct.freeLeft("s-left", "lane-x"), false);
  const say = "lane-x is finishing a turn. Open it again when it ends.";
  assert.deepEqual(f.warned, [say]);
  assert.ok(f.logs.includes(`session s-left: ${say}`));
  assert.deepEqual(f.ended, []);
  assert.ok(f.calls.every((c) => !c.startsWith("handover") && !c.startsWith("release")), f.calls.join(", "));
  assert.equal(f.ct.heldByLeft("s-left"), true);
});

test("Open in terminal on a session whose conversation's window is still alive, or whose state cannot be read: nothing is ended, the attach goes on as before", async () => {
  const files: Record<string, TabRecords> = { live: { "s-live": { pid: 6831, mark: "f00d" } }, gone: { "s-unk": { pid: 6832, mark: "beef" } } };
  const f = fake({ window: "now", files, states: { 6831: "runs", 6832: "unknown" }, alive: { live: NOW, gone: OLD } });
  await f.ct.releaseStale(new Map());
  assert.equal(f.ct.heldByLeft("s-live"), false);
  assert.equal(await f.ct.freeLeft("s-live", "lane-l"), true);
  assert.equal(await f.ct.freeLeft("s-unk", "lane-u"), true);
  assert.equal(await f.ct.freeLeft("s-none", "lane-n"), true, "no record at all");
  assert.deepEqual(f.ended, []);
  assert.deepEqual(f.calls, []);
  assert.deepEqual(f.warned, []);
});

test("kton-review 836: a click while the sweep is still handing back the same conversation ends nothing more", async () => {
  let done!: (v: unknown) => void;
  const slow = new Promise((r) => (done = r));
  // SIGTERM is sent, but the process keeps running it (the sweep's hand back then waits for it: slow)
  const states: Record<number, ProcessState> = {};
  Object.defineProperty(states, 6225, { get: () => "runs", set: () => undefined, enumerable: true });
  const files: Record<string, TabRecords> = { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states, alive: { gone: OLD }, handover: slow as never });
  const held = new Map([["s-left", { by: "window-a", state: "held" }]]);
  await f.ct.releaseStale(held); // the first idle look
  const sweep = f.ct.sweepClosed(held, true); // the second: ends it, then hands back (still waiting)
  for (let i = 0; i < 200; i++) await settle();
  assert.deepEqual(f.ended, ["6225 c0ffee"], "the sweep ended it");
  assert.ok(f.calls.some((c) => c.startsWith("handover")), f.calls.join(", "));
  const click = f.ct.freeLeft("s-left", "lane-x");
  for (let i = 0; i < 2000; i++) await settle();
  const ended = [...f.ended];
  const calls = [...f.calls];
  done({ ok: true, value: {} });
  await sweep;
  assert.equal(await click, false, "the click opens nothing while the sweep hands it back");
  assert.deepEqual(ended, ["6225 c0ffee"], `the click ended it a second time while the sweep was handing it back; calls: ${calls.join(", ")}`);
  assert.ok(f.warned.some((w) => w.includes("is being handed back")), f.warned.join(" | "));
});

test("Open in terminal on a taken lane a closed window's idle conversation holds, before the start's look at earlier windows ran: it is ended and handed back first, never a blind attach", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD } });
  // no releaseStale yet: the adoption window has not passed
  assert.equal(f.ct.heldByLeft("s-left", true), true, "the row says it before any look");
  assert.equal(await f.ct.freeLeft("s-left", "lane-x", "taken by you"), true);
  assert.deepEqual(f.ended, ["6225 c0ffee"]);
  assert.deepEqual(f.calls, ["release s-left", "handover s-left"]);
  assert.deepEqual(files, {});
  assert.deepEqual(f.warned, []);
});

test("Open in terminal on a taken lane while the start still looks for its conversation among this window's terminals: nothing is ended or attached, the person is told", async () => {
  let go!: (v: unknown) => void;
  const gate = new Promise((r) => (go = r));
  const files: Record<string, TabRecords> = { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD }, reconnectGate: gate });
  const start = f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  await settle();
  assert.equal(await f.ct.freeLeft("s-left", "lane-x", "taken by you"), false, "no attach during the adoption window");
  assert.deepEqual(f.warned, ["lane-x's conversation from an earlier window may still reconnect here; open it again in a moment"]);
  assert.deepEqual(f.ended, []);
  go(undefined);
  await start;
  // after it: the closed window's busy conversation is never cut, and nothing attaches
  const busy = fake({ window: "now", files: { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } }, states: { 6225: "runs" }, alive: { gone: OLD }, busy: ["s-left"] });
  await busy.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  assert.equal(await busy.ct.freeLeft("s-left", "lane-x", "taken by you"), false);
  assert.deepEqual(busy.warned, ["lane-x is finishing a turn. Open it again when it ends."]);
  assert.deepEqual(busy.ended, []);
});

test("Open in terminal on a taken lane with no record of its conversation, or whose conversation's window is still alive: nothing attaches, the person is told", async () => {
  const files: Record<string, TabRecords> = { live: { "s-live": { pid: 6831, mark: "f00d" } } };
  const f = fake({ window: "now", files, states: { 6831: "runs" }, alive: { live: NOW } });
  await f.ct.releaseStale(new Map());
  assert.equal(await f.ct.freeLeft("s-none", "lane-n", "taken by you"), false);
  assert.equal(await f.ct.freeLeft("s-live", "lane-l", "taken by robin"), false);
  assert.deepEqual(f.warned, ["lane-n is open as a conversation (taken by you); open that, or hand it back first", "lane-l is open as a conversation (taken by robin); open that, or hand it back first"]);
  assert.deepEqual(f.ended, []);
  assert.deepEqual(f.calls, []);
  assert.equal(await f.ct.freeLeft("s-none", "lane-n"), true, "not taken: the attach goes on as before");
});

test("Open conversation while a closed window's idle conversation process of the session runs: it is ended and handed back once, then exactly one take, open and tab", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-a": { pid: 6225, mark: "c0ffee" } } };
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD } });
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.ended, ["6225 c0ffee"]);
  assert.deepEqual(f.calls, ["release s-a", "handover s-a", "take s-a --as window-a", "open s-a"]);
  assert.equal(f.tabs.length, 1);
  assert.deepEqual(files, {});
  assert.deepEqual(f.warned, []);
});

test("Open conversation while a closed window's busy conversation process, or a live window's, of the session runs: nothing starts and the person is told", async () => {
  const busy = fake({ window: "now", files: { gone: { "s-a": { pid: 6225, mark: "c0ffee" } } }, states: { 6225: "runs" }, alive: { gone: OLD }, busy: ["s-a"] });
  await busy.ct.openTab("s-a", "lane-a");
  assert.deepEqual(busy.calls.filter((c) => !c.startsWith("busy?")), []);
  assert.deepEqual(busy.ended, []);
  assert.equal(busy.tabs.length, 0);
  assert.deepEqual(busy.warned, ["lane-a is finishing a turn. Open it again when it ends."]);
  const live = fake({ window: "now", files: { other: { "s-a": { pid: 6831, mark: "c0ffee" } } }, states: { 6831: "runs" }, alive: { other: NOW } });
  await live.ct.openTab("s-a", "lane-a");
  assert.deepEqual(live.calls, []);
  assert.deepEqual(live.ended, []);
  assert.equal(live.tabs.length, 0);
  assert.deepEqual(live.warned, ["Can't open lane-a now: its conversation already runs in another window (process 6831); open it there, or hand it back first"]);
});

test("Open conversation on a session open in this window's own tab: the tab is shown, nothing starts", async () => {
  const f = fake();
  await f.ct.openTab("s-a", "lane-a");
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a", "show lane-a"], "one take and one open only; the tab is shown");
  assert.equal(f.tabs.length, 1);
});

test("Open conversation on a session the list says is taken, with no record of its conversation and no tab or take of this window: no take, no open, the person is told", async () => {
  const f = fake({ window: "now", files: {} });
  await f.ct.openTab("s-a", "lane-a", undefined, undefined, "taken by you");
  assert.deepEqual(f.calls, []);
  assert.equal(f.tabs.length, 0);
  assert.deepEqual(f.warned, ["Can't open lane-a now: it is open as a conversation (taken by you) in another window; open it there, or hand it back first"]);
});

test("KR: two opens of one session at once start one process", async () => {
  const f = fake();
  await Promise.all([f.ct.openTab("s-a", "lane-a"), f.ct.openTab("s-a", "lane-a")]);
  assert.equal(f.calls.filter((x) => x.startsWith("open ")).length, 1, f.calls.join(" | "));
  assert.equal(f.tabs.length, 1);
  assert.deepEqual(f.status, ["lane-a is opening already"]);
});

test("KR: a click that looks at a closed window's conversation while the start runs: the start neither adopts nor drops its record, and does not release its take under the click", async () => {
  let go!: (v: unknown) => void;
  const gate = new Promise((r) => (go = r));
  const files: Record<string, TabRecords> = { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } };
  // the process reconnected here: without the click the start would adopt it
  const idle = (): ActivitySample => ({ pids: new Set([6225]), ticks: 100 });
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD }, samples: [idle(), idle()], waitGate: gate, reconnect: [6225] });
  const click = f.ct.freeLeft("s-left", "lane-x", "taken by you");
  for (let i = 0; i < 20; i++) await settle();
  assert.ok(f.calls.includes("sample 6225"), "the click samples it (held between its two samples)");
  await f.ct.releaseStale(new Map([["s-left", { by: "window-a", state: "held" }]]));
  assert.equal(f.ct.isOpen("s-left"), false, "not adopted under the click");
  assert.deepEqual(files, { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } }, "its record stays for the click");
  assert.ok(!f.calls.some((c) => c.startsWith("release") || c.startsWith("handover")), f.calls.join(" | "));
  go(undefined);
  assert.equal(await click, true);
  assert.deepEqual(f.ended, ["6225 c0ffee"]);
});

test("KR: an open on a session the list says is taken, while this window refreshes that take: it goes on to take and open", async () => {
  const f = fake({ window: "now", files: {} });
  (f.ct as unknown as { refreshWanted: Map<string, object> }).refreshWanted.set("s-a", {});
  await f.ct.openTab("s-a", "lane-a", undefined, undefined, "taken by you");
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a"]);
  assert.equal(f.tabs.length, 1);
  assert.deepEqual(f.warned, []);
});

test("KR: two clicks that wait for the sweep's look at the same conversation: it is ended once, handed back once and released once", async () => {
  let go!: (v: unknown) => void;
  const gate = new Promise((r) => (go = r));
  const files: Record<string, TabRecords> = { gone: { "s-left": { pid: 6225, mark: "c0ffee" } } };
  const idle = (): ActivitySample => ({ pids: new Set([6225]), ticks: 100 });
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD }, samples: [idle(), idle(), idle(), idle(), idle(), idle()], waitGate: gate });
  // the start ends with the sweep's look, held between its two samples of s-left
  const start = f.ct.releaseStale(new Map());
  for (let i = 0; i < 20; i++) await settle();
  assert.deepEqual(f.calls.slice(0, 1), ["sample 6225"], "the sweep looks at it, held between its two samples");
  const one = f.ct.freeLeft("s-left", "lane-x");
  const two = f.ct.freeLeft("s-left", "lane-x");
  for (let i = 0; i < 20; i++) await settle();
  go(undefined);
  await start;
  const answers = await Promise.all([one, two]);
  assert.deepEqual(f.ended, ["6225 c0ffee"], f.calls.join(" | "));
  assert.equal(f.calls.filter((c) => c.startsWith("handover")).length, 1, f.calls.join(" | "));
  assert.equal(f.calls.filter((c) => c.startsWith("release")).length, 1, f.calls.join(" | "));
  assert.deepEqual([...answers].sort(), [false, true]);
});

test("Open conversation right after its own hand back: an input or busy refusal from the program still starting is asked again, and the tab opens", async () => {
  const files: Record<string, TabRecords> = { gone: { "s-a": { pid: 6225, mark: "c0ffee" } } };
  const input: Outcome<SessionOpened> = { ok: false, refusal: { code: "session.input", reason: "s-a has typed or queued input; left running" } };
  const f = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD }, opens: [input, { ok: false, refusal: { code: "session.busy", reason: "in a turn" } }] });
  await f.ct.openTab("s-a", "lane-a");
  assert.deepEqual(f.calls, ["release s-a", "handover s-a", "take s-a --as window-a", "open s-a", `wait ${AFTER_HANDBACK_MS}`, "open s-a", `wait ${AFTER_HANDBACK_MS}`, "open s-a"]);
  assert.equal(f.tabs.length, 1, "the tab opens once the program is ready");
  assert.deepEqual(f.warned, []);
  assert.ok(f.logs.some((l) => l.includes("open refused (session.input) right after the hand back; asked again (1 of 4)")), f.logs.join(" | "));
});

test("the retry is only after this click's own hand back, and gives up after its tries with the refusal said", async () => {
  // no hand back by this click: an input refusal is said at once, asked once
  const plain = fake({ opens: [{ ok: false, refusal: { code: "session.input", reason: "unsent input" } }] });
  await plain.ct.openTab("s-a", "lane-a");
  assert.equal(plain.calls.filter((c) => c === "open s-a").length, 1);
  assert.equal(plain.warned.length, 1);
  // after its own hand back, still refused every time: asked 1 + AFTER_HANDBACK_TRIES times, then said, nothing left taken
  const files: Record<string, TabRecords> = { gone: { "s-a": { pid: 6225, mark: "c0ffee" } } };
  const input: Outcome<SessionOpened> = { ok: false, refusal: { code: "session.input", reason: "typed input" } };
  const stuck = fake({ window: "now", files, states: { 6225: "runs" }, alive: { gone: OLD }, open: input });
  await stuck.ct.openTab("s-a", "lane-a");
  assert.equal(stuck.calls.filter((c) => c === "open s-a").length, 1 + AFTER_HANDBACK_TRIES);
  assert.equal(stuck.tabs.length, 0);
  assert.equal(stuck.warned.length, 1);
  assert.equal(stuck.calls.at(-1), "release s-a", "nothing is left taken");
});

test("a release refused because the take had lapsed is logged as released already, not as a refusal; another refusal still says its reason", async () => {
  const f = fake({ release: { ok: false, refusal: { code: "session.free", reason: '"s-a" is not held' } } });
  await f.ct.openTab("s-a", "lane-a");
  f.tabs[0]?.close();
  await settle();
  await settle();
  assert.ok(f.logs.includes("session s-a: released already (its take had lapsed)"), f.logs.join(" | "));
  assert.ok(!f.logs.some((l) => l.includes("release was refused")));
  const g = fake({ release: { ok: false, refusal: { code: "session.other", reason: "held by another identity" } } });
  await g.ct.openTab("s-a", "lane-a");
  g.tabs[0]?.close();
  await settle();
  await settle();
  assert.ok(g.logs.includes("session s-a: release was refused: held by another identity"), g.logs.join(" | "));
});

test("a window that claimed an open request (another machine's Open conversation) opens the conversation here on the desktop too, and hands it back on close; without the flag the desktop keeps its second window", async () => {
  const f = fake({ chat: "window", web: false, folder: "/work/lane-a", chatHere: "ok" });
  await f.ct.openTab("s-a", "s-a", "/work/lane-a", undefined, undefined, { here: true });
  assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a", "chat here c0ffee s-a"], "no second window, no hand-off");
  f.tabs[0]?.close();
  await settled();
  await settled();
  assert.deepEqual(f.calls.slice(3), ["handover s-a --wait-pid 6161", "release s-a"]);
  const g = fake({ chat: "window", web: false, folder: "/work/lane-a", chatHere: "ok" });
  await g.ct.openTab("s-a", "s-a", "/work/lane-a");
  assert.equal(g.calls[2], "window /work/lane-a", "the desktop without the flag: its second window, after the open");
});

test("the window closed before its chat was up (over SSH its process runs on): the session is handed back and its take ends, no terminal tab opens in a window nobody sees; a window that answers gets the terminal tab as before", async () => {
  for (const o of [{ web: false, opts: { here: true } }, { web: true, opts: {} }]) {
    const f = fake({ web: o.web, folder: "/work/lane-a", chatHere: "throws", answers: false });
    await f.ct.openTab("s-a", "lane-a", "/work/lane-a", undefined, undefined, o.opts);
    assert.deepEqual(f.calls, ["take s-a --as window-a", "open s-a", "chat here c0ffee s-a", "answers?", "end own c0ffee", "handover s-a", "release s-a", "late? c0ffee s-a"], "a chat that comes up late is looked for once the session is back");
    assert.equal(f.lateStops[0]?.(), false);
    assert.equal(f.tabs.length, 0, "no terminal tab");
    assert.equal(f.ct.isOpen("s-a"), false);
    assert.deepEqual(f.warned, ["lane-a's conversation did not open: its window stopped answering, so lane-a was handed back"]);
    assert.ok(f.logs.some((l) => l.includes("this window does not answer any more")));
    // a click on Open again: the chat that starts now is wanted, from the click on
    const again = f.ct.openTab("s-a", "lane-a", "/work/lane-a", undefined, undefined, o.opts);
    assert.equal(f.lateStops[0]?.(), true, "while it is opening");
    await again;
  }
  // a restored tab's chat runs on in the closed window: ended first, and the hand back waits for it
  const own = fake({ web: false, folder: "/work/lane-a", chatHere: "throws", answers: false, ownChat: 7171 });
  await own.ct.openTab("s-a", "lane-a", "/work/lane-a", undefined, undefined, { here: true });
  assert.deepEqual(own.calls.slice(4), ["end own c0ffee", "handover s-a --wait-pid 7171", "release s-a", "late? c0ffee s-a"]);
  const g = fake({ web: false, folder: "/work/lane-a", chatHere: "throws", answers: true });
  await g.ct.openTab("s-a", "lane-a", "/work/lane-a", undefined, undefined, { here: true });
  assert.deepEqual(g.calls, ["take s-a --as window-a", "open s-a", "chat here c0ffee s-a", "answers?"]);
  assert.equal(g.tabs.length, 1);
  assert.equal(g.ct.isOpen("s-a"), true);
});
