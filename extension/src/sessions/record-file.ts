// The window's records of the terminals it started (attach terminals, conversation tabs), kept in a JSON file and written
// synchronously at the moment they change (a temp file renamed over it): an extension host that exits abruptly (a browser tab
// closed: it ends a few milliseconds after the client goes) keeps what it recorded. One file per window folder, under the
// extension's own storage folder (never a registry).
import { mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { createHash, randomBytes } from "node:crypto";
import { join } from "node:path";

/** The file of a window folder's records of one kind under `dir`. */
export function recordPath(dir: string, folder: string, kind: string): string {
  return join(dir, `${kind}-${createHash("sha256").update(folder).digest("hex").slice(0, 16)}.json`);
}

/** Records kept in a file: read on each get (another activation may have written it), written synchronously on each set. */
export function fileRecords<T extends object>(path: () => string | undefined, log?: (line: string) => void): { get(): T; set(v: T): void } {
  return {
    get: (): T => {
      const p = path();
      if (!p) return {} as T;
      try {
        const v = JSON.parse(readFileSync(p, "utf8")) as unknown;
        return v && typeof v === "object" && !Array.isArray(v) ? (v as T) : ({} as T);
      } catch {
        return {} as T;
      }
    },
    set: (v: T): void => {
      const p = path();
      if (!p) return;
      try {
        mkdirSync(join(p, ".."), { recursive: true });
        const tmp = `${p}.${randomBytes(4).toString("hex")}.tmp`;
        writeFileSync(tmp, JSON.stringify(v));
        renameSync(tmp, p);
      } catch (e) {
        log?.(`session records: ${p} not written: ${e instanceof Error ? e.message : String(e)}`);
      }
    },
  };
}
