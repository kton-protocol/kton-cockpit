// The job monitor's tree (JOB-MONITOR-PLAN.md): the tree of packages, compositions and parts below a root path, built from what the shell
// has loaded; runs and requests placed in it by their origin keys; the badge of a node and the words of a state. Pure: no cockpit, no VS Code.
import type { MirrorPackage } from "../packages/model.js";
import { ageWords } from "../ui/refs.js";

export type JobState = "failed" | "waiting" | "running" | "queued" | "done" | "cancelled";
/** The strongest first (ui-design's order, 09.12.): failed > waiting for answer > running > queued > cancelled > done. */
export const STATE_ORDER: readonly JobState[] = ["failed", "waiting", "running", "queued", "cancelled", "done"];

/** An act a node can start: a ray run, or a request (a sign/record act whose template another template `answers:`). */
export interface JobAct {
  readonly kind: "run" | "request";
  readonly label: string;
  /** the act needs values that its place supplies (a ray with holes or fields; every request, whose fields are asked): it cannot start from here with none */
  readonly needs?: boolean;
  /** the origin's `act` key: the ray's name, or the control's */
  readonly act: string;
  readonly ray?: string;
  readonly control?: { readonly package: string; readonly name: string };
  readonly template?: string;
  /** the template that answers the request's template, in any loaded package; absent when none is installed (the act then counts by its `origin` field) */
  readonly answers?: string;
}
export type NodeKind = "package" | "composition" | "part" | "reached" | "requires";
export interface JobKeys {
  readonly package: string;
  readonly composition?: string;
  /** a nested part is its ids joined with "/" */
  readonly part?: string;
}
export interface JobNode {
  readonly id: string;
  readonly name: string;
  readonly kind: NodeKind;
  readonly keys: JobKeys;
  readonly acts: readonly JobAct[];
  readonly children: readonly JobNode[];
  /** children the depth left out */
  readonly hidden?: number;
  /** a package or composition already on the path to this node: shown, not opened again */
  readonly cycle?: boolean;
}

type Obj = Record<string, unknown>;
const obj = (v: unknown): Obj | undefined => (v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : undefined);
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const str = (v: unknown): string | undefined => (typeof v === "string" && v ? v : undefined);

export interface LoadedForJobs {
  readonly packages: Readonly<Record<string, MirrorPackage>>;
}

/** The ref of a nested composition: "name" in the same package, or {package, composition}. */
function compRef(ref: unknown, from: string): { package: string; composition: string } | undefined {
  if (typeof ref === "string") return { package: from, composition: ref };
  const o = obj(ref);
  const c = str(o?.["composition"]);
  const p = str(o?.["package"]);
  return c && p ? { package: p, composition: c } : undefined;
}

/** A template's declaration: the control's own package first, then any loaded package that has one of that name. */
function templateDecl(loaded: LoadedForJobs, pkg: string, name: string): Obj | undefined {
  return loaded.packages[pkg]?.templates[name]?.decl ?? Object.values(loaded.packages).find((p) => p.templates[name])?.templates[name]?.decl;
}

/** The template another template answers: the name of the template whose `answers` is `template`, in ANY loaded package (an answer may live in another package than its request). */
function answerOf(loaded: LoadedForJobs, template: string): string | undefined {
  for (const p of Object.values(loaded.packages)) for (const [name, t] of Object.entries(p.templates)) if (t.decl["answers"] === template) return name;
  return undefined;
}

