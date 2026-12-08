// W8 phase 2: an approval of an ELEMENT (a spec line, a requirement) whose lines changed since the approver read them. The approval's field
// `ref` is `<repo>@<40 hex>`, the repository and commit the approver read; a package's lines query says where the element's lines are at a
// commit (?path ?line ?lineEnd); the text of those lines at the approved commit and at the checkout's HEAD is compared. Different: the marker.
// Everything is read through the cockpit's queries and the shell's own read-only git over the named mirror; a missing row, ref or checkout,
// a ref for another repository, or a path that is no plain path says nothing: no guess.

import { linesOf, refOf, sameRepo, type ApprovalLines } from "./ui/annotate.js";
import { MARK_TEXT, type ApprovalMark } from "./ui/signed.js";

/** The element marker's wording, in one place (the whole-file marker's is in ui/signed.ts). */
export const LINES_TEXT = {
  changed: "changed since",
  tip: (signer: string, sha7: string, day: string, path: string, from: number, to: number) => `Changed since ${signer} approved it at ${sha7}${day ? ` on ${day}` : ""}: ${path} lines ${from}-${to} · open the approval`,
} as const;

export { MARK_TEXT };

export interface LinesDeps {
  /** the package's lines query at a commit: its rows (?path ?line ?lineEnd ?commit ?claim) */
  lines(pkg: string, query: string, elementIri: string, commit: string): Promise<ReadonlyArray<Record<string, string>>>;
  /** the commit the named checkout's HEAD is at */
  head(repo: string): Promise<string | undefined>;
  /** a text file of the checkout at a commit */
  text(repo: string, commit: string, path: string): Promise<string | undefined>;
}

export interface LinesInput {
  readonly ref: string | undefined;
  /** what the approval is about: an element IRI */
  readonly about: string | undefined;
  readonly signer: string;
  /** the approval's date as dd.mm. (asked only when a marker is to be said) */
  readonly day: () => Promise<string>;
}

/** An element IRI: an IRI that names no kton claim or file (those are `https://kton.dev/o/<hex>`). */
export const isElementIri = (v: string | undefined): v is string => !!v && /^https?:\/\/\S+$/.test(v) && !/^https:\/\/kton\.dev\/o\//.test(v);

/** Where the element's lines are at a commit: the first row with a line (a row without one says the element is not there). */
function place(rows: ReadonlyArray<Record<string, string>>): { path: string; line: number; lineEnd: number } | undefined {
  for (const r of rows) {
    const line = Number(r["line"]);
    if (!r["path"] || !Number.isInteger(line) || line < 1) continue;
    const end = r["lineEnd"] ? Number(r["lineEnd"]) : line;
    return { path: r["path"], line, lineEnd: Number.isInteger(end) && end >= line ? end : line };
  }
  return undefined;
}

/** The marker for one approval, or undefined (nothing changed, or nothing can be said). */
export async function elementMark(deps: LinesDeps, cfg: ApprovalLines, a: LinesInput): Promise<ApprovalMark | undefined> {
  const ref = refOf(a.ref);
  if (!ref || !sameRepo(ref.repo, cfg.repo) || !isElementIri(a.about)) return undefined;
  const head = await deps.head(cfg.repo);
  if (!head || head === ref.commit) return undefined;
  const [then, now] = await Promise.all([deps.lines(cfg.package, cfg.query, a.about, ref.commit), deps.lines(cfg.package, cfg.query, a.about, head)]);
  const was = place(then);
  const is = place(now);
  if (!was || !is) return undefined;
  const [textThen, textNow] = await Promise.all([deps.text(cfg.repo, ref.commit, was.path), deps.text(cfg.repo, head, is.path)]);
  if (textThen === undefined || textNow === undefined) return undefined;
  const before = linesOf(textThen, was.line, was.lineEnd);
  const after = linesOf(textNow, is.line, is.lineEnd);
  if (!before || !after) return undefined;
  if (before.join("\n") === after.join("\n")) return undefined;
  return { text: LINES_TEXT.changed, tip: LINES_TEXT.tip(a.signer, ref.commit.slice(0, 7), await a.day(), is.path, is.line, is.lineEnd) };
}
