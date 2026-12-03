// Host actions: a package names an action, the window's config maps the command line, the shell runs only that.
// Pure parts (config, filling, quoting, when, a real process), the rows block's line 2 and two-click confirm
// (fake clock), and the whole path through a composition host with a fake runner.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import {
  commandFor, displayLine, fillArgv, HOST_CAPABILITY, hostRay, parseHostAct, parseHostConfig, parseHostRay, restoreHostActs, runCommand, shellQuote, terminalName, whenAllows, withHostActs,
  type HostBackend, type HostCommand, type HostConfig, type HostRunResult,
} from "../src/host-actions.js";
import { loadBuiltin } from "../src/composition/qm-area.js";
import { PackagesArea, viewSubject, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { CompositionHost, VSCODE_PROVIDES } from "../src/composition/host.js";
import { assertUiListing } from "../src/packages/listing.js";
import type { Loaded } from "../src/packages/model.js";
import type { UiListing } from "../src/packages/listing.js";
import type { Transport } from "../src/transport/port.js";
import { listed, PKGS, reader } from "./pkg-helpers.js";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Any = any;
const media = (p: string): Promise<Any> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href);

// ---- the window config

test("host.json: a good file maps ids to argv, env and cwd; sources are tolerated", () => {
  const r = parseHostConfig(JSON.stringify({ sources: { "p/s": { argv: ["x"] } }, actions: { "p/stop": { argv: ["tool", "stop", "${name}"], env: { A: "1" }, cwd: "/w" }, "p/attach": { argv: ["tool", "attach", "${name}"] } } }));
  assert.equal(r.log, undefined);
  assert.deepEqual([...r.config.actions.keys()], ["p/stop", "p/attach"]);
  assert.deepEqual(r.config.actions.get("p/stop"), { argv: ["tool", "stop", "${name}"], env: { A: "1" }, cwd: "/w" });
  assert.deepEqual(r.config.actions.get("p/attach"), { argv: ["tool", "attach", "${name}"], env: {} });
});

test("host.json: missing or broken means no host actions, with one log line; a bad entry is left out, not guessed", () => {
  for (const text of [undefined, "{ not json", "[]", '"x"', '{"actions": []}']) {
    const r = parseHostConfig(text);
    assert.equal(r.config.actions.size, 0, String(text));
    assert.match(r.log ?? "", /^host actions: /, String(text));
    assert.equal((r.log ?? "").split("\n").length, 1);
  }
  const some = parseHostConfig(JSON.stringify({ actions: { "p/ok": { argv: ["a"] }, "p/shell": { argv: "rm -rf x" }, "p/empty": { argv: [] }, "p/env": { argv: ["a"], env: { K: 1 } }, "p/blank": { argv: [""] } } }));
  assert.deepEqual([...some.config.actions.keys()], ["p/ok"], "a shell string, an empty line, a bad env or a blank command is never offered");
  assert.match(some.log ?? "", /"p\/shell".*"p\/empty".*"p\/env".*"p\/blank".*left out/);
});

test("an id the file does not map is not offered: commandFor says why", () => {
  const cfg = parseHostConfig(JSON.stringify({ actions: { "p/stop": { argv: ["tool", "${name}"] } } })).config;
  const act = parseHostAct({ id: "attach", label: "Attach", kind: "terminal", holes: { name: "row.name" } }, "f");
  const r = commandFor(cfg, "p", act, { name: "x" });
  assert.ok("why" in r && /p\/attach is not mapped/.test(r.why));
});

// ---- holes

test("a hole value stays ONE argv element: spaces, quotes, $, ;, a leading -, and a value that looks like a hole", () => {
  const nasty = ["a b", `it's "q"`, "$HOME", "$(id)", "x; rm -rf /", "-rf", "--flag=1", "${other}", "$&", "`id`", "", "a\nb"];
  for (const v of nasty) {
    const r = fillArgv(["tool", "stop", "${name}", "--name=${name}", "pre-${name}-post"], { name: v });
    assert.ok("argv" in r);
    assert.deepEqual(r.argv, ["tool", "stop", v, `--name=${v}`, `pre-${v}-post`], JSON.stringify(v));
    assert.equal(r.argv.length, 5, "a value never adds an argument");
  }
});

