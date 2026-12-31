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
 *   - a fresh hand-off or opening marker was found for its first folder: never here (a chat window);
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

/**
 * What made a window a conversation window: its opening marker at the start (written by the window that opened it, right
 * before; chat-handoff.ts openingName) or its hand-off. A window opened by hand on the same folder has neither and stays a
 * full workbench.
 */
/** "request": an open request it claimed at its start (src/sessions/open-request.ts): it opens the conversation itself, no hand-off comes */
export type QuietBy = "opening" | "hand-off" | "request";

/**
 * A conversation window is quiet: no workbench status, toasts, polls or badges (the first window owns all of that). The
 * status bar says what the window is for and every workbench view shows one line instead of its contents, without buttons.
 */
export interface QuietWindow {
  readonly statusText: string;
  readonly statusTooltip: string;
  readonly viewLine: string;
}

export function quietWindow(session: string): QuietWindow {
  const name = session.trim() || "This";
  return {
    statusText: `${name} conversation · close this tab to hand it back`,
    statusTooltip: "Opened by Open conversation. The workbench runs in your first tab.",
    viewLine: `${name} conversation. The workbench runs in your first tab; close this tab to hand it back.`,
  };
}

/** A conversation window whose conversation another window ended: closing the tab hands nothing back any more. */
export function endedWindow(e: { readonly session: string; readonly to: "window" | "terminal" }): QuietWindow {
  return {
    statusText: `${e.session} conversation · no longer live`,
    statusTooltip: e.to === "window" ? "It was opened in another window." : "It went back to its terminal.",
    viewLine: `This conversation of ${e.session} is no longer live. Copy any text you still need, then close this window.`,
  };
}

/** A conversation window whose conversation did not open: it says so, and why, instead of naming a conversation it does not have. */
export function refusedWindow(session: string, why: string): QuietWindow {
  const name = session.trim() || "This";
  return {
    statusText: `${name} conversation did not open`,
    statusTooltip: why,
    viewLine: `${why.replace(/[.\s]+$/, "")}. You can close this window. To try again, use Open conversation in your first window.`,
  };
}

/** When a refused window looks for conversation tabs VS Code restored: at the refusal, and again (it may bring one back a moment later). */
export const RESTORED_LOOKS_MS: readonly number[] = [0, 1000, 3000];

/**
 * A window whose conversation did not open closes the conversation tabs VS Code brought back from its last time: a person could type
 * into one while the session runs elsewhere. A tab tells its type, not its conversation, so every one goes; the window was opened for
 * this one conversation. The workbench releases and hands back nothing: this window never took the session. If the tab's agent had
 * already started, its own SessionEnd hook hands the session back. After the last look a conversation tab is the person's own and stays.
 */
export async function closeRestoredChats<T>(session: string, o: { tabs(): readonly T[]; close(tabs: readonly T[]): PromiseLike<unknown>; wait(ms: number): Promise<void>; log(line: string): void }): Promise<void> {
  let at = 0;
  for (const ms of RESTORED_LOOKS_MS) {
    if (ms > at) await o.wait(ms - at);
    at = ms;
    const tabs = o.tabs();
    if (!tabs.length) continue;
    try {
      if ((await o.close(tabs)) === false) throw new Error("VS Code left it open");
      o.log(`session ${session}: not opened here, so ${tabs.length} conversation tab${tabs.length === 1 ? "" : "s"} VS Code restored in this window closed`);
    } catch (e) {
      o.log(`session ${session}: a restored conversation tab did not close: ${e instanceof Error ? e.message : String(e)}`);
    }
  }
}

export const OPENING_NO_HANDOFF_LOG = "an opening marker but no hand-off within the wait: this is not a conversation window, the workbench starts";
export const NO_HANDOFF_LOG = "no chat hand-off came: the workbench starts";

/**
 * The end of the hand-off wait. A hand-off came: the window stays quiet. None came: a window quiet by its opening marker alone
 * was not opened for a conversation after all (its opener gave up) and starts the workbench, as does a window that waited for
 * the end of the wait (no cockpit configuration). Otherwise nothing changes.
 */
export function workbenchAtWaitEnd(o: { quietBy: QuietBy | undefined; awaiting: boolean; result: "none" | "opened" | "refused" | "failed" }): { readonly start: false } | { readonly start: true; readonly log: string } {
  if (o.quietBy === "hand-off" || o.quietBy === "request" || o.result !== "none") return { start: false };
  if (o.quietBy === "opening") return { start: true, log: OPENING_NO_HANDOFF_LOG };
  return o.awaiting ? { start: true, log: NO_HANDOFF_LOG } : { start: false };
}
