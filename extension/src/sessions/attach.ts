// A session shown in a terminal of this window: a click on a session row (a side-bar tree that names its session column) opens a
// terminal named `<surface> · <lane>`, running `cockpit session attach <name>` itself (the cockpit the transport runs, with its folder
// and environment), so the person sees it start at once; the module's attach then shows the session (never tmux guessed here).
// A second click shows the same terminal; a window has at most one per session. A terminal that ends with an error closes, and the
// status bar says the error. Closing the terminal detaches (an attached terminal holds the lane's wakes: `wake` types only when
// nobody is attached).
// A window that goes away (a browser closed, the extension host ended) may leave its terminals' processes running in the host's pty:
// every terminal is recorded with its process and the window (activation) that opened it, and the next start ends the attach clients
// a closed window left (init); a window closing ends its own (dispose, best effort).
//
// Pure (no VS Code): the terminal itself is the host's (src/extension.ts).

/** The session module call this needs (a Transport's optional attach check). */
export interface AttachCalls {
  sessionAttachAvailable?(): Promise<boolean>;
}

/** What a session's terminal runs: the cockpit's own attach, with the cockpit's environment and folder. */
export interface AttachLine {
  readonly argv: readonly string[];
  readonly env: Readonly<Record<string, string>>;
  readonly cwd?: string;
}

/** How a session's terminal ended: its exit code when known, whether its process ended or the terminal was closed, and its first error line. */
export interface AttachExit {
  readonly code?: number | undefined;
  readonly by: "process" | "closed";
  readonly error?: string;
}

/** A terminal the host opened for a session. */
export interface AttachedTerminal {
  /** the terminal's process (the wrapper running the attach line), once known */
  readonly pid?: Promise<number | undefined>;
  show(): void;
  close(): void;
  onClosed(f: (exit: AttachExit) => void): void;
}

/** The attach terminals' processes by session, with the window (activation) that opened each. */
export type AttachRecords = Record<string, { pid: number; start?: string; window: string }>;

export interface AttachHost {
  openTerminal(o: { readonly name: string; readonly argv: readonly string[]; readonly env: Readonly<Record<string, string>>; readonly cwd?: string }): AttachedTerminal;
  status(text: string): void;
  log(line: string): void;
  /** this window's activation: a record of another one is a closed window's */
  readonly window?: string;
  /** the window's own state (never a registry) */
  records?: { get(): AttachRecords; set(v: AttachRecords): void };
  /** End a session's attach terminal process (and its client) while it still runs that session's attach line (a pid can be reused). */
  endTerminal?(pid: number, session: string, start?: string): "ended" | "gone" | "other";
  /** a process' start time, recorded beside its pid */
  startOf?(pid: number): string | undefined;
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
    /** the command line of a session's terminal */
    private readonly line: (session: string) => AttachLine,
    private readonly host: AttachHost,
    /** a terminal opened or closed: the rows say attached, or no longer */
    private readonly changed: () => void,
    private readonly wait: (ms: number) => Promise<void> = (ms) => new Promise((r) => setTimeout(r, ms)),
  ) {}

  /** Ask once whether the session module has attach; the rows offer the click after the answer. The terminals a closed window left are ended first. */
  async init(): Promise<boolean> {
    this.endOrphans();
    this.known = (await this.calls().sessionAttachAvailable?.().catch(() => false)) ?? false;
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

  /** Show the session in a terminal: the one already attached here, else a new one running the cockpit's attach, opened at once, named `title` (else the session). */
  async attach(session: string, lane: string, title?: string): Promise<void> {
    const had = this.open.get(session);
    if (had) {
      had.show();
      return;
    }
    const l = this.line(session);
    const t = this.host.openTerminal({ name: title ?? session, argv: l.argv, env: l.env, ...(l.cwd !== undefined ? { cwd: l.cwd } : {}) });
    this.open.set(session, t);
    this.host.log(`session ${session}: attached in a terminal (${l.argv.join(" ")})`);
    void t.pid?.then((pid) => {
      if (pid === undefined || this.open.get(session) !== t) return;
      this.pids.set(session, { pid, ...this.startOf(pid) });
      this.remember(session, pid);
    }, () => undefined);
    t.onClosed((exit) => {
      if (this.open.get(session) !== t) return;
      this.open.delete(session);
      this.pids.delete(session);
      this.forget(session);
      const failed = exit.by === "process" && exit.code !== undefined && exit.code !== 0;
      this.host.log(`session ${session}: the terminal ${exit.by === "process" ? "ended" : "was closed"} (exit ${exit.code ?? "unknown"})${exit.error ? `: ${exit.error}` : ""}`);
      if (failed) {
        // the attach failed (a session that is gone: "can't find session"): say why, and leave no dead terminal behind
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
    this.pids.delete(session);
    this.forget(session);
    this.changed();
    return true;
  }

  /** The window closes: its terminals' attach clients are ended (a closed window's pty may keep them running), best effort. */
  dispose(): void {
    for (const [session, t] of this.open) {
      const p = this.pids.get(session);
      const ended = p ? this.host.endTerminal?.(p.pid, session, p.start) : undefined;
      if (p && ended === "ended") this.host.log(`session ${session}: the window closes: ended its attach terminal (process ${p.pid})`);
      if (ended === "ended" || ended === "gone") this.forget(session);
      t.close();
    }
  }

  /** The attach terminals a closed window (any other activation) left: each one still running that session's attach is ended. */
  private endOrphans(): void {
    const all = this.host.records?.get();
    if (!all) return;
    let moved = false;
    const kept: AttachRecords = {};
    for (const [session, r] of Object.entries(all)) {
      if (r.window === this.host.window) {
        kept[session] = r;
        continue;
      }
      moved = true;
      const ended = this.host.endTerminal?.(r.pid, session, r.start) ?? "other";
      if (ended === "ended") this.host.log(`session ${session}: ended an orphaned attach terminal of ${session} left by a closed window (process ${r.pid})`);
      else this.host.log(`session ${session}: the attach terminal a closed window left (process ${r.pid}) ${ended === "gone" ? "was gone already" : "now runs something else, left alone"}`);
    }
    if (moved) this.host.records?.set(kept);
  }

  private readonly pids = new Map<string, { pid: number; start?: string }>();
  private startOf(pid: number): { start?: string } {
    const start = this.host.startOf?.(pid);
    return start !== undefined ? { start } : {};
  }
  private remember(session: string, pid: number): void {
    if (!this.host.records) return;
    this.host.records.set({ ...this.host.records.get(), [session]: { pid, ...this.startOf(pid), window: this.host.window ?? "" } });
  }
  private forget(session: string): void {
    const all = this.host.records?.get();
    if (!all || !(session in all)) return;
    const { [session]: _gone, ...rest } = all;
    this.host.records?.set(rest);
  }
}