test("a hole the act does not fill is an error, never a half-filled line", () => {
  const r = fillArgv(["tool", "${nope}"], { name: "x" });
  assert.ok("why" in r && /hole nope/.test(r.why));
});

test("holes: row.<column> from the clicked row (absent column is empty), anything else a literal", () => {
  const act = parseHostAct({ id: "a", label: "A", kind: "plain", holes: { name: "row.name", mode: "view", gone: "row.missing" } }, "f");
  const cfg = parseHostConfig(JSON.stringify({ actions: { "p/a": { argv: ["t", "${name}", "${mode}", "${gone}"], env: { E: "1" } } } })).config;
  const r = commandFor(cfg, "p", act, { name: "s 1" });
  assert.ok("command" in r);
  assert.deepEqual(r.command, { argv: ["t", "s 1", "view", ""], env: { E: "1" } });
  assert.equal(terminalName(act, { name: "s 1" }), "A s 1 view ");
});

test("display quoting: plain words as they are, anything else in single quotes", () => {
  assert.equal(shellQuote("abc-1.2/x:y"), "abc-1.2/x:y");
  assert.equal(shellQuote("a b"), "'a b'");
  assert.equal(shellQuote(""), "''");
  assert.equal(shellQuote("it's"), `'it'\\''s'`);
  assert.equal(displayLine(["tool", "stop", "x; y", "$HOME"]), "tool stop 'x; y' '$HOME'");
});

// ---- when

test("when: the act is for rows whose column has one of the values", () => {
  const a = parseHostAct({ id: "a", label: "A", kind: "plain", when: { column: "state", in: ["idle", "busy"] } }, "f");
  assert.equal(whenAllows(a, { state: "idle" }), true);
  assert.equal(whenAllows(a, { state: "gone" }), false);
  assert.equal(whenAllows(a, {}), false);
  assert.equal(whenAllows(parseHostAct({ id: "b", label: "B", kind: "plain" }, "f"), {}), true);
});

// ---- the declaration

test("a package act with an unknown kind is refused, naming the file and the act", () => {
  assert.throws(() => parseHostAct({ id: "x", label: "X", kind: "background" }, "ui/compositions/c.json"), /ui\/compositions\/c\.json: host act "x": kind "background" is not plain or terminal/);
  assert.throws(() => parseHostAct({ id: "x", label: "X", kind: "plain", holes: { a: 1 } }, "f"), /hole a/);
  assert.throws(() => parseHostAct({ id: "x", label: "X", kind: "plain", confirm: "yes" }, "f"), /confirm/);
  assert.throws(() => parseHostAct({ id: "x", label: "X", kind: "plain", when: { column: "c" } }, "f"), /when/);
});

test("host acts go through the plan library as marker acts and come back as the declared act", () => {
  const decl = { composition: "c", parts: [{ id: "p", blocks: [{ id: "b", acts: [{ intent: "sign", label: "S", control: "k" }, { intent: "host", id: "stop", label: "Stop", kind: "plain", confirm: true, holes: { name: "row.name" } }] }] }] };
  const w = withHostActs(decl, "pk", "f");
  const acts = ((w.decl["parts"] as Any)[0].blocks[0].acts) as Any[];
  assert.deepEqual(acts[0], { intent: "sign", label: "S", control: "k" });
  assert.deepEqual(acts[1], { intent: "run", label: "Stop", ray: hostRay("pk", "stop") });
  assert.deepEqual(parseHostRay(acts[1].ray), { pkg: "pk", id: "stop" });
  const plan = { uses: [{ acts: [acts[0], acts[1]] }] };
  const back = restoreHostActs(plan, (p) => (p === "pk" ? w.acts : undefined));
  assert.deepEqual(back.uses[0]?.acts?.[1], { id: "stop", label: "Stop", kind: "plain", holes: { name: "row.name" }, confirm: true, intent: "host", package: "pk", fields: {} });
  assert.deepEqual(back.uses[0]?.acts?.[0], acts[0]);
  assert.throws(() => withHostActs({ parts: [{ blocks: [{ acts: [{ intent: "host", id: "a", label: "A", kind: "plain" }, { intent: "host", id: "a", label: "A2", kind: "plain" }] }] }] }, "pk", "f"), /declared twice and differs/);
  assert.doesNotThrow(() => withHostActs({ parts: [{ blocks: [{ acts: [{ intent: "host", id: "a", label: "A", kind: "plain" }] }, { acts: [{ intent: "host", id: "a", label: "A", kind: "plain" }] }] }] }, "pk", "f"), "the identical act on two uses");
});

