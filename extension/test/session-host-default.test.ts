// The session module's package without a host.json: a window whose cockpit has the session module maps the workgroup
// source and acts to that cockpit itself; .kton/local/host.json wins key by key, and a window that maps the source owns
// the package's mapping (a read-only window stays read-only). Through the real area and side-bar act lookup.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { attachLine, commandFor, MACHINE_FLAG, remoteMachine, parseHostConfig, sessionHomeEnv, withSessionHome, sessionCockpitOf, WindowHostConfig, withSessionCockpit, type HostBackend, type HostCommand, type HostConfig, type SessionCockpit } from "../src/host-actions.js";
import { HostSources, parseMachineRows } from "../src/host-sources.js";
import { offeredActs, type PlacedTree } from "../src/side-bar.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import { cockpitHasSessionMachines, MACHINES_WORD, type Transport } from "../src/transport/port.js";
import type { UiListing } from "../src/packages/listing.js";
import { listed, PKGS, reader } from "./pkg-helpers.js";

// the workgroup package's shape: qa.nbs's Sessions tree (source "sessions", bySurface) listed as workgroup, with workgroup's three acts
const LIVE = ["idle", "busy", "attached", "held", "prompt"];
const ACTS = [
  { intent: "host", id: "start", label: "Start", kind: "plain", holes: { name: "row.name" }, when: { column: "state", in: ["stopped"] } },
  { intent: "host", id: "stop", label: "Stop", kind: "plain", confirm: true, holes: { name: "row.name" }, when: { column: "state", in: LIVE } },
  { intent: "host", id: "attach", label: "Attach", kind: "terminal", holes: { name: "row.name" }, when: { column: "state", in: LIVE } },
];
const WORKGROUP = listed(join(PKGS, "views", "qa.nbs"), "workgroup", "4", (p, b) => {
  if (p !== "ui/compositions/surface-tree.json") return b;
  const c = JSON.parse(b.toString("utf8")) as { parts: Array<{ blocks: Array<Record<string, unknown>> }> };
  (c.parts[0]?.blocks[0] as Record<string, unknown>)["acts"] = ACTS;
  return Buffer.from(JSON.stringify(c));
});
const COCKPIT: SessionCockpit = { executable: "/opt/kton/cockpit", env: { KTON_SESSION_HOME: "/srv/sessions" }, cwd: "/work/window" };
const NOT_OFFERED = "side bar: workgroup/surface-tree is not offered: its host source workgroup/sessions is not mapped in .kton/local/host.json";
const BUILTIN_LOG = "host config: workgroup/sessions and its acts mapped to this window's cockpit (no .kton/local/host.json entry)";
const NO: HostConfig = { actions: new Map(), sources: new Map() };
const decl = (id: string) => ({ id, label: id, kind: "plain" as const, holes: { name: "row.name" } });

