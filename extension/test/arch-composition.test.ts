// The architecture view's composition (src/arch/composition.ts): its shape, that the workbench's own planner accepts it
// (option names, layout, queries), the counts on its tabs equal its rows, the empty and error states, and that no
// repository's names are in the code that builds it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { remoteShort, ownLine, ownRepo, archComposition, withArch, wiringText, type ArchOptions } from "../src/arch/composition.js";
import { readArch, type ArchRead } from "../src/arch/load.js";
import { deriveInventory } from "../src/arch/inventory.js";
import { BUILTIN, loadBuiltin } from "../src/packages/vendored.js";
import { planComposition, type Subject } from "../src/composition/slots.js";
import { fixture, H } from "./arch-fixture.js";
import type { AskResult, Transport } from "../src/transport/port.js";

const builtin = () => loadBuiltin(join(process.cwd(), "media", "workbench"));
const ok = <T>(value: T) => ({ ok: true as const, value });
const sc = (c: string) => `sha256:${c.repeat(64)}`;

function read(over: Partial<ArchRead> = {}): ArchRead {
  return {
    config: ok({ path: "/work/repo/.kton/cockpit.config.json", sessionId: "s", config: { claims: { scopes: { main: sc("a"), empty: sc("e") } } } }),
    registries: ok({ kind: "oxigraph", answering: true, registries: [{ id: "r1", dir: "/work/repo/.kton/registry", records: 5 }, { id: "r2", dir: "/other/registry", records: 2 }], roots: [{ root: "/work/repo", packages: [] }, { root: "/broken", packages: [], problem: "cannot read" }] }),
    status: ok({ kind: "oxigraph", warnings: [], building: [] }),
    federation: ok([{ name: "peer", kind: "git", readAt: "abc12345def", records: 3, claims: 2, verifiedRecords: 3, verifiedClaims: 2 }]),
    version: "cockpit 0.5.13",
    names: { [`${"1".repeat(16)}`]: "Key One" },
    total: ok(10),
    scopes: ok([{ scope: sc("a"), n: 6, last: "2026-11-05T09:30:00Z" }]),
    templates: ok([{ template: "https://example.org/t/note", n: 4 }]),
    signers: ok([{ template: "https://example.org/t/note", keyId: "1".repeat(16), n: 4 }]),
    templateScopes: ok([{ template: "https://example.org/t/note", scope: sc("a"), n: 4 }]),
    owners: ok(new Map([[sc("a"), "1".repeat(16)]])),
    predicates: ok([]),
    ...over,
  };
}
function opts(over: Partial<ArchRead> = {}): ArchOptions {
  const f = fixture();
  return { loaded: f.loaded, listing: f.listing, templates: f.templates, queries: f.queries, read: read(over), identity: "qa-person", at: new Date(2026, 10, 25, 9, 5) };
}
type Decl = { parts: Array<{ id: string; layout?: { type: string }; blocks?: Array<Record<string, unknown>>; parts?: Array<{ id: string; heading: string; blocks: Array<Record<string, unknown>> }> }> };

test("arch: a head above four tabs; each tab label carries the count of its table's rows", () => {
  const b = archComposition(opts());
  const d = b.decl as unknown as Decl;
  assert.equal(d.parts[0]?.id, "head");
  assert.equal(d.parts[1]?.layout?.type, "tabs");
  const tabs = d.parts[1]?.parts ?? [];
  assert.deepEqual(tabs.map((t) => t.id), ["incoming", "compositions", "templates", "installed", "data"]);
  assert.deepEqual(tabs.map((t) => t.heading), ["Incoming", `Compositions · ${b.tables.compositions.rows.length}`, `Templates · ${b.tables.templates.rows.length}`, `Packages · ${b.tables.installed.rows.length}`, `Data · ${b.tables.scopes.rows.length}`]);
  assert.deepEqual(b.tables.installed.rows.map((r) => r["state"]), ["admitted", "admitted", "not admitted", "refused 1"]);
  // the same arrays feed the tiles
  assert.deepEqual(b.tables.head.rows[0], { admitted: "2", compositions: "2", blocks: "2", templates: "2", scopes: "2", claims: "10" });
  assert.equal(b.packages.length, 0);
});

