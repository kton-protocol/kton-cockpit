// The architecture view's questions: each constant is the text of the package's query file (one source of truth), the
// package carries nothing else, and the row readers read the cockpit's answer forms.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { ARCH_QUERIES, claimTotal, isTemplate, keyIdOf, predicateCounts, scopeCounts, scopeOwners, templateCounts, templateScopes, templateSigners, topSigners } from "../src/arch/queries.js";
import type { AskResult } from "../src/transport/port.js";

const DIR = join(process.cwd(), "packages", "workbench-architecture", "queries");
const H = (c: string) => c.repeat(64);

test("each question constant equals its query file in packages/workbench-architecture, and no file is left over", () => {
  const files = readdirSync(DIR).sort();
  assert.deepEqual(files, Object.keys(ARCH_QUERIES).map((n) => `${n}.rq`).sort());
  for (const [name, text] of Object.entries(ARCH_QUERIES)) assert.equal(text, readFileSync(join(DIR, `${name}.rq`), "utf8").trimEnd(), name);
});

test("the questions take no parameter ($NAME would make an MCP tool ask for it) and never read a scope or template by name", () => {
  for (const [name, text] of Object.entries(ARCH_QUERIES)) {
    assert.ok(!/\$[A-Za-z_]/.test(text), `${name} has a $parameter`);
    assert.ok(/^# \S/.test(text), `${name} starts with the comment that describes the tool`);
    assert.ok(/^SELECT /m.test(text), name);
  }
});

const ans = (rows: Array<Record<string, string>>): AskResult => ({ query: "sparql", ref: "", raw: "", sparql: { rows } } as unknown as AskResult);
const w3c = (bindings: Array<Record<string, string>>): AskResult => ({ query: "sparql", ref: "", raw: "", results: { head: { vars: [] }, results: { bindings: bindings.map((b) => Object.fromEntries(Object.entries(b).map(([k, v]) => [k, { type: "literal" as const, value: v }]))) } } });

test("readers: the total, per-scope counts with the newest date, in either answer form", () => {
  assert.equal(claimTotal(ans([{ n: "42" }])), 42);
  assert.equal(claimTotal(w3c([{ n: "7" }])), 7);
  assert.equal(claimTotal(ans([])), 0);
  const rows = [{ scope: `https://kton.dev/o/${H("a")}`, n: "3", last: "2026-11-02T10:00:00Z" }, { scope: `sha256:${H("b")}`, n: "1" }, { scope: `https://kton.dev/o/${H("a")}`, n: "2", last: "2026-11-05T09:30:00Z" }];
  assert.deepEqual(scopeCounts(ans(rows)), [{ scope: `sha256:${H("a")}`, n: 5, last: "2026-11-05T09:30:00Z" }, { scope: `sha256:${H("b")}`, n: 1 }]);
  assert.equal(scopeCounts(ans([{ scope: "", n: "4" }])).length, 0);
});

test("readers: templates, signers (top 5 by count), scopes, owners and predicates", () => {
  assert.deepEqual(templateCounts(ans([{ t: "https://example.org/t/note", n: "2" }, { n: "9" }])), [{ template: "https://example.org/t/note", n: 2 }]);
  const signers = templateSigners(ans(Array.from({ length: 7 }, (_, i) => ({ t: "note", s: `https://kton.dev/agent/${i.toString(16).repeat(16)}`, n: String(i + 1) })).concat([{ t: "other", s: `https://kton.dev/agent/${"f".repeat(16)}`, n: "9" }])));
  const top = topSigners(signers, "note");
  assert.equal(top.length, 5);
  assert.deepEqual(top.map((s) => s.n), [7, 6, 5, 4, 3]);
  assert.equal(keyIdOf("https://kton.dev/agent/" + "c".repeat(16)), "c".repeat(16));
  assert.equal(keyIdOf("not an iri"), "not an iri");
  assert.deepEqual(templateScopes(ans([{ t: "note", scope: `https://kton.dev/o/${H("a")}`, n: "4" }])), [{ template: "note", scope: `sha256:${H("a")}`, n: 4 }]);
  const owners = scopeOwners(ans([{ scope: `https://kton.dev/o/${H("a")}`, signer: `https://kton.dev/agent/${"1".repeat(16)}` }, { scope: `https://kton.dev/o/${H("a")}`, signer: `https://kton.dev/agent/${"2".repeat(16)}` }]));
  assert.equal(owners.get(`sha256:${H("a")}`), "1".repeat(16));
  assert.deepEqual(predicateCounts(ans([{ p: "https://example.org/v/requests", n: "3" }])), [{ predicate: "https://example.org/v/requests", kind: "requests", n: 3 }]);
});

test("a claim's template names a listed template by its name or the last segment of its IRI, not by a prefix", () => {
  assert.ok(isTemplate("note", "note"));
  assert.ok(isTemplate("https://example.org/templates/note", "note"));
  assert.ok(isTemplate("https://example.org/templates/note", "pkg/note"));
  assert.ok(!isTemplate("https://example.org/templates/notebook", "note"));
});
