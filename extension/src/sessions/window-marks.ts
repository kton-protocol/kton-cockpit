// What windows of one person tell each other about conversations, as small files beside the chat hand-offs (chat-handoff.ts):
// - a window over SSH that does not answer its extension process says so there while that lasts (AwayMark), so a window opened anew
//   can say of a conversation that its window lost the connection, and end it when the person asks for it here;
// - before a window ends or hands back a conversation it claims that (claimEnd): a window that was cut off runs on and watches the
//   same conversation, and a second release would end the take of whoever opened the session since. The claim says where the session
//   went, and the window that shows the ended conversation tells its person (EndedChats): its tab goes on looking like a live one.
import { createHash } from "node:crypto";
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
  /** when, from the claim: a window may hear of it hours later */
  readonly at?: number;
}
const endedName = (pid: number, start: string): string => `ended-${pid}-${start}.json`;

/**
 * Claim the end of the conversation process `pid` (started at `start`): true for the first window that asks, false for every other.
 * `ended`: the claiming window ends a live conversation (absent: it ended by itself, or its tab was closed).
 */
export function claimEnd(root: string, pid: number, start: string | undefined, ended?: EndedChat, now = Date.now()): boolean {
  if (start === undefined) return true;
  try {
    mkdirSync(root, { recursive: true });
    writeFileSync(join(root, endedName(pid, start)), JSON.stringify(ended ? { ...ended, at: now } : {}), { flag: "wx" });
    return true;
  } catch (e) {
    // a folder that cannot be written claims nothing: the session is handed back, twice rather than never
    return (e as { code?: unknown }).code !== "EEXIST";
  }
}

/** What the window that ended the conversation process `pid` said of it; undefined when none did. */
export function endedChat(files: Pick<HandoffFiles, "read">, pid: number, start: string): EndedChat | undefined {
  try {
    const m = JSON.parse(files.read(endedName(pid, start)) ?? "{}") as { session?: unknown; to?: unknown; at?: unknown } | null;
    return typeof m?.session === "string" && (m.to === "window" || m.to === "terminal") ? { session: m.session, to: m.to, ...(typeof m.at === "number" ? { at: m.at } : {}) } : undefined;
  } catch {
    return undefined;
  }
}

/**
 * What the tab of an ended conversation cannot say itself, and said again when a chat here started it again and was ended. One text, true
 * in both cases: VS Code puts a message in place of the same one still on the screen, so it never stands there twice.
 */
export const endedText = (session: string): string =>
  `This tab of ${session} is no longer live: its conversation runs in another window or in its terminal. Go on there. A message sent here may be missing there. Copy any text you still need, then close this tab.`;
/** The same when the window is not sure which tab was the conversation's, or whether it is still open: about the window, not about a tab. */
export const endedHereText = (session: string): string =>
  `${session} is no longer live in this window: its conversation runs in another window or in its terminal. Go on there. If its tab is still open here, a message sent in it may be missing there: copy any text you still need, then close that tab.`;
/** Said in a window that is open already, when its session is opened there again: the chat extension starts its program with the next message. */
export const liveAgainText = (session: string): string => `${session} is live here again. Send a message to go on.`;
export const CLOSE_TAB = "Close this tab";

/** The chats that run in a window, by conversation id. */
export type RanHere = Readonly<Record<string, { readonly pid: number; readonly start: string }>>;

/** The chats of this window, looked at with each question whether it answers: one that another window ended is told once, when somebody is there to read it. */
export class EndedChats {
  private readonly seen = new Map<string, { pid: number; start: string; id: string | undefined; closes: number }>();
  constructor(private readonly o: { chats(): ReadonlyArray<{ pid: number; start: string | undefined; id: string | undefined }>; ended(pid: number, start: string): EndedChat | undefined; /** how many chat tabs were closed in this window so far */ closes(): number; /** `closes`: that number when the chat was last seen running */ tell(e: EndedChat, closes: number, id: string | undefined): void; /** the chats that ran here, kept over a reload */ store: { get(): RanHere; set(v: RanHere): void } }) {}
  /**
   * At the window's start: the chats that ran here before a reload and were ended by another window meanwhile. A window whose extensions
   * VS Code never connected again was not told, and is loaded again by its person.
   */
  restore(): Array<{ id: string; e: EndedChat }> {
    return Object.entries(this.o.store.get()).flatMap(([id, c]) => ((e) => (e ? [{ id, e }] : []))(this.o.ended(c.pid, c.start)));
  }
  look(present: boolean): void {
    const now = new Set<string>();
    const chats = this.o.chats();
    for (const { pid, start, id } of chats) {
      if (start === undefined) continue;
      now.add(`${pid} ${start}`);
      this.seen.set(`${pid} ${start}`, { pid, start, id, closes: this.o.closes() });
    }
    if (!present) return;
    const ran = Object.fromEntries([...this.seen].flatMap(([k, c]) => (now.has(k) && c.id !== undefined ? [[c.id, { pid: c.pid, start: c.start }]] : [])));
    if (JSON.stringify(ran) !== JSON.stringify(this.o.store.get())) this.o.store.set(ran);
    for (const [k, c] of [...this.seen]) {
      if (now.has(k)) continue;
      this.seen.delete(k);
      const e = this.o.ended(c.pid, c.start);
      // another conversation runs here: the only chat tab may be that one's (the ended chat can be in the side bar), so none is closed
      if (e) this.o.tell(e, chats.some((x) => x.id !== c.id) ? -1 : c.closes, c.id);
    }
  }
}

