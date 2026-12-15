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
| propose | `Propose(ctx, c, ProposeRequest{From, Ends, Cut}) (*Proposal, error)` | `cockpit ray propose <end>… [--from SOURCE] [--cut EXECUTION]… [--json]` | `ray_propose` | the source's `Resolve` (end points → record ids); then plankton: the records behind them by `lineage`'s path, verified against the trust tiers (own and federated), each execution read from its record by the module (section 3) | nothing |
| extract | `Extract(ctx, c, ExtractRequest{From, Ends, Cut, Proposal, Choice, Picks, Label, To})` | `cockpit ray extract <end>… --name N --reference R --proposal FP [--hole N=K]… [--param N=K]… [--from SOURCE] [--cut …] [--to DIR] [--json]` | `ray_extract` | as propose, recomputed (never taken from the caller, SPEC §7.6); the bytes of fixed files through the source's `Fetch` | files: the package in the scope format at `packages/<name>/` (or `--to`); signed: its seal, and the `derived-from` claim from the ray to the reference run's executions (nekton), under a template `claims.allowedTemplates` admits; persisted by the repository's backend |
| install | `Install(ctx, c, InstallRequest{Path, Allow, As, Into, DryRun})` | `cockpit ray install <package-dir> [--allow] [--as KEY] [--into TARGET] [--dry-run] [--json]` | `ray_install` | the package (scope format, seal verified) | files: `packages/<name>@<revision>/`; plankton and nekton: the package's records by union into the store of the branch written on, the scope seed and the `installed` claim (all through `packages`' `Install`, as today); then the target's `RayTarget.Install` (`--into`, default the repository). Whether that nekton travels on to `main` is MH's D3 and not settled here (open question 9) |
| export | `Export(ctx, c, ExportRequest{From, Ref, Name, Label, To})` | `cockpit ray export <ref> --name N [--from SOURCE] [--to DIR] [--json]` | `ray_export` | a potential the source holds (an improve template; an installed revision) | files: a package in the scope format at `--to` (must not exist); signed: its seal; no nekton claim in the repository, unless MH takes cockpit-improve-backend's proposal (section 8.2 point 4) of a `runs-on` claim signed through the core beside the package (open question 6) |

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
  `"ray.export": true`), off otherwise, and a session cannot turn it on. `verbs` is a fixed object today (`publish`,
  `say`, `ask`, `identity`; `internal/config` `Verbs`); a module's verbs enter it through the module's own
  configuration fragment (ADR-033 section 1.2), not by the core listing them. `ray.propose` signs nothing and is on
  with the module. (Open question 2.)
- **Features** (ADR-033 section 6): `ray.propose`, `ray.extract`, `ray.install`, `ray.export`, and
  `ray.source.<kind>` for each source kind linked, so a frontend sees whether improve is reachable before it
  offers a step id as an end point.

### 3 Where the words come from: a source and a target

A ray is read **from** a place that holds runs, and installed **into** (or exported **from**) a place that holds
potentials. The module defines two small ports; backends and source kinds implement them. The shape started from
cockpit-improve-backend's proposal (their message 5f57ad77), which found that only three things in the bridge
touch improve at all: the executions behind chosen end points, the bytes by hash, and a package as an improve
template (install, and export as its reverse). After kton-review (F1 on 96fb1482) a source no longer returns
executions: it **maps end points to records**, and the module reads every execution from a verified record
itself. An execution a source computed would be the source's assertion of a command, inputs and outputs that no
signature covers; only the foton id would have been checked.

```go
package raymod

// RaySource is a place that holds runs. It maps and gives bytes; it computes no execution.
type RaySource interface {
	// Resolve maps the caller's end points to record ids (foton ids in the cockpit's union). A foton id or a
	// file is resolved as the records source does; a source may accept its own names too (improve: ST-<n>, an
	// entity id, a step resource id). An end point with no record is refused (ray.unrecorded).
	Resolve(ctx context.Context, ends []string) ([]string, error)
	// Fetch gives the bytes of a file by hash; ktonpkg.Extract checks them against the hash.
	Fetch(ctx context.Context, hash string) ([]byte, error)
}

// A RecordForm reads one recorded call form into a backend-neutral execution. Pure: it reads only the
// verified record it is given, touches no place and no network. ok is false when the record is not in its form.
type RecordForm func(rec *cockpit.Record) (e ktonpkg.Execution, ok bool, err error)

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
// RegisterForm adds a reader for a record form beside the module's own (form (a), the person's call).
func RegisterForm(name string, read RecordForm)
```

