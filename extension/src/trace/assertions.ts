// The assertions of a test run, shown on its trace (B5 step 4). Two files of the run, each read hash-checked against its claim:
//   - the assertions record: {test, file, assertions: [{index, site, text, matcher, negated, soft, at, outcome: "pass" | "fail", ...}]},
//     `at` the time the matcher was called (ISO);
//   - the mapping assertions-trace.json (version 1), written beside it after the trace was redacted: {version, test, assertions,
//     assertionsSha256, trace, traceSha256, wallTime, monotonicTime, toleranceMs, rule, map: [{index, site, traceMonotonic,
//     traceCall | "", traceStep | "", deltaMs | null}]}. traceCall names an expect call matched by file:line within toleranceMs.
// The mapping is used only when its version is 1 and its two hashes are the claimed assertions record's and trace's. Without it
// (older runs, or a mapping that does not match) a time is computed from the trace's own clock: monotonic = monotonicTime + (at -
// wallTime), good for the frame at t and a mark on the time strip, never for attaching an assertion to a call.
import type { Trace } from "./reader.js";

export interface Assertion {
  readonly index: number;
  readonly site: string;
  readonly text: string;
  readonly matcher: string;
  readonly soft: boolean;
  /** epoch ms of the matcher call */
  readonly at: number;
  readonly outcome: string;
}

export interface MappingEntry {
  readonly index: number;
  readonly traceMonotonic?: number;
  /** the trace's callId of the expect call, "" for a value expect */
  readonly traceCall: string;
}
export interface Mapping {
  readonly assertionsSha256: string;
  readonly traceSha256: string;
  readonly map: readonly MappingEntry[];
}

/** One assertion on the trace: where it is in time, and the call it belongs to when the mapping says so. */
export interface AssertionMark {
  readonly index: number;
  readonly text: string;
  readonly site: string;
  readonly outcome: string;
  /** the outcome is "fail" (only that fails) */
  readonly failed: boolean;
  /** the outcome is neither "pass" nor "fail": shown neutral, with the value in the tooltip */
  readonly unknown?: boolean;
  /** trace time in ms (monotonic) */
  readonly ms?: number;
  /** the call's 1-based index: only from a mapping that matches */
  readonly call?: number;
}
export interface AssertionMarks {
  readonly marks: readonly AssertionMark[];
  /** why marks are fewer than they could be: for the answer line's tooltip */
  readonly note?: string;
}

export const MISMATCH_NOTE = "Assertion marks not shown: the mapping doesn't match this trace";

const bare = (h: string): string => h.replace(/^sha256:/, "").toLowerCase();

export function parseAssertions(text: string): Assertion[] | string {
  let v: unknown;
  try {
    v = JSON.parse(text);
  } catch {
    return "the assertions record is not JSON";
  }
  const list = (v as { assertions?: unknown } | null)?.assertions;
  if (!Array.isArray(list)) return "the assertions record has no assertions";
  const out: Assertion[] = [];
  for (const raw of list) {
    const a = raw as Record<string, unknown>;
    const at = typeof a["at"] === "string" ? Date.parse(a["at"]) : NaN;
    if (typeof a["index"] !== "number" || typeof a["outcome"] !== "string") continue;
    out.push({
      index: a["index"],
      site: typeof a["site"] === "string" ? a["site"].slice(0, 300) : "",
      text: typeof a["text"] === "string" ? a["text"].slice(0, 400) : "",
      matcher: typeof a["matcher"] === "string" ? a["matcher"].slice(0, 100) : "",
      soft: a["soft"] === true,
      at,
      outcome: a["outcome"],
    });
  }
  return out;
}

