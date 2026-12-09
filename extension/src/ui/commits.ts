// Commits picked, never typed (D25 Q2): a `ref` that holds a commit is `<repo>@<40 hex>`. Pure: the option that declares the pick, the
// groups and items of the quick pick, the field's label, and the check. Git and the window's rows come in as values.
import { ageWords, escapeIcons, type RefPickItem } from "./refs.js";

/** THE one place that says what a commit reference looks like: a repository name, "@", the full id (40 or 64 hex). Change it here. */
export const COMMIT_REF = /^([A-Za-z0-9][A-Za-z0-9._-]*)@([0-9a-f]{40}(?:[0-9a-f]{24})?)$/;
/** A full commit id: 40 hex (SHA-1 repositories) or 64 (SHA-256 ones). */
export const isFullSha = (v: string): boolean => /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(v);
/** The repository name and full id of `<repo>@<40 hex>`, or undefined. */
export const parseCommitRef = (v: string): { repo: string; sha: string } | undefined => {
  const m = COMMIT_REF.exec(v.trim());
  return m ? { repo: m[1] as string, sha: m[2] as string } : undefined;
};
export const commitRef = (repo: string, sha: string): string => `${repo}@${sha}`;

/** Fields that hold a commit in Compose, where no use declares them: template name -> [field, title of the pick]. */
export const COMMIT_FIELDS: Readonly<Record<string, Readonly<Record<string, string>>>> = {
  reviews: { ref: "Commit to review" },
  opens: { ref: "Commit to open" },
  // coordination (09.12.): decides.ref and closes.ref take the same <repo>@<40 hex> form; no title of their own yet, so the pick says "Pick a commit for ref"
  decides: { ref: "" },
  closes: { ref: "" },
};
export const isCommitField = (template: string, field: string): boolean => COMMIT_FIELDS[template]?.[field] !== undefined;
/** The pick's title from the field's label, else "Pick a commit for <field>". */
export const commitPickTitle = (template: string | undefined, field: string): string => (template && COMMIT_FIELDS[template]?.[field]) || `Pick a commit for ${field}`; // an empty title: the generic one

export interface CommitDecl {
  readonly field: string;
  /** a column of the act's row naming the repository, and one naming the commit */
  readonly repo?: string;
  readonly commit?: string;
  /** `|recent`: an act pick ends with "Recent in <repo>" */
  readonly recent: boolean;
  /** `|free`: a last item "Type something else…": the field may hold other text (a file path) */
  readonly free: boolean;
}
const NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** The declarations of the option `pickCommit` for one control: `"[control:]<field>[|repo=<column>][|commit=<column>][|recent][|free]"`. */
export function parsePickCommit(raw: unknown, control: string): { decls: CommitDecl[]; errors: string[] } {
  const list = Array.isArray(raw) ? raw : typeof raw === "string" ? [raw] : [];
  const decls: CommitDecl[] = [];
  const errors: string[] = [];
  for (const x of list) {
    const bad = (why: string) => errors.push(`pickCommit ${JSON.stringify(x)}: ${why}; it reads "[control:]<field>[|repo=<column>][|commit=<column>][|recent][|free]"`);
    if (typeof x !== "string") {
      errors.push(`pickCommit: ${JSON.stringify(x)} is not a text`);
      continue;
    }
    const [head = "", ...opts] = x.trim().split("|");
    const m = /^(?:([^:|]+):)?(.*)$/.exec(head) as RegExpExecArray;
    if (m[1] !== undefined && m[1] !== control) continue;
    const field = (m[2] as string).trim();
    if (!NAME.test(field)) {
      bad("the field is not a name");
      continue;
    }
    let repo: string | undefined;
    let commit: string | undefined;
    let recent = false;
    let free = false;
    let ok = true;
    for (const o of opts.map((s) => s.trim())) {
      const kv = /^(repo|commit)=(.+)$/.exec(o);
      if (o === "recent") recent = true;
      else if (o === "free") free = true;
      else if (kv && NAME.test(kv[2] as string)) {
        if (kv[1] === "repo") repo = kv[2];
        else commit = kv[2];
      } else ok = false;
    }
    if (!ok) bad("an entry after the field is repo=<column>, commit=<column>, recent or free");
    else decls.push({ field, ...(repo ? { repo } : {}), ...(commit ? { commit } : {}), recent, free });
  }
  return { decls, errors };
}

