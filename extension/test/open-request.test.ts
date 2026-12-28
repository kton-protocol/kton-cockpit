// Open conversation on another machine: the claim of an open request at a window's start (its answer, the start decision) and the
// local Open conversation that follows in the claimed window.
import { test } from "node:test";
import assert from "node:assert/strict";
import { parseOpenClaim } from "../src/transport/cli.js";
import { cockpitHasOpenRequest, OPEN_REQUEST_UNAVAILABLE, OPEN_REQUEST_WORD, type OpenClaim, type Outcome } from "../src/transport/port.js";
import { claimAtStart, openClaimed, type ClaimCalls } from "../src/sessions/open-request.js";
import { RESTORED_LOOKS_MS, closeRestoredChats, quietWindow, refusedWindow, workbenchAtWaitEnd } from "../src/sessions/chat-window.js";

const CLAIM: OpenClaim = { session: "s-a", dir: "/srv/lane-a", at: "2026-12-22T09:00:00Z" };

test("the claim's answer: {session, dir, at} is claimed; {}, null or nothing is none; anything else is a reason, never a guessed session", () => {
  assert.deepEqual(parseOpenClaim(JSON.stringify(CLAIM) + "\n"), CLAIM);
  assert.equal(parseOpenClaim("{}"), undefined);
  assert.equal(parseOpenClaim("null\n"), undefined);
  assert.equal(parseOpenClaim(""), undefined);
  assert.equal(parseOpenClaim("  \n"), undefined);
  assert.equal(parseOpenClaim("not json"), "the claim's answer is not JSON");
  assert.equal(parseOpenClaim("[1]"), "the claim's answer is not an object");
  assert.equal(parseOpenClaim(JSON.stringify({ dir: "/x" })), "the claim's answer has no session");
  assert.equal(parseOpenClaim(JSON.stringify({ session: "s", dir: "" })), "the claim's answer has no dir");
  assert.deepEqual(parseOpenClaim(JSON.stringify({ session: "s", dir: "/x" })), { session: "s", dir: "/x", at: "" });
  assert.equal(OPEN_REQUEST_WORD, "session.open-request");
  assert.equal(cockpitHasOpenRequest(JSON.stringify({ features: ["session.machines", "session.open-request"] })), true);
  assert.equal(cockpitHasOpenRequest(JSON.stringify({ features: ["session.machines"] })), false);
});

function calls(o: { word?: boolean; claim?: Outcome<OpenClaim | undefined> | "throws" } = {}) {
  const asked: string[] = [];
  const c: ClaimCalls = {
    sessionOpenRequestAvailable: async () => o.word ?? true,
    sessionOpenRequestClaim: async (dir) => {
      asked.push(dir);
      if (o.claim === "throws") throw new Error("cannot run cockpit");
      return o.claim ?? { ok: true, value: CLAIM };
    },
  };
  return { c, asked };
}

test("at a window's start: the request for its first folder is claimed; none, no word, no folder or a failed claim start the window as before (one log line on a failure)", async () => {
  const logs: string[] = [];
  const log = (l: string) => void logs.push(l);
  const yes = calls();
  assert.deepEqual(await claimAtStart(yes.c, "/srv/lane-a", log), CLAIM);
  assert.deepEqual(yes.asked, ["/srv/lane-a"]);
  assert.equal(await claimAtStart(calls({ claim: { ok: true, value: undefined } }).c, "/srv/lane-a", log), undefined);
  const noWord = calls({ word: false });
  assert.equal(await claimAtStart(noWord.c, "/srv/lane-a", log), undefined);
  assert.deepEqual(noWord.asked, [], "no word: nothing is sent");
  assert.equal(await claimAtStart(calls().c, undefined, log), undefined);
  assert.equal(await claimAtStart({}, "/srv/lane-a", log), undefined, "a transport without the calls");
  assert.equal(logs.length, 0);
  assert.equal(await claimAtStart(calls({ claim: { ok: false, refusal: { code: "session.open-request", reason: "the answer is not JSON" } } }).c, "/srv/lane-a", log), undefined);
  assert.equal(await claimAtStart(calls({ claim: "throws" }).c, "/srv/lane-a", log), undefined);
  assert.equal(await claimAtStart(calls({ claim: { ok: true, value: { ...CLAIM, dir: "/elsewhere" } } }).c, "/srv/lane-a", log), undefined);
  assert.equal(logs.length, 3, logs.join(" | "));
  assert.ok(logs.every((l) => l.startsWith("open request for /srv/lane-a: ") && l.endsWith("the window starts as usual")), logs.join(" | "));
  void OPEN_REQUEST_UNAVAILABLE;
});

test("a claimed request: the window is quiet as a conversation window and opens that session's conversation here; the end of the hand-off wait never starts its workbench", async () => {
  const seen: string[] = [];
  await openClaimed(CLAIM, {
    quiet: (s) => void seen.push(`quiet ${s}`),
    log: (l) => void seen.push(`log ${l}`),
    tabs: () => ({
      openTab: async (session, lane, dir, surface, heldAs, opts) => void seen.push(`open ${session} ${lane} ${dir} ${surface ?? "-"} ${heldAs ?? "-"} here=${opts?.here === true}`),
      isOpen: () => true,
    }),
    warn: (x) => void seen.push(`warn ${x}`),
    refused: (x, why) => void seen.push(`refused ${x} ${why}`),
  });
  assert.deepEqual(seen, ["quiet s-a", "log opened by Open conversation on another machine for session s-a: this window opens its conversation here and stays quiet", "open s-a s-a /srv/lane-a - - here=true"]);
  assert.deepEqual(workbenchAtWaitEnd({ quietBy: "request", awaiting: false, result: "none" }), { start: false });
  assert.deepEqual(workbenchAtWaitEnd({ quietBy: "opening", awaiting: false, result: "none" }).start, true, "an opening marker alone still starts it (unchanged)");
});

