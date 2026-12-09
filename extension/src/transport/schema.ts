// Shape checks for every JSON answer the shell parses (review check 5: the shell side of the
// schema tests; the cockpit side tests its own output). A wrong shape is a TransportError, never a
// silently half-read value.

import type { AskResult, DoctorReport, IdentityResult, PublishResult, SayBatchResult, SayResult } from "./port.js";
import { TransportError } from "./port.js";

function obj(v: unknown, what: string): Record<string, unknown> {
  if (typeof v !== "object" || v === null || Array.isArray(v)) throw new TransportError(`${what}: expected an object`, 0, "");
  return v as Record<string, unknown>;
}

function str(o: Record<string, unknown>, k: string, what: string, optional = false): void {
  const v = o[k];
  if (v === undefined && optional) return;
  if (typeof v !== "string") throw new TransportError(`${what}: field ${k} must be a string`, 0, "");
}

export function assertSayResult(v: unknown): SayResult {
  const o = obj(v, "say");
  str(o, "claimId", "say");
  if (!/^sha256:[0-9a-f]{64}$/.test(o["claimId"] as string)) throw new TransportError("say: claimId is not a sha256 id", 0, "");
  str(o, "confirmation", "say", true);
  str(o, "level", "say", true);
  if (o["pending"] !== undefined) {
    const pnd = obj(o["pending"], "say pending");
    str(pnd, "code", "say pending");
    str(pnd, "reason", "say pending", true);
  }
  return { confirmation: "", ...o } as unknown as SayResult;
}

/** `say --batch`'s answer: {claims: [say results in the order asked], pending?}; `n` claims were asked. */
export function assertSayBatchResult(v: unknown, n: number): SayBatchResult {
  const o = obj(v, "say batch");
  const claims = o["claims"];
  if (!Array.isArray(claims) || claims.length !== n) throw new TransportError(`say batch: ${n} claims were asked, the answer holds ${Array.isArray(claims) ? claims.length : "none"}`, 0, "");
  const out = claims.map(assertSayResult);
  const skipped = typeof o["skipped"] === "number" ? { skipped: o["skipped"] } : {};
  if (o["pending"] !== undefined) {
    const pnd = obj(o["pending"], "say batch pending");
    str(pnd, "code", "say batch pending");
    str(pnd, "reason", "say batch pending", true);
    return { claims: out, ...skipped, pending: o["pending"] as { code: string; reason: string } };
  }
  return { claims: out, ...skipped };
}

export function assertAskResult(v: unknown): AskResult {
  const o = obj(v, "ask");
  str(o, "query", "ask");
  str(o, "ref", "ask", true);
  str(o, "raw", "ask", true);
  if (o["results"] !== undefined) {
    const r = obj(o["results"], "ask results");
    const head = obj(r["head"], "ask results head");
    if (!Array.isArray(head["vars"])) throw new TransportError("ask results: head.vars must be a list", 0, "");
    const res = obj(r["results"], "ask results.results");
    if (!Array.isArray(res["bindings"])) throw new TransportError("ask results: bindings must be a list", 0, "");
  }
  // warnings (cockpit #405): kept as a list of strings; any other shape is dropped, never an error (it is advice)
  const { warnings, ...rest } = o;
  const w = Array.isArray(warnings) ? warnings.filter((x): x is string => typeof x === "string" && x !== "") : [];
  // a narrowed answer (kton-cockpit #386) names what it was narrowed to (`sparql.graphs`) and the claim graphs it read
  // (`sparql.claimGraphs`: {graph?, seed?, label?, unscoped?, claims}); a wrong shape is an error, never half-read
  const sp = o["sparql"];
  if (sp !== undefined && sp !== null && typeof sp === "object") {
    const s = sp as Record<string, unknown>;
    if (s["graphs"] !== undefined && (!Array.isArray(s["graphs"]) || s["graphs"].some((g) => typeof g !== "string"))) throw new TransportError("ask sparql.graphs must be a list of strings", 0, "");
    if (s["claimGraphs"] !== undefined) {
      if (!Array.isArray(s["claimGraphs"])) throw new TransportError("ask sparql.claimGraphs must be a list", 0, "");
      s["claimGraphs"].forEach((c, i) => {
        const cg = obj(c, `ask sparql.claimGraphs[${i}]`);
        for (const k of ["graph", "seed", "label"]) if (cg[k] !== undefined && typeof cg[k] !== "string") throw new TransportError(`ask sparql.claimGraphs[${i}].${k} must be a string`, 0, "");
      });
    }
  }
  return { ref: "", raw: "", ...rest, ...(w.length ? { warnings: w } : {}) } as unknown as AskResult;
}

