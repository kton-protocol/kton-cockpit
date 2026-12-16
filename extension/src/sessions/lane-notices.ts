// Told when a lane gets a message (the workgroup view's point 7): a message that was not there at the previous read of the inbox's
// queries, for a lane (its area routes to it: lane-routes.ts), shows a toast `<lane>: <title> (from <x>)` with Open, which opens that
// lane's terminal as a click on its row does. A lane named in kton.sessions.bringForward opens its terminal at once instead. The window's
// first read is the baseline: nothing is told for what was already there. One toast per message at most; more than BURST at once
// become one toast `N new messages` with Open Inbox. Which messages count is the caller's: those the window shows (its areas).
//
// Pure (no VS Code).
import type { Row } from "../ui/queries.js";

/** More new messages than this at once are one toast. */
export const BURST = 3;

export interface LaneNoticeHost {
  /** a toast with one button; `run` when it is chosen */
  toast(text: string, button: string, run: () => void): void;
  /** open a lane's terminal (as a click on its row) */
  openLane(lane: string): void;
  openInbox(): void;
  /** kton.sessions.bringForward: the lane names whose terminal opens at once */
  bringForward(): readonly string[];
  log(line: string): void;
}

/** The toast's text of one message: `<lane>: <title> (from <x>)`. */
export function noticeText(lane: string, m: Row): string {
  return `${lane}: ${m["title"] || "(no title)"} (from ${m["from"] || "?"})`;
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
      this.host.log(`lane message for ${x.lane} (bringForward): ${x.m["title"] ?? ""} (${x.id}); its terminal opens`);
      if (!opened.has(x.lane)) {
        opened.add(x.lane);
        this.host.openLane(x.lane);
      }
      return false;
    });
    if (told.length > BURST) {
      this.host.log(`lane messages: ${told.length} new at once (${told.map((x) => `${x.lane}: ${x.id}`).join(", ")}): one toast`);
      this.host.toast(`${told.length} new messages`, "Open Inbox", () => this.host.openInbox());
    } else
      for (const x of told) {
        this.host.log(`lane message for ${x.lane}: ${x.m["title"] ?? ""} (${x.id}): toast`);
        this.host.toast(noticeText(x.lane, x.m), "Open", () => this.host.openLane(x.lane));
      }
    return fresh.length;
  }
}