test("ui list: a package's hostSources are read and kept, and an odd shape never refuses the listing", () => {
  const base = { name: "p", package: `sha256:${"1".repeat(64)}`, revision: `sha256:${"2".repeat(64)}`, label: "1", dir: "d", allowed: true, ui: [], blocks: [], compositions: [], refused: [], members: [] };
  const l = assertUiListing({ packages: [{ ...base, hostSources: [{ id: "sessions", format: "rows", columns: ["name"], read: ["open"] }, "junk"] }, { ...base, hostSources: "odd" }, { ...base, hostSources: null }, base] });
  assert.deepEqual(l.packages[0]?.hostSources, [{ id: "sessions", format: "rows", columns: ["name"], read: ["open"] }]);
  assert.equal(l.packages[1]?.hostSources, undefined);
  assert.equal(l.packages.length, 4);
});

test("the capability is one constant, and this host provides it", () => {
  assert.equal(HOST_CAPABILITY, "host@1");
  assert.ok((VSCODE_PROVIDES as readonly string[]).includes(HOST_CAPABILITY));
});

// ---- a real process

test("runCommand: no shell (one element stays one argument), the first stdout line, the first stderr line or the exit code, a timeout", async () => {
  const node = process.execPath;
  const env = { ...process.env };
  const echo = await runCommand({ argv: [node, "-e", "console.log(process.argv.slice(1).join('|')); console.log('second')", "a b; echo hi", "$HOME", "-x"], env: {} }, { cwd: process.cwd(), env });
  assert.deepEqual(echo, { ok: true, line: "a b; echo hi|$HOME|-x" });
  const err = await runCommand({ argv: [node, "-e", "console.error('\\nwhy not'); console.error('more'); process.exit(3)"], env: {} }, { cwd: process.cwd(), env });
  assert.deepEqual(err, { ok: false, line: "why not" });
  const code = await runCommand({ argv: [node, "-e", "process.exit(4)"], env: {} }, { cwd: process.cwd(), env });
  assert.deepEqual(code, { ok: false, line: "exit code 4" });
  const missing = await runCommand({ argv: ["/nonexistent/kton-host-act"], env: {} }, { cwd: process.cwd(), env });
  assert.equal(missing.ok, false);
  const withEnv = await runCommand({ argv: [node, "-e", "console.log(process.env.HOST_ACT_X)"], env: { HOST_ACT_X: "from-config" } }, { cwd: process.cwd(), env });
  assert.deepEqual(withEnv, { ok: true, line: "from-config" });
  const slow = await runCommand({ argv: [node, "-e", "setTimeout(() => {}, 30000)"], env: {} }, { cwd: process.cwd(), env, timeoutMs: 300 });
  assert.equal(slow.ok, false);
  assert.match(slow.line, /^timed out after /);
});

// ---- the rows block

test("confirm: the first click arms, a second within 5 s runs it, otherwise it reverts (fake clock)", async () => {
  const { confirmGate, CONFIRM_MS } = await media("viewers/rows/rows.js");
  assert.equal(CONFIRM_MS, 5000);
  let t = 1000;
  const g = confirmGate({ now: () => t });
  assert.equal(g.click("stop|a"), "arm");
  assert.equal(g.isArmed("stop|a"), true);
  t += 4999;
  assert.equal(g.click("stop|a"), "run");
  assert.equal(g.isArmed("stop|a"), false, "a run clears it: the next click arms again");
  assert.equal(g.click("stop|a"), "arm");
  t += 5001;
  assert.equal(g.isArmed("stop|a"), false, "after 5 s it reverts");
  assert.equal(g.click("stop|a"), "arm", "a late second click is a first click");
  assert.equal(g.click("stop|b"), "arm", "another row is its own gate");
});

