import { test } from "node:test";
import assert from "node:assert/strict";
import { CHAT_WINDOW_LOG, NO_HANDOFF_LOG, OPENING_NO_HANDOFF_LOG, cockpitConfigFound, endedWindow, quietWindow, workbenchAtStart, workbenchAtWaitEnd } from "../src/sessions/chat-window.js";

test("a chat window: a hand-off found at the start, the workbench never starts here (whatever the configuration)", () => {
  for (const cockpitConfig of [true, false]) {
    assert.deepEqual(workbenchAtStart({ handed: true, waiting: false, cockpitConfig, folder: "/work/lane-a" }), { start: "never", log: CHAT_WINDOW_LOG });
  }
  assert.equal(CHAT_WINDOW_LOG, "a chat window: the workbench does not start here");
});

test("no hand-off: a window with a cockpit configuration starts now; one without starts after the hand-off wait (only while it waits)", () => {
  assert.deepEqual(workbenchAtStart({ handed: false, waiting: true, cockpitConfig: true, folder: "/work/repo" }), { start: "now" });
  const w = workbenchAtStart({ handed: false, waiting: true, cockpitConfig: false, folder: "/work/lane-a" });
  assert.equal(w.start, "after the wait");
  assert.match("log" in w ? w.log : "", /^no cockpit configuration for \/work\/lane-a .* the workbench starts if none comes$/);
  // no chat open command (no wait) or no folder: as before
  assert.deepEqual(workbenchAtStart({ handed: false, waiting: false, cockpitConfig: false, folder: "/work/lane-a" }), { start: "now" });
  assert.deepEqual(workbenchAtStart({ handed: false, waiting: true, cockpitConfig: false, folder: undefined }), { start: "now" });
});

test("the cockpit's configuration rule: .kton/cockpit.config.json in the folder, else at its git repository's root, never another parent; COCKPIT_REPO_DIR replaces the folder", async () => {
  const files = new Set<string>();
  const roots = new Map<string, string>();
  const found = (folder: string, env: Record<string, string> = {}) => cockpitConfigFound({ folder, env, exists: (p) => files.has(p), gitRoot: async (d) => roots.get(d) });
  assert.equal(await found("/work/repo/sub"), false);
  files.add("/work/repo/.kton/cockpit.config.json");
  assert.equal(await found("/work/repo"), true, "in the folder");
  assert.equal(await found("/work/repo/sub"), false, "a parent that is not its repository's root does not count");
  roots.set("/work/repo/sub", "/work/repo");
  assert.equal(await found("/work/repo/sub"), true, "at the root of the repository that contains it");
  files.add("/work/.kton/cockpit.config.json");
  assert.equal(await found("/work/lane-a"), false, "never an arbitrary parent");
  assert.equal(await found("/work/lane-a", { COCKPIT_REPO_DIR: "/work/repo" }), true, "the cockpit is told another folder");
  const failing = await cockpitConfigFound({ folder: "/x", env: {}, exists: () => false, gitRoot: () => Promise.reject(new Error("no git")) });
  assert.equal(failing, false);
});

test("a quiet window: the status bar and every workbench view name the session's conversation and send back to the first tab", () => {
  assert.deepEqual(quietWindow("s-q"), {
    statusText: "s-q conversation · close this tab to hand it back",
    statusTooltip: "Opened by Open conversation. The workbench runs in your first tab.",
    viewLine: "s-q conversation. The workbench runs in your first tab; close this tab to hand it back.",
  });
  assert.equal(quietWindow("  ").viewLine, "This conversation. The workbench runs in your first tab; close this tab to hand it back.");
});

test("a conversation window whose conversation another window ended does not say any more that closing the tab hands it back", () => {
  assert.deepEqual(endedWindow({ session: "s-q", to: "window" }), {
    statusText: "s-q conversation · no longer live",
    statusTooltip: "It was opened in another window.",
    viewLine: "This conversation of s-q is no longer live. Copy any text you still need, then close this window.",
  });
  assert.equal(endedWindow({ session: "s-q", to: "terminal" }).statusTooltip, "It went back to its terminal.");
});

test("the end of the hand-off wait: a hand-off keeps the window quiet; none starts the workbench in a window quiet by its opening marker alone, or one that waited", () => {
  for (const result of ["none", "opened", "refused", "failed"] as const) {
    assert.deepEqual(workbenchAtWaitEnd({ quietBy: "hand-off", awaiting: false, result }), { start: false });
  }
  assert.deepEqual(workbenchAtWaitEnd({ quietBy: "opening", awaiting: false, result: "none" }), { start: true, log: OPENING_NO_HANDOFF_LOG });
  assert.deepEqual(workbenchAtWaitEnd({ quietBy: undefined, awaiting: true, result: "none" }), { start: true, log: NO_HANDOFF_LOG });
  // a window by hand on the folder with a cockpit configuration: its workbench runs already
  assert.deepEqual(workbenchAtWaitEnd({ quietBy: undefined, awaiting: false, result: "none" }), { start: false });
});

test("an opening marker found at the start: the workbench never starts there (whatever the configuration)", () => {
  // activate() counts a fresh opening marker as handed
  assert.deepEqual(workbenchAtStart({ handed: true, waiting: true, cockpitConfig: true, folder: "/work/one" }), { start: "never", log: CHAT_WINDOW_LOG });
});
