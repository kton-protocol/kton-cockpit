// The claims of one scope (spec: the scope's Open): newest first, in the rows block's tiers, with the chain state read
// from the cockpit's seal verdict (SPEC §9.6) as fields. Two questions bind the scope as a typed IRI (never spliced into
// the text); the seal is `ask {query: "scope"}`. The claim JSON an Open act shows is built here from what those answered:
// the claim's own node, read-only, only for claims this panel lists.
import type { AskResult } from "../transport/port.js";
import { idOf, kindOf, rowsOf } from "../ui/queries.js";
import { isTemplate, keyIdOf } from "./queries.js";

/** The claims of the scope bound as ?SCOPE: one row per claim, its signers, subjects and replace links joined. */
export const SCOPE_CLAIMS = String.raw`# The claims of one scope, newest first (the scope is bound as SCOPE).
PREFIX nk: <https://kton.dev/v/>
PREFIX dct: <http://purl.org/dc/terms/>
SELECT ?c ?t ?when (GROUP_CONCAT(DISTINCT STR(?s); separator=" ") AS ?signers) (GROUP_CONCAT(DISTINCT STR(?a); separator=" ") AS ?about) (GROUP_CONCAT(DISTINCT STR(?r); separator=" ") AS ?replaces) (GROUP_CONCAT(DISTINCT STR(?b); separator=" ") AS ?replacedBy)
WHERE { ?c a nk:Claim ; nk:scope ?SCOPE . FILTER NOT EXISTS { ?c nk:genesis true } OPTIONAL { ?c nk:template ?t } OPTIONAL { ?c dct:created ?when } OPTIONAL { ?c nk:signer ?s } OPTIONAL { ?c nk:about ?a } OPTIONAL { ?c nk:replaces ?r } OPTIONAL { ?c nk:replacedBy ?b } }
GROUP BY ?c ?t ?when ORDER BY DESC(?when) LIMIT 501`;

/** The fields of those claims: every predicate of a claim's node that is not one of the columns above. */
export const SCOPE_FIELDS = String.raw`# The fields of the claims of one scope (the scope is bound as SCOPE).
PREFIX nk: <https://kton.dev/v/>
PREFIX dct: <http://purl.org/dc/terms/>
PREFIX rdf: <http://www.w3.org/1999/02/22-rdf-syntax-ns#>
SELECT ?c ?p ?o WHERE { ?c nk:scope ?SCOPE ; ?p ?o . FILTER(?p NOT IN (rdf:type, nk:scope, nk:prev, nk:position, nk:signer, nk:template, nk:about, nk:replaces, nk:replacedBy, dct:created)) } LIMIT 20000`;

/** The newest claims read (one more than shown tells the panel that older ones exist). */
export const CLAIMS_READ = 500;
export const CLAIMS_STEP = 50;

export const claimIri = (hex: string): string => `https://kton.dev/o/${hex}`;
const HEX64 = /^[0-9a-f]{64}$/;

/** A scope as the view names it: 64 hex, with or without `sha256:`, else a label this window knows. undefined: it cannot be resolved. */
export function scopeHex(input: string, labels: ReadonlyMap<string, string>): string | undefined {
  const bare = input.replace(/^sha256:/, "");
  if (HEX64.test(bare)) return bare;
  for (const [id, label] of labels) if (label === input && HEX64.test(id.replace(/^sha256:/, ""))) return id.replace(/^sha256:/, "");
  return undefined;
}

export interface ScopeSeal {
  readonly complete: boolean;
  readonly heads: number;
  readonly chainLength: number;
  readonly gaps: number;
  readonly reason: string;
  readonly limit: string;
  readonly seedTier: string;
  readonly writers: ReadonlyArray<{ readonly keyid: string; readonly tier: string; readonly claims: number }>;
}

/** The seal verdict of a scope answer, read as fields (never from `raw`); undefined when the answer carries none. */
export function sealOf(a: AskResult): ScopeSeal | undefined {
  const s = a["seal"] as Record<string, unknown> | undefined;
  if (!s || typeof s !== "object") return undefined;
  const n = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) ? v : 0);
  const str = (v: unknown): string => (typeof v === "string" ? v : "");
  const writers = Array.isArray(s["writers"]) ? (s["writers"] as Array<Record<string, unknown>>).map((w) => ({ keyid: str(w["keyid"]), tier: str(w["tier"]), claims: n(w["claims"]) })) : [];
  return { complete: s["complete"] === true, heads: Array.isArray(s["heads"]) ? s["heads"].length : 0, chainLength: n(s["chainLength"]), gaps: n(s["gaps"]), reason: str(s["reason"]), limit: str(s["limit"]), seedTier: str(s["seedTier"]), writers };
}

