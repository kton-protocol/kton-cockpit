// Surfaces from the session module's control tree: parsing `session tree`, the fallback for a cockpit without it, the surfaces of
// its group nodes, the filter by a surface's areas, the Sessions tree for a surface, and a held session's description.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { StdioTransport } from "../src/transport/stdio.js";
import { SESSION_TREE_UNAVAILABLE, type Outcome } from "../src/transport/port.js";
import { parseSessionTree, type SessionTree } from "../src/transport/setup.js";
import { areasOfAttrs, holdText, surfaceAreas, surfacesOfTree, TreeSurfaces } from "../src/ui/surfaces.js";
import { buildTree, SideBar, type PlacedTree, type SlotView, type TreeRows } from "../src/side-bar.js";
import { fakeCockpit } from "./helpers.js";

const TREE = {
  root: "local",
  nodes: [
    { node: "local", label: "local", kind: "group" },
    { node: "qa", label: "Quality", parent: "local", kind: "group", attrs: { areas: ["qa", "docs", 7, ""], color: "red" } },
    { node: "qa-main", label: "main", parent: "qa", kind: "session", session: "qa-main", machine: "box", held: { take: "t1", by: "alice", state: "held", node: "qa-main" } },
    { node: "qa-sub", label: "sub", parent: "qa", kind: "group" },
    { node: "qa-deep", label: "deep", parent: "qa-sub", kind: "session", session: "qa-deep", machine: "box", held: { take: "t2", by: "bob", state: "below", node: "qa" } },
    { node: "ops", label: "Operations", parent: "local", kind: "group", attrs: { areas: "ops" } },
    { node: "ops-1", label: "one", parent: "ops", kind: "session", session: "ops-1", machine: "box" },
    { node: "loose", label: "loose", parent: "local", kind: "session", session: "loose", machine: "box" },
  ],
  problems: [{ node: "bad", reason: "its parent \"x\" is not a node" }],
};
const tree = (): SessionTree => parseSessionTree(TREE);

test("parse: a good tree keeps nodes in order, attrs and held; a node without a label is labelled by its id", () => {
  const t = tree();
  assert.equal(t.root, "local");
  assert.deepEqual(t.nodes.map((n) => n.node), ["local", "qa", "qa-main", "qa-sub", "qa-deep", "ops", "ops-1", "loose"]);
  assert.deepEqual(t.nodes[2]?.held, { take: "t1", by: "alice", state: "held", node: "qa-main" });
  assert.deepEqual(t.problems, [{ node: "bad", reason: 'its parent "x" is not a node' }]);
  assert.equal(parseSessionTree({ root: "r", nodes: [{ node: "a", kind: "group" }] }).nodes[0]?.label, "a");
});

test("parse: a bad shape is refused with what is wrong", () => {
  assert.throws(() => parseSessionTree("x"), /expected an object/);
  assert.throws(() => parseSessionTree({ nodes: [] }), /root must be a string/);
  assert.throws(() => parseSessionTree({ root: "r", nodes: [{ node: "a", kind: "folder" }] }), /kind must be/);
  assert.throws(() => parseSessionTree({ root: "r", nodes: [{ node: 3, kind: "group" }] }), /node must be a string/);
  assert.throws(() => parseSessionTree({ root: "r", nodes: [{ node: "a", kind: "group", attrs: [1] }] }), /attrs must be an object/);
  assert.throws(() => parseSessionTree({ root: "r", nodes: [{ node: "a", kind: "session", held: { take: "t", state: "maybe" } }] }), /state must be/);
  assert.throws(() => parseSessionTree({ root: "r", nodes: "no" }), /expected a list/);
});

test("parse: no tree (null lists) is the root alone", () => {
  const t = parseSessionTree({ root: "local", nodes: null, problems: null });
  assert.deepEqual([t.nodes, t.problems], [[], []]);
  assert.deepEqual(surfacesOfTree(t).surfaces, []);
  assert.deepEqual(surfacesOfTree(parseSessionTree({ root: "local", nodes: [{ node: "local", label: "local", kind: "group" }], problems: [] })).surfaces, [], "only the local root: no surfaces");
});

