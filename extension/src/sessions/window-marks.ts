// What windows of one person tell each other about conversations, as small files beside the chat hand-offs (chat-handoff.ts):
// - a window over SSH that does not answer its extension process says so there while that lasts (AwayMark), so a window opened anew
//   can say of a conversation that its window lost the connection, and end it when the person asks for it here;
// - before a window ends or hands back a conversation it claims that (claimEnd): a window that was cut off runs on and watches the
//   same conversation, and a second release would end the take of whoever opened the session since. The claim says where the session
//   went, and the window that shows the ended conversation tells its person (EndedChats): its tab goes on looking like a live one.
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

/** A live conversation a window ended, and where its session went: opened in another window, or back in its terminal. */
export interface EndedChat {
  readonly session: string;
  readonly to: "window" | "terminal";
}
const endedName = (pid: number, start: string): string => `ended-${pid}-${start}.json`;

/**
 * Claim the end of the conversation process `pid` (started at `start`): true for the first window that asks, false for every other.
 * `ended`: the claiming window ends a live conversation (absent: it ended by itself, or its tab was closed).
 */
export function claimEnd(root: string, pid: number, start: string | undefined, ended?: EndedChat): boolean {
  if (start === undefined) return true;
  try {
    mkdirSync(root, { recursive: true });
    writeFileSync(join(root, endedName(pid, start)), JSON.stringify(ended ?? {}), { flag: "wx" });
    return true;
  } catch (e) {
    // a folder that cannot be written claims nothing: the session is handed back, twice rather than never
    return (e as { code?: unknown }).code !== "EEXIST";
  }
}

/** What the window that ended the conversation process `pid` said of it; undefined when none did. */
export function endedChat(files: Pick<HandoffFiles, "read">, pid: number, start: string): EndedChat | undefined {
  try {
    const m = JSON.parse(files.read(endedName(pid, start)) ?? "{}") as { session?: unknown; to?: unknown } | null;
    return typeof m?.session === "string" && (m.to === "window" || m.to === "terminal") ? { session: m.session, to: m.to } : undefined;
  } catch {
    return undefined;
  }
}

/** What the tab of an ended conversation cannot say itself. */
export const endedText = (e: EndedChat): string =>
  `This tab of ${e.session} is no longer live: the conversation ${e.to === "window" ? "was opened in another window" : "went back to its terminal"}. Do not send anything here. Copy any unsent text, then close the tab.`;
export const CLOSE_TAB = "Close this tab";

/** The chats of this window, looked at with each question whether it answers: one that another window ended is told once, when somebody is there to read it. */
export class EndedChats {
  private readonly seen = new Map<string, { pid: number; start: string }>();
  constructor(private readonly o: { chats(): ReadonlyArray<{ pid: number; start: string | undefined }>; ended(pid: number, start: string): EndedChat | undefined; tell(e: EndedChat): void }) {}
  look(present: boolean): void {
    const now = new Set<string>();
    for (const { pid, start } of this.o.chats()) {
      if (start === undefined) continue;
      now.add(`${pid} ${start}`);
      this.seen.set(`${pid} ${start}`, { pid, start });
    }
    if (!present) return;
    for (const [k, c] of [...this.seen]) {
      if (now.has(k)) continue;
      this.seen.delete(k);
      const e = this.o.ended(c.pid, c.start);
      if (e) this.o.tell(e);
    }
  }
}

/** The tab "Close this tab" means: the only chat tab, else the one the person looks at; undefined: none can be told. */
export function tabToClose<T>(chats: readonly T[], active: T | undefined): T | undefined {
  return chats.length === 1 ? chats[0] : chats.find((t) => t === active);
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
