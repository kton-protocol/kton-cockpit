// The architecture view's questions (spec §6), asked as raw `ask {query: "sparql", sparql}`: the view does not
// depend on the package `workbench-architecture` being admitted. The same texts are the package's queries
// (packages/workbench-architecture/queries/*.rq), which `cockpit mcp --vocabulary` serves as ask_<name>; a unit
// test pins each constant to its file, so the texts cannot drift. Parameter-free: nothing is bound or spliced.
import type { AskResult } from "../transport/port.js";
import { idOf, kindOf, rowsOf, type Row } from "../ui/queries.js";

/** Q0: arch_claims.rq */
export const Q0 = String.raw`# How many claims this window can see: one row, one number (n).
PREFIX nk: <https://kton.dev/v/>
SELECT (COUNT(?c) AS ?n) WHERE { ?c a nk:Claim . FILTER NOT EXISTS { ?c nk:genesis true } }`;

/** Q1: arch_scopes.rq */
export const Q1 = String.raw`# Claims per scope: the scope, how many claims chain into it (n) and the newest creation time (last).
PREFIX nk: <https://kton.dev/v/>
PREFIX dct: <http://purl.org/dc/terms/>
SELECT ?scope (COUNT(?c) AS ?n) (MAX(?t) AS ?last) WHERE { ?c a nk:Claim ; nk:scope ?scope . OPTIONAL { ?c dct:created ?t } FILTER NOT EXISTS { ?c nk:genesis true } } GROUP BY ?scope`;

/** Q2: arch_templates.rq */
export const Q2 = String.raw`# Claims per template: the template (t) and how many claims use it (n).
PREFIX nk: <https://kton.dev/v/>
SELECT ?t (COUNT(?c) AS ?n) WHERE { ?c a nk:Claim ; nk:template ?t } GROUP BY ?t`;

/** Q3: arch_template_signers.rq */
export const Q3 = String.raw`# Keys that signed or verified claims of each template: a claim counts under every trusted key that verifies it.
PREFIX nk: <https://kton.dev/v/>
SELECT ?t ?s (COUNT(DISTINCT ?c) AS ?n) WHERE { ?c a nk:Claim ; nk:template ?t ; nk:signer ?s } GROUP BY ?t ?s ORDER BY DESC(?n)`;

/** Q4: arch_template_scopes.rq */
export const Q4 = String.raw`# Claims per template and scope: where each template was written, with the count (n).
PREFIX nk: <https://kton.dev/v/>
SELECT ?t ?scope (COUNT(?c) AS ?n) WHERE { ?c a nk:Claim ; nk:template ?t ; nk:scope ?scope } GROUP BY ?t ?scope`;

/** Q5: arch_scope_owners.rq */
export const Q5 = String.raw`# The key that seeded each scope (its genesis statement).
PREFIX nk: <https://kton.dev/v/>
SELECT ?scope ?signer WHERE { ?seed nk:genesis true ; nk:scope ?scope ; nk:signer ?signer }`;

/** Q6: arch_predicates.rq */
export const Q6 = String.raw`# Claim predicates present in this window, with the number of claims (n).
PREFIX nk: <https://kton.dev/v/>
SELECT ?p (COUNT(?c) AS ?n) WHERE { ?c a nk:Claim ; nk:predicate ?p . FILTER NOT EXISTS { ?c nk:genesis true } } GROUP BY ?p`;

/** Q7: arch_scope_signers.rq */
export const Q7 = String.raw`# Keys that signed into each scope, its seed included: the scope, the signer (s) and its newest creation time (last).
PREFIX nk: <https://kton.dev/v/>
PREFIX dct: <http://purl.org/dc/terms/>
SELECT ?scope ?s (MAX(?t) AS ?last) WHERE { ?c a nk:Claim ; nk:scope ?scope ; nk:signer ?s . OPTIONAL { ?c dct:created ?t } } GROUP BY ?scope ?s`;

/** The queries by the name of the package file they equal (for the equality test and the MCP tool names). */
export const ARCH_QUERIES: Readonly<Record<string, string>> = { arch_claims: Q0, arch_scopes: Q1, arch_templates: Q2, arch_template_signers: Q3, arch_template_scopes: Q4, arch_scope_owners: Q5, arch_predicates: Q6, arch_scope_signers: Q7 };

/** Every arch question takes the cockpit's own SPARQL timeout; the window's queue serialises them. */
export const ARCH_SUPERSEDE = (q: string): string => `arch:${q}`;

const num = (s: string | undefined): number => {
  const n = Number(s);
  return Number.isFinite(n) && n >= 0 ? Math.trunc(n) : 0;
};

/** Q0: the number of claims. An answer without the row is 0 rows read, never a guess. */
export function claimTotal(a: AskResult): number {
  return num(rowsOf(a)[0]?.["n"]);
}

export interface ScopeCount {
  /** the scope's seed id, sha256:<hex> */
  readonly scope: string;
  readonly n: number;
  /** the newest dct:created, as the cockpit wrote it (text); absent when no claim carries one */
  readonly last?: string;
}
/**
 * The scopes' names as the cockpit read them: each seed's label from the claims dataset's `sparql.claimGraphs`
 * ({label, seed, …}), seed id (sha256:<hex>) -> label. A seed listed twice keeps its first label; a cockpit that sends no
 * claimGraphs gives none (the view then names scopes from the configuration only).
 */
