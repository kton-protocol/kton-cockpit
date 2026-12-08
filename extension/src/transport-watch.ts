// What the window knows of the transport, and the status item that speaks only on attention (DESIGN §9): a refused branch mismatch, or a
// failed pull of a federation source. The item is cleared when the cockpit answers again and nothing is wrong.

import type { SourcePullFailed } from "./events.js";
import type { StatusId } from "./ui/host.js";
import type { SourceStatus } from "./transport/setup.js";
import { attention, BRANCH_MISMATCH_CODE, failedPulls, isBranchMismatch, type BranchMismatch, type PullFail } from "./transport-state.js";

export interface WatchHost {
  setStatus(id: StatusId, text: string, tooltip?: string, command?: string, tone?: "warning" | "error"): void;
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
    this.mismatch = { message: r.reason, ...(r.written ? { written: r.written } : {}), ...(r.checkout !== undefined ? { checkout: r.checkout } : {}) };
    this.show();
  }

  /**
   * Any refusal the cockpit gave (an ask's, the initialize's): the code binding.branch-mismatch with its branches as fields is the
   * structured case; a cockpit without the code gives only the message, which is shown as it is.
   */
  refusedBy(r: { code: string; reason: string; branch?: { written: string; checkout: string } }): void {
    if (r.code === BRANCH_MISMATCH_CODE && r.branch) this.refused({ reason: r.reason, written: r.branch.written, checkout: r.branch.checkout });
    else if (r.code === BRANCH_MISMATCH_CODE) this.refusal(`${r.reason} (branch mismatch)`);
    else this.refusal(r.reason);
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
    this.host.setStatus("transport", a?.text ?? "", a?.tooltip, a ? this.command : undefined, a?.tone);
  }
}

/** Calls the cockpit answers without loading the configuration (so without binding): an answer from one is no sign a branch mismatch is over. */
const UNBOUND = new Set(["version", "sessionWakes", "sessionTree"]);

/**
 * The transport as the workbench uses it, with its refusals and answers watched: a refusal with the code binding.branch-mismatch (an ask's,
 * serve's initialize, doctor's `refused`) goes to the status item; any answer that is not a refusal ends it. The calls themselves are untouched.
 */
export function observed<T extends object>(t: T, watch: TransportWatch): T {
  const see = (v: unknown, bound: boolean): void => {
    if (!v || typeof v !== "object") return;
    const o = v as { ok?: unknown; refusal?: { code: string; reason: string; branch?: { written: string; checkout: string } }; refused?: { reason: string; written?: string; checkout?: string } };
    if (o.ok === false && o.refusal) watch.refusedBy(o.refusal);
    else if (o.refused) watch.refused(o.refused);
    else if (bound) watch.answered();
  };
  // a watch that throws (a status item that cannot be set) never turns an answer into a rejection
  const seen = (v: unknown, bound: boolean): void => {
    try {
      see(v, bound);
    } catch {
      // the status item is a nicety: the call's own result is what the caller gets
    }
  };
  return new Proxy(t, {
    get(target, key, receiver) {
      const v = Reflect.get(target, key, receiver) as unknown;
      if (typeof v !== "function" || typeof key !== "string" || !/^(ask|say|sayBatch|publish|templates|list|doctor|version|uiList|uiCat|uiCatMany|graph|federationList|trustList|configGet|indexStatus|indexRegistries|identity|sessionWakes|sessionTree|install|workflowRun)$/.test(key)) return typeof v === "function" ? (v as (...a: unknown[]) => unknown).bind(target) : v;
      return (...a: unknown[]) => {
        let r: unknown;
        try {
          r = (v as (...x: unknown[]) => unknown).apply(target, a);
        } catch (e) {
          throw e;
        }
        if (!r || typeof (r as Promise<unknown>).then !== "function") return r;
        return (r as Promise<unknown>).then(
          (out) => {
            seen(out, !UNBOUND.has(key));
            return out;
          },
          (e: unknown) => {
            try {
              const ref = (e as { refusal?: { code: string; reason: string; branch?: { written: string; checkout: string } } } | undefined)?.refusal;
              if (ref) watch.refusedBy(ref);
              else if (e instanceof Error) watch.refusal(e.message);
            } catch {
              // the watch never changes what the caller is told
            }
            throw e;
          },
        );
      };
    },
  });
}