const plural = (n: number, one: string, many = `${one}s`): string => `${n} ${n === 1 ? one : many}`;
const short = (id: string): string => id.replace(/^sha256:/, "").slice(0, 8);
/** A key's name as the cockpit gives it ("name (tier)") without its tier, which the views say where it matters; a key without a name is its 8 hex, a word like "(unverified)" as given. */
export const plainName = (name: string): string => name.replace(/ \([a-z-]+\)$/, "");
export const nameOf = (names: Readonly<Record<string, string>>, keyId: string): string => (names[keyId] !== undefined ? plainName(names[keyId] as string) : /^[0-9a-f]{9,}$/.test(keyId) ? short(keyId) : keyId);

/**
 * The chain state (SPEC §9.6): the answer in one line (whole or not), the rest (who wrote, what it cannot see) for a disclosure.
 * It names no number of claims and no heads (a head can be a claim of an untrusted key): the chain counts every claim signed into the scope, also those of keys this repository does not trust,
 * which the views leave out; what a reader cannot see is never counted or marked, so the only count is the list's own. For the same
 * reason the writers named are the keys with a trust tier (an untrusted key has none).
 */
export function chainNotice(seal: ScopeSeal, names: Readonly<Record<string, string>>): { readonly text: string; readonly more: string } {
  const text = seal.complete
    ? "Chain complete to the seed, no gap."
    : `Chain not whole${seal.gaps ? `, ${plural(seal.gaps, "gap")}` : ""}${seal.reason ? ` (${seal.reason})` : ""}.`;
  const seen = seal.writers.filter((w) => w.tier);
  const who = seen.length ? `Written by ${seen.map((w) => `${nameOf(names, w.keyid)} (${w.tier}) ×${w.claims}`).join(", ")}.` : "";
  return { text, more: [who, seal.limit].filter(Boolean).join(" ") };
}

