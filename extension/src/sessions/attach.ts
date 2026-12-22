// A session shown in a terminal of this window: a click on a session row (a side-bar tree that names its session column) opens a
// terminal named `<surface> · <lane>`, running `cockpit session attach <name>` itself (the cockpit the transport runs, with its folder
// and environment), so the person sees it start at once; the module's attach then shows the session (never tmux guessed here).
// A second click shows the same terminal; a window has at most one per session. A terminal that ends with an error (a failing exit
// code, or an error line from a process that ended at once) closes, and an error message and the status bar say the error. Closing the terminal detaches (an attached terminal holds the lane's wakes: `wake` types only when
// nobody is attached).
// Every terminal is recorded with its process and the window (activation) that opened it. The shell never ends a process it did
// not start in this activation: at a start (init) a recorded terminal that reconnected into this window (a reload) is adopted (it
// is this window's again), one whose process is gone is dropped, and one that runs elsewhere is left running (another window may
// hold it). A window closing (a reload or a closed browser tab: deactivate runs for both) ends the attach terminals it started in
// this activation, their clients with them (dispose): that only detaches, the lane keeps running, and a click attaches again.
//
// Pure (no VS Code): the terminal itself is the host's (src/extension.ts).

/** The session module call this needs (a Transport's optional attach check). */
import { windowGone, windowLeft } from "./record-file.js";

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
export type AttachRecords = Record<string, { pid: number; start?: string; window: string; name?: string }>;

export interface AttachHost {
  openTerminal(o: { readonly name: string; readonly argv: readonly string[]; readonly env: Readonly<Record<string, string>>; readonly cwd?: string }): AttachedTerminal;
  status(text: string): void;
  /** an error message the person sees (a failed attach); absent: the status bar alone */
  error?(text: string): void;
  log(line: string): void;
  /** this window's activation: a record of another one is a closed window's */
  readonly window?: string;
  /** the window's own state (never a registry) */
  records?: {
    get(): AttachRecords;
    set(v: AttachRecords): void;
    /** the other activations' records of this folder (src/sessions/record-file.ts); absent: those in `get()` of another window */
    earlier?(): Array<{ from: string; key: string; value: AttachRecords[string]; alive?: string | undefined; closing?: boolean }>;
    /** drop a record from another activation's file */
    dropEarlier?(from: string, key: string): void;
    /** delete the closed windows' files that hold no records */
    pruneClosed?(): void;
  };
  /** the time now (ms), for the closed windows' heartbeats */
  now?(): number;
  /** the time between two looks at closed windows' terminals (kton.sessions.orphanLookSeconds); default SWEEP_MS */
  lookMs?(): number;
  /** End this window's own attach terminal process (started in this activation) and its client, as the window closes. */
  endOwn?(pid: number, session: string, start?: string): "ended" | "gone" | "other";
  /**
   * What a recorded attach terminal's process is (src/sessions/end-process.ts attachState): "runs" while it still runs that session's
   * attach line (the start time, when recorded, the same); "unknown" when processes cannot be read here, never gone and never ended.
   */
  terminalState?(pid: number, session: string, start?: string): import("./end-process.js").ProcessState;
  /** This window's terminal whose process is `pid` (one a reload reconnected), as a terminal of this module; undefined when there is none. */
  reconnected?(pid: number, session: string, name?: string): Promise<AttachedTerminal | undefined>;
  /** a process' start time, recorded beside its pid */
  startOf?(pid: number): string | undefined;
}

/** The click's command line, for the row's tooltip (the program as a person types it); a session of another machine names it. */
export const attachCli = (session: string, machine?: string): string => `cockpit session attach ${session}${machine !== undefined ? ` --machine ${machine}` : ""}`;
/**
 * The key of a session's terminal here: its name, or `<name>@<machine>` for a session of another machine (never this PC's session of
 * the same name). The records keep it; attachState reads it back (src/sessions/end-process.ts).
 */