/** So long after its end a conversation counts as running elsewhere though no process shows: it is being opened there. */
export const OPENS_ELSEWHERE_MS = 120_000;

/** The ended conversations a window remembers over a reload, by conversation id. */
export type KeptEnds = Readonly<Record<string, EndedChat & { readonly at: number }>>;

/**
 * What keeps a conversation in one program: the chat extension starts a conversation again when a message is sent in the tab
 * of an ended one, beside the program that runs it elsewhere now. So a chat of this window that resumes an ended conversation is ended
 * (one signal each) and its person is told, until the conversation is opened here again (`wanted`). Only while it runs elsewhere: a
 * session stopped meanwhile may go on here, and a chat found so is left alone for good (it may be at work when the session starts again). Kept over a reload of the
 * window (`store`, for MARKS_KEPT_MS): its restored tab starts the conversation by itself.
 */
export class EndedGuard {
  private readonly ids = new Map<string, { e: EndedChat; closes: number; at: number }>();
  /** the chats looked at already: ended, or left alone */
  private judged = new Set<number>();
  private timer: { stop(): void } | undefined;
  constructor(private readonly o: { own(id: string): readonly number[]; elsewhere(id: string): boolean; end(pid: number, id: string): void; again(e: EndedChat, closes: number): void; every(f: () => void): { stop(): void }; log(line: string): void; store: { get(): KeptEnds; set(v: KeptEnds): void }; now(): number }) {}
  /**
   * At the window's start: `ran`, the chats of EndedChats.restore(). Which tab was the conversation's is not known any more: the message
   * closes none (`closes`). `opened`: the session this window was opened for. What is remembered belongs to the folder on this computer, not
   * to the window, so a new window finds it too, and its restored tab is the conversation asked for: that session's is forgotten.
   */
  restore(ran: ReadonlyArray<{ id: string; e: EndedChat }>, opened: string | undefined): void {
    for (const [id, e] of Object.entries(this.o.store.get())) {
      if (e.session === opened || this.o.now() - e.at > MARKS_KEPT_MS) this.forget(id);
      else this.watch(id, e, -1);
    }
    for (const { id, e } of ran) if (e.session !== opened && !this.ids.has(id)) this.watch(id, e, -1);
  }
  private forget(id: string): void {
    const { [id]: gone, ...rest } = this.o.store.get();
    if (gone) this.o.store.set(rest);
  }
  watch(id: string, e: EndedChat, closes: number): void {
    const at = e.at ?? this.o.now();
    this.o.store.set({ ...this.o.store.get(), [id]: { ...e, at } });
    this.ids.set(id, { e, closes, at });
    this.timer ??= this.o.every(() => this.look());
    this.look();
  }
  /** whether an ended conversation (of `session`) is watched */
  watches(session?: string): boolean {
    return [...this.ids.values()].some(({ e }) => session === undefined || e.session === session);
  }
  wanted(id: string): void {
    this.ids.delete(id);
    this.forget(id);
    if (this.ids.size) return;
    this.timer?.stop();
    this.timer = undefined;
  }
  private look(): void {
    const running = new Set<number>();
    for (const [id, { e, closes, at }] of this.ids)
      for (const pid of this.o.own(id)) {
        running.add(pid);
        if (this.judged.has(pid)) continue;
        if (this.o.now() - at > OPENS_ELSEWHERE_MS && !this.o.elsewhere(id)) {
          this.o.log(`session ${e.session}: a chat here started its ended conversation again (process ${pid}): left alone, it runs nowhere else`);
          continue;
        }
        this.o.log(`session ${e.session}: a chat here started its ended conversation again (process ${pid}): ended, it runs elsewhere`);
        this.o.end(pid, id);
        this.o.again(e, closes);
      }
    this.judged = running;
  }
}

/**
 * The order at a window's start: the chats that ran here are read before the first look (`look`) writes the ones that run now; nothing is
 * ended before the window knows what it was opened for (the answer, called with that session or undefined).
 */
export function endsAtStart(chats: Pick<EndedChats, "restore">, guard: Pick<EndedGuard, "restore">, look: () => void): (opened: string | undefined) => void {
  const ran = chats.restore();
  look();
  return (opened) => guard.restore(ran, opened);
}