/** A dateTime as the reader's local `YYYY-MM-DD HH:MM`; a value that is not a date is shown as given, none as "-". */
export function localMinutes(v: string | undefined): string {
  if (!v) return "-";
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return v;
  const p = (n: number): string => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** The date a row shows: `30.11. 12:32` in the reader's current year, `30.11.2025 12:32` before (the full minute is in its tooltip). */
export function shortMinutes(v: string | undefined, now: Date = new Date()): string {
  if (!v) return "-";
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return v;
  const p = (n: number): string => String(n).padStart(2, "0");
  return `${p(d.getDate())}.${p(d.getMonth() + 1)}.${d.getFullYear() === now.getFullYear() ? "" : d.getFullYear()} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

const MAX_FIELD = 300;
const fieldValue = (v: string): string => {
  const t = idOf(v);
  return t.length > MAX_FIELD ? `${t.slice(0, MAX_FIELD)}…` : t;
};
const list = (s: string | undefined): string[] => (s ?? "").split(/\s+/).filter(Boolean);
const idsOf = (s: string | undefined): string[] => list(s).map(idOf);
/** A claim id or subject as a short label: 8 hex for a claim node, else the last segment of the IRI. */
const labelOf = (iri: string): string => (/^https:\/\/kton\.dev\/o\/[0-9a-f]{64}$/.test(iri) ? short(idOf(iri)) : kindOf(iri) || iri);
/** The first of several, "+n" for the rest. */
const firstPlus = (xs: readonly string[]): string => (xs.length === 0 ? "" : xs.length === 1 ? (xs[0] as string) : `${xs[0]} +${xs.length - 1}`);

export interface ClaimRow extends Record<string, string> {}
export interface ScopeClaims {
  readonly vars: readonly string[];
  readonly rows: readonly ClaimRow[];
  /** the claim JSON an Open act shows, by claim hex */
  readonly json: ReadonlyMap<string, string>;
  /** older claims exist than the ones read */
  readonly capped: boolean;
}

/** The claims table, from the two answers; the template names are the ones the cockpit lists (an unlisted one shows its IRI's last segment). */
export function scopeClaims(claims: AskResult, fields: AskResult | undefined, o: { readonly names: Readonly<Record<string, string>>; readonly templates: readonly string[]; readonly scope: string }): ScopeClaims {
  const all = rowsOf(claims).filter((r) => r["c"]);
  const capped = all.length > CLAIMS_READ;
  const read = all.slice(0, CLAIMS_READ);
  const byClaim = new Map<string, Array<[string, string]>>();
  for (const r of fields ? rowsOf(fields) : []) {
    if (!r["c"] || !r["p"]) continue;
    const l = byClaim.get(r["c"]) ?? [];
    l.push([kindOf(r["p"]), fieldValue(r["o"] ?? "")]);
    byClaim.set(r["c"], l);
  }
  const json = new Map<string, string>();
  const rows = read.map((r) => {
    const id = idOf(r["c"] as string);
    const hex = id.replace(/^sha256:/, "");
    const signerNames = [...new Set(list(r["signers"]).map((s) => nameOf(o.names, keyIdOf(s))))].sort((a, b) => a.localeCompare(b));
    const subjects = list(r["about"]).map(labelOf);
    const template = r["t"] ? (o.templates.find((t) => isTemplate(r["t"] as string, t)) ?? kindOf(r["t"])) : "";
    const replaces = idsOf(r["replaces"]);
    const replacedBy = idsOf(r["replacedBy"]);
    const own = byClaim.get(r["c"] as string) ?? [];
    json.set(hex, `${JSON.stringify({ id, scope: o.scope, template: r["t"] ?? null, created: r["when"] ?? null, signers: list(r["signers"]).map(keyIdOf), about: list(r["about"]).map(idOf), replaces, replacedBy, fields: Object.fromEntries(own) }, null, 2)}\n`);
    const row: ClaimRow = {
      date: shortMinutes(r["when"]),
      dateTip: localMinutes(r["when"]),
      template,
      signer: firstPlus(signerNames),
      signerTip: signerNames.length ? `signed or verified by ${signerNames.join(", ")}` : "",
      about: firstPlus(subjects),
      aboutTip: list(r["about"]).map(idOf).join("\n"),
      claim: id,
      replaces: replaces.length === 1 ? (replaces[0] as string) : replaces.map(short).join(", "),
      replacedBy: replacedBy.length === 1 ? (replacedBy[0] as string) : replacedBy.map(short).join(", "),
      fields: own.map(([k, v]) => `${k}: ${v}`).join("\n"),
      target: `arch:claim/${hex}`,
      when: r["when"] ?? "",
    };
    return row;
  });
  return { vars: CLAIM_VARS, rows, json, capped };
}
const CLAIM_VARS = ["date", "dateTip", "template", "signer", "signerTip", "about", "aboutTip", "claim", "replaces", "replacedBy", "fields", "target", "when"] as const;

/** A branch's claims (ADR-031: one seed per signing key): the seeds' tables as one, newest first, at most CLAIMS_READ rows. */
export function mergeScopeClaims(parts: readonly ScopeClaims[]): ScopeClaims {
  const all = parts.flatMap((p) => p.rows).sort((a, b) => (b["when"] ?? "").localeCompare(a["when"] ?? ""));
  const json = new Map<string, string>();
  for (const p of parts) for (const [k, v] of p.json) json.set(k, v);
  return { vars: CLAIM_VARS, rows: all.slice(0, CLAIMS_READ), json, capped: all.length > CLAIMS_READ || parts.some((p) => p.capped) };
}

/**
 * A branch's chain state from its seeds' verdicts: complete when every chain is; the gaps and claims add up; heads is the
 * most any one chain has (a branch of two chains is not a fork; one chain with two heads is); the writers are listed once.
 * undefined when no seed gave a verdict.
 */
export function mergeSeals(seals: ReadonlyArray<ScopeSeal | undefined>): ScopeSeal | undefined {
  const have = seals.filter((x): x is ScopeSeal => x !== undefined);
  if (have.length === 0) return undefined;
  if (have.length === 1) return have[0];
  const writers = new Map<string, { keyid: string; tier: string; claims: number }>();
  for (const s of have) for (const w of s.writers) writers.set(w.keyid, { ...w, claims: (writers.get(w.keyid)?.claims ?? 0) + w.claims });
  const uniq = (xs: readonly string[]): string => [...new Set(xs.filter(Boolean))].join("; ");
  return {
    complete: have.every((s) => s.complete),
    heads: Math.max(...have.map((s) => s.heads)),
    chainLength: have.reduce((a, s) => a + s.chainLength, 0),
    gaps: have.reduce((a, s) => a + s.gaps, 0),
    reason: uniq(have.map((s) => s.reason)),
    limit: uniq(have.map((s) => s.limit)),
    seedTier: uniq(have.map((s) => s.seedTier)),
    writers: [...writers.values()],
  };
}