/**
 * How a session's attach terminal runs its line. On a POSIX system through /bin/sh: the wrapper ends with 0 and keeps the line's
 * exit code and first error line in files (a terminal whose process failed would stay open on VS Code's exit notice, and its close
 * would come only when the person dismisses it). On Windows there is no /bin/sh: the line runs directly, and its end gives only the
 * terminal's own exit status (no error file).
 */
export function attachShell(platform: string, argv: readonly string[], errFile: string): { shellPath: string; shellArgs: string[]; errFile?: string } {
  if (platform === "win32") return { shellPath: argv[0] ?? "", shellArgs: argv.slice(1) };
  return { shellPath: "/bin/sh", shellArgs: ["-c", '"$0" "$@" 2>"$KTON_ATTACH_ERR"; echo $? >"$KTON_ATTACH_ERR.code"; exit 0', ...argv], errFile };
}

export const attachKey = (session: string, machine?: string): string => (machine !== undefined ? `${session}@${machine}` : session);
/** A terminal's key read back: the session's name and, for another machine's, the machine. */
export function splitAttachKey(key: string): { session: string; machine?: string } {
  const at = key.lastIndexOf("@");
  return at > 0 ? { session: key.slice(0, at), machine: key.slice(at + 1) } : { session: key };
}
/** What the row's tooltip says while a terminal is attached (here or elsewhere). */
export const ATTACHED_MEANING = "A terminal is attached: posts wait until it is closed";
/** The closed windows' terminals are looked at again at most this often (on session tree reads). */
export const SWEEP_MS = 60_000;
/** How long Open in a tab waits for this window's attached terminal to close before it takes the session. */
export const DETACH_WAIT_MS = 3000;
/** A terminal whose process ends this soon after it opened, with an error line, failed to attach (whatever its exit code). */
export const AT_ONCE_MS = 5000;

export class SessionTerminals {
  private readonly open = new Map<string, AttachedTerminal>();
  private known = false;
  /** the look at the recorded terminals that init started (done once each is adopted, dropped or left) */
  takenUp: Promise<void> = Promise.resolve();
  /** the recorded terminals have each been adopted or not (their adoption window passed) */
  private adoptionOver = false;
  /** when the closed windows' terminals were last looked at (at most every SWEEP_MS but the first) */
  private sweptAt: number | undefined;
  constructor(
    private readonly calls: () => AttachCalls,
    /** the command line of a session's terminal (`machine`: a session of another machine) */
    private readonly line: (session: string, machine?: string) => AttachLine,
    private readonly host: AttachHost,
    /** a terminal opened or closed: the rows say attached, or no longer */
    private readonly changed: () => void,
    private readonly wait: (ms: number) => Promise<void> = (ms) => new Promise((r) => setTimeout(r, ms)),
  ) {}

  /** Ask once whether the session module has attach; the rows offer the click after the answer. The recorded terminals are looked at first. */
  async init(): Promise<boolean> {
    // the recorded terminals: a reconnected one may come up to RECONNECT_WAIT_MS after the start, so this goes on beside the rows
    this.takenUp = this.takeUp().then(() => {
      // the adoption window has passed: what a closed window left and nobody adopted is ended now
      this.adoptionOver = true;
      this.sweep(true);
    });
    this.known = (await this.calls().sessionAttachAvailable?.().catch(() => false)) ?? false;
    this.host.log(this.known ? "session attach: offered (a click on a session row opens it in a terminal)" : "session attach: not offered by this cockpit (a click on a session row selects it)");
    return this.known;
  }

  /** Whether a click on a session row attaches (this cockpit's session module has attach). */
  available(): boolean {
    return this.known;
  }

  /** Whether this window has a terminal attached to the session (`machine`: the session of another machine). */
  isAttached(session: string, machine?: string): boolean {
    return this.open.has(attachKey(session, machine));
  }