test("surfaces: each group node but the root; areas from attrs.areas (strings only); sessions below at any depth; none for a surface without areas", () => {
  const { surfaces } = surfacesOfTree(tree());
  assert.deepEqual(surfaces.map((s) => [s.name, s.label]), [["qa", "Quality"], ["qa-sub", "sub"], ["ops", "Operations"]]);
  assert.deepEqual(surfaces[0]?.areas, ["qa", "docs"], "a number and an empty string are ignored");
  assert.deepEqual(surfaces[0]?.sessions, ["qa-main", "qa-deep"]);
  assert.deepEqual(surfaces[2]?.areas, [], "areas that is not a list is ignored: the surface exists and filters nothing");
  assert.equal(surfaceAreas(surfaces[2]), undefined);
  assert.deepEqual([...(surfaceAreas(surfaces[0]) ?? [])], ["qa", "docs"]);
  assert.equal(surfaceAreas(undefined), undefined);
  assert.deepEqual(areasOfAttrs(undefined), []);
  assert.deepEqual(areasOfAttrs({ areas: { a: 1 } }), []);
});

test("held: sessions with a take, and what the Sessions row says", () => {
  const { held } = surfacesOfTree(tree());
  assert.deepEqual([...held.keys()], ["qa-main", "qa-deep"]);
  assert.equal(holdText(held.get("qa-main") as never), "taken by alice");
  assert.equal(holdText(held.get("qa-main") as never, (by) => by === "alice"), "taken by you");
  assert.equal(holdText({ state: "below" }), "taken");
});

test("source: reads the tree each time, logs problems once, and gives held sessions", async () => {
  const logs: string[] = [];
  let reads = 0;
  const src = new TreeSurfaces(() => ({ sessionTree: async () => (reads++, { ok: true as const, value: tree() }) }), (l) => logs.push(l));
  assert.equal((await src.surfaces())?.length, 3);
  assert.equal((await src.surfaces())?.length, 3);
  assert.equal(reads, 2);
  assert.deepEqual(logs, ['surfaces: session tree ignores bad: its parent "x" is not a node'], "once, not on every read");
  assert.equal(src.held().get("qa-deep")?.by, "bob");
});

test("source: a cockpit without the tree is asked once; a transient failure is asked again; another refusal is logged", async () => {
  const logs: string[] = [];
  let asks = 0;
  const gone = new TreeSurfaces(() => ({ sessionTree: async () => (asks++, { ok: false as const, refusal: { code: SESSION_TREE_UNAVAILABLE, reason: "none" } }) }), (l) => logs.push(l));
  assert.equal(await gone.surfaces(), undefined);
  assert.equal(await gone.surfaces(), undefined);
  assert.equal(asks, 1, "detected once");
  assert.equal(logs.length, 0);
  assert.equal(await new TreeSurfaces(() => ({}), () => undefined).surfaces(), undefined, "a transport without the method");
  let n = 0;
  const flaky = new TreeSurfaces(() => ({ sessionTree: async (): Promise<Outcome<SessionTree>> => { if (n++ === 0) throw new Error("timed out"); return { ok: true, value: tree() }; } }), (l) => logs.push(l));
  assert.equal(await flaky.surfaces(), undefined);
  assert.match(logs.at(-1) ?? "", /could not be read: timed out/);
  assert.equal((await flaky.surfaces())?.length, 3, "asked again");
  const off = new TreeSurfaces(() => ({ sessionTree: async () => ({ ok: false as const, refusal: { code: "verb.disabled", reason: "session verbs are off" } }) }), (l) => logs.push(l));
  assert.equal(await off.surfaces(), undefined);
  assert.match(logs.at(-1) ?? "", /refused: session verbs are off/);
});