/** The acts of a use (a block of a part, or of eachPart) that a node lists, and the other packages their controls are in. */
function actsOf(loaded: LoadedForJobs, pkg: string, uses: readonly unknown[], reached: Set<string>): JobAct[] {
  const out: JobAct[] = [];
  for (const u of uses) {
    for (const a of arr(obj(u)?.["acts"])) {
      const act = obj(a);
      if (!act) continue;
      const intent = str(act["intent"]);
      if (intent === "run" && str(act["ray"])) {
        const ray = act["ray"] as string;
        const needs = Object.keys(obj(act["holes"]) ?? {}).length > 0 || Object.keys(obj(act["fields"]) ?? {}).length > 0;
        out.push({ kind: "run", label: str(act["label"]) ?? ray, act: ray, ray, ...(needs ? { needs } : {}) });
      } else if (intent === "sign" || intent === "record") {
        const c = act["control"];
        const co = obj(c);
        const from = str(obj(act["from"])?.["package"]);
        const control = typeof c === "string" ? { package: from ?? pkg, name: c } : co && str(co["package"]) && str(co["name"]) ? { package: co["package"] as string, name: co["name"] as string } : undefined;
        if (!control) continue;
        if (control.package !== pkg) reached.add(control.package);
        // a control declares its template as {say: {template}} (the Control format, model.ts); {template} alone is read too
        const cdecl = obj(loaded.packages[control.package]?.controls[control.name]?.decl);
        // the list form {say: {templates: [...]}} names several: the first listed template that another template answers (else the first that carries `origin`) is the act's
        const say = obj(cdecl?.["say"]);
        const listed = [str(say?.["template"]), ...arr(say?.["templates"]).map(str), str(cdecl?.["template"])].filter((x): x is string => !!x);
        const carries = (tpl: string): boolean => obj(obj(templateDecl(loaded, control.package, tpl))?.["fields"])?.["origin"] !== undefined;
        const template = listed.find((tpl) => answerOf(loaded, tpl)) ?? listed.find(carries);
        const answers = template ? answerOf(loaded, template) : undefined;
        // a request act: its template is answered by a template of ANY loaded package; or, when none is, it declares the optional `origin` field (a template
        // made to carry where it was asked from is a request even before its answer template is installed: its job is placed by its own origin)
        const carriesOrigin = template ? carries(template) : false;
        if (template && (answers || carriesOrigin)) out.push({ kind: "request", label: str(act["label"]) ?? control.name, needs: true, act: control.name, control, template, ...(answers ? { answers } : {}) });
      }
    }
  }
  return out;
}

interface Ctx {
  readonly loaded: LoadedForJobs;
  readonly depth: number;
}

/** A node's children, built lazily so the depth can count what it leaves out without building it. */
type Thunk = () => JobNode;

function node(ctx: Ctx, base: Omit<JobNode, "children" | "hidden">, level: number, kids: readonly Thunk[]): JobNode {
  if (base.cycle) return { ...base, children: [] };
  if (level >= ctx.depth) return { ...base, children: [], ...(kids.length ? { hidden: kids.length } : {}) };
  return { ...base, children: kids.map((k) => k()) };
}

function packageNode(ctx: Ctx, name: string, id: string, kind: NodeKind, level: number, path: ReadonlySet<string>): JobNode {
  const key = `pkg:${name}`;
  const base = { id, name, kind, keys: { package: name }, acts: [] as JobAct[] };
  if (path.has(key)) return { ...base, children: [], cycle: true };
  const p = ctx.loaded.packages[name];
  if (!p) return { ...base, children: [] };
  const inner = new Set(path).add(key);
  const kids: Thunk[] = [
    ...Object.keys(p.compositions).sort().map((c): Thunk => () => compositionNode(ctx, name, c, `${id}/${c}`, "composition", level + 1, inner)),
    ...(p.requires ?? []).map((r): Thunk => () => packageNode(ctx, r.package, `${id}~${r.package}`, "requires", level + 1, inner)),
  ];
  return node(ctx, base, level, kids);
}

