// The trace reader (B5): data only. A Playwright trace archive's `trace.trace` is read as JSON lines into the calls the test
// made (method, selector, start, end, error) and the clock of its context-options line. Snapshots (DOM), screencast frames and
// every other event are skipped, not kept; nothing here renders HTML or fetches an address named in a trace. The archive's
// bytes are used only after they hash to the sha256 of the run-artifact claim (readArtifact), and the parse is cached by it.
import { readArtifact, type ArtifactTarget } from "../ui/artifacts.js";
import { listZip, readEntry } from "./zip.js";

/** What the shell says for a trace that was removed before it was recorded (the run folder holds `trace.zip.REMOVED`). */
export const REMOVED_TEXT = "Trace removed: it held a secret that couldn't be cleaned";

/** At most this much of trace.trace is read (a real trace of 52 calls with 3000 snapshots is about 7 MB). */
export const MAX_TRACE_BYTES = 128 * 1024 * 1024;

const TRACE_NAME = /(^|\/)trace[^/]*\.zip$/i;
const REMOVED_NAME = /(^|\/)trace[^/]*\.zip\.REMOVED$/i;

export const isTrace = (t: Pick<ArtifactTarget, "name">): boolean => TRACE_NAME.test(t.name);
export const isRemovedTrace = (t: Pick<ArtifactTarget, "name">): boolean => REMOVED_NAME.test(t.name);

export interface TraceCall {
  /** 1-based, in the order the calls started */
  readonly index: number;
  readonly callId: string;
  readonly method: string;
  /** what a row says: the method, or `expect <matcher>` */
  readonly label: string;
  readonly selector?: string;
  /** trace time, in ms (the trace's monotonic clock) */
  readonly startMs: number;
  readonly endMs?: number;
  readonly durationMs?: number;
  /** the first line of the call's error */
  readonly error?: string;
}

export interface Trace {
  readonly sha256: string;
  /** the context-options line's clocks: monotonic = monotonicTime + (wall - wallTime) */
  readonly wallTime?: number;
  readonly monotonicTime?: number;
  readonly calls: readonly TraceCall[];
  /** first start to last end, in ms */
  readonly durationMs: number;
  /** the index of the first call with an error */
  readonly firstFailing?: number;
}

const str = (v: unknown, max: number): string | undefined => (typeof v === "string" && v !== "" ? v.slice(0, max) : undefined);
const num = (v: unknown): number | undefined => (typeof v === "number" && Number.isFinite(v) ? v : undefined);

function labelOf(method: string, title: string | undefined, params: Record<string, unknown>): string {
  if (method !== "expect") return method;
  const m = /Expect "([^"]+)"/.exec(title ?? "");
  const matcher = m?.[1] ?? str(params["expression"], 80);
  return matcher ? `expect ${matcher}` : "expect";
}

/** The calls of a trace.trace text. A line that is not JSON, or an event of another kind, is skipped. */
export function parseTraceLines(text: string): Omit<Trace, "sha256"> {
  let wallTime: number | undefined;
  let monotonicTime: number | undefined;
  const byId = new Map<string, { -readonly [K in keyof TraceCall]: TraceCall[K] }>();
  const order: Array<{ -readonly [K in keyof TraceCall]: TraceCall[K] }> = [];
  for (const line of text.split("\n")) {
    if (line === "" || line.length > 4_000_000) continue;
    // only these three kinds are parsed (the line's type comes first, after a version at most): the big snapshot lines are never decoded
    const kind = /^\{(?:"version":\d+,)?"type":"(context-options|before|after)"/.exec(line)?.[1];
    if (!kind) continue;
    let e: Record<string, unknown>;
    try {
      e = JSON.parse(line) as Record<string, unknown>;
    } catch {
      continue;
    }
    if (kind === "context-options") {
      wallTime = num(e["wallTime"]);
      monotonicTime = num(e["monotonicTime"]);
    } else if (kind === "before") {
      const callId = str(e["callId"], 200);
      const method = str(e["method"], 100);
      const startMs = num(e["startTime"]);
      if (!callId || !method || startMs === undefined) continue;
      const params = typeof e["params"] === "object" && e["params"] !== null ? (e["params"] as Record<string, unknown>) : {};
      const selector = str(params["selector"], 300);
      const c = { index: order.length + 1, callId, method, label: labelOf(method, str(e["title"], 200), params), ...(selector ? { selector } : {}), startMs };
      byId.set(callId, c);
      order.push(c);
    } else {
      const c = byId.get(str(e["callId"], 200) ?? "");
      if (!c) continue;
      const endMs = num(e["endTime"]);
      if (endMs !== undefined) {
        c.endMs = endMs;
        c.durationMs = Math.max(0, endMs - c.startMs);
      }
      const err = e["error"];
      const msg = typeof err === "string" ? err : typeof err === "object" && err !== null ? str((err as Record<string, unknown>)["message"], 4000) : undefined;
      if (msg !== undefined || err !== undefined) c.error = (msg ?? "failed").split("\n").find((l) => l.trim() !== "")?.trim().slice(0, 400) ?? "failed";
    }
  }
  const first = order[0]?.startMs ?? 0;
  const last = order.reduce((m, c) => Math.max(m, c.endMs ?? c.startMs), first);
  const failing = order.find((c) => c.error !== undefined)?.index;
  return { ...(wallTime !== undefined ? { wallTime } : {}), ...(monotonicTime !== undefined ? { monotonicTime } : {}), calls: order, durationMs: last - first, ...(failing !== undefined ? { firstFailing: failing } : {}) };
}

/** The calls of a trace archive's bytes, or why it cannot be read. */
export function parseTraceZip(bytes: Buffer, sha256: string): Trace | { why: string } {
  const entries = listZip(bytes);
  if (typeof entries === "string") return { why: entries };
  const e = entries.find((x) => x.name === "trace.trace");
  if (!e) return { why: "the archive has no trace.trace" };
  const data = readEntry(bytes, e, MAX_TRACE_BYTES);
  if (typeof data === "string") return { why: data };
  return { sha256, ...parseTraceLines(data.toString("utf8")) };
}

export type ReadBytes = (root: string, t: ArtifactTarget) => ReturnType<typeof readArtifact>;

/** Reads traces from the artifacts root; the parse of a verified archive is kept by its sha256 (a few at a time). */
export class TraceReader {
  private readonly cache = new Map<string, Trace>();
  constructor(
    private readonly readBytes: ReadBytes = readArtifact,
    private readonly keep = 8,
  ) {}
  async read(root: string, t: ArtifactTarget): Promise<{ trace: Trace } | { why: string }> {
    if (isRemovedTrace(t)) return { why: REMOVED_TEXT };
    if (!isTrace(t)) return { why: `${t.name} is not a trace archive` };
    const hit = this.cache.get(t.sha256);
    if (hit) {
      this.cache.delete(t.sha256);
      this.cache.set(t.sha256, hit);
      return { trace: hit };
    }
    const r = await this.readBytes(root, t);
    if (!("bytes" in r)) return r;
    const parsed = parseTraceZip(r.bytes, t.sha256);
    if ("why" in parsed) return { why: `${t.run}/${t.name}: ${parsed.why}` };
    this.cache.set(t.sha256, parsed);
    while (this.cache.size > this.keep) this.cache.delete(this.cache.keys().next().value as string);
    return { trace: parsed };
  }
}
