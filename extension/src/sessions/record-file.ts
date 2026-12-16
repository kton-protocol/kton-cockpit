// The records of the terminals a window started (attach terminals, conversation tabs), kept in JSON files and written
// synchronously at the moment they change (a temp file renamed over it): an extension host that exits abruptly (a browser tab
// closed: it ends a few milliseconds after the client goes) keeps what it recorded. One file per kind, window folder and
// activation, under the extension's own storage folder (never a registry): a window writes only its own file, so two windows
// on one folder never overwrite each other's records. At a start every file of the folder is read; a window changes another
// activation's file only to drop a record (its process is gone, or the window adopted it into its own file). An empty file is
// deleted.
import { mkdirSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { createHash, randomBytes } from "node:crypto";
import { join } from "node:path";

/** The short hash naming a window folder's files. */
export function folderKey(folder: string): string {
  return createHash("sha256").update(folder).digest("hex").slice(0, 16);
}

/** An activation's file of one kind of a folder's records under `dir`. */
export function recordPath(dir: string, folder: string, kind: string, activation: string): string {
  return join(dir, `${kind}-${folderKey(folder)}-${activation}.json`);
}

/** A record another activation (`from`) left in its own file. */
export interface EarlierRecord<V> {
  readonly from: string;
  readonly key: string;
  readonly value: V;
}

/** Records of one activation, with the other activations' records of the same folder and kind. */
export interface ActivationRecords<V> {
  /** this activation's records (its own file) */
  get(): Record<string, V>;
  /** write this activation's records at once; none: the file is deleted */
  set(v: Record<string, V>): void;
  /** every other activation's records of this folder and kind */
  earlier(): Array<EarlierRecord<V>>;
  /** drop one record from another activation's file (deleted when it is empty then) */
  dropEarlier(from: string, key: string): void;
}

/** A records map for the events log: each key with its pid. */
function describe(v: object): string {
  const e = Object.entries(v as Record<string, { pid?: unknown }>);
  return e.length ? e.map(([k, r]) => `${k}=${String(r?.pid ?? "?")}`).join(", ") : "(none: file deleted)";
}

function readRecords<V>(p: string): Record<string, V> {
  try {
    const v = JSON.parse(readFileSync(p, "utf8")) as unknown;
    return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, V>) : {};
  } catch {
    return {};
  }
}

function writeRecords(p: string, v: object, log?: (line: string) => void): void {
  try {
    if (Object.keys(v).length === 0) {
      rmSync(p, { force: true });
      return;
    }
    mkdirSync(join(p, ".."), { recursive: true });
    const tmp = `${p}.${randomBytes(4).toString("hex")}.tmp`;
    writeFileSync(tmp, JSON.stringify(v));
    renameSync(tmp, p);
  } catch (e) {
    log?.(`session records: ${p} not written: ${e instanceof Error ? e.message : String(e)}`);
  }
}

/**
 * The records of `kind` for the window folder `folder()` (undefined: none) under `dir()`, for activation `activation`. Every
 * read goes to the files (another activation may have written them); every write is done when it returns.
 */
export function activationRecords<V>(dir: () => string | undefined, folder: () => string | undefined, kind: string, activation: string, log?: (line: string) => void, trace?: (line: string) => void): ActivationRecords<V> {
  const where = (): { d: string; f: string } | undefined => {
    const d = dir();
    const f = folder();
    return d && f ? { d, f } : undefined;
  };
  const own = (): string | undefined => {
    const w = where();
    return w ? recordPath(w.d, w.f, kind, activation) : undefined;
  };
  return {
    get: () => {
      const p = own();
      return p ? readRecords<V>(p) : {};
    },
    set: (v) => {
      const p = own();
      if (!p) return trace?.(`records ${kind}: not written (no window folder)`);
      writeRecords(p, v, log);
      trace?.(`records ${kind}: written ${p}: ${describe(v)}`);
    },
    earlier: () => {
      const w = where();
      if (!w) return [];
      const prefix = `${kind}-${folderKey(w.f)}-`;
      let names: string[];
      try {
        names = readdirSync(w.d);
      } catch {
        return [];
      }
      const out: Array<EarlierRecord<V>> = [];
      for (const n of names.sort()) {
        if (!n.startsWith(prefix) || !n.endsWith(".json")) continue;
        const from = n.slice(prefix.length, -".json".length);
        if (from === activation || from === "" || from.includes(".")) continue;
        const rs = readRecords<V>(join(w.d, n));
        trace?.(`records ${kind}: read ${n}: ${describe(rs)}`);
        for (const [key, value] of Object.entries(rs)) out.push({ from, key, value });
      }
      trace?.(`records ${kind}: ${out.length} from earlier activations in ${w.d}`);
      return out;
    },
    dropEarlier: (from, key) => {
      const w = where();
      if (!w || from === activation) return;
      const p = recordPath(w.d, w.f, kind, from);
      const all = readRecords<V>(p);
      if (!(key in all)) return;
      delete all[key];
      writeRecords(p, all, log);
      trace?.(`records ${kind}: dropped ${key} from ${p}: ${describe(all)}`);
    },
  };
}
