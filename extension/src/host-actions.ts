// Host actions: a package names an action; the window's own config says which command line it runs.
// The shell runs only what the config maps. A host action signs and records nothing: without a UI, a person
// runs the same command line (the act's tooltip shows it filled in).
//
// This module is pure (no VS Code): the act declaration, the window config (.kton/local/host.json), the argv
// with its holes filled, the display quoting, the `when` filter, and a runner for a plain action. The VS Code
// parts (a file watcher, a terminal) are src/host-actions-vscode.ts and stay thin.
import { execFile } from "node:child_process";

/** The capability a host act and a host source need; ONE constant, in case ktonpkg renames it. */
export const HOST_CAPABILITY = "host@1";
/** The window config, relative to the window's folder. Local to the checkout: never committed, never signed. */
export const HOST_CONFIG_PATH = ".kton/local/host.json";
/** A plain action that runs longer than this counts as failed. */
export const HOST_TIMEOUT_MS = 120_000;
/** A `confirm` act waits this long for its second click. */
export const CONFIRM_MS = 5000;

export type HostKind = "plain" | "terminal";

/** A host act as a package declares it (compositions: acts {intent: "host", …}). */
export interface HostActDecl {
  readonly id: string;
  readonly label: string;
  readonly kind: HostKind;
  /** hole name → "row.<column>" or a literal */
  readonly holes: Readonly<Record<string, string>>;
  readonly confirm?: boolean;
  readonly when?: { readonly column: string; readonly in: readonly string[] };
}

const NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;
const ID = /^[A-Za-z0-9][A-Za-z0-9_.-]*$/;

/** The one marker a host act carries through the vendored plan library, which knows no such intent (see model.ts). */
export const HOST_RAY = "host:";
export const hostRay = (pkg: string, id: string): string => `${HOST_RAY}${pkg}/${id}`;
export function parseHostRay(ray: unknown): { pkg: string; id: string } | undefined {
  if (typeof ray !== "string" || !ray.startsWith(HOST_RAY)) return undefined;
  const at = ray.indexOf("/", HOST_RAY.length);
  return at < 0 ? undefined : { pkg: ray.slice(HOST_RAY.length, at), id: ray.slice(at + 1) };
}

/**
 * A package's host act, checked. An unknown kind (or any other malformed field) is refused: the error names the
 * file and the act. `file` is the composition file, for the message.
 */
export function parseHostAct(raw: unknown, file: string): HostActDecl {
  const o = raw as Record<string, unknown> | null;
  const at = `${file}: host act ${typeof o?.["id"] === "string" ? JSON.stringify(o["id"]) : "?"}`;
  if (!o || typeof o !== "object" || Array.isArray(o)) throw new Error(`${file}: a host act is an object`);
  if (typeof o["id"] !== "string" || !ID.test(o["id"])) throw new Error(`${at}: id must be a plain name`);
  if (typeof o["label"] !== "string" || o["label"] === "") throw new Error(`${at}: label must be a non-empty string`);
  if (o["kind"] !== "plain" && o["kind"] !== "terminal") throw new Error(`${at}: kind ${JSON.stringify(o["kind"])} is not plain or terminal`);
  const holes = o["holes"] ?? {};
  if (typeof holes !== "object" || holes === null || Array.isArray(holes)) throw new Error(`${at}: holes must be an object`);
  for (const [k, v] of Object.entries(holes)) {
    if (!NAME.test(k)) throw new Error(`${at}: hole name ${JSON.stringify(k)} is not a plain name`);
    if (typeof v !== "string") throw new Error(`${at}: hole ${k} must be "row.<column>" or a literal string`);
  }
  if (o["confirm"] !== undefined && typeof o["confirm"] !== "boolean") throw new Error(`${at}: confirm must be a boolean`);
  let when: HostActDecl["when"];
  if (o["when"] !== undefined) {
    const w = o["when"] as Record<string, unknown> | null;
    if (!w || typeof w !== "object" || typeof w["column"] !== "string" || !Array.isArray(w["in"]) || !w["in"].every((x) => typeof x === "string")) throw new Error(`${at}: when must be {column, in: [strings]}`);
    when = { column: w["column"], in: w["in"] as string[] };
  }
  return { id: o["id"], label: o["label"], kind: o["kind"], holes: holes as Record<string, string>, ...(o["confirm"] === true ? { confirm: true } : {}), ...(when ? { when } : {}) };
}

