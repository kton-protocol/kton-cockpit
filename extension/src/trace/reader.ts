// The trace reader (B5): data only. A Playwright trace archive's `trace.trace` is read as JSON lines into the calls the test
// made (method, selector, start, end, error) and the clock of its context-options line. Snapshots (DOM), screencast frames and
// every other event are skipped, not kept; nothing here renders HTML or fetches an address named in a trace. The archive's
// bytes are used only after they hash to the sha256 of the run-artifact claim (readArtifact), and the parse is cached by it.
import { readArtifact, type ArtifactTarget } from "../ui/artifacts.js";
import { listZip, readEntry, type ZipEntry } from "./zip.js";
import { elementTable, selectorFromInput, type ElementTable } from "./element.js";
import { SnapshotStore } from "./snapshot.js";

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

/** One screencast frame: when it was taken (trace time, ms) and the name of its jpeg under resources/. */
export interface TraceFrame {
  readonly timestamp: number;
  readonly resource: string;
}

/** A frame counts for t when it was taken at or after t, and within this many ms. */
export const FRAME_WINDOW_MS = 500;
/** One frame's jpeg is read up to this many bytes. */
export const MAX_FRAME_BYTES = 4 * 1024 * 1024;
const MAX_FRAMES = 20_000;

export interface Trace {
  readonly sha256: string;
  /** the context-options line's clocks: monotonic = monotonicTime + (wall - wallTime) */
  readonly wallTime?: number;
  readonly monotonicTime?: number;
  readonly calls: readonly TraceCall[];
  /** the screencast frames in time order (names only: the jpegs are read when one is shown) */
  readonly frames: readonly TraceFrame[];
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
  const frames: TraceFrame[] = [];
  const order: Array<{ -readonly [K in keyof TraceCall]: TraceCall[K] }> = [];
  for (const line of text.split("\n")) {
    if (line === "" || line.length > 4_000_000) continue;
    // only these four kinds are parsed (the line's type comes first, after a version at most): the big snapshot lines are never decoded
    const kind = /^\{(?:"version":\d+,)?"type":"(context-options|before|after|screencast-frame)"/.exec(line)?.[1];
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
    } else if (kind === "screencast-frame") {
      const ts = num(e["timestamp"]);
      const resource = str(e["sha1"], 200);
      if (ts !== undefined && resource && frames.length < MAX_FRAMES) frames.push({ timestamp: ts, resource });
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
  frames.sort((a, b) => a.timestamp - b.timestamp);
  return { ...(wallTime !== undefined ? { wallTime } : {}), ...(monotonicTime !== undefined ? { monotonicTime } : {}), calls: order, frames, durationMs: last - first, ...(failing !== undefined ? { firstFailing: failing } : {}) };
}

/** The first frame taken at or after `ms` and within FRAME_WINDOW_MS of it; undefined when there is none. */
export function frameAt(frames: readonly TraceFrame[], ms: number): TraceFrame | undefined {
  const f = frames.find((x) => x.timestamp >= ms);
  return f && f.timestamp - ms <= FRAME_WINDOW_MS ? f : undefined;
}

/** Whether the bytes start as a JPEG (SOI and a marker). */
export const isJpeg = (b: Uint8Array): boolean => b.length > 4 && b[0] === 0xff && b[1] === 0xd8 && b[2] === 0xff;

/** What one call's frame is: a data URL of a jpeg, or why there is none (muted text). */
export type FrameReply = { readonly src: string } | { readonly none: string };

/** `3.2 s`: a trace time shown from the first call's start. */
const secs = (ms: number): string => `${(Math.max(0, ms) / 1000).toFixed(1)} s`;

/** A verified archive: its parse, and the means to read one frame's jpeg when it is shown (never all up front). */
export class TraceSource {
  constructor(
    readonly trace: Trace,
    private readonly bytes: Buffer,
    private readonly entries: readonly ZipEntry[],
  ) {}
  private store: SnapshotStore | undefined;
  private readonly followed = new Map<string, ElementTable>();
  /** The snapshots as data, read once when an element is first followed (the markup is walked as arrays, never rendered). */
  private snapshots(): SnapshotStore | string {
    if (this.store) return this.store;
    const e = this.entries.find((x) => x.name === "trace.trace");
    const data = e ? readEntry(this.bytes, e, MAX_TRACE_BYTES) : "the archive has no trace.trace";
    if (typeof data === "string") return data;
    const store = new SnapshotStore();
    for (const line of data.toString("utf8").split("\n")) {
      if (!line.startsWith('{"type":"frame-snapshot"')) continue;
      try {
        const sn = (JSON.parse(line) as { snapshot?: Record<string, unknown> }).snapshot;
        if (sn && typeof sn["frameId"] === "string" && typeof sn["snapshotName"] === "string" && typeof sn["timestamp"] === "number") {
          store.add({ frame: sn["frameId"], name: sn["snapshotName"], ...(typeof sn["callId"] === "string" ? { callId: sn["callId"] } : {}), timestamp: sn["timestamp"], html: sn["html"] as never });
        }
      } catch {
        /* a line that is not JSON is skipped */
      }
    }
    this.store = store;
    return store;
  }
  /** One element across the snapshots: the table of its states, or why this selector cannot be followed here. Field text may be "role name". */
  follow(input: string): { table: ElementTable } | { error: string } {
    const selector = selectorFromInput(input);
    if (!selector) return { error: "Type a selector, or a role and a name" };
    const hit = this.followed.get(selector);
    if (hit) return { table: hit };
    const store = this.snapshots();
    if (typeof store === "string") return { error: store };
    if (store.size === 0) return { error: "This trace has no snapshots" };
    const hits = store.follow(selector);
    if ("unsupported" in hits) return { error: `Can't follow this selector here: ${selector} (${hits.unsupported})` };
    const table = elementTable(selector, hits, this.trace.calls, this.trace.calls[0]?.startMs ?? 0);
    this.followed.set(selector, table);
    if (this.followed.size > 20) this.followed.delete(this.followed.keys().next().value as string);
    return { table };
  }
  /** The trace time of a call, from the start of the first call. */
  timeOf(index: number): number | undefined {
    const c = this.trace.calls[index - 1];
    return c ? c.startMs - (this.trace.calls[0]?.startMs ?? 0) : undefined;
  }
  /** The frame at the start of call `index`: only that jpeg is read, and only if it is a JPEG. */
  frame(index: number): FrameReply {
    const c = this.trace.calls[index - 1];
    if (!c) return { none: "No such call" };
    const at = secs(c.startMs - (this.trace.calls[0]?.startMs ?? 0));
    const f = frameAt(this.trace.frames, c.startMs);
    if (!f) return { none: `No frame within 0.5 s of ${at}` };
    const e = this.entries.find((x) => x.name === `resources/${f.resource}`);
    if (!e) return { none: `No frame within 0.5 s of ${at}` };
    const data = readEntry(this.bytes, e, MAX_FRAME_BYTES);
    if (typeof data === "string") return { none: `The frame at ${at} cannot be read` };
    if (!isJpeg(data)) return { none: `The frame at ${at} is not a JPEG: not shown` };
    return { src: `data:image/jpeg;base64,${data.toString("base64")}` };
  }
}

/** The calls of a trace archive's bytes, or why it cannot be read. */
export function parseTraceZip(bytes: Buffer, sha256: string): TraceSource | { why: string } {
  const entries = listZip(bytes);
  if (typeof entries === "string") return { why: entries };
  const e = entries.find((x) => x.name === "trace.trace");
  if (!e) return { why: "the archive has no trace.trace" };
  const data = readEntry(bytes, e, MAX_TRACE_BYTES);
  if (typeof data === "string") return { why: data };
  return new TraceSource({ sha256, ...parseTraceLines(data.toString("utf8")) }, bytes, entries);
}

export type ReadBytes = (root: string, t: ArtifactTarget) => ReturnType<typeof readArtifact>;

/** Reads traces from the artifacts root; a verified archive and its parse are kept by its sha256 (a few at a time). */
export class TraceReader {
  private readonly cache = new Map<string, TraceSource>();
  constructor(
    private readonly readBytes: ReadBytes = readArtifact,
    private readonly keep = 4,
  ) {}
  async read(root: string, t: ArtifactTarget): Promise<{ trace: Trace; source: TraceSource } | { why: string }> {
    if (isRemovedTrace(t)) return { why: REMOVED_TEXT };
    if (!isTrace(t)) return { why: `${t.name} is not a trace archive` };
    const hit = this.cache.get(t.sha256);
    if (hit) {
      this.cache.delete(t.sha256);
      this.cache.set(t.sha256, hit);
      return { trace: hit.trace, source: hit };
    }
    const r = await this.readBytes(root, t);
    if (!("bytes" in r)) return r;
    const parsed = parseTraceZip(r.bytes, t.sha256);
    if ("why" in parsed) return { why: `${t.run}/${t.name}: ${parsed.why}` };
    this.cache.set(t.sha256, parsed);
    while (this.cache.size > this.keep) this.cache.delete(this.cache.keys().next().value as string);
    return { trace: parsed.trace, source: parsed };
  }
}
