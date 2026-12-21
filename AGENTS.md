# AGENTS.md

**Read [PRINCIPLES.md](PRINCIPLES.md) first.** It overrides everything below, every ADR and the SPEC.

This is the source repository for **kton-cockpit**: a command-line tool with the
three verbs `publish` (veröffentlichen), `say` (sagen), `ask` (fragen), and the optional `identity`
(SPEC §12.8, off unless configured, [ADR-009](docs/decisions/adr-009-no-fixed-verb-count.md)) — for doing work in a
[kton](https://kton.dev) federation and leaving a record of it that somebody else can check.

You type them. An agent can also call them over MCP, as `cockpit_publish`/`cockpit_say`/
`cockpit_ask`; that is a second transport onto the same three handlers, not a second tool. It reimplements no
plankton/nekton kernel logic: it LINKS the kernels as Go libraries and calls them. kton's own
`kton.dev/kton` module describes that role in the same words — "the cockpit that CONDUCTS both
kernels: it imports plankton AND nekton and reimplements nothing" — and the dependency direction
is the same. Nothing spawns a kernel process any more — a participant repo needs no kernel binaries
at all, and one binary is the whole install.

The core imports no backend, no executor and no kton packages. A binary imports `cockpit/defaults` to get the
reference modules (the git and local backends, the container executor, and `cockpit/packagesmod`, which brings
the templates of installed packages through `internal/vocab`'s `TemplateProvider`); an embedder registers the
ones it wants (see [PRINCIPLES.md](PRINCIPLES.md), principles 1 and 4).

Two decisions with consequences beyond their clause are written up in
[`docs/decisions/`](docs/decisions/): running a command in a pinned container (ADR-003) and running
with no git repository at all (ADR-004). Everything else that governs is in the spec below.

What the cockpit guarantees is specified in [`spec/SPEC.md`](spec/SPEC.md) — clause by clause, each
naming the test that exercises it, with the limits stated beside the guarantees. Read that before
changing behaviour a clause depends on; `spec/spec_test.go` fails if a clause cites a test that is
no longer there, or states a MUST without saying how it is checked.

The German design brief this was commissioned from is not in the repository. It said of itself that
it was an internal document, and it described three things that were never built — a Sigstore-backed
signing identity, a reproduction-count precondition, and four of the five filter dimensions. Two of
those are now built and specified; the third is [an open request](spec/SPEC.md#open-questions).
Keeping the brief would have published commitments the code does not keep, which is the failure this
project spends its effort preventing one level down.

Everything in it that still governs — the three verbs, verified-not-declared, the configuration as a
ceiling, the "do not build" list — is in `spec/SPEC.md`, where each clause names the test that
checks it.

## Build

What a binary holds is chosen at build time ([ADR-033](docs/decisions/adr-033-modules-chosen-at-build-time.md)):
`cockpit/buildgen/catalog.json` lists the units and the presets, and each preset's main is generated from it and
checked in (`go generate ./cockpit/buildgen` after changing the catalog; a test fails when a main differs).

```bash
go build -o bin/cockpit ./cmd/cockpit                                       # minimal: git, local, container
go build -o bin/cockpit ./presets/lanes/cockpit                             # lanes
(cd recorder && go build -o ../bin/cockpit ./presets/full/cockpit)          # full; also presets/recorder
go run ./cmd/buildgen --from . --preset lanes --with push -o bin/cockpit    # any combination, checked
go build -o bin/cockpit ./internal/devbuild/cockpit                         # what the tests, examples and uat build
```

For a release build, stamp the version — a binary that cannot say which build it is cannot answer
the first question anyone asks of it. Which kton is inside it needs no stamp: Go records the
required kernel modules' versions in the build info, and `cockpit version` prints them.
A published GitHub release gets its binaries, the workbench VSIX and `SHA256SUMS` from
`.github/workflows/release.yml`; nobody attaches hand-built ones.

```bash
go build -ldflags "-X github.com/kton-protocol/kton-cockpit/cockpit/cli.Version=v0.5.31" -o bin/cockpit ./cmd/cockpit
cockpit version
```

### Releasing

A release is cut by hand (whether and when is MH's): the tag `vX.Y.Z` on a commit of `main`, then `gh release
create` with the CHANGELOG section as notes. Since ADR-033 a second tag goes on the same commit: **`recorder/vX.Y.Z`**,
the version of the recorder's own Go module (`recorder/go.mod`), so `cockpit build --with recorder` (and any build of
a unit in that module) works outside a checkout:

```bash
git tag vX.Y.Z <commit> && git tag recorder/vX.Y.Z <commit>
git push origin vX.Y.Z recorder/vX.Y.Z
```

How a release goes (MH 21.12.):

1. **The release prep is in the release's last PR**: the CHANGELOG's `## Unreleased` becomes `## vX.Y.Z — <date>`
   (with a new empty `## Unreleased` above), the SPEC header names vX.Y.Z, and the pages that name a release name it.
   No separate prep PR when a fix PR is still open.
2. **Tested before it is tagged.** The first tag is a release candidate, `vX.Y.Z-rc1` and `recorder/vX.Y.Z-rc1`,
   released with `gh release create --prerelease`; release.yml builds the same assets for it, and `cockpit version`
   says `vX.Y.Z-rc1`. The lane rechecks run on it (on the lanes page, `B=` names the rc's download folder). A
   failed recheck means a fix, then `-rc2`. When they pass, `vX.Y.Z` and `recorder/vX.Y.Z` go on **the same commit**,
   with the release notes.
3. **Which commit, and the CI it needs.** Tag the commit CI passed on, without waiting for main CI again, only when
   it is exactly the commit tagged: the PR's head, CI run on that head (`gh workflow run ci --ref <branch>`, which
   runs every job), and `main` an ancestor of it when it merged, so the merge commit has the same tree. Otherwise
   tag the merge commit after main CI is green on it.

release.yml builds `cockpit-<preset>-<os>-<arch>` for every preset of the catalog, and, for this one release, the
unqualified `cockpit-<os>-<arch>` as the same bytes as `full`; then it builds the recorder preset outside the checkout
from the two tags and fails when `recorder/vX.Y.Z` is missing or on another commit (the assets are attached either way).

Requires Go ≥ 1.25 (the module's `go.mod` pins this via the `github.com/modelcontextprotocol/go-sdk`
dependency; `go build`/`go run` auto-fetch the matching toolchain if the ambient `go` is older).

### The kernel

The kernels are **linked, not invoked**. `kton.dev/plankton`, `kton.dev/nekton` and `kton.dev/kton`
are ordinary Go dependencies — all three declare zero third-party dependencies of their own — so
everything the cockpit does to a registry is a function call: authoring, signing, ingest,
verification, the lineage and claim queries, verification material, scopes, and the Rekor round
trip. Nothing spawns a process, nothing parses another program's prose, and a surface the cockpit
depends on that upstream removed is a build failure rather than a usage error a session meets at
run time.

**`go.mod` is the one place that names the kernel.** Since kton 0.2.1 the three modules are tagged
separately and served from `kton.dev`, so they are required like any other dependency — no
`replace`, no sibling checkout, no vendored copy:

```
require kton.dev/plankton v0.4.0
require kton.dev/nekton   v0.4.0
require kton.dev/kton     v0.4.0
```

Moving the kernel is `go get kton.dev/plankton@vX kton.dev/nekton@vX kton.dev/kton@vX`, a green
suite, and one commit. For work against an unreleased kernel, a local `replace` pointing at a kton
checkout is fine on a branch; `cockpit version` and the fixture both report it as a replacement
rather than as a version, so it cannot pass for a release.

### The package format: ktonpkg, private

Rays and packages (`kton-package/1`, ADR-005/ADR-006) come from `github.com/gitmick/ktonpkg`, which
is a **private** repository. On `jam-beta` the cockpit requires it like any module, which has a
consequence worth stating: a clean clone builds only for someone with access to gitmick.

```bash
export GOPRIVATE='github.com/gitmick/*'
gh auth switch -u gitmick     # git fetches through `gh auth git-credential`; once, then it is cached
go build ./...
gh auth switch -u <your usual account>
```

CI has no such access, so a `jam-beta` build in CI would fail at the download. That is accepted
until ktonpkg's home is decided for a release.

### The binaries that are still binaries

`bin/plankton` and `bin/nekton` are still built (`bin/` is gitignored), and two things use them —
neither of them the cockpit at run time:

- the **examples**, which drive the kernel CLI directly on purpose, to show that everything the
  cockpit does stays performable by hand (SPEC §13, "deletable");
- `TestAuthor_MatchesTheReferenceCLI`, which authors the same record both ways and asserts the
  **same foton id** comes out. Linking is only safe while it agrees with the reference, so that
  agreement is a test rather than an assumption.

They are built from the same module the cockpit links, from this checkout:

```bash
go build -o bin/plankton kton.dev/plankton/cmd/plankton
go build -o bin/nekton   kton.dev/nekton/cmd/nekton
go build -o bin/kton     kton.dev/kton/cmd/kton
```

**Which kernel a store was written with decides whether it reads as populated or as empty with exit
0.** An older binary against the current single-file subnekton layout finds nothing and still exits
successfully; kton 0.2 added `objects/.format` so a store can say what wrote it, but an old binary
does not know to look. So: never use a `plankton`/`nekton` from `$PATH`, a package manager, or
another checkout — only one built from the kton tree you mean.

## Subcommands

```
cockpit publish '<json>' [--field NAME]   record a result as a signed foton
cockpit say     '<json>' [--field NAME]   bind a claim from an allowed template
cockpit ask     '<json>' [--field NAME]   query the graph, re-verified against configured trust
cockpit identity [--as NAME] [--json]     who signs here: name, tier, both keys, re-verified (off unless verbs.identity)

cockpit mcp      start the MCP stdio server (cockpit_publish/cockpit_say/cockpit_ask; cockpit_identity when verbs.identity is on)

human operator only:
cockpit init        scaffold .kton/ (configuration, templates) in the current repo
cockpit keygen      make a signing identity and bind it into the configuration (--encrypt: keys protected by a passphrase)
cockpit pin         pin the image every run executes in, by digest
cockpit config      read or change one setting
cockpit trust       list, add or remove the keys a trust tier holds
cockpit federation  add, list, pull or remove the registries read with this one
cockpit run         a run folder: new, run it, list
cockpit doctor      validate .kton/cockpit.config.json + the repo binding, and say what is left to do
cockpit show        serve this repo's records to a kton-web viewer
cockpit scope       seed, seal or read a nekton scope
cockpit version     the binary, its commit, and the kernels linked into it
cockpit install     install a package
cockpit workflow    run a package's workflow
```

The three verbs have **two transports and one implementation**: `publish`/`say`/`ask` at a shell and
`cockpit_publish`/`cockpit_say`/`cockpit_ask` over MCP dispatch to the same three handlers, so a
guard is the configuration's and never the transport's. `TestVerbs_TheGuardsApplyAtTheCommandLineToo`
holds that for the anti-wrong-folder guard specifically.

Reaching them from a shell grants nothing that was withheld: whoever can type them already has the
registry, the keys and the config on their filesystem. What the tool surface withholds from a
*session* it still withholds, because the ceiling is `cockpit.config.json`, not the transport.

Two exit codes, and the difference matters to a script: **2** means the cockpit understood and
**refused**; **1** means the call itself was wrong. At a shell nothing validates the argument the
way an MCP tool schema does, so unknown fields are refused rather than ignored — `{"output":[…]}`
for `outputs` would otherwise publish a record naming no outputs at all.

`show` is an operator subcommand, not a fourth verb: the MCP surface stays at three and cannot
reach it. It renders nothing and parses no registry files of its own — it asks both kernels for
their records and forwards them as the union a viewer fetches, which is the cockpit's side of the kernel's own division ("RENDERING … is a cockpit's job,
not the kernel's", see `plankton export`). `keys.json` is built from the configured trust tiers rather than from whatever
`.pub` files sit in the registry, so the viewer re-verifies against exactly what `cockpit_ask` does.
Point it at a [kton-web](https://github.com/gitmick/kton-web) checkout with `--web`/`$KTON_WEB`, or
omit that and serve only the data endpoints for a viewer running elsewhere.

Only `mcp` is ever registered as the tool surface (via a participant repo's `.mcp.json`).
`init`/`doctor` are for whoever is setting up or debugging a participant repo — a session never
calls them.

## Test

```bash
go vet ./...
go test ./...
```

`go test ./...` needs no fixtures and no pre-existing repo. `cockpit/testrepo` builds a complete
participant repo from nothing for each test — git init, a real github.com `origin` (so the
anti-wrong-folder guard runs unmodified; only the remote's *push* url points at a local bare repo,
so commits and pushes complete offline), the `.kton/` layout (ADR-016), signing identities from the
real `keygen` with the private keys outside the repository, the claim templates, and a
`.kton/cockpit.config.json`. Records are genuinely
signed; assertions are about what actually happened. `testrepo.NewLocal` builds the same thing with
no git repository at all, for the local-mode guard (ADR-004).

If `bin/` is empty the tests build those binaries themselves from the kton modules `go.mod`
requires — and they rebuild when what is in `bin/` was built from a different version. Go records a
dependency's version in a binary, so "were these built from the kernel we link" has an answer
rather than depending on someone remembering; `TestKernel_TheBinariesAreTheKernelGoModRequires`
asserts it. That check exists because the alternative kept happening: a moving kernel, binaries
left behind, and a symptom that looks like a missing subcommand rather than a stale build.

`COCKPIT_TEST_PLANKTON`/`COCKPIT_TEST_NEKTON` override both, and `COCKPIT_TEST_KTON` overrides `kton`; an
override is never second-guessed, and nothing overridden is built. A test from another module sets all three. Nothing
ever falls back to `$PATH` — see the warning under "The binaries that are still binaries" for why.

One area is behind a build tag, and deliberately so:

```bash
go test -tags docker ./...     # adds the tests that drive a real container runtime
```

Those cover `internal/container` and publish's execution path (ADR-003). They are excluded from the
default run so `go test ./...` keeps the property below; asking for them without an engine is a
failure, not a skip, because you asked. Run them before merging anything that touches either.

Anchoring is covered differently, and the limit is worth stating rather than discovering: the one
function that reaches Rekor is swapped out (`testrepo.StubAnchor`), because it writes to a public,
permanent log and a suite that anchored on every run would leave entries nobody can withdraw — the
kernel gates its own live Rekor test behind a `live` tag for the same reason. What the stub leaves
covered is everything on this side of the network: the envelope is found by id, the verifier is
derived from the key that actually signed, and the entry is attached to the record as kton §8.1
material and committed with it.

The other side has its own test, gated the same way:

```bash
go test -tags live -run TestAnchorLive ./cockpit/
```

It anchors a throwaway record in the public log and then asks Rekor — not the cockpit — whether the
entry it reported is really there. Every run leaves a permanent public entry, so run it when the
anchoring path changes, not as a habit. Verified once on 2026-09-03: logIndex 2698571462.

Nothing in the default suite skips. If a test cannot run it fails, because a suite that quietly degrades to
skips is how this one previously spent months reporting success while exercising none of the
handlers: it pointed at a hand-made local clone by absolute path (`/mnt/c/dev/planktonReproduce/…`)
that had been reorganized away.

### Examples

```bash
examples/run-all.sh          # all of them
examples/02-chain/run.sh     # or one
```

One property per directory, each a readable script that builds its own participant repo from
nothing. Three need something the others do not: `07-run-in-container` a container engine,
`09-carried-evidence` `openssl` (it issues a certificate for the key plankton already holds — the
step an operator actually has to perform, so it is performed rather than assumed), and
`10-cleaning-is-an-argument` R and network, because it works on real open data and pinning the
bytes that were actually downloaded is half of what it is about. `11-environment-reconstructible`
and `12-the-environment-written-in-r` need nix and docker, and their first run pulls R's Nix
closure — about 2 GB, because nixpkgs' R carries the toolchain it compiles packages with. They demonstrate what the cockpit adds over the kernel — the guard, the claim ceiling, the
verified-not-declared rule, the environment pin — over the MCP surface a session actually gets,
rather than by driving plankton and git directly.

They live here rather than in their own repository on purpose: kton-examples is separate from kton
and went stale exactly as that predicts, its CI checking out an archived repo and reporting success
for six weeks with every step silently skipped. See [`examples/README.md`](examples/README.md).

### End to end, across two parties

```bash
uat/e2e.sh
```

What `examples/` cannot show, because each example builds one participant: two identities with
genuinely different keys, an aggregate that mirrors both, and a ↻2 that is two verified signatures
over the same bytes rather than one repository agreeing with itself. Federation-first — participant
1 publishes and is aggregated before participant 2 does anything, so participant 2 can mirror
participant 1's real foton, hit a realistic byte mismatch, fetch the exact script the record names,
and correct it.

Needs `git`, `go` and `python3`; no GitHub account, no network, no pauses. It paused four times for
a browser until the verbs became subcommands — including at the step it called the one that
"genuinely needs reasoning", which turned out to be a lookup. See
[`uat/README.md`](uat/README.md).

## Repo layout

```
cockpit/                the library: Publish / Say / Ask on a Cockpit value, refusals as *Refusal
                          with a stable code (ADR-005). The one implementation every transport uses
├── backend/              the extension API (ADR-008): Backend, Register, Lookup — public types only
│   ├── git/              reference backend, mode "git" (ADR-027): any remote, commit + push of the own branch, git+ locators
│   ├── github/           the git backend's GitHub host: owner/name shorthand, raw permalinks, token push
│   ├── local/            reference backend, mode "local": the declared path (ADR-004)
│   └── backendtest/      the conformance suite every backend runs against itself
cmd/cockpit/main.go     the minimal preset's main, generated from cockpit/buildgen/catalog.json (ADR-033)
cmd/buildgen/           go run ./cmd/buildgen: build any combination of units; gen writes the presets' mains
cockpit/buildgen/       the catalog, the generator and the build check; cockpit/buildmod is `cockpit build`
internal/devbuild/      the hand-written main the tests, examples, uat and the e2e build (defaults + tool)
internal/
├── mcpsurface/           the MCP transport: each tool is one cockpit method, adapted, nothing more
├── config/              cockpit.config.json schema, loader, and the anti-wrong-folder guard
│                          (git mode: the origin remote must match; local mode: the config must be
│                           where it declares itself to be — ADR-004)
├── container/            runs a published command in a pinned image, when a repo opts in (ADR-003)
├── material/             carries external evidence about a record (SPEC §8.1) and evaluates what
│                          it can: any scheme is attached, a certificate is checked against the key
│                          that actually signed and the configured roots, the rest is reported as
│                          carried rather than silently counted or dropped
├── anchor/               witnesses a record in Rekor via `kton.dev/kton/sigstore` and attaches
│                          the verified entry as kton §8.1 material
├── gitops/               commit/push wrappers, commit-pinned permalink construction (used by backend/git and its GitHub host)
├── gitrepo/              git's answers: repository root, origin, same-path — shared, one copy
├── show/                 serves the union/keys/names a kton-web viewer fetches
├── binaries/             the kernels, called as libraries: one place where every plankton and
│                          nekton call lives, so the rest of the cockpit sees one surface
├── verify/               trust-tier resolution from the actual verifying key, never a declared keyid
cockpit.config.schema.json   JSON Schema for cockpit.config.json (documentation + tooling)
```

## What not to add here

Per [`spec/SPEC.md` §13](spec/SPEC.md), where each item is checked by a named test: no own
canonicalization/signing/registry/chain logic, no trust logic beyond applying
`cockpit.config.json`, no cockpit-owned mutable state beyond that static config file. A new verb is
allowed ([ADR-009](docs/decisions/adr-009-no-fixed-verb-count.md)), with one implementation for every
transport, under the configuration ceiling, and specified in SPEC. If a change would require one of
these, raise it against the protocol spec first, not as a cockpit-side workaround.

No new script outside tests, examples and docs (MH 18.12.): what a script would do on an install or run path is
a cockpit command or flag. The rule and its exemptions are in [`CONTRIBUTING.md`](CONTRIBUTING.md);
`internal/noscripts` refuses a new script and lists, with a reason, the ones still there. The list only shrinks.

Applying the config is the line, and it is not the same as doing nothing: SPEC §11.2's certificate check
is `crypto/x509` against roots the config names, which is applying configured trust. Re-verifying a
stored Rekor entry would not be — that is transparency-log cryptography, and it belongs in the
kernel, which is where it is raised.
