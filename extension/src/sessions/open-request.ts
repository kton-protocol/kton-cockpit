// Open conversation on another machine (the session list with --machines): the first window asks that machine to open the session's
// conversation (`session open-request <name> --machine M`, the module records it there for about 120 s), then opens a new window on
// the session's folder there. That window claims the request at its start (`session open-request --claim --dir <its folder> --json`):
// claimed, it is the conversation window for that session, quiet as one opened by a local opening marker, and runs the local Open
// conversation itself (take, open, the conversation view here, the hand back on close: src/sessions/open-tabs.ts). Nothing claimed,
// no feature word, or a claim that fails: the window starts as before.
//
// Pure (no VS Code): the claim at the start and the open that follows; the host wires the transport and the tabs (src/extension.ts).

import type { OpenClaim, Outcome } from "../transport/port.js";

/** The session module calls the claim needs (a Transport's optional open-request calls). */
export interface ClaimCalls {
  sessionOpenRequestAvailable?(): Promise<boolean>;
  sessionOpenRequestClaim?(dir: string, env?: Readonly<Record<string, string>>): Promise<Outcome<OpenClaim | undefined>>;
}

export const claimedLog = (c: OpenClaim): string => `opened by Open conversation on another machine for session ${c.session}: this window opens its conversation here and stays quiet`;

/** The request for this window's first folder, claimed (undefined: none, no word, no folder, or the claim failed: one log line). */
export async function claimAtStart(calls: ClaimCalls, folder: string | undefined, log: (line: string) => void, env?: Readonly<Record<string, string>>): Promise<OpenClaim | undefined> {
  if (!folder || !calls.sessionOpenRequestAvailable || !calls.sessionOpenRequestClaim) return undefined;
  try {
    if (!(await calls.sessionOpenRequestAvailable())) return undefined;
    const r = await calls.sessionOpenRequestClaim(folder, env);
    if (!r.ok) {
      log(`open request for ${folder}: not claimed (${r.refusal.reason}): the window starts as usual`);
      return undefined;
    }
    if (r.value && r.value.dir !== folder) {
      log(`open request for ${folder}: the claim names ${r.value.dir}: not this window's folder, the window starts as usual`);
      return undefined;
    }
    return r.value;
  } catch (e) {
    log(`open request for ${folder}: the claim failed (${e instanceof Error ? e.message : String(e)}): the window starts as usual`);
    return undefined;
  }
}

/** What a claimed window needs: to be quiet, and the local Open conversation in this window. */
export interface ClaimedWindow {
  quiet(session: string): void;
  /** the tabs of this window; `warn` gets what they tell the person */
  tabs(warn: (text: string) => void): {
    openTab(session: string, lane: string, dir?: string, surface?: string, heldAs?: string, opts?: { readonly here?: boolean }): Promise<void>;
    isOpen(session: string): boolean;
  };
  /** shown to the person in a quiet window too: the window that asked is on another machine and cannot say it */
  warn(text: string): void;
  /** the conversation did not open: the window says so from now on */
  refused(session: string, why: string): void;
  log(line: string): void;
}

/**
 * A claimed window: quiet now as a conversation window, then the conversation opened here (its view in this window, its hand back
 * on close). Not opened (the module refuses while somebody has it open in a terminal, say): the person reads why, and the window
 * no longer names a conversation to hand back.
 */
export async function openClaimed(c: OpenClaim, w: ClaimedWindow): Promise<void> {
  w.quiet(c.session);
  w.log(claimedLog(c));
  let said: string | undefined;
  const tabs = w.tabs((text) => {
    said = text;
    w.warn(text);
  });
  try {
    await tabs.openTab(c.session, c.session, c.dir, undefined, undefined, { here: true });
  } catch (e) {
    said = `Can't open ${c.session} now: ${e instanceof Error ? e.message : String(e)}`;
    w.log(`session ${c.session}: its conversation did not open here: ${e instanceof Error ? e.message : String(e)}`);
    w.warn(said);
  }
  if (!tabs.isOpen(c.session)) w.refused(c.session, said ?? `Can't open ${c.session} now`);
}
