// The jobs block's model (JOB-MONITOR-PLAN.md PR 3, ui-design's layout go 09.12.): what the shell hands the block in `options.jobs`. Pure: the tree
// of a root, the runs and requests placed in it, and the words of each job; the block (media/workbench/viewers/jobs) only draws it.
import { ageWords } from "../ui/refs.js";
import { badgeOf, jobsTree, placeRuns, stateWord, type Job, type JobAct, type JobNode, type JobState, type LoadedForJobs, type RequestRow, type RunRow } from "./tree.js";

/** The default limit of a running request without an update. */
export const DEFAULT_STALE_MS = 24 * 3600_000;

/** "90m", "12h", "3d" as milliseconds; anything else (no unit, zero, negative, a fraction, over a year, a non-string) is undefined, so the default stands. */
export function parseStaleAfter(v: unknown): number | undefined {
  const m = typeof v === "string" ? /^\s*(\d{1,4})\s*([mhd])\s*$/i.exec(v) : null;
  if (!m) return undefined;
  const n = Number(m[1]);
  const ms = n * ({ m: 60_000, h: 3600_000, d: 86_400_000 } as const)[(m[2] as string).toLowerCase() as "m" | "h" | "d"];
  return n > 0 && ms <= 366 * 86_400_000 ? ms : undefined;
}

/** The root that means every admitted package. */
export const ALL_PACKAGES = "*";

export interface JobsOptions {
  /** the root path `<package>[/<composition>[/<part>…]]`, or `*` for every package; default: the one the window is in */
  readonly root?: string;
  /** levels shown below the root (a literal string such as "2" in a plan) */
  readonly depth?: string | number;
  /** which kinds of job are listed: `ray`, `request`; default both */
  readonly kinds?: readonly string[];
  /** how long a request that runs by a started claim may go without an update before its row says so: "90m", "12h", "3d"; default 24 h; a bad value is ignored */
  readonly staleAfter?: string;
}

export interface ModelAct {
  readonly label: string;
  readonly kind: "run" | "request";
  /** it needs values the place of the act supplies: the empty state shows it disabled, with that said */
  readonly needs: boolean;
}
export interface ModelNode {
  readonly id: string;
  readonly name: string;
  readonly depth: number;
  /** the names from the root to here: the path line at a narrow width ("a › b › c") */
  readonly path: readonly string[];
  readonly parent?: string;
  /** a badge only for a node with jobs at or below it: the strongest state, its word and how many jobs are in it */
  readonly badge?: { readonly state: JobState; readonly word: string; readonly count: number };
  /** jobs placed at this node itself */
  readonly jobs: number;
  readonly acts: readonly ModelAct[];
  /** children the depth left out */
  readonly hidden?: number;
}
export interface ModelJob {
  readonly id: string;
  readonly node: string;
  readonly kind: "ray" | "request";
  readonly state: JobState;
  /** "running", "waiting for answer · 2 d", "cancelled: window closed" */
  readonly word: string;
  readonly at?: string;
  /** the D26 age: "now", "2 min", "3 h", "2 d" */
  readonly when: string;
  /** what the job acted on: the act's label, else its ray */
  readonly target: string;
  /** the first line of the reason a failed or cancelled job gives, in the person's words ("the window closed") */
  readonly why?: string;
  /** the reason as the cockpit gave it (the tooltip), when the words changed it */
  readonly whyRaw?: string;
  /** "by cron", "by <person>" */
  readonly by: string;
  /** the same person, started in another window */
  readonly other: boolean;
  /** the detail's first line: "Capture · failed at step 3 of 5: <reason>" */
  readonly answer: string;
  readonly act?: string;
  readonly runId?: string;
  readonly request?: string;
  readonly answered?: string;
  /** the id of what the run produced, when it names a claim: the one thing "Open result" opens */
  readonly result?: string;
  readonly start?: string;
  /** a request that runs by a started claim and has had no update past the limit: for how long (the age of the newest started claim) */
  readonly stale?: { readonly for: string };
  /** the newest started claim (a Claim-page link in the detail) */
  readonly startedClaim?: string;
  /** who said the request started (a request job that runs by a started claim) */
  readonly startedBy?: string;
  /** the run slug a started claim names (its field `run`) */
  readonly slug?: string;
  readonly end?: string;
  /** earlier runs of the same request */
  readonly history: number;
  /** the verb that says the same: `cockpit run status <id>` */
  readonly cli?: string;
}
export interface JobsModel {
  readonly ok: true;
  readonly title: string;
  readonly root: string;
  /** "2 running · 1 failed" (the states that need a look), else how many jobs there are */
  readonly header: string;
  readonly nodes: readonly ModelNode[];
  readonly jobs: readonly ModelJob[];
  /** runs of another origin (cli, schedule, observed): not placed here */
  readonly elsewhere: number;
  readonly kinds: readonly string[];
}
export interface JobsModelFailed {
  readonly ok: false;
  readonly why: string;
}

