// A package's check query shown next to a claim's fields (the Claim page): which entries apply to a claim, the rows of a check
// normalized and capped, and the page's HTML for each state. Generic: the shell knows "problem", "detail", "field", "value", nothing
// of what a package checks. The run itself (the asks, the cache) feeds `ChecksState` from outside.

import type { Row } from "./queries.js";
import { esc, shortenHashes } from "./pages.js";
import type { SlotEntry } from "../packages/model.js";
import { applies, type Subject } from "../composition/slots.js";

/** The slot name a package declares a check with (one constant: the name is ktonpkg's call). */
export const CHECK_SLOT = "claim-check";
export const CHECKS_PER_ENTRY = 50;
export const CHECKS_PER_PAGE = 200;
/** a check asked at most this long (the ask gate is shared with the views) */
export const CHECK_TIMEOUT_S = 20;
/** an answer is used again for this long; a reopen after it asks again */
export const CHECK_FRESH_MS = 60_000;

const HEX = /^(?:https:\/\/kton\.dev\/o\/|sha256:)?([0-9a-f]{64})$/i;
const hexOf = (v: string | undefined): string | undefined => HEX.exec((v ?? "").trim())?.[1]?.toLowerCase();
const localName = (v: string): string => v.replace(/[#/]$/, "").split(/[#/]/).pop() ?? v;

/**
 * The claim-check entries that apply to a claim: the same match as every other entry (`applies`: when.kind claim, and when.type, an IRI
 * or CURIE, equal to the subject's type; none = every claim). In order, then package, then file.
 */
export function checkEntriesFor(entries: readonly SlotEntry[], subject: Subject): SlotEntry[] {
  return entries
    .filter((e) => e.slot === CHECK_SLOT && !!e.query && applies(e, subject))
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0) || a.package.localeCompare(b.package) || a.file.localeCompare(b.file));
}

export interface CheckRow {
  readonly problem: string;
  /** the package's words for the problem; without one the code is shown as given */
  readonly label?: string;
  readonly detail?: string;
  readonly field?: string;
  readonly value?: string;
}

/**
 * A check's answer as rows: `problem` is required (a row without one is no row); `label`, `detail`, `field`, `value` optional. A row whose `claim` column
 * names another claim is dropped (a query that does not honour its CLAIM binding answers for all). Identical rows count once. `total` is the
 * number of distinct rows the check answered; `rows` is cut to `cap`.
 */
export function normalizeCheckRows(rows: readonly Row[], claimHex: string, cap: number = CHECKS_PER_ENTRY): { rows: CheckRow[]; total: number } {
  const seen = new Set<string>();
  const out: CheckRow[] = [];
  for (const r of rows) {
    const problem = (r["problem"] ?? "").trim();
    if (!problem) continue;
    const claim = (r["claim"] ?? "").trim();
    if (claim && hexOf(claim) !== claimHex.toLowerCase()) continue;
    const label = (r["label"] ?? "").trim();
    const detail = (r["detail"] ?? "").trim();
    const field = localName((r["field"] ?? "").trim());
    const value = (r["value"] ?? "").trim();
    const key = [problem, label, detail, field, value].join("\u0000");
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ problem, ...(label ? { label } : {}), ...(detail ? { detail } : {}), ...(field ? { field } : {}), ...(value ? { value } : {}) });
  }
  return { rows: out.slice(0, Math.max(0, cap)), total: out.length };
}

/** One entry's state: being checked, answered (its rows and how many there were), or not run (why). */
export type CheckState =
  | { readonly status: "running" }
  | { readonly status: "ok"; readonly rows: readonly CheckRow[]; readonly total: number }
  | { readonly status: "failed"; readonly why: string };

export interface ChecksState {
  readonly entries: ReadonlyArray<{ readonly label: string; readonly state: CheckState }>;
}

