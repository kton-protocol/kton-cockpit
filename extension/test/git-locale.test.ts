// The git calls of the sources read git's English words (whyGitRefused), so every one runs with LC_ALL=C, whatever the host's language is.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { execGit, gitEnv } from "../src/ui/sources.js";

test("git locale: the env carries LC_ALL=C over the host's own (and keeps the rest of it)", () => {
  const before = { all: process.env["LC_ALL"], lang: process.env["LANGUAGE"] };
  process.env["LC_ALL"] = "de_DE.UTF-8";
  process.env["LANGUAGE"] = "de";
  try {
    const e = gitEnv();
    assert.equal(e["LC_ALL"], "C");
    assert.equal(e["LANGUAGE"], "de", "the rest of the environment is kept");
    assert.equal(e["PATH"], process.env["PATH"]);
  } finally {
    for (const [k, v] of [["LC_ALL", before.all], ["LANGUAGE", before.lang]] as const) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
  }
});

test("git locale: a real git child sees LC_ALL=C although the host says German (git's own alias runs printenv)", async () => {
  process.env["LC_ALL"] = "de_DE.UTF-8";
  try {
    const out = await new Promise<string>((res) => execGit("git", ["-c", "alias.showlocale=!printenv LC_ALL", "showlocale"], { encoding: "utf8", shell: false, windowsHide: true }, (_e, stdout) => res(String(stdout).trim())));
    assert.equal(out, "C");
  } finally {
    delete process.env["LC_ALL"];
  }
});

test("git locale: no git in sources.ts is run around the helper", () => {
  const src = readFileSync(join(process.cwd(), "src", "ui", "sources.ts"), "utf8");
  assert.equal([...src.matchAll(/nodeExecFile\(/g)].length, 1, "node's execFile is called once: inside the wrapper");
});
