// A command that is killed on a timeout leaves nothing of its process group behind (no orphan re-parented to PID 1).
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { GROUPS, execFileGrouped, killGroup } from "../src/proc.js";

const alive = (pgid: number): boolean => {
  try {
    process.kill(-pgid, 0);
    return true;
  } catch (e) {
    return (e as NodeJS.ErrnoException).code !== "ESRCH";
  }
};
/** the group is gone within a short time (a signalled process needs a moment to be reaped) */
async function gone(pgid: number, ms = 3000): Promise<boolean> {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (!alive(pgid)) return true;
    await new Promise((r) => setTimeout(r, 25));
  }
  return !alive(pgid);
}
const run = (script: string, timeout: number, grace: number) =>
  new Promise<{ pid: number; err: (Error & { killed?: boolean; signal?: string | null }) | null }>((resolve) => {
    const child = execFileGrouped("sh", ["-c", script], { timeout, encoding: "buffer" }, (err) => resolve({ pid: child.pid as number, err: err as never }), grace);
  });

test("a command timed out on a POSIX host: its grandchild goes with it (the group is gone), and the error says it was killed", { skip: !GROUPS, timeout: 15000 }, async () => {
  // sh starts a grandchild that would run for 30 s, and waits for it
  const { pid, err } = await run("sleep 30 & wait", 300, 500);
  assert.ok(err?.killed === true, "reported as killed, as execFile's own timeout does");
  assert.ok(await gone(pid), "no process of the group is left (process.kill(-pgid, 0) throws ESRCH)");
});

test("a group that ignores SIGTERM gets SIGKILL after the grace", { skip: !GROUPS, timeout: 15000 }, async () => {
  const { pid, err } = await run(`trap '' TERM; sleep 30 & wait`, 300, 300);
  assert.ok(err?.killed === true);
  assert.ok(await gone(pid), "the group that ignored SIGTERM is killed");
});

test("a command that ends in time is no timeout and leaves no group: the result is as execFile's", { skip: !GROUPS, timeout: 15000 }, async () => {
  const { pid, err } = await run("echo ok", 5000, 300);
  assert.equal(err, null);
  assert.ok(await gone(pid));
});

test("killGroup on a spawned child (the serve connection's way): the group is killed, the grandchild with it", { skip: !GROUPS, timeout: 15000 }, async () => {
  const child = spawn("sh", ["-c", "sleep 30 & wait"], { detached: true, stdio: ["pipe", "pipe", "pipe"] });
  const pid = child.pid as number;
  const ended = new Promise<void>((r) => child.on("close", () => r()));
  assert.ok(alive(pid));
  killGroup(child, 300);
  await ended;
  assert.ok(await gone(pid));
});
