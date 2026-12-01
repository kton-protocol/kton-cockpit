// The claims of one scope: newest first in the rows tiers, the chain state read as fields, the claim JSON an Open act shows.
import { test } from "node:test";
import assert from "node:assert/strict";
import { CLAIMS_READ, CLAIMS_STEP, SCOPE_CLAIMS, SCOPE_FIELDS, chainNotice, localMinutes, shortMinutes, scopeClaims, scopeHex, sealOf } from "../src/arch/claims.js";
import { scopeComposition } from "../src/arch/composition.js";
import { archTargetOf } from "../src/arch/reveal.js";
import type { AskResult } from "../src/transport/port.js";

const H = (c: string) => c.repeat(64);
const ans = (rows: Array<Record<string, string>>): AskResult => ({ query: "sparql", ref: "", raw: "", sparql: { rows } } as unknown as AskResult);
const agent = (k: string) => `https://kton.dev/agent/${k}`;
const node = (c: string) => `https://kton.dev/o/${H(c)}`;
const names = { aaaa1111: "Ada", bbbb2222: "Bo", cccc3333: "Cy" };

test("claims: a row reads date, template, signer (first and +n, the tooltip says who signed or verified), about; the id, replaces and replaced-by are line 2", () => {
  const r = scopeClaims(
    ans([
      { c: node("a"), t: "https://example.org/t/describes", when: "2026-11-20T09:05:00Z", signers: `${agent("bbbb2222")} ${agent("aaaa1111")} ${agent("cccc3333")}`, about: `${node("d")} https://example.org/thing/x`, replaces: node("e"), replacedBy: "" },
      { c: node("b"), t: "https://example.org/t/other", signers: agent("aaaa1111"), about: "", replaces: `${node("e")} ${node("f")}`, replacedBy: node("a") },
    ]),
    ans([{ c: node("a"), p: "https://kton.dev/v/lab/value", o: "hello" }, { c: node("a"), p: "https://example.org/p/size", o: "3" }]),
    { names, templates: ["describes"], scope: `sha256:${H("9")}` },
  );
  assert.equal(r.rows.length, 2);
  const [a, b] = r.rows as Array<Record<string, string>>;
  assert.equal(a?.["dateTip"], localMinutes("2026-11-20T09:05:00Z"));
  assert.match(a?.["dateTip"] ?? "", /^2026-11-\d\d \d\d:\d\d$/);
  assert.equal(a?.["date"], shortMinutes("2026-11-20T09:05:00Z"), "a short date in the row, the full minute in the tooltip");
  assert.equal(a?.["template"], "describes");
  assert.equal(a?.["signer"], "Ada +2", "first name, then +n");
  assert.equal(a?.["signerTip"], "signed or verified by Ada, Bo, Cy");
  assert.equal(a?.["about"], "dddddddd +1", "a claim node as its 8 hex, the rest counted");
  assert.equal(a?.["claim"], `sha256:${H("a")}`, "the full id: the block shows 8 hex with the full value in the tooltip and copies it");
  assert.equal(a?.["replaces"], `sha256:${H("e")}`);
  assert.equal(a?.["replacedBy"], "");
  assert.equal(a?.["fields"], "value: hello\nsize: 3");
  assert.equal(a?.["target"], `arch:claim/${H("a")}`);
  assert.equal(b?.["template"], "other", "a template the cockpit does not list shows the last segment of its IRI");
  assert.equal(b?.["date"], "-", "no date is a dash");
  assert.equal(b?.["replaces"], "eeeeeeee, ffffffff", "several are 8 hex each");
  assert.equal(b?.["replacedBy"], `sha256:${H("a")}`);
  // the claim JSON: the claim's own fields, read-only
  const json = JSON.parse(r.json.get(H("a")) ?? "null");
  assert.deepEqual(json.fields, { value: "hello", size: "3" });
  assert.equal(json.scope, `sha256:${H("9")}`);
  assert.deepEqual(json.signers, ["bbbb2222", "aaaa1111", "cccc3333"]);
  assert.equal(r.json.size, 2);
});

