// Told when a lane gets a message (the workgroup view's point 7): a message that was not there at the previous read of the inbox's
// queries, for a lane (its area routes to it: lane-routes.ts), shows a toast `<lane>: <title> (from <x>)` with Open, which opens that
// lane's terminal as a click on its row does. A lane named in kton.sessions.bringForward opens its terminal at once instead. A lane whose
// session is stopped (its Sessions row's state) is never attached: Open says `<lane> is stopped` with Start (the row's Start),
// and a lane brought forward gets the toast with Start in place of Open (no terminal). The window's
// first read is the baseline: nothing is told for what was already there. One toast per message at most; more than BURST at once
// become one toast `N new messages` with Open Inbox. Which messages count is the caller's: those the window shows (its areas).
//
// Pure (no VS Code).
import { messageLabel, type Row } from "../ui/queries.js";

/** More new messages than this at once are one toast. */
export const BURST = 3;

export interface LaneNoticeHost {
  /** a toast with one button; `run` when it is chosen */
  toast(text: string, button: string, run: () => void): void;
  /** open a lane's terminal (as a click on its row) */
  openLane(lane: string): void;
  /** the lane's state as its Sessions row says (the module's state column); undefined: no row, or no state */
  stateOfLane?(lane: string): "running" | "not-started" | undefined;
  /** whether the lane's Sessions row offers Start */
  canStart?(lane: string): boolean;
  /** the lane's Sessions row's Start (as its button) */
  startLane?(lane: string): void;
  /** a message without a button */
  info?(text: string): void;
  openInbox(): void;
  /** kton.sessions.bringForward: the lane names whose terminal opens at once */
  bringForward(): readonly string[];
  /** kton.sessions.notifyNewMessages: false: a new message shows no toast (its row, count and log line stay); absent: it does */
  tells?(): boolean;
  log(line: string): void;
}

/** The toast's text of one message: `<lane>: <title> (from <x>)`. */
export function noticeText(lane: string, m: Row): string {
  return `${lane}: ${messageLabel(m)} (from ${m["from"] || "?"})`;
}

export class LaneNotices {
  /** the message ids seen; undefined before the first read */
  private seen: Set<string> | undefined;
  constructor(private readonly host: LaneNoticeHost) {}

  /**
   * A read of the inbox: the open messages by lane, all of them (so a surface switch never makes old ones new), and which the window
   * hears (its surface's areas). `open`: every open message, a lane's or not: all are seen from now on, so a message that becomes a
   * lane's later (its area's route came after it) is never told as new. Returns how many were new.
   */
  update(byLane: ReadonlyMap<string, readonly Row[]>, hears: (m: Row) => boolean = () => true, open: readonly Row[] = []): number {
    const all = [...byLane].flatMap(([lane, ms]) => ms.map((m) => ({ lane, m, id: m["msg"] ?? "" }))).filter((x) => x.id !== "");
    const others = open.map((m) => m["msg"] ?? "").filter((id) => id !== "");
    if (!this.seen) {
      this.seen = new Set([...all.map((x) => x.id), ...others]);
      this.host.log(`lane messages: ${this.seen.size} open at the first read (no toast for them)`);
      return 0;
    }
    const fresh = all.filter((x) => !this.seen?.has(x.id));
    for (const x of fresh) this.seen.add(x.id);
    for (const id of others) this.seen.add(id);
    const heard = fresh.filter((x) => hears(x.m));
    if (heard.length < fresh.length) this.host.log(`lane messages: ${fresh.length - heard.length} new outside this window's surface (not told)`);
    if (!heard.length) return fresh.length;
    const forward = new Set(this.host.bringForward());
    const opened = new Set<string>();
    const told = heard.filter((x) => {
      if (!forward.has(x.lane)) return true;
      if (this.notStarted(x.lane)) {
        this.host.log(`lane message for ${x.lane} (bringForward): ${x.m["title"] ?? ""} (${x.id}): stopped: toast with ${this.startable(x.lane) ? "Start" : "Open"}`);
        return true;
      }
      this.host.log(`lane message for ${x.lane} (bringForward): ${x.m["title"] ?? ""} (${x.id}); its terminal opens`);
      if (!opened.has(x.lane)) {
        opened.add(x.lane);
        this.host.openLane(x.lane);
      }
      return false;
    });
    if (told.length && this.host.tells?.() === false) {
      this.host.log(`lane messages: ${told.length} new (${told.map((x) => `${x.lane}: ${x.id}`).join(", ")}): no toast (kton.sessions.notifyNewMessages is off)`);
      return fresh.length;
    }
    if (told.length > BURST) {
      this.host.log(`lane messages: ${told.length} new at once (${told.map((x) => `${x.lane}: ${x.id}`).join(", ")}): one toast`);
      this.host.toast(`${told.length} new messages`, "Open Inbox", () => this.host.openInbox());
    } else
      for (const x of told) {
        this.host.log(`lane message for ${x.lane}: ${x.m["title"] ?? ""} (${x.id}): toast`);
        // a stopped lane: its toast starts it (the row's Start); Open would attach nothing
        if (this.notStarted(x.lane) && this.startable(x.lane)) this.host.toast(noticeText(x.lane, x.m), "Start", () => this.start(x.lane));
        else this.host.toast(noticeText(x.lane, x.m), "Open", () => this.open(x.lane));
      }
    return fresh.length;
  }