  /**
   * Show the session in a terminal: the one already attached here, else a new one running the cockpit's attach, opened at once, named
   * `title` (else the session). `machine`: a session of another machine (its own terminal, the module's attach does the ssh).
   */
  async attach(name: string, lane: string, title?: string, machine?: string): Promise<void> {
    const session = attachKey(name, machine);
    const had = this.open.get(session);
    if (had) {
      had.show();
      return;
    }
    const l = this.line(name, machine);
    const t = this.host.openTerminal({ name: title ?? session, argv: l.argv, env: l.env, ...(l.cwd !== undefined ? { cwd: l.cwd } : {}) });
    this.host.log(`session ${session}: attached in a terminal (${l.argv.join(" ")})`);
    this.keep(session, lane, t, this.host.now?.() ?? Date.now());
    void t.pid?.then((pid) => {
      if (pid === undefined || this.open.get(session) !== t) return;
      this.own.set(session, { pid, ...this.startOf(pid) });
      this.remember(session, pid, title ?? session);
      this.host.log(`session ${session}: its terminal runs as process ${pid} (recorded)`);
    }, () => undefined);
    this.changed();
  }

  /** A terminal of this window for the session: shown on the row, its close forgets it (a failed attach says why). */
  private keep(session: string, lane: string, t: AttachedTerminal, opened?: number): void {
    this.open.set(session, t);
    t.onClosed((exit) => {
      if (this.open.get(session) !== t) return;
      this.open.delete(session);
      // a terminal closed while its process may run on (a window that goes closes its terminals before deactivate, and its pty
      // host keeps their processes): this activation's own process is ended now, as the window's close does; its record stays
      // until the process is seen gone (a start drops it then)
      const p = this.own.get(session);
      this.own.delete(session);
      const how = p && exit.by === "closed" ? this.host.endOwn?.(p.pid, session, p.start) : undefined;
      if (p && how !== undefined) this.host.log(`session ${session}: its terminal was closed: process ${p.pid} ${how === "ended" ? "signalled" : how === "gone" ? "gone already" : "runs something else now, left alone"}`);
      if (how !== "ended") this.forget(session);
      const atOnce = opened !== undefined && (this.host.now?.() ?? Date.now()) - opened < AT_ONCE_MS;
      const failed = exit.by === "process" && ((exit.code !== undefined && exit.code !== 0) || (atOnce && !!exit.error));
      this.host.log(`session ${session}: the terminal ${exit.by === "process" ? "ended" : "was closed"} (exit ${exit.code ?? "unknown"})${exit.error ? `: ${exit.error}` : ""}`);
      if (failed) {
        // the attach failed (a session that is gone: "can't find session"): say why, and leave no dead terminal behind
        const why = `Can't attach ${lane}: ${exit.error || `exit code ${exit.code}`}`;
        this.host.status(why);
        this.host.error?.(why);
        this.host.log(`session ${session}: attach failed: ${why}`);
        t.close();
      }
      this.changed();
    });
  }

  /** Close this window's terminal of the session (it detaches) and wait until it is gone, at most DETACH_WAIT_MS. False: none was open. */
  async detach(name: string, machine?: string): Promise<boolean> {
    const session = attachKey(name, machine);
    const t = this.open.get(session);
    if (!t) return false;
    const gone = new Promise<void>((r) => t.onClosed(() => r()));
    t.close();
    await Promise.race([gone, this.wait(DETACH_WAIT_MS)]);
    this.open.delete(session);
    this.own.delete(session);
    this.forget(session);
    this.changed();
    return true;
  }

