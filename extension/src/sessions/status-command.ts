// The Sessions view's Status button (the workgroup view's point 10): runs the window's configured command (kton.sessions.statusCommand,
// an argv; empty: no button) in the window's folder and shows its output read-only in an editor tab titled Status, with Refresh. No
// helper script ships: the setting names a command that exists. Output past STATUS_MAX_BYTES is cut with a line saying so; a command
// that fails shows its exit code and its stderr in the same tab.
//
// Pure (no VS Code).
import { execFileGrouped } from "../proc.js";

export const STATUS_MAX_BYTES = 1024 * 1024;
export const STATUS_TIMEOUT_MS = 60_000;

/** What one run gave: stdout, stderr, the exit code (undefined: it did not start or was killed), and why it did not end well. */
export interface StatusRun {
  readonly stdout: string;
  readonly stderr: string;
  readonly code?: number | undefined;
  /** the output went past STATUS_MAX_BYTES */
  readonly cut?: boolean;
  /** it could not start, or timed out */
  readonly why?: string;
}

/** The setting as an argv: a non-empty list of strings whose first is not empty; anything else is none (the button is hidden). */
export function statusArgv(v: unknown): string[] | undefined {
  return Array.isArray(v) && v.length > 0 && v.every((x) => typeof x === "string") && v[0] !== "" ? (v as string[]) : undefined;
}

/** The cockpit the window's other calls run (kton.cockpit.path, their folder and environment). */
export interface StatusCockpit {
  readonly executable: string;
  readonly cwd: string;
  readonly env?: Readonly<Record<string, string>>;
}

/**
 * What runs: a bare `cockpit` as the program is the window's configured cockpit, in its folder and with its environment, like every
 * other cockpit call; any other program runs as written, in the window's folder.
 */
export function statusRun(argv: readonly string[], folder: string, cockpit?: StatusCockpit): { argv: string[]; cwd: string; env?: Readonly<Record<string, string>> } {
  if (cockpit && argv[0] === "cockpit") return { argv: [cockpit.executable, ...argv.slice(1)], cwd: cockpit.cwd, ...(cockpit.env ? { env: cockpit.env } : {}) };
  return { argv: [...argv], cwd: folder };
}

/** Run the command in the folder (no shell), with the process' environment and `env` over it. */
export function runStatus(argv: readonly string[], cwd: string, timeoutMs = STATUS_TIMEOUT_MS, env?: Readonly<Record<string, string>>): Promise<StatusRun> {
  return new Promise((resolve) => {
    execFileGrouped(argv[0] as string, argv.slice(1), { cwd, env: { ...process.env, ...(env ?? {}) }, timeout: timeoutMs, maxBuffer: STATUS_MAX_BYTES, windowsHide: true, encoding: "utf8" }, (err, stdout, stderr) => {
      const out = String(stdout);
      const errText = String(stderr);
      if (!err) return resolve({ stdout: out, stderr: errText, code: 0 });
      const e = err as NodeJS.ErrnoException & { code?: unknown; killed?: boolean; signal?: string | null };
      if (e.code === "ERR_CHILD_PROCESS_STDIO_MAXBUFFER") return resolve({ stdout: out.slice(0, STATUS_MAX_BYTES), stderr: errText.slice(0, STATUS_MAX_BYTES), cut: true });
      if (e.killed && e.signal) return resolve({ stdout: out, stderr: errText, why: `timed out after ${Math.round(timeoutMs / 1000)} s` });
      if (typeof e.code === "number") return resolve({ stdout: out, stderr: errText, code: e.code });
      resolve({ stdout: out, stderr: errText, why: e.code === "ENOENT" ? `${argv[0]}: not found` : e.message });
    });
  });
}

/** The tab's text: a head line (the command and when), the output, and for a failure its exit code and stderr. */
export function statusText(argv: readonly string[], r: StatusRun, at: Date): string {
  const hhmm = `${String(at.getHours()).padStart(2, "0")}:${String(at.getMinutes()).padStart(2, "0")}:${String(at.getSeconds()).padStart(2, "0")}`;
  const head = `$ ${argv.join(" ")}    (${hhmm}; Refresh runs it again)`;
  const parts = [head, "", r.stdout.replace(/\n$/, "")];
  if (r.cut) parts.push("", `[cut: the output is longer than ${STATUS_MAX_BYTES / (1024 * 1024)} MB; only its first part is shown]`);
  if (r.why !== undefined) parts.push("", `[failed: ${r.why}]`);
  else if (r.code !== undefined && r.code !== 0) parts.push("", `[failed: exit code ${r.code}]`);
  if ((r.why !== undefined || (r.code !== undefined && r.code !== 0)) && r.stderr.trim() !== "") parts.push("stderr:", r.stderr.replace(/\n$/, ""));
  return `${parts.join("\n")}\n`;
}
