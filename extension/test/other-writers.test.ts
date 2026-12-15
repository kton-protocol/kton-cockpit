// A claim that chained onto another key's head (ADR-031: a branch has one writer): the sign result, the Claim page and the
// message page say who also wrote; the window's own other key is information (muted), another person's key the warning.
// A branch row's owner counts the window's person key and agent key as one person, from who signed into its scopes.
import { test } from "node:test";
import assert from "node:assert/strict";
import { archComposition, type ArchOptions } from "../src/arch/composition.js";
import type { ArchRead } from "../src/arch/load.js";
import { ARCH_QUERIES, scopeSigners } from "../src/arch/queries.js";
import { claimPage, type ClaimView } from "../src/ui/claim.js";
import { threadPage } from "../src/ui/pages.js";
import { alsoWrittenHtml, chainedAfter, placeOf, signedIntoNote, writerOf } from "../src/ui/writers.js";
import { fixture } from "./arch-fixture.js";
import type { AskResult } from "../src/transport/port.js";

const PERSON = "1111222233334444";
const AGENT = "aaaabbbbccccdddd";
const OTHER = "9999888877776666";
const own = { person: PERSON, agent: AGENT };
const agentIri = (k: string) => `https://kton.dev/agent/${k}`;
const o = (c: string) => `https://kton.dev/o/${c.repeat(64)}`;

test("sign result: the window's own other key is a muted note, another person's key the warning, an unknown one its short key id", () => {
  const chain = { scope: "branch/master", prev: `sha256:${"7".repeat(64)}`, headSigner: PERSON, branch: "master" };
  assert.deepEqual(signedIntoNote(chain, own, {}, AGENT), { text: "Signed into branch master, started by your person key", tone: "muted" });
  assert.deepEqual(signedIntoNote({ ...chain, headSigner: AGENT }, own, {}, PERSON), { text: "Signed into branch master, started by your agent key", tone: "muted" });
  assert.deepEqual(signedIntoNote({ ...chain, headSigner: OTHER }, own, { [OTHER]: "user-a (self)" }, AGENT), { text: "Signed into branch master, which user-a started: a branch has one writer", tone: "warning" });
  assert.equal(signedIntoNote({ ...chain, headSigner: OTHER }, own, {}, AGENT)?.text, "Signed into branch master, which 99998888 started: a branch has one writer", "unknown: the short key id");
  // the branch from the label when the chain names none; a scope that is no branch says scope
  assert.equal(signedIntoNote({ scope: "branch/feat", headSigner: OTHER }, own, {}, AGENT)?.text, "Signed into branch feat, which 99998888 started: a branch has one writer");
  assert.equal(signedIntoNote({ scope: "notes", headSigner: OTHER }, own, {}, AGENT)?.text, "Signed into scope notes, which 99998888 started: a scope has one writer");
  assert.equal(signedIntoNote({ scope: "branch/master" }, own, {}, AGENT), undefined, "no headSigner: no note");
  assert.equal(signedIntoNote({ ...chain, headSigner: AGENT }, own, {}, AGENT), undefined, "its own head: no note");
  assert.equal(placeOf(`sha256:${"c".repeat(64)}`), `scope ${"c".repeat(8)}`);
  assert.deepEqual(writerOf(OTHER, undefined, {}), { who: "99998888", own: false });
});

const view = (over: Partial<ClaimView> = {}): ClaimView =>
  ({ id: `sha256:${"5".repeat(64)}`, meta: { c: o("5"), s: agentIri(AGENT), from: "qa-agent", fromTier: "agent", when: "2026-12-06T12:00:00Z", scopeLabel: "branch/master" }, fields: [], related: [], now: new Date("2026-12-08T12:00:00Z").getTime(), ...over }) as ClaimView;
const meta = (html: string) => /data-testid="claim-meta">([\s\S]*?)<\/div>/.exec(html)?.[1] ?? "";

