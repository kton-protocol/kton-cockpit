// Host actions: a package names an action; the window's own config says which command line it runs.
// The shell runs only what the config maps. A host action signs and records nothing: without a UI, a person
// runs the same command line (the act's tooltip shows it filled in).
//
// This module is pure (no VS Code): the act declaration, the window config (.kton/local/host.json), the argv
// with its holes filled, the display quoting, the `when` filter, and a runner for a plain action. The VS Code
// parts (a file watcher, a terminal) are src/host-actions-vscode.ts and stay thin.
import { execFileGrouped } from "./proc.js";
import { parseReviewsWaiting, type ReviewsWaitingSpec } from "./reviews-waiting.js";
import { realpathSync, accessSync, constants } from "node:fs";
import { basename, delimiter, join } from "node:path";
import type { Problems } from "./problems.js";

/** The capability a host act and a host source need; ONE constant, in case ktonpkg renames it. */
export const HOST_CAPABILITY = "host@1";
/** The window config, relative to the window's folder. Local to the checkout: never committed, never signed. */
export const HOST_CONFIG_PATH = ".kton/local/host.json";
/** A plain action that runs longer than this counts as failed. */
export const HOST_TIMEOUT_MS = 120_000;
/** A `confirm` act waits this long for its second click. */
export const CONFIRM_MS = 5000;

export type HostKind = "plain" | "terminal";

/** A host act as the plan carries it (the plan library checks the declaration: id, kind plain|terminal, holes, confirm, when). */
export interface HostActDecl {
  readonly id: string;
  readonly label: string;
  readonly kind: HostKind;
  /** hole name → "row.<column>" or a literal */
  readonly holes: Readonly<Record<string, string>>;
  readonly confirm?: boolean;
  readonly when?: { readonly column: string; readonly in: readonly string[] };
}

// ---- the window config

export interface HostAction {
  readonly argv: readonly string[];
  readonly env: Readonly<Record<string, string>>;
  readonly cwd?: string;
  /**
   * host.json's `"machines": true` (written by `cockpit session host-config` once machines are configured): a source whose line
   * lists every machine (read as the built-in `--machines` list), or an act whose line takes `--machine <name>` on another machine's row
   */
  readonly machines?: true;
}
export interface HostConfig {
  /** "<package>/<id>" → the line it runs */
  readonly actions: ReadonlyMap<string, HostAction>;
  /** "<package>/<id>" → the line a host source reads (absent: none mapped) */
  readonly sources?: ReadonlyMap<string, HostAction>;
  /** "<package>/<id>" → a built-in source over several repositories, not a command line (reviews-waiting.ts) */
  readonly reviewsWaiting?: ReadonlyMap<string, import("./reviews-waiting.js").ReviewsWaitingSpec>;
  /** "<package>/<id>" → what its line runs, for an entry refused because it runs a shell or interpreter (runsScript): present, not mapped */
  readonly refused?: ReadonlyMap<string, { readonly part: "actions" | "sources"; readonly runs: string }>;
  /** "<package>/<id>" of the acts whose line takes `--machine <name>` on a row of another machine (the built-in session acts with the module's machines, and host.json entries marked machines: true) */
  readonly machineActs?: ReadonlySet<string>;
}
export const NO_HOST_CONFIG: HostConfig = { actions: new Map(), sources: new Map() };

/** One mapped line, or undefined when it is not argv (a non-empty list of strings), env (strings) and cwd (a string). */
function mappedLine(v: unknown): HostAction | undefined {
  const a = v as Record<string, unknown> | null;
  const env = a?.["env"] ?? {};
  const ok =
    a && typeof a === "object" && !Array.isArray(a) &&
    Array.isArray(a["argv"]) && a["argv"].length > 0 && a["argv"].every((x) => typeof x === "string") && a["argv"][0] !== "" &&
    typeof env === "object" && env !== null && !Array.isArray(env) && Object.values(env).every((x) => typeof x === "string") &&
    (a["cwd"] === undefined || typeof a["cwd"] === "string");
  if (!ok || !a) return undefined;
  return { argv: a["argv"] as string[], env: env as Record<string, string>, ...(typeof a["cwd"] === "string" ? { cwd: a["cwd"] } : {}), ...(a["machines"] === true ? { machines: true as const } : {}) };
}

