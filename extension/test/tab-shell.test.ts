import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { tabShellArgs, writePass } from "../src/sessions/tab-shell.js";

const SH = "/bin/sh";
const posix = { skip: process.platform === "win32" };
const PRINT = 'printf "%s|" "$HOME" "$@"';

function inDir(f: (dir: string) => void | Promise<void>): () => Promise<void> {
  return async () => {
    const dir = mkdtempSync(join(tmpdir(), "tab shell "));
    try {
      await f(dir);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  };
}

test("a tab's program starts once: the same command line run again starts nothing and ends without an error", posix, inDir((dir) => {
  for (const env of [undefined, { HOME: "/a home" }]) {
    const args = tabShellArgs({ pass: writePass(dir), program: "sh", args: ["-c", `${PRINT}; exit 3`, "x", "two words", "$HOME", "--", ""], ...(env ? { env } : {}) });
    const first = spawnSync(SH, args, { encoding: "utf8", env: { ...process.env, HOME: "/own" } });
    assert.equal(first.stdout, `${env ? "/a home" : "/own"}|two words|$HOME|--||`, "every word as given, the session's home where one is set");
    assert.equal(first.status, 3, "the program's own exit code");
    const again = spawnSync(SH, args, { encoding: "utf8" });
    assert.deepEqual([again.status, again.stdout, again.stderr], [0, "", ""], "a restart of the editor: nothing starts, and the tab closes");
  }
}));

test("the terminal's process is the program's own, found on the PATH the session's home sets", posix, inDir(async (dir) => {
  const args = tabShellArgs({ pass: writePass(dir), program: "sh", args: ["-c", "echo $$; echo $PATH"], env: { PATH: "/usr/bin:/bin:/of-the-session" } });
  const p = spawn(SH, args, { stdio: ["ignore", "pipe", "inherit"] });
  let out = "";
  p.stdout.on("data", (d: Buffer) => (out += String(d)));
  await new Promise((r) => p.once("close", r));
  assert.deepEqual(out.trim().split("\n"), [String(p.pid), "/usr/bin:/bin:/of-the-session"]);
}));

test("a pass is an empty file only its owner reads, new for each tab, and gone once the program has started", posix, inDir((dir) => {
  const [a, b] = [writePass(dir), writePass(dir)];
  assert.notEqual(a, b);
  assert.equal(readFileSync(a, "utf8"), "");
  assert.equal(statSync(a).mode & 0o777, 0o600);
  spawnSync(SH, tabShellArgs({ pass: a, program: "true", args: [] }));
  assert.ok(!existsSync(a));
  assert.ok(existsSync(b), "another tab's pass stays");
}));

test("a pass that is there but cannot be taken away: the program does not start, and the tab says why", posix, inDir((dir) => {
  // a folder in the pass' place is such a one for every user, root too
  const r = spawnSync(SH, tabShellArgs({ pass: dir, program: "echo", args: ["started"] }), { encoding: "utf8" });
  assert.equal(r.status, 1);
  assert.equal(r.stdout, "");
  assert.notEqual(r.stderr, "");
  assert.ok(existsSync(dir));
}));

test("where no pass can be written there is none: the error goes to the one who opens the tab", posix, inDir((dir) => {
  assert.throws(() => writePass(join(dir, "gone")), /ENOENT/);
}));

test("a conversation's tab is opened with that command line", () => {
  const src = readFileSync(join(import.meta.dirname, "..", "..", "src", "extension.ts"), "utf8");
  assert.match(src, /const shellArgs = tabShellArgs\(\{ pass: writePass\(tmpdir\(\)\), program: o\.program, args: o\.args, \.\.\.\(o\.env \? \{ env: o\.env \} : \{\}\) \}\);[\s\S]{0,400}createTerminal\(\{ name: o\.title, cwd: o\.cwd, shellPath: shell, shellArgs,/);
});