function compositionNode(ctx: Ctx, pkg: string, name: string, id: string, kind: NodeKind, level: number, path: ReadonlySet<string>): JobNode {
  const key = `comp:${pkg}/${name}`;
  const base = { id, name, kind, keys: { package: pkg, composition: name }, acts: [] as JobAct[] };
  if (path.has(key)) return { ...base, children: [], cycle: true };
  const decl = ctx.loaded.packages[pkg]?.compositions[name]?.decl;
  if (!decl) return { ...base, children: [] };
  const inner = new Set(path).add(key);
  const each = arr(decl["eachPart"]);
  const parts = arr(decl["parts"]);
  const kids: Thunk[] = parts.flatMap((p) => {
    const o = obj(p);
    const pid = str(o?.["id"]);
    return o && pid ? [(): JobNode => partNode(ctx, pkg, name, o, pid, `${id}/${pid}`, level + 1, inner, each)] : [];
  });
  // the packages reached through acts on another package's control, over the whole composition
  const reachedPkgs = new Set<string>();
  const collect = (ps: readonly unknown[]): void => {
    for (const p of ps) {
      const o = obj(p);
      if (!o) continue;
      actsOf(ctx.loaded, pkg, [...arr(o["blocks"]), ...each], reachedPkgs);
      collect(arr(o["parts"]));
    }
  };
  collect(parts);
  const tail: Thunk[] = [...reachedPkgs].sort().filter((r) => r !== pkg).map((r): Thunk => () => packageNode(ctx, r, `${id}>${r}`, "reached", level + 1, inner));
  return node(ctx, base, level, [...kids, ...tail]);
}

function partNode(ctx: Ctx, pkg: string, comp: string, part: Obj, pid: string, id: string, level: number, path: ReadonlySet<string>, each: readonly unknown[], prefix = ""): JobNode {
  const partPath = `${prefix}${pid}`;
  const acts = actsOf(ctx.loaded, pkg, [...arr(part["blocks"]), ...each], new Set());
  const base = { id, name: pid, kind: "part" as const, keys: { package: pkg, composition: comp, part: partPath }, acts };
  const kids: Thunk[] = [];
  for (const sub of arr(part["parts"])) {
    const o = obj(sub);
    const sid = str(o?.["id"]);
    if (o && sid) kids.push(() => partNode(ctx, pkg, comp, o, sid, `${id}/${sid}`, level + 1, path, each, `${partPath}/`));
  }
  const ref = compRef(part["composition"], pkg);
  if (ref) kids.push(() => compositionNode(ctx, ref.package, ref.composition, `${id}>${ref.package}/${ref.composition}`, "composition", level + 1, path));
  return node(ctx, base, level, kids);
}

/**
 * The tree below `root` (`<package>[/<composition>[/<part>[/<part>…]]]`), `depth` levels deep (default 2; 0 is the root alone). A package's children
 * are its compositions and the packages it `requires`; a composition's, its parts and the packages its acts reach on other packages' controls;
 * a part's, its nested parts and a nested composition. A package or composition already on the way down is shown once more and not opened.
 */
export function jobsTree(loaded: LoadedForJobs, root: string, depth = 2): JobNode | { readonly why: string } {
  const segs = root.split("/").filter(Boolean);
  const [pkg, comp, ...parts] = segs;
  if (!pkg || !loaded.packages[pkg]) return { why: `no admitted package ${pkg ?? "(none)"}` };
  const ctx: Ctx = { loaded, depth: Math.max(0, Math.trunc(depth)) };
  if (!comp) return packageNode(ctx, pkg, pkg, "package", 0, new Set());
  const decl = loaded.packages[pkg]?.compositions[comp]?.decl;
  if (!decl) return { why: `${pkg} has no composition ${comp}` };
  if (!parts.length) return compositionNode(ctx, pkg, comp, `${pkg}/${comp}`, "composition", 0, new Set());
  // a part path: each id is a part of the one before, from the composition's parts
  let list = arr(decl["parts"]);
  let found: Obj | undefined;
  for (const id of parts) {
    found = list.map(obj).find((p) => p && p["id"] === id);
    if (!found) return { why: `${pkg}/${comp} has no part ${parts.join("/")}` };
    list = arr(found["parts"]);
  }
  const each = arr(decl["eachPart"]);
  const last = parts[parts.length - 1] as string;
  return partNode(ctx, pkg, comp, found as Obj, last, `${pkg}/${comp}/${parts.join("/")}`, 0, new Set([`comp:${pkg}/${comp}`]), each, parts.length > 1 ? `${parts.slice(0, -1).join("/")}/` : "");
}

