// A lane opened in a tab: Open takes the session in the session module (rule wakes are kept), asks the module to hand its conversation
// to this window (`session open`: the tmux process ends at a clean point, or a refusal says why), and opens a tab that resumes it.
// Closing the tab, or Hand back to tmux, hands it back: a terminal tab has no panel hook, so the shell calls `session handover
// --wait-pid` itself, then `session release`; the kept wakes arrive as one look. A window that starts again releases the takes it
// still holds (by its own identity) with no tab open, so nothing stays held. A tab's process is remembered in the window (its
// pid and conversation id): a reload does not restore a tab, so the next start ends the process it left (only when its command
// line still names that conversation), hands the session back and releases the take. Every act and the tab's exit are logged.
// With the feature session.take-refresh the window refreshes each take it holds every REFRESH_MS (ttl TAKE_TTL_S), from the take (or
// its adoption after a reload) to its release: a window that is gone stops refreshing, and the host takes the session back itself.
// PRESENCE. A window can live on with no client (code-server keeps the extension host after the browser closed). The take is refreshed
// while a client is present (`TabHost.presence`), and with none for less than `kton.sessions.leftOpenMinutes`; after that it is not, so
// a view the watchdog keeps (a busy one) lapses and the module hands the lane back. Presence comes from
// code-server's heartbeat file when it exists (its mtime younger than HEARTBEAT_MS; the window state is not asked then: a closed
// browser sends no window-state change), else from VS Code's window state (focused or active, or a change within PRESENCE_MS).
// And with no client for `kton.sessions.leftOpenMinutes`, the window ends its own idle conversation views itself, then releases and
// hands back, as the sweep does for a closed window's (a busy one is looked at again at the next tick): a closed browser hands back
// when its absence is noticed, not on the take's ttl.

import type { Outcome, SessionOpened } from "../transport/port.js";
import { SESSION_OPEN_UNAVAILABLE } from "../transport/port.js";
import { NO_ANSWER, within, type ChatWindow } from "./chat-handoff.js";
import type { EndedChat } from "./window-marks.js";
import { windowGone, windowLeft } from "./record-file.js";
import { activityBetween, SAMPLE_GAP_MS, type ActivitySample } from "./activity.js";
import { statSync } from "node:fs";
import { dirname, join } from "node:path";

/** The session module calls this needs (a Transport's optional session-tab calls). */
export interface SessionTabCalls {
  sessionTake?(node: string, as: string, conversation?: boolean): Promise<Outcome<unknown>>;
  sessionOpen?(name: string): Promise<Outcome<SessionOpened>>;
  sessionHandover?(name: string, waitPid?: number): Promise<Outcome<unknown>>;
  sessionRelease?(node: string): Promise<Outcome<unknown>>;
  /** whether the module refreshes takes (feature word session.take-refresh); absent or false: no refresh is ever sent */
  sessionTakeRefreshAvailable?(): Promise<boolean>;
  sessionTakeRefresh?(node: string, as: string, ttl: number, conversation?: boolean): Promise<Outcome<unknown>>;
}

/** A tab the host opened: its process (for --wait-pid), a way to close it, and its closing (with the process' exit code when known). */
export interface OpenedTab {
  readonly pid: Promise<number | undefined>;
  close(): void;
  onClosed(f: (exit: TabExit) => void): void;
  /** bring the tab to the front (a terminal tab; a chat in its second window has none) */
  show?(): void;
}

/** How a tab ended: its process' exit code when known, and whether the process ended by itself, the tab was closed, or (a chat) its process never started. */
export interface TabExit {
  readonly code?: number | undefined;
  readonly by: "process" | "closed" | "unstarted";
  /** unstarted: its window had shown the tab and waited for the person's message, and none came */
  readonly waited?: true;
}

/** Several sessions while nobody was here: their number, as the status bar cuts a long text; the rows say which. */
export const manyStopped = (n: number): string => `${n} lanes are back in their terminals: their conversation windows stopped answering`;

/** What ending a remembered process did: ended it, it was gone already, or the pid now runs something else (left alone). */
export type Ended = "ended" | "gone" | "other";

/** The tab processes this window remembers, by session: kept in the window's own state, never in a registry. */
/** The tab processes by session, with the window (activation) that opened each (none in records older than the marker). */
export type TabRecords = Record<string, { pid: number; mark: string; start?: string; chat?: boolean; window?: string }>;

/** What the host does for a tab (VS Code: a terminal in the editor area running the program). */
export interface TabHost {
  openTab(o: { title: string; tooltip: string; cwd: string; program: string; args: readonly string[]; env?: Readonly<Record<string, string>> }): OpenedTab;
  warn(text: string): void;
  /** untilFront: it happens with nobody here, so it stays until the window is in front */
  status(text: string, o?: { readonly untilFront: true; readonly many?: (n: number) => string }): void;
  log(line: string): void;
  /** End a process if its command line still contains `mark` (the conversation id); never another program on a reused pid. */
  endProcess?(pid: number, mark: string, start?: string): Ended;
  /** A running process' start time, recorded beside its pid so a reused pid is never taken for it. */
  startOf?(pid: number): string | undefined;
  /** The window's own record of its tab processes (VS Code: workspace state), so the next start finds what a reload left. */
  records?: {
    get(): TabRecords;
    set(v: TabRecords): void;
    /** the other activations' records of this folder (src/sessions/record-file.ts); absent: those in `get()` of another window */
    earlier?(): Array<{ from: string; key: string; value: TabRecords[string]; alive?: string | undefined; closing?: boolean }>;
    /** drop a record from another activation's file */
    dropEarlier?(from: string, key: string): void;
    /** delete the closed windows' files that hold no records */
    pruneClosed?(): void;
  };
  /** Whether the module's rows say the session is busy (the first sign of a turn). */
  busy?(session: string): boolean;
  /** A sample of a process and its descendants (src/sessions/activity.ts); undefined when it is gone or cannot be read. */
  sampleActivity?(pid: number): ActivitySample | undefined;
  /** wait (ms); default a timer */
  wait?(ms: number): Promise<void>;
  /** the time between two looks at a closed window's conversations (kton.sessions.orphanLookSeconds); default SWEEP_MS */
  lookMs?(): number;
  /** this window's activation: a record of another one is an earlier window's */
  readonly window?: string;
  /** Whether a recorded process still runs its conversation (`mark` among its words; the start time, when recorded, the same): never ends it. */
  processState?(pid: number, mark: string, start?: string): import("./end-process.js").ProcessState;
  /** This window's terminal whose process is `pid` (one a reload reconnected), as a tab; undefined when there is none. */
  reconnected?(pid: number, mark: string): Promise<OpenedTab | undefined>;
  /** The agent extension's chat in a second window on the lane's folder (src/sessions/chat-handoff.ts); undefined: none is set here (the terminal tab). */
  chat?(): ChatWindow | undefined;
  /** The folder each session opened in last (the window's own state): the second window opens on it before the take. */
  dirs?: { get(session: string): string | undefined; set(session: string, dir: string): void };
  /** A chat that runs on over a reload: watched again while its process `pid` (started at `start`) still resumes `id`. */
  adoptChat?(id: string, pid: number, start?: string): OpenedTab | undefined;
  /**
   * Whether a client shows this window now, and since when none was seen (ClientPresenceSource). Absent: always present (no refresh
   * is held back and no view is ended for want of a client).
   */
  presence?(): ClientPresence;
  /** kton.sessions.leftOpenMinutes in ms: with no client this long, this window's idle conversation views are ended. Absent: never. */
  leftOpenMs?(): number;
  /**
   * Keep a view's take while no client is present, for as long as its process is known: the watchdog alone ends the view, once it is
   * idle. Without it the take lapses after 5 minutes and the host's sweep ends the process, a running turn with it. Only for a window
   * whose process has an end of its own (over SSH); elsewhere a program that hangs busy would hold its session for good.
   */
  keepTakeWhileAway?: boolean;
  /** Run `f` every `ms` until the returned stop is called (a take's refresh); default an unref'd interval timer. */
  every?(ms: number, f: () => void): () => void;
  /** An information message (a chat that did not start). */
  info?(text: string): void;
  /** An information message with an OK button, which stays among the notifications until it is answered. */
  notice?(text: string): void;
  /** Whether the window runs in a browser (code-server): a second window is then a second browser tab, and a window on the session's folder opens its chat here. */
  web?(): boolean;
  /** This window's folder: in a browser, a session in it opens its conversation in the chat here. */
  folder?(): string | undefined;
  /** Open the chat on conversation `id` in this window (the configured chat open command); its process watched like a tab. Throws when it did not resume. */
  chatHere?(id: string, session: string): Promise<OpenedTab>;
  /** How long an open waits for its take's first refresh (default FIRST_REFRESH_MS). */
  readonly firstRefreshMs?: number;
  /** Whether the window still answers this process (a window closed over SSH does not, and its process runs on). Absent: it does. */
  windowAnswers?(): Promise<boolean>;
  /** End this window's own chats on `id` (one of a restored tab starts by itself); the pid to wait for, undefined when none runs. */
  endOwnChat?(id: string): number | undefined;
  /** The session went back while the window did not answer: end a chat on `id` that starts here when the window is back (chat-tab.ts endLateChat), until `stop`. */
  endLateChat?(id: string, session: string, stop: () => boolean): void;
  /** Whether the window that shows the conversation of process `pid` says it lost its connection (src/sessions/window-marks.ts). Absent: never. */
  viewAway?(pid: number): boolean;
  /** Claim the end of a conversation's process: false when another window ends it and hands its session back. `ended`: this window ends a live one, and where the session goes. Absent: always this one. */
  claimEnd?(pid: number, start?: string, ended?: EndedChat): boolean;
  /** where the session of a conversation went that another window ended (its claim says it) */
  endedTo?(pid: number, start: string): EndedChat["to"] | undefined;
}

