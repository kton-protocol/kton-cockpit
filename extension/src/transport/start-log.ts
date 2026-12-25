// The start of a window, timed: each command the window sends to the cockpit until the first inbox is shown and the start's
// reads are done, with how long it waited in the window's queue (gate.ts) and how long the cockpit took. A slow start is then
// read off the log, not guessed at. Only names go in it: the command, a query's name, a package's short id; never a bound value.

/** One command as the gate ran it. */
export interface Timed {
  readonly what: string;
  /** when it was asked for (ms, the gate's clock) */
  readonly asked: number;
  /** when it got its slot */
  readonly started: number;
  readonly ended: number;
  readonly background: boolean;
  readonly failed: boolean;
}

/** The most lines one start writes; the summary counts all. */
export const MAX_LINES = 200;
const s = (ms: number): string => `${(Math.max(0, ms) / 1000).toFixed(1)} s`;

export class StartLog {
  private readonly all: Timed[] = [];
  private over = false;
  constructor(
    private readonly log: (line: string) => void,
    private readonly now: () => number = Date.now,
    /** when the window's start began (its activation) */
    private readonly from: number = now(),
  ) {}

  /** A command ended. */
  note(t: Timed): void {
    if (this.over) return;
    this.all.push(t);
    if (this.all.length > MAX_LINES) return;
    this.log(`start +${s(t.started - this.from)}: ${t.what} took ${s(t.ended - t.started)}${t.started - t.asked >= 50 ? `, after ${s(t.started - t.asked)} in the queue` : ""}${t.background ? " (background)" : ""}${t.failed ? ", failed" : ""}`);
  }

  /** A step the person sees (the inbox shown, the packages read, a view opened). */
  step(what: string): void {
    if (!this.over) this.log(`start +${s(this.now() - this.from)}: ${what}`);
  }

  /** The start is over: the sum, and no line after it. */
  end(): void {
    if (this.over) return;
    this.over = true;
    const slow = [...this.all].sort((a, b) => b.ended - b.started - (a.ended - a.started)).slice(0, 3).map((t) => `${t.what} ${s(t.ended - t.started)}`);
    this.log(`start: done after ${s(this.now() - this.from)}, ${this.all.length} commands${slow.length ? `; the slowest: ${slow.join(", ")}` : ""}`);
  }
}

/** What a command is called in the log: the method, and for an ask its query's name, for a package's files the package's short id. */
export function commandName(method: string, args: readonly unknown[]): string {
  const a = args[0];
  if (method === "ask") {
    const name = (a as { name?: unknown } | undefined)?.name;
    return typeof name === "string" && name ? `ask ${name}` : "ask";
  }
  if ((method === "uiCat" || method === "uiCatMany") && typeof a === "string") return `${method} ${a.replace(/^sha256:/, "").slice(0, 12)}`;
  return method;
}