export interface CommitCand {
  readonly group: "row" | "waiting" | "opened" | "recent";
  readonly repo: string;
  readonly sha: string;
  readonly subject: string;
  readonly author: string;
  /** ISO time */
  readonly date: string;
  /** "reviewed" or "not reviewed" when known */
  readonly review?: string;
}
const GROUPS: ReadonlyArray<readonly [Exclude<CommitCand["group"], "recent">, string]> = [
  ["row", "On this row"],
  ["waiting", "Waiting for review"],
  ["opened", "Opened in this view"],
];
export const FREE_TEXT_ITEM = "Type something else…";
export const FREE_HEX = "free:";
export const FILE_ITEM = "Pick a file…";
export const FILE_HEX = "file:";
/** The muted note for a repository whose recent commits cannot be listed; a reason git gave (ownership) is named, any other case keeps the plain words. */
export const noMirrorNote = (repo: string, reason?: "ownership"): string =>
  reason === "ownership" ? `${repo}: git refuses this repository: owned by another user (safe.directory)` : `${repo}: not on this host, so its recent commits aren't listed`;

/**
 * The pick: "On this row", "Waiting for review", "Opened in this view", then (when asked) "Recent in <repo>" per repository; newest first
 * within a group, a commit once (the first group wins), empty groups left out. Item: label = the subject, description = "<repo> · <author> ·
 * 2 h", detail = "<repo>@<7 hex>" and the review state. `preselect`: the one commit of "On this row", when it holds exactly one.
 */
export function commitPickItems(cands: readonly CommitCand[], now: number, o: { readonly noMirror?: ReadonlyArray<string | { readonly repo: string; readonly reason?: "ownership" }>; readonly free?: boolean } = {}): { items: RefPickItem[]; preselect?: string } {
  const out: RefPickItem[] = [];
  const seen = new Set<string>();
  const newest = (a: CommitCand, b: CommitCand) => (Date.parse(b.date) || 0) - (Date.parse(a.date) || 0);
  const add = (list: readonly CommitCand[], title: string, sort: boolean) => {
    const mine = (sort ? [...list].sort(newest) : list).filter((c) => !seen.has(commitRef(c.repo, c.sha)));
    if (!mine.length) return;
    out.push({ kind: "separator", label: title });
    for (const c of mine) {
      const hex = commitRef(c.repo, c.sha);
      seen.add(hex);
      const age = ageWords(c.date, now);
      out.push({ kind: "item", label: escapeIcons(c.subject || `${c.repo}@${c.sha.slice(0, 7)}`), description: escapeIcons(`${c.repo}${c.author ? ` · ${c.author}` : ""}${age ? ` · ${age}` : ""}`), detail: escapeIcons(`${c.repo}@${c.sha.slice(0, 7)}${c.review ? ` · ${c.review}` : ""}`), hex });
    }
  };
  const rowOnes = cands.filter((c) => c.group === "row");
  for (const [g, title] of GROUPS) add(cands.filter((c) => c.group === g), title, g !== "row");
  const recentRepos = [...new Set(cands.filter((c) => c.group === "recent").map((c) => c.repo))];
  for (const r of recentRepos) add(cands.filter((c) => c.group === "recent" && c.repo === r), `Recent in ${r}`, true);
  for (const r of o.noMirror ?? []) out.push({ kind: "separator", label: typeof r === "string" ? noMirrorNote(r) : noMirrorNote(r.repo, r.reason) });
  if (o.free) out.push({ kind: "item", label: FILE_ITEM, hex: FILE_HEX }, { kind: "item", label: FREE_TEXT_ITEM, hex: FREE_HEX });
  const one = rowOnes.length === 1 ? commitRef((rowOnes[0] as CommitCand).repo, (rowOnes[0] as CommitCand).sha) : undefined;
  return { items: out, ...(one ? { preselect: one } : {}) };
}

/** The field's label, name first as in B12: "app: parse lane config · d19-app@318ebf9". */
export const commitLabel = (c: { repo: string; sha: string; subject?: string }): string => `${c.subject ? `${c.subject} · ` : ""}${c.repo}@${c.sha.slice(0, 7)}`;

