// Child processes the extension may kill (a timeout, a cancel, a dropped connection) are started in their own process group
// and killed as a group, so a grandchild of the killed command does not outlive it, re-parented to PID 1 where nobody reaps
// it. POSIX only: Windows has no negative pids, and there the children are run and killed as before. On POSIX `detached`
// is setsid: the child leads its own session as well as its group, so it has no controlling terminal (a prompt that opens
// /dev/tty can't ask; the extension host has none to give anyway).
import { execFile, spawn, type ChildProcess, type ExecFileException, type ExecFileOptions } from "node:child_process";

export const GROUPS = process.platform !== "win32";

/** How long a group has to leave after SIGTERM before it gets SIGKILL. */
export const KILL_GRACE_MS = 2000;

/**
 * Kill the child's whole process group: SIGTERM now, SIGKILL after the grace if anything of it is still there. Without a
 * group (Windows, a child that never started) it kills the child only. The grace timer is unref'd: nothing waits for it.
 */
export function killGroup(child: Pick<ChildProcess, "pid" | "kill">, graceMs = KILL_GRACE_MS): void {
  const pid = child.pid;
  if (!GROUPS || !pid) {
    child.kill();
    return;
  }
  try {
    process.kill(-pid, "SIGTERM");
  } catch {
    // the group is gone already (ESRCH), or it cannot be signalled: the child alone, if it is still there
    try {
      child.kill();
    } catch {
      /* gone */
    }
    return;
  }
  setTimeout(() => {
    try {
      process.kill(-pid, "SIGKILL");
    } catch {
      /* the group left in time */
    }
  }, graceMs).unref();
}

/**
 * execFile whose timeout kills the group, not only the child. Node's execFile does not pass `detached` on to spawn, so on
 * POSIX this is spawn with the same contract: the child leads its own group, stdio is piped and collected (a string, or a
 * Buffer for encoding "buffer"), the callback gets execFile's error (`code`, `signal`, `killed`, an ENOENT from spawn as
 * it is), a run past `timeout` is `killed: true`, and one past `maxBuffer` is ERR_CHILD_PROCESS_STDIO_MAXBUFFER; both
 * kill the whole group. On Windows it is execFile as it was.
 */
export function execFileGrouped(
  file: string,
  args: readonly string[],
  options: ExecFileOptions & { encoding?: BufferEncoding | "buffer" | null },
  cb: (err: ExecFileException | null, stdout: string | Buffer, stderr: string | Buffer) => void,
  graceMs = KILL_GRACE_MS,
): ChildProcess {
  if (!GROUPS) return execFile(file, args as string[], options as never, cb as never);
  const { timeout, maxBuffer = 1024 * 1024, encoding, cwd, env, windowsHide } = options;
  const child = spawn(file, args as string[], { cwd, env, shell: false, windowsHide, detached: true, stdio: ["pipe", "pipe", "pipe"] });
  const out: Buffer[] = [];
  const err: Buffer[] = [];
  let timedOut = false;
  let overflow = false;
  let done = false;
  let timer: NodeJS.Timeout | undefined;
  // maxBuffer holds for each stream on its own, as execFile counts it (not stdout and stderr together)
  const take = (into: Buffer[]) => {
    let size = 0;
    return (d: Buffer) => {
      size += d.length;
      into.push(d);
      if (size > maxBuffer && !overflow) {
        overflow = true;
        killGroup(child, graceMs);
      }
    };
  };
  child.stdout?.on("data", take(out));
  child.stderr?.on("data", take(err));
  const form = (b: Buffer[]): string | Buffer => (encoding === "buffer" ? Buffer.concat(b) : Buffer.concat(b).toString((encoding as BufferEncoding | null | undefined) ?? "utf8"));
  const finish = (e: ExecFileException | null) => {
    if (done) return;
    done = true;
    if (timer) clearTimeout(timer);
    cb(e, form(out), form(err));
  };
  child.on("error", (e) => {
    // it could not be started (ENOENT, EACCES, …): as execFile reports it, a string code
    finish(e as ExecFileException);
  });
  child.on("close", (code, signal) => {
    // whatever the child left in its group goes with a timed-out or overflowing run
    if (timedOut || overflow) killGroup(child, graceMs);
    if (overflow) return finish(Object.assign(new RangeError("stdout or stderr maxBuffer exceeded"), { code: "ERR_CHILD_PROCESS_STDIO_MAXBUFFER", killed: true }) as unknown as ExecFileException);
    if (code === 0 && !signal && !timedOut) return finish(null);
    finish(Object.assign(new Error(`Command failed: ${file} ${args.join(" ")}\n${Buffer.concat(err).toString()}`), { code, signal, killed: timedOut, cmd: [file, ...args].join(" ") }) as unknown as ExecFileException);
  });
  if (timeout && timeout > 0) {
    timer = setTimeout(() => {
      timedOut = true;
      killGroup(child, graceMs);
    }, timeout);
  }
  return child;
}