// ---- runs and requests in the tree

/** A row of `run/list` (the fields the monitor reads). */
export interface RunRow {
  readonly id: string;
  readonly kind?: string;
  readonly state: string;
  readonly origin?: unknown;
  readonly start?: string;
  readonly end?: string;
  readonly error?: string;
}
/** A request job: a claim of a template another template answers, its answer when there is one. */
export interface RequestRow {
  readonly claim: string;
  /** when it was said (ISO) */
  readonly at?: string;
  readonly origin?: unknown;
  readonly answered?: { readonly claim: string; readonly outcome?: string };
  readonly declined?: boolean;
  /** the newest claim about this request that says it started (a claim of a template with a `started` field that answers nothing): it runs since `at` */
  readonly started?: { readonly claim: string; readonly at?: string; readonly by?: string; readonly run?: string; /** the other started claims, older */ readonly earlier: number };
}
export interface Job {
  readonly id: string;
  readonly kind: "ray" | "request";
  readonly state: JobState;
  readonly node: string;
  readonly act?: string;
  readonly run?: RunRow;
  readonly request?: RequestRow;
  /** the earlier runs of the same request (a retry), newest first: the job takes the newest run's state; the detail shows the rest later */
  readonly history?: readonly RunRow[];
  /** the reason, when one is known (a cancelled run's error, "declined") */
  readonly why?: string;
  /** the time the job is aged from (the run's start, the request's time) */
  readonly at?: string;
}
export interface Placed {
  /** jobs by node id, newest first */
  readonly byNode: ReadonlyMap<string, readonly Job[]>;
  /** runs of another origin (cli, schedule, observed, none): not placed by origin keys ("started elsewhere", later) */
  readonly elsewhere: readonly RunRow[];
  /** act or request origins that name nothing in this tree, and runs in a state this shell does not know */
  readonly outside: readonly RunRow[];
}

const parseOrigin = (o: unknown): Obj | undefined => {
  if (typeof o === "string") {
    try {
      return obj(JSON.parse(o));
    } catch {
      return undefined;
    }
  }
  return obj(o);
};
const RUN_STATE: Readonly<Record<string, JobState>> = { queued: "queued", running: "running", succeeded: "done", failed: "failed", cancelled: "cancelled" };
const TERMINAL = new Set(["succeeded", "failed", "cancelled"]);

function indexTree(tree: JobNode): Map<string, string> {
  const at = new Map<string, string>();
  const walk = (n: JobNode): void => {
    // the first node of a key wins (a reached package is also a package elsewhere: the one nearest the root)
    const k = [n.keys.package, n.keys.composition ?? "", n.keys.part ?? ""].join("\u0000");
    if (!at.has(k) && n.kind !== "reached" && n.kind !== "requires") at.set(k, n.id);
    n.children.forEach(walk);
  };
  walk(tree);
  return at;
}

/** The deepest node an origin's keys name: the part, else the parts above it, else the composition, else the package. */
function nodeOf(at: ReadonlyMap<string, string>, o: Obj): string | undefined {
  const pkg = str(o["package"]);
  if (!pkg) return undefined;
  const comp = str(o["composition"]) ?? "";
  const part = str(o["part"]) ?? "";
  const segs = part ? part.split("/") : [];
  for (let n = segs.length; n >= 0; n--) {
    const hit = at.get([pkg, comp, segs.slice(0, n).join("/")].join("\u0000"));
    if (hit) return hit;
    if (!comp) break;
  }
  return comp ? at.get([pkg, comp, ""].join("\u0000")) ?? at.get([pkg, "", ""].join("\u0000")) : undefined;
}

