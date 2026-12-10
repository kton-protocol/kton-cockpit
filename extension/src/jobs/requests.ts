// Request jobs (JOB-MONITOR-PLAN.md PR 4): the claims of every request template, and the answers to them, read through the cockpit as signed claims the window can
// read (the visibility rule: a claim the person cannot read is not in any answer, so it is never counted or shown). Pure: the queries and the join.
import type { MirrorPackage } from "../packages/model.js";
import type { RequestRow } from "./tree.js";

const NS = "PREFIX nk: <https://kton.dev/v/>\nPREFIX dct: <http://purl.org/dc/terms/>\n";
const IRI = /^https?:\/\/[^\s<>"{}|\\^`]+$/;
const CLAIM = /^https:\/\/kton\.dev\/o\/([0-9a-f]{64})$/;

type Obj = Record<string, unknown>;
const obj = (v: unknown): Obj | undefined => (v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : undefined);
const str = (v: unknown): string | undefined => (typeof v === "string" && v ? v : undefined);

export interface RequestPredicates {
  /** the predicates of the templates another template answers, and of those that carry the optional field `origin` */
  readonly requests: readonly string[];
  /** the predicates of the templates that answer another */
  readonly answers: readonly string[];
}

/** The predicates to read: from every loaded package's templates (`answers:` in any package, the optional string field `origin`). A predicate that is no IRI is left out. */
export function requestPredicates(packages: Readonly<Record<string, MirrorPackage>>): RequestPredicates {
  const all = Object.values(packages).flatMap((p) => Object.entries(p.templates).map(([name, t]) => ({ name, decl: t.decl })));
  const answered = new Set(all.map((t) => str(t.decl["answers"])).filter((x): x is string => !!x));
  const requests = new Set<string>();
  const answers = new Set<string>();
  for (const t of all) {
    const pred = str(t.decl["predicate"]);
    if (!pred || !IRI.test(pred)) continue;
    if (str(t.decl["answers"])) answers.add(pred);
    if (answered.has(t.name) || obj(t.decl["fields"])?.["origin"] !== undefined) requests.add(pred);
  }
  return { requests: [...requests].sort(), answers: [...answers].sort() };
}

const values = (preds: readonly string[]): string => preds.map((p) => `<${p}>`).join(" ");

/** The request claims: one row per claim and scope, with its creation time and its `origin` field (a field called origin, in any package's vocabulary). */
export const requestsQuery = (preds: readonly string[]): string => `${NS}SELECT ?c ?when ?origin WHERE {
  VALUES ?pred { ${values(preds)} }
  ?c a nk:Claim ; nk:predicate ?pred .
  OPTIONAL { ?c dct:created ?when }
  OPTIONAL { ?c ?op ?origin . FILTER(STRENDS(STR(?op), "/origin")) }
} LIMIT 1000`;

/** The links that say which claim an answer answers: `nk:about` (its subject) and a field called `answers`. Any other claim it points at (a cited request, what it replaces, evidence) says nothing about what it answers. */
const ANSWERS_LINK = 'FILTER(?ap = nk:about || STRENDS(STR(?ap), "/answers"))';
const isAnswersLink = (ap: string): boolean => ap === "https://kton.dev/v/about" || ap.endsWith("/answers");

/** The answer claims: each with the claim it answers (the link `?ap`: `about` or an `answers` field) and its outcome field. */
export const answersQuery = (preds: readonly string[]): string => `${NS}SELECT ?a ?when ?r ?ap ?out WHERE {
  VALUES ?pred { ${values(preds)} }
  ?a a nk:Claim ; nk:predicate ?pred .
  ?a ?ap ?r . ${ANSWERS_LINK} FILTER(STRSTARTS(STR(?r), "https://kton.dev/o/"))
  OPTIONAL { ?a dct:created ?when }
  OPTIONAL { ?a ?op ?out . FILTER(STRENDS(STR(?op), "/outcome")) }
} LIMIT 1000`;

export type Binding = Readonly<Record<string, string>>;

const idOf = (iri: string): string | undefined => {
  const m = CLAIM.exec(iri);
  return m ? `sha256:${m[1]}` : undefined;
};
const time = (s: string | undefined): number => (s ? Date.parse(s) || 0 : 0);

/**
 * The request jobs from the two answers. A request is a claim of a request template; it is answered by an answer claim that points at it (the newest one), and
 * declined when that answer's outcome says so. An answer that points at no request in the first answer is dropped: nothing the person cannot read is shown.
 * A request's `origin` is kept as the claim's field says it; the tree parses it and ignores what is no JSON object.
 */
export function joinRequests(requestRows: readonly Binding[], answerRows: readonly Binding[]): RequestRow[] {
  const byId = new Map<string, { claim: string; at?: string; origin?: string }>();
  for (const r of requestRows) {
    const claim = idOf(r["c"] ?? "");
    if (!claim) continue;
    const was = byId.get(claim);
    byId.set(claim, { claim, ...((was?.at ?? r["when"]) ? { at: (was?.at ?? r["when"]) as string } : {}), ...((was?.origin ?? (r["origin"] || undefined)) ? { origin: (was?.origin ?? r["origin"]) as string } : {}) });
  }
  const newest = new Map<string, { claim: string; outcome?: string; at: number }>();
  for (const a of answerRows) {
    const request = idOf(a["r"] ?? "");
    const claim = idOf(a["a"] ?? "");
    // only the link that says what is answered counts (the query selects only those; a row without its link, or with another, is not an answer to this request)
    if (!request || !claim || !byId.has(request) || !isAnswersLink(a["ap"] ?? "")) continue;
    const at = time(a["when"]);
    const was = newest.get(request);
    if (was && was.at >= at) continue;
    newest.set(request, { claim, ...(a["out"] ? { outcome: a["out"] } : {}), at });
  }
  return [...byId.values()].map((r) => {
    const a = newest.get(r.claim);
    const declined = !!a?.outcome && /^declin/i.test(a.outcome.trim());
    return { claim: r.claim, ...(r.at ? { at: r.at } : {}), ...(r.origin !== undefined ? { origin: r.origin } : {}), ...(a ? { answered: { claim: a.claim, ...(a.outcome ? { outcome: a.outcome } : {}) } } : {}), ...(declined ? { declined: true } : {}) };
  });
}