test("claim page: after 'scope branch b' the other writer, muted for the window's own key, warning for another person's, the key id in the tooltip", () => {
  const mine = meta(claimPage(view({ after: { keyId: PERSON, name: "qa-person" }, own }), "n0nce"));
  assert.match(mine, /<span class="nw">scope branch master<\/span> <span class="nw muted" data-testid="also-written" title="key id 1111222233334444">· also written by your person key<\/span>$/);
  const other = meta(claimPage(view({ after: { keyId: OTHER, name: "user-a" }, own }), "n0nce"));
  assert.match(other, /<span class="nw warn" data-testid="also-written" title="key id 9999888877776666">· also written by user-a<\/span>$/);
  const unknown = meta(claimPage(view({ after: { keyId: OTHER }, own }), "n0nce"));
  assert.match(unknown, /· also written by 99998888<\/span>$/);
  assert.doesNotMatch(meta(claimPage(view(), "n0nce")), /also written/, "no other writer: no note");
  // the units a narrow page wraps before, never inside: the scope and the note each white-space: nowrap
  assert.match(claimPage(view(), "n0nce"), /\.nw\{white-space:nowrap\}/);
});

test("the other writer: another key's claim as prev counts; the scope's seed as prev, or the claim's own signer's claim, does not", () => {
  const row = (prev: string, ps: string, extra: Record<string, string> = {}) => ({ s: agentIri(AGENT), scope: o("a"), scopeLabel: "branch/master", prev, ps: agentIri(ps), ...extra });
  assert.deepEqual(chainedAfter([row(o("7"), PERSON, { pfrom: "qa-person" })]), { keyId: PERSON, name: "qa-person", scope: o("a"), scopeLabel: "branch/master" });
  assert.equal(chainedAfter([row(o("a"), PERSON)]), undefined, "prev is the scope's seed");
  assert.equal(chainedAfter([row(o("7"), AGENT)]), undefined, "prev is the signer's own claim");
  assert.equal(chainedAfter([]), undefined);
});

test("message page: ' · in branch b, also written by X' on its meta line only when the note applies, in the same tones", () => {
  const row = { msg: o("2"), kind: "https://example.org/v/requests", area: "qa", title: "T", text: "t", from: "qa-agent", fromTier: "agent", when: "x" };
  const html = threadPage(row, [], "n0nce", { alsoWritten: alsoWrittenHtml({ keyId: OTHER, name: "user-a" }, own, "in branch master, ") });
  assert.match(html, /<code data-testid="claim-id">[^<]*<\/code> <span class="nw warn" data-testid="also-written" title="key id 9999888877776666">· in branch master, also written by user-a<\/span><\/div>/);
  assert.match(alsoWrittenHtml({ keyId: AGENT }, own, "in branch master, "), /class="nw muted"[^>]*>· in branch master, also written by your agent key</);
  assert.match(html, /\.nw\{white-space:nowrap\}/);
  const plain = threadPage(row, [], "n0nce");
  assert.doesNotMatch(plain, /also-written/, "no note: the meta line as it was");
  assert.match(plain, /<code data-testid="claim-id">[^<]*<\/code><\/div>/);
});

// the branch row's owner: who signed into the branch's scopes (Q7), the window's person key and agent key as one person
const ok = <T>(value: T) => ({ ok: true as const, value });
const sc = (c: string) => `sha256:${c.repeat(64)}`;
function opts(over: Partial<ArchRead>, withOwn = true): ArchOptions {
  const f = fixture();
  const read: ArchRead = {
    config: ok({ path: "/work/repo/.kton/cockpit.config.json", sessionId: "s", config: {} }),
    registries: ok({ kind: "oxigraph", answering: true, registries: [], roots: [] }),
    status: ok({ kind: "oxigraph", warnings: [], building: [] }),
    federation: ok([]),
    version: "cockpit 0.5.13",
    names: { [PERSON]: "user-a", [AGENT]: "user-a-agent", [OTHER]: "qa-other" },
    total: ok(4),
    scopes: ok([{ scope: sc("b"), n: 3, last: "2026-12-14T09:00:00Z" }]),
    scopeNames: new Map([[sc("b"), "branch/master"]]),
    templates: ok([]),
    signers: ok([]),
    templateScopes: ok([]),
    owners: ok(new Map([[sc("b"), PERSON]])),
    predicates: ok([]),
    ...over,
  };
  return { loaded: f.loaded, listing: f.listing, templates: f.templates, queries: f.queries, read, identity: "user-a", ...(withOwn ? { own } : {}), at: new Date(2026, 11, 14, 10, 0) };
}
const master = (o: ArchOptions) => archComposition(o).tables.scopes.rows.find((r) => r["scope"] === "branch master") ?? {};