/**
 * Sorts runs into the nodes of the tree by their origin's keys (`kind` act or request: package, composition, part, act), client-side: the cockpit's
 * origin filter is a key prefix, never a part-path prefix. A `request` origin's run is joined with its request by `claim`: one job whose state is
 * the run's while it runs, then the answer's. A request with no run is placed by its own origin. Runs of any other origin are left out.
 */
export function placeRuns(tree: JobNode, runs: readonly RunRow[], requests: readonly RequestRow[] = []): Placed {
  const at = indexTree(tree);
  const byNode = new Map<string, Job[]>();
  const elsewhere: RunRow[] = [];
  const outside: RunRow[] = [];
  const add = (j: Job): void => void byNode.set(j.node, [...(byNode.get(j.node) ?? []), j]);
  const byClaim = new Map(requests.map((r) => [r.claim, r]));
  const joined = new Set<string>();
  // one job per request claim: several runs of it (a retry) are one job that takes the newest run's state (by start, else list order: run/list is
  // newest first), the others kept as its history
  const ofClaim = new Map<string, RunRow[]>();
  for (const run of runs) {
    const o = parseOrigin(run.origin);
    const claim = o && str(o["kind"]) === "request" ? str(o["claim"]) : undefined;
    if (claim && byClaim.has(claim) && RUN_STATE[run.state]) ofClaim.set(claim, [...(ofClaim.get(claim) ?? []), run]);
  }
  const newestFirst = (rs: readonly RunRow[]): RunRow[] =>
    rs.map((r, i) => ({ r, i })).sort((a, b) => (Date.parse(b.r.start ?? "") || 0) - (Date.parse(a.r.start ?? "") || 0) || a.i - b.i).map((x) => x.r);
  const latest = new Map([...ofClaim].map(([c, rs]) => [c, newestFirst(rs)]));
  for (const run of runs) {
    const o = parseOrigin(run.origin);
    const kind = str(o?.["kind"]);
    if (!o || (kind !== "act" && kind !== "request")) {
      elsewhere.push(run);
      continue;
    }
    const state = RUN_STATE[run.state];
    const node = nodeOf(at, o);
    if (!state || !node) {
      outside.push(run);
      continue;
    }
    const act = str(o["act"]);
    const claim = kind === "request" ? str(o["claim"]) : undefined;
    const req = claim ? byClaim.get(claim) : undefined;
    if (req) {
      joined.add(req.claim);
      const mine = latest.get(req.claim) ?? [run];
      if (mine[0] === run) add(requestJob(req, node, act, run, mine.slice(1)));
    } else {
      const why = state === "cancelled" || state === "failed" ? run.error : undefined;
      add({ id: run.id, kind: "ray", state, node, ...(act ? { act } : {}), run, ...(why ? { why } : {}), ...(run.start ? { at: run.start } : {}) });
    }
  }
  for (const req of requests) {
    if (joined.has(req.claim)) continue;
    const o = parseOrigin(req.origin);
    const node = o ? nodeOf(at, o) : undefined;
    if (!node) continue;
    add(requestJob(req, node, str(o?.["act"]), undefined));
  }
  for (const [k, v] of byNode) byNode.set(k, [...v].sort((a, b) => (Date.parse(b.at ?? "") || 0) - (Date.parse(a.at ?? "") || 0)));
  return { byNode, elsewhere, outside };
}