/** One line of "Commit referenced". */
export interface CommitLine {
  readonly state: "known" | "unreadable" | "short" | "file";
  readonly chip: string;
  readonly subject?: string;
  readonly detail?: string;
}
/** What the window can say of a commit: its subject, author and date, or that it cannot read it. */
export type CommitFacts = { readonly subject: string; readonly author: string; readonly date: string } | undefined;

/**
 * The check of a commit field, said like the reference check and never blocking. A value that is no `<repo>@<hex>` at all (a file path, a
 * word) says nothing: `free` fields allow it. A `<repo>@` with a short hex says it is too short; a full one is read through `facts`.
 */
export async function checkCommitRef(value: string, facts: (repo: string, sha: string) => Promise<CommitFacts>, fileExists?: (path: string) => Promise<boolean>): Promise<CommitLine | undefined> {
  const v = value.trim();
  if (!v) return undefined;
  const full = parseCommitRef(v);
  if (full) {
    const f = await facts(full.repo, full.sha);
    const chip = `${full.repo}@${full.sha.slice(0, 7)}`;
    return f ? { state: "known", chip, subject: f.subject, detail: `${full.repo}${f.author ? ` · ${f.author}` : ""}${f.date ? ` · ${f.date.slice(0, 10)}` : ""}` } : { state: "unreadable", chip };
  }
  const short = /^([A-Za-z0-9][A-Za-z0-9._-]*)@([0-9a-f]{4,63})$/.exec(v);
  if (short) return { state: "short", chip: `${short[1]}@${short[2]}` };
  // a plain repo-relative path that exists in the workspace: said as a file (muted); anything else says nothing
  if (fileExists && v.length < 500 && !v.startsWith("/") && !/(^|\/)\.\.(\/|$)/.test(v) && !/[\\:\n]/.test(v) && (await fileExists(v))) return { state: "file", chip: v };
  return undefined;
}
export const commitLineText = (l: CommitLine): string =>
  l.state === "known" ? `[${l.chip}] ${l.subject ?? ""}${l.detail ? ` · ${l.detail}` : ""}` : l.state === "unreadable" ? `${l.chip} can't be read on this host` : l.state === "file" ? `${l.chip} · file` : `${l.chip} · too short: a commit is the full id`;

const esc = (s: string): string => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;").replace(/'/g, "&#39;");
export function commitLineHtml(l: CommitLine): string {
  if (l.state === "known") return `<div class="ref-line" data-ref="commit"><span class="chip">[${esc(l.chip)}]</span> <span>${esc(l.subject ?? "")}</span>${l.detail ? ` <span class="muted">· ${esc(l.detail)}</span>` : ""}</div>`;
  if (l.state === "unreadable") return `<div class="ref-line warn" data-ref="unreadable"><span class="chip">[${esc(l.chip)}]</span> can't be read on this host</div>`;
  if (l.state === "file") return `<div class="ref-line muted" data-ref="file">${esc(l.chip)} · file</div>`;
  return `<div class="ref-line muted" data-ref="short">${esc(l.chip)} · too short: a commit is the full id</div>`;
}
/** What the sign dialog shows: nothing without a line. */
export const commitSectionHtml = (l: CommitLine | undefined): string => (l ? `<section class="blk" data-testid="commit-referenced"><h2>Commit referenced</h2>${commitLineHtml(l)}</section>` : "");

/**
 * Whether a repo-relative path is a file of the workspace: in ANY of its folders (the file pick returns the path relative to the folder that
 * holds the file, whichever root that is, so the check cannot look in the first folder only).
 */
export async function existsInAnyFolder(folders: readonly string[], path: string, isFile: (folder: string, path: string) => Promise<boolean>): Promise<boolean> {
  for (const f of folders) if (await isFile(f, path)) return true;
  return false;
}

/** The commits a view session opened (the panel's looked-at list: `kton-src:/<repo>/<path>?<40 hex>`), as repo and full id, newest last. */
export function openedCommits(opened: readonly string[]): Array<{ repo: string; sha: string }> {
  const out: Array<{ repo: string; sha: string }> = [];
  for (const r of opened) {
    const m = /^kton-src:\/([A-Za-z0-9][A-Za-z0-9._-]*)\/[^?]*\?([0-9a-f]{40}(?:[0-9a-f]{24})?)(?:[#&]|$)/.exec(r);
    if (m && !out.some((x) => x.repo === m[1] && x.sha === m[2])) out.push({ repo: m[1] as string, sha: m[2] as string });
  }
  return out;
}
