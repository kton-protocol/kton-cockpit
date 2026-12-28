// Ending a session tab's process that a reload left running (a terminal tab is not restored, its program keeps running in the
// host's pty). A pid can be reused: the process is ended only while its command line still names the conversation and, when
// its start time was recorded, it is still the process that started then (kton-review 649: another window's tab on the same
// conversation could get the pid).

import { existsSync, readdirSync, readFileSync } from "node:fs";
import type { Ended } from "./open-tabs.js";
import { splitAttachKey } from "./attach.js";
import { inTmux } from "./in-tmux.js";

export interface ProcAccess {
  /** the process' command line, NUL-separated; undefined when there is no such process */
  cmdline(pid: number): string | undefined;
  /** whether command lines can be read here at all (Linux /proc); without it nothing is ended */
  readable(): boolean;
  kill(pid: number): void;
  /** the process' group (field 5 of /proc/<pid>/stat); undefined when it is gone or cannot be read */
  group?(pid: number): number | undefined;
  /** SIGTERM to every process of the group `pgid` (throws when there is no such group) */
  killGroup?(pgid: number): void;
  /** a process' children */
  children?(pid: number): number[];
  /** a process' parent; undefined when it is gone. Without it no process is known to run inside tmux */
  parent?(pid: number): number | undefined;
  /** this window's own process (default: the one that asks) */
  self?: number;
  /** the process' start time (field 22 of /proc/<pid>/stat, clock ticks since boot); undefined when it is gone */
  start(pid: number): string | undefined;
}

/** Field 22 of a /proc/<pid>/stat line (the name in field 2 may hold spaces and parentheses: fields are counted after its last ')'). */
export function startOfStat(stat: string): string | undefined {
  const rest = stat.slice(stat.lastIndexOf(")") + 1).trim().split(/\s+/);
  const v = rest[22 - 3];
  return v && /^\d+$/.test(v) ? v : undefined;
}

const linux: ProcAccess = {
  cmdline: (pid) => {
    try {
      return readFileSync(`/proc/${pid}/cmdline`, "utf8");
    } catch {
      return undefined;
    }
  },
  readable: () => existsSync("/proc/self/cmdline"),
  kill: (pid) => process.kill(pid, "SIGTERM"),
  group: (pid) => {
    try {
      return groupOfStat(readFileSync(`/proc/${pid}/stat`, "utf8"));
    } catch {
      return undefined;
    }
  },
  killGroup: (pgid) => process.kill(-pgid, "SIGTERM"),
  children: (pid) => childrenOf(pid),
  parent: (pid) => parentOf(pid),
  start: (pid) => {
    try {
      return startOfStat(readFileSync(`/proc/${pid}/stat`, "utf8"));
    } catch {
      return undefined;
    }
  },
};

/** The start time of a running process, to record beside its pid; undefined when it cannot be read. */
export function startOf(pid: number, p: ProcAccess = linux): string | undefined {
  return p.readable() ? p.start(pid) : undefined;
}

/**
 * Whether a command line (NUL-separated words) names `mark`: as one of its words (`--resume <id>`), or as the value of an option
 * in one word (`--resume=<id>`, as an agent extension's chat starts its process). A word that only contains it is not it.
 */
export function namesMark(line: string, mark: string): boolean {
  if (mark === "") return false;
  return line.split("\0").some((w) => w === mark || (w.startsWith("-") && w.endsWith(`=${mark}`) && !w.slice(0, -mark.length - 1).includes("=")));
}

/**
 * Whether a process is tmux or a session's own inside it (src/sessions/in-tmux.ts). A window opens no conversation there, so a record
 * that names one took it for a chat's (earlier versions did): it is neither watched nor ended, ending it would end the lane.
 */
const sessionsOwn = (pid: number, p: ProcAccess): boolean =>
  inTmux(pid, { program: (n) => p.cmdline(n)?.split("\0")[0], parent: (n) => p.parent?.(n), self: p.self ?? process.pid });

/**
 * End `pid` if its command line names `mark` (namesMark) and it does not run inside tmux; "gone" when it no longer runs, "other" when
 * it is not ours (or cannot be told).
 */
export function endIfMarked(pid: number, mark: string, p: ProcAccess = linux, start?: string): Ended {
  if (!Number.isInteger(pid) || pid <= 1 || mark === "" || !p.readable()) return "other";
  const line = p.cmdline(pid);
  if (line === undefined) return "gone";
  if (!namesMark(line, mark) || sessionsOwn(pid, p)) return "other";
  // a recorded start that differs: the pid is another process now, even on the same conversation
  if (start !== undefined && p.start(pid) !== start) return "other";
  try {
    p.kill(pid);
    return "ended";
  } catch {
    return "gone";
  }
}

/**
 * What a recorded process is now: "runs", "gone", "other" (the pid runs something else, or the record cannot be ours), or "unknown"
 * (this host cannot read processes: no /proc, as on macOS). Unknown is never gone and never idle: nothing is ended or handed back on it.
 */
export type ProcessState = "runs" | "gone" | "other" | "unknown";

/**
 * Whether a recorded process still runs (never ends it): "runs" while its command line names `mark` (namesMark) and, when
 * recorded, the same start time; "gone" when there is no such process; "other" when the pid runs something else, or is a session's own
 * process inside tmux; "unknown" when
 * processes cannot be read here.
 */