function requestJob(req: RequestRow, node: string, act: string | undefined, run: RunRow | undefined, history: readonly RunRow[] = []): Job {
  const base = { id: req.claim, kind: "request" as const, node, ...(act ? { act } : {}), request: req, ...(run ? { run } : {}), ...(history.length ? { history } : {}), ...(req.at ? { at: req.at } : {}) };
  if (run && !TERMINAL.has(run.state) && RUN_STATE[run.state]) return { ...base, state: RUN_STATE[run.state] as JobState };
  if (run?.state === "failed") return { ...base, state: "failed", ...(run.error ? { why: run.error } : {}) };
  // a declined request is answered too (the answer says declined): declined first
  if (req.declined) return { ...base, state: "cancelled", why: "declined" };
  if (req.answered) return { ...base, state: "done" };
  if (run?.state === "cancelled") return { ...base, state: "cancelled", ...(run.error ? { why: run.error } : {}) };
  // a claim about the request that says it started, and no answer yet: it runs, aged from `started`
  if (req.started) return { ...base, state: "running", ...(req.started.at ? { at: req.started.at } : {}) };
  return { ...base, state: "waiting" };
}

// ---- badge and words

/** The mark of each state: a codicon, never colour alone. */
export const STATE_ICON: Readonly<Record<JobState, string>> = {
  running: "$(sync~spin)",
  queued: "$(circle-outline)",
  done: "$(check)",
  failed: "$(error)",
  cancelled: "$(circle-slash)",
  waiting: "$(question)",
};
const STATE_WORD: Readonly<Record<JobState, string>> = { running: "running", queued: "queued", done: "done", failed: "failed", cancelled: "cancelled", waiting: "waiting for answer" };

export interface Badge {
  readonly state: JobState;
  /** how many jobs below are in that state */
  readonly count: number;
  readonly mark: string;
}

/** The strongest state among the jobs at this node and below (failed > waiting for answer > running > queued > cancelled > done), its mark and count; nothing for a node with no jobs. */
export function badgeOf(node: JobNode, byNode: ReadonlyMap<string, readonly Job[]>): Badge | undefined {
  const counts = new Map<JobState, number>();
  const walk = (n: JobNode): void => {
    for (const j of byNode.get(n.id) ?? []) counts.set(j.state, (counts.get(j.state) ?? 0) + 1);
    n.children.forEach(walk);
  };
  walk(node);
  for (const s of STATE_ORDER) if (counts.get(s)) return { state: s, count: counts.get(s) as number, mark: STATE_ICON[s] };
  return undefined;
}

export interface StateWords {
  readonly icon: string;
  readonly word: string;
  /** the whole line: "$(check) done", "$(circle-slash) cancelled: window closed", "$(question) waiting for answer · 2 d" */
  readonly text: string;
}
/** A job's state as ui-design worded it: the mark and the word, the reason of a cancelled one when known (a failed one's reason is the detail's), the age of a waiting one. */
export function stateWord(job: Pick<Job, "state" | "why" | "at">, now: number): StateWords {
  const icon = STATE_ICON[job.state];
  const word = STATE_WORD[job.state];
  const age = job.state === "waiting" ? ageWords(job.at, now) : "";
  const why = job.state === "cancelled" && job.why ? `: ${job.why}` : "";
  return { icon, word, text: `${icon} ${word}${why}${age ? ` · ${age}` : ""}` };
}

/** The tree as plain text, one node per line, for the output channel: name, kind, its acts, a hidden count or a cycle mark. */
export function formatJobsTree(tree: JobNode, placed?: Placed): string {
  const lines: string[] = [];
  const walk = (n: JobNode, depth: number): void => {
    const acts = n.acts.map((a) => (a.kind === "run" ? `run ${a.ray}` : `request ${a.label} (${a.answers ? `${a.template} -> ${a.answers}` : `${a.template}, no answer template`})`));
    const badge = placed ? badgeOf(n, placed.byNode) : undefined;
    lines.push(`${"  ".repeat(depth)}${n.name} [${n.kind}]${n.cycle ? " (already above)" : ""}${n.hidden ? ` (+${n.hidden} below)` : ""}${badge ? ` ${badge.mark} ${badge.count}` : ""}${acts.length ? ` · ${acts.join("; ")}` : ""}`);
    n.children.forEach((c) => walk(c, depth + 1));
  };
  walk(tree, 0);
  return lines.join("\n");
}