/** An entry's `machines` that is there but not true or false: the entry is left out. */
const badMachines = (v: unknown): boolean => typeof v === "object" && v !== null && "machines" in v && typeof (v as { machines?: unknown }).machines !== "boolean";

// ---- no scripts: a host line runs a program, never a shell or interpreter

const INTERPRETERS = new Set([
  "sh", "bash", "dash", "zsh", "ksh", "mksh", "ash", "csh", "tcsh", "fish",
  "python", "python2", "python3", "perl", "ruby", "node", "Rscript", "R", "pwsh", "powershell", "cmd", "cmd.exe",
]);
const isInterpreter = (name: string): boolean => INTERPRETERS.has(name) || /^python[23]\.\d+$/.test(name);
/** script file extensions, in step with internal/noscripts' scriptExt (any case) */
const isScriptFile = (path: string): boolean => /\.(sh|bash|zsh|ksh|py|r|pl|rb|ps1|psm1|bat|cmd|mjs|cjs)$/i.test(path);
/** programs that run the program named after them (the repository's no-scripts rule has the same wrappers), and busybox, which runs its applet */
const WRAPPERS = new Set(["env", "sudo", "doas", "nice", "ionice", "nohup", "setsid", "stdbuf", "exec", "command", "time", "timeout", "busybox"]);
/** wrapper options that take the next argument as their value */
const VALUE_OPTS = new Set(["-u", "--unset", "-C", "--chdir", "-g", "--group", "--user", "-n", "--adjustment", "-s", "--signal", "-k", "--kill-after", "-c", "--class"]);

/**
 * What a mapped line runs when it is a shell or interpreter (its name), or undefined for a plain program. Refused: the program
 * named sh, bash, ..., python3.N, perl, ruby, node, Rscript, pwsh, cmd (any folder) or ending in a script extension (.sh, .py, .pl, .rb, .ps1, .bat, .mjs and the rest of internal/noscripts' list, any case), whether
 * it is argv[0] or comes after wrappers (env, sudo, nice, nohup, time, timeout, exec, command, busybox, ...), their options,
 * NAME=value items and a wrapper's number or duration (nice -n 5, timeout 5s); env -S's string is read as its own line.
 */
export function runsScript(argv: readonly string[]): string | undefined {
  let wrapped = false;
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i] as string;
    const name = basename(a);
    if (isInterpreter(name) || isScriptFile(a)) return name;
    if (WRAPPERS.has(name)) {
      wrapped = true;
      continue;
    }
    if (!wrapped) return undefined;
    if (a === "-S" || a === "--split-string") return runsScript(["env", ...(argv[i + 1] ?? "").split(/\s+/).filter(Boolean)]);
    if (a.startsWith("-S") && !a.startsWith("--")) return runsScript(["env", ...a.slice(2).split(/\s+/).filter(Boolean)]);
    if (VALUE_OPTS.has(a)) {
      i++;
      continue;
    }
    if (a === "--" || a.startsWith("-") || /^[A-Za-z_][A-Za-z0-9_]*=/.test(a) || /^\d+(\.\d+)?[smhd]?$/.test(a)) continue;
    return undefined;
  }
  return undefined;
}

/** The workbench problem's message for a refused key. */
export function refusedMessage(key: string, runs: string): string {
  return `${key} in ${HOST_CONFIG_PATH} is not mapped: it runs ${runs} (no scripts: a host action runs a program, not a shell or interpreter)`;
}

