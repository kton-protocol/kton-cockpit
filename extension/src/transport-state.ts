// The transport of the workbench: where this checkout's branch stands (doctor's `repo`, cockpit SPEC §9.8) and how the last pull of each
// federation source went (federation list's `pull`, and events/sourcePullFailed). Only what the cockpit says is shown; nothing is read from git.
// The status bar speaks only on attention (DESIGN §9): the checked-out branch is not the configured one, or a pull failed.

import type { RepoState } from "./transport/port.js";
import type { SourceStatus } from "./transport/setup.js";
import { ageText } from "./ui/waiting.js";

/** The wording of this part, in one place. */
export const TRANSPORT_TEXT = {
  detached: (head7: string) => `detached @ ${head7}`,
  branch: (branch: string, head7: string, read: string) => `origin/${branch} @ ${head7}${read ? ` · read ${read}` : ""}`,
  mismatch: (message: string) => `\u2387 branch mismatch: ${message}`,
  differs: (checkout: string, written: string) => `⎇ ${checkout || "detached"}, not ${written} · nothing works until they match`,
  /** the fix, on its own line in the head; the CLI part only where the cockpit's message names one */
  fix: (written: string | undefined, cli: string | undefined) => `Check out ${written ?? "the branch the configuration names"}, or rebind this window${cli ? `: ${cli}` : ""}`,
  failedOne: (source: string) => `⚠ pull from ${source} failed`,
  failedMany: (n: number) => `⚠ pull failed: ${n} sources`,
  cli: "CLI: cockpit federation list --json",
  cliDoctor: "CLI: cockpit doctor --json",
  failedRow: (ago: string, first: string) => `pull failed${ago ? ` ${ago}` : ""}${first ? `: ${first}` : ""}`,
} as const;

/** "just now" under a minute, else "12 min ago", "3 h ago", "2 d ago". */
export function ago(at: string | number | undefined, now: number): string {
  const t = typeof at === "number" ? at : at ? Date.parse(at) : NaN;
  if (!Number.isFinite(t)) return "";
  if (now - t < 60_000) return "just now";
  const a = ageText(new Date(t).toISOString(), now);
  return a ? `${a} ago` : "";
}

export const first = (s: string | undefined): string => (s ?? "").split(/\r?\n/).find((l) => l.trim() !== "")?.trim() ?? "";

/** The line for the head of the architecture view: from doctor's repo; undefined when it has nothing to say (local mode, an older cockpit). */
export function headFrom(repo: RepoState | undefined, readAgo: string): { text: string; problem?: string } | undefined {
  if (!repo || !repo.head) return undefined;
  const head7 = repo.head.slice(0, 7);
  const text = repo.detached ? TRANSPORT_TEXT.detached(head7) : repo.branch ? TRANSPORT_TEXT.branch(repo.branch, head7, readAgo) : undefined;
  return text ? { text, ...(repo.problem ? { problem: repo.problem } : {}) } : undefined;
}

export interface PullFail {
  readonly source: string;
  readonly error: string;
  readonly at: string;
}

/** The sources whose last recorded pull failed, from the listing, and the ones an event said failed since (the newer attempt wins). */
export function failedPulls(sources: readonly SourceStatus[], events: ReadonlyMap<string, PullFail>): PullFail[] {
  const out = new Map<string, PullFail>();
  for (const s of sources) if (s.pull && !s.pull.ok) out.set(s.name, { source: s.name, error: s.pull.error ?? "", at: s.pull.at });
  for (const [k, e] of events) {
    const listed = sources.find((s) => s.name === k)?.pull;
    // an event is newer than the listing it was heard after; a later good pull in the listing ends it
    if (listed && listed.ok && Date.parse(listed.at) >= Date.parse(e.at)) continue;
    if (!out.has(k) || Date.parse(e.at) >= Date.parse(out.get(k)?.at ?? "")) out.set(k, e);
  }
  return [...out.values()];
}