test("arch: the workbench's own planner accepts it, and every table a block reads is a built-in query the window answers", async () => {
  const o = opts();
  const b = archComposition(o);
  const subject: Subject = { kind: "scope", iri: "urn:kton:architecture", id: "architecture" };
  const asked: string[] = [];
  const plan = await planComposition({ package: BUILTIN, composition: "architecture" }, withArch(o.loaded, builtin(), b), subject, {}, "qa-person", async (p, n) => {
    asked.push(`${p}/${n}`);
    return b.answers[n];
  });
  assert.equal(plan.uses.length, 13 + Object.keys(b.diagrams).length, "ten tables, three notices and the diagrams");
  const queries = plan.uses.map((u) => (u as { query?: { package: string; name: string } }).query).filter((q): q is { package: string; name: string } => !!q);
  assert.equal(queries.length, 10, JSON.stringify(queries.map((q) => q.name)));
  assert.ok(queries.every((q) => q.package === BUILTIN && q.name in b.answers), "no block asks the cockpit");
  assert.ok(new Set(queries.map((q) => q.name)).size === 10);
  assert.ok(asked.every((q) => q.startsWith(`${BUILTIN}/arch-`)));
});

test("arch: Scopes: the configured scopes and the ones claims name, most claims first, empty ones last; Q0 above the sum of Q1 adds a row", () => {
  const b = archComposition(opts());
  const rows = b.tables.scopes.rows;
  assert.deepEqual(rows.map((r) => [r["scope"], r["claims"]]), [["main", "6"], ["empty", "0"], ["not in a scope", "4"]]);
  assert.equal(rows[0]?.["owner"], "Key One");
  assert.equal(rows[0]?.["last"], "2026-11-05 09:30");
  assert.equal(rows[1]?.["last"], "-");
  assert.equal(rows[0]?.["templates"], "note ×4", "a claim's template IRI is shown as the listed template");
  // Q0 equal to the sum: no such row
  assert.ok(!archComposition(opts({ total: ok(6) })).tables.scopes.rows.some((r) => r["scope"] === "not in a scope"));
});

test("arch: a scope claims name that the configuration does not is shown by its 8-hex seed id", () => {
  const b = archComposition(opts({ scopes: ok([{ scope: sc("c"), n: 1 }]) }));
  assert.ok(b.tables.scopes.rows.some((r) => r["scope"] === "cccccccc" && r["claims"] === "1"));
});

test("arch: Templates: claim counts by the claim's template IRI, signed or verified by (top keys), the act that signs it, the declared intent", () => {
  const t = archComposition(opts()).tables.templates.rows.find((r) => r["template"] === "note");
  assert.equal(t?.["claims"], "4");
  assert.equal(t?.["signers"], "Key One ×4");
  assert.equal(t?.["actLine"], "alpha/main / Approve");
  assert.equal(t?.["required"], "text");
  assert.match(String(t?.["declared"]), /signer roles: r/);
  assert.match(String(t?.["scopes"]), /aaaaaaaa ×4/);
  const plain = archComposition(opts()).tables.templates.rows.find((r) => r["template"] === "plain");
  assert.equal(plain?.["actLine"], "", "nothing is marked missing");
});

test("arch: a section that could not be read says so in its own place; the others keep their rows", () => {
  const b = archComposition(opts({ scopes: { ok: false, message: "the query timed out" }, templates: { ok: false, message: "boom" } }));
  const d = b.decl as unknown as Decl;
  const tabs = d.parts[1]?.parts ?? [];
  const data = tabs.find((t) => t.id === "data");
  const warn = data?.blocks.find((x) => x["id"] === "scopes-claims") as { options: { text: string; tone: string } };
  assert.equal(warn.options.tone, "warning");
  assert.match(warn.options.text, /Claims per scope could not be read: the query timed out/);
  assert.ok(tabs.find((t) => t.id === "templates")?.blocks.some((x) => x["id"] === "templates-claims"));
  assert.equal(b.tables.templates.rows[0]?.["claims"], "", "no count, not a zero");
  assert.equal(b.tables.compositions.rows.length, 2);
  assert.equal(b.tables.head.rows[0]?.["claims"], "10");
});

