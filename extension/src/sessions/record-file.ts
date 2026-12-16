// The records of the terminals a window started (attach terminals, conversation tabs), kept in JSON files and written
// synchronously at the moment they change (a temp file renamed over it): an extension host that exits abruptly (a browser tab
// closed: it ends a few milliseconds after the client goes) keeps what it recorded. One file per kind, window folder and
// activation, under the extension's own storage folder (never a registry): a window writes only its own file, so two windows
// on one folder never overwrite each other's records. At a start every file of the folder is read; a window changes another
// activation's file only to drop a record (its process is gone, it adopted it into its own file, or it ended what a closed window
// left), and only when that window is closed or silent: a live window's file is never rewritten by another (a write it makes in
// between would be lost), it drops its own gone records on its heartbeat. Each activation rewrites its file at least every
// HEARTBEAT_MS with `alive` (also with no records), and a window that goes writes `closing`: a file whose `alive` is older than
// STALE_MS, or that says closing, is a closed window's. What a closing window left is ended only once its closing write is older
// than RECONNECT_WAIT_MS (the reload that follows may still adopt it). A closed window's file is deleted once it holds no records.
import { mkdirSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { createHash, randomBytes } from "node:crypto";
import { join } from "node:path";
import { RECONNECT_WAIT_MS } from "./reconnect.js";

/** The short hash naming a window folder's files. */
export function folderKey(folder: string): string {
  return createHash("sha256").update(folder).digest("hex").slice(0, 16);
}

/** An activation's file of one kind of a folder's records under `dir`. */
export function recordPath(dir: string, folder: string, kind: string, activation: string): string {
  return join(dir, `${kind}-${folderKey(folder)}-${activation}.json`);
}

/** How often an activation rewrites its file at least (its heartbeat). */
export const HEARTBEAT_MS = 10_000;
/** A file whose heartbeat is older than this is a closed window's. */
export const STALE_MS = 30_000;

/** A record another activation (`from`) left in its own file, with that file's heartbeat. */
export interface EarlierRecord<V> {
  readonly from: string;
  readonly key: string;
  readonly value: V;
  /** the file's last heartbeat (ISO time); undefined in a file written before heartbeats */
  readonly alive?: string | undefined;
  /** the window said it closes */
  readonly closing?: boolean;
}

/** Whether the activation that wrote a record is gone: it said it closes, or its heartbeat is older than STALE_MS (or missing). */
export function windowGone(e: { alive?: string | undefined; closing?: boolean }, now: number, staleMs = STALE_MS): boolean {
  if (e.closing) return true;
  const t = e.alive ? Date.parse(e.alive) : NaN;
  return !Number.isFinite(t) || now - t > staleMs;
}

/**
 * Whether what the activation that wrote a record left may be ended: its heartbeat is older than STALE_MS (or missing), or it said
 * it closes and that closing write is older than `adoptMs` (RECONNECT_WAIT_MS: a reload's new window may still adopt it until then).
 */
export function windowLeft(e: { alive?: string | undefined; closing?: boolean }, now: number, staleMs = STALE_MS, adoptMs = RECONNECT_WAIT_MS): boolean {
  if (!e.closing) return windowGone(e, now, staleMs);
  const t = e.alive ? Date.parse(e.alive) : NaN;
  return !Number.isFinite(t) || now - t > adoptMs;
}

/** Records of one activation, with the other activations' records of the same folder and kind. */
export interface ActivationRecords<V> {
  /** this activation's records (its own file) */
  get(): Record<string, V>;
  /** write this activation's records at once, with a fresh heartbeat */
  set(v: Record<string, V>): void;
  /** the heartbeat: the own file again with `alive` now (written also with no records), without the records `keep` says are gone */
  beat(keep?: (key: string, value: V) => boolean): void;
  /** the window goes: the own file with `closing` (synchronous) */
  close(): void;
  /** every other activation's records of this folder and kind, with each file's heartbeat */
  earlier(): Array<EarlierRecord<V>>;
  /**
   * drop one record from another activation's file, only from a closed or silent window's (windowGone): a live window's file is
   * left as it is (false); a closed window's file that is empty then is deleted
   */
  dropEarlier(from: string, key: string): boolean;
  /** delete the other activations' files that are a closed window's and hold no records */
  pruneClosed(): void;
}

interface RecordFile<V> {
  alive?: string;
  closing?: boolean;
  records: Record<string, V>;
}

/** A records map for the events log: each key with its pid. */
function describe(v: object): string {
  const e = Object.entries(v as Record<string, { pid?: unknown }>);
  return e.length ? e.map(([k, r]) => `${k}=${String(r?.pid ?? "?")}`).join(", ") : "(no records)";
}

function readFile<V>(p: string): RecordFile<V> | undefined {
  let v: unknown;
  try {
    v = JSON.parse(readFileSync(p, "utf8")) as unknown;
  } catch {
    return undefined;
  }
  if (!v || typeof v !== "object" || Array.isArray(v)) return { records: {} };
  const o = v as Record<string, unknown>;
  // a file written before heartbeats is its records alone
  if (!("records" in o)) return { records: o as Record<string, V> };
  const records = o["records"] && typeof o["records"] === "object" && !Array.isArray(o["records"]) ? (o["records"] as Record<string, V>) : {};
  return { records, ...(typeof o["alive"] === "string" ? { alive: o["alive"] } : {}), ...(o["closing"] === true ? { closing: true } : {}) };
}

function writeFile(p: string, f: RecordFile<unknown>, log?: (line: string) => void): boolean {
  try {
    mkdirSync(join(p, ".."), { recursive: true });
    const tmp = `${p}.${randomBytes(4).toString("hex")}.tmp`;
    writeFileSync(tmp, JSON.stringify(f));
    renameSync(tmp, p);
    return true;
  } catch (e) {
    log?.(`session records: ${p} not written: ${e instanceof Error ? e.message : String(e)}`);
    return false;
  }
}

/**
 * The records of `kind` for the window folder `folder()` (undefined: none) under `dir()`, for activation `activation`. Every
 * read goes to the files (another activation may have written them); every write is done when it returns.
 */
export function activationRecords<V>(dir: () => string | undefined, folder: () => string | undefined, kind: string, activation: string, log?: (line: string) => void, trace?: (line: string) => void, now: () => number = Date.now): ActivationRecords<V> {
  const where = (): { d: string; f: string } | undefined => {
    const d = dir();
    const f = folder();
    return d && f ? { d, f } : undefined;
  };
  const own = (): string | undefined => {
    const w = where();
    return w ? recordPath(w.d, w.f, kind, activation) : undefined;
  };
  const others = (): Array<{ from: string; path: string; file: RecordFile<V> }> => {
    const w = where();
    if (!w) return [];
    const prefix = `${kind}-${folderKey(w.f)}-`;
    let names: string[];
    try {
      names = readdirSync(w.d);
    } catch {
      return [];
    }
    const out: Array<{ from: string; path: string; file: RecordFile<V> }> = [];
    for (const n of names.sort()) {
      if (!n.startsWith(prefix) || !n.endsWith(".json")) continue;
      const from = n.slice(prefix.length, -".json".length);
      if (from === activation || from === "" || from.includes(".")) continue;
      const file = readFile<V>(join(w.d, n));
      if (file) out.push({ from, path: join(w.d, n), file });
    }
    return out;
  };
  const write = (records: Record<string, V>, closing: boolean, why: string): void => {
    const p = own();
    if (!p) return trace?.(`records ${kind}: not written (no window folder)`);
    if (writeFile(p, { alive: new Date(now()).toISOString(), ...(closing ? { closing: true } : {}), records }, log)) trace?.(`records ${kind}: ${why} ${p}: ${describe(records)}`);
  };
  const getOwn = (): Record<string, V> => {
    const p = own();
    return p ? (readFile<V>(p)?.records ?? {}) : {};
  };
  return {
    get: getOwn,
    set: (v) => write(v, false, "written"),
    // the heartbeat is not traced line by line (every 10 s): only its writes that fail are logged
    beat: (keep) => {
      const p = own();
      if (!p) return;
      const all = getOwn();
      const records = keep ? Object.fromEntries(Object.entries(all).filter(([k, v]) => keep(k, v))) : all;
      const gone = Object.keys(all).filter((k) => !(k in records));
      if (writeFile(p, { alive: new Date(now()).toISOString(), records }, log) && gone.length) trace?.(`records ${kind}: heartbeat dropped own gone ${gone.join(", ")}: ${describe(records)}`);
    },
    close: () => write(getOwn(), true, "closing"),
    earlier: () => {
      const out: Array<EarlierRecord<V>> = [];
      for (const o of others()) {
        trace?.(`records ${kind}: read ${o.path.slice(o.path.lastIndexOf("/") + 1)}: alive ${o.file.alive ?? "never"}${o.file.closing ? ", closing" : ""}: ${describe(o.file.records)}`);
        for (const [key, value] of Object.entries(o.file.records)) out.push({ from: o.from, key, value, alive: o.file.alive, ...(o.file.closing ? { closing: true } : {}) });
      }
      trace?.(`records ${kind}: ${out.length} from earlier activations in ${dir() ?? "?"}`);
      return out;
    },
    dropEarlier: (from, key) => {
      const w = where();
      if (!w || from === activation) return false;
      const p = recordPath(w.d, w.f, kind, from);
      const f = readFile<V>(p);
      if (!f || !(key in f.records)) return false;
      // a live window may write its file at any time: a read-modify-write here would lose that write. It drops its own.
      if (!windowGone(f, now())) {
        trace?.(`records ${kind}: ${key} left in ${p}: a live window's file (it drops its own gone records)`);
        return false;
      }
      delete f.records[key];
      if (Object.keys(f.records).length === 0 && windowGone(f, now())) {
        rmSync(p, { force: true });
        trace?.(`records ${kind}: dropped ${key}; ${p} deleted (a closed window's, empty)`);
        return true;
      }
      // the closed window's heartbeat and closing flag stay as they were
      if (!writeFile(p, f, log)) return false;
      trace?.(`records ${kind}: dropped ${key} from ${p}: ${describe(f.records)}`);
      return true;
    },
    pruneClosed: () => {
      for (const o of others()) {
        if (Object.keys(o.file.records).length || !windowGone(o.file, now())) continue;
        rmSync(o.path, { force: true });
        trace?.(`records ${kind}: ${o.path} deleted (a closed window's, empty)`);
      }
    },
  };
}
