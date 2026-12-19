// Host sources: a package names a source (id, format, columns, when to read); the window's own config
// (.kton/local/host.json "sources") says which command line it reads. The package never names a command.
// Nothing a source reads is recorded or signed. This module is pure (no VS Code): the readers, the read policy, and
// the answer in the shapes a frame and a tree take. The VS Code parts are in host-actions-vscode.ts.
import { HOST_CONFIG_PATH, SESSION_ROW_KEYS, SESSION_SOURCE, type CaptureResult, type HostCommand, type HostConfig } from "./host-actions.js";

export const ROWS_TIMEOUT_MS = 60_000;
export const TEXT_TIMEOUT_MS = 300_000;
export const MIN_INTERVAL_S = 10;
export type ReadWhen = "open" | "focus" | "afterAct" | "refresh" | { readonly interval: number };
export const DEFAULT_READS: readonly ReadWhen[] = ["open", "focus", "afterAct", "refresh"];

/** A source as the plan names it (uses[].host) or ui list gives it (hostSources[]). */
export interface SourceRef {
  readonly package: string;
  readonly id: string;
  readonly format: "rows" | "text";
  readonly columns?: readonly string[];
  readonly read?: readonly ReadWhen[];
}

export type SourceAnswer =
  | { readonly ok: true; readonly format: "rows"; readonly columns: readonly string[]; readonly rows: ReadonlyArray<Readonly<Record<string, string>>> }
  | { readonly ok: true; readonly format: "text"; readonly text: string }
  /** `unmapped`: the window config does not map it: not offered, never a failure row */
  | { readonly ok: false; readonly why: string; readonly unmapped?: true };

export const keyOf = (r: Pick<SourceRef, "package" | "id">): string => `${r.package}/${r.id}`;

/** The reasons of the read policy as a tidy list: only known words, intervals of at least MIN_INTERVAL_S. */
export function readsOf(r: Pick<SourceRef, "read">): readonly ReadWhen[] {
  const out: ReadWhen[] = [];
  for (const w of r.read && r.read.length ? r.read : DEFAULT_READS) {
    if (w === "open" || w === "focus" || w === "afterAct" || w === "refresh") out.push(w);
    else if (typeof w === "object" && w !== null && typeof w.interval === "number" && w.interval >= MIN_INTERVAL_S) out.push({ interval: w.interval });
  }
  return out;
}
const has = (r: SourceRef, k: "open" | "focus" | "afterAct" | "refresh"): boolean => readsOf(r).includes(k);
const intervalOf = (r: SourceRef): number | undefined => {
  const w = readsOf(r).find((x): x is { interval: number } => typeof x === "object");
  return w?.interval;
};

const cell = (v: unknown): string => (v === undefined || v === null ? "" : typeof v === "string" ? v : typeof v === "object" ? JSON.stringify(v) : String(v));

/**
 * stdout of a rows source: a JSON array of objects, or {rows: [...]}; only the declared columns, a missing one is "". `keep`: keys
 * kept besides them, only when a row has them (a missing one stays missing): what the shell reads of a row the package doesn't show.
 */
export function parseRows(stdout: string, columns: readonly string[], keep: readonly string[] = []): { rows: Array<Record<string, string>> } | { why: string } {
  let j: unknown;
  try {
    j = JSON.parse(stdout);
  } catch {
    return { why: "the output is not JSON" };
  }
  const list = Array.isArray(j) ? j : j && typeof j === "object" && Array.isArray((j as { rows?: unknown }).rows) ? (j as { rows: unknown[] }).rows : undefined;
  if (!list) return { why: "the output is not a JSON array of objects (or {rows: [...]})" };
  const rows: Array<Record<string, string>> = [];
  for (const o of list) {
    if (typeof o !== "object" || o === null || Array.isArray(o)) return { why: "the output has a row that is not an object" };
    const r = o as Record<string, unknown>;
    const extra = keep.filter((k) => !columns.includes(k) && r[k] !== undefined && r[k] !== null);
    rows.push(Object.fromEntries([...columns, ...extra].map((c) => [c, cell(r[c])])));
  }
  return { rows };
}