test("arch: the coverage notice names the registries the cockpit lists, this window's marked, a failing one named; never a guess", () => {
  const cov = (over: Partial<ArchRead>) => ((archComposition(opts(over)).decl as unknown as Decl).parts[0]?.blocks?.find((x) => x["id"] === "coverage") as { options: { text: string } }).options.text;
  const text = cov({});
  assert.match(text, /\/work\/repo\/\.kton\/registry \(this window\)/);
  assert.match(text, /\/other\/registry(?! \(this window\))/);
  assert.match(text, /\/broken: could not be read: cannot read/);
  assert.match(cov({ registries: { ok: false, message: "no index" } }), /Registries: could not be read: no index/);
  const old = cov({ registries: { ok: false, message: "cockpit: usage: cockpit index status [--json]|start|stop|rebuild" } });
  assert.equal(old, "Covers repo (this window). Registries: this cockpit cannot list its registries (needs v0.5.13 or later). Counts are claims whose chain resolves, so they can be below a registry's raw record count.");
  assert.ok(!/usage/i.test(old));
  assert.match(cov({ status: ok({ kind: "x", warnings: [], building: [{ phase: "writing the view" }] }) }), /being built/);
});

test("arch: the window's own registry is counted and named even when the index lists none; nothing is said of registries the index does not hold", () => {
  const b = archComposition(opts({ registries: ok({ kind: "oxigraph", answering: true, registries: [], roots: [] }) }));
  const blocks = (b.decl as unknown as Decl).parts[0]?.blocks ?? [];
  const lede = (blocks[0] as { options: { lede: string } }).options.lede;
  assert.equal(lede, "Read 09:05 from 1 registry in this window.");
  assert.equal((blocks.find((x) => x["id"] === "coverage") as { options: { text: string } }).options.text, "Covers repo (this window). Counts are claims whose chain resolves, so they can be below a registry's raw record count.");
  // no config and no listing: nothing can be named, and the head does not claim a number
  const none = archComposition(opts({ config: { ok: false, message: "x" }, registries: ok({ kind: "oxigraph", answering: false, registries: [], roots: [] }) }));
  const nb = (none.decl as unknown as Decl).parts[0]?.blocks ?? [];
  assert.equal((nb.find((x) => x["id"] === "coverage") as { options: { text: string } }).options.text, "Covers no registry. Counts are claims whose chain resolves, so they can be below a registry's raw record count.");
  assert.match((nb[0] as { options: { lede: string } }).options.lede, /from 0 registries/);
});

test("arch: head: eyebrow with the registry and the cockpit, the time read, the identity marked not checked", () => {
  const head = (archComposition(opts()).decl as unknown as Decl).parts[0]?.blocks ?? [];
  const h = head[0] as { options: { eyebrow: string; text: string; lede: string; tone: string } };
  assert.deepEqual([h.options.tone, h.options.text, h.options.eyebrow, h.options.lede], ["head", "What this cockpit holds", "Architecture · repo · cockpit 0.5.13", "Read 09:05 from 2 registries in this window."]);
  assert.equal((head.find((x) => x["id"] === "identity") as { options: { text: string } }).options.text, "as qa-person · not checked");
});

test("arch: empty states say what will appear; a world with nothing installed still plans", async () => {
  const o: ArchOptions = { ...opts({ total: ok(0), scopes: ok([]), config: ok({ path: "/r/.kton/cockpit.config.json", sessionId: "s", config: {} }), federation: ok([]), templates: ok([]) }), loaded: { packages: {}, entries: [], controls: new Map(), refusals: [], notAdmitted: [], versions: [], byHash: new Map() }, listing: { packages: [] }, templates: [], queries: [] };
  const b = archComposition(o);
  const d = b.decl as unknown as Decl;
  const text = (id: string) => (d.parts[1]?.parts?.flatMap((t) => t.blocks).find((x) => x["id"] === id) as { options: { emptyText: string } }).options.emptyText;
  assert.match(text("compositions"), /No admitted package declares a composition yet/);
  assert.match(text("federations"), /No federated sources in this registry/);
  assert.match(text("derived"), /once the kton graph \(O10\) is in this registry/);
  const plan = await planComposition({ package: BUILTIN, composition: "architecture" }, withArch(o.loaded, builtin(), b), { kind: "scope", iri: "urn:kton:architecture", id: "architecture" }, {}, "x", async (_p, n) => b.answers[n]);
  assert.ok(plan.uses.length > 0);
});