/** One problem line: "⚠ <the package's label, or the code as given in mono>: <detail>", the value after it when there is one. Escaped, hashes chipped. Never words of the shell's own. */
export function checkLine(r: CheckRow): string {
  const what = r.label ? esc(r.label) : `<code>${esc(r.problem)}</code>`;
  const detail = r.detail ? `: ${shortenHashes(r.detail)}` : "";
  const value = r.value ? ` <span class="muted">(${shortenHashes(r.value)})</span>` : "";
  return `<div class="chk" data-testid="check-problem">⚠ ${what}${detail}${value}</div>`;
}

/** The page's cap applied across entries in order: each entry keeps its rows up to what is left of the page's 200. */
export function capPage(state: ChecksState, perPage: number = CHECKS_PER_PAGE): ChecksState {
  let left = perPage;
  return {
    entries: state.entries.map((e) => {
      if (e.state.status !== "ok") return e;
      const rows = e.state.rows.slice(0, Math.max(0, left));
      left -= rows.length;
      return { label: e.label, state: { status: "ok", rows, total: e.state.total } };
    }),
  };
}

export interface PlacedChecks {
  /** the line right under the title and meta: "2 problems found by <label>", one per check with problems ("" when there are none) */
  readonly answer: string;
  /** the section's HTML, to go after References ("" when no check applies) */
  readonly section: string;
  /** a field's problem lines, by the field's local name: placed under that field's line on the page */
  readonly byField: ReadonlyMap<string, string>;
}

/**
 * The checks of a Claim page. `fieldNames`: the local names of the fields the page shows as a line of their own; a problem row of such a
 * field goes under that line (and marks it), every other row (no field, a field the claim does not have, a field only in All fields)
 * stays in the section, first; then one muted line per check that has nothing to show. Nothing applies: nothing at all.
 */
export function placeChecks(state: ChecksState | undefined, fieldNames: ReadonlySet<string>): PlacedChecks {
  const none = { answer: "", section: "", byField: new Map<string, string>() };
  if (!state || state.entries.length === 0) return none;
  const capped = capPage(state);
  const byField = new Map<string, string[]>();
  const answers: string[] = [];
  const loose: string[] = [];
  const muted: string[] = [];
  for (const e of capped.entries) {
    const label = esc(e.label);
    const s = e.state;
    if (s.status === "running") {
      muted.push(`<div class="muted" data-testid="check-running">${label}: checking…</div>`);
    } else if (s.status === "failed") {
      muted.push(`<div class="muted" data-testid="check-not-run" title="${esc(s.why)}">${label}: check not run: ${esc(s.why)}</div>`);
    } else if (s.total === 0) {
      muted.push(`<div class="muted" data-testid="check-clean">${label}: checked, no problems</div>`);
    } else {
      answers.push(`<div class="chk" data-testid="check-answer"><a href="#" data-check-first>${s.total === 1 ? "1 problem" : `${s.total} problems`} found by ${label}</a></div>`);
      for (const r of s.rows) {
        if (r.field !== undefined && fieldNames.has(r.field)) byField.set(r.field, [...(byField.get(r.field) ?? []), checkLine(r)]);
        else loose.push(checkLine(r));
      }
      if (s.rows.length < s.total) loose.push(`<div class="muted" data-testid="check-cut">showing ${s.rows.length} of ${s.total} problems (${label})</div>`);
    }
  }
  const section = `<section class="checks" data-testid="checks"><h2>Checks</h2>${loose.join("")}${muted.join("")}<div><button class="ghost" data-check-again data-testid="check-again">Check again</button></div></section>`;
  return { answer: answers.join(""), section, byField: new Map([...byField].map(([k, v]) => [k, v.join("")])) };
}

/** A field's line wrapped with its problem lines under it, and marked with a bar; unchanged when it has none. */
export function withChecks(lineHtml: string, field: string, byField: ReadonlyMap<string, string>): string {
  const under = byField.get(field);
  return under ? `<div class="chk-field" data-testid="check-field" data-field="${esc(field)}">${lineHtml}${under}</div>` : lineHtml;
}