test("line 2: Running · n s, Done · first line · hh:mm, Failed · why", async () => {
  const { hostStatusText } = await media("viewers/rows/rows.js");
  assert.equal(hostStatusText({ phase: "running", since: 1000 }, 13000), "Running · 12 s");
  assert.equal(hostStatusText({ phase: "running", since: 5000 }, 4000), "Running · 0 s");
  const at = new Date(2026, 11, 3, 14, 5).getTime();
  assert.equal(hostStatusText({ phase: "done", out: "stopped s1", at }, 0), "Done · stopped s1 · 14:05");
  assert.equal(hostStatusText({ phase: "done", out: "", at }, 0), "Done · 14:05");
  assert.equal(hostStatusText({ phase: "failed", why: "exit code 2" }, 0), "Failed · exit code 2");
});

test("tooltip: ends with the filled-in command line; the frame's quoting is the shell's", async () => {
  const m = await media("viewers/rows/rows.js");
  const act = { label: "Stop", argv: ["tool", "stop", "${name}", "--in=${dir}"], holes: { name: "row.name", dir: "row.dir" } };
  const row = { name: { value: "s 1" }, dir: { value: "/w/it's" } };
  assert.equal(m.hostTip(act, row), "Stop\nRuns: tool stop 's 1' '--in=/w/it'\\''s'");
  assert.equal(m.hostFilled(act, row), displayLine(["tool", "stop", "s 1", "--in=/w/it's"]));
  assert.equal(m.hostTip({ label: "Stop" }, row), "Stop", "no mapped line, no line shown");
  for (const s of ["", "a", "a b", "x;y", "it's", "-f", "$X"]) assert.equal(m.shellQuote(s), shellQuote(s));
  assert.equal(m.hostAllows({ when: { column: "state", in: ["idle"] } }, { state: { value: "idle" } }), true);
  assert.equal(m.hostAllows({ when: { column: "state", in: ["idle"] } }, { state: { value: "held" } }), false);
});

const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
async function draw(acts: Any[], rows: Array<Record<string, string>>): Promise<string> {
  const m = await media("viewers/rows/rows.js");
  const bind = (r: Record<string, string>) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { value: v }]));
  const el: Any = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { key: "u", options: { target: "name", columns: ["name", "state"] }, acts }, kit: { esc }, request: async () => ({ head: { vars: ["name", "state"] }, results: { bindings: rows.map(bind) } }), intent: async () => ({}), setState: () => {} });
  await new Promise((r) => setTimeout(r, 20));
  return el.innerHTML as string;
}

test("rows: a host act is a row button only where `when` allows (not even disabled elsewhere), with its command line in the tooltip", async () => {
  const stop = { intent: "host", id: "stop", label: "Stop", kind: "plain", confirm: true, holes: { name: "row.name" }, when: { column: "state", in: ["idle", "busy"] }, argv: ["tool", "stop", "${name}"] };
  const html = await draw([stop], [{ name: "s1", state: "idle" }, { name: "s2", state: "gone" }]);
  assert.equal((html.match(/data-row-host=/g) ?? []).length, 1, html);
  assert.match(html, /data-row-host="0"[^>]*data-tip="Stop&#10;Runs: tool stop s1"|data-row-host="0"[^>]*data-tip="Stop\nRuns: tool stop s1"/);
  assert.equal((html.match(/data-host-out/g) ?? []).length, 1, "a status line only on the row that has the act");
  assert.doesNotMatch(html, /data-row-host="1"/);
});

// ---- the whole path: a composition host with a fake runner

const builtin = () => loadBuiltin(join(process.cwd(), "media", "workbench"));

function fake(config: HostConfig) {
  const calls: Array<{ kind: "exec" | "terminal"; name?: string; cmd: HostCommand }> = [];
  const shown = new Set<string>();
  let cfg = config;
  const listeners: Array<() => void> = [];
  let gate: (() => void) | undefined;
  let result: HostRunResult = { ok: true, line: "stopped" };
  const backend: HostBackend = {
    config: () => cfg,
    exec: async (cmd) => {
      calls.push({ kind: "exec", cmd });
      if (gate) await new Promise<void>((r) => (gate = r));
      return result;
    },
    terminal: (name, cmd) => {
      calls.push({ kind: "terminal", name, cmd });
      if (shown.has(name)) return "shown";
      shown.add(name);
      return "opened";
    },
    onChange: (cb) => void listeners.push(cb),
  };
  return {
    backend,
    calls,
    set: (c: HostConfig) => ((cfg = c), listeners.forEach((l) => l())),
    hold: () => (gate = () => undefined),
    release: () => {
      const g = gate;
      gate = undefined;
      g?.();
    },
    answer: (r: HostRunResult) => (result = r),
  };
}

