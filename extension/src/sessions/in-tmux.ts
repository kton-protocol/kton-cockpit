// Whether a process runs inside tmux: a session's own process does (tmux is where a session waits when no window has it), a
// chat's never does. Both resume the same conversation with the same words, so the command line alone cannot tell them apart.

/** What is asked of the processes of this machine. */
export interface Ancestry {
  /** the program a process runs, the first word of its command line; undefined when it is gone or cannot be read */
  program(pid: number): string | undefined;
  /** a process' parent; undefined when it is gone or cannot be read */
  parent(pid: number): number | undefined;
  /** the process that asks (this window's) */
  self: number;
}

/** A tmux server or client, by the first word of its command line. */
export const isTmux = (program: string | undefined): boolean => /(^|\/)tmux(:|$)/.test(program ?? "");

/** A process and the ones above it, the nearest first (a parent table read while processes come and go may hold a loop: each pid once). */
function upwards(pid: number, a: Ancestry): Set<number> {
  const seen = new Set<number>();
  for (let p: number | undefined = pid; p !== undefined && p > 0 && !seen.has(p); p = a.parent(p)) seen.add(p);
  return seen;
}

/**
 * Whether `pid` is tmux or runs below it, looked at from this window: from the process upwards to the first one that this window
 * runs below too. A tmux the whole editor was started in is above that one and says nothing: the chats of its windows are found.
 */
export function inTmux(pid: number, a: Ancestry): boolean {
  const own = upwards(a.self, a);
  for (const p of upwards(pid, a)) {
    if (isTmux(a.program(p))) return true;
    if (own.has(p)) return false;
  }
  return false;
}
