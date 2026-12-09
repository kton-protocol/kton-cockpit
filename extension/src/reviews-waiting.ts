// Reviews waiting: the commits of several repositories that are not on origin/<branch> and have no signed review, as the rows of a
// host source. The same logic as the push block (requireReviewed with base "@upstream": sources.reviewedState, the review of a
// commit from the reviews query); only the shape differs: one row per commit over many repositories.
// The window config (.kton/local/host.json) maps a source id of a package to it, instead of a command line:
//   "reviewsWaiting": { "<package>/<id>": { "reviews": "<package>/<query>", "repos": [ { "lane": "...", "repo": "<mirror name>", "head": "<branch>" } ], "all": false } }
// `repo` is a mirror under kton.sources.dir (as every repo of a source), `reviews` the query that answers approvedCommit, by, and the
// review claim. `all: true` also lists the commits that have a review (the column `reviewed` says which).
import type { ReviewedState } from "./ui/sources.js";
import { UPSTREAM } from "./ui/sources.js";
import { reviewedSha } from "./ui/annotate.js";
import { reviewOfCommit } from "./push.js";

export const REVIEWS_WAITING_COLUMNS = ["lane", "repo", "branch", "commit", "title", "author", "since", "review", "reviewed", "status"] as const;

export interface ReviewsWaitingSpec {
  /** "<package>/<query>" (or just "<query>" in the source's own package) */
  readonly reviews: string;
  readonly repos: ReadonlyArray<{ readonly lane: string; readonly repo: string; readonly head: string }>;
  readonly all?: boolean;
}

/** One mapped entry of the config, or why it is not usable; a bad one is left out with a log line, never guessed. */
export function parseReviewsWaiting(v: unknown): ReviewsWaitingSpec | string {
  const o = v as Record<string, unknown> | null;
  if (!o || typeof o !== "object" || Array.isArray(o)) return "must be an object {reviews, repos}";
  if (typeof o["reviews"] !== "string" || !o["reviews"].trim()) return "reviews must name a query";
  if (!Array.isArray(o["repos"]) || o["repos"].length === 0) return "repos must be a non-empty list of {lane, repo, head}";
  const repos: Array<{ lane: string; repo: string; head: string }> = [];
  for (const r of o["repos"]) {
    const x = r as Record<string, unknown> | null;
    if (!x || typeof x !== "object" || typeof x["repo"] !== "string" || !x["repo"] || typeof x["head"] !== "string" || !x["head"] || (x["lane"] !== undefined && typeof x["lane"] !== "string")) return "every repo needs repo and head (strings) and may have a lane";
    repos.push({ lane: (x["lane"] as string | undefined) ?? "", repo: x["repo"], head: x["head"] });
  }
  return { reviews: o["reviews"].trim(), repos, ...(o["all"] === true ? { all: true } : {}) };
}

type ReviewRow = Record<string, { value?: string }>;

export interface ReviewsWaitingDeps {
  /** the rows of the reviews query, or why they cannot be read */
  reviews(query: string): Promise<{ rows: ReadonlyArray<ReviewRow> } | { why: string }>;
  reviewedState(repo: string, head: string, reviewOf: (sha: string) => string | undefined, base: string): Promise<ReviewedState | { why: string }>;
}

type Row = Record<(typeof REVIEWS_WAITING_COLUMNS)[number], string>;
// a repository that cannot be read: line 1 says which, `status` marks the row so a view keeps it out of a group's count (rows option notCounted)
const unavailable = (lane: string, repo: string, branch: string, why: string): Row => ({ lane, repo, branch, commit: "", title: `${repo} · unavailable`, author: "", since: "", review: `unavailable: ${why}`, reviewed: "no", status: "unavailable" });

/**
 * The rows: one per commit waiting for a review (not on origin/<head>, no review claim naming its full id), oldest first by commit time;
 * a repository that cannot be read is one row "unavailable: <why>" (first, never dropped); a repository with nothing waiting adds none.
 */
export async function reviewsWaitingRows(spec: ReviewsWaitingSpec, deps: ReviewsWaitingDeps): Promise<{ rows: Row[] }> {
  const got = await deps.reviews(spec.reviews);
  if ("why" in got) return { rows: spec.repos.map((r) => unavailable(r.lane, r.repo, r.head, `the reviews cannot be read: ${got.why}`)) };
  const down: Row[] = [];
  const list: Row[] = [];
  for (const r of spec.repos) {
    const st = await deps.reviewedState(r.repo, r.head, (sha) => (reviewedSha(sha, got.rows) === "no review found" ? undefined : "reviewed"), UPSTREAM);
    if ("why" in st) {
      down.push(unavailable(r.lane, r.repo, r.head, st.why));
      continue;
    }
    for (const c of st.commits) {
      const rv = reviewOfCommit(c.sha, got.rows);
      if (rv && !spec.all) continue;
      list.push({ lane: r.lane, repo: r.repo, branch: r.head, commit: c.sha, title: c.subject, author: c.author, since: c.date, review: rv ? `${rv.reviewer}${rv.reviewId ? ` · ${rv.reviewId}` : ""}` : "none", reviewed: rv ? "yes" : "no", status: "" });
    }
  }
  list.sort((a, b) => Date.parse(a.since) - Date.parse(b.since) || a.repo.localeCompare(b.repo) || a.commit.localeCompare(b.commit));
  return { rows: [...down, ...list] };
}