test("cli: session tree is parsed; an unknown command or module.absent is 'no tree'; another failure throws", async () => {
  const ok = fakeCockpit([{ argv0: "session", argv1: "tree", stdout: JSON.stringify(TREE) }]);
  const a = await ok.transport.sessionTree();
  assert.ok(a.ok && a.value.nodes.length === 8);
  assert.deepEqual(ok.argvLog()[0], ["session", "tree"]);
  const unknown = fakeCockpit([{ argv0: "session", exit: 1, stderr: 'cockpit: the session module has no command "tree"\n' }]);
  const b = await unknown.transport.sessionTree();
  assert.ok(!b.ok && b.refusal.code === SESSION_TREE_UNAVAILABLE);
  // the released cockpit has no session module: it prints its usage, exit 2, no JSON
  const usage = fakeCockpit([{ argv0: "session", exit: 2, stderr: "cockpit - kton-cockpit\n\nusage:\n  cockpit <command> [args]\n" }]);
  const u = await usage.transport.sessionTree();
  assert.ok(!u.ok && u.refusal.code === SESSION_TREE_UNAVAILABLE);
  const absent = fakeCockpit([{ argv0: "session", exit: 2, stdout: JSON.stringify({ code: "module.absent", clause: "SPEC §12", reason: "no session module" }) }]);
  const c = await absent.transport.sessionTree();
  assert.ok(!c.ok && c.refusal.code === SESSION_TREE_UNAVAILABLE);
  const off = fakeCockpit([{ argv0: "session", exit: 2, stdout: JSON.stringify({ code: "verb.disabled", clause: "SPEC §5", reason: "off" }) }]);
  const d = await off.transport.sessionTree();
  assert.ok(!d.ok && d.refusal.code === "verb.disabled");
  const broken = fakeCockpit([{ argv0: "session", exit: 1, stderr: "disk full\n" }]);
  await assert.rejects(broken.transport.sessionTree(), /disk full/);
  const junk = fakeCockpit([{ argv0: "session", stdout: JSON.stringify({ nodes: [] }) }]);
  await assert.rejects(junk.transport.sessionTree(), /root must be a string/);
});

function serve(env: Record<string, string>) {
  const fake = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
  chmodSync(fake, 0o755);
  return new StdioTransport({ executable: fake, cwd: mkdtempSync(join(tmpdir(), "fake-serve-tree-")), env, timeoutMs: 5000 });
}

test("stdio: session/tree when initialize lists it; without it nothing is sent and the answer is 'no tree'", async () => {
  const has = serve({ FAKE_SERVE_METHODS: "session/tree", FAKE_SERVE_TREE: JSON.stringify(TREE) });
  try {
    const a = await has.sessionTree();
    assert.ok(a.ok && a.value.nodes.length === 8 && a.value.nodes[4]?.held?.state === "below");
  } finally {
    has.dispose();
  }
  const none = serve({ FAKE_SERVE_METHODS: "ask", FAKE_SERVE_TREE: JSON.stringify(TREE) });
  try {
    const b = await none.sessionTree();
    assert.ok(!b.ok && b.refusal.code === SESSION_TREE_UNAVAILABLE);
  } finally {
    none.dispose();
  }
});

// ---- the Sessions tree for a surface

const ROWS = [
  { name: "qa-main", state: "idle" },
  { name: "qa-deep", state: "busy" },
  { name: "ops-1", state: "stopped" },
  { name: "loose", state: "idle" },
];
const placed = (bySurface?: string): PlacedTree => ({
  key: "p/sessions", package: "p", composition: "sessions", title: "Sessions", tree: { label: "name", description: "state", ...(bySurface ? { bySurface } : {}) },
  source: { package: "p", id: "sessions", format: "rows", columns: ["name", "state"] }, acts: [],
});
const ok = (rows: typeof ROWS): TreeRows => ({ ok: true, rows });

