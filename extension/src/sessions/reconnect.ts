// A terminal an earlier activation of this window recorded, found again after a reload: VS Code reconnects persistent terminals
// into the new window, but they may come after the extension started (onDidOpenTerminal), and a terminal's process id is a
// promise. A recorded terminal matches a terminal of this window when its process is the recorded one, or the recorded one's
// parent or child (a terminal whose process is a wrapper's), or, by name, when the terminal's process runs the recorded line.
// Nothing matched within RECONNECT_WAIT_MS: the pids compared are logged.
//
// Pure (no VS Code): the terminals come in through the host.

/** How long after a start a reconnected terminal may still come. */
export const RECONNECT_WAIT_MS = 30_000;

export interface Reconnecting<T> {
  /** the window's terminals now */
  terminals(): readonly T[];
  /** a terminal's process id */
  pidOf(t: T): Promise<number | undefined>;
  nameOf(t: T): string;
  /** a terminal opened (or reconnected) from now on */
  onOpen(f: (t: T) => void): { dispose(): void };
  /** a process' parent (/proc/<pid>/stat field 4) */
  parentOf(pid: number): number | undefined;
  /** whether a process runs the recorded line (for a match by name) */
  runsLine?(pid: number): boolean;
  /** a terminal this activation already has (one it opened or adopted): never matched */
  ours?(t: T): boolean;
  setTimer(f: () => void, ms: number): { cancel(): void };
  log(line: string): void;
}

/** Whether a terminal whose process is `tpid` (named `tname`) is the recorded one. */
export function matches(want: { pid: number; name?: string | undefined }, tpid: number | undefined, tname: string, r: Pick<Reconnecting<unknown>, "parentOf" | "runsLine">): boolean {
  if (tpid === undefined) return false;
  if (tpid === want.pid || r.parentOf(tpid) === want.pid || r.parentOf(want.pid) === tpid) return true;
  return want.name !== undefined && want.name !== "" && tname === want.name && (r.runsLine?.(tpid) ?? false);
}

/** The terminal of this window that is the recorded one: one there now, or one that comes within `ms`; undefined after that. */
export function findReconnected<T>(want: { pid: number; name?: string | undefined; what: string }, r: Reconnecting<T>, ms = RECONNECT_WAIT_MS): Promise<T | undefined> {
  return new Promise((resolve) => {
    const compared: string[] = [];
    let done = false;
    const finish = (t: T | undefined): void => {
      if (done) return;
      done = true;
      sub.dispose();
      timer.cancel();
      if (!t) r.log(`${want.what}: no terminal of this window matched process ${want.pid}${want.name ? ` (${want.name})` : ""} within ${Math.round(ms / 1000)} s; compared: ${compared.length ? compared.join(", ") : "no terminal"}`);
      resolve(t);
    };
    const look = (t: T): void => {
      if (done || r.ours?.(t)) return;
      void r.pidOf(t).then((tpid) => {
        if (done) return;
        compared.push(`${r.nameOf(t)}=${tpid ?? "?"}`);
        if (matches(want, tpid, r.nameOf(t), r)) finish(t);
      }, () => undefined);
    };
    // listening first: a terminal that reconnects while the present ones are looked at is not missed
    const sub = r.onOpen(look);
    const timer = r.setTimer(() => finish(undefined), ms);
    for (const t of r.terminals()) look(t);
  });
}
