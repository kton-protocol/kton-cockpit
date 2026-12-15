---
title: "Modules chosen at build time: a catalog, presets, one generator, preset builds released"
type: "decision"
project: "kton-cockpit"
date: 2026-12-15
status: "proposed"
tags: [architecture, modules, build, release, recorder]
---

# ADR-033: Modules chosen at build time, presets

## Status

Proposed 2026-12-15. Ordered by MH (15.12., kton-coordination 37e76522), whose decision this ADR carries out and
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
| `recorder/cmd/cockpit` ("the session build") | the same + `recorder/recordermod` + `recorder/sessionmod` | built by `recorder/install.sh`; `cockpit-session` on ai1 |
| `recorder/cmd/ktonwatch` | `cockpit/defaults`, its own HTTP server (`/api/*`, `/web/`, `/v1/watch`, `/mcp` with a token) | built by `recorder/build.sh` |
| `recorder/cmd/kton-repro`, `recorder/cmd/kton-call` | their own programs | `recorder/install.sh` |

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

The units today, by name:

| name | package | registers on |
|---|---|---|
| `git`, `local` | `cockpit/backend/git`, `cockpit/backend/local` | backend |
| `github` | `cockpit/backend/github` | the git backend's hosts |
| `container`, `host` | `cockpit/executor/container`, `cockpit/executor/host` | executor |
| `anchor`, `material` | `cockpit/anchormod`, `cockpit/materialmod` | record hooks |
| `vocab` | `cockpit/packagesmod` (the installed packages' templates) | vocabulary provider |
| `packages` | `cockpit/workflowmod` (registers `module.Module{Name: "packages"}`) | module |
| `tool`, `index`, `listen`, `push` | `cockpit/tool`, `cockpit/indexmod`, `cockpit/listenmod`, `cockpit/pushmod` | module |
| `build` | `cockpit/buildmod` (new, section 3) | module |
| `recorder`, `session` | `recorder/recordermod`, `recorder/sessionmod` (Go module `…/kton-cockpit/recorder`) | module |

### 2 The build configuration: a catalog in the repository, flags or a file per build

**The catalog** is one checked-in file, `cockpit/buildgen/catalog.json`, embedded into the generator. It lists
every unit (name → import path, the Go module that holds it, the units it needs) and the presets (name → units):

```json
{
  "units": {
    "git":      {"path": "github.com/kton-protocol/kton-cockpit/cockpit/backend/git"},
    "recorder": {"path": "github.com/kton-protocol/kton-cockpit/recorder/recordermod",
                 "module": "github.com/kton-protocol/kton-cockpit/recorder", "needs": ["session"]}
  },
  "presets": {
    "minimal":  ["git", "local", "container"],
    "standard": ["minimal", "github", "host", "anchor", "material", "vocab", "packages", "tool", "index", "listen", "push", "build"]
  }
}
```

A preset may name another preset; it expands to that preset's units. A test keeps the catalog true: every unit's
package exists and registers under its name, `needs` close, and no unit is listed twice.

**A build** is a preset plus changes. Both forms say the same:

- flags: `cockpit build [--preset P] [--with a,b] [--without c] [-o FILE] [--version V] [--from DIR] [--goos/--goarch]`;
  `--with name=import/path@version` adds a unit that is not in the catalog (a module in another Go module);
- a file, `cockpit build --file team.build.json`, for a combination a team checks in:
  `{"preset": "standard", "with": ["recorder"], "without": ["push"], "extra": [{"name": "qm", "path": "example.org/qm/cockpitmod", "version": "v1.2.0"}]}`;
  flags given with `--file` apply after it.

The preset defaults to `standard`. A unit's `needs` are added and printed (`adding session: recorder needs it`).
An unknown name is refused before anything is written (`build.unknown`, naming the catalog's names).

### 3 The generator, and what `cockpit build` does

One Go package, `cockpit/buildgen` (Go first, PRINCIPLES.md 3), with two thin callers:

- **`cockpit build …`**, the operator command of the module `build` (`cockpit/buildmod`; a capability beyond
  reading and writing plankton and nekton, so a module itself, in the `standard` preset and above);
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
   from the flags). `<V>` defaults to the running cockpit's own version, so `cockpit build --with recorder` builds
   the same cockpit with one more module; `<rev>` is the checkout's commit with `--from` (a build outside the
   checkout gets no vcs stamp of it otherwise), with `+dirty` when the checkout is modified;