/** The cockpit refused because the checked-out branch is not the written one: the branches when it says them as fields, always its own message. */
export interface BranchMismatch {
  readonly message: string;
  readonly written?: string;
  readonly checkout?: string;
}

/** Whether a refusal's message is the cockpit's branch-mismatch refusal (the text is shown as it is, never taken apart). */
/** The cockpit's stable refusal code for a checkout on another branch than the configuration names (SPEC §5.2). */
export const BRANCH_MISMATCH_CODE = "binding.branch-mismatch";

export const isBranchMismatch = (message: string): boolean => /branch mismatch/i.test(message);

/**
 * What the status bar says, when it says anything: a refused branch mismatch ("⎇ checkout, not written" where the cockpit names both
 * branches as fields, else "⎇ branch mismatch: <its message>"), and the failed pulls. Undefined: nothing needs attention.
 */
export function attention(mismatch: BranchMismatch | undefined, fails: readonly PullFail[], now: number): { text: string; tooltip: string; tone: "warning" | "error" } | undefined {
  const parts: string[] = [];
  const tip: string[] = [];
  if (mismatch) {
    parts.push(mismatch.checkout !== undefined && mismatch.written ? TRANSPORT_TEXT.differs(mismatch.checkout, mismatch.written) : TRANSPORT_TEXT.mismatch(first(mismatch.message) || mismatch.message));
    tip.push(mismatch.message, TRANSPORT_TEXT.cliDoctor);
  }
  if (fails.length) {
    parts.push(fails.length === 1 ? TRANSPORT_TEXT.failedOne(fails[0]?.source ?? "") : TRANSPORT_TEXT.failedMany(fails.length));
    for (const f of fails) tip.push(`${f.source}: pull failed ${ago(f.at, now)}${first(f.error) ? `: ${first(f.error)}` : ""}`);
    tip.push(TRANSPORT_TEXT.cli);
  }
  // a branch mismatch is an error: the window cannot act at all; a failed pull is a warning (it still works on what it read)
  return parts.length ? { text: parts.join(" \u00b7 "), tooltip: tip.join("\n"), tone: mismatch ? "error" : "warning" } : undefined;
}

/** The command line the cockpit's own message names (`CLI: …` or one in backticks), or undefined: a command is never invented. */
export function cliOf(message: string): string | undefined {
  const m = /(?:\bCLI:\s*|`)(cockpit [^`\n]+?)`?\s*$/m.exec(message) ?? /`(cockpit [^`\n]+)`/.exec(message);
  return m?.[1]?.trim();
}

/** The head's lines for a refused branch mismatch: the item's own line and the fix. */
export function mismatchHead(m: BranchMismatch): { line: string; fix: string } {
  const line = m.checkout !== undefined && m.written ? TRANSPORT_TEXT.differs(m.checkout, m.written) : TRANSPORT_TEXT.mismatch(first(m.message) || m.message);
  return { line, fix: TRANSPORT_TEXT.fix(m.written, cliOf(m.message)) };
}

/** The read-at cell of the federation table: the commit (and how long ago the pull was), a failure in the warning, the full time in the tooltip. */
export function readAtCell(s: SourceStatus, now: number): { readAt: string; readAtTip: string; readAtWarn: string; readAtWarnTip: string } {
  const sha = s.readAt ?? "";
  const age = s.pull ? ago(s.pull.at, now) : "";
  const plain = !s.pull || s.pull.ok;
  const sha7 = sha.slice(0, 7);
  return {
    readAt: sha && plain && age ? `${sha7} · ${age}` : sha,
    readAtTip: s.pull ? `${sha ? `${sha} · ` : ""}pulled ${s.pull.at}${s.pull.by ? ` (${s.pull.by})` : ""}` : "",
    readAtWarn: plain ? "" : `${TRANSPORT_TEXT.failedRow(age, first(s.pull?.error))}${sha7 ? `; showing what was read at ${sha7}` : ""}`,
    readAtWarnTip: plain ? "" : s.pull?.error ?? "",
  };
}
