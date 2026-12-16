// Whether a conversation process is in a turn, from what it does: two samples of the process and its descendants a few seconds
// apart. Busy when the process has any child process (a tool it runs), when the tree used more than CPU_BUSY_TICKS of CPU
// (utime + stime of /proc/<pid>/stat, summed), or when it read and wrote more than IO_BUSY_BYTES (rchar + wchar of
// /proc/<pid>/io, summed, when readable) between the samples: an idle conversation still reads and writes about 1 KB in 5 s,
// streaming output is more. Where the conversation keeps its transcript plays no part.
//
// Pure: /proc comes in through a reader (linuxProc reads the real one).
import { readdirSync, readFileSync } from "node:fs";

/** CPU over this many clock ticks (summed over the tree) between two samples is a turn. */
export const CPU_BUSY_TICKS = 20;
/** Read and written characters over this many (summed over the tree) between two samples is a turn. */
export const IO_BUSY_BYTES = 4096;
/** How far apart the two samples are. */
export const SAMPLE_GAP_MS = 5000;

export interface ProcReader {
  /** every process id */
  pids(): number[];
  /** a process' parent and CPU ticks; undefined when it is gone */
  stat(pid: number): { ppid: number; ticks: number } | undefined;
  /** a process' read and written characters; undefined when it cannot be read */
  io(pid: number): { rchar: number; wchar: number } | undefined;
}

export interface ActivitySample {
  readonly pids: ReadonlySet<number>;
  readonly ticks: number;
  /** summed over the tree; undefined when no process' io could be read */
  readonly rchar?: number;
  readonly wchar?: number;
}

/** The process `root` and its descendants now (undefined when `root` is gone). */
export function sampleTree(root: number, r: ProcReader): ActivitySample | undefined {
  const top = r.stat(root);
  if (!top) return undefined;
  const parent = new Map<number, number>();
  const ticks = new Map<number, number>([[root, top.ticks]]);
  for (const p of r.pids()) {
    if (p === root) continue;
    const s = r.stat(p);
    if (!s) continue;
    parent.set(p, s.ppid);
    ticks.set(p, s.ticks);
  }
  const tree = new Set<number>([root]);
  for (let grew = true; grew; ) {
    grew = false;
    for (const [p, pp] of parent) {
      if (!tree.has(p) && tree.has(pp)) {
        tree.add(p);
        grew = true;
      }
    }
  }
  let sum = 0;
  let rchar: number | undefined;
  let wchar: number | undefined;
  for (const p of tree) {
    sum += ticks.get(p) ?? 0;
    const io = r.io(p);
    if (io) {
      rchar = (rchar ?? 0) + io.rchar;
      wchar = (wchar ?? 0) + io.wchar;
    }
  }
  return { pids: tree, ticks: sum, ...(rchar !== undefined ? { rchar } : {}), ...(wchar !== undefined ? { wchar } : {}) };
}

export interface Activity {
  readonly busy: boolean;
  /** the numbers, for the log: `wchar +X, rchar +Y, cpu +Z ticks, new children N` */
  readonly text: string;
}

/** What the tree did between two samples. */
export function activityBetween(a: ActivitySample, b: ActivitySample): Activity {
  const io = a.wchar !== undefined && b.wchar !== undefined && a.rchar !== undefined && b.rchar !== undefined;
  const wchar = io ? Math.max(0, (b.wchar ?? 0) - (a.wchar ?? 0)) : undefined;
  const rchar = io ? Math.max(0, (b.rchar ?? 0) - (a.rchar ?? 0)) : undefined;
  const bytes = (wchar ?? 0) + (rchar ?? 0);
  const cpu = Math.max(0, b.ticks - a.ticks);
  // the process itself is in the tree: any other member is a child or a deeper descendant, running now
  const children = Math.max(0, b.pids.size - 1);
  const fresh = [...b.pids].filter((p) => !a.pids.has(p)).length;
  const busy = children > 0 || cpu > CPU_BUSY_TICKS || bytes > IO_BUSY_BYTES;
  const text = `${io ? `io +${bytes} bytes (wchar +${wchar}, rchar +${rchar})` : "io not readable"}, cpu +${cpu} ticks, children ${children} (new ${fresh})`;
  return { busy, text };
}

/** Field 4 (ppid) and 14 + 15 (utime + stime) of a /proc/<pid>/stat line. */
export function statFields(stat: string): { ppid: number; ticks: number } | undefined {
  const f = stat.slice(stat.lastIndexOf(")") + 1).trim().split(/\s+/);
  const ppid = Number(f[4 - 3]);
  const ticks = Number(f[14 - 3]) + Number(f[15 - 3]);
  return Number.isFinite(ppid) && Number.isFinite(ticks) ? { ppid, ticks } : undefined;
}

/** rchar and wchar of a /proc/<pid>/io text. */
export function ioFields(text: string): { rchar: number; wchar: number } | undefined {
  const r = /^rchar:\s*(\d+)$/m.exec(text);
  const w = /^wchar:\s*(\d+)$/m.exec(text);
  return r && w ? { rchar: Number(r[1]), wchar: Number(w[1]) } : undefined;
}

export const linuxProc: ProcReader = {
  pids: () => {
    try {
      return readdirSync("/proc").filter((n) => /^\d+$/.test(n)).map(Number);
    } catch {
      return [];
    }
  },
  stat: (pid) => {
    try {
      return statFields(readFileSync(`/proc/${pid}/stat`, "utf8"));
    } catch {
      return undefined;
    }
  },
  io: (pid) => {
    try {
      return ioFields(readFileSync(`/proc/${pid}/io`, "utf8"));
    } catch {
      return undefined;
    }
  },
};