/** Where a conversation this window watches is shown: here, in another window, or in one that lost its connection. */
export type OpenAt = "here" | "elsewhere" | "cut-off";

/** The closed windows' conversations are looked at again at most this often (on session tree reads). */
export const SWEEP_MS = 60_000;
/** How long an ended conversation of a closed window is waited for before its hand back. */
export const END_WAIT_MS = 5000;
/** A closed window's conversation is ended only after this many idle looks in a row. */
export const IDLE_LOOKS = 2;

/** A take this window holds is refreshed this often (feature session.take-refresh). */
export const REFRESH_MS = 30_000;
/** The ttl each refresh gives the take (seconds): the host takes the session back when no refresh came within it. */
export const TAKE_TTL_S = 300;
/** The ttl until the conversation runs: a window that goes meanwhile leaves a stopped session, which is back the sooner. Two refreshes may fail: the third goes out 30 s before the take lapses. */
export const STARTING_TTL_S = 120;
/** How long an open waits for its take's first refresh before it gives up. */
export const FIRST_REFRESH_MS = 20_000;
/** A client counts as present this long after the last window-state change (or while the window is focused or active). */
export const PRESENCE_MS = 5 * 60_000;
/** With conversation views open here, whether a client is still present is looked at this often. */
export const WATCHDOG_MS = 60_000;

/** code-server's heartbeat file younger than this: a client is connected. */
export const HEARTBEAT_MS = 3 * 60_000;

/** Whether a client shows the window now, and when one was last seen (now while one is). */
export interface ClientPresence {
  readonly present: boolean;
  readonly since: number;
}

/**
 * Presence from VS Code's window state: focused or active now, or a window-state change (the start counts as one) within PRESENCE_MS.
 * Last seen: now while focused or active, else the last change.
 */
export function windowPresence(state: { readonly focused: boolean; readonly active?: boolean }, changedAt: number, now: number): ClientPresence {
  const here = state.focused || state.active === true;
  return { present: here || now - changedAt < PRESENCE_MS, since: here ? now : changedAt };
}

/** Presence from code-server's heartbeat file: its mtime younger than HEARTBEAT_MS; last seen at that mtime (now while present). */
export function heartbeatPresence(mtime: number, now: number): ClientPresence {
  const present = now - mtime < HEARTBEAT_MS;
  return { present, since: present ? now : mtime };
}

/**
 * code-server's heartbeat file (it touches `<user-data-dir>/heartbeat` while a client is connected) from the extension's global
 * storage, `<user-data-dir>/User/globalStorage/<extension id>`: three levels up.
 */
export function heartbeatPath(globalStorage: string): string {
  return join(dirname(dirname(dirname(globalStorage))), "heartbeat");
}

/** A file's mtime (ms), undefined when it cannot be read (missing, no access): the caller falls back. */
export function mtimeOf(path: string, stat: (p: string) => { mtimeMs: number } = statSync): number | undefined {
  try {
    return stat(path).mtimeMs;
  } catch {
    return undefined;
  }
}

/**
 * The window's client presence, read on each look: the heartbeat file decides alone while it can be read; else the window state.
 * Which source it is, is logged once (and again when it changes).
 */
export class ClientPresenceSource {
  private said: string | undefined;
  constructor(
    private readonly heartbeat: string | undefined,
    private readonly windowState: () => ClientPresence,
    private readonly log: (line: string) => void,
    private readonly now: () => number = Date.now,
    private readonly stat?: (p: string) => { mtimeMs: number },
  ) {}
  presence(): ClientPresence {
    const m = this.heartbeat !== undefined ? mtimeOf(this.heartbeat, this.stat) : undefined;
    const source = m !== undefined ? `${this.heartbeat} (code-server heartbeat)` : "the window state";
    if (source !== this.said) {
      this.said = source;
      this.log(`sessions: client presence from ${source}`);
    }
    return m !== undefined ? heartbeatPresence(m, this.now()) : this.windowState();
  }
}
/**
 * The window's state, and whether it still answers (undefined: not asked, a window of this machine): one that does not is away, as
 * long as its answers say or its state, whichever is longer. A window that was cut off keeps its last state, 'focused' too.
 */
export function answeringPresence(state: ClientPresence, answers: ClientPresence | undefined): ClientPresence {
  if (answers === undefined || answers.present) return state;
  return { present: false, since: state.present ? answers.since : Math.min(state.since, answers.since) };
}

/** A window that opened a conversation for another machine is asked this often whether it still answers. */
export const ASK_WINDOW_MS = 30_000;

/**
 * Presence from the window's own answers, for a window over SSH: when it is cut off or closed, its process can run on for hours and
 * the window's last state stays as it was. Asked every ASK_WINDOW_MS; away since the first question without an answer. The time is
 * counted in questions, not by the clock: after a machine slept, the first answer says it is there.
 */
export class AnswerPresence {
  private missed = 0;
  private asking = false;
  constructor(
    private readonly answers: () => Promise<boolean>,
    private readonly now: () => number = Date.now,
    repeat: (ms: number, f: () => void) => () => void = every,
    /** told after every question whether the window answered */
    private readonly told: (present: boolean) => void = () => undefined,
  ) {
    repeat(ASK_WINDOW_MS, () => void this.look());
  }
  async look(): Promise<void> {
    if (this.asking) return;
    this.asking = true;
    try {
      this.missed = (await this.answers()) ? 0 : this.missed + 1;
    } catch {
      this.missed++;
    } finally {
      this.asking = false;
      this.told(this.missed === 0);
    }
  }
  presence(): ClientPresence {
    return { present: this.missed === 0, since: this.now() - this.missed * ASK_WINDOW_MS };
  }
}
/** The refusals of a refresh that say the take is gone or no longer this window's: refreshing it stops. */
const TAKE_GONE = new Set(["session.not-held", "session.take-other"]);

/** A tab that ends this soon after it opened, with an error code, failed to start: the person is told (the terminal is gone). */
export const QUICK_EXIT_S = 15;

/** ui-design's words for a refused open (DESIGN §7b, 11.12.): what the module says, in the person's words. */
export function refusedOpenText(lane: string, code: string, reason: string): string {
  return `Can't open ${lane} now: ${refusedWhy(code, reason)}`;
}
/** Why the module refused an open, in the person's words. */
export function refusedWhy(code: string, reason: string): string {
  const why: Record<string, string> = {
    "session.busy": "it is working",
    "session.input": "it has unsent input",
    "session.tasks": "it has background tasks running",
    "session.attached": "someone has it open in a terminal",
    "session.held": "it is already open in a tab",
    "session.noid": "it has no conversation yet",
  };
  const words = why[code];
  if (!words) return reason;
  const retry = code === "session.busy" || code === "session.input" || code === "session.tasks" ? ", try again when it's idle" : "";
  return `${words}${retry}`;
}

/** After a hand back this click made, the refusals asked again (the resumed program is still starting), how often, and how far apart. */
const AFTER_HANDBACK_CODES: ReadonlySet<string> = new Set(["session.input", "session.busy"]);
export const AFTER_HANDBACK_TRIES = 4;
export const AFTER_HANDBACK_MS = 1500;

/** The held state on the row, in this window (ui-design): "<state> · open in a tab here". */
export const OPEN_HERE = "open in a tab here";
/** The same for a conversation another window shows, and for one whose window does not answer (cut off, or closed over SSH). */
export const OPEN_ELSEWHERE = "open in another window";
export const WINDOW_CUT_OFF = "window not answering";
/** Said here once a click ended the conversation of a window that does not answer (closed, or cut off). */
export const oldWindowText = (lane: string): string => `An old window of ${lane} may still be open. What you type there does not arrive. Copy any text you still need, then close it.`;
/** An open or an attach that waits for a turn: a closed or cut-off window's conversation works on. */
export const finishingTurn = (lane: string): string => `${lane} is finishing a turn. Open it again when it ends.`;

export class OpenTabs {
  private readonly open = new Map<string, OpenedTab>();
  private readonly closing = new Set<string>();
  /** the open tabs' processes once known, and when each tab opened */
  private readonly procs = new Map<string, { pid: number; mark: string; start?: string }>();
  /** the sessions open here in a chat view (not a terminal tab) */
  private readonly chats = new Set<string>();
  /** a chat's second window and folder: told when the session is released, so a chat not opened yet never opens */
  private readonly chatWindows = new Map<string, { cw: ChatWindow; dir: string; id: string }>();
  /** the chats another window shows (a second window's, and one adopted after a reload) */
  private readonly elsewhere = new Set<string>();
  /** those whose window had lost its connection at the last look */
  private readonly cutOff = new Set<string>();
  /** since when the watchdog has seen each one's window not answering */
  private readonly cutSince = new Map<string, number>();
  /** those whose window waited for the person's first message at the last look */
  private readonly waiting = new Set<string>();
  private readonly since = new Map<string, number>();
  /** the takes refreshed now, by session: the owner they were taken as, the timer's stop, a refresh still running */
  private readonly refreshing = new Map<string, Refresh>();
  /** a refresh to start once the feature is known (the token of its start: a stop before the answer drops it) */
  private readonly refreshWanted = new Map<string, object>();
  constructor(
    private readonly calls: () => SessionTabCalls,
    private readonly host: TabHost,
    /** the identity the window takes a session as (shown to other windows as "taken by <who>") */
    private readonly identity: () => string,
    private readonly changed: () => void,
    private readonly now: () => number = Date.now,
  ) {}

