---
title: "Modules chosen at build time: a catalog, presets, one generator, preset builds released"
type: "decision"
project: "kton-cockpit"
date: 2026-12-15
status: "accepted"
tags: [architecture, modules, build, release, recorder]
---

# ADR-033: Modules chosen at build time, presets

## Status

Accepted by MH 2026-12-15 with the recommended answers (kton-coordination c9bcdac2): the recorder Go module is
tagged `recorder/vX.Y.Z` with each release; today's unqualified asset is `full` for one release, then dropped;
`github`, `host`, `anchor`, `material`, `tool`, `push` and `build` are only in `full`; the core is git + local +
container; an unknown configuration key is refused by `doctor` and warned about elsewhere, not refused at load.
cockpit-runtime's points, decided by MH the same day: A, the recorder's long-running part runs in the one cockpit
server (7843eaae, a); B, the cockpit runs under tool names for kton-call (72c72b96, a: a preset lists its tool
names, the release and installs make the links, `version --json` lists them); C, recording only in repositories
that configure it (d3844c08, b). Proposed 2026-12-15. Ordered by MH (15.12., kton-coordination 37e76522), whose decision this ADR carries out and
does not reopen:

1. One program, always called `cockpit`. Every capability beyond reading and writing plankton and nekton is a
   module: a Go package, not imported by the core, that registers itself when imported (as `cockpit/defaults` and
   the recorder import do today).
2. Modules are chosen at build time, like a kernel config: a build configuration lists the modules and a build
   step generates `main` with exactly those imports (the Caddy/xcaddy pattern, e.g.
   `cockpit build --with recorder,session,listen`). Ready-made combinations are released as binaries. What a build
   holds is shown by `cockpit version --json` features, which clients check.
3. A module that is built in stays off until a repository configures it (as listen and index under ADR-026).
4. No plugin system, no module protocol; the only external program stays cockpit-improve. R via libcockpit
   (ADR-005) and any WASM build are builds with their own module list, one process.
5. ktonwatch becomes part of the recorder module (no second hub); the recorder build as a second program goes;
   the recorder's MCP tools register on the cockpit's one MCP door, the second token goes.
6. Reproduce has one path, `cockpit recorder reproduce`.