/** Two declarations of one id are the same act. */
export const sameHostAct = (a: HostActDecl, b: HostActDecl): boolean => JSON.stringify(a) === JSON.stringify(b);

// ---- the window config

export interface HostAction {
  readonly argv: readonly string[];
  readonly env: Readonly<Record<string, string>>;
  readonly cwd?: string;
}
export interface HostConfig {
  /** "<package>/<id>" → the line it runs */
  readonly actions: ReadonlyMap<string, HostAction>;
}
export const NO_HOST_CONFIG: HostConfig = { actions: new Map() };

/**
 * Read the window config's text (undefined: the file is not there). A missing or broken file means no host actions,
 * with one log line; an action that is not mapped properly is left out with its own line. Never a guessed command.
 */
export function parseHostConfig(text: string | undefined): { config: HostConfig; log?: string } {
  if (text === undefined) return { config: NO_HOST_CONFIG, log: `host actions: ${HOST_CONFIG_PATH} is not there: no host actions` };
  let j: unknown;
  try {
    j = JSON.parse(text);
  } catch (e) {
    return { config: NO_HOST_CONFIG, log: `host actions: ${HOST_CONFIG_PATH} is not JSON (${(e as Error).message}): no host actions` };
  }
  const top = j as Record<string, unknown> | null;
  if (!top || typeof top !== "object" || Array.isArray(top)) return { config: NO_HOST_CONFIG, log: `host actions: ${HOST_CONFIG_PATH} must be an object: no host actions` };
  const acts = top["actions"] ?? {};
  if (typeof acts !== "object" || acts === null || Array.isArray(acts)) return { config: NO_HOST_CONFIG, log: `host actions: ${HOST_CONFIG_PATH}: actions must be an object: no host actions` };
  const out = new Map<string, HostAction>();
  const bad: string[] = [];
  for (const [key, v] of Object.entries(acts)) {
    const a = v as Record<string, unknown> | null;
    const env = a?.["env"] ?? {};
    const ok =
      a && typeof a === "object" && !Array.isArray(a) &&
      Array.isArray(a["argv"]) && a["argv"].length > 0 && a["argv"].every((x) => typeof x === "string") && a["argv"][0] !== "" &&
      typeof env === "object" && env !== null && !Array.isArray(env) && Object.values(env).every((x) => typeof x === "string") &&
      (a["cwd"] === undefined || typeof a["cwd"] === "string");
    if (!ok || !a) {
      bad.push(key);
      continue;
    }
    out.set(key, { argv: a["argv"] as string[], env: env as Record<string, string>, ...(typeof a["cwd"] === "string" ? { cwd: a["cwd"] } : {}) });
  }
  return { config: { actions: out }, ...(bad.length ? { log: `host actions: ${HOST_CONFIG_PATH}: ${bad.map((b) => JSON.stringify(b)).join(", ")} not mapped (argv must be a non-empty list of strings): left out` } : {}) };
}

// ---- filling and showing a command

const HOLE = /\$\{([A-Za-z_][A-Za-z0-9_]*)\}/g;

/**
 * argv with each `${hole}` replaced by its value, inside the element only: a value is one piece of one element, never
 * another argument and never re-read for holes. A hole with no value is an error (the command is not run half filled).
 */
export function fillArgv(argv: readonly string[], values: Readonly<Record<string, string>>): { argv: string[] } | { why: string } {
  const out: string[] = [];
  for (const el of argv) {
    let missing: string | undefined;
    const filled = el.replace(HOLE, (_m, name: string) => {
      if (!Object.prototype.hasOwnProperty.call(values, name)) {
        missing ??= name;
        return "";
      }
      return values[name] as string;
    });
    if (missing !== undefined) return { why: `the mapped line has a hole ${missing} the act does not fill` };
    out.push(filled);
  }
  return { argv: out };
}