export interface JobsInput {
  readonly loaded: LoadedForJobs;
  readonly runs: readonly RunRow[];
  readonly requests?: readonly RequestRow[];
  readonly options: JobsOptions;
  /** the root to use when the block names none */
  readonly defaultRoot: string;
  readonly now: number;
  /** this window's identity name */
  readonly me: string;
  /** whether this window started the run */
  readonly mine: (runId: string) => boolean;
}

const WORD: Readonly<Record<JobState, string>> = { running: "running", queued: "queued", done: "done", failed: "failed", cancelled: "cancelled", waiting: "waiting for answer" };
const HEADER_STATES: readonly JobState[] = ["failed", "waiting", "running", "queued"];

const asObj = (v: unknown): Record<string, unknown> | undefined => {
  let x = v;
  if (typeof x === "string") {
    try {
      x = JSON.parse(x);
    } catch {
      return undefined;
    }
  }
  return x && typeof x === "object" && !Array.isArray(x) ? (x as Record<string, unknown>) : undefined;
};
const strOf = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined);

/** The 64 hex of a claim id (`sha256:<hex>` or `https://kton.dev/o/<hex>`), else undefined. */
export function claimHex(v: unknown): string | undefined {
  const s = strOf(v);
  const m = s ? /^(?:sha256:|https:\/\/kton\.dev\/o\/)([0-9a-f]{64})$/.exec(s) : undefined;
  return m ? (m[1] as string) : undefined;
}

/** What a run produced, when it names a claim: a string id, or an object holding `claim`, `foton` or `id`. */
export function resultOf(result: unknown): string | undefined {
  const direct = claimHex(result);
  if (direct) return `sha256:${direct}`;
  const o = asObj(result);
  for (const k of ["claim", "foton", "id"]) {
    const h = claimHex(o?.[k]);
    if (h) return `sha256:${h}`;
  }
  return undefined;
}

/** "step 3 of 5" / "step 3" from what the run recorded: the steps taken so far, and the total when the record carries it. */
function stepWords(run: RunRow | undefined): string {
  const r = run as (RunRow & { readonly steps?: readonly string[]; readonly stepCount?: number }) | undefined;
  const n = r?.steps?.length ?? 0;
  if (n === 0) return "";
  const total = typeof r?.stepCount === "number" && r.stepCount >= n ? r.stepCount : undefined;
  return total ? `step ${n} of ${total}` : `step ${n}`;
}

/** A reason in the person's words: the serve connection is the window, so a run cancelled because it ended says the window closed. The raw reason stays in the tooltip. */
export function reasonWords(raw: string): string {
  return /serve connection (ended|closed)/i.test(raw) ? "the window closed" : raw;
}

function firstLine(s: string | undefined): string {
  return (s ?? "").split("\n")[0]?.trim() ?? "";
}

function jobView(job: Job, node: JobNode | undefined, o: JobsInput): ModelJob {
  const origin = asObj(job.run?.origin) ?? asObj(job.request?.origin);
  const act: JobAct | undefined = node?.acts.find((a) => a.act === job.act);
  const target = act?.label ?? job.act ?? "";
  const kindOfOrigin = strOf(origin?.["kind"]);
  const who = kindOfOrigin === "schedule" ? "cron" : strOf(origin?.["identity"]) ?? "";
  const other = !!who && who === o.me && !!job.run && !o.mine(job.run.id);
  const step = stepWords(job.run);
  const whyRaw = firstLine(job.why ?? job.run?.error);
  const why = reasonWords(whyRaw);
  const words = stateWord({ ...job, ...(why ? { why } : {}) }, o.now);
  const started = job.state === "running" && job.kind === "request" ? job.request?.started : undefined;
  const startedAt = started?.at ? Date.parse(started.at) : NaN;
  const limit = parseStaleAfter(o.options.staleAfter) ?? DEFAULT_STALE_MS;
  const staleFor = started && Number.isFinite(startedAt) && o.now - startedAt > limit ? ageWords(started.at, o.now) : "";
  let answer: string;
  switch (job.state) {
    case "failed":
      answer = `${target || "Run"} · failed${step ? ` at ${step}` : ""}${why ? `: ${why}` : ""}`;
      break;
    case "running": {
      const since = job.kind === "request" && job.request?.started ? ageWords(job.request.started.at ?? job.at, o.now) : "";
      answer = `${target || "Run"} · running${staleFor ? ` · no update for ${staleFor}` : since ? ` · since ${since}` : step ? ` · ${step}` : ""}`;
      break;
    }
    case "waiting":
      answer = `${target || "Request"} · waiting for answer${ageWords(job.at, o.now) ? ` · ${ageWords(job.at, o.now)}` : ""}`;
      break;
    case "cancelled":
      answer = `${target || "Run"} · cancelled${why ? `: ${why}` : ""}`;
      break;
    case "queued":
      answer = `${target || "Run"} · queued`;
      break;
    default:
      answer = `${target || "Run"} · done`;
  }
  const result = job.state === "done" || job.state === "failed" ? resultOf((job.run as { result?: unknown } | undefined)?.result) : undefined;
  return {
    id: job.id,
    node: job.node,
    kind: job.kind,
    state: job.state,
    word: job.why === "declined" && job.kind === "request" ? "declined" : words.text.replace(/^\$\([^)]*\)\s*/, ""),
    ...(job.at ? { at: job.at } : {}),
    when: ageWords(job.at, o.now),
    ...(why && (job.state === "cancelled" || job.state === "failed") ? { why, ...(whyRaw !== why ? { whyRaw } : {}) } : {}),
    target,
    by: who ? `by ${who}` : "",
    other,
    answer,
    ...(job.act ? { act: job.act } : {}),
    ...(job.run ? { runId: job.run.id } : {}),
    ...(job.request ? { request: job.request.claim } : {}),
    ...(job.request?.answered ? { answered: job.request.answered.claim } : {}),
    ...(result ? { result } : {}),
    ...(job.run?.start ? { start: job.run.start } : job.state === "running" && job.request?.started?.at ? { start: job.request.started.at } : {}),
    ...(staleFor ? { stale: { for: staleFor } } : {}),
    ...(started ? { startedClaim: started.claim } : {}),
    ...(job.state === "running" && job.request?.started?.by ? { startedBy: job.request.started.by } : {}),
    ...(job.state === "running" && job.request?.started?.run ? { slug: job.request.started.run } : {}),
    ...(job.run?.end ? { end: job.run.end } : {}),
    history: (job.history?.length ?? 0) + (job.state === "running" ? job.request?.started?.earlier ?? 0 : 0),
    ...(job.run ? { cli: `cockpit run status ${job.run.id}` } : {}),
  };
}