5. runs `FILE version --json` and checks that it lists exactly the units asked for and that every unit with a
   `module.Module` is registered; on a mismatch it deletes `FILE` and refuses `build.check`;
6. removes the temporary directory (kept with `--keep`, for a person who wants to see it).

**The presets' mains are generated and checked in**, not built through a temporary directory: `go generate` (one
`//go:generate go run ./cmd/buildgen gen` line) writes each preset's main in the Go module that can import all of
its units: `cmd/cockpit/main.go` for `standard`, `presets/minimal/cockpit/main.go` in the root module,
`recorder/presets/<preset>/cockpit/main.go` for `recorder` and `full`. The path ends in `cockpit`, so
`go install …/presets/minimal/cockpit@vX` installs a program called `cockpit` (MH 1). A test fails when a checked-in
main differs from what the catalog generates. Checked in, they build with vcs stamping, offline, and with plain
`go build` in release.yml; `go install …/cmd/cockpit@vX` keeps installing the `standard` cockpit.

**Another Go module.** The recorder lives in this repository as its own Go module (`recorder/go.mod`, which
requires the cockpit at a placeholder version and replaces it with `../`). A dependency's `replace` does not apply
in the generated build, so the generator always pins the cockpit itself and, from a release on, the recorder is
tagged `recorder/vX.Y.Z` on the same commit as `vX.Y.Z`; the generated `go.mod` requires both at the same version.
A unit from elsewhere (`--with name=path@version`) is required at its version and is the builder's choice; the
generator checks only that it registers under its name (step 5).

### 4 Presets, and which are released

| preset | units | released |
|---|---|---|
| `minimal` | `git`, `local`, `container`: reading and writing plankton and nekton in a repository, publish running a command in its pinned container (ADR-003) | yes |
| `standard` | `minimal` + `github`, `host`, `anchor`, `material`, `vocab`, `packages`, `tool`, `index`, `listen`, `push`, `build`: exactly today's `cmd/cockpit` plus `build` | yes |
| `recorder` | `standard` + `recorder`, `session`: today's session build | yes |
| `full` | every unit in the catalog | yes, while it differs from `recorder`; until then it is a name for the same list and not built twice |

MH's examples also name `ktonwatch` and `session`. There is no `ktonwatch` preset: ktonwatch becomes part of the
`recorder` module (MH 5). There is no separate `session` preset while the recorder extension relies on
`session.open` and no other client uses the session module; ai1's `cockpit-session` is the `recorder` preset.
A preset is added to the catalog, released or not, by a PR like any other.

### 5 The release

release.yml builds each released preset for each platform from its checked-in main:

- `cockpit-<os>-<arch>[.exe]`: the **standard** preset, under the name it has today, so every script, install
  page and extension that downloads it keeps working;
- `cockpit-<preset>-<os>-<arch>[.exe]` for every other released preset (`cockpit-minimal-linux-amd64`,
  `cockpit-recorder-darwin-arm64`, …);
- for every platform the preset builds on with `CGO_ENABLED=0`; a preset that does not build on a platform is
  left out of that platform in the catalog, never silently;
- the existing checks per binary (no `vcs.modified`, no `+dirty`), plus: the linux-amd64 binary of each preset says
  the tag and its preset in `version --json`;
- `SHA256SUMS` over all of them; the two VSIX unchanged.

That is 5 × 3 binaries (standard, minimal, recorder) while `full` equals `recorder`. Whatever is installed is
renamed `cockpit`; the asset name is only the download's.

### 6 What a build says: `version --json`

`Build` gains two fields; `features` stays exactly as SPEC §6 and #617 define it (core words, then each linked
module's, modules by name):