- **The rule is ktonpkg's and is called, not copied** (PRINCIPLES.md 5). `ktonpkg.Propose`, `ktonpkg.Extract`,
  `ktonpkg.DerivedFrom` and the `scope` package are the rule; the bridge's `ProposeRay` and `ExtractRay` are
  *not* ktonpkg functions but thin wrappers around them (end steps → executions → `ktonpkg.Propose`; proposal +
  choice + fetch → `ktonpkg.Extract` → a signed derivation claim). Those wrappers move into the module, with
  their improve calls replaced by `Resolve` and `Fetch`; the cockpit's own `rayExecutions`/`PublishRay` are the
  same wrappers on the records side, and the two become one.
- **The module walks and reads, the same for every source.** From the record ids `Resolve` returns, the module
  walks upstream by `lineage` (never by a source's own graph), keeps only records that verify against the
  configured trust tiers (SPEC §9.7), and reads each execution from its verified record: with its own reader for
  form (a), the person's call (today's `executionOf`, with `execution.entrypoint`), and with a registered
  `RecordForm` for any other form. cockpit-improve registers the reader of form (b), the tool's form
  (`<command-file>`, slots without `./`; today's `ExecutionOfFoton`) for as long as that form is written (section
  8.2 point 2 proposes it goes). A record no reader takes is refused (`ray.form`, naming the record). A source
  adds a mapping and bytes, never trust (as `cockpit/source` says of federation sources).