test("arch: not admitted and refused packages: their row, nothing of their contents anywhere in the tables", () => {
  const b = archComposition(opts());
  const all = JSON.stringify([b.tables.compositions, b.tables.blocks, b.tables.templates, b.tables.queries]);
  assert.ok(!all.includes("gamma") && !all.includes("hostile"));
  const g = b.tables.installed.rows.find((r) => r["package"] === "gamma");
  assert.deepEqual([g?.["state"], g?.["contents"], g?.["source"]], ["not admitted", "", ""]);
  assert.match(String(b.tables.installed.rows.find((r) => r["package"] === "hostile")?.["refused"]), /seal broken/);
});

test("arch: an admitted package built outside git or by an older cockpit says source unknown, never empty", () => {
  const b = archComposition(opts());
  assert.equal(b.tables.installed.rows.find((r) => r["package"] === "beta")?.["source"], "unknown");
  assert.match(String(b.tables.installed.rows.find((r) => r["package"] === "alpha")?.["source"]), /cccccccc/);
});

test("arch: wiring text lists part, use, query, act with its template, emits and var reads, nested by depth", () => {
  const inv = deriveInventory(archFixtureInput());
  const text = wiringText(inv.compositions.find((c) => c.key === "alpha/main")?.tree ?? []);
  assert.match(text, /^top \(Top\)\n {2}list: alpha\/grid \(table\) · query alpha\/items · act sign "Approve" -> alpha\/approve signs note · emits pick -> picked · reads var\.picked$/m);
  assert.match(text, /^ {2}deep\n {4}x: beta\/card \(card\)$/m);
  assert.match(text, /^side -> beta\/inner$/m);
});
const archFixtureInput = () => {
  const f = fixture();
  return { listing: f.listing, loaded: f.loaded, templates: f.templates, queries: f.queries };
};

test("arch: no repository's name is in the code that builds the view (S6.6 for this view)", async () => {
  const { readFileSync } = await import("node:fs");
  for (const f of ["composition.ts", "inventory.ts", "queries.ts", "load.ts"]) {
    const t = readFileSync(join(process.cwd(), "src", "arch", f), "utf8");
    for (const n of ["qa.", "qm-", "kton-web-test", "hostile", "workbench-graph"]) assert.ok(!t.includes(`"${n}`), `${f} names ${n}`);
  }
});

test("readArch: every part is read on its own: a failing query is its own message, the rest are read", async () => {
  const calls: string[] = [];
  const answer = (rows: Array<Record<string, string>>): AskResult => ({ query: "sparql", ref: "", raw: "", sparql: { rows } } as unknown as AskResult);
  const t = {
    configGet: async () => ok({ path: "/r/.kton/cockpit.config.json", sessionId: "s", config: {} }),
    indexRegistries: async () => { throw new Error("daemon down"); },
    indexStatus: async () => ({ ok: false as const, refusal: { code: "x", reason: "no" } }),
    federationList: async () => ok([]),
    version: async () => ok({ text: "cockpit 0.5.13" }),
    graph: async () => ok({ records: [], keys: {}, names: { aa: "Key A", bb: 3 }, packages: {} }),
    ask: async (req: { sparql?: string }, o?: { supersede?: string }) => {
      calls.push(o?.supersede ?? "");
      if (req.sparql?.includes("?seed nk:genesis")) throw new Error("timed out");
      return ok(answer([{ n: "3" }]));
    },
  } as unknown as Transport;
  const r = await readArch(t);
  assert.deepEqual([r.registries.ok, r.status.ok, r.owners.ok, r.config.ok, r.total.ok], [false, false, false, true, true]);
  assert.deepEqual(r.registries.ok ? "" : r.registries.message, "daemon down");
  assert.deepEqual(r.status.ok ? "" : r.status.message, "the cockpit refused: no");
  assert.equal(r.total.ok ? r.total.value : -1, 3);
  assert.deepEqual(r.names, { aa: "Key A" });
  assert.equal(r.version, "cockpit 0.5.13");
  assert.deepEqual(calls.sort(), ["arch:arch_claims", "arch:arch_predicates", "arch:arch_scope_owners", "arch:arch_scope_signers", "arch:arch_scopes", "arch:arch_template_scopes", "arch:arch_template_signers", "arch:arch_templates"]);
  void H;
});