test("a claimed request whose conversation does not open: the person reads why, and the window no longer names a conversation to hand back", async () => {
  const run = async (open: (warn: (x: string) => void) => Promise<void>, isOpen: boolean): Promise<string[]> => {
    const seen: string[] = [];
    await openClaimed(CLAIM, {
      quiet: () => undefined,
      log: () => undefined,
      tabs: (warn) => ({ openTab: () => open(warn), isOpen: () => isOpen }),
      warn: (x) => void seen.push(`warn ${x}`),
      refused: (x, why) => void seen.push(`refused ${x}: ${why}`),
    });
    return seen;
  };
  const why = "Can't open s-a now: someone has it open in a terminal";
  assert.deepEqual(await run(async (warn) => warn(why), false), [`warn ${why}`, `refused s-a: ${why}`]);
  assert.deepEqual(await run(async () => Promise.reject(new Error("no route")), false), ["warn Can't open s-a now: no route", "refused s-a: Can't open s-a now: no route"], "a failure is said too");
  assert.deepEqual(await run(async () => undefined, false), ["refused s-a: Can't open s-a now"], "nothing opened and nothing said: still no conversation named");
  assert.deepEqual(await run(async (warn) => warn("the chat ended early"), true), ["warn the chat ended early"], "opened: a warning is shown, the window stays a conversation window");
  assert.match(quietWindow("s-a").statusText, /close this tab to hand it back/);
  const r = refusedWindow("s-a", why);
  assert.equal(r.statusText, "s-a conversation did not open");
  assert.equal(r.statusTooltip, why);
  assert.equal(r.viewLine, `${why}. You can close this window. To try again, use Open conversation in your first window.`);
  assert.equal(refusedWindow("s-a", `${why}.`).viewLine, r.viewLine, "a reason that ends with a full stop gets no second one");
});

test("a refused window closes the conversation tabs VS Code restored: at the refusal and shortly after, then never again", async () => {
  let now = 0;
  let there: string[] = ["old"];
  const closed: string[][] = [];
  const logs: string[] = [];
  const o = {
    tabs: () => there,
    close: async (t: readonly string[]) => {
      closed.push([...t]);
      there = [];
    },
    wait: async (ms: number) => {
      now += ms;
      if (now === 1000) there = ["back", "second"]; // brought back a moment later
    },
    log: (l: string) => void logs.push(l),
  };
  await closeRestoredChats("s-a", o);
  assert.deepEqual(closed, [["old"], ["back", "second"]]);
  assert.equal(now, RESTORED_LOOKS_MS.at(-1), "the last look");
  assert.equal(now, 3000);
  assert.deepEqual(logs, ["session s-a: not opened here, so 1 conversation tab VS Code restored in this window closed", "session s-a: not opened here, so 2 conversation tabs VS Code restored in this window closed"]);
  // one that does not close is logged and tried again
  there = ["stuck"];
  now = 5000;
  let tries = 0;
  logs.length = 0;
  await closeRestoredChats("s-a", { ...o, close: async () => { if (++tries === 1) throw new Error("busy"); there = []; } });
  assert.equal(tries, 2);
  assert.match(logs[0] ?? "", /did not close: busy$/);
  // nothing restored: nothing closed, nothing said
  logs.length = 0;
  await closeRestoredChats("s-a", { ...o, tabs: () => [], close: async () => assert.fail("nothing to close") });
  assert.deepEqual(logs, []);
});

test("the claim at a window's start runs with the folder's session home (where the request was recorded)", async () => {
  const seen: Array<Readonly<Record<string, string>> | undefined> = [];
  const calls: ClaimCalls = {
    sessionOpenRequestAvailable: async () => true,
    sessionOpenRequestClaim: async (_dir, env) => {
      seen.push(env);
      return { ok: true, value: undefined } as Outcome<OpenClaim | undefined>;
    },
  };
  await claimAtStart(calls, "/srv/lane-a", () => undefined, { KTON_SESSION_HOME: "/srv/lane-a/.kton/local/sessions" });
  await claimAtStart(calls, "/srv/lane-a", () => undefined);
  assert.deepEqual(seen, [{ KTON_SESSION_HOME: "/srv/lane-a/.kton/local/sessions" }, undefined]);
});

test("a refused window with no conversation tab at the refusal still closes one VS Code brings back a moment later; one that says it stayed open is not logged as closed", async () => {
  let there: string[] = [];
  const logs: string[] = [];
  let closes = 0;
  await closeRestoredChats("s-a", {
    tabs: () => there,
    close: async () => { if (++closes === 1) return false; there = []; return true; },
    wait: async () => { if (!closes) there = ["late"]; },
    log: (l) => void logs.push(l),
  });
  assert.equal(closes, 2, "it stayed the first time, so it is closed at the next look");
  assert.match(logs[0] ?? "", /did not close/);
  assert.match(logs[1] ?? "", /1 conversation tab VS Code restored in this window closed$/);
});