/** The answer as the frame gets a query's rows (SPARQL JSON); text as {text}. A failure is the one row, never counted. */
export function frameAnswer(ref: SourceRef, a: SourceAnswer): Record<string, unknown> {
  // not mapped: not offered (the frame's plan marks the use omitted); the answer is empty, never a failure row
  if (!a.ok && a.unmapped) return ref.format === "text" ? { text: "" } : { head: { vars: [...(ref.columns ?? [])] }, results: { bindings: [] } };
  if (a.ok && a.format === "text") return { text: a.text };
  if (!a.ok && ref.format === "text") return { text: `${ref.id} could not be read: ${a.why}`, failed: true };
  const columns = a.ok && a.format === "rows" ? a.columns : ref.columns?.length ? ref.columns : ["text"];
  const rows = a.ok && a.format === "rows" ? a.rows : [{ [columns[0] as string]: `${ref.id} could not be read: ${(a as { why: string }).why}` }];
  return {
    head: { vars: [...columns] },
    results: { bindings: rows.map((r) => Object.fromEntries(columns.map((c) => [c, { type: "literal", value: r[c] ?? "" }]))) },
    ...(a.ok ? {} : { failed: true }),
  };
}

export interface Clock {
  setTimeout(fn: () => void, ms: number): unknown;
  clearTimeout(h: unknown): void;
}
export const realClock: Clock = { setTimeout: (fn, ms) => setTimeout(fn, ms), clearTimeout: (h) => clearTimeout(h as ReturnType<typeof setTimeout>) };

/** One place that watches a source: a view panel or a tree. */
export interface SourceWatcher {
  /** the source's answer changed (read again, and different) */
  changed(): void;
}
export interface Watch {
  /** the watcher is shown or not; shown again after a read it missed reads now */
  visible(v: boolean): void;
  dispose(): void;
}

interface Entry {
  ref: SourceRef;
  last?: SourceAnswer;
  running: Promise<SourceAnswer> | undefined;
  next: Promise<SourceAnswer> | undefined;
  watchers: Set<{ w: SourceWatcher; shown: boolean }>;
  /** a read that was due while nobody looked: done when somebody does */
  dirty: boolean;
  timer: unknown;
}

export interface HostSourcesDeps {
  config(): HostConfig;
  capture(cmd: HostCommand, timeoutMs: number): Promise<CaptureResult>;
  clock?: Clock;
  log?(line: string): void;
  /** the built-in source over several repositories (host.json "reviewsWaiting"): set by the area that has the queries and the sources */
  reviewsWaiting?(spec: import("./reviews-waiting.js").ReviewsWaitingSpec, ref: SourceRef): Promise<SourceAnswer>;
}

/**
 * The window's host sources. One read per source at a time; a read asked while one runs is folded into ONE follow-up
 * read. Reads happen on the occasions the package declares (open, focus, afterAct, refresh, interval while shown).
 */
export class HostSources {
  private readonly entries = new Map<string, Entry>();
  private readonly clock: Clock;
  constructor(private readonly deps: HostSourcesDeps) {
    this.clock = deps.clock ?? realClock;
  }

  private entry(ref: SourceRef): Entry {
    const k = keyOf(ref);
    let e = this.entries.get(k);
    if (!e) this.entries.set(k, (e = { ref, watchers: new Set(), dirty: false, timer: undefined, running: undefined, next: undefined }));
    else e.ref = ref;
    return e;
  }

  /** Is the source mapped in the window's config. */
  mapped(ref: Pick<SourceRef, "package" | "id">): boolean {
    const c = this.deps.config();
    return c.sources?.has(keyOf(ref)) === true || c.reviewsWaiting?.has(keyOf(ref)) === true;
  }

  /** The area that can read the reviews and the repositories says how a "reviewsWaiting" source is read. */
  setReviewsWaiting(fn: NonNullable<HostSourcesDeps["reviewsWaiting"]>): void {
    this.deps.reviewsWaiting = fn;
  }

  private async exec(e: Entry): Promise<SourceAnswer> {
    const ref = e.ref;
    const mapped = this.deps.config().sources?.get(keyOf(ref));
    const builtin = this.deps.config().reviewsWaiting?.get(keyOf(ref));
    let a: SourceAnswer;
    if (!mapped && builtin) {
      a = this.deps.reviewsWaiting
        ? await this.deps.reviewsWaiting(builtin, ref).catch((err: unknown): SourceAnswer => ({ ok: false, why: err instanceof Error ? err.message : String(err) }))
        : { ok: false, why: "this host cannot read repositories" };
    } else if (!mapped) a = { ok: false, why: `not mapped in ${HOST_CONFIG_PATH}`, unmapped: true };
    else {
      // a source line has no holes: it runs as mapped
      const cmd: HostCommand = { argv: mapped.argv, env: mapped.env, ...(mapped.cwd !== undefined ? { cwd: mapped.cwd } : {}) };
      const r = await this.deps.capture(cmd, ref.format === "text" ? TEXT_TIMEOUT_MS : ROWS_TIMEOUT_MS).catch((err: unknown): CaptureResult => ({ ok: false, line: err instanceof Error ? err.message : String(err) }));
      if (!r.ok) a = { ok: false, why: r.line };
      else if (ref.format === "text") a = { ok: true, format: "text", text: r.stdout };
      else {
        const columns = ref.columns ?? [];
        // the session list: the shell reads the module's status and kept wakes beside the package's columns (the frame still gets the declared ones)
        const p = parseRows(r.stdout, columns, keyOf(ref) === SESSION_SOURCE ? SESSION_ROW_KEYS : []);
        a = "why" in p ? { ok: false, why: p.why } : { ok: true, format: "rows", columns, rows: p.rows };
      }
    }
    if (!a.ok && !a.unmapped) this.deps.log?.(`host source ${keyOf(ref)} could not be read: ${a.why}`);
    const was = e.last;
    e.last = a;
    e.dirty = false;
    if (JSON.stringify(was) !== JSON.stringify(a)) for (const x of [...e.watchers]) x.w.changed();
    return a;
  }

