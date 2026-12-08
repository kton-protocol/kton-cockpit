// The window's problems (D15): things that failed without showing it. A pure model: reporters call report(...) at the places that already log or
// toast a failure, and clear(key) when the condition ends. A repeat of the same key updates one entry (count, last time); a hidden problem
// stays hidden until its message changes and is not counted. The status item and the list read visible().

export type ProblemKind = "tree" | "package" | "view" | "sessions";

export interface ProblemReport {
  /** identifies the condition: a repeat of a key updates one entry */
  readonly key: string;
  readonly kind: ProblemKind;
  /** what it concerns: `<package>/<composition>`, a package name, a view's package */
  readonly where: string;
  /** one line: what the person misses, then why */
  readonly message: string;
  /** the log lines of this failure (what "Copy details" gives) */
  readonly lines?: readonly string[];
}

export interface Problem extends ProblemReport {
  readonly lines: readonly string[];
  readonly firstAt: number;
  readonly lastAt: number;
  readonly count: number;
}

/** Entries kept at most; the oldest by last time go first. */
export const PROBLEMS_CAP = 50;

export class Problems {
  private readonly all = new Map<string, Problem>();
  /** key → the message that was hidden: hidden while the entry says it, shown again when it says something else */
  private readonly hiddenAs = new Map<string, string>();
  private readonly listeners = new Set<() => void>();

  onChange(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }
  private changed(): void {
    for (const fn of this.listeners) fn();
  }

  report(r: ProblemReport, now: number = Date.now()): void {
    const was = this.all.get(r.key);
    const lines = r.lines ?? [];
    const next: Problem = { ...r, lines, firstAt: was?.firstAt ?? now, lastAt: now, count: (was?.count ?? 0) + 1 };
    this.all.set(r.key, next);
    if (this.all.size > PROBLEMS_CAP) {
      const oldest = [...this.all.values()].sort((a, b) => a.lastAt - b.lastAt)[0];
      if (oldest) this.all.delete(oldest.key);
    }
    this.changed();
  }

  /** The condition ended: the entry goes, and so does its hiding. */
  clear(key: string): void {
    this.hiddenAs.delete(key);
    if (this.all.delete(key)) this.changed();
  }

  /** Clear every key that starts with `prefix` and is not in `keep`: a group of reporters that all report each time (the packages). */
  sync(prefix: string, keep: ReadonlySet<string>): void {
    for (const k of [...this.all.keys()]) if (k.startsWith(prefix) && !keep.has(k)) this.clear(k);
  }

  /** Hide until the message changes. */
  hide(key: string): void {
    const p = this.all.get(key);
    if (!p) return;
    this.hiddenAs.set(key, p.message);
    this.changed();
  }

  private isHidden(p: Problem): boolean {
    return this.hiddenAs.get(p.key) === p.message;
  }

  /** Problems a person sees: not hidden, newest (last seen) first. */
  visible(): Problem[] {
    return [...this.all.values()].filter((p) => !this.isHidden(p)).sort((a, b) => b.lastAt - a.lastAt || a.key.localeCompare(b.key));
  }
  get size(): number {
    return this.visible().length;
  }
}

export const PROBLEMS_TOOLTIP = "Things in this window that failed without showing it. Click to list them.";

/** The status item's text: none when there is nothing to show. */
export function problemsText(n: number): string {
  return n === 0 ? "" : `$(warning) ${n} workbench problem${n === 1 ? "" : "s"}`;
}

const two = (n: number): string => String(n).padStart(2, "0");
const hhmm = (t: number): string => {
  const d = new Date(t);
  return `${two(d.getHours())}:${two(d.getMinutes())}`;
};

/** One entry of the pick: the message, `<kind> · <where>`, `since 14:03 · 4 times`. */
export function problemItem(p: Problem): { key: string; label: string; description: string; detail: string } {
  return { key: p.key, label: p.message, description: `${p.kind} · ${p.where}`, detail: `since ${hhmm(p.firstAt)} · ${p.count} ${p.count === 1 ? "time" : "times"}` };
}

/** What "Copy details" puts on the clipboard: the message, its source, where, first and last time, the count and the log lines the reporter attached. */
export function problemDetails(p: Problem): string {
  return [
    p.message,
    `source: ${p.kind}`,
    `where: ${p.where}`,
    `first: ${new Date(p.firstAt).toISOString()}`,
    `last: ${new Date(p.lastAt).toISOString()}`,
    `count: ${p.count}`,
    ...(p.lines.length ? ["log:", ...p.lines.map((l) => `  ${l}`)] : []),
  ].join("\n");
}