export function scopeNames(a: AskResult): Map<string, string> {
  const out = new Map<string, string>();
  const sp = (a as Record<string, unknown>)["sparql"] as { claimGraphs?: unknown } | undefined;
  if (!sp || !Array.isArray(sp.claimGraphs)) return out;
  for (const g of sp.claimGraphs as Array<Record<string, unknown>>) {
    const seed = typeof g["seed"] === "string" ? idOf(g["seed"]) : "";
    const label = typeof g["label"] === "string" ? g["label"] : "";
    if (/^sha256:[0-9a-f]{64}$/.test(seed) && label !== "" && !out.has(seed)) out.set(seed, label);
  }
  return out;
}

/** ADR-031: a branch's scopes are labelled branch/<b>, one per signing key; the views show them as one "branch <b>". */
export const BRANCH_PREFIX = "branch/";
/** The branch a scope label names (branch/<b> -> <b>), else undefined. */
export function branchOf(label: string | undefined): string | undefined {
  return label !== undefined && label.startsWith(BRANCH_PREFIX) && label.length > BRANCH_PREFIX.length ? label.slice(BRANCH_PREFIX.length) : undefined;
}
/** How a scope label reads in a view: branch/<b> as "branch <b>", any other label as it is. */
export const scopeLabelText = (label: string): string => {
  const b = branchOf(label);
  return b !== undefined ? `branch ${b}` : label;
};

/** Q1. A scope listed twice (two IRIs of one id) is added up. */
export function scopeCounts(a: AskResult): ScopeCount[] {
  const by = new Map<string, { n: number; last?: string }>();
  for (const r of rowsOf(a)) {
    const scope = idOf(r["scope"] ?? "");
    if (!scope) continue;
    const e = by.get(scope) ?? { n: 0 };
    e.n += num(r["n"]);
    const l = r["last"];
    if (l && (!e.last || l > e.last)) e.last = l;
    by.set(scope, e);
  }
  return [...by].map(([scope, e]) => ({ scope, n: e.n, ...(e.last ? { last: e.last } : {}) }));
}

/** Q2: claims per template (the template as the claim names it: an IRI, or a name). */
export function templateCounts(a: AskResult): Array<{ readonly template: string; readonly n: number }> {
  return rowsOf(a).filter((r) => r["t"]).map((r) => ({ template: r["t"] as string, n: num(r["n"]) }));
}

/** The key id in a signer IRI (https://kton.dev/agent/<key id>), else the text as given. */
export const keyIdOf = (signer: string): string => /^https:\/\/kton\.dev\/agent\/([0-9a-f]+)$/.exec(signer)?.[1] ?? signer;

export interface TemplateSigner {
  readonly template: string;
  readonly keyId: string;
  readonly n: number;
}
/** Q3, in the order the cockpit gave (most claims first). A claim counts under every key that verifies it. */
export function templateSigners(a: AskResult): TemplateSigner[] {
  return rowsOf(a).filter((r) => r["t"] && r["s"]).map((r) => ({ template: r["t"] as string, keyId: keyIdOf(r["s"] as string), n: num(r["n"]) }));
}

/** The top `k` keys of one template (spec §3: "signed or verified by", top 5). */
export function topSigners(all: readonly TemplateSigner[], template: string, k = 5): TemplateSigner[] {
  return all.filter((s) => s.template === template).sort((x, y) => y.n - x.n || x.keyId.localeCompare(y.keyId)).slice(0, k);
}

export interface TemplateScope {
  readonly template: string;
  readonly scope: string;
  readonly n: number;
}
/** Q4. */
export function templateScopes(a: AskResult): TemplateScope[] {
  return rowsOf(a).filter((r) => r["t"] && r["scope"]).map((r) => ({ template: r["t"] as string, scope: idOf(r["scope"] as string), n: num(r["n"]) }));
}

/** Q5: the key that seeded each scope. A scope with two seeds (two keys) keeps the first the cockpit listed. */
export function scopeOwners(a: AskResult): Map<string, string> {
  const out = new Map<string, string>();
  for (const r of rowsOf(a)) {
    const scope = idOf(r["scope"] ?? "");
    if (scope && r["signer"] && !out.has(scope)) out.set(scope, keyIdOf(r["signer"]));
  }
  return out;
}

export interface ScopeSigner {
  readonly scope: string;
  readonly keyId: string;
  /** the newest dct:created of the key's claims in the scope, as written; absent when none carries one */
  readonly last?: string;
}
/** Q7: who signed into each scope (a key that only joined a scope another key seeded too), with its last time. */
export function scopeSigners(a: AskResult): ScopeSigner[] {
  return rowsOf(a).filter((r) => r["scope"] && r["s"]).map((r) => ({ scope: idOf(r["scope"] as string), keyId: keyIdOf(r["s"] as string), ...(r["last"] ? { last: r["last"] } : {}) }));
}

/** Q6: predicates present, as the last segment of the IRI with the IRI kept. */
export function predicateCounts(a: AskResult): Array<{ readonly predicate: string; readonly kind: string; readonly n: number }> {
  return rowsOf(a).filter((r) => r["p"]).map((r) => ({ predicate: r["p"] as string, kind: kindOf(r["p"] as string), n: num(r["n"]) }));
}

/** Does a claim's template (an IRI or a name) name the listed template? By its name or the last segment of the IRI. */
export function isTemplate(claimTemplate: string, name: string): boolean {
  if (claimTemplate === name) return true;
  const base = name.includes("/") ? name.slice(name.lastIndexOf("/") + 1) : name;
  return kindOf(claimTemplate) === base;
}

export type { Row };