```json
{"cockpit": "v0.6.0", "preset": "recorder",
 "modules": ["anchor", "build", "container", "git", "github", "host", "index", "listen", "local", "material",
             "packages", "push", "recorder", "session", "tool", "vocab"],
 "features": ["say.batch", "…", "recorder.story", "session.open"], "…": "…"}
```

- `preset`: the preset's name; `custom` when `--with`, `--without` or `--file` changed it; absent for a `main`
  written by hand (an embedder), which sets nothing.
- `modules`: the units the build was generated from, sorted by name; absent for a hand-written main.
- The text form prints one more line, `preset recorder: anchor build container …`.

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
token in `~/.config/kton/mcp-token`).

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

### 10 Reproduce (MH 6)

There is one reproduce path, `cockpit recorder reproduce`. kton-repro is retired; what it does for a recording that
was never published becomes `cockpit recorder reproduce --unpublished`, its images taken from the configuration and
the environment class (ADR-010) instead of defaults in a flag, its own store (the recorder's CAS) only because an
unpublished recording has its inputs nowhere else. The plan, its steps and its tests are cockpit-runtime's.

### 11 What happens to today's pieces

- **`cockpit/defaults`** stays, for embedders and for one release, as an import list equal to the `standard`
  preset's units minus `tool` and `build`, generated from the catalog like the mains; its doc says the catalog is
  the source. The core still never imports it.
- **`cmd/cockpit`** stays, the generated `standard` main.
- **`recorder/cmd/cockpit`** (the session build) goes in the PR that adds `recorder/presets/recorder/cockpit`; its
  binary was already called `cockpit`, so a user's command does not change, only the path it is built from.
  `recorder/install.sh` builds the `recorder` preset (`go run ./cmd/buildgen --preset recorder --from .`) or installs
  the released `cockpit-recorder-<os>-<arch>`; CHANGELOG and docs say "the recorder preset" where they said "the
  session build", and the CHANGELOG of that release names the move once.
- **`recorder/cmd/ktonwatch`** and **`recorder/cmd/kton-repro`** go as cockpit-runtime's plan moves their work into
  the recorder module (sections 9, 10).
- **Compatibility:** a user of today's released `cockpit` has the `standard` preset, under the same asset name and
  with the same modules; `version --json` gains `preset` and `modules` and loses nothing. A user of the session
  build has the `recorder` preset.

## Consequences

- One generator decides what any binary holds; a combination nobody released is one `cockpit build` away for
  anyone with Go, and every build says what it holds.
- The release grows from 5 binaries to 15 (three presets × five platforms).
- The recorder becomes a module of the one program; the second MCP server, its token and the second HTTP hub go.
- A module with tools on MCP is new (operator commands stay CLI only); SPEC §6 says what a module tool may do.
- The recorder Go module gets its own tag per release (or is folded into the root module, open question 1).

## SPEC sections to change (when accepted)

- SPEC §6: `version --json`'s `preset` and `modules`; a module's MCP tools (`<module>_<name>`, sign nothing, only
  where on); `module.off`; `cockpit build` and its refusals (`build.unknown`, `build.nogo`, `build.check`).
- SPEC §8.1: `module.absent`'s reason names the presets and `cockpit build --with`.
- SPEC §12.5: module events on the hosting process; the module HTTP handlers' mount point.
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

## Open questions for MH

1. **The recorder as its own Go module.** Tag `recorder/vX.Y.Z` with every release (as proposed), or fold
   `recorder/` into the root Go module (one module, one tag, no placeholder requirement; the root then carries the
   recorder's dependencies in its `go.mod`, not in any binary that does not import it)?
2. **The released presets.** `minimal`, `standard`, `recorder` (and `full` once it differs) as proposed, with no
   separate `session` or `ktonwatch` preset; and `standard` keeping the unqualified asset name?
3. **cockpit-runtime's points A–C bear on this design and are with you:** A, which cockpit process hosts a
   module's handlers, background work and HTTP MCP (section 9); B, whether the cockpit binary runs under tool names
   (argv[0] dispatch for kton-call); if yes, a preset also lists its tool names, the release and `install.sh` make
   the links, and `version --json` lists them; C, whether a user's own configuration may turn on recording before a
   repository exists (section 7).