  /**
   * Open a lane (a toast's Open): its terminal when it runs; a stopped lane is never attached: a message
   * `<lane> is stopped` with Start (when its row offers Start; else the message alone).
   */
  open(lane: string): void {
    if (!this.notStarted(lane)) {
      this.host.openLane(lane);
      return;
    }
    const text = `${lane} is stopped`;
    if (this.startable(lane)) {
      this.host.log(`lane ${lane}: Open: stopped: message with Start`);
      this.host.toast(text, "Start", () => this.start(lane));
    } else {
      this.host.log(`lane ${lane}: Open: stopped, and its row offers no Start: message`);
      this.host.info?.(text);
    }
  }

  private start(lane: string): void {
    this.host.log(`lane ${lane}: Start chosen on its message`);
    this.host.startLane?.(lane);
  }
  private notStarted(lane: string): boolean {
    return this.host.stateOfLane?.(lane) === "not-started";
  }
  private startable(lane: string): boolean {
    return !!this.host.startLane && (this.host.canStart?.(lane) ?? false);
  }
}

/** The toast of a lane whose conversation view is open here and has kept wakes: `<lane>: N new, type check`. */
export function conversationNoticeText(lane: string, n: number): string {
  return `${lane}: ${n} new, type check`;
}

/** One session row as the conversation notice reads it. */
export interface ConversationRow {
  readonly session: string;
  /** the row's label, else its session */
  readonly lane: string;
  /** the module's status word ("" when the list has none) */
  readonly status: string;
  /** the kept wakes */
  readonly pending: number;
  /** this window's conversation view holds the session (its tab is open here) */
  readonly here: boolean;
}

/**
 * Told when a lane open in this window's conversation view gets new messages it hasn't been given (the module's `pending`, while its
 * status is `conversation` or `held` and this window's tab holds it): one information toast `<lane>: N new, type check` per rise of the count, never on every read, never when
 * it stays or drops. A drop lowers the mark (the lane was given them: the next new one is told); a lane that leaves the conversation
 * here (another status, or another window's view) forgets its mark; a lane absent from one read keeps it. Nothing is typed into the conversation. Pure (no VS Code).
 */
export class ConversationNotices {
  /** session → the count last told (or lowered to) */
  private readonly told = new Map<string, number>();
  constructor(private readonly host: { info(text: string): void; /** kton.sessions.notifyNewMessages: false: no toast, a log line; absent: told */ tells?(): boolean; log(line: string): void }) {}

  /** A read of the session rows: returns how many toasts were shown. */
  update(rows: readonly ConversationRow[]): number {
    let n = 0;
    // a lane absent from this read keeps its mark: each session tree reads its own rows, and a person may place the tree twice, so
    // another tree's read must not reset it (that would toast on every poll); a lane forgets its mark only by leaving the conversation
    for (const r of rows) {
      // held: the module's word for a view in a terminal tab (its conversation word is the editor's panel); `here` says it is ours
      if (!r.here || (r.status !== "conversation" && r.status !== "held")) {
        this.told.delete(r.session);
        continue;
      }
      const last = this.told.get(r.session) ?? 0;
      if (r.pending <= last) {
        this.told.set(r.session, r.pending);
        continue;
      }
      this.told.set(r.session, r.pending);
      if (this.host.tells?.() === false) {
        this.host.log(`session ${r.session}: ${r.pending} new while its conversation is open here: no toast (kton.sessions.notifyNewMessages is off)`);
        continue;
      }
      this.host.log(`session ${r.session}: ${r.pending} new while its conversation is open here (${last} told before): toast`);
      this.host.info(conversationNoticeText(r.lane, r.pending));
      n++;
    }
    return n;
  }
}
