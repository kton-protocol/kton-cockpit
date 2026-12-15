// Whether a window runs the workbench: a window opened for a session's chat (a hand-off for its first folder, see
// chat-handoff.ts) is the chat's alone. It reads no cockpit, polls nothing and shows no workbench status or toasts.

import { join } from "node:path";

/** How the cockpit finds its configuration for a folder (internal/config findConfigDir): `.kton/cockpit.config.json` in the
 * folder itself, else at the root of the git repository that contains it; never another parent. COCKPIT_REPO_DIR, when set
 * in the environment the cockpit inherits, replaces the folder. */
export async function cockpitConfigFound(o: {
  folder: string;
  env: Readonly<Record<string, string | undefined>>;
  exists: (path: string) => boolean;
  /** the git working tree's top level containing a folder; undefined outside a repository */
  gitRoot: (dir: string) => Promise<string | undefined>;
}): Promise<boolean> {
  const dir = o.env["COCKPIT_REPO_DIR"] || o.folder;
  const has = (d: string) => o.exists(join(d, ".kton", "cockpit.config.json"));
  if (has(dir)) return true;
  const root = await o.gitRoot(dir).catch(() => undefined);
  return root !== undefined && has(root);
}

/**
 * The workbench at a window's start:
 *   - a fresh hand-off was found for its first folder: never here (a chat window);
 *   - no cockpit configuration the cockpit would find, and a hand-off may still come (the window is waiting for one): it
 *     starts only when the wait ends without one, so a chat window that gets its hand-off late never polls a cockpit that is
 *     not there;
 *   - otherwise: now, as before (a window with a cockpit configuration that gets a hand-off later stops it then).
 */
export type WorkbenchStart = { readonly start: "now" } | { readonly start: "never"; readonly log: string } | { readonly start: "after the wait"; readonly log: string };

export const CHAT_WINDOW_LOG = "a chat window: the workbench does not start here";
export const CHAT_WINDOW_LATE_LOG = "a chat hand-off arrived: this is a chat window, the workbench stops here";

export function workbenchAtStart(o: { handed: boolean; waiting: boolean; cockpitConfig: boolean; folder: string | undefined }): WorkbenchStart {
  if (o.handed) return { start: "never", log: CHAT_WINDOW_LOG };
  if (o.folder && o.waiting && !o.cockpitConfig) {
    return { start: "after the wait", log: `no cockpit configuration for ${o.folder} (.kton/cockpit.config.json in it or at its repository's root), and a chat hand-off may still come: the workbench starts if none comes` };
  }
  return { start: "now" };
}
