// What windows of one person tell each other about conversations, as small files beside the chat hand-offs (chat-handoff.ts):
// - a window over SSH that does not answer its extension process says so there while that lasts (AwayMark), so a window opened anew
//   can say of a conversation that its window lost the connection, and end it when the person asks for it here;
// - before a window ends or hands back a conversation it claims that (claimEnd): a window that was cut off runs on and watches the
//   same conversation, and a second release would end the take of whoever opened the session since.
import { mkdirSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { HandoffFiles } from "./chat-handoff.js";

/** A mark not written again for this long says nothing any more (a window that does not answer writes it every 30 s). */
export const AWAY_FRESH_MS = 90_000;
/** Marks and claims older than this are deleted at a window's start. */
export const MARKS_KEPT_MS = 24 * 3600_000;

const awayName = (pid: number): string => `window-${pid}.away.json`;

/** This window's own mark: written at each question it did not answer, gone with the first answer. `start`: its process' start time. */
export class AwayMark {
  private written = false;
  constructor(
    private readonly files: HandoffFiles,
    private readonly pid: number,
    private readonly start: string | undefined,
    private readonly now: () => number = Date.now,
  ) {}
  tell(present: boolean): void {
    // a process that cannot be told from a later one with its number leaves no mark
    if (this.start === undefined) return;
    if (!present) {
      this.files.write(awayName(this.pid), JSON.stringify({ v: 1, start: this.start, at: this.now() }));
      this.written = true;
    } else if (this.written) {
      this.files.remove(awayName(this.pid));
      this.written = false;
    }
  }
}

/** Whether the window that runs process `pid` (the window's own process is one of its parents) says it lost its connection. */
export function windowAway(files: HandoffFiles, pid: number, procs: { parent(pid: number): number | undefined; start(pid: number): string | undefined }, now: number): boolean {
  const seen = new Set<number>();
  for (let p = procs.parent(pid); p !== undefined && p > 1 && !seen.has(p); p = procs.parent(p)) {
    seen.add(p);
    const text = files.read(awayName(p));
    if (text === undefined) continue;
    try {
      const m = JSON.parse(text) as { v?: unknown; start?: unknown; at?: unknown } | null;
      if (m?.v === 1 && typeof m.at === "number" && Math.abs(now - m.at) <= AWAY_FRESH_MS && m.start === procs.start(p)) return true;
    } catch {
      // not readable: no mark
    }
  }
  return false;
}

/** Claim the end of the conversation process `pid` (started at `start`): true for the first window that asks, false for every other. */
export function claimEnd(root: string, pid: number, start: string | undefined): boolean {
  if (start === undefined) return true;
  try {
    mkdirSync(root, { recursive: true });
    writeFileSync(join(root, `ended-${pid}-${start}.json`), "{}", { flag: "wx" });
    return true;
  } catch (e) {
    // a folder that cannot be written claims nothing: the session is handed back, twice rather than never
    return (e as { code?: unknown }).code !== "EEXIST";
  }
}

/** Delete the marks and claims nobody reads any more. */
export function pruneMarks(root: string, now: number): void {
  let names: string[];
  try {
    names = readdirSync(root);
  } catch {
    return;
  }
  for (const n of names) {
    if (!/^(window-\d+\.away|ended-\d+-\d+)\.json$/.test(n)) continue;
    try {
      if (now - statSync(join(root, n)).mtimeMs > MARKS_KEPT_MS) rmSync(join(root, n), { force: true });
    } catch {
      // another window deleted it
    }
  }
}