test("branch owner: the window's person key and agent key that signed into it are one entry, its tooltip names both keys", () => {
  const signers = ok([{ scope: sc("b"), keyId: PERSON, last: "2026-12-14T08:00:00Z" }, { scope: sc("b"), keyId: AGENT, last: "2026-12-14T09:00:00Z" }]);
  const r = master(opts({ scopeSigners: signers }));
  assert.equal(r["owner"], "user-a", "one entry for the person");
  assert.equal(r["ownerShort"], "", "one person keeps its cell at every width");
  assert.equal(r["ownerTip"], "user-a: person key, agent key");
  // another person's key that only joined (no seed of its own) is named too, newest first; the tooltip per person
  const joined = ok([...signers.value, { scope: sc("b"), keyId: OTHER, last: "2026-12-14T09:30:00Z" }]);
  const r2 = master(opts({ scopeSigners: joined }));
  assert.equal(r2["owner"], "qa-other, user-a");
  assert.equal(r2["ownerShort"], "qa-other +1");
  assert.equal(r2["ownerTip"], "qa-other; user-a: person key, agent key");
  // the agent key alone still names the person
  assert.equal(master(opts({ scopeSigners: ok([{ scope: sc("b"), keyId: AGENT, last: "2026-12-14T09:00:00Z" }]) }))["ownerTip"], "user-a: agent key");
  // without the window's keys each signing key is its own entry, as before
  const apart = master(opts({ scopeSigners: signers }, false));
  assert.equal(apart["owner"], "user-a-agent, user-a");
  assert.equal(apart["ownerTip"], "user-a-agent, user-a");
  // Q7 not read: the seeds' owners stand for the people, as before
  assert.equal(master(opts({}))["owner"], "user-a");
});

test("Q7 reads who signed into each scope with the last time, and is one of the package's questions", () => {
  const a = { query: "sparql", ref: "", raw: "", sparql: { rows: [{ scope: o("b"), s: agentIri(AGENT), last: "2026-12-14T09:00:00Z" }, { scope: o("b"), s: agentIri(PERSON) }, { s: agentIri(OTHER) }] } } as unknown as AskResult;
  assert.deepEqual(scopeSigners(a), [{ scope: sc("b"), keyId: AGENT, last: "2026-12-14T09:00:00Z" }, { scope: sc("b"), keyId: PERSON }]);
  assert.ok("arch_scope_signers" in ARCH_QUERIES);
});

test("sign result: a head whose signer the cockpit cannot verify (headSigner empty, warning set) is 'another key', in the warning tone, never the declared keyid", () => {
  const warning = "scope branch/master: its head sha256:… was signed by another key (declared keyid 0123456789abcdef, not verified), not by the key signing now";
  const chain = { scope: "branch/master", prev: `sha256:${"7".repeat(64)}`, headSigner: "", warning, branch: "master" };
  const note = signedIntoNote(chain, own, { "0123456789abcdef": "user-a" }, AGENT);
  assert.deepEqual(note, { text: "Signed into branch master, which another key started: a branch has one writer", tone: "warning" });
  assert.ok(!/0123|user-a/.test(note?.text ?? ""), "the declared keyid is no name");
  const { headSigner: _h, ...noSigner } = chain;
  assert.deepEqual(signedIntoNote(noSigner, own, {}, AGENT)?.tone, "warning", "an absent headSigner reads the same");
  const { warning: _w, ...noWarning } = chain;
  assert.equal(signedIntoNote(noWarning, own, {}, AGENT), undefined, "no warning, no signer: no note");
});