/** The tree below the root: one package's, or every admitted package under one synthetic root. */
export function rootedTree(loaded: LoadedForJobs, root: string, depth: number): JobNode | { readonly why: string } {
  if (root !== ALL_PACKAGES) return jobsTree(loaded, root, depth);
  const kids: JobNode[] = [];
  for (const name of Object.keys(loaded.packages).sort()) {
    const t = jobsTree(loaded, name, Math.max(0, depth - 1));
    if (!("why" in t)) kids.push(t);
  }
  if (!kids.length) return { why: "no admitted package" };
  return { id: ALL_PACKAGES, name: "All packages", kind: "package", keys: { package: "" }, acts: [], children: kids };
}

/** The model of a jobs block, or why there is none (the root names nothing this window has loaded). */
/** The levels an options object asks for (default 2). */
export function depthOf(options: JobsOptions): number {
  const n = Number(options.depth);
  return Number.isFinite(n) && n >= 0 ? Math.trunc(n) : 2;
}

export function jobsModel(o: JobsInput): JobsModel | JobsModelFailed {
  const depth = depthOf(o.options);
  const root = strOf(o.options.root) ?? o.defaultRoot;
  const tree = rootedTree(o.loaded, root, depth);
  if ("why" in tree) return { ok: false, why: tree.why };
  const kinds = (o.options.kinds ?? []).filter((k) => k === "ray" || k === "request");
  const placed = placeRuns(tree, o.runs, o.requests ?? []);
  const nodes: ModelNode[] = [];
  const byId = new Map<string, JobNode>();
  const walk = (n: JobNode, depthAt: number, path: readonly string[], parent?: string): void => {
    byId.set(n.id, n);
    const b = badgeOf(n, placed.byNode);
    nodes.push({
      id: n.id,
      name: n.name,
      depth: depthAt,
      path: [...path, n.name],
      ...(parent ? { parent } : {}),
      ...(b ? { badge: { state: b.state, word: WORD[b.state], count: b.count } } : {}),
      jobs: (placed.byNode.get(n.id) ?? []).length,
      acts: n.acts.map((a) => ({ label: a.label, kind: a.kind, needs: a.needs === true })),
      ...(n.hidden ? { hidden: n.hidden } : {}),
    });
    for (const c of n.children) walk(c, depthAt + 1, [...path, n.name], n.id);
  };
  walk(tree, 0, []);
  const jobs: ModelJob[] = [];
  for (const [nodeId, list] of placed.byNode) for (const j of list) if (!kinds.length || kinds.includes(j.kind)) jobs.push(jobView(j, byId.get(nodeId), o));
  jobs.sort((a, b) => (Date.parse(b.at ?? "") || 0) - (Date.parse(a.at ?? "") || 0));
  const counts = new Map<JobState, number>();
  for (const j of jobs) counts.set(j.state, (counts.get(j.state) ?? 0) + 1);
  const said = HEADER_STATES.filter((s) => counts.get(s)).map((s) => `${counts.get(s)} ${WORD[s]}`);
  const header = said.length ? said.join(" · ") : jobs.length ? `${jobs.length} ${jobs.length === 1 ? "job" : "jobs"}, none needs a look` : "No jobs yet";
  return { ok: true, title: tree.name, root, header, nodes, jobs, elsewhere: placed.elsewhere.length, kinds: kinds.length ? kinds : ["ray", "request"] };
}