test("arch: each table uses the rows tiers (cols, line2, details), and each row has an Open act, not a click through an open column", () => {
  const b = archComposition(opts());
  const blocks: Array<{ id: string; options: Record<string, unknown> }> = [];
  const walk = (p: unknown): void => {
    const x = p as { blocks?: Array<{ id: string; use?: { block?: string }; options?: Record<string, unknown> }>; parts?: unknown[] };
    for (const bl of x.blocks ?? []) if (bl.use?.block === "rows" && bl.options) blocks.push({ id: bl.id, options: bl.options });
    for (const c of x.parts ?? []) walk(c);
  };
  walk(b.decl);
  const tables = blocks.filter((x) => x.id !== "tiles");
  assert.deepEqual(tables.map((x) => x.id), ["incoming", "compositions", "blocks", "templates", "queries", "installed", "scopes", "federations", "derived"]);
  for (const t of tables) {
    assert.ok(Array.isArray(t.options["cols"]) && (t.options["cols"] as string[]).length >= 3 && (t.options["cols"] as string[]).length <= 5, `${t.id}: 3 to 5 columns on line 1`);
    assert.equal(t.options["columns"], undefined, `${t.id}: no flat column list`);
    assert.equal(t.options["open"], undefined, `${t.id}: no click through an open column`);
    assert.equal(t.options["actsAt"], undefined, `${t.id}: the acts column keeps its default side`);
  }
  for (const id of ["compositions", "blocks", "templates", "queries", "installed", "scopes"]) assert.equal(tables.find((x) => x.id === id)?.options["openAct"], "target", id);
  assert.equal(tables.find((x) => x.id === "federations")?.options["openAct"], undefined);
});

test("arch: Open is off on a package that is not admitted or refused; its state and refused files stay in the row's details; a package row names its registry", () => {
  const b = archComposition(opts());
  const by = (n: string) => b.tables.installed.rows.find((r) => r["package"] === n);
  assert.equal(by("gamma")?.["target"], "", "no Open for a package that is not admitted");
  assert.equal(by("hostile")?.["target"], "", "no Open for a refused one");
  assert.match(String(by("hostile")?.["refused"]), /seal broken/);
  assert.equal(by("alpha")?.["target"], "arch:package/alpha");
  assert.equal(by("alpha")?.["registry"], "repo (this window)");
  assert.equal(by("gamma")?.["registry"], "");
  const d = b.decl as unknown as Decl;
  const inst = d.parts[1]?.parts?.find((t) => t.id === "installed")?.blocks.find((x) => x["id"] === "installed") as { options: { line2: string[] } };
  assert.deepEqual(inst.options.line2, ["sealed|Sealed", "registry|In", "contents|Contents"]);
});

test("arch: Templates and Queries agree with Packages when the cockpit lists none; a template it does not list says so in its details", () => {
  const f = fixture();
  const b = archComposition({ ...opts(), templates: [], queries: [] });
  assert.equal(b.tables.templates.rows.length, 1);
  assert.match(String(b.tables.templates.rows[0]?.["declared"]), /declared by its package; the cockpit does not list it/);
  assert.equal(b.tables.head.rows[0]?.["templates"], "1");
  assert.equal(b.tables.queries.rows.length, 1);
  const alpha = b.tables.installed.rows.find((r) => r["package"] === "alpha");
  assert.match(String(alpha?.["contents"]), /1 template · 1 query/);
  void f;
});

