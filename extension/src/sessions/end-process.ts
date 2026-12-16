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
 * Whether a recorded process still runs (never ends it): "runs" while its command line has `mark` as one of its words and, when
 * recorded, the same start time; "gone" when there is no such process; "other" when the pid runs something else (or cannot be told).
 */
export function processState(pid: number, mark: string, p: ProcAccess = linux, start?: string): "runs" | "gone" | "other" {
  if (!Number.isInteger(pid) || pid <= 1 || mark === "" || !p.readable()) return "other";
  const line = p.cmdline(pid);
  if (line === undefined) return "gone";
  if (!line.split("\0").includes(mark)) return "other";
  return start !== undefined && p.start(pid) !== start ? "other" : "runs";
}

/** Whether a recorded attach terminal's process (the wrapper running `<cockpit> session attach <session>`) still runs it: never ends it. */
export function attachRuns(pid: number, session: string, p: ProcAccess = linux, start?: string): boolean {
  if (!Number.isInteger(pid) || pid <= 1 || session === "" || !p.readable()) return false;
  const line = p.cmdline(pid);
  if (line === undefined) return false;
  const words = line.split("\0");
  if (!words.some((w, i) => w === "attach" && words[i - 1] === "session" && words[i + 1] === session)) return false;
  return start === undefined || p.start(pid) === start;
}

/** Field 5 of a /proc/<pid>/stat line: the process group. */
export function groupOfStat(stat: string): number | undefined {
  const v = stat.slice(stat.lastIndexOf(")") + 1).trim().split(/\s+/)[5 - 3];
  return v && /^\d+$/.test(v) ? Number(v) : undefined;
}

/**
 * End this window's own attach terminal (started in this activation) as the window closes: `pid` is the terminal's process (the
 * wrapper running `<cockpit> session attach <session>`, whose child is the attach client). Only while it still runs that line; its
 * whole process group (the client with it) when the wrapper leads one, else the wrapper alone.
 */
export function endOwnAttach(pid: number, session: string, p: ProcAccess = linux, start?: string): Ended {
  if (!p.readable() || p.cmdline(pid) === undefined) return "gone";
  if (!attachRuns(pid, session, p, start)) return "other";
  try {
    if (p.killGroup && p.group?.(pid) === pid) p.killGroup(pid);
    else p.kill(pid);
    return "ended";
  } catch {
    return "gone";
  }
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
