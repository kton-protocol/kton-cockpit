// Ending a session tab's process that a reload left running (a terminal tab is not restored, its program keeps running in the
// host's pty). A pid can be reused: the process is ended only while its command line still names the conversation and, when
// its start time was recorded, it is still the process that started then (kton-review 649: another window's tab on the same
// conversation could get the pid).

import { existsSync, readFileSync } from "node:fs";
import type { Ended } from "./open-tabs.js";

export interface ProcAccess {
  /** the process' command line, NUL-separated; undefined when there is no such process */
  cmdline(pid: number): string | undefined;
  /** whether command lines can be read here at all (Linux /proc); without it nothing is ended */
  readable(): boolean;
  kill(pid: number): void;
  /** the process' group (field 5 of /proc/<pid>/stat); undefined when it is gone or cannot be read */
  group?(pid: number): number | undefined;
  /** SIGTERM to every process of the group `pgid` */
  killGroup?(pgid: number): void;
  /** the process' start time (field 22 of /proc/<pid>/stat, clock ticks since boot); undefined when it is gone */
  start(pid: number): string | undefined;
}

/** Field 22 of a /proc/<pid>/stat line (the name in field 2 may hold spaces and parentheses: fields are counted after its last ')'). */
export function startOfStat(stat: string): string | undefined {
  const rest = stat.slice(stat.lastIndexOf(")") + 1).trim().split(/\s+/);
  const v = rest[22 - 3];
  return v && /^\d+$/.test(v) ? v : undefined;
}

/** Field 5 of a /proc/<pid>/stat line: the process group. */
export function groupOfStat(stat: string): number | undefined {
  const v = stat.slice(stat.lastIndexOf(")") + 1).trim().split(/\s+/)[5 - 3];
  return v && /^\d+$/.test(v) ? Number(v) : undefined;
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

/** End `pid` if its command line has `mark` as one of its words; "gone" when it no longer runs, "other" when it is not ours (or cannot be told). */
export function endIfMarked(pid: number, mark: string, p: ProcAccess = linux, start?: string): Ended {
  if (!Number.isInteger(pid) || pid <= 1 || mark === "" || !p.readable()) return "other";
  const line = p.cmdline(pid);
  if (line === undefined) return "gone";
  if (!line.split("\0").includes(mark)) return "other";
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
 * End a session's attach terminal that a closed window left: `pid` is the terminal's process (the shell wrapper running
 * `<cockpit> session attach <session>`, whose child is the attach client). Ended only while its command line still has
 * `session attach <session>` as words and, when recorded, the same start time; its whole process group (the wrapper leads it: the
 * client goes with it) when it leads one, else the process alone.
 */
export function endAttachTerminal(pid: number, session: string, p: ProcAccess = linux, start?: string): Ended {
  if (!Number.isInteger(pid) || pid <= 1 || session === "" || !p.readable()) return "other";
  const line = p.cmdline(pid);
  if (line === undefined) return "gone";
  const words = line.split("\0");
  const at = words.findIndex((w, i) => w === "attach" && words[i - 1] === "session" && words[i + 1] === session);
  if (at < 0) return "other";
  if (start !== undefined && p.start(pid) !== start) return "other";
  try {
    if (p.killGroup && p.group?.(pid) === pid) p.killGroup(pid);
    else p.kill(pid);
    return "ended";
  } catch {
    return "gone";
  }
}

/** Whether `pid` still runs (as the process that started at `start`, when given). */
export function runs(pid: number, p: ProcAccess = linux, start?: string): boolean {
  if (!p.readable() || p.cmdline(pid) === undefined) return false;
  return start === undefined || p.start(pid) === start;
}

/** Wait until `pid` no longer runs, polling every `step` ms for at most `ms`: false when it still runs then. */
export async function untilGone(pid: number, ms: number, p: ProcAccess = linux, start?: string, wait: (ms: number) => Promise<void> = (x) => new Promise((r) => setTimeout(r, x)), step = 100): Promise<boolean> {
  for (let waited = 0; ; waited += step) {
    if (!runs(pid, p, start)) return true;
    if (waited >= ms) return false;
    await wait(step);
  }
}
