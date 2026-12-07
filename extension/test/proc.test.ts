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

test("maxBuffer holds for each stream on its own, as execFile counts it: 700 bytes on each of stdout and stderr pass 1000; 1100 on one fails", { skip: !GROUPS, timeout: 15000 }, async () => {
  const both = (script: string) =>
    new Promise<(Error & { code?: unknown }) | null>((resolve) => {
      execFileGrouped("sh", ["-c", script], { maxBuffer: 1000, encoding: "buffer" }, (err) => resolve(err as never), 300);
    });
  assert.equal(await both("head -c 700 /dev/zero; head -c 700 /dev/zero >&2"), null, "split over two streams: within each one's limit");
  const over = await both("head -c 1100 /dev/zero");
  assert.equal(over?.code, "ERR_CHILD_PROCESS_STDIO_MAXBUFFER", "one stream over its limit still overflows");
});

test("a dropped stdio connection takes the serve process's own child with it (the serve process runs detached, as a group)", { skip: !GROUPS, timeout: 15000 }, async () => {
  const { StdioTransport } = await import("../src/transport/stdio.js");
  const { mkdtempSync, readFileSync, existsSync, chmodSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const fake = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
  chmodSync(fake, 0o755);
  const dir = mkdtempSync(join(tmpdir(), "fake-serve-group-"));
  const pidFile = join(dir, "grandchild.pid");
  // close() kills what is left of the group after its grace (the client's timeout + 5 s): a short timeout keeps the test short
  const t = new StdioTransport({ executable: fake, cwd: dir, timeoutMs: 500, env: { FAKE_SERVE_GRANDCHILD: pidFile } });
  await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
  const end = Date.now() + 3000;
  while (!existsSync(pidFile) && Date.now() < end) await new Promise((r) => setTimeout(r, 25));
  const g = Number(readFileSync(pidFile, "utf8").trim());
  assert.ok(g > 0, "the fake serve started its child");
  t.dispose();
  // alive = it exists and is not a zombie (a killed orphan stays a zombie where PID 1 does not reap, as in a test container)
  const isAlive = () => {
    try {
      process.kill(g, 0);
    } catch {
      return false;
    }
    try {
      return !/^\d+ \(.*\) Z/.test(readFileSync(`/proc/${g}/stat`, "utf8"));
    } catch {
      return true;
    }
  };
  const until = Date.now() + 8000;
  while (isAlive() && Date.now() < until) await new Promise((r) => setTimeout(r, 25));
  assert.ok(!isAlive(), "the serve process's child is gone too (the group was killed, not only the serve process)");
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