/**
 * The tab "Close this tab" closes: the chat tab that was the only one when the message came (`then`), never another one. VS Code may
 * give a tab a new object, so the only chat tab now is that one as long as none was closed since. Undefined: it is gone, or cannot be told.
 */
export function tabToClose<T>(then: T, now: readonly T[], closedSince: boolean): T | undefined {
  return now.find((t) => t === then) ?? (now.length === 1 && !closedSince ? now[0] : undefined);
}

/**
 * The tab of a conversation another window ended looks live, and a message sent in it is lost: its person is told. An error with a
 * button stays until it is answered. The tab is closed by the person only (text still needed). A tab does not tell its conversation, and
 * another one may be live: with several chat tabs, or one closed since the ended chat was last seen running (`closes`), the text is about the
 * window and the button closes none. A text about "this tab" that still stands then (`standing`) would be wrong: to the bell with it first.
 */
export async function tellEnded<T>(e: EndedChat, closes: number, o: { chats(): readonly T[]; closes(): number; ask(text: string, button: string): PromiseLike<string | undefined>; close(tab: T): PromiseLike<unknown>; /** the conversation was opened here again meanwhile */ live?(): boolean; /** the sessions whose text about "this tab" stands on the screen */ standing: Map<string, object>; /** the messages on the screen go to the bell */ hide(): PromiseLike<unknown>; log(line: string): void }): Promise<void> {
  const chats = o.chats();
  const [only] = chats;
  if (only === undefined) return o.log(`session ${e.session}: its conversation was ended by another window; no chat tab is open here`);
  o.log(`session ${e.session}: its conversation was ended by another window (${e.to}): said here`);
  if (chats.length > 1 || o.closes() !== closes) {
    if (o.standing.delete(e.session)) await o.hide();
    return void (await o.ask(endedHereText(e.session), "OK"));
  }
  const mine = {}; // the same text said again closes the older message: only the newest one's answer ends the standing
  o.standing.set(e.session, mine);
  const answer = await o.ask(endedText(e.session), CLOSE_TAB);
  if (o.standing.get(e.session) === mine) o.standing.delete(e.session);
  if (answer !== CLOSE_TAB) return;
  if (o.live?.()) return o.log(`session ${e.session}: open here again: its tab stays`);
  const tab = tabToClose(only, o.chats(), o.closes() !== closes);
  if (tab === undefined) return o.log(`session ${e.session}: the tab of its ended conversation is gone: none closed`);
  await o.close(tab);
}

const waitsName = (id: string): string => `waits-${createHash("sha256").update(id).digest("hex").slice(0, 16)}.json`;
/** How often a window that waits says so; a mark counts for AWAY_FRESH_MS. */
export const WAITS_EVERY_MS = 10_000;

/**
 * A window that shows the tab of a conversation opened there again: its program starts with the person's next message, and they may read or
 * write for as long as they like. While its tab is there and the window answers it says so, and the window that watches for the program
 * waits on (windowWaits); without the mark the session goes back after the usual time to start.
 */
export class WaitsForMessage {
  private id: string | undefined;
  private last = 0;
  private closed = 0;
  constructor(private readonly o: { files: HandoffFiles; now(): number; /** the chat runs, or its tab is gone */ over(id: string): boolean; /** how many chat tabs were closed in this window so far: a tab does not tell its conversation, so with one closed since the start it may be this one's */ closes(): number; /** the window answers */ there(): boolean }) {}
  /** `closes`: the number when the conversation was asked for; looking for its program first takes seconds */
  start(id: string, closes: number): void {
    this.stop();
    this.id = id;
    this.last = -Infinity;
    this.closed = closes;
    this.look();
  }
  stop(): void {
    if (this.id !== undefined) this.o.files.remove(waitsName(this.id));
    this.id = undefined;
  }
  look(): void {
    if (this.id === undefined) return;
    if (this.o.over(this.id) || this.o.closes() !== this.closed) return this.stop();
    if (!this.o.there() || this.o.now() - this.last < WAITS_EVERY_MS) return;
    this.last = this.o.now();
    this.o.files.write(waitsName(this.id), JSON.stringify({ v: 1, at: this.last }));
  }
}
/** Whether a window says that it shows conversation `id` and waits for a message. */
export function windowWaits(files: Pick<HandoffFiles, "read">, id: string, now: number): boolean {
  try {
    const m = JSON.parse(files.read(waitsName(id)) ?? "null") as { v?: unknown; at?: unknown } | null;
    return m?.v === 1 && typeof m.at === "number" && Math.abs(now - m.at) <= AWAY_FRESH_MS;
  } catch {
    return false;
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
    if (!/^(window-\d+\.away|ended-\d+-\d+|waits-[0-9a-f]{16})\.json$/.test(n)) continue;
    try {
      if (now - statSync(join(root, n)).mtimeMs > MARKS_KEPT_MS) rmSync(join(root, n), { force: true });
    } catch {
      // another window deleted it
    }
  }
}
