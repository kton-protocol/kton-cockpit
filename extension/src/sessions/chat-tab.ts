// A session opened in the chat of an agent extension (a chat on a conversation id, in a second window: src/sessions/chat-handoff.ts)
// in place of a terminal tab. That extension starts its own process for the conversation (`--resume <id>`) and gives no process id and no close
// event to others, so the shell finds the process by its command line and watches it: the chat is open while that process
// runs; when it ends (the tab closed, the chat stopped) the session is handed back. A tab the shell saw open is also
// watched, so closing it hands back even before the process is gone.

import { readFileSync, readdirSync } from "node:fs";
import { parentOf } from "./end-process.js";
import { inTmux, isTmux } from "./in-tmux.js";
import type { OpenedTab, TabExit } from "./open-tabs.js";

/** Reading the processes of this machine (Linux /proc); injectable for tests. */
export interface ProcList {
  /** the pids running now */
  pids(): number[];
  /** a process' arguments; undefined when it is gone */
  argv(pid: number): string[] | undefined;
  /** a process' parent; undefined when it is gone. Without it no process is known to run inside tmux */
  parent?(pid: number): number | undefined;
  /** this window's own process (default: the one that asks) */
  self?: number;
}

export const linuxProcs: ProcList = {
  pids: () => {
    try {
      return readdirSync("/proc").filter((d) => /^\d+$/.test(d)).map(Number);
    } catch {
      return [];
    }
  },
  argv: (pid) => {
    try {
      const raw = readFileSync(`/proc/${pid}/cmdline`, "utf8");
      return raw === "" ? undefined : raw.replace(/\0$/, "").split("\0");
    } catch {
      return undefined;
    }
  },
  parent: parentOf,
};

/** Whether a process is a session's own, inside tmux (src/sessions/in-tmux.ts): never a chat's. */
const sessionsOwn = (pid: number, p: ProcList): boolean =>
  inTmux(pid, { program: (n) => p.argv(n)?.[0], parent: (n) => p.parent?.(n), self: p.self ?? process.pid });

/**
 * Whether a command line resumes this conversation: `--resume <id>` or `--resume=<id>`. tmux never does: its server keeps the
 * command line of the session it was started with, and so names that conversation for as long as any session runs in it.
 */
export function resumes(argv: readonly string[], id: string): boolean {
  if (isTmux(argv[0])) return false;
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--resume" && argv[i + 1] === id) return true;
    if (argv[i] === `--resume=${id}`) return true;
  }
  return false;
}

/**
 * The chat's process resuming the conversation now (the lowest pid when there are several); undefined when none runs. The session's
 * own process inside tmux resumes it too (a chat closed at once is handed back there while its window still looks): never that one.
 */
export function processOf(id: string, p: ProcList = linuxProcs, not: ReadonlySet<number> = new Set()): number | undefined {
  const found = p.pids().filter((pid) => !not.has(pid) && resumes(p.argv(pid) ?? [], id) && !sessionsOwn(pid, p));
  return found.length ? Math.min(...found) : undefined;
}

/** Timers and the clock, injectable for tests. */
export interface Ticks {
  every(ms: number, f: () => void): { stop(): void };
  now(): number;
}
export const realTicks: Ticks = {
  every: (ms, f) => {
    const t = setInterval(f, ms);
    (t as { unref?: () => void }).unref?.();
    return { stop: () => clearInterval(t) };
  },
  now: () => Date.now(),
};

/** How long the chat may take to start its process (a whole window starts first) before the open counts as failed. */
export const CHAT_START_MS = 120_000;
export const CHAT_POLL_MS = 1000;

/**
 * Watch a chat on conversation `id`: its pid once the process shows (within CHAT_START_MS, else it ends as `unstarted`), closed when that process is gone
 * or `tabGone()` says the tab the shell saw is closed. `close` closes the tab (or ends the process when there is no tab).
 * `adopt`: a process already running (a reloaded window that restored the chat).
 */
