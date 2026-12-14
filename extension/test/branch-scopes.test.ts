// ADR-031 in the views (ui-design 14.12.): every scope labelled branch/<b> is one row "branch <b>" (one seed per signing key
// is the design), counted once and opened on all its seeds; any other label several seeds share stays a row per seed,
// marked "n writers use this name" (muted line 2; the joiner sets the dots); a claim's scope line reads "branch <b>".
import { test } from "node:test";
import assert from "node:assert/strict";
import { archComposition, type ArchOptions } from "../src/arch/composition.js";
import type { ArchRead } from "../src/arch/load.js";
import { branchOf, scopeLabelText, scopeNames } from "../src/arch/queries.js";
import { mergeScopeClaims, mergeSeals, type ScopeClaims, type ScopeSeal } from "../src/arch/claims.js";
import { claimPage, type ClaimView } from "../src/ui/claim.js";
import { fixture } from "./arch-fixture.js";
import type { AskResult } from "../src/transport/port.js";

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

// two keys on branch feat (b, c), two writers of "notes" (d, f), main pinned in the configuration (a)
const branchRead = (): Partial<ArchRead> => ({
  scopes: ok([{ scope: sc("a"), n: 6, last: "2026-11-05T09:30:00Z" }, { scope: sc("b"), n: 3, last: "2026-12-14T08:00:00Z" }, { scope: sc("c"), n: 2, last: "2026-12-14T09:00:00Z" }, { scope: sc("d"), n: 1 }, { scope: sc("f"), n: 1 }]),
  scopeNames: new Map([[sc("a"), "main"], [sc("b"), "branch/feat"], [sc("c"), "branch/feat"], [sc("d"), "notes"], [sc("f"), "notes"]]),
  owners: ok(new Map([[sc("a"), "1".repeat(16)], [sc("b"), "2".repeat(16)], [sc("c"), "3".repeat(16)], [sc("d"), "4".repeat(16)], [sc("f"), "5".repeat(16)]])),
  templateScopes: ok([{ template: "https://example.org/t/note", scope: sc("b"), n: 2 }, { template: "https://example.org/t/note", scope: sc("c"), n: 1 }]),
});

