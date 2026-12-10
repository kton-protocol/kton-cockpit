// Request jobs (JOB-MONITOR-PLAN.md PR 4): the claims of every request template, and the answers to them, read through the cockpit as signed claims the window can
// read (the visibility rule: a claim the person cannot read is not in any answer, so it is never counted or shown). Pure: the queries and the join.
import type { MirrorPackage } from "../packages/model.js";
import type { RequestRow } from "./tree.js";

const NS = "PREFIX nk: <https://kton.dev/v/>\nPREFIX dct: <http://purl.org/dc/terms/>\nPREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>\n";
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
  /** the predicates of the templates that declare a field `started` and answer nothing: a claim of one, about a request, says the request runs since `started` */
  readonly started: readonly string[];
}

/** The predicates to read: from every loaded package's templates (`answers:` in any package, the optional string field `origin`). A predicate that is no IRI is left out. */
export function requestPredicates(packages: Readonly<Record<string, MirrorPackage>>): RequestPredicates {
  const all = Object.values(packages).flatMap((p) => Object.entries(p.templates).map(([name, t]) => ({ name, decl: t.decl })));
  const answered = new Set(all.map((t) => str(t.decl["answers"])).filter((x): x is string => !!x));
  const requests = new Set<string>();
  const answers = new Set<string>();
  const started = new Set<string>();
  for (const t of all) {
    const pred = str(t.decl["predicate"]);
    if (!pred || !IRI.test(pred)) continue;
    if (str(t.decl["answers"])) answers.add(pred);
    // a request template (answered by another, or with the field origin) is never a started claim, whatever fields it has: a request about another request must not mark it running
    const isRequest = answered.has(t.name) || obj(t.decl["fields"])?.["origin"] !== undefined;
    if (!str(t.decl["answers"]) && !isRequest && obj(t.decl["fields"])?.["started"] !== undefined) started.add(pred);
    if (isRequest) requests.add(pred);
  }
  return { requests: [...requests].sort(), answers: [...answers].sort(), started: [...started].sort() };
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

/** The claims that say a request started: about a claim (`nk:about`), with a field `started`, its signer's label and an optional field `run`. */
export const startedQuery = (preds: readonly string[]): string => `${NS}SELECT ?s ?when ?r ?started ?by ?run WHERE {
  VALUES ?pred { ${values(preds)} }
  ?s a nk:Claim ; nk:predicate ?pred ; nk:about ?r .
  FILTER(STRSTARTS(STR(?r), "https://kton.dev/o/"))
  ?s ?sp ?started . FILTER(STRENDS(STR(?sp), "/started"))
  OPTIONAL { ?s dct:created ?when }
  OPTIONAL { ?s nk:signer ?sg . OPTIONAL { ?sg rdfs:label ?by } }
  OPTIONAL { ?s ?rp ?run . FILTER(STRENDS(STR(?rp), "/run")) }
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
export function joinRequests(requestRows: readonly Binding[], answerRows: readonly Binding[], startedRows: readonly Binding[] = []): RequestRow[] {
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
  // the started claims about a request that is read here: the newest counts (by `started`, else when it was said), the others are earlier
  const startedBy = new Map<string, Array<{ claim: string; at: number; started?: string; by?: string; run?: string }>>();
  for (const x of startedRows) {
    const request = idOf(x["r"] ?? "");
    const claim = idOf(x["s"] ?? "");
    if (!request || !claim || !byId.has(request)) continue;
    const list = startedBy.get(request) ?? [];
    if (list.some((y) => y.claim === claim)) continue;
    list.push({ claim, at: time(x["started"]) || time(x["when"]), ...(x["started"] ? { started: x["started"] } : {}), ...(x["by"] ? { by: x["by"] } : {}), ...(x["run"] ? { run: x["run"] } : {}) });
    startedBy.set(request, list);
  }
  return [...byId.values()].map((r) => {
    const a = newest.get(r.claim);
    const st = [...(startedBy.get(r.claim) ?? [])].sort((x, y) => y.at - x.at)[0];
    const earlier = (startedBy.get(r.claim)?.length ?? 1) - 1;
    const declined = !!a?.outcome && /^declin/i.test(a.outcome.trim());
    return { claim: r.claim, ...(r.at ? { at: r.at } : {}), ...(r.origin !== undefined ? { origin: r.origin } : {}), ...(a ? { answered: { claim: a.claim, ...(a.outcome ? { outcome: a.outcome } : {}) } } : {}), ...(declined ? { declined: true } : {}), ...(st ? { started: { claim: st.claim, ...(st.started ? { at: st.started } : {}), ...(st.by ? { by: st.by } : {}), ...(st.run ? { run: st.run } : {}), earlier } } : {}) };
  });
}