export function watchChat(o: {
  id: string;
  tabGone: () => boolean;
  closeTab: () => boolean;
  kill: (pid: number) => void;
  procs?: ProcList;
  ticks?: Ticks;
  adopt?: number;
  /** pids that resumed this conversation before the chat opened (never the chat's own) */
  before?: ReadonlySet<number>;
  /** a window shows its tab and waits for the person's next message, which starts it: the time to start does not run meanwhile */
  waits?: () => boolean;
}): OpenedTab {
  const procs = o.procs ?? linuxProcs;
  const ticks = o.ticks ?? realTicks;
  let started = ticks.now();
  let waited = false;
  let pid: number | undefined = o.adopt;
  let done = false;
  const closed: Array<(e: TabExit) => void> = [];
  let resolvePid: (p: number | undefined) => void = () => undefined;
  const pidP = new Promise<number | undefined>((r) => (resolvePid = r));
  if (pid !== undefined) resolvePid(pid);
  const finish = (e: TabExit): void => {
    if (done) return;
    done = true;
    timer.stop();
    resolvePid(pid);
    for (const f of closed) f(e);
  };
  const timer = ticks.every(CHAT_POLL_MS, () => {
    if (pid === undefined) {
      pid = processOf(o.id, procs, o.before);
      if (pid !== undefined) resolvePid(pid);
      else if (o.waits?.()) (started = ticks.now()), (waited = true);
      else if (ticks.now() - started > CHAT_START_MS) return finish({ by: "unstarted", ...(waited ? { waited: true as const } : {}) });
      if (o.tabGone()) finish({ by: "closed" });
      return;
    }
    if (procs.argv(pid) === undefined || !resumes(procs.argv(pid) ?? [], o.id)) return finish({ by: o.tabGone() ? "closed" : "process" });
    if (o.tabGone()) finish({ by: "closed" });
  });
  return {
    pid: pidP,
    close: () => {
      if (o.closeTab()) return;
      // no process yet: nothing to end, the chat counts as closed
      if (pid !== undefined) o.kill(pid);
      else finish({ by: "closed" });
    },
    onClosed: (f) => void closed.push(f),
  };
}

/** The conversation a command line resumes; undefined: none. */
export function resumedId(argv: readonly string[]): string | undefined {
  if (isTmux(argv[0])) return undefined;
  const i = argv.findIndex((a) => a === "--resume" || a.startsWith("--resume="));
  return i < 0 ? undefined : argv[i] === "--resume" ? argv[i + 1] : argv[i]?.slice("--resume=".length);
}

/**
 * The processes of this window that resume the conversation (`id` undefined: any): a chat it opened, or one of a tab VS Code
 * restored, which starts by itself. Another window's chat on it is that window's own.
 */
export function ownChats(id: string | undefined, procs: ProcList = linuxProcs): number[] {
  const mine = (pid: number): boolean => {
    const seen = new Set<number>();
    for (let p: number | undefined = pid; p !== undefined && p > 0 && !seen.has(p); p = procs.parent?.(p)) {
      if (p === (procs.self ?? process.pid)) return true;
      seen.add(p);
    }
    return false;
  };
  return procs.pids().filter((pid) => ((argv) => (id === undefined ? resumedId(argv) !== undefined : resumes(argv, id)))(procs.argv(pid) ?? []) && !sessionsOwn(pid, procs) && mine(pid)).sort((a, b) => a - b);
}

/** Whether a process that is not this window's resumes the conversation: another window's chat, or the session in its terminal. */
export function runsElsewhere(id: string, procs: ProcList = linuxProcs): boolean {
  const own = new Set(ownChats(id, procs));
  return procs.pids().some((pid) => !own.has(pid) && resumes(procs.argv(pid) ?? [], id));
}

/** After a window that was cut off is back, how long a chat asked for before the cut may still start. */
export const LATE_CHAT_MS = 120_000;
/** After the first late chat, how long another one (a restored tab beside the one asked for) is still looked for. */
export const LATE_MORE_MS = 10_000;

/**
 * A chat asked for in a window that stopped answering, its session handed back meanwhile: when the window was only cut off, VS Code
 * delivers what waited for it at the reconnection, and the chat then starts beside the session in tmux. So this waits for the
 * window's answer (`back`; none ever comes from a closed one), then looks LATE_CHAT_MS long for a process of this window that
 * resumes the conversation, and ends it, and any other that comes within LATE_MORE_MS of it. `stop`: the session is opened here again, by a click; that chat is wanted.
 */
export async function endLateChat(o: {
  id: string;
  session: string;
  back: () => PromiseLike<unknown>;
  stop: () => boolean;
  kill: (pid: number) => void;
  log: (line: string) => void;
  procs?: ProcList;
  sleep?: (ms: number) => Promise<void>;
  now?: () => number;
}): Promise<"ended" | "none" | "opened again"> {
  const procs = o.procs ?? linuxProcs;
  const sleep = o.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
  const now = o.now ?? (() => Date.now());
  await o.back();
  o.log(`session ${o.session}: the window answers again after its session was handed back: looking ${LATE_CHAT_MS / 1000} s for a chat that starts late`);
  let until = now() + LATE_CHAT_MS;
  const ended = new Set<number>();
  for (;;) {
    if (o.stop()) return "opened again";
    // one that takes a moment to end is sent one signal, not one a second
    for (const pid of ownChats(o.id, procs).filter((p) => !ended.has(p))) {
      if (!ended.size) until = Math.min(until, now() + LATE_MORE_MS);
      ended.add(pid);
      o.log(`session ${o.session}: its chat started here after the session was handed back (process ${pid}): ended, the session runs in tmux`);
      o.kill(pid);
    }
    if (now() >= until) return ended.size ? "ended" : "none";
    await sleep(CHAT_POLL_MS);
  }
}
