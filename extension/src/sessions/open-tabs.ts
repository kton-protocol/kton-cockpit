// A lane opened in a tab: Open takes the session in the session module (rule wakes are kept), asks the module to hand its conversation
// to this window (`session open`: the tmux process ends at a clean point, or a refusal says why), and opens a tab that resumes it.
// Closing the tab, or Hand back to tmux, hands it back: a terminal tab has no panel hook, so the shell calls `session handover
// --wait-pid` itself, then `session release`; the kept wakes arrive as one look. A window that starts again releases the takes it
// still holds (by its own identity) with no tab open, so nothing stays held.

import type { Outcome, SessionOpened } from "../transport/port.js";
import { SESSION_OPEN_UNAVAILABLE } from "../transport/port.js";

/** The session module calls this needs (a Transport's optional session-tab calls). */
export interface SessionTabCalls {
  sessionTake?(node: string, as: string): Promise<Outcome<unknown>>;
  sessionOpen?(name: string): Promise<Outcome<SessionOpened>>;
  sessionHandover?(name: string, waitPid?: number): Promise<Outcome<unknown>>;
  sessionRelease?(node: string): Promise<Outcome<unknown>>;
}

/** A tab the host opened: its process (for --wait-pid), a way to close it, and its closing. */
export interface OpenedTab {
  readonly pid: Promise<number | undefined>;
  close(): void;
  onClosed(f: () => void): void;
}

/** What the host does for a tab (VS Code: a terminal in the editor area running the program). */
export interface TabHost {
  openTab(o: { title: string; tooltip: string; cwd: string; program: string; args: readonly string[] }): OpenedTab;
  warn(text: string): void;
  status(text: string): void;
  log(line: string): void;
}

/** ui-design's words for a refused open (DESIGN §7b, 11.12.): what the module says, in the person's words. */
export function refusedOpenText(lane: string, code: string, reason: string): string {
  const why: Record<string, string> = {
    "session.busy": "it is working",
    "session.input": "it has unsent input",
    "session.tasks": "it has background tasks running",
    "session.attached": "someone has it open in a terminal",
    "session.held": "it is already open in a tab",
    "session.noid": "it has no conversation yet",
  };
  const words = why[code];
  if (!words) return `Can't open ${lane} now: ${reason}`;
  const retry = code === "session.busy" || code === "session.input" || code === "session.tasks" ? ", try again when it's idle" : "";
  return `Can't open ${lane} now: ${words}${retry}`;
}

/** The held state on the row, in this window (ui-design): "<state> · open in a tab here". */
export const OPEN_HERE = "open in a tab here";

export class OpenTabs {
  private readonly open = new Map<string, OpenedTab>();
  private readonly closing = new Set<string>();
  constructor(
    private readonly calls: () => SessionTabCalls,
    private readonly host: TabHost,
    /** the identity the window takes a session as (shown to other windows as "taken by <who>") */
    private readonly identity: () => string,
    private readonly changed: () => void,
  ) {}

  /** Whether this window has the session open in a tab now. */
  isOpen(session: string): boolean {
    return this.open.has(session);
  }

  /** Open a session in a tab. Nothing is taken when anything before the tab fails. */
  async openTab(session: string, lane: string): Promise<void> {
    if (this.open.has(session)) return;
    const c = this.calls();
    if (!c.sessionTake || !c.sessionOpen || !c.sessionRelease) return this.host.warn(`Can't open ${lane} in a tab: this cockpit has no session open`);
    const taken = await c.sessionTake(session, this.identity()).catch((e: unknown) => ({ ok: false as const, refusal: { code: "error", reason: e instanceof Error ? e.message : String(e) } }));
    if (!taken.ok) return this.host.warn(taken.refusal.code === SESSION_OPEN_UNAVAILABLE ? `Can't open ${lane} in a tab: this cockpit has no session open` : `Can't open ${lane} now: ${taken.refusal.reason}`);
    // the module answers the take that already covers the node, whoever made it: only a take of this window on this node is ours to end
    const t = taken.value as { node?: unknown; by?: unknown } | null;
    if (t?.node !== session || t?.by !== this.identity()) return this.host.warn(`Can't open ${lane} now: it is held by ${typeof t?.by === "string" ? t.by : "another take"}`);
    let opened: Outcome<SessionOpened>;
    try {
      opened = await c.sessionOpen(session);
    } catch (e) {
      await this.release(session);
      return this.host.warn(`Can't open ${lane} now: ${e instanceof Error ? e.message : String(e)}`);
    }
    if (!opened.ok) {
      // nothing is left taken when the module refused
      await this.release(session);
      return this.host.warn(refusedOpenText(lane, opened.refusal.code, opened.refusal.reason));
    }
    const o = opened.value;
    const tab = this.host.openTab({ title: lane, tooltip: `${lane} · ${o.program} · ${o.dir}`, cwd: o.dir, program: o.program, args: o.args });
    this.open.set(session, tab);
    this.host.log(`session ${session}: open in a tab here (${o.program} in ${o.dir})`);
    tab.onClosed(() => void this.handBack(session, lane, tab));
    this.changed();
  }

  /** Hand back to tmux (the act): closing the tab does the rest. */
  sendBack(session: string): void {
    this.open.get(session)?.close();
  }

  /** The tab closed: hand the session back to tmux and end the take; the kept wakes arrive as one look. */
  private async handBack(session: string, lane: string, tab: OpenedTab): Promise<void> {
    if (this.closing.has(session)) return;
    this.closing.add(session);
    try {
      const c = this.calls();
      const pid = await tab.pid.catch(() => undefined);
      // a terminal tab has no panel hook: the shell hands it over itself, once that process is gone
      if (c.sessionHandover) {
        const h = await c.sessionHandover(session, pid).catch((e: unknown) => ({ ok: false as const, refusal: { code: "error", reason: e instanceof Error ? e.message : String(e) } }));
        if (!h.ok) this.host.log(`session ${session}: hand back to tmux was refused: ${h.refusal.reason}`);
      }
      const kept = await this.release(session);
      this.host.status(kept > 0 ? `${lane} handed back · ${kept} ${kept === 1 ? "post" : "posts"} waited, it wakes once` : `${lane} handed back`);
    } finally {
      this.open.delete(session);
      this.closing.delete(session);
      this.changed();
    }
  }

  /** End a take; the number of wakes the module says it kept (0 when it does not say). */
  private async release(session: string): Promise<number> {
    const c = this.calls();
    if (!c.sessionRelease) return 0;
    const r = await c.sessionRelease(session).catch((e: unknown) => ({ ok: false as const, refusal: { code: "error", reason: e instanceof Error ? e.message : String(e) } }));
    if (!r.ok) {
      this.host.log(`session ${session}: release was refused: ${r.refusal.reason}`);
      return 0;
    }
    return keptWakes(r.value);
  }

  /** On window start: release the takes this identity still holds with no tab here (a window that closed with tabs open). */
  async releaseStale(held: ReadonlyMap<string, { by?: string; state: string }>): Promise<void> {
    const me = this.identity();
    for (const [session, h] of held) {
      if (h.state !== "held" || h.by !== me || this.open.has(session)) continue;
      await this.release(session);
      this.host.log(`session ${session}: a take this window left was released`);
    }
  }

  /** A window closing hands every open tab back, silently. */
  dispose(): void {
    for (const tab of this.open.values()) tab.close();
  }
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
