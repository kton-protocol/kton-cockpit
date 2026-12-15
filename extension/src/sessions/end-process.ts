// Ending a session tab's process that a reload left running (a terminal tab is not restored, its program keeps running in the
// host's pty). A pid can be reused: the process is ended only while its command line still names the conversation.

import { existsSync, readFileSync } from "node:fs";
import type { Ended } from "./open-tabs.js";

export interface ProcAccess {
  /** the process' command line, NUL-separated; undefined when there is no such process */
  cmdline(pid: number): string | undefined;
  /** whether command lines can be read here at all (Linux /proc); without it nothing is ended */
  readable(): boolean;
  kill(pid: number): void;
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
};

/** End `pid` if its command line has `mark` as one of its words; "gone" when it no longer runs, "other" when it is not ours (or cannot be told). */
export function endIfMarked(pid: number, mark: string, p: ProcAccess = linux): Ended {
  if (!Number.isInteger(pid) || pid <= 1 || mark === "" || !p.readable()) return "other";
  const line = p.cmdline(pid);
  if (line === undefined) return "gone";
  if (!line.split("\0").includes(mark)) return "other";
  try {
    p.kill(pid);
    return "ended";
  } catch {
    return "gone";
  }
}