test("arch: the federation table names each source's remote and branch beside the commit it was read at (the full commit, copyable); at 400 px source, branch and read at lead", () => {
  const FULL = "0123456789abcdef0123456789abcdef01234567";
  const b = archComposition(opts({ federation: ok([
    { name: "b", kind: "git", url: "git@bitbucket.org:org/repo.git", branch: "branch-b", readAt: FULL, records: 3, claims: 2, verifiedRecords: 3, verifiedClaims: 2 },
    { name: "d", kind: "git", url: "git@bitbucket.org:org/repo.git", readAt: "abc12345def", records: 0, claims: 0, verifiedRecords: 0, verifiedClaims: 0, problem: "no checkout" },
    { name: "l", kind: "dir", path: "/shared/registry", records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1 },
  ]) }));
  assert.deepEqual(b.tables.federations.vars, ["source", "kind", "where", "whereTip", "readAt", "readAtTip", "readAtWarn", "readAtWarnTip", "claims", "problem"]);
  assert.deepEqual(b.tables.federations.rows, [
    { source: "b", kind: "git", where: "repo/branch-b", whereTip: "git@bitbucket.org:org/repo.git \u00b7 branch branch-b", readAt: FULL, readAtTip: "", readAtWarn: "", readAtWarnTip: "", claims: "2 of 2", problem: "" },
    { source: "d", kind: "git", where: "repo", whereTip: "git@bitbucket.org:org/repo.git", readAt: "abc12345def", readAtTip: "", readAtWarn: "", readAtWarnTip: "", claims: "0 of 0", problem: "could not be read: no checkout" },
    { source: "l", kind: "dir", where: "registry", whereTip: "/shared/registry", readAt: "", readAtTip: "", readAtWarn: "", readAtWarnTip: "", claims: "1 of 1", problem: "" },
  ]);
  const d = b.decl as unknown as Decl;
  const o = (d.parts[1]?.parts?.flatMap((t) => t.blocks).find((x) => x["id"] === "federations") as { options: { cols: string[]; narrowKeep: string[]; line2: string[]; labels: string[] } }).options;
  assert.deepEqual(o.cols, ["source", "kind", "where", "readAt", "claims"], "from 560 px: all on line 1");
  assert.deepEqual(o.narrowKeep, ["source", "where", "readAt"], "below 560 px: these on line 1, kind and claims (and the problem) on line 2");
  assert.deepEqual(o.line2, ["problem|Problem"]);
  assert.deepEqual(o.labels, ["where|Remote", "readAt|Read at"]);
  assert.equal(remoteShort("https://host/org/repo/", "x"), "repo/x");
  assert.equal(remoteShort("ssh://git@host:2222/org/r.git", undefined), "r");
  assert.ok(!JSON.stringify(b.tables.federations).includes("lastPull"), "the old label is gone: it was never a pull time");
});

test("arch: the head names the checkout's own branch as 'origin/<branch> · <remote>' (no head without the cockpit's word), the remote alone with no branch written; nothing is guessed", () => {
  const head = (config: Record<string, unknown>) => {
    const b = archComposition(opts({ config: ok({ path: "/r/.kton/cockpit.config.json", sessionId: "s", config }) }));
    const blocks = (b.decl as unknown as Decl).parts[0]?.blocks ?? [];
    return (blocks.find((x) => x["id"] === "own") as { options: { text: string } } | undefined)?.options.text;
  };
  assert.equal(head({ repo: { remote: "git@bitbucket.org:org/repo.git", branch: "branch-a" } }), "origin/branch-a \u00b7 git@bitbucket.org:org/repo.git");
  assert.equal(head({ repo: { remote: "git@bitbucket.org:org/repo.git" } }), "git@bitbucket.org:org/repo.git", "no branch written: the remote only");
  assert.equal(head({ repo: { owner: "org", name: "repo" } }), "github.com/org/repo");
  assert.equal(head({}), undefined, "local mode or no repo block: no line");
  assert.equal(head({ repo: { branch: "x" } }), undefined, "a branch without a remote is not shown");
  assert.deepEqual(ownRepo({ repo: { remote: " r ", branch: " " } }), { remote: "r" });
  // the format R1 will fill: the checked-out head and the age of the read
  assert.equal(ownLine({ remote: "r", branch: "feature-x", head: "1a2b3c4d5e", readAgo: "2 min ago" }), "origin/feature-x @ 1a2b3c4 \u00b7 read 2 min ago");
  assert.equal(ownLine({ remote: "r", branch: "x", head: "1a2b3c4d5e" }), "origin/x @ 1a2b3c4");
});

