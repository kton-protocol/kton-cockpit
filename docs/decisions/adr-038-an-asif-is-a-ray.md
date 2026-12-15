---
title: "An asif is a ray: the tool call is one step, the collector fills its holes; a folder fallback for tools without a collector"
type: "decision"
project: "kton-cockpit"
date: 2026-12-16
status: "proposed"
tags: [architecture, asif, rays, packages, collectors, index, modules]
---

# ADR-038: An asif is a ray; a folder fallback for tools without a collector

## Status

Proposed 2026-12-16. Carries out MH's model of 16.12.: *"an asif is a ray with a command-line call and a
definition of how its holes are filled; through that ray pre- and post-processing can be added (e.g. parsing a
tool's outputs into TTL for cockpit load)"*, and the fallback that goes with it: when no collector exists for a
tool, hand over the folder the call was started in. This ADR says how both fit what is accepted: ADR-014 (asif:
one call, one foton, reuse by action key), ADR-036 (rays are a backend-neutral module), ADR-033 (modules chosen at
build time, off until configured), ADR-017 (`cockpit load`) and the workflow folder slots (SPEC §7.5). Nothing is
built; the open questions are at the end.

## Context

### What an asif call is today

An asif call is **one command and one foton** (ADR-014, SPEC §10.4). The binary is installed under a tool's name,
collects the call's input files with a named collector and sends them to the dispatcher (`cockpit asif serve`). The
dispatcher answers from a signed record of the same call, or runs exactly that one command line,
`(cd DIR && exec TOOL ARGS…)`, in the tool's digest-pinned image and records the run as one foton of kind
`tool/<name>` (`cockpit/asif/asif.go`). The configuration `shims.<tool>` has `collector`, `image`, `engine`,
`secrets`, `resultCodes`, `expect` and `maxOutputBytes` (`internal/config`); it has no place for a step before or
after the call.

There are two collectors, `files` (each argument that names a file in the repository) and `nonmem` (the control
stream and its `$DATA`, `$INCLUDE`, `$MSFI`), in `cockpit/toolcall/collect.go`. Any other name is refused when the
configuration loads and when the call is made. With `KTON_ASIF_COLLECTOR` unset, the asif binary takes `nonmem`
for `nmfe*` and `files` for every other tool. ADR-014 section 4 says on purpose that **only the collected inputs
are staged**: a file the collector missed is not there, so the tool fails on its first run instead of the call
becoming a wrong hit later.

### Rays and workflows are separate

A ray is a package (ktonpkg) whose steps are potentials with holes (ADR-005 section 5, ADR-006). An installed ray
runs as a workflow: `cockpit workflow run --bind hole=value` (SPEC §7.5) runs every step through the executor and
records each as a foton; a listener can start one with a hole filled from a claim (SPEC §12.7). A folder hole (a
slot ending in `/`) is staged file by file, every file recorded as an input, links refused (`expandDirSlots`,
`cockpit/workflowmod/workflow.go`). ADR-036 (accepted 15.12.) moves the ray words into a module `ray`; that module
is not built (the catalog lists it as absent). ADR-036 does not mention asif.

No code path connects asif to a ray or a workflow. A tool's outputs parsed into TTL reach the index only by a
separate operator command, `cockpit load` (SPEC §12.6, ADR-017), which needs `index.kind: oxigraph` and
`index.derived.enabled`, and the `index` unit, which the `recorder` preset (the one that carries asif) does not
hold.

## Decision (proposed)

### 1 An asif tool is defined as a ray

An asif tool **may** be defined by an installed ray. The ray has:

- **the call step**: exactly one step whose command is the tool's command line. Its inputs are one hole, a folder
  slot (`call/`) holding the call's base (ADR-014 "As built": the deepest directory holding the call's directory,
  its inputs and whatever its arguments reach with `../`); its arguments are a parameter hole. It is the step asif
  has today.
- **how its holes are filled**: by the tool's collector. A collector's result is no longer "the inputs of a
  command" but **the binding of the call step's holes**: the folder slot bound to the files the collector found,
  under their paths relative to the base, and the parameter bound to the normalised arguments
  (`toolcall.NormArgv`). Collectors stay code, one per tool, picked by name (ADR-014 section 2); this ADR changes
  what their result is called, not how they find it.
- **optional pre-steps and post-steps**: further steps of the same package, wired as any ray's steps are. A
  pre-step's outputs may feed the call's folder slot; a post-step reads the call's outputs (`from: step:call/…`).
  The example MH names is a post-step that parses a tool's outputs (`run.lst`, `run.ext`) into a `.ttl` file.

