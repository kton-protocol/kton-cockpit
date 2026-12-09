// The "push OK per branch" block's model (requireReviewed with base "@upstream", host@1 act): what the header says, the rows
// of the commits not on origin/<branch> (those without a review first), and whether the act is on. Pure: the state comes from
// sources.reviewedState, the reviews from the use's reviews query; nothing is guessed.
import { isFullSha } from "./ui/commits.js";
import type { ReviewedState } from "./ui/sources.js";

export interface PushRow {
  readonly sha: string;
  readonly short: string;
  readonly subject: string;
  /** the signer label of the review, and a short claim id: absent for a commit without a review */
  readonly reviewer?: string;
  readonly reviewId?: string;
}

export interface PushModel {
  readonly repo: string;
  readonly branch: string;
  /** what the host act is about: the row the shell serves it (`<repo>@<branch>`) */
  readonly target: string;
  /** "ready" (commits to push), "nothing" (up to date: no act), "unavailable" (origin/<branch> cannot be said: the act is off) */
  readonly state: "ready" | "nothing" | "unavailable";
  /** the answer first, e.g. "main: 3 commits not on origin/main · 2 without review · fetched 2 h ago" */
  readonly header: string;
  readonly rows: readonly PushRow[];
  /** the act's label ("Push to origin/main") and, when it is off, why and what to do; absent: no act at all */
  readonly act?: { readonly label: string; readonly disabled?: string };
  /** the head commit the block checked: the row the act is about carries it as `sha` (a mapped line may push exactly it) */
  readonly headSha?: string;
  /** the key the window maps the use's host act under ("<package>/<id>"): the block says it when the act is not mapped */
  readonly actId?: string;
}

const SHORT = 7;

/** "fetched just now", "fetched 12 min ago", "fetched 2 h ago", "fetched 3 d ago". */
export function fetchedAgo(fetchedAt: number | undefined, now: number): string | undefined {
  if (fetchedAt === undefined) return undefined;
  const s = Math.max(0, Math.round((now - fetchedAt) / 1000));
  if (s < 60) return "fetched just now";
  const m = Math.round(s / 60);
  if (m < 60) return `fetched ${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 48) return `fetched ${h} h ago`;
  return `fetched ${Math.round(h / 24)} d ago`;
}

const plural = (n: number, one: string, many: string): string => (n === 1 ? one : many);

/** The review of a commit among the reviews query's rows: the signer label and a short claim id (hex of its IRI or id). */
export function reviewOfCommit(sha: string, reviews: ReadonlyArray<Record<string, { value?: string }>>): { reviewer: string; reviewId?: string } | undefined {
  const full = isFullSha(sha.toLowerCase());
  if (!full) return undefined;
  const hit = reviews.find((r) => (r["approvedCommit"]?.value ?? "").trim().toLowerCase() === sha.toLowerCase());
  if (!hit) return undefined;
  const id = ["claim", "review", "d", "id"].map((k) => hit[k]?.value ?? "").find((v) => /[0-9a-f]{8,}/i.test(v));
  const hex = id ? /([0-9a-f]{8,64})(?![0-9a-f])/i.exec(id)?.[1] : undefined;
  return { reviewer: hit["by"]?.value ?? "?", ...(hex ? { reviewId: hex.slice(0, 8).toLowerCase() } : {}) };
}

/** The reason the act is off when commits have no review: "2 of 3 commits have no review: abc1234, def5678" (three hashes, then +N more). */
export function missingReason(missing: readonly string[], total: number): string {
  const shown = missing.slice(0, 3).map((s) => s.slice(0, SHORT));
  const more = missing.length > 3 ? `, +${missing.length - 3} more` : "";
  return `${missing.length} of ${total} ${plural(total, "commit", "commits")} ${plural(missing.length, "has", "have")} no review: ${shown.join(", ")}${more}`;
}

/** The model of one push block; `st` is the review state at base "@upstream" or why it cannot be said. */
export function pushModel(input: { readonly repo: string; readonly name?: string; readonly branch: string; readonly st: ReviewedState | { readonly why: string }; readonly reviews: ReadonlyArray<Record<string, { value?: string }>>; readonly now: number }): PushModel {
  const { repo, branch, st } = input;
  // the block's own title (the package's label), else the repository's folder name: one block per repository reads alike otherwise
  const name = input.name?.trim() || repo.split("/").filter(Boolean).pop() || repo;
  const target = `${repo}@${branch}`;
  const label = `Push to origin/${branch}`;
  if ("why" in st) return { repo, branch, target, state: "unavailable", header: name, rows: [], act: { label, disabled: st.why } };
  const age = fetchedAgo(st.upstream?.fetchedAt, input.now);
  if (st.commits.length === 0) return { repo, branch, target, state: "nothing", header: `${name} · ${branch}: nothing to push${age ? ` · ${age}` : ""}`, rows: [] };
  const rows: PushRow[] = st.commits.map((c) => {
    const r = reviewOfCommit(c.sha, input.reviews);
    return { sha: c.sha, short: c.sha.slice(0, SHORT), subject: c.subject, ...(r ? { reviewer: r.reviewer, ...(r.reviewId ? { reviewId: r.reviewId } : {}) } : {}) };
  });
  // the full-sha rule of the gate decides (reviewOfCommit is the same one): a commit without a review comes first
  const missing = rows.filter((r) => r.reviewer === undefined);
  const ordered = [...missing, ...rows.filter((r) => r.reviewer !== undefined)];
  const n = rows.length;
  const state = `${missing.length === 0 ? "all reviewed" : `${missing.length} without review`}`;
  const header = `${name} · ${branch}: ${n} ${plural(n, "commit", "commits")} not on origin/${branch} · ${state}${age ? ` · ${age}` : ""}${st.truncated ? ` · ${st.capped ?? "not all checked"}` : ""}`;
  const blocked = st.truncated ? `not all commits were checked (${st.capped ?? "capped"})${missing.length ? `; ${missingReason(missing.map((m) => m.sha), n)}` : ""}` : missing.length ? missingReason(missing.map((m) => m.sha), n) : undefined;
  return { repo, branch, target, state: "ready", header, rows: ordered, ...(st.upstream?.head ? { headSha: st.upstream.head } : {}), act: { label, ...(blocked ? { disabled: blocked } : {}) } };
}