  /** Where the conversation this window has open is shown (asked now); undefined when none is open. */
  openAt(session: string): OpenAt | undefined {
    if (!this.open.has(session)) return undefined;
    if (!this.elsewhere.has(session)) return "here";
    const p = this.procs.get(session);
    return p && this.host.viewAway?.(p.pid) ? "cut-off" : "elsewhere";
  }

  /** Whether its window shows the conversation, opened again there, with no program yet: the person's next message starts it. */
  waits(session: string): boolean {
    const w = this.chatWindows.get(session);
    return w !== undefined && !this.procs.has(session) && (w.cw.waits?.(w.id) ?? false);
  }

  /** Its row says why it has no buttons: drawn again when the wait begins or ends. */
  private lookWaits(session: string): void {
    const waits = this.waits(session);
    if (waits === this.waiting.has(session)) return;
    if (waits) this.waiting.add(session);
    else this.waiting.delete(session);
    this.changed();
  }

  /** The row says where a conversation is shown: drawn again when its window lost its connection or has it back. */
  private lookCutOff(session: string): void {
    const cut = this.openAt(session) === "cut-off";
    if (cut === this.cutOff.has(session)) return;
    if (cut) this.cutOff.add(session);
    else this.cutOff.delete(session);
    this.host.log(`session ${session}: the window of its conversation ${cut ? "lost its connection" : "answers again"}`);
    this.changed();
  }

  /**
   * Bring the session's tab to the front: false when it is not open here, or its tab cannot be shown from this window (a chat). The
   * window of a chat is never asked for by its folder: were it just closed, VS Code would open a new one and start the chat a second time.
   */
  focus(session: string): boolean {
    const t = this.open.get(session);
    if (!t?.show) return false;
    t.show();
    return true;
  }

  /** A conversation process an earlier window recorded that still runs, not in this window: its pid (checked now; never ended). */
  orphan(session: string): number | undefined {
    const r = this.leftRunning.get(session);
    if (!r) return undefined;
    const state = this.host.processState?.(r.pid, r.mark, r.start) ?? "gone";
    if (state === "runs") return r.pid;
    // cannot be told here (no /proc): not said to run, and not said to have ended either
    if (state === "unknown") return undefined;
    this.leftRunning.delete(session);
    this.host.log(`session ${session}: the conversation process ${r.pid} an earlier window left has ended`);
    return undefined;
  }
  private readonly leftRunning = new Map<string, { pid: number; mark: string; start?: string }>();

  /** Whether this window has the session open in a tab now. */
  isOpen(session: string): boolean {
    return this.open.has(session);
  }

  /**
   * Open a session in a tab. Nothing is taken when anything before the tab fails. With a chat set (`host.chat`) the session opens
   * in the agent extension's chat in a second window on its folder: a browser lets a page open a new tab only right after the
   * click, so that window opens first when the folder is known (`dir`: the row's, else the one remembered from an earlier open),
   * and the hand-off follows the take and open; a refusal is handed off too, so the new window stops waiting and says why.
   */
  /**
   * `opts.here`: this window was opened for this session's conversation (it claimed an open request for its folder): a window on the
   * session's folder opens it in the chat here, as a browser window does (never a second window).
   */
  async openTab(session: string, lane: string, dir?: string, surface?: string, heldAs?: string, opts: { readonly here?: boolean } = {}): Promise<void> {
    // a conversation whose window lost its connection: ended when idle, then opened anew
    const freed = this.openAt(session) === "cut-off";
    if (freed && !(await this.freeCutOff(session, lane, "window"))) return;
    // this window's own tab of it: shown, never a second process
    if (this.open.has(session)) {
      this.focus(session);
      return;
    }
    // an open of it is under way (between its take and its tab): a second one starts nothing
    if (this.opening.has(session)) {
      this.host.log(`session ${session}: ${lane} is opening already: this open starts nothing`);
      this.host.status(`${lane} is opening already`);
      return;
    }
    this.opening.add(session);
    try {
      await this.openTabNow(session, lane, dir, surface, freed ? undefined : heldAs, opts.here === true, freed);
    } finally {
      this.opening.delete(session);
      // no new window says it
      if (this.oldWindows.delete(session)) this.host.notice?.(oldWindowText(lane));
    }
  }
  /** the sessions whose old window may still be open, not said yet */
  private readonly oldWindows = new Set<string>();
  /** those whose new window was asked to say it: said here when its chat does not start */
  private readonly handedOld = new Set<string>();
  /** the sessions taken here whose conversation does not run yet: their takes lapse sooner */
  private readonly starting = new Set<string>();
  /** the sessions an open is under way for */
  private readonly opening = new Set<string>();

