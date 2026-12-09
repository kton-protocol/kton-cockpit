// The jobs view: one built-in composition of the @workbench package holding the jobs block (form B: no source, the block reads the shell's own state
// through the host), planned like any package's. "kton workbench: show jobs" and the status item open it.
import { BUILTIN } from "../packages/vendored.js";
import type { Loaded, MirrorPackage } from "../packages/model.js";

export interface JobsBuilt {
  readonly decl: Record<string, unknown>;
  readonly name: string;
}

/** The composition: a head part is the block's own title; the block is rooted at `root` (a path, or `*` for every package). */
export function jobsComposition(root: string): JobsBuilt {
  const decl = {
    composition: "jobs",
    kind: "view",
    subject: { kind: "scope" },
    params: [] as string[],
    parts: [{ id: "jobs", blocks: [{ id: "jobs", use: { package: BUILTIN, block: "jobs" }, options: { root, depth: "2" }, empty: "show" }] }],
  };
  return { decl, name: "jobs" };
}

/** The packages to plan the jobs view with: the admitted ones and the workbench's own with the composition. */
export function withJobs(loaded: Loaded, builtin: MirrorPackage, built: JobsBuilt): Record<string, MirrorPackage> {
  return { ...loaded.packages, [BUILTIN]: { ...builtin, compositions: { [built.name]: { decl: built.decl, hash: `builtin:${built.name}`, text: JSON.stringify(built.decl) } } } };
}