A tool configured without a ray behaves exactly as today: the call alone, no package (section 4).

### 2 Where the ray is declared: in `shims.<tool>`, by an installed package

The repository's configuration names the ray; the package does not name the tool.

```json
"shims": {
  "nmfe75": {
    "collector": "nonmem",
    "image": "oci://…@sha256:…",
    "ray": { "package": "nonmem-results@2", "call": "fit" },
    "load": ["step:parse/results.ttl"]
  }
}
```

- `ray.package` names a package installed in this repository (`packages/<name>@<revision>/`, by `cockpit ray
  install` or the general `cockpit install`), **with its revision**: an upgrade of the package must not change
  what a tool call runs without a change to this file. A name without a revision, or a package not installed, is
  refused at load (`shim.ray`).
- `ray.call` names the call step. Its image and command must be the ones `shims.<tool>` configures (`image`, the
  tool's name): a package whose call step names another image, or another tool, is refused at load (`shim.ray`).
  So the configured image stays the one place that says where the tool runs (ADR-014 section 4).
- **Why the configuration and not the package.** (a) *Off until configured* (ADR-033 section 7): which tools asif
  answers for, and what runs around them, is this repository's decision, like every other `shims` field; a package
  installed for another reason never starts intercepting a tool. (b) *No trust logic* (`AGENTS.md`, SPEC §13): the
  package is admitted as any package is (its seal verified at install, its records under the trust tiers); naming
  it in `shims` adds no trust and grants nothing. (c) *No built-in vocabulary* (PRINCIPLES.md 4): what a
  post-step writes, and the terms in its TTL, are the package's code and the package's vocabulary; the cockpit
  runs the step and never reads what it wrote. Rejected: a package that declares "I am the asif for `nmfe75`":
  installing it would change what a tool call does, which is the configuration's job.
- **Built through the modules, off until configured.** The `asif` unit runs the ray through the `packages`
  module's step runner (the same staging, executor and recording as `workflow run`), so `asif` adds `packages`
  (and `vocab`, which it needs) to its `needs` in the catalog (ADR-033 section 1.4). The package reaches the
  repository through the `ray` module's `ray install` (ADR-036), and a ray that asif ran can be handed on through
  `ray extract`. All of `asif`, `ray`, `packages` and `vocab` are in the `recorder` and `full` presets already.
  Without a `ray` key nothing of this is active, and a tool configured without one never touches `packages`. The
  cost is that a custom build with `asif` now carries `packages` and `vocab` too.

### 3 What is recorded: each step a foton, the call's foton unchanged

- **The call step is recorded exactly as today**: kind `tool/<name>`, the descriptor with the normalised arguments
  and the call's directory, the inputs the collector bound, the image or its class (ADR-010), signed by the
  dispatcher, reused by its action key under the same policy (ADR-014 section 3). The call step is run by the
  dispatcher's `Call`, not by the workflow runner's `Publish`: a call made through a ray and the same call made
  without one have **the same action key and the same record**, and every record asif made before keeps its
  meaning and stays a hit.
- **Each pre- and post-step is a foton of its own**, recorded as `workflow run` records a step (SPEC §7.5: its
  packaged image, its declared conditions, every input by hash), signed by the dispatcher's key as the call is.
  The steps form one ray through lineage (a post-step's inputs are the call's output hashes); no record of "the
  asif ray" as a whole is written, as none is written for a workflow run.
- **Order and failure.** Pre-steps run before the call; a pre-step that fails stops the call, and asif exits with
  that step's code and streams, naming the step. Post-steps run after the call; a post-step that fails is reported
  on asif's stderr line and is not recorded, but the call's result stands: the calling program sees the tool ran,
  with the tool's own exit code and streams (ADR-014 section 5). The calling program never sees a post-step's exit
  code.
- **What comes back.** The call's outputs come back under the base as today. A post-step's outputs come back under
  the base too, beside the call's, so the caller sees the `.ttl`; a post-step output that would overwrite a call
  output is refused (`shim.ray`).
- **Reuse of pre- and post-steps** follows the workflow runner: today a step is run and recorded each time. Whether
  they should be answered from a record by their action key, as the call is, is open question 3.

### 4 TTL from a post-step reaches the index by an explicit load, never by itself

- `shims.<tool>.load` lists outputs of the ray's steps (`step:<id>/<path>`) to load into the index after a run.
  It is the only way a step's output reaches the index; a `.ttl` a step writes is not loaded because of its
  extension, and nothing is loaded that this list does not name.
- The load is `cockpit load` (SPEC §12.6) called through the `index` module's Go API on the file's hash in the
  content store, with all of `load`'s checks and limits: refused unless `index.kind` is `oxigraph` and
  `index.derived.enabled` is true; named by the file's own hash; a file that hashes to a record refused; the
  repository's load list written. It signs nothing and writes no record, so it is **not a foton**: "each step a
  foton" holds for the steps that run, and the load is an operator action recorded only in the load list, as any
  load is.
- **The `index` unit must be in the build.** A `load` key in a build without `index` is refused at load
  (`module.absent`, naming `full` and `cockpit build --with index`); with `index` linked but `index.kind` not
  `oxigraph` or `derived.enabled` false, it is refused `shim.load`, naming the line. The `recorder` preset does not
  hold `index` today; whether it should is open question 4.
- A failed load is reported like a failed post-step: on asif's stderr line, the call's result stands.

### 5 The folder fallback: `collector: "folder"`

For a tool that has no collector, a third collector, **`folder`**, hands over the folder the call was started in.

- **Only for tools without a collector, and only when configured.** It is chosen by `shims.<tool>.collector:
  "folder"`, like any collector. It is never implicit: a missing or unknown collector stays refused at load and at
  the call, and the asif binary's defaults (`nonmem` for `nmfe*`, `files` otherwise) stay as they are. A tool that
  has a collector of its own (`nmfe*`) is refused `folder` at load (`shim.collector`): the folder would only make
  its record coarser.
- **This reverses ADR-014 section 4 for these tools only.** Section 4 stages only the collected inputs so a missed
  file fails the first run. With `folder`, the collector cannot miss a file in the folder, because it takes all of
  them; what it still cannot see is a file outside the folder, and that stays refused (below).
- **Staged file by file, as a workflow folder slot is** (SPEC §7.5, `expandDirSlots`): the start folder is bound to
  the call step's folder slot, every regular file under it is an input under its path relative to the folder, and
  the run records each one by hash. The rules are the folder slot's, reused rather than copied: a link anywhere in
  the folder refuses the call, naming it; what an earlier run left in the staging folder is gone before staging.
- **What stays refused.**
  - A path outside the folder: an argument that names a file outside it (`../data/pk.csv`) is refused, naming it,
    as an input outside the repository is today. The base for a `folder` call is the folder itself, not the
    deepest common directory, so `../` never widens it. A tool that needs a file outside its folder needs a
    collector.
  - Links (above), and anything that is not a regular file or a directory.
  - `.kton/` and `.git/` under the folder are never inputs; a call started at the repository root is refused
    (`shim.collector`), since every file of the repository would be an input (open question 5).
  - A folder whose files together pass `shims.<tool>.maxInputBytes` (proposed default 1 GiB, as
    `maxOutputBytes`) is refused by size before any file is read or sent.
- **`exclude`** (proposed): `shims.<tool>.exclude` lists glob patterns of files under the folder that are not
  inputs (a tool's own earlier outputs, `*.lst`). An excluded file is not staged, so a tool that needs it fails on
  the first run, as ADR-014 section 4 wants. The list is part of every call's key, as the collector's name is.
- **Independent of section 1.** `folder` is a collector in `cockpit/toolcall` like `files` and `nonmem`; a tool
  with `collector: "folder"` and no `ray` is a one-step asif as today.

**The cost, stated plainly.**

- **Coarser lineage.** Every file in the folder is an input of the record, whether the tool read it or not. A
  record then says "this ran on this folder", not "this ran on these three files": `lineage` and `ray propose` see
  a notes file or an old log as an input of the result.
- **More misses.** Any change to any file in the folder changes the key. In particular a tool that writes its
  outputs into the folder it was started in makes the next identical call a miss, since its own earlier outputs
  are now inputs, unless they are excluded or the tool runs in a fresh folder each time (as pharmpy's fits do,
  ADR-014 "As built"). The fallback gives a record for every call; it gives reuse only where the folder is stable.
- **Larger records and larger calls.** Every file is listed in the record, hashed by the dispatcher and sent over
  the socket by asif on every call, hit or miss.
- **Keys move when a collector arrives.** The collector's name is part of the key, so a tool moved from `folder` to
  a collector of its own meets none of its `folder` records: each call misses once.

### 6 What does not change

- ADR-014's split (asif inside, the dispatcher outside), its trust (everything from asif untrusted, paths
  re-checked, bytes hashed by the dispatcher, a hit only from this dispatcher's key), its result check, secrets,
  `maxOutputBytes`, local-by-default outputs and the socket that offers `Call` and nothing else. Pre- and
  post-steps run on the dispatcher's side, never in the calling environment.
- The `tool/<name>` foton of the call, its action key, and every record asif has made.
- `files` and `nonmem`, and the asif binary's defaults.
- `cockpit load`'s rules; a step's TTL is derived content, never a claim (SPEC §12.6).
- ADR-036: the ray module holds the ray words; running stays the `packages` module's.
- The recorder's `kton-call` (cockpit-runtime) and cockpit-improve's `nmfe75` shim.

### 7 Migration

None is needed: a `shims.<tool>` without `ray`, `load` or `collector: "folder"` is today's configuration and
behaves as today. A repository that wants pre- or post-steps installs a package, pins it in `shims.<tool>.ray`, and
adds `load` and the `index` section if a step's TTL should reach the index. A repository that wants the fallback
sets `collector: "folder"` for a tool that has no collector.

### 8 Order of work

1. **The `ray` module (ADR-036).** asif-as-ray names an installed ray and is read back by `ray extract`; building it
   on `workflowmod`'s ray code today would move that code twice.
2. **asif as a ray** (sections 1 to 4): the `ray` and `load` keys in the `shims` fragment, a runner hook in the
   `packages` module that runs a plan with the call step handed to the dispatcher's `Call`, the catalog's `needs`,
   SPEC §10.4 tests.
3. **The `folder` collector** (section 5) is independent of both and smaller: `cockpit/toolcall`, the config's
   list of collectors, the folder slot's staging rule reused, SPEC §10.4 tests. It can be built first.

SPEC sections to change when accepted: SPEC §10.4 (the call as a step, pre- and post-steps, `load`, the `folder`
collector, its refusals and tests), SPEC §5 (the `shims` fragment: `ray`, `load`, `exclude`, `maxInputBytes`),
SPEC §12.6 (a load named by `shims.<tool>.load`).

## Consequences

- MH's model holds in the code's terms: an asif is a ray with one call step, its holes filled by the collector; a
  tool without a collector can still be shimmed, at a cost the record shows.
- A parsed result reaches the index only because a configuration line says so, through `load`'s checks.
- The cockpit gains no vocabulary: what a post-step parses into, and which terms its TTL uses, is a package's.
- `asif` needs `packages` and `vocab` in every build that uses a `ray` key; `load` needs `index`.
- A `folder` record is honest about being coarse; it is not a substitute for a collector where reuse matters.

## Alternatives

- **The package declares which tool it shims:** rejected (section 2): installing a package would change what a tool
  call does.
- **Pre- and post-steps as `shims` fields (`pre: "<command>"`, `post: "<command>"`):** smaller, but a second way
  to write steps beside the package format, with no image, no holes and nothing `ray extract` can hand on.
- **Load every `.ttl` a post-step writes:** rejected; a file reaches the index because a line names it, never by its
  extension.
- **The folder as the default when no collector is configured:** rejected; it would change keys and lineage of
  every tool configured today without anyone choosing it.
- **The call step run by the workflow runner like any step:** rejected; its record would no longer be asif's
  `tool/<name>` foton, and every existing record would stop being a hit.

## Open questions for MH

1. **Where the ray is declared:** `shims.<tool>.ray` naming an installed package with its revision (proposed), or
   the ray module's section (`ray.asif.<tool>`), or a package-side declaration?
2. **Post-step outputs back to the caller:** under the base beside the call's outputs (proposed), or only into the
   dispatcher's content store and the index?
3. **Reuse of pre- and post-steps:** run and recorded each time, as `workflow run` does (proposed for now), or
   answered from a record by their action key as the call is?
4. **The `index` unit in the `recorder` preset**, so a recorder user can `load` a post-step's TTL without a custom
   build, or `load` only in `full` and custom builds (proposed: leave the presets as they are until a user asks)?
5. **The folder fallback's limits:** refuse a call started at the repository root (proposed); `maxInputBytes`
   default 1 GiB; `exclude` globs (proposed) or no exclusions at all?
6. **The asif binary's default:** keep `files` for a tool that is not `nmfe*` (proposed), or default to `folder`
   once it exists, so a tool without configuration gets its folder?
7. **The recorder's `kton-call`:** should it fall back to the folder the same way when ktonwatch has seen no earlier
   call? That is cockpit-runtime's to answer.