  private async openTabNow(session: string, lane: string, dir?: string, surface?: string, heldAs?: string, requested = false, freed = false): Promise<void> {
    const c = this.calls();
    if (!c.sessionTake || !c.sessionOpen || !c.sessionRelease) return this.host.warn(`Can't open ${lane} in a tab: this cockpit has no session open`);
    // in a browser (code-server) a second window is a second browser tab on the session's folder, as on the desktop (the agent
    // extension resumes a conversation only in a window on its folder); a window already on that folder opens its chat here instead
    const web = this.host.web?.() ?? false;
    // a window opened for this conversation (`requested`) opens it here like a browser window on the folder does
    const hereOk = web || requested;
    const known = dir ?? this.host.dirs?.get(session);
    const here = hereOk && known !== undefined && this.host.chatHere !== undefined && this.host.folder?.() === known;
    let cw = here ? undefined : this.host.chat?.();
    // a browser lets a page open a tab only right after the click: there the second tab opens before the take. On the desktop the
    // window opens only once the module opened the session: a refused open (the lane is working) opens no window that would
    // close again, and says why here
    let early = cw && web ? known : undefined;
    if (cw && early) {
      try {
        await cw.openWindow(early, session);
        this.host.log(`session ${session}: ${early} opens in a second window, before the take`);
      } catch (e) {
        this.host.log(`session ${session}: the second window did not open, a terminal tab instead: ${e instanceof Error ? e.message : String(e)}`);
        cw = undefined;
        early = undefined;
      }
    } else if (cw && web) this.host.log(`session ${session}: its folder is not known before the take: the second window opens after it, and the browser may block it`);
    const refused = (why: string): void => {
      if (cw && early) cw.handOff({ session, dir: early, refused: why });
    };
    // a conversation process of this session an earlier window left still runs: never a second one beside it. Idle and its window
    // closed, it is ended and handed back first; busy, or its window still alive, nothing starts
    const left = await this.settleLeft(session, lane, " (asked to open its conversation)");
    const handedBack = freed || left.is === "ended";
    if (left.is === "stop") return refused(left.say ?? "it is open here already");
    if (left.is === "alive") {
      const say = `Can't open ${lane} now: its conversation already runs in another window (process ${left.pid}); open it there, or hand it back first`;
      this.host.log(`session ${session}: ${say}`);
      refused(`its conversation already runs in another window (process ${left.pid})`);
      return this.host.warn(say);
    }
    // the list says a take holds it, and this window neither has its tab nor refreshes that take: another live window, or a
    // conversation process with no record here, holds the conversation (a take lives only while refreshed): nothing starts
    if (left.is === "none" && heldAs !== undefined && !this.refreshing.has(session) && !this.refreshWanted.has(session)) {
      const say = `Can't open ${lane} now: it is open as a conversation (${heldAs}) in another window; open it there, or hand it back first`;
      this.host.log(`session ${session}: ${say}`);
      refused(`it is open as a conversation (${heldAs}) in another window`);
      return this.host.warn(say);
    }
    // the conversation view's take: the module says conversation for the lane, not held (sent where it lists the feature)
    const taken = await c.sessionTake(session, this.identity(), true).catch((e: unknown) => ({ ok: false as const, refusal: { code: "error", reason: e instanceof Error ? e.message : String(e) } }));
    if (!taken.ok) {
      this.host.log(`session ${session}: take refused (${taken.refusal.code}): ${taken.refusal.reason}`);
      refused(taken.refusal.code === SESSION_OPEN_UNAVAILABLE ? "this cockpit has no session open" : taken.refusal.reason);
      return this.host.warn(taken.refusal.code === SESSION_OPEN_UNAVAILABLE ? `Can't open ${lane} in a tab: this cockpit has no session open` : `Can't open ${lane} now: ${taken.refusal.reason}`);
    }
    // the module answers the take that already covers the node, whoever made it: only a take of this window on this node is ours to end
    const t = taken.value as { node?: unknown; by?: unknown } | null;
    if (t?.node !== session || t?.by !== this.identity()) {
      this.host.log(`session ${session}: already held by ${typeof t?.by === "string" ? t.by : "another take"}${typeof t?.node === "string" && t.node !== session ? ` on ${t.node}` : ""}`);
      refused(`it is held by ${typeof t?.by === "string" ? t.by : "another take"}`);
      return this.host.warn(`Can't open ${lane} now: it is held by ${typeof t?.by === "string" ? t.by : "another take"}`);
    }
    this.host.log(`session ${session}: taken as ${this.identity()}`);
    // the open ends the session's program in tmux. Only a take that was refreshed lapses when this window goes, so the first refresh is
    // waited for: without it a window that goes now would leave the session stopped and taken for good
    this.starting.add(session);
    const limit = this.host.firstRefreshMs ?? FIRST_REFRESH_MS;
    const first = await within(this.startRefresh(session, this.identity()), limit);
    const unkept = first === NO_ANSWER ? `the cockpit did not answer within ${Math.round(limit / 1000)} s` : first;
    if (unkept !== undefined) {
      this.host.log(`session ${session}: not opened: its take could not be refreshed: ${unkept}`);
      refused(unkept);
      await this.release(session);
      this.changed();
      return this.host.warn(`Can't open ${lane} now: ${unkept}`);
    }
    let opened: Outcome<SessionOpened>;
    try {
      opened = await c.sessionOpen(session);
      // this click just handed the conversation back to tmux: the program it resumed there is still starting (its screen may
      // show a suggestion the module reads as typed input, or it is not idle yet), so a busy or input refusal is asked again a
      // few times before it is said (never after a hand back this click did not make)
      for (let n = 1; handedBack && !opened.ok && AFTER_HANDBACK_CODES.has(opened.refusal.code) && n <= AFTER_HANDBACK_TRIES; n++) {
        this.host.log(`session ${session}: open refused (${opened.refusal.code}) right after the hand back; asked again (${n} of ${AFTER_HANDBACK_TRIES})`);
        await (this.host.wait ?? ((ms: number) => new Promise<void>((res) => setTimeout(res, ms))))(AFTER_HANDBACK_MS);
        opened = await c.sessionOpen(session);
      }
    } catch (e) {
      this.host.log(`session ${session}: open failed: ${e instanceof Error ? e.message : String(e)}`);
      refused(e instanceof Error ? e.message : String(e));
      await this.release(session);
      return this.host.warn(`Can't open ${lane} now: ${e instanceof Error ? e.message : String(e)}`);
    }
    if (!opened.ok) {
      // nothing is left taken when the module refused
      this.host.log(`session ${session}: open refused (${opened.refusal.code}): ${opened.refusal.reason}`);
      refused(refusedWhy(opened.refusal.code, opened.refusal.reason));
      await this.release(session);
      this.changed();
      return this.host.warn(refusedOpenText(lane, opened.refusal.code, opened.refusal.reason));
    }
    const o = opened.value;
    this.host.dirs?.set(session, o.dir);
    // a browser window on the session's folder: its chat here (not known before the take: no second tab was opened yet)
    if (hereOk && early === undefined && this.host.chatHere && this.host.folder?.() === o.dir) cw = undefined;
    if (cw) {
      try {
        if (early !== undefined && early !== o.dir) {
          refused(`its folder is ${o.dir}`);
          this.host.log(`session ${session}: its folder is ${o.dir}, not ${early}: that window opens now, and the browser may block it`);
          early = undefined;
        }
        if (early === undefined) await cw.openWindow(o.dir, session);
        const chat = cw.watch(o.id);
        cw.handOff({ session, id: o.id, dir: o.dir, ...(this.oldWindows.has(session) ? { old: true as const } : {}) });
        if (this.oldWindows.delete(session)) this.handedOld.add(session);
        this.chatWindows.set(session, { cw, dir: o.dir, id: o.id });
        this.host.log(`session ${session}: open in a second window (chat on ${o.id} in ${o.dir})`);
        return this.watch(session, lane, chat, o.id, true, true);
      } catch (e) {
        this.host.log(`session ${session}: the chat did not open, a terminal tab instead: ${e instanceof Error ? e.message : String(e)}`);
        if (early !== undefined) refused("it opened in a terminal tab in the first window");
      }
    }
    if (hereOk && this.host.chatHere && this.host.folder?.() === o.dir) {
      try {
        const chat = await this.host.chatHere(o.id, session);
        this.host.log(`session ${session}: its conversation opens in the chat here (${o.id} in ${o.dir}, this window's folder)`);
        return this.watch(session, lane, chat, o.id, true);
      } catch (e) {
        const why = e instanceof Error ? e.message : String(e);
        // the window was closed meanwhile: a terminal tab would never show nor close there, and the session would stay taken and stopped
        if (!((await this.host.windowAnswers?.()) ?? true)) {
          this.host.log(`session ${session}: the chat did not open here: ${why}; this window does not answer any more (closed?), so the session is handed back`);
          // a chat that runs here all the same (a restored tab's) shows nowhere, and the session cannot go back while it runs
          const own = this.host.endOwnChat?.(o.id);
          if (own !== undefined) this.host.log(`session ${session}: its chat ran on in this window (process ${own}): ended`);
          await this.handover(session, own);
          await this.release(session);
          this.host.endLateChat?.(o.id, session, () => this.open.has(session) || this.opening.has(session));
          this.changed();
          return this.host.warn(`${lane}'s conversation did not open: its window stopped answering, so ${lane} was handed back`);
        }
        this.host.log(`session ${session}: the chat did not open here, a terminal tab instead: ${why}`);
      }
    }
    const title = web ? `${surface ?? lane} conversation` : lane;
    let tab: OpenedTab;
    try {
      tab = this.host.openTab({ title, tooltip: `${lane} · ${o.program} · ${o.dir}`, cwd: o.dir, program: o.program, args: o.args, ...(o.env ? { env: o.env } : {}) });
    } catch (e) {
      // the module ended the program in tmux for this tab: with no tab it goes back there, and the take ends as after a close
      const why = e instanceof Error ? e.message : String(e);
      this.host.log(`session ${session}: the tab did not open: ${why}`);
      await this.handover(session, undefined);
      await this.release(session);
      this.changed();
      return this.host.warn(`Can't open ${lane} in a tab: ${why}`);
    }
    this.host.log(`session ${session}: open in a tab here (${o.program} in ${o.dir})`);
    this.watch(session, lane, tab, o.id, false);
  }

  /** Keep a tab open here: its process remembered once known, its end handed back. */
  private watch(session: string, lane: string, tab: OpenedTab, mark: string, chat: boolean, elsewhere = false): void {
    this.open.set(session, tab);
    if (elsewhere) this.elsewhere.add(session);
    if (chat) this.chats.add(session);
    this.since.set(session, this.now());
    void tab.pid.then((pid) => {
      if (this.open.get(session) !== tab) return;
      // also when the process stays unknown: no longer opening, or its take would be refreshed with nobody there for good
      const early = this.starting.delete(session);
      if (pid === undefined) return;
      const start = this.host.startOf?.(pid);
      const r = { pid, mark, ...(start !== undefined ? { start } : {}) };
      this.procs.set(session, r);
      this.remember(session, { ...r, ...(chat ? { chat: true } : {}) });
      this.host.log(`session ${session}: the ${chat ? "chat" : "tab"} runs as process ${pid}`);
      // it runs: the long ttl now, not at the next tick (one slow refresh, and the sweep would end this conversation), also beside a
      // refresh that hangs
      const live = this.refreshing.get(session);
      if (early && live) void this.refreshOnce(session, live, true);
    }, () => undefined);
    tab.onClosed((exit) => void this.handBack(session, lane, tab, exit));
    this.startWatchdog();
    this.changed();
  }

  /** the presence watchdog's stop while it runs (only while views are open here) */
  private watchdogStop: (() => void) | undefined;
  private watchdogBusy = false;

  /** Look every WATCHDOG_MS whether a client is still present, while a conversation view is open here (with the host's presence and setting). */
  private startWatchdog(): void {
    if (this.watchdogStop || !this.host.presence || !this.host.leftOpenMs) return;
    this.watchdogStop = (this.host.every ?? every)(WATCHDOG_MS, () => void this.presenceLook());
  }
  private stopWatchdog(): void {
    this.watchdogStop?.();
    this.watchdogStop = undefined;
  }

  /**
   * One look of the watchdog: with no client for leftOpenMs, each view this window opened is ended when idle (as the sweep judges it:
   * the busy row or two activity samples), then handed back and released; a busy one is looked at again at the next tick. A client
   * back resets it (its last-seen time moves on). An ended view stays ended: reopening it is a click.
   * A conversation another window shows that has not answered for as long goes the same way, also while somebody is here: a window that
   * is gone for good says no more, and this one would hold its session for ever.
   */
  async presenceLook(): Promise<void> {
    if (this.open.size === 0) return this.stopWatchdog();
    const limit = this.host.leftOpenMs?.();
    const seen = this.host.presence?.();
    if (limit === undefined || seen === undefined || this.watchdogBusy) return;
    const away = () => this.now() - seen.since;
    for (const session of this.open.keys()) {
      if (this.openAt(session) !== "cut-off") this.cutSince.delete(session);
      else if (!this.cutSince.has(session)) this.cutSince.set(session, this.now());
    }
    const cutLong = (session: string): boolean => this.openAt(session) === "cut-off" && this.now() - (this.cutSince.get(session) ?? this.now()) >= limit;
    const nobody = (): boolean => {
      const p = this.host.presence?.() ?? seen;
      return !p.present && this.now() - p.since >= limit;
    };
    const due = (session: string): boolean => cutLong(session) || nobody();
    this.watchdogBusy = true;
    try {
      for (const [session, tab] of [...this.open]) {
        const p = this.procs.get(session);
        if (!p || this.closing.has(session) || !due(session)) continue;
        // its own window answers (over SSH it says when it does not): somebody may use it there, whatever became of this window
        const live = (): boolean => this.host.keepTakeWhileAway === true && this.openAt(session) === "elsewhere";
        if (live()) continue;
        if (await this.looksBusy(session, p.pid, "; looked at again at the next tick", "its conversation view here")) continue;
        if (live()) continue;
        // a client came back during the look, or the view closed meanwhile: nothing is ended
        if (this.open.get(session) !== tab || this.closing.has(session) || !due(session)) continue;
        // told so also when nobody was here for as long (this window lay in the background): what the person needs to know is the same
        if (this.openAt(session) === "cut-off") {
          this.host.log(`session ${session}: the window of its conversation does not answer${nobody() ? `, and no client here for ${Math.round(away() / 60_000)} min` : ` for ${Math.round(limit / 60_000)} min`}: ending the conversation (process ${p.pid})`);
          if (await this.endView(session, tab, p, "in a window that lost its connection", "terminal")) this.sayStopped(session);
          continue;
        }
        this.host.log(`session ${session}: no window client for ${Math.round(away() / 60_000)} min: ending the conversation view (process ${p.pid})`);
        // said where a person who comes back looks, not only in the log
        if (await this.endView(session, tab, p, "of this window's view (no window client)", "terminal")) this.host.status(`${session}: its conversation view was closed after ${Math.round(limit / 60_000)} min without a window client; open it again with a click`, { untilFront: true });
      }
    } finally {
      this.watchdogBusy = false;
    }
    if (this.open.size === 0) this.stopWatchdog();
  }