export function parseMapping(text: string): Mapping | string {
  let v: unknown;
  try {
    v = JSON.parse(text);
  } catch {
    return "the mapping is not JSON";
  }
  const m = v as Record<string, unknown> | null;
  if (!m || m["version"] !== 1) return "the mapping is not version 1";
  if (typeof m["assertionsSha256"] !== "string" || typeof m["traceSha256"] !== "string" || !Array.isArray(m["map"])) return "the mapping lacks its hashes or its map";
  const map: MappingEntry[] = [];
  for (const raw of m["map"]) {
    const e = raw as Record<string, unknown>;
    if (typeof e["index"] !== "number") continue;
    map.push({ index: e["index"], ...(typeof e["traceMonotonic"] === "number" ? { traceMonotonic: e["traceMonotonic"] } : {}), traceCall: typeof e["traceCall"] === "string" ? e["traceCall"] : "" });
  }
  return { assertionsSha256: m["assertionsSha256"], traceSha256: m["traceSha256"], map };
}

/**
 * The marks of a run's assertions on its trace. `claimed` holds the sha256 the claims name for the assertions record and the trace.
 * Without a usable mapping, a mark has a time from the trace's clock and no call.
 */
export function assertionMarks(trace: Trace, assertions: readonly Assertion[], mapping: Mapping | string | undefined, claimed: { assertions: string; trace: string }): AssertionMarks {
  let usable: Mapping | undefined;
  let note: string | undefined;
  if (typeof mapping === "string") note = MISMATCH_NOTE;
  else if (mapping) {
    if (bare(mapping.assertionsSha256) === bare(claimed.assertions) && bare(mapping.traceSha256) === bare(claimed.trace)) usable = mapping;
    else note = MISMATCH_NOTE;
  }
  const byIndex = new Map((usable?.map ?? []).map((e) => [e.index, e]));
  const callOf = new Map(trace.calls.map((c) => [c.callId, c.index]));
  const clock = trace.wallTime !== undefined && trace.monotonicTime !== undefined ? (at: number): number | undefined => (Number.isNaN(at) ? undefined : trace.monotonicTime! + (at - trace.wallTime!)) : () => undefined;
  const marks = assertions.map((a): AssertionMark => {
    const e = byIndex.get(a.index);
    const ms = e?.traceMonotonic ?? clock(a.at);
    const call = e && e.traceCall ? callOf.get(e.traceCall) : undefined;
    return { index: a.index, text: a.text, site: a.site, outcome: a.outcome, failed: a.outcome === "fail", ...(a.outcome !== "pass" && a.outcome !== "fail" ? { unknown: true } : {}), ...(ms !== undefined ? { ms } : {}), ...(call !== undefined ? { call } : {}) };
  });
  return { marks, ...(note ? { note } : {}) };
}

/**
 * Where t starts: the first failing call, or the call of the first failing assertion (its mapped call; a value expect has none, so
 * the call that had started last by its time), whichever comes first; else the end.
 */
export function startWithMarks(trace: Pick<Trace, "calls" | "firstFailing">, marks: AssertionMarks | undefined): number {
  const candidates: number[] = [];
  if (trace.firstFailing !== undefined) candidates.push(trace.firstFailing);
  for (const m of marks?.marks ?? []) {
    if (!m.failed) continue;
    if (m.call !== undefined) candidates.push(m.call);
    else if (m.ms !== undefined) {
      const before = trace.calls.filter((c) => c.startMs <= (m.ms as number));
      if (before.length) candidates.push(before[before.length - 1]?.index as number);
    }
  }
  return candidates.length ? Math.min(...candidates) : trace.calls.length;
}

/**
 * The marks for a trace from the texts of the two files (undefined: not given, or its bytes did not hash to its claim). A mapping
 * that is given but unreadable or unusable is the mismatch note; without assertions there are no marks.
 */
export function assertionsOf(assertionsText: string | undefined, mappingText: string | undefined, mappingGiven: boolean, trace: Trace, claimed: { assertions?: { sha256: string }; sha256: string }): AssertionMarks | undefined {
  if (assertionsText === undefined) return claimed.assertions ? { marks: [], note: "Assertion marks not shown: the assertions record could not be read" } : undefined;
  const list = parseAssertions(assertionsText);
  if (typeof list === "string") return { marks: [], note: `Assertion marks not shown: ${list}` };
  const mapping = mappingText !== undefined ? parseMapping(mappingText) : mappingGiven ? "the mapping could not be read" : undefined;
  return assertionMarks(trace, list, mapping, { assertions: claimed.assertions?.sha256 ?? "", trace: claimed.sha256 });
}