test("claims: more than 500 rows read means older claims exist and only 500 are listed; the questions bind the scope, nothing is spliced", () => {
  const rows = Array.from({ length: CLAIMS_READ + 1 }, (_, i) => ({ c: `https://kton.dev/o/${String(i).padStart(64, "0")}`, t: "t" }));
  const r = scopeClaims(ans(rows), undefined, { names, templates: [], scope: "x" });
  assert.equal(r.rows.length, CLAIMS_READ);
  assert.equal(r.capped, true);
  assert.equal(scopeClaims(ans(rows.slice(0, 5)), undefined, { names, templates: [], scope: "x" }).capped, false);
  for (const q of [SCOPE_CLAIMS, SCOPE_FIELDS]) {
    assert.match(q, /nk:scope \?SCOPE/);
    assert.ok(!/https:\/\/kton\.dev\/o\//.test(q) && !/\$/.test(q), "no scope in the text");
  }
  assert.match(SCOPE_CLAIMS, /ORDER BY DESC\(\?when\) LIMIT 501/, "newest first");
});

test("claims: a scope is a label the view listed or 64 hex (with or without sha256:); nothing else is resolved", () => {
  const labels = new Map([[`sha256:${H("a")}`, "ops"]]);
  assert.equal(scopeHex(`sha256:${H("a")}`, labels), H("a"));
  assert.equal(scopeHex(H("b"), labels), H("b"));
  assert.equal(scopeHex("ops", labels), H("a"));
  assert.equal(scopeHex("nope", labels), undefined);
  assert.equal(scopeHex("../x", labels), undefined);
  assert.equal(scopeHex("sha256:abc", labels), undefined);
});

test("claims: the seal is read as fields and said in one sentence: whole or not and why, claims, heads, writers, what it cannot see", () => {
  const seal = sealOf({ query: "scope", ref: "", raw: "RAW TEXT", seal: { complete: false, heads: ["h1", "h2"], chainLength: 7, gaps: 1, reason: "a predecessor is not held here", limit: "A withheld last claim cannot be seen.", seedTier: "peers", writers: [{ keyid: "aaaa1111", tier: "peers", claims: 5 }, { keyid: "dddd4444", claims: 2 }] } } as unknown as AskResult);
  assert.ok(seal);
  const n = chainNotice(seal, names);
  assert.equal(n.text, "Chain not whole, 1 gap (a predecessor is not held here).", "the answer first, one line; no heads counted (a head can be an untrusted key's claim)");
  assert.equal(n.more, "Written by Ada (peers) ×5. A withheld last claim cannot be seen.", "an untrusted writer (no tier) is not named: its claims are not shown");
  assert.ok(!JSON.stringify(n).includes("RAW TEXT"), "never raw");
  assert.equal(sealOf({ query: "scope", ref: "", raw: "x" } as unknown as AskResult), undefined);
  const whole = (chainLength: number) => chainNotice({ complete: true, heads: 1, chainLength, gaps: 0, reason: "", limit: "", seedTier: "", writers: [] }, names).text;
  // the chain also counts claims of untrusted keys, which no view shows: the notice names no number, the list's heading is the count
  for (const n of [0, 1, 17]) assert.equal(whole(n), "Chain complete to the seed, no gap.");
});

test("claims: a name the cockpit gives with its tier is said once (no doubled tier), an unnamed key that is a word stays whole", () => {
  const seal = sealOf({ query: "scope", ref: "", raw: "", seal: { complete: true, heads: ["h"], chainLength: 2, writers: [{ keyid: "aaaa1111", tier: "self", claims: 1 }, { keyid: "(unverified)", claims: 1 }] } } as unknown as AskResult);
  assert.equal(chainNotice(seal as NonNullable<typeof seal>, { aaaa1111: "qa-one (self)" }).more, "Written by qa-one (self) ×1.", "the key without a tier is not named");
  const r = scopeClaims(ans([{ c: node("a"), t: "t", signers: agent("aaaa1111") }]), undefined, { names: { aaaa1111: "qa-one (self)" }, templates: [], scope: "x" });
  assert.equal((r.rows[0] as Record<string, string>)["signer"], "qa-one");
});

test("claims: the panel: a head, the chain state, the claims in the tiers with an Open act and 50 at a time, the empty text as given", () => {
  const empty = scopeClaims(ans([]), undefined, { names, templates: [], scope: "x" });
  const b = scopeComposition({ label: "ops", hex: H("a"), claims: { ok: true, value: empty }, seal: { ok: true, value: undefined }, names });
  const parts = (b.decl as { parts: Array<{ id: string; heading?: string; blocks: Array<{ id: string; options: Record<string, unknown> }> }> }).parts;
  assert.deepEqual(parts.map((p) => p.id), ["head", "claims"]);
  assert.equal(parts[1]?.heading, "Claims · 0");
  const rows = parts[1]?.blocks.find((x) => x.id === "claims")?.options ?? {};
  assert.deepEqual(rows["cols"], ["date", "template", "signer", "about"]);
  assert.equal(rows["title"], undefined, "one Claims heading: the part's");
  assert.deepEqual(rows["line2"], ["claim|Claim", "replaces|replaces", "replacedBy|replaced by"]);
  assert.deepEqual(rows["details"], ["fields|Fields"]);
  assert.equal(rows["openAct"], "target");
  assert.equal(rows["chunk"], "50");
  assert.equal(CLAIMS_STEP, 50);
  assert.equal(rows["emptyText"], "No claims in this scope yet. Claims signed into ops appear here, newest first.");
  // failures are said in their own place
  const bad = scopeComposition({ label: "ops", hex: H("a"), claims: { ok: false, message: "the cockpit refused: x" }, seal: { ok: false, message: "the cockpit refused: y" }, names });
  const text = JSON.stringify(bad.decl);
  assert.match(text, /The claims of this scope could not be read: the cockpit refused: x/);
  assert.match(text, /The chain state could not be read: the cockpit refused: y/);
});

test("claims: open targets: a claim is 64 hex, anything else is refused with the reason", () => {
  assert.deepEqual(archTargetOf({ uri: `arch:claim/${H("a")}` }), { kind: "claim", name: H("a") });
  assert.match(String(archTargetOf({ uri: "arch:claim/../x" })), /not a claim id/);
  assert.match(String(archTargetOf({ uri: "arch:claim/abc" })), /not a claim id/);
});

test("claims: signers, subjects and replace links are IRIs, and GROUP_CONCAT over an IRI is an error (the cell is unbound): each goes through STR", () => {
  const concats = [...SCOPE_CLAIMS.matchAll(/GROUP_CONCAT\(([^;]*);/g)].map((m) => m[1]);
  assert.deepEqual(concats, ["DISTINCT STR(?s)", "DISTINCT STR(?a)", "DISTINCT STR(?r)", "DISTINCT STR(?b)"]);
  assert.match(SCOPE_CLAIMS, /nk:signer \?s/);
  assert.match(SCOPE_CLAIMS, /nk:about \?a/);
});

test("claims: a branched or whole chain names no heads: a head can be a claim of a key no view shows", () => {
  const seal = { complete: true, heads: 2, chainLength: 5, gaps: 0, reason: "", limit: "", seedTier: "", writers: [] };
  assert.equal(chainNotice(seal, names).text, "Chain complete to the seed, no gap.");
  assert.ok(!/head|branch|\d/.test(chainNotice({ ...seal, complete: false }, names).text));
});