/** The window: the area over the workgroup package, a host backend over the config as read plus the cockpit. */
function world(hostJson: string | undefined, cockpit: SessionCockpit | undefined) {
  const logs: string[] = [];
  const cfg = new WindowHostConfig((l) => logs.push(l));
  cfg.setRead(parseHostConfig(hostJson).config);
  cfg.setCockpit(cockpit);
  const captured: HostCommand[] = [];
  const sources = new HostSources({ config: () => cfg.config(), capture: async (cmd) => (captured.push(cmd), { ok: true, stdout: JSON.stringify([{ name: "a", state: "stopped" }]) }) });
  const hb: HostBackend = { config: () => cfg.config(), exec: async () => ({ ok: true, line: "" }), terminal: () => "opened", onChange: () => undefined, sources };
  const t = {
    uiList: async () => ({ ok: true, value: { packages: [WORKGROUP.pkg] } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(WORKGROUP)(pkg, h),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async () => ({ ok: true, value: { results: { head: { vars: [] }, results: { bindings: [] } } } }),
  } as unknown as Transport;
  const ui: CompositionUi = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [], info: () => undefined, error: () => undefined, log: (l) => logs.push(l) };
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa", host: hb };
  const area = new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  return { area, cfg, hb, sources, captured, logs };
}
const tree = (placed: readonly PlacedTree[]) => placed.find((p) => p.key === "workgroup/surface-tree");
const actIds = (w: ReturnType<typeof world>, p: PlacedTree, state: string) => offeredActs(p, { name: "a", state }, w.hb).map((o) => o.act.id);

test("no host.json, the session module present: the source and the three acts run in the window's cockpit, ${name} filled, the Sessions tree offered, said once", async () => {
  const w = world(undefined, COCKPIT);
  const c = w.cfg.config();
  const line = (...a: string[]) => ({ argv: [COCKPIT.executable, "session", ...a], env: { KTON_SESSION_HOME: "/srv/sessions" }, cwd: "/work/window" });
  assert.deepEqual(c.sources?.get("workgroup/sessions"), line("list", "--json"));
  for (const act of ["start", "stop", "attach"]) assert.deepEqual(c.actions.get(`workgroup/${act}`), line(act, "${name}"), act);
  const r = commandFor(c, "workgroup", decl("start"), { name: "lane one" });
  assert.deepEqual(r, { command: { argv: [COCKPIT.executable, "session", "start", "lane one"], env: { KTON_SESSION_HOME: "/srv/sessions" }, cwd: "/work/window" } });
  await w.area.refresh();
  const p = tree(await w.area.placedTrees());
  assert.ok(p, `the Sessions tree is offered: ${w.logs.join(" | ")}`);
  assert.deepEqual(actIds(w, p, "stopped"), ["start"]);
  assert.deepEqual(actIds(w, p, "idle"), ["stop", "attach"]);
  // the source reads the cockpit's session list
  const ans = await w.sources.refresh({ package: "workgroup", id: "sessions", format: "rows", columns: ["name", "state"] });
  assert.deepEqual(ans, { ok: true, format: "rows", columns: ["name", "state"], rows: [{ name: "a", state: "stopped" }] });
  assert.deepEqual(w.captured[0], line("list", "--json"));
  // logged once, not on every read of the file
  w.cfg.setRead(parseHostConfig(undefined).config);
  assert.deepEqual(w.logs.filter((l) => l === BUILTIN_LOG).length, 1, w.logs.join(" | "));
  assert.equal(w.logs.some((l) => l.startsWith(NOT_OFFERED)), false);
});

test("no session module: no built-in mapping, the Sessions tree is not offered and the log says so", async () => {
  const w = world(undefined, undefined);
  assert.equal(w.cfg.config().sources?.has("workgroup/sessions"), false);
  assert.equal(w.cfg.config().actions.size, 0);
  await w.area.refresh();
  assert.equal(tree(await w.area.placedTrees()), undefined);
  assert.equal(w.logs.filter((l) => l.startsWith(NOT_OFFERED)).length, 1, w.logs.join(" | "));
  assert.equal(w.logs.includes(BUILTIN_LOG), false);
});

test("host.json maps the source to a file (a read-only window): that line is read and no acts are added", async () => {
  const w = world(JSON.stringify({ sources: { "workgroup/sessions": { argv: ["cat", "/mnt/sessions/list.json"] } } }), COCKPIT);
  const c = w.cfg.config();
  assert.deepEqual(c.sources?.get("workgroup/sessions"), { argv: ["cat", "/mnt/sessions/list.json"], env: {} });
  assert.equal(c.actions.size, 0, "read-only stays read-only");
  await w.area.refresh();
  const p = tree(await w.area.placedTrees());
  assert.ok(p, "offered over the file");
  assert.deepEqual(actIds(w, p, "stopped"), []);
  assert.deepEqual(actIds(w, p, "idle"), []);
  assert.equal(w.logs.some((l) => l.startsWith("host config: ")), false, w.logs.join(" | "));
});

test("host.json maps everything: used as written, the built-in mapping is not used", () => {
  const mine = (a: string) => ({ argv: ["/usr/local/bin/cs", "session", a, "${name}"], env: { KTON_SESSION_HOME: "/elsewhere" } });
  const text = JSON.stringify({ sources: { "workgroup/sessions": { argv: ["/usr/local/bin/cs", "session", "list", "--json"] } }, actions: { "workgroup/start": mine("start"), "workgroup/stop": mine("stop"), "workgroup/attach": mine("attach") } });
  const w = world(text, COCKPIT);
  assert.deepEqual(w.cfg.config(), parseHostConfig(text).config);
  assert.equal(w.logs.some((l) => l.startsWith("host config: ")), false);
});

test("host.json maps an act but not the source: that act as written, the source and the other acts built in", () => {
  const read: HostConfig = parseHostConfig(JSON.stringify({ actions: { "workgroup/start": { argv: ["mine", "${name}"] } } })).config;
  const r = withSessionCockpit(read, COCKPIT);
  assert.deepEqual(r.added, ["workgroup/sessions", "workgroup/stop", "workgroup/attach"]);
  assert.deepEqual(r.config.actions.get("workgroup/start"), { argv: ["mine", "${name}"], env: {} });
  assert.equal(r.config.actions.get("workgroup/stop")?.argv[0], COCKPIT.executable);
  // other packages' ids are never mapped
  assert.deepEqual([...(r.config.sources?.keys() ?? [])], ["workgroup/sessions"]);
});

test("the cockpit answers later: the mapping comes and goes with it, and the cockpit's env carries over as it is", () => {
  const w = world(undefined, undefined);
  assert.equal(w.cfg.setCockpit({ executable: "cockpit", cwd: "/w" }), true);
  assert.deepEqual(w.cfg.config().sources?.get("workgroup/sessions"), { argv: ["cockpit", "session", "list", "--json"], env: {}, cwd: "/w" });
  assert.equal(w.cfg.setCockpit(undefined), true);
  assert.equal(w.cfg.config().sources?.has("workgroup/sessions"), false);
  assert.equal(w.cfg.setCockpit(undefined), false, "nothing built in before or after: no change");
});

test("kton-review 883: the controller's decision: the workgroup package maps to the cockpit only when it has the session module", () => {
  const c: SessionCockpit = { executable: "/usr/local/bin/cockpit", env: { KTON_SESSION_HOME: "/h" }, cwd: "/repo" };
  assert.equal(sessionCockpitOf(c, false), undefined, "no session module: nothing built in");
  assert.equal(sessionCockpitOf(undefined, true), undefined, "no cockpit: nothing built in");
  assert.deepEqual(sessionCockpitOf(c, true), c, "the session module: the window's own cockpit, its env and folder");
  assert.deepEqual(sessionCockpitOf({ executable: "/c" }, true), { executable: "/c", env: {} }, "no env or folder: none invented");
});

// ---- the sessions of every machine (session list --json --machines), only where the module lists the word

const MACHINES = {
  machines: [
    { machine: "pc", local: true, asOf: "2026-12-22T09:00:00Z", sessions: [{ name: "a", state: "idle", status: "idle", dir: "/home/u/a" }] },
    { machine: "buildhost", dest: "build", asOf: "2026-12-22T08:59:00Z", stale: false, sessions: [{ name: "a", state: "busy", dir: "/srv/a" }, { name: "b", state: "stopped" }] },
    { machine: "other", dest: "oth", asOf: "2026-12-22T07:30:00Z", stale: true, sessions: [{ name: "c", state: "idle", dir: "/x/c" }] },
  ],
  problems: [{ machine: "other", why: "ssh: connect to host oth port 22: timed out" }],
};

test("the machines word: the built-in list asks for every machine and its acts take --machine; without the word, exactly as before", () => {
  assert.equal(MACHINES_WORD, "session.machines");
  assert.equal(cockpitHasSessionMachines(JSON.stringify({ features: ["session.open", "session.machines"] })), true);
  assert.equal(cockpitHasSessionMachines(JSON.stringify({ features: ["session.open"] })), false);
  assert.equal(cockpitHasSessionMachines("cockpit v0.5.31"), false);
  const many = withSessionCockpit(NO, { ...COCKPIT, machines: true }).config;
  assert.deepEqual(many.sources?.get("workgroup/sessions")?.argv, [COCKPIT.executable, "session", "list", "--json", "--machines"]);
  assert.deepEqual([...(many.machineActs ?? [])], ["workgroup/start", "workgroup/stop", "workgroup/attach"]);
  const one = withSessionCockpit(NO, COCKPIT).config;
  assert.deepEqual(one.sources?.get("workgroup/sessions")?.argv, [COCKPIT.executable, "session", "list", "--json"]);
  assert.equal(one.machineActs, undefined);
  assert.deepEqual(sessionCockpitOf(COCKPIT, true, true), { ...COCKPIT, machines: true });
  assert.deepEqual(sessionCockpitOf(COCKPIT, true, false), COCKPIT, "no word: nothing added");
  assert.equal(sessionCockpitOf(COCKPIT, false, true), undefined);
});

test("the machines list is flattened: each row gets its machine; this PC's local, another machine's stale, dest, asOf and dir; problems stay with their machine", async () => {
  const columns = ["name", "state"];
  const p = parseMachineRows(JSON.stringify(MACHINES), columns, ["status", "pending"]);
  assert.ok(p && !("why" in p));
  assert.deepEqual(p.rows, [
    { name: "a", state: "idle", status: "idle", machine: "pc", local: "true" },
    { name: "a", state: "busy", machine: "buildhost", stale: "", dest: "build", asOf: "2026-12-22T08:59:00Z", dir: "/srv/a" },
    { name: "b", state: "stopped", machine: "buildhost", stale: "", dest: "build", asOf: "2026-12-22T08:59:00Z" },
    { name: "c", state: "idle", machine: "other", stale: "true", dest: "oth", asOf: "2026-12-22T07:30:00Z", dir: "/x/c" },
  ]);
  assert.deepEqual(p.machines, [
    { machine: "pc", local: true, asOf: "2026-12-22T09:00:00Z", stale: false },
    { machine: "buildhost", local: false, dest: "build", asOf: "2026-12-22T08:59:00Z", stale: false },
    { machine: "other", local: false, dest: "oth", asOf: "2026-12-22T07:30:00Z", stale: true, why: "ssh: connect to host oth port 22: timed out" },
  ]);
  assert.deepEqual(p.rows.map(remoteMachine), [undefined, "buildhost", "buildhost", "other"]);
  // a problem for a machine the list does not name: added, unreachable; today's list is not this shape
  const lone = parseMachineRows(JSON.stringify({ machines: [], problems: [{ machine: "gone", why: "no route" }] }), columns);
  assert.deepEqual(lone && !("why" in lone) ? lone.machines : undefined, [{ machine: "gone", local: false, stale: true, why: "no route" }]);
  assert.equal(parseMachineRows(JSON.stringify([{ name: "a" }]), columns), undefined);
  assert.deepEqual(parseMachineRows(JSON.stringify({ machines: [{ sessions: [] }] }), columns), { why: "the output has a machine without a name" });
  // the built-in source reads it so
  const cfg = withSessionCockpit(NO, { ...COCKPIT, machines: true }).config;
  const sources = new HostSources({ config: () => cfg, capture: async () => ({ ok: true, stdout: JSON.stringify(MACHINES) }) });
  const a = await sources.refresh({ package: "workgroup", id: "sessions", format: "rows", columns });
  assert.ok(a.ok && a.format === "rows");
  assert.equal(a.rows.length, 4);
  assert.deepEqual(a.machines?.map((m) => m.machine), ["pc", "buildhost", "other"]);
  // another source of the same shape is not flattened
  const plain = new HostSources({ config: () => ({ actions: new Map(), sources: new Map([["p/x", { argv: ["cat"], env: {} }]]) }), capture: async () => ({ ok: true, stdout: JSON.stringify(MACHINES) }) });
  assert.equal((await plain.refresh({ package: "p", id: "x", format: "rows", columns })).ok, false);
});

test("--machine on a row of another machine (start, stop, attach), after the name; never on this PC's rows; a line host.json maps is not offered there", () => {
  const cfg = withSessionCockpit(NO, { ...COCKPIT, machines: true }).config;
  const remote = { name: "a", state: "idle", machine: "buildhost", stale: "" };
  const local = { name: "a", state: "idle", machine: "pc", local: "true" };
  for (const act of ["start", "stop", "attach"]) {
    assert.deepEqual(commandFor(cfg, "workgroup", decl(act), remote), { command: { argv: [COCKPIT.executable, "session", act, "a", MACHINE_FLAG, "buildhost"], env: COCKPIT.env, cwd: COCKPIT.cwd } }, act);
    assert.deepEqual(commandFor(cfg, "workgroup", decl(act), local), { command: { argv: [COCKPIT.executable, "session", act, "a"], env: COCKPIT.env, cwd: COCKPIT.cwd } }, act);
  }
  // a machine name is never read for holes
  assert.deepEqual((commandFor(cfg, "workgroup", decl("start"), { ...remote, machine: "${name}" }) as { command: HostCommand }).command.argv.slice(-2), [MACHINE_FLAG, "${name}"]);
  const mine = withSessionCockpit(parseHostConfig(JSON.stringify({ actions: { "workgroup/stop": { argv: ["mine", "${name}"] } } })).config, { ...COCKPIT, machines: true }).config;
  assert.deepEqual(commandFor(mine, "workgroup", decl("stop"), remote), { why: "workgroup/stop cannot act on another machine (buildhost)" });
  assert.deepEqual(commandFor(mine, "workgroup", decl("stop"), local), { command: { argv: ["mine", "a"], env: {} } });
});

// ---- host.json written by `cockpit session host-config` with machines: entries marked "machines": true

test("host.json: machines: true is kept on a source and an act (the acts go into machineActs); a machines that is not true or false leaves the entry out with a log line", () => {
  const r = parseHostConfig(JSON.stringify({
    sources: { "workgroup/sessions": { argv: ["/c", "session", "list", "--json", "--machines"], machines: true } },
    actions: { "workgroup/start": { argv: ["/c", "session", "start", "${name}"], machines: true }, "workgroup/stop": { argv: ["/c", "session", "stop", "${name}"], machines: false }, "workgroup/attach": { argv: ["/c", "session", "attach", "${name}"], machines: "yes" } },
  }));
  assert.deepEqual(r.config.sources?.get("workgroup/sessions"), { argv: ["/c", "session", "list", "--json", "--machines"], env: {}, machines: true });
  assert.deepEqual(r.config.actions.get("workgroup/stop"), { argv: ["/c", "session", "stop", "${name}"], env: {} }, "false: as an entry without it");
  assert.equal(r.config.actions.has("workgroup/attach"), false);
  assert.deepEqual([...(r.config.machineActs ?? [])], ["workgroup/start"]);
  assert.ok(r.log?.includes('"workgroup/attach" not mapped (machines must be true or false): left out'), r.log);
  // without any mark: no machineActs at all (the config as before)
  assert.equal(parseHostConfig(JSON.stringify({ actions: { "workgroup/start": { argv: ["/c"] } } })).config.machineActs, undefined);
});

test("host.json: a source marked machines: true is flattened like the built-in --machines list, without the word; a plain array from it is today's rows", async () => {
  const text = JSON.stringify({ sources: { "workgroup/sessions": { argv: ["/c", "session", "list", "--json", "--machines"], machines: true }, "p/list": { argv: ["/c", "list"], machines: true }, "p/plain": { argv: ["/c", "list"] } } });
  const cfg = parseHostConfig(text).config;
  let out = JSON.stringify(MACHINES);
  const sources = new HostSources({ config: () => cfg, capture: async () => ({ ok: true, stdout: out }) });
  const columns = ["name", "state"];
  const a = await sources.refresh({ package: "workgroup", id: "sessions", format: "rows", columns });
  assert.ok(a.ok && a.format === "rows");
  assert.deepEqual(a.machines?.map((m) => m.machine), ["pc", "buildhost", "other"]);
  assert.deepEqual(a.rows.map(remoteMachine), [undefined, "buildhost", "buildhost", "other"]);
  const other = await sources.refresh({ package: "p", id: "list", format: "rows", columns });
  assert.ok(other.ok && other.format === "rows" && other.machines?.length === 3, "any source marked so");
  assert.equal((await sources.refresh({ package: "p", id: "plain", format: "rows", columns })).ok, false, "an unmarked source is not");
  out = JSON.stringify([{ name: "a", state: "idle" }]);
  const plain = await sources.refresh({ package: "workgroup", id: "sessions", format: "rows", columns });
  assert.deepEqual(plain, { ok: true, format: "rows", columns, rows: [{ name: "a", state: "idle" }] });
});

test("host.json: an act marked machines: true gets --machine on another machine's row and is offered there; on this PC's row none; an unmarked act is still not offered on another machine's row", () => {
  const cfg = parseHostConfig(JSON.stringify({ actions: { "workgroup/start": { argv: ["/c", "session", "start", "${name}"], machines: true }, "workgroup/stop": { argv: ["/c", "session", "stop", "${name}"] } } })).config;
  const remote = { name: "a", state: "stopped", machine: "buildhost", stale: "" };
  const local = { name: "a", state: "stopped", machine: "pc", local: "true" };
  assert.deepEqual(commandFor(cfg, "workgroup", decl("start"), remote), { command: { argv: ["/c", "session", "start", "a", MACHINE_FLAG, "buildhost"], env: {} } });
  assert.deepEqual(commandFor(cfg, "workgroup", decl("start"), local), { command: { argv: ["/c", "session", "start", "a"], env: {} } });
  assert.deepEqual(commandFor(cfg, "workgroup", decl("stop"), remote), { why: "workgroup/stop cannot act on another machine (buildhost)" });
  const hb: HostBackend = { config: () => cfg, exec: async () => ({ ok: true, line: "" }), terminal: () => "opened", onChange: () => undefined };
  const p = { key: "workgroup/t", package: "workgroup", composition: "t", title: "T", tree: { label: "name" }, acts: [{ ...decl("start"), package: "workgroup" }, { ...decl("stop"), package: "workgroup" }] } as PlacedTree;
  assert.deepEqual(offeredActs(p, remote, hb).map((o) => [o.act.id, o.cli]), [["start", "/c session start a --machine buildhost"]]);
  assert.deepEqual(offeredActs(p, local, hb).map((o) => o.act.id), ["start", "stop"]);
  // the built-in mapping beside them keeps the marks
  const both = withSessionCockpit(cfg, { ...COCKPIT, machines: true }).config;
  assert.deepEqual([...(both.machineActs ?? [])].sort(), ["workgroup/attach", "workgroup/start"]);
});

test("the session home a host.json from session host-config names: from its attach act, else its session list; none: nothing", () => {
  const cfg = (o: unknown): HostConfig => parseHostConfig(JSON.stringify(o)).config;
  const line = (home?: string) => ({ argv: ["cockpit", "session", "attach", "${name}"], ...(home ? { env: { KTON_SESSION_HOME: home } } : {}) });
  assert.deepEqual(sessionHomeEnv(cfg({ actions: { "workgroup/attach": line("/w/.kton/local/sessions") } })), { KTON_SESSION_HOME: "/w/.kton/local/sessions" });
  assert.deepEqual(sessionHomeEnv(cfg({ sources: { "workgroup/sessions": { argv: ["cockpit", "session", "list", "--json", "--machines"], env: { KTON_SESSION_HOME: "/w/home" } } } })), { KTON_SESSION_HOME: "/w/home" });
  assert.deepEqual(sessionHomeEnv(cfg({ actions: { "workgroup/attach": line() } })), {});
  assert.deepEqual(sessionHomeEnv(undefined), {});
});

test("the attach terminal's line and the open request the window builds run with the folder's session home", async () => {
  const withHome = parseHostConfig(JSON.stringify({ actions: { "workgroup/attach": { argv: ["cockpit", "session", "attach", "${name}"], env: { KTON_SESSION_HOME: "/w/sessions" } } } })).config;
  const cockpit: SessionCockpit = { executable: "/opt/cockpit", env: { A: "1" }, cwd: "/w" };
  assert.deepEqual(attachLine(cockpit, withHome, "a", "buildhost"), { argv: ["/opt/cockpit", "session", "attach", "a", MACHINE_FLAG, "buildhost"], env: { A: "1", KTON_SESSION_HOME: "/w/sessions" }, cwd: "/w" });
  assert.deepEqual(attachLine(cockpit, undefined, "a"), { argv: ["/opt/cockpit", "session", "attach", "a"], env: { A: "1" }, cwd: "/w" });
  const sent: unknown[] = [];
  let cfg: HostConfig | undefined = withHome;
  const send = withSessionHome((s, m, env) => {
    sent.push([s, m, env]);
    return Promise.resolve();
  }, () => cfg);
  await send("a", "buildhost");
  cfg = undefined;
  await send("b", "other");
  assert.deepEqual(sent, [["a", "buildhost", { KTON_SESSION_HOME: "/w/sessions" }], ["b", "other", {}]], "the home as host.json names it at each call");
});
