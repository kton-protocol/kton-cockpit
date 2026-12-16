// A session shown in a terminal of this window: a click on a session row (a side-bar tree that names its session column) asks the
// session module for its attach line (`cockpit session attach <name> --print`) and runs it in a terminal named after the session.
// A second click shows the same terminal; a window has at most one per session. The module's line is run as it answers it (never
// tmux guessed here), with the cockpit's own environment and folder. A terminal that ends with an error closes, and the status bar
// says the error. Closing the terminal detaches (an attached terminal holds the lane's wakes: `wake` types only when nobody is attached).
//
// Pure (no VS Code): the terminal itself is the host's (src/extension.ts).
import { SESSION_ATTACH_UNAVAILABLE, type Outcome, type SessionAttachLine } from "../transport/port.js";

/** The session module calls this needs (a Transport's optional attach calls). */
export interface AttachCalls {
  sessionAttachAvailable?(): Promise<boolean>;
  sessionAttach?(name: string): Promise<Outcome<SessionAttachLine>>;
}

/** How a session's terminal ended: its exit code when known, whether its process ended or the terminal was closed, and its first error line. */
export interface AttachExit {
  readonly code?: number | undefined;
  readonly by: "process" | "closed";
  readonly error?: string;
}

/** A terminal the host opened for a session. */
export interface AttachedTerminal {
  show(): void;
  close(): void;
  onClosed(f: (exit: AttachExit) => void): void;
}

export interface AttachHost {
  openTerminal(o: { readonly name: string; readonly argv: readonly string[]; readonly env: Readonly<Record<string, string>>; readonly cwd?: string }): AttachedTerminal;
  status(text: string): void;
  log(line: string): void;
}

/** The click's command line, for the row's tooltip (the program as a person types it). */
export const attachCli = (session: string): string => `cockpit session attach ${session}`;
/** What the row's tooltip says while a terminal is attached (here or elsewhere). */
export const ATTACHED_MEANING = "A terminal is attached: posts wait until it is closed";
/** How long Open in a tab waits for this window's attached terminal to close before it takes the session. */
export const DETACH_WAIT_MS = 3000;

export class SessionTerminals {
  private readonly open = new Map<string, AttachedTerminal>();
  private known = false;
  constructor(
    private readonly calls: () => AttachCalls,
    private readonly host: AttachHost,
    /** a terminal opened or closed: the rows say attached, or no longer */
    private readonly changed: () => void,
    private readonly wait: (ms: number) => Promise<void> = (ms) => new Promise((r) => setTimeout(r, ms)),
  ) {}

  /** Ask once whether the session module has attach; the rows offer the click after the answer. */
  async init(): Promise<boolean> {
    const c = this.calls();
    this.known = c.sessionAttach !== undefined && ((await c.sessionAttachAvailable?.().catch(() => false)) ?? false);
    this.host.log(this.known ? "session attach: offered (a click on a session row opens it in a terminal)" : "session attach: not offered by this cockpit (a click on a session row selects it)");
    return this.known;
  }

  /** Whether a click on a session row attaches (this cockpit's session module has attach). */
  available(): boolean {
    return this.known;
  }

  /** Whether this window has a terminal attached to the session. */
  isAttached(session: string): boolean {
    return this.open.has(session);
  }

  /** Show the session in a terminal: the one already attached here, else a new one running the module's attach line. */
  async attach(session: string, lane: string): Promise<void> {
    const had = this.open.get(session);
    if (had) {
      had.show();
      return;
    }
    const c = this.calls();
    if (!c.sessionAttach) return this.host.status(`Can't attach ${lane}: this cockpit has no session attach`);
    let r: Outcome<SessionAttachLine>;
    try {
      r = await c.sessionAttach(session);
    } catch (e) {
      const why = e instanceof Error ? e.message : String(e);
      this.host.log(`session ${session}: attach failed: ${why}`);
      return this.host.status(`Can't attach ${lane}: ${why}`);
    }
    if (!r.ok) {
      this.host.log(`session ${session}: attach was refused: ${r.refusal.reason}`);
      return this.host.status(r.refusal.code === SESSION_ATTACH_UNAVAILABLE ? `Can't attach ${lane}: this cockpit has no session attach` : `Can't attach ${lane}: ${r.refusal.reason}`);
    }
    // a click that came while the answer was on its way: one terminal per session
    const meanwhile = this.open.get(session);
    if (meanwhile) return meanwhile.show();
    const t = this.host.openTerminal({ name: session, argv: r.value.argv, env: r.value.env, ...(r.value.cwd !== undefined ? { cwd: r.value.cwd } : {}) });
    this.open.set(session, t);
    this.host.log(`session ${session}: attached in a terminal (${r.value.argv.join(" ")})`);
    t.onClosed((exit) => {
      if (this.open.get(session) !== t) return;
      this.open.delete(session);
      const failed = exit.by === "process" && exit.code !== undefined && exit.code !== 0;
      this.host.log(`session ${session}: the terminal ${exit.by === "process" ? "ended" : "was closed"} (exit ${exit.code ?? "unknown"})${exit.error ? `: ${exit.error}` : ""}`);
      if (failed) {
        // the module's line failed (a session that is gone: "can't find session"): say why, and leave no dead terminal behind
        this.host.status(`Can't attach ${lane}: ${exit.error || `exit code ${exit.code}`}`);
        t.close();
      }
      this.changed();
    });
    this.changed();
  }

  /** Close this window's terminal of the session (it detaches) and wait until it is gone, at most DETACH_WAIT_MS. False: none was open. */
  async detach(session: string): Promise<boolean> {
    const t = this.open.get(session);
    if (!t) return false;
    const gone = new Promise<void>((r) => t.onClosed(() => r()));
    t.close();
    await Promise.race([gone, this.wait(DETACH_WAIT_MS)]);
    this.open.delete(session);
    this.changed();
    return true;
  }
}