  /**
   * The window closes (deactivate: a reload or a closed tab): each attach terminal it started in this activation is closed and its
   * process ended (the pid is ours; a host that keeps a terminal's process after the close would leave the client attached, holding
   * the lane's wakes). Only detaches: the lane keeps running. An adopted terminal (an earlier activation's) is closed, never ended.
   */
  dispose(): void {
    // first, synchronously and before anything else: the processes (the host may exit a few milliseconds after deactivate starts);
    // each step is said before and after it (the log is a file appended at once: src/sessions/events-log.ts)
    this.host.log(`session terminals: the window closes: ${this.own.size} started here (${[...this.own].map(([s, p]) => `${s}=${p.pid}`).join(", ") || "none"}), ${this.open.size} open`);
    const ended: Array<{ session: string; pid: number; how: string }> = [];
    for (const [session, p] of [...this.own]) {
      this.host.log(`session ${session}: the window closes: ending process ${p.pid}`);
      let how: string;
      try {
        how = this.host.endOwn ? this.host.endOwn(p.pid, session, p.start) : "no end here";
      } catch (e) {
        how = `failed: ${e instanceof Error ? e.message : String(e)}`;
      }
      ended.push({ session, pid: p.pid, how });
      this.host.log(`session ${session}: the window closes: process ${p.pid}: ${how}`);
    }
    // the records stay as they are: a start drops each one whose process is gone (the evidence of an end that did not take)
    try {
      this.host.records?.set(this.host.records.get());
      this.host.log(`session terminals: the window closes: records written`);
    } catch (e) {
      this.host.log(`session terminals: the window closes: records not written: ${e instanceof Error ? e.message : String(e)}`);
    }
    for (const [session, t] of [...this.open]) {
      if (!this.own.has(session)) this.host.log(`session ${session}: the window closes: its attach terminal (adopted) was closed`);
      this.open.delete(session);
      this.own.delete(session);
      try {
        t.close();
      } catch {
        // a host that is going away
      }
    }
    this.host.log(`session terminals: the window closes: done (${ended.map((e) => `${e.session} ${e.pid} ${e.how}`).join(", ") || "nothing to end"})`);
  }



  /**
   * A start: the terminals recorded by earlier windows (activations) of this folder. One that reconnected into this window (a reload)
   * is adopted; one whose process is gone is dropped; one that runs but is not here is left running (another window may hold it).
   * Nothing is ended.
   */
  private async takeUp(): Promise<void> {
    const rec = this.host.records;
    if (!rec) return;
    const earlier = rec.earlier ? rec.earlier() : Object.entries(rec.get()).filter(([, r]) => r.window !== this.host.window).map(([key, value]) => ({ from: value.window, key, value }));
    const drop = (from: string, session: string): void => {
      if (rec.dropEarlier) rec.dropEarlier(from, session);
      else this.forget(session);
    };
    this.host.log(`session terminals: ${earlier.length} recorded from earlier windows${earlier.length ? `: ${earlier.map((e) => `${e.key} (process ${e.value.pid})`).join(", ")}` : ""}`);
    await Promise.all(
      earlier.map(async ({ from, key: session, value: r }) => {
        const state = this.host.terminalState?.(r.pid, session, r.start) ?? "gone";
        if (state === "gone" || state === "other") {
          this.host.log(`session ${session}: attach terminal, process ${r.pid}: gone (record dropped)`);
          drop(from, session);
          return;
        }
        // a process this host cannot read (no /proc) may still run: looked for like a live one, its record kept when not here
        const how = state === "runs" ? "alive" : "its state cannot be read here";
        this.host.log(`session ${session}: attach terminal, process ${r.pid}: ${how}; looking for it among this window's terminals`);
        const here = await this.host.reconnected?.(r.pid, session, r.name);
        if (!here) {
          this.host.log(`session ${session}: left running: attach terminal, process ${r.pid}, ${state === "runs" ? "alive but not in this window (another window may hold it)" : "its state cannot be read here, not in this window: left as it is"}`);
          return;
        }
        if (this.open.has(session)) {
          this.host.log(`session ${session}: attach terminal, process ${r.pid}: reconnected in this window beside the one opened here since`);
          return;
        }
        this.keep(session, session, here);
        // taken over: into this activation's own records, out of the earlier one's
        if (rec.dropEarlier) rec.dropEarlier(from, session);
        rec.set({ ...rec.get(), [session]: { ...r, window: this.host.window ?? "" } });
        this.host.log(`session ${session}: attach terminal, process ${r.pid}: ${how}, reconnected in this window: adopted`);
        this.changed();
      }),
    );
  }