export function processState(pid: number, mark: string, p: ProcAccess = linux, start?: string): ProcessState {
  if (!Number.isInteger(pid) || pid <= 1 || mark === "") return "other";
  if (!p.readable()) return "unknown";
  const line = p.cmdline(pid);
  if (line === undefined) return "gone";
  if (!namesMark(line, mark) || sessionsOwn(pid, p)) return "other";
  return start !== undefined && p.start(pid) !== start ? "other" : "runs";
}

/**
 * The heartbeat's keep rule for this window's own tab and attach records: kept while the process runs, and while its state cannot be
 * read here (a window on a host without /proc keeps its records); dropped once it is gone or the pid runs something else.
 */
export function ownRecordKept(state: ProcessState): boolean {
  return state === "runs" || state === "unknown";
}

/**
 * What a recorded attach terminal's process (the wrapper running `<cockpit> session attach <session>`) is now, never ending it: "runs"
 * while it still runs that attach (the start time, when recorded, the same); "gone"; "other" (the pid runs something else); "unknown"
 * when processes cannot be read here (no /proc).
 */
export function attachState(pid: number, key: string, p: ProcAccess = linux, start?: string): ProcessState {
  // the key of another machine's session (`<name>@<machine>`, src/sessions/attach.ts): its attach names that machine; this PC's names none
  const { session, machine } = splitAttachKey(key);
  if (!Number.isInteger(pid) || pid <= 1 || session === "") return "other";
  if (!p.readable()) return "unknown";
  const line = p.cmdline(pid);
  if (line === undefined) return "gone";
  const words = line.split("\0");
  if (!words.some((w, i) => w === "attach" && words[i - 1] === "session" && words[i + 1] === session)) return "other";
  const named = words.findIndex((w, i) => w === "--machine" && i > 0);
  if ((machine === undefined) !== (named < 0) || (machine !== undefined && words[named + 1] !== machine)) return "other";
  return start === undefined || p.start(pid) === start ? "runs" : "other";
}

/** Whether a recorded attach terminal's process still runs that session's attach (false also when it cannot be told). */
export function attachRuns(pid: number, session: string, p: ProcAccess = linux, start?: string): boolean {
  return attachState(pid, session, p, start) === "runs";
}

/** Field 5 of a /proc/<pid>/stat line: the process group. */
export function groupOfStat(stat: string): number | undefined {
  const v = stat.slice(stat.lastIndexOf(")") + 1).trim().split(/\s+/)[5 - 3];
  return v && /^\d+$/.test(v) ? Number(v) : undefined;
}

/**
 * End this window's own attach terminal as the window closes: `pid` came from the terminal's process id in this activation (the
 * wrapper running `<cockpit> session attach <session>`, whose child is the attach client), so its command line is not checked;
 * only a recorded start time that differs (the pid reused) leaves it alone. All synchronous: SIGTERM to its process group (the
 * terminal starts the wrapper as a session leader, so it leads its group: the client goes with it); when that fails, the wrapper
 * and each of its children. The list of what was signalled is returned for the log.
 */
export function endOwnAttach(pid: number, p: ProcAccess = linux, start?: string): { ended: Ended; signalled: string[]; error?: string } {
  const signalled: string[] = [];
  const errors: string[] = [];
  const why = (what: string, e: unknown): void => void errors.push(`${what}: ${e instanceof Error ? e.message : String(e)}`);
  if (!Number.isInteger(pid) || pid <= 1) return { ended: "other", signalled };
  if (start !== undefined && p.readable()) {
    const now = p.start(pid);
    if (now === undefined) return { ended: "gone", signalled };
    if (now !== start) return { ended: "other", signalled };
  }
  try {
    if (!p.killGroup) throw new Error("no group kill");
    p.killGroup(pid);
    signalled.push(`group ${pid}`);
    return { ended: "ended", signalled };
  } catch (e) {
    // not a group leader (or no group kill here): the wrapper and its children one by one
    why(`group ${pid}`, e);
  }
  let any = false;
  try {
    p.kill(pid);
    signalled.push(`${pid}`);
    any = true;
  } catch (e) {
    why(`${pid}`, e);
  }
  for (const c of p.children?.(pid) ?? []) {
    try {
      p.kill(c);
      signalled.push(`${c}`);
      any = true;
    } catch (e) {
      why(`${c}`, e);
    }
  }
  return { ended: any ? "ended" : "gone", signalled, ...(errors.length ? { error: errors.join("; ") } : {}) };
}

/** The children of a process: every /proc/<n>/stat whose parent (field 4) is `pid`. */
export function childrenOf(pid: number): number[] {
  let names: string[];
  try {
    names = readdirSync("/proc");
  } catch {
    return [];
  }
  const out: number[] = [];
  for (const n of names) {
    if (!/^\d+$/.test(n)) continue;
    try {
      if (parentOfStat(readFileSync(`/proc/${n}/stat`, "utf8")) === pid) out.push(Number(n));
    } catch {
      // gone in between
    }
  }
  return out;
}

/** Field 4 of a /proc/<pid>/stat line: the parent process. */
export function parentOfStat(stat: string): number | undefined {
  const v = stat.slice(stat.lastIndexOf(")") + 1).trim().split(/\s+/)[4 - 3];
  return v && /^\d+$/.test(v) ? Number(v) : undefined;
}

/** A process' parent; undefined when it is gone or cannot be read. */
export function parentOf(pid: number): number | undefined {
  try {
    return parentOfStat(readFileSync(`/proc/${pid}/stat`, "utf8"));
  } catch {
    return undefined;
  }
}
