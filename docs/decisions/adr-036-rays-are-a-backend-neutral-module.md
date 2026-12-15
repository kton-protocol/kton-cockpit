---
title: "Rays are a backend-neutral cockpit module: four ray words in the cockpit, improve as one source"
type: "decision"
project: "kton-cockpit"
date: 2026-12-15
status: "proposed"
tags: [architecture, modules, rays, packages, improve, extraction]
---

# ADR-036: Rays are a backend-neutral cockpit module

## Status

Proposed 2026-12-15. Carries out MH's decision 9 of 15.12. (kton-coordination a39e7f76; options and reasons in
kton-coordination's `CLEANUP-2026-12-15.md`): *"Rays: a backend-neutral cockpit module (ray verbs in the cockpit,
improve as one source)"*, chosen over "stay a library (bridge) for now" and "ray verbs in cockpit-improve now".
This ADR does not reopen that choice; it says what the module is.

Drafted by kton-cockpit **together with cockpit-improve-backend** (their input: message 5f57ad77): section 8 is their side and is open for them
to change before the ADR is accepted. It builds on ADR-033 (modules chosen at build time, off until configured,
`Module.Config`, one MCP door; proposed, PR #656), ADR-009 (new verbs), ADR-032 (module hooks) and ADR-005/ADR-006
(rays go through the package format; extraction from executions).

## Context

### What a ray is

The kernel names a ray only in its glossary: *a connected subgraph (path/DAG) of fotons*. It gives it no
identity. ADR-005 section 5 settled that the cockpit does not invent one either: **a ray is a package**
(`ktonpkg`), its steps are potentials (fotons with holes and parameters, no action key), its identity is
ktonpkg's (`Ray.ID`), and that rule exists exactly once, in ktonpkg, which the cockpit and cockpit-improve both
link. ADR-006 added the reverse direction: work that already ran becomes a ray someone else can run on their own
data (`ktonpkg.Propose` observes runs, steps, wiring, file and parameter candidates; `ktonpkg.Extract` writes
what a person chose).

### Where rays live today: two implementations of the same four things

| word | kton-cockpit (`cockpit/workflowmod`, module `packages`) | kton-cockpit-improve (`bridge`, improvego command registry) |
|---|---|---|
| propose | `ask {query: "ray"}` = `cockpit workflow propose <result>… [--cut]` (SPEC §9.7): end points are hashes or repo files; executions selected by `lineage`'s path, only records that verify against the trust tiers; numbered candidates under a fingerprint | `ray.propose {endSteps}` → `Client.ProposeRay`: end points are improve steps; `LoadWorkflow` backwards, every step turned into a foton by `FotonOfStep` (computed, **not** read from a signed record), then `ktonpkg.Propose` |
| extract | `publish {kind: "ray"}` (SPEC §7.6) and `cockpit workflow extract … --proposal FP` → `WorkflowExtract`: scope format under `packages/<name>/`, reference runs, sealed with the repository's key; `derived-from` claim under an admitted template | `ray.extract` → `Client.ExtractRay`: old `Bundle` format (`kton-package/1`) into any directory; bytes from the steps' inventories (`FetchFromSteps`); the `wasDerivedFrom` claim signed with the bridge's own key (`~/.kton-keys/improvego.key`) |
| install | `cockpit install <dir> [--allow] [--as]` → `Install`: kept whole under `packages/<name>@<revision>/`, records into the repository's registries, a scope opened, an `installed` claim | `ray.install` → `Client.InstallPackage`: payload uploaded into an improve folder, an improve **template** wired to it, holes left open; nothing recorded |
| export | — | `ray.export` → `Client.ExportPackage`: an improve template (a potential someone built in improve) written as a package, tool binding as a claim, test data, requirements |

Both call the same ktonpkg functions for the rule itself, which is why ADR-006's cross-backend check holds (the
same runs give the same ray id on git and on improve). What differs, and should not, is everything around the
rule: two package formats, two signing paths (one of them a private key the cockpit's identity does not know),
two selection rules (verified records vs. fotons computed from mutable steps), and two surfaces (cockpit CLI/MCP
vs. improvego registry commands that only cockpit-improve's runners reach). cockpit-improve-backend's own
architecture recap (23.10., MH's decisions there) already called the package lifecycle general and the improve
part "a bridge for now, to explore"; only harvesting native improve work, provisioning and improve-native
presentation were value-adds of improve.

### What else bears on it

- PRINCIPLES.md 1 (modular: no kton packages for someone who only reads plankton and nekton), 3 (Go first, CLI
  and MCP thin), 4 (no built-in vocabulary), 5 (no kernel logic copied).
- The core today knows the word "ray": `cockpit.Packages` (`cockpit/packagesport.go`) carries `Ray` and
  `PublishRay`, so `ask` and `publish` route `ray` to the packages module and refuse `module.absent` without it.
- ADR-033: one program, modules chosen at build time, off until a repository configures them, each with its own
  configuration section (`Module.Config`), MCP tools of a module served as `<module>_<name>` and signing nothing
  (its section 8); cockpit-improve is the only external program, a build of the cockpit plus the improve bundle.
- ADR-032: a ray records no corpus; no corpus hook is asked for one. Unchanged here.

## Decision

### 1 A module named `ray`

Rays are one module, **`ray`** (`cockpit/raymod`), registered as `module.Module{Name: "ray"}`. It holds the four
ray words and nothing that runs anything: running an installed workflow stays `workflow run` of the `packages`
module, through the executor port (container, host, improve). The core imports nothing of it.

What moves into `cockpit/raymod` from `cockpit/workflowmod`: `rayExecutions`, `executionOf`, `cutLineage`,
`Candidates`, picks and the proposal fingerprint, `WorkflowPropose`, `WorkflowExtract`, `PublishRay`. What stays in
`packages`: `Install` (the general install of any package profile), `workflow list|show|run|runs|status|trace`,
the jobs journal, the spectrum and normaliser. `ray` needs `packages` (its install calls `Install`) and `vocab`
(the `derived-from` and `installed` templates come from allowed packages, PRINCIPLES.md 4); the catalog says so
in `needs`.

### 2 The four words

Each is a Go function first (PRINCIPLES.md 3); the CLI and MCP only parse, call it and print.

| word | Go (`cockpit/raymod`) | CLI | MCP tool | reads | writes and signs |
|---|---|---|---|---|---|
| propose | `Propose(ctx, c, ProposeRequest{From, Ends, Cut}) (*Proposal, error)` | `cockpit ray propose <end>… [--from SOURCE] [--cut EXECUTION]… [--json]` | `ray_propose` | plankton: the records behind the end points by `lineage`'s path, verified against the trust tiers (own and federated); the source's mapping of end points | nothing |
| extract | `Extract(ctx, c, ExtractRequest{From, Ends, Cut, Proposal, Choice, Picks, Label, To})` | `cockpit ray extract <end>… --name N --reference R --proposal FP [--hole N=K]… [--param N=K]… [--from SOURCE] [--cut …] [--to DIR] [--json]` | `ray_extract` | as propose, recomputed (never taken from the caller, SPEC §7.6); the bytes of fixed files through the source's `Fetch` | files: the package in the scope format at `packages/<name>/` (or `--to`); signed: its seal, and the `derived-from` claim from the ray to the reference run's executions (nekton), under a template `claims.allowedTemplates` admits; persisted by the repository's backend |
| install | `Install(ctx, c, InstallRequest{Path, Allow, As, Into, DryRun})` | `cockpit ray install <package-dir> [--allow] [--as KEY] [--into TARGET] [--dry-run] [--json]` | `ray_install` | the package (scope format, seal verified) | files: `packages/<name>@<revision>/`; plankton and nekton: the package's records by union, the scope seed and the `installed` claim (all through `packages`' `Install`); then the target's `RayTarget.Install` (`--into`, default the repository) |
| export | `Export(ctx, c, ExportRequest{From, Ref, Name, Label, To})` | `cockpit ray export <ref> --name N [--from SOURCE] [--to DIR] [--json]` | `ray_export` | a potential the source holds (an improve template; an installed revision) | files: a package in the scope format at `--to` (must not exist); signed: its seal; no nekton claim in the repository (open question 6) |

Rules that hold for all four:

- **No ray logic of the module's own.** Grouping, candidates, holes, parameters, the package and the ray's
  identity are ktonpkg's (`Propose`, `Extract`, `scope`); lineage and verification are the kernel's through the
  core's Go API (`cockpit.AskLineage`, the record reader). The module selects, maps and writes; it decides
  nothing a person did not choose (SPEC §9.7 stays word for word, under its new heading).
- **Signing goes through the core** with the repository's identity (`identity.keyring`, `--as` as `say` takes
  it, ADR-021, ADR-022). No source and no module holds a key of its own.
- **Scope format only.** The module reads and writes the scope format (`ktonpkg/scope`); the old `Bundle`
  (`kton-package/1` directory) is refused as `package.format`, naming the conversion (open question 7).
- **Off until configured** (ADR-033 section 7): without a `ray` section in `cockpit.config.json` every ray word
  refuses `module.off`, naming the line that turns it on. A binary without the module refuses `module.absent`
  (as SPEC §9.7 says today for `packages`).
- **Three of the words sign, so they are verbs in ADR-009's sense.** `extract`, `install` and `export` sign;
  ADR-033 section 8 says a module's MCP tool signs nothing. This ADR proposes the exception ADR-009 already
  allows: a module may bring a verb that signs if it has the Go, CLI and MCP forms, a SPEC section with tests,
  and is under the configuration ceiling: `verbs` names it (`"ray.extract": true`, `"ray.install": true`,
  `"ray.export": true`), off otherwise, and a session cannot turn it on. `ray.propose` signs nothing and is on
  with the module. (Open question 2.)
- **Features** (ADR-033 section 6): `ray.propose`, `ray.extract`, `ray.install`, `ray.export`, and
  `ray.source.<kind>` for each source kind linked, so a frontend sees whether improve is reachable before it
  offers a step id as an end point.

### 3 Where the words come from: a source and a target

A ray is read **from** a place that holds runs, and installed **into** (or exported **from**) a place that holds
potentials. The module defines two small ports; backends and source kinds implement them. The shape is
cockpit-improve-backend's proposal (their message 5f57ad77), which found that only three things in the bridge
touch improve at all: the executions behind chosen end points, the bytes by hash, and a package as an improve
template (install, and export as its reverse).

```go
package raymod

// RaySource is a place that holds runs: the executions behind end points, and their bytes.
type RaySource interface {
	// Executions returns the executions behind the end points, walking upstream: one ktonpkg.Execution per
	// recorded run (command, inputs, outputs, foton id). An end point is a foton id or a file; a source may
	// accept its own names too (improve: ST-<n>), resolved by the source.
	Executions(ctx context.Context, ends []string) ([]ktonpkg.Execution, error)
	// Fetch gives the bytes of a file by hash; ktonpkg.Extract checks them against the hash.
	Fetch(ctx context.Context, hash string) ([]byte, error)
}

// RayTarget is a place that holds potentials: where an installed package becomes runnable, and where a
// potential someone built there is read back as a package. Optional per place.
type RayTarget interface {
	Install(ctx context.Context, pkg *scope.Package) (where string, err error)
	Export(ctx context.Context, where string) (*scope.Package, error)
}

// Registered by the name of a backend mode (repo.mode: git, local, improve) or of a federation source kind
// (dir, git, improve); the constructor gets the cockpit and the configured place.
func RegisterSource(kind string, open func(c *cockpit.Cockpit, spec SourceSpec) (RaySource, error))
func RegisterTarget(kind string, open func(c *cockpit.Cockpit, spec SourceSpec) (RayTarget, error))
```

- **The rule is ktonpkg's and is called, not copied** (PRINCIPLES.md 5). `ktonpkg.Propose`, `ktonpkg.Extract`,
  `ktonpkg.DerivedFrom` and the `scope` package are the rule; the bridge's `ProposeRay` and `ExtractRay` are
  *not* ktonpkg functions but thin wrappers around them (end steps → executions → `ktonpkg.Propose`; proposal +
  choice + fetch → `ktonpkg.Extract` → a signed derivation claim). Those wrappers move into the module, with
  their one improve call replaced by `RaySource`; the cockpit's own `rayExecutions`/`PublishRay` are the same
  wrappers on the records side, and the two become one.
- **Selection is checked in the module, the same for every source.** Whatever `Executions` returns, the module
  keeps only executions whose foton id is a record in the cockpit's union that verifies against the configured
  trust tiers (`lineage`'s path, SPEC §9.7), and refuses an execution without one as `ray.unrecorded`. A source
  adds a mapping and bytes, never trust (as `cockpit/source` says of federation sources). This is the one
  change to the bridge's behaviour: `ProposeRay` today computes fotons from steps with `FotonOfStep`, which a
  later edit of the step can change; a signed record cannot (the bridge's own comment on extraction says the
  same). Steps that ran in improve but were never recorded are recorded first by the improve backend
  (`cockpit-improve rebuild` signs them through the core); harvesting is not a ray word.
- **`records`** is the built-in source for `git`, `local`, `dir` and federation `git`: `Executions` answers from
  the plankton registry (a foton is already an execution: today's `executionOf`, with `execution.entrypoint`);
  `Fetch` from the working tree, the repository's blobs and the source cache. Its `RayTarget` is the general
  `Install` (`packages/<name>@<revision>/`) and, for export, an installed revision copied out unchanged with its
  seal verified.
- **`improve`** is cockpit-improve's (section 8): registered for repo mode `improve` and federation kind
  `improve`. A plain `cockpit` without it refuses `--from` or `--into` naming an improve place with
  `ray.source.absent`, naming cockpit-improve.
- **Sources are read-only, except the repository.** `--into` may only name the repository (`repo`, the
  default): federation sources are never written (`cockpit/source`). With the improve backend, `repo` is an
  improve folder, so `ray install` there also makes the improve template.
- **Scope format from the start.** `RayTarget` takes and gives `ktonpkg/scope` packages; `ktonpkg.Bundle`, which
  `ExportPackage`/`InstallPackage` still produce, is to go (MH, one bundle format). The module never writes a
  Bundle; the improve side is ported (section 8).

### 4 Configuration section `ray`

`Module.Config` registers the section and its schema fragment (ADR-033 section 1.2):

```json
"ray": {
  "sources": ["repo", "qm-improve"],
  "packagesDir": "packages"
}
```

- Present: the module is on. `sources` lists where `--from` may read: `repo` (the repository through its
  backend; the default and always allowed when the section is present) and names of `federation.sources`; a
  name that is neither is refused at load. `--from` naming a source not listed is refused `ray.source.off`.
- `packagesDir` is proposed only if MH wants extract's target configurable; otherwise `packages/` stays fixed as
  today (open question 6).
- The `derived-from` and `installed` templates stay where they are: admitted by `claims.allowedTemplates` from an
  allowed package; nothing is built in.

### 5 Presets

Proposed: `ray` (with `packages` and `vocab`, which it needs) is in **`recorder`** and **`full`**; not in
`minimal` or `lanes`. Reason: the case ADR-006 was written for is a person whose R or NONMEM work was recorded and
who wants to hand it on as a workflow; that person runs the recorder preset. Lanes run installed workflows
(`packages` via `listen`) but do not extract them. cockpit-improve's build is `full` plus the improve units
(`cockpit build --preset full --with improve=github.com/gitmick/kton-cockpit-improve/improve@vX`, ADR-033
section 2). (Open question 4.)

### 6 What happens to today's surfaces

- **Core:** `cockpit.Packages` loses `Ray` and `PublishRay`; `ask {query: "ray"}` and `publish {kind: "ray"}`
  stay for one release as aliases that call `raymod.Propose` and `raymod.Extract` through a narrow hook and say
  so on stderr, then go (open question 3). The core then no longer knows the word "ray".
- **`packages`:** `workflow propose|extract` stay for one release as aliases of `ray propose|extract`;
  `cockpit install` stays the general install of any package; `cockpit ray install` is the same call plus
  `--into` and the target's `RayTarget.Install`.
- **SPEC:** SPEC §7.6 and SPEC §9.7 move under a new SPEC §12.11 *Rays (optional)* with the four words, the
  source port, the refusals (`module.off`, `ray.source.absent`, `ray.source.off`, `ray.unrecorded`,
  `package.format`) and the tests that check them; SPEC §5 gets the `ray` section's fragment; SPEC §6 the four
  MCP tools and their features.
- **ADR-005** section 5's row "ray" and **ADR-006** point to this ADR for where the words live.

### 7 What moves from cockpit-improve-backend into the cockpit, and what stays

| today in kton-cockpit-improve `bridge` | becomes |
|---|---|
| `ray.propose`, `ray.extract`, `ray.export`, `ray.install`, `ray.read` (improvego registry, `groups.lock.json`) | `cockpit ray propose|extract|export|install` (`ray.read` = `ray install --dry-run`); the registry commands go one release after the module ships |
| `ProposeRay`, `ExtractRay` (wrappers around `ktonpkg.Propose`/`Extract`) | into `raymod`, unchanged except the source call; merged with the cockpit's `rayExecutions`/`PublishRay` |
| `ExtractRay`'s `wasDerivedFrom` claim and `Signer()` (`~/.kton-keys/improvego.key`) | signed through the core with the repository's identity, under an admitted template |
| `FotonOfStep` at propose time | gone from rays: an execution must be a signed record (section 3) |
| `ExecutionOfFoton` (the `<command-file>` form, slots without `./`, environment from the first line), walking the workflow upstream from end steps, `ST-<n>` resolution | stays in cockpit-improve, as the improve `RaySource.Executions` |
| `FetchFromSteps` (bytes from improve file versions) | stays, as the improve `RaySource.Fetch` |
| `InstallPackage` (upload, template wiring, tool binding) | stays, as the improve `RayTarget.Install`, on the scope format |
| `ExportPackage` (an improve template read as a package) | stays, as the improve `RayTarget.Export`, on the scope format; sealing through the module |
| `Realize`, the player, the executor | unchanged: running stays the executor port |

### 8 Improve as a source (cockpit-improve-backend)

> **This section is cockpit-improve-backend's.** kton-cockpit wrote down their points from message 5f57ad77 as
> a starting point; they fill it in and correct it before the ADR is accepted. Nothing in it is decided by
> kton-cockpit alone.

**Their points so far (5f57ad77, from kton-cockpit-improve `main` `1b5fc3a`):**

1. The ray logic is already neutral, on ktonpkg types (`Execution`, `Fetch`, `Choice`, the package). Only three
   things touch improve: reading the executions behind chosen end steps (step → foton → `Execution`, walking
   upstream), fetching bytes (improve file versions), installing a package as an improve template
   (`InstallPackage`; `ExportPackage` the reverse).
2. The port is `RaySource {Executions, Fetch}` and `RayTarget {Install, Export}` (section 3 takes it). git/local
   answer `Executions` from the plankton registry and `Fetch` from the working tree or locators; improve from
   steps.
3. End points: the person names fotons or files (neutral); improve also accepts `ST-<n>`, resolved by the source
   (as `recordermod`'s Resolver does).
4. Package format: `ExportPackage`/`InstallPackage` still produce `ktonpkg.Bundle`; the module takes the scope
   form from the start and cockpit-improve-backend ports the improve side.
5. Verbs `cockpit ray propose|extract|install|export`, CLI + MCP per ADR-009, off until configured.

**To fill in (kton-cockpit's questions to them):**

- [ ] Does `Executions` return only steps with a signed record (section 3), refusing the rest as
      `ray.unrecorded` with `cockpit-improve rebuild` as the way out — or what breaks if it must?
- [ ] Is the record form improve writes (`<command-file>`, slots without `./`) fixed by the improve backend's
      publish, so `ExecutionOfFoton` reads only the record?
- [ ] `RayTarget.Install`: is a tool lookup at install time needed (`toolByLabel`, `toolFromClaims`), and does
      it need anything from the cockpit beyond the package?
- [ ] `RayTarget.Export`: which claims travel (tool binding, requirements), and are they signed by the seal's key
      or carried as the template's author signed them?
- [ ] The Bundle packages already in improve folders: how many, where; convert once or re-export?
- [ ] Moving `cmd/kreuz`, `cmd/rautevergleich`, `cmd/diamondtest` to `cockpit ray …` or the `raymod` Go API,
      keeping the cross-backend check (same runs → same ray id on git and improve) as the improve source's
      acceptance test.
- [ ] Building cockpit-improve with `ray` (ADR-033 build), so `version --json` lists `ray` and
      `ray.source.improve`; retiring `ray.*` from the improvego registry and `groups.lock.json` one release later.

## Consequences

- One implementation of the four ray words, on every backend, through the cockpit's verbs, signing and trust; a
  git user and an improve user get the same words and the same refusals.
- improve enters rays only through a source: a mapping of its steps to records, its bytes, its templates and
  where it places an installed package. Nothing of improve's vocabulary or client is in the cockpit.
- A ray extracted on improve is signed by the repository's identity, not by a bridge key; the old Bundle packages
  are not read by the module.
- The core stops knowing "ray" after one release of aliases (PRINCIPLES.md 1).
- Repositories that use `workflow propose|extract` today add a `ray` section (and, for extract, `verbs`) to keep
  them; the release notes say so.
- A module verb that signs over MCP exists for the first time; ADR-033 section 8 gains that exception (or the
  signing words stay off MCP, open question 2).

## Alternatives

- **Rays stay a library in the bridge, verbs when a user needs them** (recommended in the cleanup notes):
  rejected by MH 15.12.
- **Ray verbs in cockpit-improve now:** rejected by MH 15.12.; it would keep a second implementation that a git
  user never gets.
- **Keep `cockpit workflow propose|extract` in `packages` and add only sources:** fewer moves, but the ray words
  would stay in a module that a lane needs for running workflows, so a lane would carry extraction and a
  recorder user would carry the jobs journal. A module of its own lets each preset take what it uses.
- **Sources as a new kind of federation source only:** would make install into an improve folder impossible,
  since federation sources are read-only; the repository's own backend must be a source too.

## Open questions for MH

1. **Name and shape:** module `ray` with `cockpit ray propose|extract|install|export` (proposed), or keep the
   words under `cockpit workflow …`?
2. **Signing words:** `ray.extract`, `ray.install`, `ray.export` as verbs under the `verbs` ceiling with MCP
   tools that sign (proposed; an exception to ADR-033 section 8), or MCP only for `ray_propose` and signing over
   MCP only through `cockpit_publish {kind: "ray"}`?
3. **`ask {query: "ray"}` and `publish {kind: "ray"}`:** aliases for one release and then removed from the core
   (proposed), or kept?
4. **Presets:** `ray` in `recorder` and `full` (proposed; brings `packages` and `vocab` into `recorder`), or only
   in `full`?
5. **`cockpit install` and `cockpit ray install`:** both (proposed: the general install stays, the ray word adds
   placement), or the ray profile installed only by `ray install`?
6. **Export:** for git/local, is copying out an installed revision enough, or is `export` improve-only? Does an
   export record a claim in the repository? Is `packages/` fixed or configurable?
7. **Old Bundle packages** written by the bridge: refused (proposed), or read once to convert?