  /** Read now (or once more right after the read that runs): the answer of the read this call asked for. */
  read(ref: SourceRef): Promise<SourceAnswer> {
    const e = this.entry(ref);
    const start = (): Promise<SourceAnswer> => {
      const p: Promise<SourceAnswer> = this.exec(e).finally(() => {
        if (e.running === p) e.running = undefined;
      });
      e.running = p;
      return p;
    };
    if (!e.running) return start();
    if (!e.next) {
      const prev = e.running;
      e.next = prev.then(() => undefined).then(() => {
        e.next = undefined;
        return start();
      });
    }
    return e.next;
  }

  /** What a view is served: the last answer, or the first read (open). A read due while nobody looked is made now. */
  answer(ref: SourceRef): Promise<SourceAnswer> {
    const e = this.entry(ref);
    if (e.last && !e.dirty) return Promise.resolve(e.last);
    return this.read(ref);
  }

  /** The last answer, without reading. */
  last(ref: Pick<SourceRef, "package" | "id">): SourceAnswer | undefined {
    return this.entries.get(keyOf(ref))?.last;
  }

  /** Somebody shows this source. `shown` false: it is there but not seen (a hidden view). */
  watch(ref: SourceRef, w: SourceWatcher, shown = true): Watch {
    const e = this.entry(ref);
    const me = { w, shown: false };
    e.watchers.add(me);
    const set = (v: boolean) => {
      const was = me.shown;
      me.shown = v;
      if (v && !was) {
        // first shown (open), or shown again after a read that was due meanwhile (focus of a view)
        if (!e.last) void this.read(e.ref);
        else if (e.dirty || has(e.ref, "focus")) void this.read(e.ref);
      }
      this.plan(e);
    };
    set(shown);
    return {
      visible: set,
      dispose: () => {
        e.watchers.delete(me);
        this.plan(e);
      },
    };
  }

  private seen(e: Entry): boolean {
    for (const x of e.watchers) if (x.shown) return true;
    return false;
  }

  /** The interval timer: only while a watcher is shown. */
  private plan(e: Entry): void {
    const every = intervalOf(e.ref);
    if (e.timer !== undefined && (every === undefined || !this.seen(e))) {
      this.clock.clearTimeout(e.timer);
      e.timer = undefined;
    }
    if (e.timer === undefined && every !== undefined && this.seen(e)) {
      const tick = () => {
        e.timer = undefined;
        if (!this.seen(e)) return;
        void this.read(e.ref);
        e.timer = this.clock.setTimeout(tick, every * 1000);
      };
      e.timer = this.clock.setTimeout(tick, every * 1000);
    }
  }

  /**
   * An occasion: the window gained focus, the Refresh command, or a host act of `pkg` ended. A source whose policy
   * has it is read now when somebody sees it, else marked to be read when somebody does.
   */
  trigger(kind: "focus" | "refresh" | "afterAct", pkg?: string): void {
    for (const e of this.entries.values()) {
      if (e.watchers.size === 0 || !has(e.ref, kind)) continue;
      if (kind === "afterAct" && e.ref.package !== pkg) continue;
      if (this.seen(e)) void this.read(e.ref);
      else e.dirty = true;
    }
  }

  /** The window config changed: every watched source is read again (a line may be mapped, or gone, now). */
  reconfigured(): void {
    for (const e of this.entries.values()) {
      if (e.watchers.size === 0) continue;
      if (this.seen(e)) void this.read(e.ref);
      else e.dirty = true;
    }
  }

  /** Refresh of one source (a tree's refresh button): read now whatever its policy says (the button is the policy). */
  refresh(ref: SourceRef): Promise<SourceAnswer> {
    return this.read(ref);
  }

  dispose(): void {
    for (const e of this.entries.values()) if (e.timer !== undefined) this.clock.clearTimeout(e.timer);
    this.entries.clear();
  }
}