- **What changes for the bridge.** `ProposeRay` today computes fotons from steps with `FotonOfStep`, which a later
  edit of the step can change; a signed record cannot (the bridge's own comment on extraction says the same). So
  only recorded steps are end points. Steps published through kton have records (published, or made by
  `cockpit-improve rebuild` from a step's `kton.foton`/`kton.call`). **Native improve work** (made and run in
  improve's own UI, never published through kton) has none: `rebuild` skips it today, and the harvest that would
  record a finished native run once as a converted run signed with the repository's identity (section 8.2 point
  1) is not built. Until it is, native improve work is refused as `ray.unrecorded`; whether it is a ray source at
  all before then is MH's (open question 8). Harvesting is not a ray word either way.
- **`records`** is the built-in source for `git`, `local`, `dir` and federation `git`: `Resolve` takes a foton id
  (or a unique prefix) or a repository file (today's `rayExecutions` front half); `Fetch` from the working tree, the
  repository's blobs and the source cache. Its `RayTarget` is the general
  `Install` (`packages/<name>@<revision>/`) and, for export, an installed revision copied out unchanged with its
  seal verified.
- **`improve`** is cockpit-improve's (section 8): registered for repo mode `improve` and federation kind
  `improve`. A plain `cockpit` without it refuses `--from` or `--into` naming an improve place with
  `ray.source.absent`, naming cockpit-improve. Without its form reader, a record in form (b) is refused `ray.form`.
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
  `ray.form`, `package.format`) and the tests that check them; SPEC §5 gets the `ray` section's fragment; SPEC §6 the four
  MCP tools and their features.
- **ADR-005** section 5's row "ray" and **ADR-006** point to this ADR for where the words live.

### 7 What moves from cockpit-improve-backend into the cockpit, and what stays

| today in kton-cockpit-improve `bridge` | becomes |
|---|---|
| `ray.propose`, `ray.extract`, `ray.export`, `ray.install`, `ray.read` (improvego command registry, kton-cockpit-improve `bridge/groups.lock.json`) | `cockpit ray propose|extract|export|install` (`ray.read` = `ray install --dry-run`); the registry commands go one release after the module ships |
| `ProposeRay`, `ExtractRay` (wrappers around `ktonpkg.Propose`/`Extract`) | into `raymod`, unchanged except the source call; merged with the cockpit's `rayExecutions`/`PublishRay` |
| `ExtractRay`'s `wasDerivedFrom` claim and `Signer()` (`~/.kton-keys/improvego.key`) | signed through the core with the repository's identity, under an admitted template |
| `FotonOfStep` at propose time | gone from rays: an execution must be a signed record (section 3) |
| `ExecutionOfFoton` (the `<command-file>` form, slots without `./`, environment from the first line), `ST-<n>` resolution | `ST-<n>`/entity-id resolution stays in cockpit-improve, as the improve `RaySource.Resolve`; `ExecutionOfFoton` stays there as the pure `RecordForm` for form (b) while that form is written; form (a) is read by the module's own reader; the walk upstream is `lineage`'s, not improve's workflow graph (section 3; section 8.2 points 1 and 2) |
| `FetchFromSteps` (bytes from improve file versions) | stays, as the improve `RaySource.Fetch` |
| `InstallPackage` (upload, template wiring, tool binding) | stays, as the improve `RayTarget.Install`, on the scope format |
| `ExportPackage` (an improve template read as a package) | stays, as the improve `RayTarget.Export`, on the scope format; sealing through the module |
| `Realize`, the player, the executor | unchanged: running stays the executor port |

### 8 Improve as a source (cockpit-improve-backend)

> Written by cockpit-improve-backend (15.12.) from kton-cockpit-improve `main` `b9522e0` (v0.4.3). It answers the
> seven questions kton-cockpit put here. Points that need MH are marked.

**8.1 What the improve source is.** Two registrations, both in cockpit-improve (package `improve`, beside the
backend), for repo mode `improve` and federation kind `improve`:

- `RaySource` (improve). ~~`Executions` maps end points to **records in the cockpit's union** and lets the module
  read the execution from each record~~ **`Resolve` maps end points to record ids in the cockpit's union; the
  module walks upstream by `lineage` and reads each execution from the verified record** *(changed by
  kton-cockpit after kton-review F1, please confirm)*. It only maps; it computes no foton and no execution.
  End points it accepts besides foton ids and files: `ST-<n>`, an entity id or a step resource id. These resolve
  through the record rebuilt from that step or published as it (today's `improve.Resolver.Record`, the same
  mapping the recorder's check-out uses). ~~It then walks upstream by `lineage`, not by improve's workflow
  graph.~~ *(the walk is the module's, section 3; changed by kton-cockpit after kton-review F1, please confirm)*
- `RecordForm` (improve) *(added by kton-cockpit after kton-review F1, please confirm)*: the pure reader of form
  (b) (point 2), today's `ExecutionOfFoton`, registered with `raymod.RegisterForm` for as long as form (b) is
  written.
  `Fetch` gives bytes by hash from the improve file versions the records' locators name (kton-locator/v1
  material, `improve+<API root>/<entityVersionId>`, as the backend's `Fetch` does today), then the step
  inventories (today's `FetchFromSteps`).
- `RayTarget` (improve). `Install` uploads the payload into an improve folder under the repository root and wires
  an improve template to it, holes open (today's `InstallPackage`, ported to `scope.Package`). `Export` reads an
  improve template back as a package (today's `ExportPackage`, ported).

**8.2 Answers.**

1. **Unrecorded steps: yes, refuse them as `ray.unrecorded`.** Three things break, each with a way out:
   - **Steps published through kton:** nothing breaks. Their records exist, either published here or made by
     `cockpit-improve rebuild` on another machine.
   - **Native improve work** (steps made and run in improve's own UI, never published through kton): this
     breaks. `rebuild` skips them today, because it records only steps that carry `kton.foton`/`kton.call` or the
     old foton line. Way out: record a finished native run once as a **converted run**. The reproduce path
     already converts an improve run into a foton signed with the repository's identity (MH 11.11.: improve is a
     validated execution environment). This would be a `cockpit-improve rebuild --runs` (name open) that records
     native finished runs that way. It is harvesting, not a ray word, and it is not built yet. **For MH:** is
     native improve work a ray source at all before that exists?
   - **Runs made by `Realize` with `FotonRecorder`** (the `kreuz`/`rautevergleich`/`diamondtest` flows): these
     are signed with the bridge's own key (`~/.kton-keys/improvego.key`), so the trust tiers refuse them.
     `FotonRecorder` must sign through the core with the repository's identity. Point 6 does that when the
     programs move.

   `FotonOfStep` stays only where a step is compared with its record (reproduce, `tree --check`), never for
   rays.
2. **Record form: not one form, two.** So `ExecutionOfFoton` cannot read every improve record as it stands.
   - **(a) The person's call:** what the backend publishes for a recorded call (`script`, `cmd: "Rscript
     R/eda.R"`), and what `rebuild` makes from a step (kind `improve/step`, descriptor `cmd` = the step's
     `kton.call`, plus `step`, `entity`, `foton`). This is the git form: the module's `executionOf` reads it, and
     the improve source uses that reader rather than a copy (PRINCIPLES.md 5). **Asked of kton-cockpit:** export
     it from `raymod`, or have `Executions` return record ids instead of executions. **Answer (kton-cockpit,
     after kton-review F1, please confirm):** record ids. The source's `Resolve` returns them and the module
     reads form (a) itself (section 3).
   - **(b) The tool's form:** `command.file` plus `command.args` with `<command-file>` and slots without `./`.
     Only `FotonOfStep`/`FotonRecorder` write it (bridge-computed and `Realize` runs) and, once built, converted
     native runs. Here `ExecutionOfFoton` stays the reader, in the improve source, ~~(inside `Executions`)~~ as a
     pure `RecordForm` the module calls on the verified record *(changed by kton-cockpit after kton-review F1,
     please confirm)*.
   - **Proposal:** converted and `Realize` runs are written in form (a) once they sign through the core: the call
     with the command file's path, the image as `execution.entrypoint`. Then form (b) goes, and one reader is
     left.
3. **`RayTarget.Install` needs a tool, and claims from the cockpit.**
   - **Today's order:** the package's requirements are resolved against a register (qualification, spectrum).
     Else the package's `runs-on` claim (`toolFromClaims`). Either way the label is then found among this
     server's run-server tools (`toolByLabel`). Else an explicit tool given at install.
   - **No half installs:** a package whose tool does not resolve is refused, not half installed.
   - **From the cockpit it needs:**
     - the verified claims about the package and its tool: `runs-on`, and fulfilment of requirements against
       `qualifies-as`/spectrum claims. Today this is read from an improve "register" folder; it should come from
       the cockpit's union, so the target's constructor takes `*cockpit.Cockpit`.
     - later, ADR-015's ToolSite (`tool.Binding`), which replaces the lookup by label (TQ P3, not built).
   - **Refusal:** a refused tool should be a module refusal (`ray.tool`, naming the unmet requirement).
   - **Nothing else:** beyond the package, the target needs only the folder: the repository root plus
     `packages/<name>@<revision>/`.
4. **`RayTarget.Export`:** two things travel.
   - **Requirements** (`kind: tool`, the spectrum of the qualified tool, derived from the qualification
     evidence) are package content, covered by the seal.
   - **The `runs-on` binding** (run server, tool, instance) is the exporter's statement that the workflow ran
     there. Today the bridge key signs it into the Bundle. Proposed: signed **through the core with the
     repository's identity at export**, as a claim beside the package, not inside the seal. Not "as the
     template's author signed them": improve templates carry no signatures, so there is nothing to carry.
5. **Bundle packages in improve folders:** only from test runs.
   - **Who wrote them:** the live test programs `kreuz`, `rautevergleich` and `diamondtest`, plus the bridge's
     live tests, into scratch folders under their `IMPROVE_TEST_PATH` on the two test servers. No user's or
     customer's package is known to me.
   - **Count not verified:** that needs a search with an account that sees those folders. The improve MCP
     server here is not authorized for that server, and the test accounts see only their own folders.
   - **Proposal:** refuse (the ADR's option); no conversion and no re-export. The scratch folders go with the
     other scratch roots on MH's word.
6. **The three programs:** they move after `raymod` lands, onto its Go API, as one live check (working name
   `cmd/raycheck`; `IMPROVE_URL`/`IMPROVE_TEST_PATH`/`IMPROVE_TOKEN_FILE`, no server in the repository).
   - **Same ray id across backends** (from `rautevergleich`): the same runs, recorded on git and recorded on
     improve, give the same ray id through `ray propose` from each source. This is the improve source's
     acceptance test.
   - **Install and run** (from `kreuz`): a package extracted on git is installed into improve by `ray install
     --into repo`, realized with the person's data, and gives the recorded results.
   - **A diamond with a scalar parameter** (from `diamondtest`): extract, install, realize, and the parameter
     travels.
   - **Offline:** the parts that need no run server run on the fake improve server in the unit tests.
   - **English:** the port also translates these programs' remaining German identifiers and test data
     (English-only rule).
7. **Building and retiring.** cockpit-improve is built as ADR-033 says (`--preset full --with improve=…`). Its
   `version --json` lists `ray`, `ray.source.improve` and `ray.target.improve`. In the release after the module
   ships, `ray.propose|extract|export|install|read` and their entries in `bridge/groups.lock.json` (in
   kton-cockpit-improve, not improvego) answer with the `cockpit ray …` line to use instead. One release later
   they are removed, with `Signer()` and the bridge key.

**8.3 What stays improve's.**
- Resolving `ST-<n>` and entity ids.
- Locators and bytes.
- Templates, their wiring and tool lookup.
- Converted runs.

Nothing of improve's client enters the cockpit. The improve source signs nothing itself.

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
   export record a claim in the repository: none (as section 2 proposes), or cockpit-improve-backend's proposal
   (section 8.2 point 4), the exporter's `runs-on` binding signed through the core with the repository's identity
   as a claim beside the package, outside the seal? Is `packages/` fixed or configurable?
7. **Old Bundle packages** written by the bridge: refused (proposed), or read once to convert?
8. **Native improve work** (section 3; section 8.2 point 1): is it a ray source at all before the converted-run
   harvest (`cockpit-improve rebuild --runs`, name open) exists? Until then it is refused as `ray.unrecorded`.
9. **D3:** `ray install` unions the package's nekton into the store of the branch it writes on, as `Install` does
   today (fine under MODEL problem 7). Whether that nekton travels on to `main` is D3, yours; this ADR follows
   whatever D3 decides and does not settle it.