  /** End an idle view this window watches, hand its session back and drop the view; false when another window does that already. */
  private async endView(session: string, tab: OpenedTab, p: { pid: number; mark: string; start?: string }, whose: string, to: EndedChat["to"]): Promise<boolean> {
    this.closing.add(session);
    const ours = this.host.claimEnd?.(p.pid, p.start, { session, to }) ?? true;
    try {
      if (ours) await this.endLeft(session, [p], "", whose);
      else this.endedElsewhere(session);
      return ours;
    } finally {
      this.stopRefresh(session, "its conversation view ended");
      this.forget(session);
      this.drop(session);
      // its terminal shows the ended process: closed too (its close hands nothing back: it is no longer this window's view)
      if (ours) tab.close();
      this.changed();
    }
  }
  private sayStopped(session: string): void {
    this.host.status(`${session} is back in its terminal: its conversation window stopped answering`, { untilFront: true, many: manyStopped });
  }
  private endedElsewhere(session: string): void {
    this.host.log(`session ${session}: another window ends its conversation and hands it back: nothing is handed back or released here`);
  }
  /** Forget everything of a view that is no longer open here. */
  private drop(session: string): void {
    this.open.delete(session);
    this.chats.delete(session);
    this.chatWindows.delete(session);
    this.elsewhere.delete(session);
    this.cutOff.delete(session);
    this.cutSince.delete(session);
    this.waiting.delete(session);
    this.handedOld.delete(session);
    this.procs.delete(session);
    this.since.delete(session);
    this.closing.delete(session);
  }

  /** the sessions whose conversation in a cut-off window a click looks at now */
  private readonly freeing = new Set<string>();
  /**
   * Before a session opens here whose conversation runs on in a window that lost its connection: idle, it is ended and handed back
   * (true); busy, nothing opens and the person is told (false). `to`: where the click opens it. True as well when it is not such a conversation (any more).
   */
  async freeCutOff(session: string, lane: string, to: EndedChat["to"] = "terminal"): Promise<boolean> {
    const tell = (say: string): false => {
      this.host.log(`session ${session}: ${say}`);
      this.host.warn(say);
      return false;
    };
    // a second click while the first one looks: that one opens it, or says why not
    if (this.freeing.has(session)) return false;
    const tab = this.open.get(session);
    const p = this.procs.get(session);
    if (!tab || !p || this.openAt(session) !== "cut-off") return true;
    this.freeing.add(session);
    try {
      if (await this.looksBusy(session, p.pid, " (asked to open)", "in a window that lost its connection")) return tell(finishingTurn(lane));
      // it ended, or its window is back, during the look: nothing is ended
      if (this.open.get(session) !== tab || this.closing.has(session)) return tell(`${lane} is being handed back; open it again in a moment`);
      if (this.openAt(session) !== "cut-off") return tell(`${lane} is ${OPEN_ELSEWHERE}.`);
      if (!(await this.endView(session, tab, p, "in a window that lost its connection", to))) return tell(`${lane} is being handed back; open it again in a moment`);
      // that window can often not say it itself: VS Code may give up its connection to the extensions for good while the rest of it is
      // back. Said where the person looks next: here for a terminal, in the conversation's new window else (openTab)
      if (to === "terminal") this.host.notice?.(oldWindowText(lane));
      else this.oldWindows.add(session);
      return true;
    } finally {
      this.freeing.delete(session);
    }
  }

  /** Hand back to tmux (the act): closing the tab does the rest. */
  sendBack(session: string): void {
    this.open.get(session)?.close();
  }

  /** The tab closed: hand the session back to tmux and end the take; the kept wakes arrive as one look. */
  private async handBack(session: string, lane: string, tab: OpenedTab, exit: TabExit = { by: "closed" }): Promise<void> {
    // a view the watchdog ended (or another tab of the session since): nothing more to hand back
    if (this.closing.has(session) || this.open.get(session) !== tab) return;
    this.closing.add(session);
    try {
      const p = this.procs.get(session);
      if (p && this.host.claimEnd?.(p.pid, p.start) === false) {
        this.endedElsewhere(session);
        // the row said "window not answering" here: the person is told why it does not any more, as in the window that ended it
        if (this.cutOff.has(session) && p.start !== undefined && this.host.endedTo?.(p.pid, p.start) === "terminal") this.sayStopped(session);
        this.forget(session);
        return;
      }
      const seconds = Math.round((this.now() - (this.since.get(session) ?? this.now())) / 1000);
      const code = exit.code;
      if (exit.by === "unstarted") {
        this.host.log(`session ${session}: ${exit.waited ? "its window waited for a message, and none came before its tab or the window was closed" : "the chat did not start in the second window"} (no process resumed its conversation within ${seconds} s)`);
        const say = exit.waited ? `${lane} is back in its terminal: no message was sent in its conversation window.` : `${lane}'s chat did not start in the second window: it is back in tmux. The kton log has the details.`;
        if (this.host.info) this.host.info(say);
        else this.host.warn(say);
        // one that waited is the old window itself, or was seen to work
        if (this.handedOld.has(session) && !exit.waited) this.host.notice?.(oldWindowText(lane));
      } else this.host.log(`session ${session}: the ${this.chats.has(session) ? "chat" : "tab"} ${exit.by === "process" ? "ended by itself" : "was closed"} (exit ${code ?? "unknown"}, ${seconds} s open)`);
      // the program ended with an error at once and took the terminal with it: say so, or a tab that never started looks like nothing happened
      if (exit.by === "process" && code !== undefined && code !== 0 && seconds < QUICK_EXIT_S) this.host.warn(`${lane}'s tab ended right after it opened (exit ${code}): it is back in tmux. The kton log has the details.`);
      const pid = await tab.pid.catch(() => undefined);
      await this.handover(session, pid);
      const kept = await this.release(session);
      this.forget(session);
      this.host.status(kept > 0 ? `${lane} handed back · ${kept} ${kept === 1 ? "post" : "posts"} waited, it wakes once` : `${lane} handed back`);
    } finally {
      this.stopRefresh(session, "the tab closed");
      this.drop(session);
      if (this.open.size === 0) this.stopWatchdog();
      this.changed();
    }
  }

  /** Hand the session back to tmux once `pid` is gone: a terminal tab has no panel hook, so the shell does it itself. */
  private async handover(session: string, pid: number | undefined): Promise<void> {
    const c = this.calls();
    if (!c.sessionHandover) return;
    const h = await c.sessionHandover(session, pid).catch((e: unknown) => ({ ok: false as const, failed: true, refusal: { code: "error", reason: e instanceof Error ? e.message : String(e) } }));
    // the module refusing (a module that starts the session back in tmux itself refuses the hand back): the take is released as after
    // a hand back, with no message; a transport failure (the cockpit not reached) is logged as before
    if (h.ok) this.host.log(`session ${session}: handed back to tmux${pid !== undefined ? ` (after process ${pid})` : ""}`);
    else if ("failed" in h) this.host.log(`session ${session}: hand back to tmux was refused: ${h.refusal.reason}`);
    else this.host.log(`session ${session}: handover refused (${h.refusal.code}): the host starts it back itself`);
  }

  private remember(session: string, r: { pid: number; mark: string; start?: string }): void {
    const all = this.host.records?.get() ?? {};
    this.host.records?.set({ ...all, [session]: { ...r, ...(this.host.window !== undefined ? { window: this.host.window } : {}) } });
  }
  private forget(session: string): void {
    const all = this.host.records?.get();
    if (!all || !(session in all)) return;
    const { [session]: _gone, ...rest } = all;
    this.host.records?.set(rest);
  }

  /** End a take; the number of wakes the module says it kept (0 when it does not say). */
  private async release(session: string): Promise<number> {
    this.stopRefresh(session, "released");
    const c = this.calls();
    if (!c.sessionRelease) return 0;
    const r = await c.sessionRelease(session).catch((e: unknown) => ({ ok: false as const, refusal: { code: "error", reason: e instanceof Error ? e.message : String(e) } }));
    // a chat's second window: whether or not the release went through, the session is no longer this chat's
    const w = this.chatWindows.get(session);
    if (w) {
      try {
        w.cw.released({ session, dir: w.dir });
      } catch (e) {
        this.host.log(`session ${session}: the released marker was not written: ${e instanceof Error ? e.message : String(e)}`);
      }
    }
    if (!r.ok) {
      // a take that lapsed (no window client) is released already: said as that, not as a refusal
      this.host.log(/is not held/.test(r.refusal.reason) ? `session ${session}: released already (its take had lapsed)` : `session ${session}: release was refused: ${r.refusal.reason}`);
      return 0;
    }
    const kept = keptWakes(r.value);
    this.host.log(`session ${session}: released${kept > 0 ? ` (${kept} kept ${kept === 1 ? "wake" : "wakes"} follow)` : ""}`);
    return kept;
  }