test("arch: the Incoming tab lists each claim with its source (remote/branch from the federation row), seen age and listener, newest first, 50 at a time, filterable by source; the open target is the claim page", () => {
  const at = new Date(2026, 11, 8, 14, 0);
  const seenAt = new Date(2026, 11, 8, 13, 58).getTime();
  const b = archComposition({ ...opts({ federation: ok([{ name: "peer", kind: "git", url: "git@bitbucket.org:org/repo.git", branch: "branch-b", readAt: "abc", records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1 }]) }), at, incoming: [
    { id: `sha256:${"1".repeat(64)}`, source: "peer", seenAt, title: "A claim", ran: "no listener" },
    { id: `sha256:${"2".repeat(64)}`, source: "gone-source", seenAt, title: "Another", ran: "ran runner → check · succeeded" },
  ] });
  assert.deepEqual(b.tables.incoming.vars, ["title", "from", "seen", "seenTip", "ran", "source", "target"]);
  assert.deepEqual(b.tables.incoming.rows[0], { title: "A claim", from: "peer · repo/branch-b", seen: "2 min ago", seenTip: "seen by this window at 13:58", ran: "no listener", source: "peer", target: `arch:claimpage/${"1".repeat(64)}` });
  assert.equal(b.tables.incoming.rows[1]?.["from"], "gone-source", "a source the federation no longer lists: its name alone");
  const d = b.decl as unknown as Decl;
  const tabs = d.parts[1]?.parts ?? [];
  assert.equal(tabs[0]?.id, "incoming", "live things first, then what is installed");
  assert.equal(tabs[0]?.heading, "Incoming", "a log, not a to-do: no count");
  const o = (tabs[0]?.blocks.find((x) => x["id"] === "incoming") as { options: Record<string, unknown> }).options;
  assert.equal(o["chunk"], "50", "the first 50, then a button for more");
  assert.equal(o["filterBy"], "source");
  assert.equal(o["openAct"], "target");
  assert.deepEqual(o["narrowKeep"], ["title"], "at 400 px the title leads; from, seen and what ran follow on line 2");
  const empty = archComposition(opts());
  assert.equal(empty.tables.incoming.rows.length, 0);
});

test("arch: the head says 'origin/<branch> @ <head7> · read <age>' from doctor's repo, 'detached @ <head7>', and falls back to the written remote and branch for an older cockpit", () => {
  const at = new Date(2026, 11, 8, 14, 0);
  const lines = (over: Partial<ArchRead>) => {
    const b = archComposition({ ...opts(over), at });
    const blocks = (b.decl as unknown as Decl).parts[0]?.blocks ?? [];
    return blocks.filter((x) => x["id"] === "own" || x["id"] === "own-problem").map((x) => (x as { options: { text: string } }).options.text);
  };
  const config = ok({ path: "/r/.kton/cockpit.config.json", sessionId: "s", config: { repo: { remote: "git@h:o/r.git", branch: "scenario" } } });
  assert.deepEqual(lines({ config, repo: { mode: "git", remote: "git@h:o/r.git", branch: "scenario", branchFrom: "written", head: "1a2b3c4d5e6f", detached: false }, repoReadAt: at.getTime() - 120_000 }), ["origin/scenario @ 1a2b3c4 · read 2 min ago"]);
  assert.deepEqual(lines({ config, repo: { mode: "git", branch: "", head: "1a2b3c4d5e6f", detached: true }, repoReadAt: at.getTime() }), ["detached @ 1a2b3c4"]);
  assert.deepEqual(lines({ config, repo: { mode: "git", branch: "scenario", head: "1a2b3c4d5e6f", detached: false, problem: "git: no such file" }, repoReadAt: at.getTime() }), ["origin/scenario @ 1a2b3c4 · read just now", "git: no such file"]);
  assert.deepEqual(lines({ config }), ["origin/scenario · git@h:o/r.git"], "an older cockpit: step 1's line");
  assert.deepEqual(lines({ config, repo: { mode: "local", branch: "", detached: false } }), ["origin/scenario · git@h:o/r.git"], "local mode says nothing of its own: the configuration's line stays");
});

test("arch: a source whose last pull failed says so on its row, in the warning, with the first line of the error; a good pull gives '<sha7> · age'", () => {
  const at = new Date("2026-12-08T14:00:00Z");
  const FULL = "0123456789abcdef0123456789abcdef01234567";
  const b = archComposition({ ...opts({ federation: ok([
    { name: "bad", kind: "git", url: "git@h:o/r.git", readAt: FULL, records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1, pull: { at: "2026-12-08T13:58:00Z", ok: false, error: "ssh: timed out\nmore" } },
    { name: "good", kind: "git", url: "git@h:o/r.git", readAt: FULL, records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1, pull: { at: "2026-12-08T13:48:00Z", ok: true } },
    { name: "old", kind: "git", url: "git@h:o/r.git", readAt: FULL, records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1 },
  ]) }), at });
  const [bad, good, old] = b.tables.federations.rows;
  assert.equal(bad?.["readAtWarn"], "pull failed 2 min ago: ssh: timed out; showing what was read at 0123456");
  assert.equal(bad?.["readAtWarnTip"], "ssh: timed out\nmore");
  assert.equal(good?.["readAt"], "0123456 · 12 min ago");
  assert.equal(old?.["readAt"], FULL);
  assert.equal(old?.["readAtWarn"], "");
});