test("sessions tree: under a surface only its sessions show; under all, every row; held rows say by whom, read only", () => {
  const { surfaces, held } = surfacesOfTree(tree());
  const qa = buildTree(0, placed("name"), ok(ROWS), { me: "", scope: { sessions: new Set(surfaces[0]?.sessions), held } });
  assert.deepEqual(qa.nodes.map((n) => [n.label, n.description]), [["qa-main", "● running · taken by alice"], ["qa-deep", "● running · busy · taken by bob"]]);
  assert.equal(qa.nodes[1]?.tooltip, "taken by bob (taken on qa)\nAutomatic wakes are kept for it: they arrive with the next prompt typed in it, or after the release when it runs idle.\nstate: busy\nClick: selects the row (this cockpit has no session attach)");
  assert.equal(qa.nodes[0]?.tooltip, "taken by alice\nAutomatic wakes are kept for it: they arrive with the next prompt typed in it, or after the release when it runs idle.\nstate: idle\nClick: selects the row (this cockpit has no session attach)");
  // a take of this window's person reads "by you"
  const mine = buildTree(0, placed("name"), ok(ROWS), { me: "", scope: { sessions: undefined, held, isMe: (by) => by === "alice" } });
  assert.equal(mine.nodes[0]?.description, "● running · taken by you");
  assert.equal(mine.nodes[1]?.description, "● running · busy · taken by bob");
  assert.equal(qa.nodes[0]?.contextValue, undefined, "no act: take and release are not offered");
  const all = buildTree(0, placed("name"), ok(ROWS), { me: "", scope: { sessions: undefined, held } });
  assert.deepEqual(all.nodes.map((n) => n.label), ["qa-main", "qa-deep", "ops-1", "loose"]);
  const none = buildTree(0, placed("name"), ok(ROWS), { me: "", scope: { sessions: new Set(), held } });
  assert.deepEqual(none.nodes, [], "a surface without sessions shows no rows");
});

test("sessions tree: a tree without bySurface is not filtered and shows no hold; a row that is no session name is not shown under a surface", () => {
  const { held } = surfacesOfTree(tree());
  const plain = buildTree(0, placed(), ok(ROWS), { me: "", scope: { sessions: new Set(["ops-1"]), held } });
  assert.deepEqual(plain.nodes.map((n) => [n.label, n.description]), [["qa-main", "idle"], ["qa-deep", "busy"], ["ops-1", "stopped"], ["loose", "idle"]]);
  const other = buildTree(0, placed("nope"), ok(ROWS), { me: "", scope: { sessions: new Set(["ops-1"]), held } });
  assert.deepEqual(other.nodes, []);
});

test("sessions tree: the view's description counts the rows shown (no view badge)", () => {
  const p = { ...placed("name"), tree: { ...placed("name").tree, badge: { count: "rows" as const } } };
  const b = buildTree(0, p, ok(ROWS), { me: "", scope: { sessions: new Set(["ops-1"]), held: new Map() } });
  assert.equal(b.description, "1 row");
  assert.equal("badge" in b, false);
});

test("side bar: a changed scope draws the trees again from the rows they have, without a read", async () => {
  let scope = { sessions: undefined as ReadonlySet<string> | undefined, held: new Map<string, { by?: string; state: "held" | "below" }>() };
  const shown: Array<ReadonlyArray<SlotView | undefined>> = [];
  const p = placed("name");
  let reads = 0;
  const sb = new SideBar({
    source: { placedTrees: async () => [p], treeRows: async () => (reads++, ok(ROWS)) },
    port: { show: (s) => shown.push(s), pick: async () => undefined },
    identityName: () => "",
    surface: () => scope,
    log: () => undefined,
  });
  await sb.sync();
  sb.visible(0, true);
  await sb.load(0);
  assert.deepEqual(shown.at(-1)?.[0]?.nodes.map((n) => n.label), ["qa-main", "qa-deep", "ops-1", "loose"]);
  const before = reads;
  scope = { sessions: new Set(["ops-1"]), held: new Map([["ops-1", { by: "carol", state: "held" }]]) };
  sb.rescope();
  assert.deepEqual(shown.at(-1)?.[0]?.nodes.map((n) => [n.label, n.description]), [["ops-1", "— not started · taken by carol"]]);
  assert.equal(reads, before, "no new read of the rows");
});