  /** On window start: release the takes this identity still holds with no tab here that a window record shows (a window that closed with tabs open); a take made outside a window is left alone. */
  async releaseStale(held: ReadonlyMap<string, { by?: string; state: string }>): Promise<void> {
    const me = this.identity();
    const rec = this.host.records;
    let moved = false;
    // the conversations earlier windows (activations) recorded: never ended here. One whose terminal reconnected into this window
    // (a reload) is this window's again; one still running elsewhere is left (another window may hold it); one that is gone is
    // handed back and its take released (a dying window may not have finished its hand back)
    const all = rec?.earlier ? rec.earlier() : Object.entries(rec?.get() ?? {}).filter(([, r]) => !(r.window !== undefined && r.window === this.host.window)).map(([key, value]) => ({ from: value.window ?? "", key, value }));
    // a session a click looks at now (its left conversation) is left to that click: never adopted or released under it
    const earlier = all.filter((e) => !this.open.has(e.key) && !this.asked.has(e.key));
    // until this look is done, a click on one of these sessions opens nothing (a reload may still adopt it here)
    for (const e of earlier) this.adopting.add(e.key);
    // a record of an earlier activation leaves its file: the process is gone, or this window took it over into its own
    const drop = (from: string, session: string): void => {
      if (rec?.dropEarlier) rec.dropEarlier(from, session);
      else this.forget(session);
    };
    this.host.log(`session tabs: ${earlier.length} recorded from earlier windows${earlier.length ? `: ${earlier.map((e) => `${e.key} (process ${e.value.pid})`).join(", ")}` : ""}`);
    const running = new Set<string>();
    for (const { from, key: session, value: r } of earlier) {
      const h0 = held.get(session);
      // a chat that runs on over a reload (in its second window) is this window's again while its process runs
      const kept = r.chat && h0?.state === "held" && h0.by === me ? this.host.adoptChat?.(r.mark, r.pid, r.start) : undefined;
      if (kept) {
        this.host.log(`session ${session}: the chat a reload kept (process ${r.pid}) is open here again`);
        if (rec?.dropEarlier) rec.dropEarlier(from, session);
        this.watch(session, session, kept, r.mark, true, true);
        void this.startRefresh(session, me);
        moved = true;
        continue;
      }
      const state = this.host.processState?.(r.pid, r.mark, r.start) ?? "gone";
      // a process this host cannot read (no /proc) may still run: it is looked for like a live one, and never handed back
      if (state === "runs" || state === "unknown") {
        const how = state === "runs" ? "alive" : "its state cannot be read here";
        this.host.log(`session ${session}: conversation, process ${r.pid}: ${how}; looking for it among this window's terminals`);
        const here = r.chat ? undefined : await this.host.reconnected?.(r.pid, r.mark);
        if (here) {
          this.host.log(`session ${session}: conversation, process ${r.pid}: ${how}, reconnected in this window: adopted`);
          if (rec?.dropEarlier) rec.dropEarlier(from, session);
          this.watch(session, session, here, r.mark, false);
          // the take this window held before the reload: refreshed again from here (another owner's is not refreshed)
          if (h0?.state === "held" && h0.by === me) void this.startRefresh(session, me);
        } else {
          this.host.log(`session ${session}: left running: conversation, process ${r.pid}, ${state === "runs" ? "alive but not in this window (another window may hold it)" : "its state cannot be read here, not in this window: left as it is"}`);
          running.add(session);
          this.leftRunning.set(session, r);
        }
        moved = true;
        continue;
      }
      this.host.log(`session ${session}: conversation, process ${r.pid}: ${state === "gone" ? "gone" : "the pid runs something else now"}: handed back`);
      // the take still held by this window: the closing window did not finish its hand back, so it is done now; waiting on the pid
      // only while it was that tab's (a reused pid is not waited on)
      const h = held.get(session);
      if (h?.state === "held" && h.by === me) await this.handover(session, state === "other" ? undefined : r.pid);
      // a chat the reload did not keep: its second window must not open it any more
      const dir = r.chat ? this.host.dirs?.get(session) : undefined;
      if (dir !== undefined) this.host.chat?.()?.released({ session, dir });
      drop(from, session);
      moved = true;
    }
    // the sessions a window of this person recorded: an earlier activation's or a closed window's record, or this activation's own
    const recorded = new Set<string>([...all.map((e) => e.key), ...Object.keys(rec?.get() ?? {})]);
    for (const [session, h] of held) {
      // a take whose conversation still runs elsewhere is not released under it
      if (h.state !== "held" || h.by !== me || this.open.has(session) || running.has(session) || this.asked.has(session)) continue;
      // a take no window record shows was made outside a window (the command line, another tool): it is the person's own, left alone
      if (!recorded.has(session)) {
        if (!this.leftAlone.has(session)) {
          this.leftAlone.add(session);
          this.host.log(`session ${session}: held by ${h.by} outside this window (no window record): left as it is`);
        }
        continue;
      }
      await this.release(session);
      this.host.log(`session ${session}: a take this window left was released`);
      moved = true;
    }
    if (moved) this.changed();
    // the adoption window has passed: what a closed window left and nobody adopted is ended now
    this.adoptionOver = true;
    this.adopting.clear();
    await this.sweepClosed(held, true);
  }

  /**
   * A conversation another window opened after this one started, whose own window lost its connection: this window's too from now on, as at
   * a start (releaseStale), so its row offers the way back in. Not in a window that does not answer itself: it may be that very one.
   */
  private adoptCutOff(held: ReadonlyMap<string, { by?: string; state: string }>): void {
    const rec = this.host.records;
    if (!rec?.earlier || !this.host.viewAway || this.host.presence?.().present === false) return;
    const me = this.identity();
    for (const { from, key: session, value: r } of rec.earlier()) {
      const h = held.get(session);
      if (!r.chat || h?.state !== "held" || h.by !== me || this.open.has(session) || this.asked.has(session) || this.opening.has(session) || !this.host.viewAway(r.pid)) continue;
      this.adoptShown(from, session, r, "its window lost its connection");
    }
  }
  /** Watch a conversation another window shows, and refresh its take; false when its process does not run it any more. */
  private adoptShown(from: string, session: string, r: TabRecords[string], why: string): boolean {
    const tab = this.host.adoptChat?.(r.mark, r.pid, r.start);
    if (!tab) return false;
    this.host.log(`session ${session}: conversation, process ${r.pid}, opened by window ${from}: ${why}: watched here too`);
    this.leftRunning.delete(session);
    this.host.records?.dropEarlier?.(from, session);
    this.watch(session, session, tab, r.mark, true, true);
    void this.startRefresh(session, this.identity());
    return true;
  }

  /** the takes the start left alone because no window record shows them (logged once each) */
  private readonly leftAlone = new Set<string>();
  /** the recorded conversations have each been adopted or not (their adoption window passed) */
  private adoptionOver = false;
  /** the sessions whose earlier windows' records the start is still looking at (a reload may adopt them here) */
  private readonly adopting = new Set<string>();
  /** when the closed windows' conversations were last looked at */
  private sweptAt: number | undefined;
  private sweeping = false;
  /** the idle looks in a row at each closed window's conversation, by record (window, session, pid): a count never carries over to another record of the session */
  private readonly idleLooks = new Map<string, number>();

  /**
   * The conversations other activations recorded whose window is gone (heartbeat older than STALE_MS, or it said closing) and
   * that nobody adopted: each process still running its conversation is ended (SIGTERM, waited for up to END_WAIT_MS), then handed
   * back and its take released, as a tab close does; never while it is busy (a turn would be cut: it waits for the next look). A live
   * window's are left, and a chat whose own window answers is watched here from now on. Only after the adoption window; at most every SWEEP_MS unless `now`.
   */
  async sweepClosed(held: ReadonlyMap<string, { by?: string; state: string }>, now = false): Promise<void> {
    const rec = this.host.records;
    if (!rec?.earlier || !this.adoptionOver || this.sweeping) return;
    this.adoptCutOff(held);
    const t = this.now();
    if (!now && this.sweptAt !== undefined && t - this.sweptAt < (this.host.lookMs?.() ?? SWEEP_MS)) return;
    this.sweptAt = t;
    this.sweeping = true;
    let moved = false;
    const seen = new Set<string>();
    // the sessions a closed window's running conversation still holds after this look (the rows say so)
    const leftHeld = new Set<string>();
    try {
      for (const e of rec.earlier()) {
        const { from, key: session, value: r } = e;
        const lk = `${from} ${session} ${r.pid}`;
        seen.add(lk);
        if (this.open.has(session) || this.asked.has(session)) continue;
        this.lookingAt = session;
        if (!windowLeft(e, t)) {
          this.host.log(
            e.closing
              ? `session ${session}: left running: conversation, process ${r.pid}: window ${from} closed at ${e.alive ?? "?"}, a reload may still adopt it`
              : `session ${session}: left running: conversation, process ${r.pid}: window ${from} is alive (heartbeat ${e.alive ?? "never"})`,
          );
          continue;
        }
        const state = this.host.processState?.(r.pid, r.mark, r.start) ?? "gone";
        // never gone and never idle: what this host cannot read (no /proc) is neither ended nor handed back nor released. Its record
        // goes all the same: the adoption window has passed and nothing could be ended here, so keeping it would only pile up
        if (state === "unknown") {
          this.host.log(`session ${session}: left as it is: conversation, process ${r.pid} (closed window ${from}): its state cannot be read here; its record is dropped`);
          this.leftRunning.delete(session);
          rec.dropEarlier?.(from, session);
          moved = true;
          continue;
        }
        if (state === "runs") {
          // its own window answers (over SSH it says when it does not): somebody may use it there. It is not ended, and its take must go
          // on being refreshed
          const h = held.get(session);
          const shown = r.chat === true && this.host.keepTakeWhileAway === true && this.host.viewAway?.(r.pid) === false && h?.state === "held" && h.by === this.identity();
          if (shown && this.adoptShown(from, session, r, "that window is gone, its own answers")) {
            this.idleLooks.delete(lk);
            moved = true;
            continue;
          }
          if (await this.looksBusy(session, r.pid, "; looked at again later")) {
            this.idleLooks.delete(lk);
            leftHeld.add(session);
            continue;
          }
          // ended only after IDLE_LOOKS idle looks in a row, each on its own look (a turn may start between two)
          const idle = (this.idleLooks.get(lk) ?? 0) + 1;
          if (idle < IDLE_LOOKS) {
            this.idleLooks.set(lk, idle);
            leftHeld.add(session);
            this.host.log(`session ${session}: idle ${idle} of ${IDLE_LOOKS} (process ${r.pid}): looked at again later`);
            continue;
          }
          this.idleLooks.delete(lk);
          this.host.log(`session ${session}: idle ${idle} of ${IDLE_LOOKS}: ending (process ${r.pid})`);
          await this.endLeft(session, [r]);
        } else {
          this.host.log(`session ${session}: conversation, process ${r.pid} (closed window ${from}): ${state === "gone" ? "gone" : "the pid runs something else now"}: handed back`);
          const h = held.get(session);
          if (h?.state === "held" && h.by === this.identity()) {
            await this.handover(session, state === "other" ? undefined : r.pid);
            await this.release(session);
          }
        }
        this.leftRunning.delete(session);
        rec.dropEarlier?.(from, session);
        moved = true;
      }
      // a record that went (adopted, dropped) takes its count with it
      for (const k of [...this.idleLooks.keys()]) if (!seen.has(k)) this.idleLooks.delete(k);
      rec.pruneClosed?.();
      if ([...leftHeld].sort().join(" ") !== [...this.leftHeld].sort().join(" ")) moved = true;
      this.leftHeld = leftHeld;
    } finally {
      this.sweeping = false;
      this.lookingAt = undefined;
    }
    if (moved) this.changed();
  }