/** One workbench problem per refused key (`host:<key>`), the others under `host:` cleared. */
export function syncHostProblems(problems: Problems, config: HostConfig): void {
  const keep = new Set<string>();
  for (const [key, r] of config.refused ?? []) {
    const k = `host:${key}`;
    keep.add(k);
    const message = refusedMessage(key, r.runs);
    problems.report({ key: k, kind: "package", where: key.split("/")[0] ?? key, message, lines: [message] });
  }
  problems.sync("host:", keep);
}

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
  const out: Record<"actions" | "sources", Map<string, HostAction>> = { actions: new Map(), sources: new Map() };
  const logs: string[] = [];
  const refused = new Map<string, { part: "actions" | "sources"; runs: string }>();
  for (const part of ["actions", "sources"] as const) {
    const group = top[part] ?? {};
    if (typeof group !== "object" || group === null || Array.isArray(group)) return { config: NO_HOST_CONFIG, log: `host actions: ${HOST_CONFIG_PATH}: ${part} must be an object: no host ${part}` };
    const bad: string[] = [];
    const scripts: string[] = [];
    const notBool: string[] = [];
    for (const [key, v] of Object.entries(group)) {
      if (badMachines(v)) {
        notBool.push(key);
        continue;
      }
      const m = mappedLine(v);
      const runs = m && runsScript(m.argv);
      if (runs) {
        refused.set(key, { part, runs });
        scripts.push(`${JSON.stringify(key)} runs ${runs}`);
      } else if (m) out[part].set(key, m);
      else bad.push(key);
    }
    if (bad.length) logs.push(`${bad.map((b) => JSON.stringify(b)).join(", ")} not mapped (argv must be a non-empty list of strings): left out`);
    if (notBool.length) logs.push(`${notBool.map((b) => JSON.stringify(b)).join(", ")} not mapped (machines must be true or false): left out`);
    if (scripts.length) logs.push(`${scripts.join(", ")}: not mapped (no scripts: a host action runs a program, not a shell or interpreter)`);
  }
  // built-in sources (no command line): the commits waiting for a review over several repositories
  const rw = new Map<string, ReviewsWaitingSpec>();
  const rwGroup = top["reviewsWaiting"] ?? {};
  if (typeof rwGroup !== "object" || rwGroup === null || Array.isArray(rwGroup)) logs.push("reviewsWaiting must be an object: left out");
  else
    for (const [key, v] of Object.entries(rwGroup)) {
      const m = parseReviewsWaiting(v);
      if (typeof m === "string") logs.push(`reviewsWaiting ${JSON.stringify(key)}: ${m}: left out`);
      else rw.set(key, m);
    }
  // the acts marked machines: true take --machine on another machine's row (machineArgs)
  const machineActs = new Set([...out.actions].filter(([, a]) => a.machines).map(([k]) => k));
  return { config: { actions: out.actions, sources: out.sources, ...(rw.size ? { reviewsWaiting: rw } : {}), ...(refused.size ? { refused } : {}), ...(machineActs.size ? { machineActs } : {}) }, ...(logs.length ? { log: `host actions: ${HOST_CONFIG_PATH}: ${logs.join("; ")}` } : {}) };
}

// ---- the built-in mapping of the session module's package

/** The package whose source and acts a window with the session module maps to its own cockpit. */
export const SESSION_PACKAGE = "workgroup";
export const SESSION_SOURCE = `${SESSION_PACKAGE}/sessions`;
/**
 * The keys of the session list the shell reads itself on top of the package's declared columns (the module's status word and its
 * kept wakes): kept on a row of SESSION_SOURCE only when the list carries them (an older cockpit has no status: its row has none).
 */
export const SESSION_ROW_KEYS: readonly string[] = ["status", "pending"];
const SESSION_ACTS = ["start", "stop", "attach"] as const;

/** The cockpit as the window runs it (the one `session attach` runs in a terminal): executable, env and folder. */
export interface SessionCockpit {
  readonly executable: string;
  readonly env?: Readonly<Record<string, string>>;
  readonly cwd?: string;
  /** the session module lists other machines (its feature word MACHINES_WORD): the list asks for them, the acts take `--machine` */
  readonly machines?: boolean;
}

/** What the window maps the workgroup package to: its cockpit, only when that cockpit has the session module (else nothing). */
export function sessionCockpitOf(cockpit: SessionCockpit | undefined, ok: boolean, machines = false): SessionCockpit | undefined {
  return ok && cockpit ? { executable: cockpit.executable, env: { ...(cockpit.env ?? {}) }, ...(cockpit.cwd !== undefined ? { cwd: cockpit.cwd } : {}), ...(machines ? { machines: true } : {}) } : undefined;
}

/** The flag that names the machine of a session (start, stop, attach, open); none, or this PC's own name: local. */
export const MACHINE_FLAG = "--machine";