/** The hole values of an act for a row: "row.<column>" from the row (an absent column is ""), anything else literal. */
export function holeValues(act: Pick<HostActDecl, "holes">, row: Readonly<Record<string, string>>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [name, src] of Object.entries(act.holes)) out[name] = src.startsWith("row.") ? row[src.slice(4)] ?? "" : src;
  return out;
}

/** Shell quoting for DISPLAY only (the shell never runs this string). */
export function shellQuote(s: string): string {
  if (s !== "" && /^[A-Za-z0-9_@%+=:,./-]+$/.test(s)) return s;
  return `'${s.replace(/'/g, `'\\''`)}'`;
}
export const displayLine = (argv: readonly string[]): string => argv.map(shellQuote).join(" ");

/** Is the act offered on this row: with `when`, only a row whose column has one of the values. */
export function whenAllows(act: Pick<HostActDecl, "when">, row: Readonly<Record<string, string>>): boolean {
  if (!act.when) return true;
  const v = row[act.when.column];
  return v !== undefined && act.when.in.includes(v);
}

export interface HostCommand {
  readonly argv: readonly string[];
  readonly env: Readonly<Record<string, string>>;
  readonly cwd?: string;
}

/** What the window runs for an act on a row, or why not. An id the config does not map is not offered at all. */
export function commandFor(config: HostConfig, pkg: string, act: HostActDecl, row: Readonly<Record<string, string>>): { command: HostCommand } | { why: string } {
  const mapped = config.actions.get(`${pkg}/${act.id}`);
  if (!mapped) return { why: `${pkg}/${act.id} is not mapped in ${HOST_CONFIG_PATH}` };
  const filled = fillArgv(mapped.argv, holeValues(act, row));
  if ("why" in filled) return filled;
  return { command: { argv: filled.argv, env: mapped.env, ...(mapped.cwd !== undefined ? { cwd: mapped.cwd } : {}) } };
}

/** A terminal's name: the action's label and its hole values. */
export function terminalName(act: Pick<HostActDecl, "label" | "holes">, row: Readonly<Record<string, string>>): string {
  return [act.label, ...Object.values(holeValues(act, row))].join(" ");
}

// ---- running a plain action

export interface HostRunResult {
  readonly ok: boolean;
  /** the first line of stdout when it ended well, else the first line of stderr (or the exit code) */
  readonly line: string;
}

const firstLine = (s: string): string => (s.split(/\r?\n/).find((l) => l.trim() !== "") ?? "").trim().slice(0, 300);

/** Run a command line as given (no shell); at most `timeoutMs`, after which it counts as failed. */
export function runCommand(cmd: HostCommand, opts: { timeoutMs?: number; cwd: string; env?: NodeJS.ProcessEnv }): Promise<HostRunResult> {
  const timeoutMs = opts.timeoutMs ?? HOST_TIMEOUT_MS;
  return new Promise((resolve) => {
    execFile(cmd.argv[0] as string, cmd.argv.slice(1), { cwd: cmd.cwd ?? opts.cwd, env: { ...(opts.env ?? process.env), ...cmd.env }, timeout: timeoutMs, maxBuffer: 1024 * 1024, windowsHide: true, shell: false }, (err, stdout, stderr) => {
      if (!err) return resolve({ ok: true, line: firstLine(String(stdout)) });
      const e = err as NodeJS.ErrnoException & { killed?: boolean; signal?: string | null };
      if (e.killed && e.signal) return resolve({ ok: false, line: `timed out after ${Math.round(timeoutMs / 1000)} s` });
      const said = firstLine(String(stderr));
      if (said) return resolve({ ok: false, line: said });
      resolve({ ok: false, line: typeof e.code === "number" ? `exit code ${e.code}` : e.code === "ENOENT" ? `${cmd.argv[0]}: not found` : e.message });
    });
  });
}

/** How a host reaches the window: its config, a runner for a plain action, a terminal for the other. */
export interface HostBackend {
  config(): HostConfig;
  exec(cmd: HostCommand): Promise<HostRunResult>;
  /** open a terminal named so, or show the one already open under that name */
  terminal(name: string, cmd: HostCommand): "opened" | "shown";
  /** called when the config file changed and was read again */
  onChange(cb: () => void): void;
}

// ---- through the plan library

/**
 * The vendored plan library knows the intents open, run, record and sign, so a composition's host acts go through it
 * as a `run` act that carries only a marker ray (hostRay); `restoreHostActs` puts the declared act back on the plan's
 * use. `decl` is a composition declaration; its blocks' `acts` (in parts, nested parts and eachPart) are read.
 * An invalid act (an unknown kind) is an error naming the file; one id on several uses is allowed only as the
 * identical act.
 */
export function withHostActs(decl: Record<string, unknown>, self: string, file: string): { decl: Record<string, unknown>; acts: Record<string, HostActDecl> } {
  const acts: Record<string, HostActDecl> = {};
  const act = (a: unknown): unknown => {
    if (!a || typeof a !== "object" || Array.isArray(a) || (a as Record<string, unknown>)["intent"] !== "host") return a;
    const h = parseHostAct(a, file);
    const had = acts[h.id];
    if (had && !sameHostAct(had, h)) throw new Error(`${file}: host act ${JSON.stringify(h.id)} is declared twice and differs`);
    acts[h.id] = h;
    return { intent: "run", label: h.label, ray: hostRay(self, h.id) };
  };
  const use = (u: unknown): unknown => {
    if (!u || typeof u !== "object" || Array.isArray(u)) return u;
    const x = u as Record<string, unknown>;
    return Array.isArray(x["acts"]) ? { ...x, acts: x["acts"].map(act) } : u;
  };
  const part = (pt: unknown): unknown => {
    if (!pt || typeof pt !== "object" || Array.isArray(pt)) return pt;
    const x = pt as Record<string, unknown>;
    return { ...x, ...(Array.isArray(x["blocks"]) ? { blocks: x["blocks"].map(use) } : {}), ...(Array.isArray(x["parts"]) ? { parts: x["parts"].map(part) } : {}) };
  };
  const out = { ...decl, ...(Array.isArray(decl["parts"]) ? { parts: decl["parts"].map(part) } : {}), ...(Array.isArray(decl["eachPart"]) ? { eachPart: decl["eachPart"].map(use) } : {}) };
  return { decl: out, acts };
}

/** A host act on a plan's use: the declaration, and the package that declared it (the window config maps `<package>/<id>`). */
export interface PlanHostAct extends HostActDecl {
  readonly intent: "host";
  readonly package: string;
  readonly fields: Readonly<Record<string, string>>;
}

/** Put each marker act of a plan back as the host act its package declared. */
export function restoreHostActs<P extends { uses: ReadonlyArray<{ acts?: ReadonlyArray<{ intent: string; ray?: string }> }> }>(plan: P, declared: (pkg: string) => Readonly<Record<string, HostActDecl>> | undefined): P {
  if (!plan.uses.some((u) => (u.acts ?? []).some((a) => a.intent === "run" && parseHostRay(a.ray)))) return plan;
  return {
    ...plan,
    uses: plan.uses.map((u) => {
      if (!(u.acts ?? []).some((a) => a.intent === "run" && parseHostRay(a.ray))) return u;
      return {
        ...u,
        acts: (u.acts ?? []).map((a) => {
          const r = a.intent === "run" ? parseHostRay(a.ray) : undefined;
          const d = r ? declared(r.pkg)?.[r.id] : undefined;
          return r && d ? ({ ...d, intent: "host", package: r.pkg, fields: {} } satisfies PlanHostAct) : a;
        }),
      };
    }),
  };
}