  /** the sessions a closed window's running conversation held at the last look (the row says so) */
  private leftHeld = new Set<string>();
  /** the sessions whose left conversation a click looks at now: the sweep leaves them alone meanwhile */
  private readonly asked = new Set<string>();
  /** the session the sweep looks at now: a click on it waits for that look */
  private lookingAt: string | undefined;

  /**
   * Whether a conversation a closed window left still runs and holds the session: as of the last look at them, or, on a session the
   * module's list says is taken (`taken`), its records now (before any look).
   */
  heldByLeft(session: string, taken = false): boolean {
    if (this.open.has(session)) return false;
    return this.leftHeld.has(session) || (taken && this.runningOf(session).some((x) => x.gone));
  }

  /** The conversation processes of a session earlier windows recorded that still run (checked now), and whether each one's window is gone. */
  private runningOf(session: string): Array<{ from: string; value: TabRecords[string]; gone: boolean }> {
    const rec = this.host.records;
    if (!rec?.earlier) return [];
    const t = this.now();
    return rec
      .earlier()
      .filter((e) => e.key === session && (this.host.processState?.(e.value.pid, e.value.mark, e.value.start) ?? "gone") === "runs")
      .map((e) => ({ from: e.from, value: e.value, gone: windowGone(e, t) }));
  }

  /**
   * Before a session is shown in a terminal: a conversation a closed window left that still runs holds it, and an attach would find no
   * session. That conversation is looked at now, by the sweep's rules but for the idle count: busy, nothing opens and the person is
   * told (false); idle, it is ended, handed back and released, and the terminal opens (true). A session the module's list says is
   * taken (`taken`: its take's words, "taken by you") has no tmux session either: with no such conversation (none recorded, its window
   * still alive, or a state that cannot be read here) nothing attaches and the person is told (false). Not taken and none: true.
   */
  async freeLeft(session: string, lane: string, taken?: string): Promise<boolean> {
    if (this.open.has(session)) return true;
    const left = await this.settleLeft(session, lane, " (asked to open)");
    if (left.is === "stop") return false;
    if (left.is === "ended" || taken === undefined) return true;
    const say = `${lane} is open as a conversation (${taken}); open that, or hand it back first`;
    this.host.log(`session ${session}: nothing attached: ${say}`);
    this.host.warn(say);
    return false;
  }

  /**
   * The conversation processes of a session earlier windows left that still run, before this window shows or starts it: none
   * ("none"); one whose window is still alive, never ended ("alive"); all of closed windows and idle: ended, the session handed back
   * and released ("ended"); otherwise nothing is done ("stop", the person told when `say` is set): a turn runs in one, the sweep or
   * another click is at it, the start still looks for it among this window's terminals, or it became this window's tab (shown).
   */
  private async settleLeft(session: string, lane: string, why: string): Promise<{ is: "none" | "ended" } | { is: "alive"; pid: number } | { is: "stop"; say?: string }> {
    const rec = this.host.records;
    if (!rec?.earlier) return { is: "none" };
    // a second click while the first one looks: that one opens it, or says why not
    if (this.asked.has(session)) return { is: "stop" };
    const tell = (say: string): { is: "stop"; say: string } => {
      this.host.log(`session ${session}: ${say}`);
      this.host.warn(say);
      return { is: "stop", say };
    };
    // the start still looks for its conversation among this window's terminals (a reload adopts it): nothing is ended under that look
    if (!this.adoptionOver && this.adopting.has(session)) return tell(`${lane}'s conversation from an earlier window may still reconnect here; open it again in a moment`);
    const wait = this.host.wait ?? ((ms: number) => new Promise<void>((res) => setTimeout(res, ms)));
    for (let w = 0; this.lookingAt === session && w < SAMPLE_GAP_MS + END_WAIT_MS + 5000; w += 200) await wait(200);
    // the sweep is still at it (ending it, or handing it back, which waits for a slow process or cockpit): this click leaves it
    // to the sweep, so the conversation is never ended or handed back twice (kton-review on #836)
    if (this.lookingAt === session) return tell(`${lane} is being handed back from a closed window's conversation; open it again in a moment`);
    // another click took it while this one waited: that one opens it, or says why not
    if (this.asked.has(session)) return { is: "stop" };
    if (this.open.has(session)) {
      this.focus(session);
      return { is: "stop" };
    }
    const runs = this.runningOf(session);
    if (runs.length === 0) return { is: "none" };
    const live = runs.find((x) => !x.gone);
    if (live) return { is: "alive", pid: live.value.pid };
    this.asked.add(session);
    try {
      for (const x of runs) {
        if (await this.looksBusy(session, x.value.pid, why)) {
          if (!this.leftHeld.has(session)) {
            this.leftHeld.add(session);
            this.changed();
          }
          return tell(finishingTurn(lane));
        }
      }
      this.host.log(`session ${session}: idle: ending (process ${runs.map((x) => x.value.pid).join(", ")})${why}`);
      await this.endLeft(session, runs.map((x) => x.value), why);
      this.leftRunning.delete(session);
      this.leftHeld.delete(session);
      for (const x of runs) rec.dropEarlier?.(x.from, session);
      this.changed();
      return { is: "ended" };
    } finally {
      this.asked.delete(session);
    }
  }

  /** Whether a closed window's conversation is busy now: its row says busy, or its process tree over SAMPLE_GAP_MS (logged either way). */
  private async looksBusy(session: string, pid: number, then: string, whose = "left by a closed window"): Promise<boolean> {
    if (this.host.busy?.(session)) {
      this.host.log(`session ${session}: waiting: busy (process ${pid}; its row says busy), ${whose}${then}`);
      return true;
    }
    // what the process tree does over SAMPLE_GAP_MS: a turn reads, writes, computes or runs a tool
    const first = this.host.sampleActivity?.(pid);
    if (!first) return false;
    await (this.host.wait ?? ((ms: number) => new Promise<void>((res) => setTimeout(res, ms))))(SAMPLE_GAP_MS);
    const second = this.host.sampleActivity?.(pid);
    if (!second) return false;
    const act = activityBetween(first, second);
    if (act.busy) {
      this.host.log(`session ${session}: waiting: busy (process ${pid}; ${act.text}), ${whose}${then}`);
      return true;
    }
    this.host.log(`session ${session}: idle (process ${pid}; ${act.text}), ${whose}`);
    return false;
  }

  /** End a closed window's idle conversation processes (each only while it runs it), wait for them, then hand the session back once and release the take. */
  private async endLeft(session: string, rs: ReadonlyArray<{ pid: number; mark: string; start?: string }>, why = "", whose = "left by a closed window"): Promise<void> {
    let waitPid: number | undefined;
    const notEnded: number[] = [];
    for (const r of rs) {
      const ended = this.host.endProcess?.(r.pid, r.mark, r.start) ?? "other";
      if (ended === "other") notEnded.push(r.pid);
      else if (ended === "ended" && !(await this.untilEnded(r.pid, r.mark, r.start))) {
        this.host.log(`session ${session}: process ${r.pid} still runs ${END_WAIT_MS / 1000} s after SIGTERM: the hand back waits for it`);
        waitPid = r.pid;
      }
    }
    // released first, then handed back: the handover refuses (session.held) while the view's process is still alive, so it comes once
    // that process is gone; with no take and no live view it starts the lane in its tmux pane with its history and its kept wakes
    await this.release(session);
    await this.handover(session, waitPid);
    // a process that was not ours to end (its command line does not name the conversation, or processes cannot be read) is said so
    const ended = rs.map((r) => r.pid).filter((pid) => !notEnded.includes(pid));
    const said = [ended.length ? `ended a conversation ${whose} (process ${ended.join(", ")})` : "", notEnded.length ? `did not end process ${notEnded.join(", ")} (its command line does not name the conversation)` : ""].filter(Boolean).join("; ");
    this.host.log(`session ${session}: ${said}, handed back${why}`);
  }