/**
 * The machine of a row of another machine, as the session list with `--machines` gives it (src/host-sources.ts parseMachineRows: such
 * a row has `machine` and `stale`, this PC's rows `local: "true"`); undefined for this PC's rows and for any other row.
 */
export function remoteMachine(row: Readonly<Record<string, string>>): string | undefined {
  const m = (row["machine"] ?? "").trim();
  return m !== "" && row["local"] !== "true" && row["stale"] !== undefined ? m : undefined;
}

/**
 * What an act's line gets after its holes are filled: nothing on a row of this PC; `--machine <name>` on a row of another machine
 * when the line takes it (machineActs), else why not (a line host.json maps would act on this PC's session of the same name).
 */
export function machineArgs(config: HostConfig, key: string, row: Readonly<Record<string, string>>): { args: string[] } | { why: string } {
  const m = remoteMachine(row);
  if (m === undefined) return { args: [] };
  return config.machineActs?.has(key) ? { args: [MACHINE_FLAG, m] } : { why: `${key} cannot act on another machine (${m})` };
}

/**
 * The window config with the session package mapped to the window's own cockpit, when that cockpit has the session module
 * (`cockpit` undefined: it has none, the config stays as read). host.json wins: a window that maps `workgroup/sessions`
 * owns the package's mapping (a read-only window maps the source and no acts), so nothing is added; a refused entry (runsScript)
 * counts as present, so a refused `workgroup/sessions` gets nothing built in and a refused act is not replaced (the workbench
 * problem says why); otherwise every key it does not map gets `<cockpit> session list --json` / `session start|stop|attach ${name}`, with the cockpit's env and folder.
 * A cockpit that lists other machines (`machines`) gets `session list --json --machines`, and its acts take `--machine` on another machine's row.
 * `added`: the keys mapped here (empty: the built-in mapping is not used).
 */
export function withSessionCockpit(config: HostConfig, cockpit: SessionCockpit | undefined): { config: HostConfig; added: readonly string[] } {
  const refused = (key: string, part: "actions" | "sources"): boolean => config.refused?.get(key)?.part === part;
  if (!cockpit || config.sources?.has(SESSION_SOURCE) || config.reviewsWaiting?.has(SESSION_SOURCE) || refused(SESSION_SOURCE, "sources")) return { config, added: [] };
  const line = (...args: string[]): HostAction => ({ argv: [cockpit.executable, "session", ...args], env: { ...(cockpit.env ?? {}) }, ...(cockpit.cwd !== undefined ? { cwd: cockpit.cwd } : {}) });
  const sources = new Map(config.sources ?? []);
  const actions = new Map(config.actions);
  const added: string[] = [SESSION_SOURCE];
  // a module that lists other machines: their sessions too (an older one refuses the flag, so it is never sent there)
  sources.set(SESSION_SOURCE, cockpit.machines ? line("list", "--json", "--machines") : line("list", "--json"));
  // the acts host.json marks keep their mark beside the built-in ones
  const machineActs = new Set<string>(config.machineActs ?? []);
  for (const act of SESSION_ACTS) {
    const key = `${SESSION_PACKAGE}/${act}`;
    if (actions.has(key) || refused(key, "actions")) continue;
    actions.set(key, line(act, "${name}"));
    added.push(key);
    if (cockpit.machines) machineActs.add(key);
  }
  return { config: { ...config, actions, sources, ...(machineActs.size ? { machineActs } : {}) }, added };
}

/**
 * The session home a host.json from `cockpit session host-config` names (the KTON_SESSION_HOME of its attach act, else of its
 * session list): the lines the window builds itself (the attach terminal, an open request, its claim) run with it, since the
 * machines live in that home's config.json. {} when host.json names none (the cockpit then finds its home itself).
 */
export function sessionHomeEnv(config: HostConfig | undefined): Record<string, string> {
  const of = (e: HostAction | undefined): string | undefined => e?.env["KTON_SESSION_HOME"] || undefined;
  const home = of(config?.actions.get(`${SESSION_PACKAGE}/attach`)) ?? of(config?.sources?.get(SESSION_SOURCE));
  return home !== undefined ? { KTON_SESSION_HOME: home } : {};
}

