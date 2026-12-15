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