Amended the same day by MH (15.12., kton-coordination 000d887b; findings in kton-coordination's
`CLEANUP-2026-12-15.md`): the lanes parts live inside the recorder today (the session module in
`recorder/sessionmod`, the workgroup package in `recorder/workgroup` (removed 18.12., #892; revision 4 lives on as `packages/workgroup`), the `session.wake` action registered only in
the recorder build, `recorder/install.sh` (since removed MH 18.12., #877) installing the old workgroup VSIX), so whoever wants lanes gets the
recorder and the other way round. MH's decision: the modules are core, recorder, session, listen and index; the
released presets are minimal, recorder, lanes and full; packages are not modules and move into one folder of their
own. A recorder user never gets lanes parts; a lane never carries the recorder. Sections 1, 2, 4, 5 and 11 carry it.

MH's cleanup decisions of the same day (kton-coordination a39e7f76) settle two more points here: each module owns
its configuration section and schema fragment, and an unknown or absent section is refused (decision 6, section
1.2, no longer proposed); the recorder's observations stay recorder files, not a graph of the index (decision 7,
section 9.1, amending ADR-012).

The same PR corrects the enforcement line of PRINCIPLES.md that kton-coordination wrote on 01.12. ("not built
into the default binary path"), on this decision of MH; MH's own wording there is unchanged.

## Context

Today the module door exists (`cockpit/module`: `Register`, `Commands`, `Words`, `Methods`, `Events`, `Actions`,
`Corpus`, `Features` from #617, `ReservedFeatures`), and further ports take registrations of the same kind
(`backend.Register`, `executor.Register`, `recordhook.Register`, `vocab.Register`). What a binary holds is decided
by hand-written `main` packages:

| main | imports | shipped |
|---|---|---|
| `cmd/cockpit` | `cockpit/defaults` (git, github, local, container, host, anchor, material, packages, workflow, index, listen, push) + `cockpit/tool` | `cockpit-<os>-<arch>` for 5 platforms, release.yml |
| `recorder/cmd/cockpit` ("the session build") | the same + `recorder/recordermod` + `recorder/sessionmod` | built by `recorder/install.sh` (since removed MH 18.12., #877); `cockpit-session` on ai1 |
| `recorder/cmd/ktonwatch` | `cockpit/defaults`, its own HTTP server (`/api/*`, `/web/`, `/v1/watch`, `/mcp` with a token) | built by `go build ./cmd/ktonwatch` in `recorder/` |
| `recorder/cmd/kton-call` | its own program (kton-repro, listed here at first, is retired: #807) | `recorder/install.sh` (since removed MH 18.12., #877: `go build ./cmd/kton-call`) |

release.yml attaches the five `cockpit` binaries, two VSIX (workbench, recorder) and `SHA256SUMS`. A frontend
already checks `version --json`'s `features` (core words first, then the modules', SPEC §6). A repository already
turns modules on: by their own configuration section (`listen.rules`, `index.kind`, `anchor.enabled`,
`material.attach`, `execution.executor`) or by `claims.allowedModules` (words, ADR-015; actions, ADR-026 A1;
corpus, ADR-032). A configuration that names a module the binary does not link is refused `module.absent`.

What is missing: one place that says which modules exist and which combinations are built; a step that builds any
combination without a hand-written `main`; a build that says what it holds; and the recorder as a module of the
one program instead of a second program next to it.

## Decision

### 1 Module identity: one name

A **unit** is a Go package that registers itself from `init` on one of the core's ports. Its **name** is the one
word everything uses: the `--with` word, the catalog key, the name in `claims.allowedModules`, the name in
`version --json`'s `modules`. Where the unit registers a `module.Module`, the name MUST equal `Module.Name`; a unit
that registers only on another port (a backend, an executor, a record hook, a vocabulary provider) takes its name
from the catalog. Feature words stay as SPEC §6 and #617 define them; a new module's words start with its name
(`recorder.story`, `session.open`); the words listed today are kept unchanged.

**The modules** (MH, 15.12.). For each: what it is, its folder, its configuration section and its SPEC section.
Each module owns its configuration section and schema fragment (section 1.2, decided by MH 15.12.); the section
names below are as listed in the proposal.

| module | what it is | folder (today → target) | configuration section | SPEC |
|---|---|---|---|---|
| core | reading and writing plankton and nekton, the verbs, the git backend; proposed with it: the `local` backend and the `container` executor publish runs a command in (ADR-003) | `cockpit/`, `cockpit/backend/git`, `cockpit/backend/local`, `cockpit/executor/container` (unchanged) | the core's own: `repo`, `persist`, `claims`, `execution`, `verbs`, … | SPEC §5 to SPEC §9, SPEC §12.1 to SPEC §12.3, SPEC §12.5, SPEC §12.8 |
| `recorder` | trace → observations → story feed, reproduce, ktonwatch folded in, the recorder's MCP tools; the kton-recorder extension belongs to it | `recorder/` (`recordermod`, `watch`, `ktonmcp`, `v1`, `shim`, `r`, `python`, `positron`), without `sessionmod` and `workgroup` | `recorder` (today: `recorder` in `claims.allowedModules`) | new SPEC §12.10 *The recorder (optional)* |
| `session` | the session module, the `session.wake` action, the session serve methods; used by lanes and anyone running sessions | `recorder/sessionmod` → `cockpit/sessionmod` (it imports nothing of the recorder) | `session` (today: `session` in `claims.allowedModules`); a machine's sessions stay in the instance's own `config.json` | new SPEC §12.9 *Sessions (optional)*, after acceptance (cockpit-runtime with kton-cockpit) |
| `listen` | the listener (ADR-026), as today | `cockpit/listenmod` | `listen` (as today) | SPEC §12.7 |
| `index` | the derived index and SPARQL over it (ADR-012), as today | `cockpit/indexmod` | `index` (as today) | SPEC §12.4, SPEC §12.6 |

The other units `cockpit/defaults` links today are modules in the same sense, each under its catalog name, and are
held to the same rules; MH's decision names no preset for them beyond `full` (open question 2):

| name | package | registers on | turned on by (today) |
|---|---|---|---|
| `github` | `cockpit/backend/github` | the git backend's hosts | a GitHub remote |
| `host` | `cockpit/executor/host` | executor | `execution.executor` |
| `anchor`, `material` | `cockpit/anchormod`, `cockpit/materialmod` | record hooks | `anchor.enabled`, `material.attach` |
| `vocab` | `cockpit/packagesmod` (the installed packages' templates) | vocabulary provider | `claims.allowedPackages` |
| `packages` | `cockpit/workflowmod` (registers `module.Module{Name: "packages"}`): workflows, rays, the jobs journal | module | installed workflows |
| `tool`, `push` | `cockpit/tool`, `cockpit/pushmod` | module | tool packages; `claims.allowedModules` |
| `build` | `cockpit/buildmod` (new, section 3) | module | nothing (it touches no repository) |
| `mainline` | `cockpit/mainlinemod` (ADR-034): every record to the plankton branch as it is created | module | `persist.records` (off until configured) |
| `asif` | `cockpit/asif` + the command `cockpit asif` (today `cockpit/cli/asifcmd.go`; renamed from `toolshim`/`shim` by #667) | module | `shims` (as today) |
| `ray` | backend-neutral rays (cleanup decision 9), ADR-036 (accepted 15.12.); needs `packages` and `vocab` | module | `ray` (ADR-036) |

**The tool shim is a unit of its own, `asif`.** Today `cockpit/cli` imports `cockpit/asif` (`asifcmd.go`), which
imports `cockpit/toolcall`, so every binary carries the shim dispatcher and the tool-call key and content store.
When this ADR is built, `asifcmd.go` moves into the `asif` module and `cli` stops importing it. `cockpit/toolcall`
registers nothing: it is a library the units that need it import (`asif`, `recorder`), so it is in a build exactly
when one of them is. `asif` answers a tool call from a record of the same call or runs it in the tool's pinned
image and records it (ADR-014); it is in the `recorder` and `full` presets, beside the recorder that records tool
calls through the same key and store. Sessions do not use it, so `lanes` does not hold it. The stand-in program a
calling environment runs under a tool's name (`cmd/cockpit-shim`, like the recorder's `kton-call`) goes with
cockpit-runtime's point B (open question 3).

**Rays** become a backend-neutral cockpit module (cleanup decision 9). ADR-036 defines it; MH accepted it on
15.12. with its presets (kton-coordination be118019): catalog name `ray`, in `recorder` and `full`.

`listen` needs `vocab` (a rule's template comes from a package, ADR-026 section 2) and `packages` (a rule runs an
installed workflow); the catalog says so in `needs`, so a build with `listen` gets both.

#### 1.2 Each module owns its configuration section (MH 15.12., cleanup decision 6)

`module.Module` gains `Config` (the section's name and its JSON schema fragment); the backend and executor ports take
the same. The core's schema holds only the core's sections; `cockpit.config.schema.json` for a build is the core's
plus the fragments of the modules in it (`cockpit config schema` prints it). `listen` and `index` move out of
`internal/config` into their modules' fragments without a change to what a repository writes.

Loading the configuration refuses neither of the two cases below: a cockpit without a module still reads and
writes records in a repository whose configuration has that module's section (principle 6; `minimal`'s purpose).

- **A section of a module that is not in this build** (a section the catalog names for a unit the binary does not
  link) is refused **at use, as today** (`cockpit/indexport.go` for the index, the record hooks for anchor and
  material, `cockpit/refusal.go`): the module's own commands, serve methods, actions and hooks, and every core path
  that needs the module, refuse **`module.absent`**, reason "module X is not in this build", followed by the released
  presets that hold X and `cockpit build --with X`. The core's verbs that do not need X run. `doctor` lists the
  section as absent with the same text. The binary knows the catalog's section names (the catalog is embedded,
  section 2), so it can tell such a section from a typo.
- **An unknown key** (a top-level key that neither the core nor any unit of the catalog declares, a typo) is
  refused by `doctor`, which names the key and the nearest known section (decision 6: typos are refused); the verbs
  and every other command warn once on stderr with the same text and run. A warning, never a refusal there (MH
  02.12.): an older cockpit would otherwise refuse a whole repository once its configuration gains a newer module's
  section. Whether unknown keys should be refused at load too is open question 4. Today such a key is ignored.

Inside a section, its fragment's schema applies as the core's does today.

#### 1.3 Packages are not modules

kton packages (templates, queries, workflows; admitted by `claims.allowedPackages`) are not modules and are not
chosen at build time. `threads`, `decisions`, `lane`, `workgroup` (then `recorder/workgroup/package/workgroup@2–4`; revision 4 is `packages/workgroup`, the folder removed 18.12., #892)
and `listen@1` (formerly `examples/13-listen/listen@1`, in `packages/listen@1` since 16.12.) move into one folder of their own at the repository's root,
`packages/<name>@<revision>/`; examples refer to them there. The move is cockpit-runtime's plan.

#### 1.4 What a module may import (comms' lanes check, kton-coordination 605dd037)

A module may import: the cockpit's Go API (`cockpit`, `cockpit/module`, `cockpit/backend`, `cockpit/source`); the
units it names under `needs` in the catalog (listen imports `workflowmod`, so listen needs packages); stateless
helpers under `internal/` that decide nothing about trust (argument parsing, terminal safety, config types); and the
kernel libraries (`kton.dev/plankton`, `kton.dev/nekton`, `kton.dev/kton`, `ktonpkg`) for pure functions on
values it already holds: decoding, hashing, the package format (listen calls `ktonpkg.IsDirSlot`, which is that).
It does not use a kernel library to open a store, verify a record or decide trust on its own: reading records goes
through the cockpit's Go API, which applies the configuration's trust tiers (PRINCIPLES 4-5).

Three places break the rule today, and move behind the cockpit's Go API when this ADR is built (the step that
adds the catalog): `indexmod`'s reproduce decides itself whether a record verifies before it signs a reproduction
(`core.VerifiedSignerKeyID` with `binaries.TrustKeys`, reproduce.go:186) and becomes a call to the cockpit's
verification; `indexmod` opens the blob store with `blobstore.Open` (queryrun.go:195, reproduce.go:206, :247) and
`workflowmod`'s install opens package scopes with `ktonpkg/scope.Open` (install.go:107, :152, :173), both of which
become cockpit API calls (a blob store and a package-scope reader the core hands out). The test that lists each
module's imports against this rule comes with that step and names these three as moving until they have moved.

### 2 The build configuration: a catalog in the repository, flags or a file per build

**The catalog** is one checked-in file, `cockpit/buildgen/catalog.json`, embedded into the generator. It lists
every unit (name → import path, the Go module that holds it, the units it needs) and the presets (name → units):

```json
{
  "units": {
    "git":      {"path": "github.com/kton-protocol/kton-cockpit/cockpit/backend/git"},
    "recorder": {"path": "github.com/kton-protocol/kton-cockpit/recorder/recordermod",
                 "module": "github.com/kton-protocol/kton-cockpit/recorder"},
    "listen":   {"path": "github.com/kton-protocol/kton-cockpit/cockpit/listenmod", "needs": ["vocab", "packages"]}
  },
  "presets": {
    "minimal":  ["git", "local", "container"],
    "recorder": ["minimal", "recorder", "asif"],
    "lanes":    ["minimal", "session", "listen", "index"],
    "full":     ["*"]
  }
}
```

A preset may name another preset; it expands to that preset's units. A test keeps the catalog true: every unit's
package exists and registers under its name, `needs` close, and no unit is listed twice.

**A build** is a preset plus changes. Both forms say the same:

- flags: `cockpit build [--preset P] [--with a,b] [--without c] [-o FILE] [--version V] [--from DIR] [--goos/--goarch]`;
  `--with name=import/path@version` adds a unit that is not in the catalog (a module in another Go module);
- a file, `cockpit build --file team.build.json`, for a combination a team checks in:
  `{"preset": "lanes", "with": ["push"], "without": ["index"], "extra": [{"name": "qm", "path": "example.org/qm/cockpitmod", "version": "v1.2.0"}]}`;
  flags given with `--file` apply after it.

The preset defaults to `minimal`, so a build names what it adds, as a kernel config does. A unit's `needs` are
added and printed (`adding vocab, packages: listen needs them`). `"*"` means every unit in the catalog.
An unknown name is refused before anything is written (`build.unknown`, naming the catalog's names).

### 3 The generator, and what `cockpit build` does

One Go package, `cockpit/buildgen` (Go first, PRINCIPLES.md 3), with two thin callers:

- **`cockpit build …`**, the operator command of the module `build` (`cockpit/buildmod`; a capability beyond
  reading and writing plankton and nekton, so a module itself, in the `full` preset; from any other build, the
  same is `go run ./cmd/buildgen`);
- **`go run ./cmd/buildgen …`**, the same flags, for CI, release.yml and anyone with a checkout and no cockpit
  binary yet (bootstrap).

`cockpit build` needs a Go toolchain (the version in the cockpit's `go.mod` or newer) and, unless `--from` points at
a checkout whose modules are in the module cache, the module proxy. Without `go` on `PATH` it refuses `build.nogo`,
naming the Go version needed and the released preset binaries as the way without a toolchain. Exactly, it:

1. resolves the unit list (section 2) and prints it;
2. makes a temporary directory and writes `main.go`: `package main`, the import of `cockpit/cli` and
   `kton.dev/plankton/keys`, one blank import per unit in catalog order, and the `main` every binary has today
   (`keys.TakeEnvPassphrase(); cli.Main()`);
3. writes `go.mod` there: `require github.com/kton-protocol/kton-cockpit <V>` and, for each further Go module a
   unit lives in, `require <module> <V or the unit's version>`; with `--from DIR`, a `replace` of each such module to
   its directory in that checkout (the cockpit's root, `DIR/recorder`); then `go mod tidy`;
4. runs `go build -trimpath -ldflags "-X …/cockpit/cli.Version=<V> -X …/cockpit/cli.BuildPreset=<P> -X
   …/cockpit/cli.BuildModules=<a,b,…> -X …/cockpit/cli.BuildRevision=<rev>" -o FILE` (`CGO_ENABLED=0`, `GOOS`/`GOARCH`
   from the flags). `<V>` defaults to the running cockpit's own version, so `cockpit build --preset lanes` builds
   the same cockpit version with the lanes' modules; `<rev>` is the checkout's commit with `--from` (a build outside the
   checkout gets no vcs stamp of it otherwise), with `+dirty` when the checkout is modified;
5. runs `FILE version --json` and checks that it lists exactly the units asked for and that every unit with a
   `module.Module` is registered; on a mismatch it deletes `FILE` and refuses `build.check`;
6. removes the temporary directory (kept with `--keep`, for a person who wants to see it).

**The presets' mains are generated and checked in**, not built through a temporary directory: `go generate` (one
`//go:generate go run ./cmd/buildgen gen` line) writes each preset's main in the Go module that can import all of
its units: `cmd/cockpit/main.go` for `minimal` and `presets/lanes/cockpit/main.go` in the root module (the session
module moves there, section 1), `recorder/presets/<preset>/cockpit/main.go` for `recorder` and `full`. The path ends in `cockpit`, so
`go install …/presets/lanes/cockpit@vX` installs a program called `cockpit` (MH 1). A test fails when a checked-in
main differs from what the catalog generates. Checked in, they build with vcs stamping, offline, and with plain
`go build` in release.yml; `go install …/cmd/cockpit@vX` installs the `minimal` cockpit (today it installs what
`cockpit/defaults` and `tool` hold; folding the recorder into the root Go module, open question 1, would let
`cmd/cockpit` be `full` instead).

**Another Go module.** The recorder lives in this repository as its own Go module (`recorder/go.mod`, which
requires the cockpit at a placeholder version and replaces it with `../`). A dependency's `replace` does not apply
in the generated build, so the generator always pins the cockpit itself and, from a release on, the recorder is
tagged `recorder/vX.Y.Z` on the same commit as `vX.Y.Z`; the generated `go.mod` requires both at the same version.
A unit from elsewhere (`--with name=path@version`) is required at its version and is the builder's choice; the
generator checks only that it registers under its name (step 5).

### 4 Presets, and which are released

The released presets (MH, 15.12.):

| preset | modules | released |
|---|---|---|
| `minimal` | core (`git`, `local`, `container`) | yes |
| `recorder` | core + `recorder` + `asif` + `ray` + `mainline` (+ `packages`, `vocab`, which `ray` needs; ADR-036) | yes |
| `lanes` | core + `session` + `listen` + `index` + `mainline` (+ `vocab`, `packages`, which `listen` needs) | yes |
| `full` | every unit in the catalog: the above + `asif`, `github`, `host`, `anchor`, `material`, `tool`, `push`, `build`, `mainline` | yes |

No preset carries both the recorder and the session module except `full`: a recorder user never gets lanes parts
and a lane never carries the recorder. `standard`, `session` and `ktonwatch` are not presets: today's
`cmd/cockpit` combination has no released name of its own (it is `full` without `recorder`,
`session` and `build`, one `cockpit build` away), the session module is the `lanes` preset's, and ktonwatch becomes part of the
`recorder` module (MH 5). ai1's `cockpit-session` becomes the `lanes` preset. The recorder extension today checks
`session.open`, which the `recorder` preset does not hold; cockpit-runtime's plan resolves that on the recorder
side. A preset is added to the catalog, released or not, by a PR like any other.

### 5 The release

release.yml builds each released preset for each platform from its checked-in main:

- `cockpit-<preset>-<os>-<arch>[.exe]` for `minimal`, `recorder`, `lanes` and `full` (`cockpit-minimal-linux-amd64`,
  `cockpit-lanes-darwin-arm64`, …);
- today's unqualified `cockpit-<os>-<arch>[.exe]`: proposed, for one release, the same bytes as `full` (a superset
  of today's binary, so nobody who downloads it loses a command), listed in `SHA256SUMS` and the release notes as
  going; dropped in the release after (open question 2);
- for every platform the preset builds on with `CGO_ENABLED=0`; a preset that does not build on a platform is left
  out of that platform in the catalog, never silently;
- the existing checks per binary (no `vcs.modified`, no `+dirty`), plus: the linux-amd64 binary of each preset says
  the tag and its preset in `version --json`;
- `SHA256SUMS` over all of them; the workbench VSIX unchanged; the kton-recorder VSIX stays the recorder's. No
  workgroup VSIX.

That is 4 × 5 binaries (plus the 5 unqualified ones for one release). Whatever is installed is renamed `cockpit`;
the asset name is only the download's.

### 6 What a build says: `version --json`

`Build` gains two fields; `features` stays exactly as SPEC §6 and #617 define it (core words, then each linked
module's, modules by name):

```json
{"cockpit": "v0.6.0", "preset": "lanes",
 "modules": ["container", "git", "index", "listen", "local", "packages", "session", "vocab"],
 "features": ["say.batch", "…", "session.open"], "…": "…"}
```

- `preset`: the preset's name; `custom` when `--with`, `--without` or `--file` changed it; absent for a `main`
  written by hand (an embedder), which sets nothing.
- `modules`: the units the build was generated from, sorted by name; absent for a hand-written main.
- The text form prints one more line, `preset lanes: container git index …`.

A client checks `features` for what it relies on, as today; `preset` and `modules` are for a person and for
`doctor` (section 7).

### 7 Off until configured: one rule

**A unit linked into a binary does nothing in a repository until that repository's `cockpit.config.json` turns
it on: by the unit's own section where it has one (`listen.rules`, `index.kind`, `anchor.enabled`,
`material.attach`, `execution.executor`, `repo.mode` for a backend), otherwise by its name in
`claims.allowedModules`.** Until then it contributes nothing there: no words, no corpus, no action, no serve
method or event, no MCP tool, no HTTP handler, no background work; its operator commands that touch the
repository refuse `module.off`, naming the configuration line that turns it on (`listen.off` stays as it is). A
command that touches no repository (`cockpit build`) has nothing to turn on. `doctor` lists each linked unit as
on or off here.

The other direction is as today: a configuration that turns on a unit the binary does not link is refused
`module.absent`; its reason now names the released presets that hold the unit and `cockpit build --with <name>`.

Every module built today is held to the rule; where one is active without configuration today, its owner closes
the gap (the recorder: cockpit-runtime's plan). Whether the recorder's per-machine recording may be turned on by a
user's own configuration before a repository exists is MH's open point C (below); the rule names the
configuration that turns a module on, not which file that is.

### 8 One MCP door

Today `cockpit mcp` (stdio) serves the verbs, the vocabulary tools (SPEC §6.2), a verticle's declared tools and
the workflow tools of a module with `ShowWorkflow`/`RunWorkflow`; a module's `Commands` are CLI only and never on
MCP. The recorder's tools run on a second server (`ktonwatch serve`'s `/mcp`, streamable HTTP, its own bearer
token in `<UserConfigDir>/kton-cockpit/mcp-token`, #803; the old `~/.config/kton/mcp-token` is still read when the
new one is missing).

`module.Module` gains `Tools []module.Tool` (name, one-line description, input type, a handler that calls the
module's Go API and returns its answer). `cockpit mcp` serves them as `<module>_<name>`, only where section 7 has
the module on. A module tool signs nothing: signing stays with the verbs (SPEC §6), so a draft the recorder writes
for a person stays a draft until the person signs it with `say`. Operator `Commands` stay off MCP. The recorder's
tools move onto this door, and its HTTP `/mcp` and the token go. If a frontend needs MCP over HTTP rather than
stdio, it is a second transport of this one door, on the same process as section 9's hooks, with no token of its
own (the cockpit keeps no security mechanism, MH 02.12.).

### 9 What the core provides for the recorder (MH 5): headings

cockpit-runtime plans the recorder side (`active/cockpit-runtime/PLAN-recorder-modules.md`); the core provides,
each a field on `module.Module` or a Go call, each only where section 7 has the module on:

- **One long-running cockpit process** that hosts configured modules. Today the core has several, each its own:
  `serve --stdio` (JSON-RPC, module `Methods` and `Events`), `mcp` (stdio), `show --web` (HTTP, its own mux),
  `shim serve`, `listen run`. Which process the recorder's long-running part lives in is MH's open point A; the
  hooks below are the same either way.
- **HTTP handlers:** `Module.HTTP func(dir string) http.Handler`, mounted under `/<module>/` on the cockpit's HTTP
  server (the one `show --web` has, loopback by default), so the recorder's viewer API and blobs need no server of
  their own.
- **Background work:** `Module.Run func(ctx context.Context, dir string) error`, started when the hosting process
  starts and the module is on, stopped with it (the trace-log reading, the CAS).
- **Events to a window:** the existing `Module.Events` carried on that process's event stream as well as on
  `serve`, and a method for the window's answer (today `/api/ui/events` and `/api/ui/answer`); `/v1/watch` goes,
  its readers take the cockpit's events (`cockpit/events.go`).
- **MCP tools:** section 8.
- **kton reads in-process:** the Go API (`cockpit.Open`, `Ask`, `show`'s data) wherever the recorder execs
  `cockpit ask` or links `defaults`/`show`/`backend` to serve a registry itself today; `/kton/reg/` and `/web/` go,
  and nothing in a module starts cockpit-improve (only the improve backend does, ADR-005).
- **Reproduce inputs:** the environment class (ADR-010) and configuration as the source of a reproduction's
  images (section 10).

#### 9.1 The recorder's observations stay recorder files (MH 15.12., cleanup decision 7)

What the recorder observes (unsigned: traces, tasks, the CAS, drafts) stays in the recorder module's own files. The
index gets no `urn:kton:observed:` graph, and the plan of ADR-011 P3 (ktonwatch handing its observations to the
cockpit to write into the index) is dropped. The index stays a cache of signed records (PRINCIPLES.md 6). ADR-012's
"Observations" line is amended accordingly.

### 10 Reproduce (MH 6)

There is one reproduce path, `cockpit recorder reproduce`. kton-repro is retired; what it does for a recording that
was never published becomes `cockpit recorder reproduce --unpublished`, its images taken from the configuration and
the environment class (ADR-010) instead of defaults in a flag, its own store (the recorder's CAS) only because an
unpublished recording has its inputs nowhere else. The plan, its steps and its tests are cockpit-runtime's.

### 11 What happens to today's pieces

The moves are cockpit-runtime's to plan and make (none before this ADR is accepted):

- **`recorder/sessionmod`** moves out of the recorder to `cockpit/sessionmod`, with the `session.wake` action and
  the session serve methods; it is the `lanes` preset's, no longer registered only in the recorder build.
- **`recorder/workgroup`** (deleted 18.12., #892): its package revisions move to `packages/` (section 1.3); the workgroup VSIX leaves
  `recorder/install.sh` (itself removed MH 18.12., #877), and with the two extensions decided on 15.12. (workbench, kton-recorder) it is not shipped
  again; what of its view lanes still need is planned into the workbench extension.
- **`examples/13-listen/listen@1`** moves to `packages/listen@1` (section 1.3).
- **`cockpit/defaults`** stays, for embedders and for one release, with its import list unchanged; its doc names
  the catalog as the source; then it goes. The core still never imports it.
- **`cmd/cockpit`** becomes the generated `minimal` main (section 3).
- **`cockpit/cli/asifcmd.go`** moves into the `asif` module; `cockpit/cli` no longer imports `cockpit/asif`, so
  `minimal` and `lanes` carry neither it nor `cockpit/toolcall` (section 1).
- **`recorder/cmd/cockpit`** (the session build) goes in the PR that adds `recorder/presets/recorder/cockpit`; its
  binary was already called `cockpit`. `recorder/install.sh` installs the released `cockpit-recorder-<os>-<arch>` (or
  builds the preset with `go run ./cmd/buildgen --preset recorder --from .`) and no longer installs anything of
  lanes (install.sh is removed MH 18.12., #877: from a source checkout, `go build ./presets/recorder/cockpit`, then
  `cockpit recorder install --profile`); CHANGELOG and docs say "the recorder preset" or "the lanes preset" where they said "the session build",
  and the CHANGELOG of that release names the split once.
- **`recorder/cmd/ktonwatch`** and **`recorder/cmd/kton-repro`** go as cockpit-runtime's plan moves their work into
  the recorder module (sections 9, 10).
- **Compatibility:** a user of today's released `cockpit` gets `full` under the old asset name for one release
  (section 5) and then picks a preset; `version --json` gains `preset` and `modules` and loses nothing. A user of
  the session build picks `recorder` for recording or `lanes` for sessions, `full` for both.

## Consequences

- One generator decides what any binary holds; a combination nobody released is one `cockpit build` away for
  anyone with Go, and every build says what it holds.
- The release grows from 5 binaries to 20 (four presets × five platforms), plus the 5 unqualified ones for one
  release.
- The recorder and the lanes parts no longer come together: each preset carries one or the other, `full` both.
- The recorder becomes a module of the one program; the second MCP server, its token and the second HTTP hub go.
- A module with tools on MCP is new (operator commands stay CLI only); SPEC §6 says what a module tool may do.
- The recorder Go module gets its own tag per release (or is folded into the root module, open question 1).

## SPEC sections to change (when accepted)

- SPEC §6: `version --json`'s `preset` and `modules`; a module's MCP tools (`<module>_<name>`, sign nothing, only
  where on); `module.off`; `cockpit build` and its refusals (`build.unknown`, `build.nogo`, `build.check`).
- SPEC §8.1: `module.absent`'s reason names the presets and `cockpit build --with`.
- SPEC §12.5: module events on the hosting process; the module HTTP handlers' mount point.
- SPEC §12.9 (new, after acceptance): the session module; SPEC §12.10 (new): the recorder module (with cockpit-runtime).
- SPEC §5 and `cockpit.config.schema.json`: the core's sections only; each module's fragment; `module.absent`
  ("module X is not in this build") at use; an unknown key refused by `doctor`, warned about by the other commands
  (section 1.2).
- ADR-012 section 2, "Observations": amended by this ADR (section 9.1).
- ADR-015 section 1, ADR-026 section 1: the gate they define is the rule of section 7.
- ADR-005: a libcockpit (`-buildmode=c-shared`) or WASM build is a generated build with its own unit list and its
  own main template; its note that the cockpit as a whole does not fit WASM stands.

## Alternatives

- **A plugin system or a module protocol** (modules as separate processes or loaded at run time): rejected by MH
  (15.12.).
- **Separate programs** (the recorder build, ktonwatch, kton-repro): rejected by MH; it is what this ADR ends.
- **One fat binary with everything off until configured.** The configuration gate (section 7) would already keep
  a module from acting, and releasing one binary is simplest. But a plain reader and writer of plankton and nekton
  would carry the recorder, the index and every dependency they pull in, which principle 1 rules out ("no
  recorder, ..."), and what a binary holds would say nothing about what it is for. Whoever wants everything gets
  the `full` preset.
- **Build tags** (`go build -tags recorder`) instead of generated mains: tags do not reach a module in another Go
  module, are invisible in the binary unless recorded separately, and every file of a unit would need one.
- **`go:generate` only, no `cockpit build`:** keeps the release simple but leaves a custom build to people with a
  checkout who know the layout; kept for the presets, with `cockpit build` and `go run ./cmd/buildgen` beside it.
- **A temporary main for the release builds too:** one path for everything, but a build outside the checkout loses
  vcs stamping and needs the network for every release; checked-in mains avoid both.

## Open questions for MH (answered 15.12., see Status)

1. **The recorder as its own Go module.** Tag `recorder/vX.Y.Z` with every release (as proposed), or fold
   `recorder/` into the root Go module (one module, one tag, no placeholder requirement; the root then carries the
   recorder's dependencies in its `go.mod`, not in any binary that does not import it)?
2. **The unqualified asset and the units MH's list does not name.** (a) Today's `cockpit-<os>-<arch>`: the same
   bytes as `full` for one release, then dropped (as proposed), or mapped to `lanes`, or dropped at once?
   (b) `github`, `host`, `anchor`, `material`, `tool`, `push` and `build`: only in `full` (as proposed), or some of
   them in every preset (e.g. `build`, so any released cockpit can build another; `github`, which most remotes are)?
   (c) The core with the `local` backend and the `container` executor (as proposed), or the git backend alone?
3. **cockpit-runtime's points A–C bear on this design and are with you:** A, which cockpit process hosts a
   module's handlers, background work and HTTP MCP (section 9); B, whether the cockpit binary runs under tool names
   (argv[0] dispatch for kton-call); if yes, a preset also lists its tool names, the release and `install.sh` (removed MH 18.12., #877) make
   the links, and `version --json` lists them; C, whether a user's own configuration may turn on recording before a
   repository exists (section 7).
4. **Unknown configuration keys at load.** Section 1.2 refuses a key no module of the catalog declares only in
   `doctor` and warns in every other command, so an older cockpit keeps working in a repository whose configuration
   names a newer module's section. Refuse such keys at load too (every command), at the cost of that case?