/** The attach terminal's line the window builds itself: its cockpit's `session attach`, `--machine` on another machine's row, with the folder's session home. */
export function attachLine(cockpit: SessionCockpit, config: HostConfig | undefined, name: string, machine?: string): { argv: string[]; env: Record<string, string>; cwd?: string } {
  return { argv: [cockpit.executable, "session", "attach", name, ...(machine !== undefined ? [MACHINE_FLAG, machine] : [])], env: { ...(cockpit.env ?? {}), ...sessionHomeEnv(config) }, ...(cockpit.cwd !== undefined ? { cwd: cockpit.cwd } : {}) };
}

/** An open request as the window sends it: with the folder's session home its host.json names at the time of the call. */
export function withSessionHome<R>(run: (session: string, machine: string, env: Readonly<Record<string, string>>) => R, config: () => HostConfig | undefined): (session: string, machine: string) => R {
  return (session, machine) => run(session, machine, sessionHomeEnv(config()));
}

/** The one log line when the built-in mapping is used. */
export function sessionCockpitLog(added: readonly string[]): string {
  const what = added.length === 1 + SESSION_ACTS.length ? `${SESSION_SOURCE} and its acts` : added.join(", ");
  return `host config: ${what} mapped to this window's cockpit (no ${HOST_CONFIG_PATH} entry)`;
}

/**
 * The window config as the window uses it: the file as read, plus the built-in session mapping while the window's cockpit
 * has the session module. The built-in line is logged once per change of what it adds, not on every read.
 */
export class WindowHostConfig {
  private read: HostConfig = NO_HOST_CONFIG;
  private cockpit: SessionCockpit | undefined;
  private cfg: HostConfig = NO_HOST_CONFIG;
  private lastAdded = "";
  constructor(private readonly log: (line: string) => void) {}
  config(): HostConfig {
    return this.cfg;
  }
  /** the file as read (NO_HOST_CONFIG: none) */
  setRead(config: HostConfig): void {
    this.read = config;
    this.apply();
  }
  /** the cockpit with the session module, or undefined; true when the config may have changed (a built-in mapping before or after) */
  setCockpit(cockpit: SessionCockpit | undefined): boolean {
    const before = this.lastAdded;
    this.cockpit = cockpit;
    this.apply();
    return before !== "" || this.lastAdded !== "";
  }
  private apply(): void {
    const r = withSessionCockpit(this.read, this.cockpit);
    this.cfg = r.config;
    const k = r.added.join(",");
    if (k && k !== this.lastAdded) this.log(sessionCockpitLog(r.added));
    this.lastAdded = k;
  }
}

// ---- filling and showing a command

const HOLE = /\$\{([A-Za-z_][A-Za-z0-9_]*)\}/g;

/**
 * A hole value can never add an argument: it fills one piece of one element, and is never split or read again. It can
 * still BE an option for the program: a value that begins with "-" (a row's name, say) is read by most programs as a
 * flag. A package that passes row values to a command whose options matter must guard them, e.g. put "--" before the
 * hole in the mapped line when the program supports it.
 *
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

/**
 * The program as a person would type it: its basename when that name resolves on the PATH the act runs with (the window's
 * environment plus the mapped env) to the very same file, else the program exactly as mapped. For DISPLAY only.
 */
