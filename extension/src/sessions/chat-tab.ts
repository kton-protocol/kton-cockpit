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
}): OpenedTab {
  const procs = o.procs ?? linuxProcs;
  const ticks = o.ticks ?? realTicks;
  const started = ticks.now();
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
      else if (ticks.now() - started > CHAT_START_MS) return finish({ by: "unstarted" });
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