test("a branch's seeds are one row 'branch <b>': claims summed, the newest time, both keys, both seeds, opened by its label", () => {
  const b = archComposition(opts(branchRead()));
  const rows = b.tables.scopes.rows;
  const feat = rows.filter((r) => r["scope"] === "branch feat");
  assert.equal(feat.length, 1, "one row for the branch, never one per session");
  const r = feat[0] as Record<string, string>;
  assert.equal(r["claims"], "5");
  assert.equal(r["seeds"], `${sc("b")} ${sc("c")}`);
  assert.equal(r["seed"], `${"b".repeat(8)}, ${"c".repeat(8)}`);
  assert.equal(r["target"], "arch:scope/branch/feat");
  assert.equal(r["shared"], "");
  // the owner names the branch's people, sorted, never one key picked at random
  const names = [r["keys"] ?? ""].join("").split(", ");
  assert.equal(names.length, 2, r["keys"]);
  assert.deepEqual([...names].sort((a, b) => a.localeCompare(b)), names, "the keys are listed sorted");
  assert.equal(r["owner"], `${names[0]} +1`);
  assert.match(r["allTemplates"] ?? "", /×3/);
  assert.ok(!rows.some((x) => /^branch\//.test(x["scope"] ?? "")), "no row shows the raw branch/ label");
});

// kton-review #636: the owner is the first of the branch's people sorted, whatever order the cockpit listed the seeds' keys in
test("a branch row's owner does not depend on the order the cockpit listed its keys", () => {
  const r0 = branchRead();
  const owners = ok(new Map([[sc("a"), "1".repeat(16)], [sc("b"), "3".repeat(16)], [sc("c"), "2".repeat(16)], [sc("d"), "4".repeat(16)], [sc("f"), "5".repeat(16)]]));
  const r = archComposition(opts({ ...r0, owners, names: { ["2".repeat(16)]: "Ada", ["3".repeat(16)]: "Zoe" } })).tables.scopes.rows.find((x) => x["scope"] === "branch feat");
  assert.equal(r?.["owner"], "Ada +1", "Ada before Zoe, though the cockpit listed Zoe's seed first");
  assert.equal(r?.["keys"], "Ada, Zoe");
});

test("another label two seeds share stays two rows, each marked '2 writers use this name' and opened on its own seed", () => {
  const rows = archComposition(opts(branchRead())).tables.scopes.rows.filter((r) => r["scope"] === "notes");
  assert.equal(rows.length, 2);
  for (const r of rows) assert.equal(r["shared"], "2 writers use this name");
  // narrow: the mark comes before the date on line 2, so the date is what gets cut (ui-design #636 B2)
  const scopesBlock = JSON.stringify(archComposition(opts(branchRead())).decl);
  assert.match(scopesBlock, /"narrowLine2":\["claims","shared","last"\]/);
  assert.deepEqual(rows.map((r) => r["target"]).sort(), [`arch:scope/${sc("d")}`, `arch:scope/${sc("f")}`]);
});

test("the Scopes tile and the Data tab count a branch once", () => {
  const b = archComposition(opts(branchRead()));
  // main, branch feat, notes ×2, and the configuration's empty scope (e): five, not six
  assert.equal(b.tables.head.rows[0]?.["scopes"], "5");
  assert.equal(b.tables.scopes.rows.length, 5);
});

test("the diagram has one scope node for the branch, reading 'branch feat'", () => {
  const d = archComposition(opts(branchRead())).diagrams["one-graph"];
  assert.ok(d);
  const nodes = (d?.source ?? "").split("\n").filter((l) => /branch feat/.test(l) && /\["/.test(l));
  assert.equal(nodes.length, 1, d?.source);
});

test("without claimGraphs labels the view names scopes from the configuration only, as before", () => {
  const b = archComposition(opts({ ...branchRead(), scopeNames: new Map() }));
  assert.equal(b.tables.scopes.rows.filter((r) => r["scope"] === "branch feat").length, 0);
  assert.ok(b.tables.scopes.rows.some((r) => r["scope"] === "main"));
});

test("scopeNames reads each seed's label from the claims dataset's claimGraphs (the cockpit's answer shape)", () => {
  const hex = (c: string) => `https://kton.dev/o/${c.repeat(64)}`;
  const a = { sparql: { rows: [], claimGraphs: [{ label: "branch/x", seed: hex("1"), source: ["own"], claims: 0 }, { label: "branch/x", seed: hex("2"), claims: 0 }, { label: "other", seed: hex("3"), claims: 0 }, { seed: hex("4"), claims: 0 }], repeatedLabels: ["branch/x"] } } as unknown as AskResult;
  assert.deepEqual([...scopeNames(a)], [[sc("1"), "branch/x"], [sc("2"), "branch/x"], [sc("3"), "other"]]);
  assert.equal(scopeNames({ sparql: { rows: [] } } as unknown as AskResult).size, 0);
  assert.equal(branchOf("branch/feat/x"), "feat/x");
  assert.equal(branchOf("branch/"), undefined);
  assert.equal(branchOf("main"), undefined);
  assert.equal(scopeLabelText("branch/main"), "branch main");
  assert.equal(scopeLabelText("notes"), "notes");
});

test("a branch's claims: the seeds' tables as one, newest first; its chain complete only when every chain is, never a fork from two chains", () => {
  const t = (rows: Array<Record<string, string>>, capped = false): ScopeClaims => ({ vars: [], rows, json: new Map(rows.map((r) => [r["claim"] as string, "{}"])), capped });
  const m = mergeScopeClaims([t([{ claim: "x1", when: "2026-12-14T08:00:00Z" }]), t([{ claim: "y1", when: "2026-12-14T09:00:00Z" }, { claim: "y0", when: "2026-12-13T09:00:00Z" }])]);
  assert.deepEqual(m.rows.map((r) => r["claim"]), ["y1", "x1", "y0"]);
  assert.equal(m.json.size, 3);
  assert.equal(m.capped, false);
  const seal = (o: Partial<ScopeSeal>): ScopeSeal => ({ complete: true, heads: 1, chainLength: 2, gaps: 0, reason: "", limit: "", seedTier: "self", writers: [{ keyid: "k1", tier: "self", claims: 2 }], ...o });
  const s = mergeSeals([seal({}), seal({ writers: [{ keyid: "k2", tier: "self", claims: 3 }], chainLength: 3 })]);
  assert.deepEqual({ complete: s?.complete, heads: s?.heads, chainLength: s?.chainLength, writers: s?.writers.map((w) => w.keyid) }, { complete: true, heads: 1, chainLength: 5, writers: ["k1", "k2"] });
  assert.equal(mergeSeals([seal({}), seal({ complete: false, gaps: 1, reason: "a gap" })])?.complete, false);
  assert.equal(mergeSeals([undefined, undefined]), undefined);
});

test("a claim's scope line reads 'branch <b>' for a branch scope", () => {
  const meta = { c: `https://kton.dev/o/${"5".repeat(64)}`, s: "https://kton.dev/agent/aaaa", pred: "https://example.org/v/done", from: "lab-signer", fromTier: "self", when: "2026-12-06T12:00:00Z", scopeLabel: "branch/feat" };
  const v: ClaimView = { id: `sha256:${"5".repeat(64)}`, meta, fields: [], related: [], now: new Date("2026-12-08T12:00:00Z").getTime() } as unknown as ClaimView;
  assert.match(claimPage(v, "n0nce"), / · scope branch feat</);
});
