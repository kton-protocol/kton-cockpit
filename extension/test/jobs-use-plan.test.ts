// Form B of the job monitor's block (ktonpkg lane, 09.12.): {"use": {"package": "@workbench", "block": "jobs"}, "options": {…}} with NO source and no
// query. Does the vendored kton-web plan mirror (media/kton-web/core/ktonpkg-mirror/plan.js) plan such a use? These plan it through the real mirror
// against a stand-in built-in `jobs` viewer (the block itself is a later PR), in the built-in package and in an ordinary package.
import { test } from "node:test";
import assert from "node:assert/strict";
import { cpSync, mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { BUILTIN, loadBuiltin } from "../src/packages/vendored.js";
import { planComposition, type Subject } from "../src/composition/slots.js";
import type { MirrorPackage } from "../src/packages/model.js";

const SUBJECT: Subject = { kind: "scope", iri: "urn:kton:x", id: "x" };

/** The shell's built-in viewers plus a stand-in `jobs` viewer whose declaration is `decl`. */
function builtinWithJobs(requires: string[]): MirrorPackage {
  const dir = mkdtempSync(join(tmpdir(), "kton-builtin-"));
  cpSync(join(process.cwd(), "media", "workbench"), dir, { recursive: true });
  mkdirSync(join(dir, "viewers", "jobs"), { recursive: true });
  writeFileSync(join(dir, "viewers", "jobs", "viewer.json"), JSON.stringify({ viewer: "jobs", module: "jobs.js", requires, optional: [], accepts: { root: "literal", depth: "integer", kinds: { set: "literal" }, title: "literal" } }));
  writeFileSync(join(dir, "viewers", "jobs", "jobs.js"), "export function mount() {}\n");
  return loadBuiltin(dir);
}

const comp = (use: Record<string, unknown>) => ({ composition: "c1", kind: "view", subject: { kind: "scope" }, params: [], parts: [{ id: "p", heading: "Jobs", blocks: [{ id: "jobs", ...use }] }] });
const pack = (name: string, decl: Record<string, unknown>): MirrorPackage => ({ name, id: name, revision: "1", blocks: {}, compositions: { c1: { decl, hash: "h", text: JSON.stringify(decl) } }, queries: {}, content: {}, controls: {}, templates: {}, viewers: {}, leaves: {} });

async function plan(builtin: MirrorPackage, host: "builtin" | "p1", use: Record<string, unknown>): Promise<{ uses?: Array<Record<string, unknown>>; error?: string }> {
  const decl = comp(use);
  const packages = host === "builtin" ? { [BUILTIN]: { ...builtin, compositions: { c1: { decl, hash: "h", text: JSON.stringify(decl) } } } } : { [BUILTIN]: builtin, p1: pack("p1", decl) };
  try {
    const p = await planComposition({ package: host === "builtin" ? BUILTIN : "p1", composition: "c1" }, packages as never, SUBJECT, {}, "qa", async () => ({}));
    return { uses: p.uses as never };
  } catch (e) {
    return { error: (e as Error).message };
  }
}
const B = { use: { package: BUILTIN, block: "jobs" } };

for (const requires of [[], ["host@1"]]) {
  for (const host of ["builtin", "p1"] as const) {
    test(`form B plans: the jobs block with no source and no query, in ${host === "builtin" ? "the built-in package" : "an ordinary package"}, viewer requires ${JSON.stringify(requires)}`, async () => {
      const r = await plan(builtinWithJobs(requires), host, { ...B, options: { root: "p1/c1", depth: 3, kinds: ["ray", "request"], title: "Jobs" } });
      assert.equal(r.error, undefined);
      const u = r.uses?.[0] as { block: string; options: Record<string, unknown>; requires: string[]; query?: unknown; host?: unknown };
      assert.equal(u.block, `${BUILTIN}/jobs`);
      assert.deepEqual(u.options, { root: "p1/c1", depth: 3, kinds: ["ray", "request"], title: "Jobs" });
      assert.equal(u.query, undefined);
      assert.equal(u.host, undefined, "no host source in the plan: the viewer reads the shell's own run list");
      assert.deepEqual(u.requires, requires, "the plan carries what the viewer names, nothing the use added");
    });
  }
}

test("form B plans with no options at all (root defaults to the composition it sits in)", async () => {
  const r = await plan(builtinWithJobs([]), "p1", B);
  assert.equal(r.error, undefined);
});

test("what the mirror refuses: a depth that is a string (the option is an integer), an undeclared option, and a source (string or {host}) the package does not hold", async () => {
  const b = builtinWithJobs([]);
  assert.match((await plan(b, "p1", { ...B, options: { depth: "3" } })).error ?? "", /option depth of block jobs is integer/);
  assert.match((await plan(b, "p1", { ...B, options: { columns: ["a"] } })).error ?? "", /declares no option columns/);
  const asString = await plan(b, "p1", { ...B, source: "host:jobs" });
  assert.ok(asString.error, `"host:jobs" as a source is refused: ${asString.error}`);
  const declared = await plan(b, "p1", { ...B, source: { host: "jobs" } });
  assert.match(declared.error ?? "", /host source "jobs" is not in the package/);
});
