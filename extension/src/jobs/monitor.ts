// What the window knows of runs (JOB-MONITOR-PLAN.md PR 1): the runs it started, the journal's rows from run/list, the events that change them, and the
// status item they feed. Pure: the controller gives it rows and events and shows its text.
import type { RunEvent, RunRecord } from "../events.js";

const MAX_ORIGIN_BYTES = 4096;

/** The origin a run or a request act is started with: `{kind:"act", package, composition, part, act, identity}` (an empty part is left out). */
export function actOrigin(o: { readonly package: string; readonly composition: string; readonly part?: string; readonly act: string; readonly identity: string }): Record<string, unknown> | undefined {
  const origin = { kind: "act", package: o.package, composition: o.composition, ...(o.part ? { part: o.part } : {}), act: o.act, identity: o.identity };
  // the cockpit refuses one over 4 KiB: such a run starts without an origin (an origin is a pointer, not data)
  return Buffer.byteLength(JSON.stringify(origin)) <= MAX_ORIGIN_BYTES ? origin : undefined;
}

export interface StatusLine {
  readonly text: string;
  readonly tooltip: string;
}

const ACTIVE = new Set(["queued", "running"]);
const originKind = (o: unknown): string | undefined => {
  let v = o;
  if (typeof v === "string") {
    try {
      v = JSON.parse(v);
    } catch {
      return undefined;
    }
  }
  const k = v && typeof v === "object" ? (v as Record<string, unknown>)["kind"] : undefined;
  return typeof k === "string" ? k : undefined;
};
/** A run the shell started (a run act or a request's run): the ones the status item is about. cli, schedule and observed runs are not. */
const isShellRun = (r: RunRecord): boolean => ["act", "request"].includes(originKind(r.origin) ?? "");

export class RunMonitor {
  private readonly runs = new Map<string, RunRecord>();
  /** the runs this window started */
  private readonly mine = new Set<string>();
  /** this window's runs that failed since the jobs were last opened */
  private readonly unseen = new Set<string>();

  /** A run this window started (workflow/run answered its id): known at once, queued, until an event or a list says more. */
  started(id: string, origin?: unknown, ray?: string): void {
    this.mine.add(id);
    if (!this.runs.has(id)) this.runs.set(id, { id, kind: "workflow", state: "queued", ...(origin !== undefined ? { origin } : {}), ...(ray ? { ray: { package: ray } } : {}) });
  }

  private put(r: RunRecord): void {
    const was = this.runs.get(r.id);
    this.runs.set(r.id, { ...was, ...r, origin: r.origin ?? was?.origin });
    if (this.mine.has(r.id) && r.state === "failed" && was?.state !== "failed") this.unseen.add(r.id);
  }

  /** A run changed (events/runStarted, runState, runFinished). */
  apply(ev: RunEvent): void {
    const { phase: _phase, ...r } = ev;
    this.put(r);
  }

  /** The journal's rows (run/list): what is there now. A run this window started that the list no longer holds stays as it was. */
  seed(rows: readonly RunRecord[]): void {
    for (const r of rows) this.put(r);
  }

  /** Whether this window started the run. */
  isMine(id: string): boolean {
    return this.mine.has(id);
  }

  /** The jobs were opened (the output channel with the tree): a failure seen there is no longer news. */
  opened(): void {
    this.unseen.clear();
  }

  /** Every run known, newest first (start, else the order they became known). */
  rows(): RunRecord[] {
    return [...this.runs.values()].map((r, i) => ({ r, i })).sort((a, b) => (Date.parse(b.r.start ?? "") || 0) - (Date.parse(a.r.start ?? "") || 0) || b.i - a.i).map((x) => x.r);
  }

  /** Shell-started runs that are queued or running. A cancelled run is never counted. */
  running(): number {
    return [...this.runs.values()].filter((r) => isShellRun(r) && ACTIVE.has(r.state)).length;
  }

  failedUnseen(): number {
    return this.unseen.size;
  }

  /** The status item: "$(sync~spin) 2 jobs running"; else, when a job this window started failed since the jobs were opened, "$(error) 1 job failed"; else nothing. */
  status(): StatusLine | undefined {
    const n = this.running();
    if (n > 0) {
      // the count says how many run here (this window started them) and how many in another window (same journal, another window's act)
      const here = [...this.runs.values()].filter((r) => isShellRun(r) && ACTIVE.has(r.state) && this.mine.has(r.id)).length;
      const other = n - here;
      const jobs = (k: number) => `${k} ${k === 1 ? "job" : "jobs"}`;
      const split = here > 0 && other > 0 ? `${jobs(n)} running: ${here} here, ${other} in another window` : here > 0 ? `${jobs(here)} running here` : `${jobs(other)} running in another window`;
      return { text: `$(sync~spin) ${n} ${n === 1 ? "job" : "jobs"} running`, tooltip: `${split}\nRuns started from the workbench that are queued or running. Click to see the jobs tree in the output channel. A run started over serve stops if this window closes.` };
    }
    const f = this.failedUnseen();
    if (f > 0) {
      const why = [...this.unseen].map((id) => this.runs.get(id)?.error?.split("\n")[0]).filter(Boolean).slice(0, 3).join("; ");
      return { text: `$(error) ${f} ${f === 1 ? "job" : "jobs"} failed`, tooltip: `${f === 1 ? "A job" : "Jobs"} this window started failed${why ? `: ${why}` : ""}. Click to see the jobs tree in the output channel.` };
    }
    return undefined;
  }
}