test("source over the command line: a cockpit without the tree is asked once and logs nothing, for both real texts", async () => {
  for (const r of [
    { argv0: "session", exit: 1, stderr: 'cockpit: the session module has no command "tree"\n' },
    { argv0: "session", exit: 2, stderr: "cockpit - kton-cockpit\n\nusage:\n  cockpit <command> [args]\n" },
  ]) {
    const { transport, argvLog } = fakeCockpit([r]);
    const logs: string[] = [];
    const src = new TreeSurfaces(() => transport, (l) => logs.push(l));
    for (let i = 0; i < 3; i++) assert.equal(await src.surfaces(), undefined);
    assert.equal(argvLog().filter((a) => a[0] === "session").length, 1, "one ask");
    assert.equal(logs.length, 0, "no log line");
  }
});

test("source: a failed read keeps the last surfaces (and their holds); a refusal that says no tree drops them", async () => {
  let mode: "ok" | "fail" | "gone" = "ok";
  const src = new TreeSurfaces(
    () => ({
      sessionTree: async (): Promise<Outcome<SessionTree>> => {
        if (mode === "fail") throw new Error("timed out");
        if (mode === "gone") return { ok: false, refusal: { code: SESSION_TREE_UNAVAILABLE, reason: "none" } };
        return { ok: true, value: tree() };
      },
    }),
    () => undefined,
  );
  assert.equal((await src.surfaces())?.length, 3);
  mode = "fail";
  assert.equal((await src.surfaces())?.length, 3, "the last read stands");
  mode = "gone";
  assert.equal(await src.surfaces(), undefined);
});

test("a session node's dir (kton-cockpit #697) is kept: the surface source gives session → folder for absolute paths only, groups have none; a refused tree clears them", async () => {
  const tree = parseSessionTree({
    root: "local",
    nodes: [
      { node: "local", label: "local", kind: "group" },
      { node: "g", label: "G", kind: "group", parent: "local" },
      { node: "s-a", label: "a", kind: "session", parent: "g", session: "s-a", dir: "/work/lane-a" },
      { node: "s-b", label: "b", kind: "session", parent: "g", session: "s-b", dir: "lane-b" },
      { node: "s-c", label: "c", kind: "session", parent: "g", session: "s-c" },
    ],
    problems: [],
  });
  assert.equal(tree.nodes.find((n) => n.node === "s-a")?.dir, "/work/lane-a");
  assert.deepEqual([...surfacesOfTree(tree).dirs], [["s-a", "/work/lane-a"]]);
  let answer: Outcome<SessionTree> = { ok: true, value: tree };
  const src = new TreeSurfaces(() => ({ sessionTree: async () => answer }), () => undefined);
  await src.surfaces();
  assert.equal(src.dirs().get("s-a"), "/work/lane-a");
  answer = { ok: false, refusal: { code: "x", reason: "no", spec: "" } } as unknown as Outcome<SessionTree>;
  await src.surfaces();
  assert.equal(src.dirs().size, 0);
});

test("the session tree says each session's surface (its nearest group but the root) and its machine", () => {
  const t = { root: "local", problems: [], nodes: [
    { node: "local", label: "local", kind: "group" as const },
    { node: "core", label: "Core", parent: "local", kind: "group" as const },
    { node: "core-1", label: "core-1", parent: "core", kind: "session" as const, session: "core-1", machine: "box" },
    { node: "loose", label: "loose", parent: "local", kind: "session" as const, session: "loose" },
    { node: "named", label: "named", parent: "core", kind: "session" as const, session: "named", attrs: { surface: " Ops " } },
    { node: "bare", label: "bare", parent: "local", kind: "session" as const, session: "bare", attrs: { surface: "Web" } },
  ] };
  const r = surfacesOfTree(t);
  assert.deepEqual([...r.surfaceOf], [["core-1", "Core"], ["named", "Ops"], ["bare", "Web"]], "a session right under the root has no surface; a node's attrs.surface wins over its group");
  assert.deepEqual([...r.machines], [["core-1", "box"]]);
});