const CFG = parseHostConfig(JSON.stringify({ actions: { "qa.hostacts/stop": { argv: ["tool", "stop", "${name}"], env: { E: "1" } }, "qa.hostacts/attach": { argv: ["tool", "attach", "${name}", "${mode}"] } } })).config;

function view(h: ReturnType<typeof fake>) {
  const fx = [listed(join(PKGS, "views", "qa.hostacts"), "qa.hostacts")];
  const posts: Array<Record<string, unknown>> = [];
  const logs: string[] = [];
  const errors: string[] = [];
  const rows = [
    { name: "s1", state: "idle", dir: "/w/1" },
    { name: "s2", state: "gone", dir: "/w/2" },
  ];
  const t = {
    uiList: async () => ({ ok: true, value: { packages: fx.map((f) => f.pkg) } as UiListing }),
    uiCat: async (pkg: string, hash: string) => reader(...fx)(pkg, hash),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async () => ({ ok: true, value: { results: { head: { vars: ["name", "state", "dir"] }, results: { bindings: rows.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, { type: "literal", value: v }]))) } } } }),
  } as unknown as Transport;
  const ui: CompositionUi = {
    showComposition: () => ({ post: (m) => posts.push(m as Record<string, unknown>), urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    closePanel: () => undefined,
    openPanels: () => [],
    info: () => undefined,
    error: (x) => errors.push(x),
    log: (l) => logs.push(l),
  };
  const path: ActPath = { act: async () => "cancelled", open: async () => "opened", identityName: () => "role-a", host: h.backend };
  return { area: new PackagesArea(t, ui, path, new Map(), builtin()), posts, logs, errors };
}

async function open(w: ReturnType<typeof view>) {
  await w.area.refresh();
  const e = (w.area.loaded as Loaded).entries.find((x) => x.package === "qa.hostacts");
  assert.ok(e, w.errors.join("; "));
  const host = (await w.area.openSlot(`qa.hostacts/${e.file}`, viewSubject(e))) as CompositionHost;
  assert.ok(host instanceof CompositionHost, w.errors.join("; "));
  const u = host.plan.uses[0] as unknown as { key: string };
  await host.onMessage({ type: "kton:ready" });
  await host.onMessage({ type: "kton:request", id: "q1", cap: "query@1", args: { use: u.key } });
  return { host, key: u.key };
}
const sentActs = (w: ReturnType<typeof view>): Any[] => ((w.posts.filter((m) => m["type"] === "kton:set").at(-1) as Any).plan.uses[0].blockActs ?? []) as Any[];
const intent = (key: string, id: string, act: string, target: string) => ({ type: "kton:intent", intent: { id, kind: "host", from: key, act, target } });
const last = (w: ReturnType<typeof view>) => w.posts.at(-1) as Any;

test("host acts: the plan carries them as declared, the frame is sent only the mapped ones with their line", async () => {
  const h = fake(CFG);
  const w = view(h);
  const { host } = await open(w);
  const acts = (host.plan.uses[0]?.acts ?? []) as Any[];
  assert.deepEqual(acts.map((a) => [a.intent, a.id, a.kind, a.package]), [["host", "stop", "plain", "qa.hostacts"], ["host", "attach", "terminal", "qa.hostacts"]]);
  assert.deepEqual(sentActs(w).map((a) => [a.id, a.argv]), [["stop", ["tool", "stop", "${name}"]], ["attach", ["tool", "attach", "${name}", "${mode}"]]]);
  assert.ok(sentActs(w).every((a) => !("env" in a) && !("cwd" in a)), "env and cwd stay in the window");
  // an id the file does not map is not offered at all
  h.set(parseHostConfig(JSON.stringify({ actions: { "qa.hostacts/attach": { argv: ["tool", "attach", "${name}"] } } })).config);
  await new Promise((r) => setTimeout(r, 5));
  assert.deepEqual(sentActs(w).map((a) => a.id), ["attach"], "the config changed: the frame was sent its set again");
  h.set(parseHostConfig(undefined).config);
  await new Promise((r) => setTimeout(r, 5));
  assert.deepEqual(sentActs(w), [], "no file, no host actions");
});

test("a plain act runs the mapped line with the row's values and answers its first line; nothing is signed or recorded", async () => {
  const h = fake(CFG);
  const w = view(h);
  const { host, key } = await open(w);
  await host.onMessage(intent(key, "i1", "stop", "s1"));
  assert.deepEqual(h.calls, [{ kind: "exec", cmd: { argv: ["tool", "stop", "s1"], env: { E: "1" } } }]);
  const r = last(w);
  assert.equal(r.type, "kton:data");
  assert.equal(r.result.host.ok, true);
  assert.equal(r.result.host.line, "stopped");
  assert.ok(w.logs.some((l) => l.endsWith("host act qa.hostacts/stop: done: stopped (tool stop s1)")), w.logs.join("\n"));
  h.answer({ ok: false, line: "no such session" });
  await host.onMessage(intent(key, "i2", "stop", "s1"));
  assert.deepEqual([last(w).result.host.ok, last(w).result.host.line], [false, "no such session"], "a failure is an answer, not a refusal");
});

test("the frame cannot choose the command, the row or the kind: unknown act, unserved row, a row `when` excludes, an unmapped id are refused", async () => {
  const h = fake(CFG);
  const w = view(h);
  const { host, key } = await open(w);
  await host.onMessage(intent(key, "a", "format-disk", "s1"));
  assert.match(JSON.stringify(last(w)), /declares no host act/);
  await host.onMessage(intent(key, "b", "stop", "not-a-row"));
  assert.match(JSON.stringify(last(w)), /about a row this block was shown/);
  await host.onMessage(intent(key, "c", "stop", "s2"));
  assert.match(JSON.stringify(last(w)), /not offered on this row/);
  // a frame that smuggles an argv or hole values changes nothing: only the plan's act and the served row count
  await host.onMessage({ type: "kton:intent", intent: { id: "d", kind: "host", from: key, act: "stop", target: "s1", argv: ["rm", "-rf", "/"], row: { name: "x; y" }, holes: { name: "evil" } } });
  assert.deepEqual(h.calls.map((c) => c.cmd.argv), [["tool", "stop", "s1"]]);
  h.set(parseHostConfig(JSON.stringify({ actions: {} })).config);
  await host.onMessage(intent(key, "e", "stop", "s1"));
  assert.match(JSON.stringify(last(w)), /not mapped/);
  assert.equal(h.calls.length, 1);
});

test("one run per act and row at a time", async () => {
  const h = fake(CFG);
  const w = view(h);
  const { host, key } = await open(w);
  h.hold();
  const first = host.onMessage(intent(key, "r1", "stop", "s1"));
  await new Promise((r) => setTimeout(r, 5));
  await host.onMessage(intent(key, "r2", "stop", "s1"));
  assert.match(JSON.stringify(last(w)), /already running/);
  assert.equal(h.calls.length, 1);
  h.release();
  await first;
  await host.onMessage(intent(key, "r3", "stop", "s1"));
  assert.equal(h.calls.length, 2, "ended: the act runs again");
});

test("a terminal act opens a terminal named after the label and its hole values, and shows that one when it is open", async () => {
  const h = fake(CFG);
  const w = view(h);
  const { host, key } = await open(w);
  await host.onMessage(intent(key, "t1", "attach", "s1"));
  await host.onMessage(intent(key, "t2", "attach", "s1"));
  await host.onMessage(intent(key, "t3", "attach", "s2"));
  assert.deepEqual(h.calls.map((c) => [c.kind, c.name, c.cmd.argv]), [
    ["terminal", "Attach s1 view", ["tool", "attach", "s1", "view"]],
    ["terminal", "Attach s1 view", ["tool", "attach", "s1", "view"]],
    ["terminal", "Attach s2 view", ["tool", "attach", "s2", "view"]],
  ]);
  assert.match(JSON.stringify(w.posts.filter((m) => (m as Any).result?.host).map((m) => (m as Any).result.host.terminal)), /\["opened","shown","opened"\]/);
});

test("a host that has no host backend refuses a host act; one with the act unmapped never offers it", async () => {
  const h = fake(CFG);
  const w = view(h);
  const { host, key } = await open(w);
  (host as Any).backend = { ...(host as Any).backend, host: undefined };
  await host.onMessage(intent(key, "n", "stop", "s1"));
  assert.match(JSON.stringify(last(w)), /no host actions/);
});