  /** Wait until an ended process no longer runs its conversation, at most END_WAIT_MS: false when it still does. */
  private async untilEnded(pid: number, mark: string, start?: string): Promise<boolean> {
    const wait = this.host.wait ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
    for (let waited = 0; ; waited += 200) {
      if ((this.host.processState?.(pid, mark, start) ?? "gone") !== "runs") return true;
      if (waited >= END_WAIT_MS) return false;
      await wait(200);
    }
  }

  /**
   * Refresh the take of `session` (made as `as`) every REFRESH_MS, the first at once, when the module has session.take-refresh; nothing
   * without it. Its start and stop are logged once each, every failed refresh once; a refresh that worked is not logged.
   */
  private startRefresh(session: string, as: string): Promise<string | undefined> {
    const c = this.calls();
    if (!c.sessionTakeRefresh || !c.sessionTakeRefreshAvailable || this.refreshing.has(session) || this.refreshWanted.has(session)) return Promise.resolve(undefined);
    const token = {};
    this.refreshWanted.set(session, token);
    // a cockpit that could not be asked is not one without the feature: the refresh asks again, and says why when it fails
    return c.sessionTakeRefreshAvailable().catch(() => true).then(async (ok) => {
      if (this.refreshWanted.get(session) !== token) return "the window closes";
      this.refreshWanted.delete(session);
      if (!ok) return undefined;
      const r: Refresh = { as, stop: () => undefined as void, busy: false, lapsed: false, unsure: false };
      this.refreshing.set(session, r);
      r.stop = (this.host.every ?? every)(REFRESH_MS, () => {
        this.lookCutOff(session);
        this.lookWaits(session);
        void this.refreshOnce(session, r);
      });
      this.host.log(`session ${session}: refreshing its take every ${REFRESH_MS / 1000} s (ttl ${this.starting.has(session) ? `${STARTING_TTL_S} s until its conversation runs, then ` : ""}${TAKE_TTL_S} s, as ${as})`);
      // a cockpit that is busy for a moment is asked once more
      const why = await this.refreshOnce(session, r);
      return why === undefined || this.refreshing.get(session) !== r ? why : this.refreshOnce(session, r);
    });
  }

  /**
   * Whether the take is still refreshed: a client shows this window now (the host's presence: heartbeat file, else window state), or
   * none has for less than leftOpenMs (the watchdog ends and releases the view then, so the take never lapses first). No signal: yes.
   */
  private present(): boolean {
    const seen = this.host.presence?.();
    if (!seen || seen.present) return true;
    const limit = this.host.leftOpenMs?.();
    return limit !== undefined && this.now() - seen.since < limit;
  }

  /**
   * One refresh: a take gone or another owner's stops refreshing and the rows are read again; any other failure is tried again at the
   * next tick. With no client present nothing is sent (the take lapses; said once per lapse); the first refresh after one that the
   * module refuses says the view lost the lane, and refreshing stops (a click opens it again). Answers why the take was not refreshed.
   */
  private async refreshOnce(session: string, r: Refresh, beside = false): Promise<string | undefined> {
    // called on the transport, never as a detached function: a class transport (the cockpit CLI's) reads `this` inside
    const c = this.calls();
    if (!c.sessionTakeRefresh || (r.busy && !beside)) return undefined;
    if (this.refreshing.get(session) !== r) return r.ended;
    // (while it opens, and once as soon as it runs, it is refreshed in any case: the click was a client, and an open under a take that cannot lapse leaves a stopped session)
    if (!beside && !this.starting.has(session) && !this.present() && !(this.host.keepTakeWhileAway && this.procs.has(session))) {
      if (!r.lapsed) this.host.log(`session ${session}: no window client: the take is not refreshed and lapses`);
      r.lapsed = true;
      r.unsure = true;
      // the watchdog looks now rather than at its next tick: an idle view is ended and released at once
      void this.presenceLook();
      return undefined;
    }
    r.lapsed = false;
    r.busy = true;
    let out: Outcome<unknown>;
    try {
      // conversation: a take made before the module knew the mark gets it at its next refresh
      out = await c.sessionTakeRefresh(session, r.as, this.starting.has(session) ? STARTING_TTL_S : TAKE_TTL_S, true);
    } catch (e) {
      if (this.refreshing.get(session) === r) this.host.log(`session ${session}: take refresh failed, tried again in ${REFRESH_MS / 1000} s: ${e instanceof Error ? e.message : String(e)}`);
      return e instanceof Error ? e.message : String(e);
    } finally {
      r.busy = false;
    }
    if (this.refreshing.get(session) !== r) return r.ended;
    if (out.ok) {
      r.unsure = false;
      return undefined;
    }
    const { code, reason } = out.refusal;
    if (r.unsure && code !== SESSION_OPEN_UNAVAILABLE) {
      // the take lapsed while no client was here, and the module handed the lane back meanwhile: said once, never asked again in a loop
      this.host.log(`session ${session}: take refresh refused after the take lapsed (${code}): ${reason}`);
      this.stopRefresh(session, "the take lapsed while no window client was present");
      this.host.warn(`${session}'s conversation view lost the lane while no window client was present: it is back in its terminal. Open it again with a click.`);
      this.changed();
      return reason;
    }
    if (TAKE_GONE.has(code)) {
      this.host.log(`session ${session}: take refresh refused (${code}): ${reason}`);
      this.stopRefresh(session, code === "session.not-held" ? "the take is gone" : "the take is another owner's");
      this.changed();
      return reason;
    }
    if (code === SESSION_OPEN_UNAVAILABLE) {
      this.host.log(`session ${session}: take refresh refused (${code}): ${reason}`);
      this.stopRefresh(session, "this cockpit does not refresh takes");
      return undefined;
    }
    this.host.log(`session ${session}: take refresh refused (${code}), tried again in ${REFRESH_MS / 1000} s: ${reason}`);
    return reason;
  }

  /** Stop refreshing the take of `session` (logged once, when it was refreshed). */
  private stopRefresh(session: string, why: string): void {
    this.starting.delete(session);
    this.refreshWanted.delete(session);
    const r = this.refreshing.get(session);
    if (!r) return;
    this.refreshing.delete(session);
    r.ended = why;
    r.stop();
    this.host.log(`session ${session}: stopped refreshing its take (${why})`);
  }

  /** Stop refreshing every take (the window goes, or the workbench is rebuilt); the takes stay as they are. */
  stopRefreshing(why = "the window closes"): void {
    for (const s of [...this.refreshWanted.keys()]) this.refreshWanted.delete(s);
    for (const s of [...this.refreshing.keys()]) this.stopRefresh(s, why);
  }

  /** Whether this window refreshes the take of `session` now. */
  isRefreshing(session: string): boolean {
    return this.refreshing.has(session);
  }

  /**
   * A rebuild of the workbench in the same window hands every open tab back, silently: the tab's process is ended (only while it
   * still runs that conversation; it was started in this activation). A window that goes (deactivate) never calls this: a reload
   * reconnects the tab and the next start adopts it.
   */
  dispose(): void {
    this.stopRefreshing("the workbench is rebuilt");
    this.stopWatchdog();
    for (const [session, tab] of this.open) {
      // a chat stays: it runs in its own window (the next start takes it up again by its pid and start time)
      if (this.chats.has(session)) continue;
      const p = this.procs.get(session);
      const ended = p ? this.host.endProcess?.(p.pid, p.mark, p.start) : undefined;
      if (p && ended) this.host.log(`session ${session}: the window closes: its tab process ${p.pid} ${ended === "ended" ? "was ended" : ended === "gone" ? "was gone already" : "now runs something else, left alone"}`);
      tab.close();
    }
  }
}

/** A take refreshed now: its owner, the timer's stop, a refresh running, whether its lapse was said, and whether a lapse may have ended it. */
interface Refresh {
  as: string;
  stop: () => void;
  busy: boolean;
  lapsed: boolean;
  unsure: boolean;
  /** why it was stopped, once it is */
  ended?: string;
}

/** An interval timer that does not keep the process alive; the returned function stops it. */
function every(ms: number, f: () => void): () => void {
  const t = setInterval(f, ms);
  (t as { unref?: () => void }).unref?.();
  return () => clearInterval(t);
}

/** The wakes a release says it kept: a count field, or the kept wakes of the sessions it freed; 0 when it says nothing. */
export function keptWakes(v: unknown): number {
  if (Array.isArray(v)) return v.reduce((n: number, s) => n + keptWakes(s), 0);
  const o = v as Record<string, unknown> | null;
  if (!o || typeof o !== "object") return 0;
  for (const k of ["kept", "wakes", "pending"]) {
    const x = o[k];
    if (typeof x === "number") return x;
    if (Array.isArray(x)) return x.length;
    // the module's release (cockpit-runtime 11.12.): {"released": node, "free": [sessions], "kept": {session: n}}
    if (x && typeof x === "object") return Object.values(x as Record<string, unknown>).reduce((n: number, v) => n + (typeof v === "number" ? v : 0), 0);
  }
  const s = o["sessions"];
  return Array.isArray(s) ? keptWakes(s) : 0;
}