export function programAsTyped(program: string, env: Readonly<Record<string, string>> = {}, base: NodeJS.ProcessEnv = process.env): string {
  if (!/[\\/]/.test(program)) return program;
  const name = basename(program);
  const path = env["PATH"] ?? base["PATH"] ?? "";
  let want: string;
  try {
    want = realpathSync(program);
  } catch {
    return program;
  }
  for (const dir of path.split(delimiter)) {
    if (!dir) continue;
    const cand = join(dir, name);
    try {
      accessSync(cand, constants.X_OK);
      return realpathSync(cand) === want ? name : program;
    } catch {
      // not in this directory
    }
  }
  return program;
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
  const machine = machineArgs(config, `${pkg}/${act.id}`, row);
  if ("why" in machine) return machine;
  const filled = fillArgv(mapped.argv, holeValues(act, row));
  if ("why" in filled) return filled;
  // the machine's flag after the filling: its name is never read for holes
  return { command: { argv: [...filled.argv, ...machine.args], env: mapped.env, ...(mapped.cwd !== undefined ? { cwd: mapped.cwd } : {}) } };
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
    execFileGrouped(cmd.argv[0] as string, cmd.argv.slice(1), { cwd: cmd.cwd ?? opts.cwd, env: { ...(opts.env ?? process.env), ...cmd.env }, timeout: timeoutMs, maxBuffer: 1024 * 1024, windowsHide: true, shell: false }, (err, stdout, stderr) => {
      if (!err) return resolve({ ok: true, line: firstLine(String(stdout)) });
      const e = err as NodeJS.ErrnoException & { killed?: boolean; signal?: string | null };
      if (e.killed && e.signal) return resolve({ ok: false, line: `timed out after ${Math.round(timeoutMs / 1000)} s` });
      const said = firstLine(String(stderr));
      if (said) return resolve({ ok: false, line: said });
      resolve({ ok: false, line: typeof e.code === "number" ? `exit code ${e.code}` : e.code === "ENOENT" ? `${cmd.argv[0]}: not found` : e.message });
    });
  });
}

export type CaptureResult = { readonly ok: true; readonly stdout: string } | { readonly ok: false; readonly line: string };

/** Run a command line as given (no shell) and keep all of its stdout; a failure is its first stderr line or the reason. */
export function captureCommand(cmd: HostCommand, opts: { timeoutMs: number; cwd: string; env?: NodeJS.ProcessEnv }): Promise<CaptureResult> {
  return new Promise((resolve) => {
    execFileGrouped(cmd.argv[0] as string, cmd.argv.slice(1), { cwd: cmd.cwd ?? opts.cwd, env: { ...(opts.env ?? process.env), ...cmd.env }, timeout: opts.timeoutMs, maxBuffer: 16 * 1024 * 1024, windowsHide: true, shell: false }, (err, stdout, stderr) => {
      if (!err) return resolve({ ok: true, stdout: String(stdout) });
      const e = err as NodeJS.ErrnoException & { killed?: boolean; signal?: string | null };
      if (e.killed && e.signal) return resolve({ ok: false, line: `timed out after ${Math.round(opts.timeoutMs / 1000)} s` });
      const said = firstLine(String(stderr));
      if (said) return resolve({ ok: false, line: said });
      resolve({ ok: false, line: typeof e.code === "number" ? `exit code ${e.code}` : e.code === "ENOENT" ? `${cmd.argv[0]}: not found` : e.message });
    });
  });
}

/** What a host act on a row did: refused before it ran, a terminal, or a plain run with its result. */
export type HostActOutcome =
  | { readonly refused: string }
  | { readonly kind: "terminal"; readonly terminal: "opened" | "shown" }
  | { readonly kind: "plain"; readonly ok: boolean; readonly line: string; readonly command: string };

/** Start a host act on a row (the mapped line, its holes filled from the row). One code for a view's act and a tree's. */
export async function performHostAct(hb: HostBackend, decl: HostActDecl & { readonly package: string }, row: Readonly<Record<string, string>>): Promise<HostActOutcome> {
  if (!whenAllows(decl, row)) return { refused: `${decl.id} is not offered on this row` };
  const c = commandFor(hb.config(), decl.package, decl, row);
  if ("why" in c) return { refused: c.why };
  if (decl.kind === "terminal") return { kind: "terminal", terminal: hb.terminal(terminalName(decl, row), c.command) };
  const r = await hb.exec(c.command);
  return { kind: "plain", ok: r.ok, line: r.line, command: displayLine(c.command.argv) };
}

/** How a host reaches the window: its config, a runner for a plain action, a terminal for the other. */
export interface HostBackend {
  config(): HostConfig;
  exec(cmd: HostCommand): Promise<HostRunResult>;
  /** open a terminal named so, or show the one already open under that name */
  terminal(name: string, cmd: HostCommand): "opened" | "shown";
  /** called when the config file changed and was read again */
  onChange(cb: () => void): void;
  /** host sources: the window's readers (absent on a host without them) */
  readonly sources?: import("./host-sources.js").HostSources;
  /** the window's cockpit when it has the session module (undefined: it has none): see withSessionCockpit */
  setSessionCockpit?(cockpit: SessionCockpit | undefined): void;
}
