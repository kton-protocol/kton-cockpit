// What the window knows of the transport, and the status item that speaks only on attention (DESIGN §9): a refused branch mismatch, or a
// failed pull of a federation source. The item is cleared when the cockpit answers again and nothing is wrong.

import type { SourcePullFailed } from "./events.js";
import type { StatusId } from "./ui/host.js";
import type { SourceStatus } from "./transport/setup.js";
import { attention, failedPulls, isBranchMismatch, type BranchMismatch, type PullFail } from "./transport-state.js";

export interface WatchHost {
  setStatus(id: StatusId, text: string, tooltip?: string, command?: string, tone?: "warning"): void;
  log(line: string): void;
}

export class TransportWatch {
  private mismatch: BranchMismatch | undefined;
  private sources: readonly SourceStatus[] = [];
  private readonly events = new Map<string, PullFail>();
  private shownFails = "";

  constructor(
    private readonly host: WatchHost,
    private readonly command: string,
    private readonly now: () => number = Date.now,
  ) {}

  /** The sources as the cockpit lists them now (with their last pull); an event heard before is dropped when the listing answers for it. */
  setSources(list: readonly SourceStatus[]): void {
    this.sources = list;
    for (const k of [...this.events.keys()]) {
      const p = list.find((s) => s.name === k)?.pull;
      if (p && Date.parse(p.at) >= Date.parse(this.events.get(k)?.at ?? "")) this.events.delete(k);
    }
    this.show();
  }

  /** An `events/sourcePullFailed`: the row and the item at once, no toast. */
  pullFailed(ev: SourcePullFailed): void {
    this.events.set(ev.source, { source: ev.source, error: ev.error, at: ev.at });
    this.show();
  }

  /** A refusal from the cockpit: only the branch-mismatch one is this item's; its message is shown as it is, in the item and the Output channel. */
  refusal(message: string): void {
    if (!isBranchMismatch(message)) return;
    if (this.mismatch?.message !== message) this.host.log(`transport: ${message}`);
    this.mismatch = { message, ...(this.mismatch?.written ? { written: this.mismatch.written } : {}), ...(this.mismatch?.checkout ? { checkout: this.mismatch.checkout } : {}) };
    this.show();
  }

  /** The refusal as doctor says it in fields (written and checkout): the two branches are shown; never parsed from a text. */
  refused(r: { reason: string; written?: string; checkout?: string }): void {
    this.host.log(`transport: ${r.reason}`);
    this.mismatch = { message: r.reason, ...(r.written ? { written: r.written } : {}), ...(r.checkout ? { checkout: r.checkout } : {}) };
    this.show();
  }

  /** The cockpit answered: a mismatch is over. */
  answered(): void {
    if (!this.mismatch) return;
    this.mismatch = undefined;
    this.show();
  }

  /** The failed pulls now (for the architecture view's and the item's agreement). */
  fails(): PullFail[] {
    return failedPulls(this.sources, this.events);
  }

  private show(): void {
    const fails = this.fails();
    const key = JSON.stringify(fails);
    if (key !== this.shownFails) {
      this.shownFails = key;
      for (const f of fails) this.host.log(`transport: pull of ${f.source} failed (${f.at}): ${f.error}`);
    }
    const a = attention(this.mismatch, fails, this.now());
    this.host.setStatus("transport", a?.text ?? "", a?.tooltip, a ? this.command : undefined, a ? "warning" : undefined);
  }
}