  /**
   * The attach terminals other activations recorded whose window is gone (its heartbeat older than STALE_MS, or it said closing)
   * and that nobody adopted: each one whose process still runs that session's attach is ended (its process group, as a window's
   * close does) and its record dropped. A live window's are left. Only after the adoption window; at most every SWEEP_MS unless
   * `now` (the end of the adoption window).
   */
  sweep(now = false): void {
    const rec = this.host.records;
    if (!rec?.earlier || !this.adoptionOver) return;
    const t = this.host.now?.() ?? Date.now();
    if (!now && this.sweptAt !== undefined && t - this.sweptAt < (this.host.lookMs?.() ?? SWEEP_MS)) return;
    this.sweptAt = t;
    for (const e of rec.earlier()) {
      const { from, key: session, value: r } = e;
      // adopted here while its window's file could not be changed: this window's terminal, never ended as a closed window's
      if (rec.get()[session]?.pid === r.pid) {
        if (windowGone(e, t)) rec.dropEarlier?.(from, session);
        continue;
      }
      const state = this.host.terminalState?.(r.pid, session, r.start) ?? "gone";
      if (state === "unknown") {
        // never ended: a pid that cannot be read here cannot be told from a reused one. A live window keeps its record; a gone
        // window's is dropped once the adoption window passed (nothing could be ended here later either)
        if (!windowLeft(e, t)) continue;
        this.host.log(`session ${session}: left as it is: attach terminal, process ${r.pid} (window ${from}): its state cannot be read here; its record is dropped`);
        rec.dropEarlier?.(from, session);
        continue;
      }
      if (state !== "runs") {
        // a live window drops its own gone records (its file is not rewritten here)
        if (!windowGone(e, t)) continue;
        this.host.log(`session ${session}: attach terminal, process ${r.pid} (window ${from}): gone (record dropped)`);
        rec.dropEarlier?.(from, session);
        continue;
      }
      if (!windowLeft(e, t)) {
        this.host.log(
          e.closing
            ? `session ${session}: left running: attach terminal, process ${r.pid}: window ${from} closed at ${e.alive ?? "?"}, a reload may still adopt it`
            : `session ${session}: left running: attach terminal, process ${r.pid}: window ${from} is alive (heartbeat ${e.alive ?? "never"})`,
        );
        continue;
      }
      let how: string;
      try {
        how = this.host.endOwn ? this.host.endOwn(r.pid, session, r.start) : "no end here";
      } catch (err) {
        how = `failed: ${err instanceof Error ? err.message : String(err)}`;
      }
      this.host.log(`session ${session}: ended an attach terminal left by a closed window (process ${r.pid}, window ${from}, ${e.closing ? "closing" : `heartbeat ${e.alive ?? "never"}`}): ${how}`);
      rec.dropEarlier?.(from, session);
    }
    rec.pruneClosed?.();
  }

  /** the attach terminals this activation started, by session: their processes are ours to end as the window closes */
  private readonly own = new Map<string, { pid: number; start?: string }>();
  private startOf(pid: number): { start?: string } {
    const start = this.host.startOf?.(pid);
    return start !== undefined ? { start } : {};
  }
  private remember(session: string, pid: number, name: string): void {
    if (!this.host.records) return;
    this.host.records.set({ ...this.host.records.get(), [session]: { pid, ...this.startOf(pid), window: this.host.window ?? "", name } });
  }
  private forget(session: string): void {
    const all = this.host.records?.get();
    if (!all || !(session in all)) return;
    const { [session]: _gone, ...rest } = all;
    this.host.records?.set(rest);
  }
}