test("arch: a refused branch mismatch is the head's error line, with the fix on its own line; the view opens on a named tab", () => {
  const b = archComposition({ ...opts({ refused: { reason: "branch mismatch: CLI: cockpit config repo.branch main", written: "main", checkout: "other" } }), activeTab: "data" });
  const blocks = (b.decl as unknown as Decl).parts[0]?.blocks ?? [];
  const own = blocks.filter((x) => x["id"] === "own" || x["id"] === "own-fix").map((x) => (x as { options: { text: string; tone: string } }).options);
  assert.deepEqual(own, [{ text: "\u2387 other, not main \u00b7 nothing works until they match", tone: "error" }, { text: "Check out main, or rebind this window: cockpit config repo.branch main", tone: "error" }]);
  assert.deepEqual((b.decl as unknown as { parts: Array<{ layout?: { type: string; active?: string } }> }).parts[1]?.layout, { type: "tabs", active: "data" });
  const plain = archComposition(opts());
  assert.deepEqual((plain.decl as unknown as { parts: Array<{ layout?: unknown }> }).parts[1]?.layout, { type: "tabs" }, "no tab named: the first");
  assert.deepEqual((archComposition({ ...opts(), activeTab: "nonsense" }).decl as unknown as { parts: Array<{ layout?: unknown }> }).parts[1]?.layout, { type: "tabs" }, "a tab the view does not have is ignored");
});

test("arch: a row of an installed version that is not the loaded one reads 'installed, not loaded: <8 hex of the used> is used'", () => {
  const f = fixture();
  const alpha = f.listing.packages.find((p) => p.name === "alpha");
  assert.ok(alpha);
  const used = `sha256:${"9".repeat(64)}`;
  const o = { ...opts(), loaded: { ...f.loaded, versions: [{ name: "alpha", used, others: [alpha.revision] }] } };
  const rows = archComposition(o).tables.installed.rows;
  assert.equal(rows.find((r) => r["package"] === "alpha")?.["state"], "installed, not loaded: 99999999 is used");
  assert.equal(rows.find((r) => r["package"] === "beta")?.["state"], "admitted", "other packages are as before");
});

test("sealedAt: 'installed, not loaded: <8 hex> (sealed <day>) is used' names the day the used revision was sealed; without it the text is as before", () => {
  const f = fixture();
  const alpha = f.listing.packages.find((p) => p.name === "alpha");
  assert.ok(alpha);
  const used = `sha256:${"9".repeat(64)}`;
  const state = (sealed?: Record<string, string>) => {
    const o = { ...opts(), loaded: { ...f.loaded, versions: [{ name: "alpha", used, others: [alpha.revision], ...(sealed ? { sealed } : {}) }] } };
    return archComposition(o).tables.installed.rows.find((r) => r["package"] === "alpha")?.["state"];
  };
  assert.equal(state({ [used]: "2026-12-03" }), "installed, not loaded: 99999999 (sealed 03.12.2026) is used");
  assert.equal(state({ [alpha.revision]: "2026-12-01" }), "installed, not loaded: 99999999 is used", "the day of the row's own revision is not the used one's");
  assert.equal(state(), "installed, not loaded: 99999999 is used", "no sealedAt: as today");
  // the Sealed item of the packages table (line 2) is the same local day; none without sealedAt
  const rows = (sealedAt?: string) => archComposition({ ...opts(), listing: { ...f.listing, packages: f.listing.packages.map((p) => (p.name === "alpha" && sealedAt ? { ...p, sealedAt } : p)) } }).tables.installed.rows.find((r) => r["package"] === "alpha")?.["sealed"];
  assert.equal(rows("2026-12-03T23:30:00+02:00"), "03.12.2026");
  assert.equal(rows(), "");
});
