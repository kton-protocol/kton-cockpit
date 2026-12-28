// The command line of a conversation's terminal tab. VS Code keeps such a tab: after a window reload it connects to the running
// process again, but after a full restart it runs the tab's command line anew. By then the session is back in tmux, and a second
// program would work on the same conversation, neither seeing what the other writes. So the command line starts its program once:
// it takes away a pass written for this one start, and without it ends at once (exit 0, so the tab closes). A pass that is there but
// cannot be taken away is an error the tab shows (exit 1): the program does not start then either, as it could start twice.

import { randomBytes } from "node:crypto";
import { writeFileSync } from "node:fs";
import { join } from "node:path";

/** Write the pass for one start of a tab's program: an empty file under a name of its own in `dir`. */
export function writePass(dir: string): string {
  const pass = join(dir, `kton-tab-${randomBytes(12).toString("hex")}.start`);
  writeFileSync(pass, "", { flag: "wx", mode: 0o600 });
  return pass;
}

/**
 * The arguments of the login shell that starts `program`, once. The program is a name resolved on the PATH of the user's login
 * environment; the shell execs it, so the terminal's process is the program's own (for --wait-pid). `env` (the session home's
 * HOME and PATH) is set after the login shell's profile, which may reset PATH: `env NAME=value… program args` execs the program
 * with it, found on that PATH.
 */
export function tabShellArgs(o: { pass: string; program: string; args: readonly string[]; env?: Readonly<Record<string, string>> }): string[] {
  const vars = Object.entries(o.env ?? {}).map(([k, v]) => `${k}=${v}`);
  const line = '[ -e "$0" ] || exit 0; command rm -- "$0" || exit 1; exec "$@"';
  return ["-lc", line, o.pass, ...(vars.length ? ["env", ...vars] : []), o.program, ...o.args];
}
