// A plain diagnostic log of the session terminals' records and close path, appended synchronously to a file (the output
// channel is delivered to the window later, and a host that exits a few milliseconds after a tab closes loses its last lines).
// Capped near EVENTS_MAX_BYTES: past it the file keeps its newer half (from a line start).
import { appendFileSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname } from "node:path";

export const EVENTS_MAX_BYTES = 200 * 1024;

/** A line appender to `path()` (none: nothing is written); never throws. `now` stamps each line. */
export function eventsLog(path: () => string | undefined, now: () => Date = () => new Date(), max = EVENTS_MAX_BYTES): (line: string) => void {
  return (line) => {
    const p = path();
    if (!p) return;
    try {
      mkdirSync(dirname(p), { recursive: true });
      let size = 0;
      try {
        size = statSync(p).size;
      } catch {
        size = 0;
      }
      if (size > max) {
        const text = readFileSync(p, "utf8");
        const half = text.slice(Math.floor(text.length / 2));
        const nl = half.indexOf("\n");
        writeFileSync(p, nl >= 0 ? half.slice(nl + 1) : "");
      }
      appendFileSync(p, `${now().toISOString()} pid ${process.pid} ${line}\n`);
    } catch {
      // a diagnostic log that cannot be written is no failure of the window
    }
  };
}