const facts = (v: unknown, what: string): Array<{ fact: string; ok: boolean; why?: string }> =>
  (Array.isArray(v) ? v : []).map((f, i) => {
    const o = obj(f, `${what}[${i}]`);
    str(o, "fact", `${what}[${i}]`);
    if (typeof o["ok"] !== "boolean") throw new TransportError(`${what}[${i}]: ok must be a boolean`, 0, "");
    return { fact: o["fact"] as string, ok: o["ok"], ...(typeof o["why"] === "string" && o["why"] ? { why: o["why"] } : {}) };
  });

/** The identity verb's answer (cockpit #410): the fields the window reads, shape-checked; the rest is dropped. */
export function assertIdentityResult(v: unknown): IdentityResult {
  const o = obj(v, "identity");
  str(o, "name", "identity", true);
  if (typeof o["verified"] !== "boolean") throw new TransportError("identity: verified must be a boolean", 0, "");
  const keys = (Array.isArray(o["keys"]) ? o["keys"] : []).map((k, i) => {
    const x = obj(k, `identity keys[${i}]`);
    str(x, "role", `identity keys[${i}]`);
    if (typeof x["verified"] !== "boolean") throw new TransportError(`identity keys[${i}]: verified must be a boolean`, 0, "");
    const s = (n: string): string | undefined => (typeof x[n] === "string" && x[n] !== "" ? (x[n] as string) : undefined);
    return { role: x["role"] as string, tier: typeof x["tier"] === "string" ? x["tier"] : "", verified: x["verified"], facts: facts(x["facts"], `identity keys[${i}] facts`), ...(s("keyId") ? { keyId: s("keyId") as string } : {}), ...(s("name") ? { name: s("name") as string } : {}), ...(s("trustedAs") ? { trustedAs: s("trustedAs") as string } : {}) };
  });
  return { name: typeof o["name"] === "string" ? o["name"] : "", own: o["own"] === true, verified: o["verified"], tier: typeof o["tier"] === "string" ? o["tier"] : "", keys, facts: facts(o["facts"], "identity facts") };
}

export function assertPublishResult(v: unknown): PublishResult {
  const o = obj(v, "publish");
  str(o, "revision", "publish", true);
  str(o, "fotonId", "publish", true);
  return { revision: "", ...o } as unknown as PublishResult;
}

export function assertDoctorReport(v: unknown): DoctorReport {
  const o = obj(v, "doctor");
  if (typeof o["ready"] !== "boolean") throw new TransportError("doctor: ready must be a boolean", 0, "");
  if (!Array.isArray(o["steps"])) throw new TransportError("doctor: steps must be a list", 0, "");
  obj(o["fields"], "doctor fields");
  // the checkout's own repo state (cockpit SPEC §9.8): kept when it has the shape, left out otherwise (a cockpit before it, or an odd one)
  const r = o["repo"];
  const repo = typeof r === "object" && r !== null && typeof (r as Record<string, unknown>)["mode"] === "string" ? (r as Record<string, unknown>) : undefined;
  const { repo: _drop, refused: _ref, ...rest } = o;
  void _drop;
  void _ref;
  const rf = o["refused"];
  const refused = typeof rf === "object" && rf !== null && typeof (rf as Record<string, unknown>)["reason"] === "string" ? (rf as Record<string, unknown>) : undefined;
  const rtext = (k: string): { [x: string]: string } => (refused && typeof refused[k] === "string" && refused[k] !== "" ? { [k]: refused[k] as string } : {});
  // checkout "" is a detached HEAD: it is kept (the fields say it, never the text)
  const rcheckout = refused && typeof refused["checkout"] === "string" ? { checkout: refused["checkout"] as string } : {};
  const text = (k: string): { [x: string]: string } => (repo && typeof repo[k] === "string" && repo[k] !== "" ? { [k]: repo[k] as string } : {});
  return { ...rest, ...(refused ? { refused: { reason: refused["reason"] as string, ...rtext("code"), ...rtext("written"), ...rcheckout } } : {}), ...(repo ? { repo: { mode: repo["mode"] as string, branch: typeof repo["branch"] === "string" ? repo["branch"] : "", detached: repo["detached"] === true, ...text("remote"), ...text("head"), ...text("problem"), ...(repo["branchFrom"] === "written" || repo["branchFrom"] === "checkout" ? { branchFrom: repo["branchFrom"] } : {}) } } : {}) } as unknown as DoctorReport;
}

/**
 * workflow run and install: the shell reads no field of these answers (it shows them as they are), so
 * the check is that the answer is one JSON object; review-checks.test.ts holds that nothing reads more.
 */
export function assertObject(v: unknown, what: string): Readonly<Record<string, unknown>> {
  return obj(v, what);
}
