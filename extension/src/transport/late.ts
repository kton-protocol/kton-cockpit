// What the window says when an answer comes after the client had already failed its request (a timeout, a broken frame):
// a say or a say/batch that was signed after all must not be lost. One function, so the wording is tested apart from the wiring.

import type { LateAnswer } from "./stdio.js";

export interface LateNotice {
  /** the output channel's line */
  readonly log: string;
  /** the notice for the person, when there is something to tell */
  readonly info?: string;
  /** the notice is a warning: the batch stopped part way, so some claims exist and some do not */
  readonly warn?: boolean;
  /** claims were written: read the registry again */
  readonly refresh: boolean;
}

const short = (id: string): string => id.replace(/^sha256:/, "").slice(0, 8);

export function lateNotice(a: LateAnswer): LateNotice {
  const errText = a.error ? `: error ${String(a.error.code)} ${a.error.message ?? ""}` : "";
  const generic: LateNotice = { log: `${a.method} answered after all (it had failed: ${a.failed})${errText}`, refresh: false };
  if (a.method === "say") {
    const claim = (a.result as { claimId?: unknown } | undefined)?.claimId;
    if (typeof claim !== "string") return generic;
    return { log: `say answered after all (it had failed: ${a.failed}): signed ${claim}`, info: `The say that failed (${a.failed}) was signed after all: ${claim}`, refresh: true };
  }
  if (a.method === "say/batch") {
    const claims = (a.result as { claims?: unknown } | undefined)?.claims;
    if (Array.isArray(claims)) {
      const ids = claims.map((c) => (c as { claimId?: unknown } | null)?.claimId).filter((x): x is string => typeof x === "string");
      const text = `The earlier batch was signed after all: ${ids.length} claim${ids.length === 1 ? "" : "s"} (${ids.slice(0, 5).map(short).join(", ")}${ids.length > 5 ? ", …" : ""})`;
      return { log: `say/batch answered after all (it had failed: ${a.failed}): signed ${ids.join(" ")}`, info: text, refresh: true };
    }
    if (a.error) {
      const data = (a.error.data ?? {}) as { reason?: unknown; stored?: unknown };
      const reason = typeof data.reason === "string" && data.reason ? data.reason : a.error.message ?? "refused";
      const stored = Array.isArray(data.stored) ? data.stored.filter((x): x is string => typeof x === "string") : [];
      const log = `say/batch answered after all (it had failed: ${a.failed}): refused: ${reason}${stored.length ? `; stored ${stored.join(" ")}` : ""}`;
      // nothing stored: nothing changed, so it is told as info; stored part way: some claims exist, so it is a warning that says the split
      if (!stored.length) return { log, info: `The earlier batch was refused: ${reason}`, refresh: false };
      const of = a.size !== undefined ? ` of ${a.size}` : "";
      const list = `${stored.slice(0, 5).map(short).join(", ")}${stored.length > 5 ? ", …" : ""}`;
      return { log, info: `The earlier batch stopped after ${stored.length}${of} claim${stored.length === 1 && !of ? "" : "s"}: ${reason}. Stored: ${list}`, warn: true, refresh: true };
    }
  }
  return generic;
}
