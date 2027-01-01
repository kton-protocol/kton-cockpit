# kton-cockpit

[![CI](https://github.com/kton-protocol/kton-cockpit/actions/workflows/ci.yml/badge.svg)](https://github.com/kton-protocol/kton-cockpit/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

A command-line tool with three verbs (and an optional fourth, `identity`), for doing work in a [kton](https://kton.dev)
federation and leaving a record of it that somebody else can check.

📖 **[A tour, with real output →](https://kton-protocol.github.io/kton-cockpit/)**

| Verb | German | What it does |
|---|---|---|
| `cockpit publish` | veröffentlichen | Record a work result as a signed, reproducible **foton**: runs the command in a pinned container (when one is pinned), persists and shares the files through the backend (git: commit + push), builds revision-pinned locators, signs, registers. |
| `cockpit say` | sagen | Make a claim — from an allowed template — about a run, a file or a record. For `reproduces`, the cockpit compares the bytes and measures the level itself; it never takes a declared one. |
| `cockpit ask` | fragen | Ask the graph: who made these bytes, what used them, the lineage behind them, who reproduced them, what was claimed — every answer re-verified against the configured trust tiers. |

```console
$ cockpit run new means --in data/sensor.csv          # a run folder: inputs/, run.py, out/
$ $EDITOR work/means/run.py                           # the starter writes out/summary.txt; make it out/means.csv
$ cockpit run means                                   # runs in the pinned image, becomes a record
$ cockpit say working-on work/means step="checking outliers"
$ cockpit ask producer work/means/out/means.csv
(work/means/out/means.csv → its bytes sha256:499d4608bf571222…)
sha256:1780e61af81aa9a9…  self     cd work/means && python3 run.py
```

A reference is whatever you have in hand: a **file** (its bytes), a **run folder** (`work/<slug>`,
the record its run made) or a `sha256:…` id. Every verb also takes its full argument as one JSON
object (`cockpit ask '{"query":"producer","ref":"…"}'`), which is what scripts and the MCP transport
use; `--json` prints the full answer of the word form.

An agent can call the same three verbs over MCP, as `cockpit_publish`/`cockpit_say`/`cockpit_ask`.
That is a second transport onto the same three handlers, not a second tool: a guard belongs to the
configuration, never to how the call arrived.

A Go program that embeds the cockpit (`cockpit.New`, `cockpit.Open`) registers the backends and executors it
wants, for example by importing `cockpit/defaults` for the reference modules; the core does not carry them
(see [PRINCIPLES.md](PRINCIPLES.md), principle 1).

What the cockpit guarantees — and, as importantly, what it does not — is written up clause by
clause in [`spec/SPEC.md`](spec/SPEC.md). Every normative statement there names the test that
exercises it, so the document is checkable rather than merely asserted.

A new verb can be added when an operation does not fit the three
([ADR-009](docs/decisions/adr-009-no-fixed-verb-count.md)); the first is `identity` (who signs here: name,
trust tier, both keys, each fact checked when asked; `cockpit_identity` over MCP), off unless
`verbs.identity` is `true` ([SPEC §12.8](spec/SPEC.md)). Everything else on the command line
(`init`, `keygen`, `pin`, `config`, `trust`, `federation`, `run`, `doctor`, `show`, `scope`,
`version`, `install`, `workflow`) is operator work around the verbs, and
`mcp` serves the verbs to an agent. The cockpit
reimplements no plankton/nekton logic of its own — it **links** the kernels as Go libraries
(`kton.dev/plankton`, `kton.dev/nekton`, `kton.dev/kton`) and calls them, so one binary is the whole
install and no participant repo needs a kernel binary. See
[`AGENTS.md`](AGENTS.md#what-not-to-add-here) for the full list of what this project deliberately
does not build.

## Install

A cockpit is built with the modules it needs ([ADR-033](docs/decisions/adr-033-modules-chosen-at-build-time.md)).
A release has one binary per preset and platform, `cockpit-<preset>-<os>-<arch>` (install it as `cockpit`):

| preset | holds |
|---|---|
| `minimal` | reading and writing plankton and nekton: the verbs, the git and local backends, the container executor |
| `recorder` | minimal + the recorder, asif, mainline, the GitHub host, the host executor (`reproduce --sign` runs there) and vocabularies (the templates a recorded repo says) (records to the plankton branch, off until configured) |
| `lanes` | minimal + sessions ([setup](cockpit/sessionmod/README.md)), the listener, the index and mainline (and the packages they need) |
| `full` | every module, `cockpit build` among them |

```sh
go install github.com/kton-protocol/kton-cockpit/cmd/cockpit@main     # the minimal preset
cockpit version            # the binary, the commit it was built from, its preset and modules, the kton kernels in it
```

Any other combination is one build away, with Go: `cockpit build --with listen,push` (from the `full` preset), or from
a checkout `go run ./cmd/buildgen --from . --preset lanes --with push -o cockpit`. The unqualified
`cockpit-<os>-<arch>` of a release is `full` for one release more and then goes.

A release also carries each sealed package of [`packages/`](packages/README.md) (lane, threads, listen, decisions,
steps, member, workgroup) as `package-<name>-<n>.tar.gz`, listed in the same `SHA256SUMS`, so installing one needs no clone of
kton-cockpit. `cockpit install` takes a folder: download the tarball and `SHA256SUMS`, check the tarball's line,
extract it to the folder `<name>@<n>/`, and install that (here lane@1 from v0.5.40, in a repository set up as below):

```sh
curl -fsSLO https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.40/package-lane-1.tar.gz
curl -fsSLO https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.40/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf package-lane-1.tar.gz
cockpit install lane@1 --allow
```

The tarballs are reproducible: `go run ./cmd/pkgtar -o DIR` in a checkout of the tag writes the same bytes.

A release also carries the pinned Oxigraph server binary for each platform, `oxigraph-0.5.11-<os>-<arch>`, with
upstream's licence files (`oxigraph-0.5.11-LICENSE-MIT`, `oxigraph-0.5.11-LICENSE-APACHE`), in the same
`SHA256SUMS`: upstream's bytes, checked against the sha256 list the cockpit compiles in (`go run ./cmd/oxipins
print`). `cockpit index install` takes it from the release first.

Needs Go and git; Docker (or another engine, `execution.engine`) to run commands in a pinned image.
The `lanes` preset needs two more things on the machine:

- **tmux.** The session module runs each session in a tmux session of its own (SPEC §12.9); without tmux,
  `session start` and a wake cannot start one.
- **A SPARQL engine for the index.** Where the session home names `lanes`, each session's lane is read from
  signed lane@1 claims through a package's named query, as `new-for` and threads@1's queries are read. Oxigraph
  evaluates them. With no container engine, the cockpit runs the pinned Oxigraph binary as a process; install it
  once per machine, then turn the index on in the repository:

  ```sh
  cockpit index install
  cockpit config index.kind oxigraph
  cockpit index status
  ```

  `cockpit index install` takes the release's asset `oxigraph-0.5.11-<os>-<arch>` (else upstream's binary), checked
  against the sha256 compiled into the cockpit; offline, `cockpit index install --from FILE` with the asset you
  downloaded and checked against `SHA256SUMS`. Docker (`query.image`) and a server of your own (`index.url`) work as
  before ([docs/sparql.md](docs/sparql.md#where-it-runs-and-without-docker)).

The build uses only published modules: kton v0.3.0 and ktonpkg v0.2.0, which brings package
installation, workflows, ray extraction and the vocabulary queries.

## Set up a repository

```sh
mkdir study && cd study
git init -b main
git remote add origin https://github.com/alice/study.git
cockpit init                       # .kton/: configuration, claim templates, .gitignore, .gitattributes
cockpit keygen alice               # signing identity in ~/.kton-keys; binds itself to this checkout
cockpit pin python:3.12-slim       # the image every run executes in, pinned by digest
cockpit doctor                     # "ready: publish · say · ask" (or "not ready"), then what is left to do
git add -A && git commit -m "cockpit set up" && git push -u origin main
```

What that creates. Everything kton is under `.kton/` (ADR-016, SPEC §5.6):

| Path | What | In git |
|---|---|---|
| `.kton/cockpit.config.json` | binding to `alice/study` (must match `origin`), trust tier `self`, pinned image | yes |
| `.kton/.gitignore` | keeps `.kton/local/` and the stores' `.seq`, `peers.json` and locks out | yes |
| `.kton/.gitattributes` | plankton's `material.jsonl` merges as a union | yes |
| `.kton/templates/working-on.json`, `reproduces.json`, `describes.json`, `rationale.json`, … | the claims this repository allows | yes |
| `.kton/keys/self/alice.pub`, `alice-claims.pub` | the public keys of tier self — a peer verifies with them | yes |
| `.kton/local/identity.json` | which keys this checkout signs with | **never** (refused by the cockpit, not only ignored) |
| `~/.kton-keys/alice.key`, `alice-claims.key` | the **private** signing keys, outside every repository | — |

Work adds `.kton/plankton/` (records), `.kton/nekton/` (claims) and `work/<slug>/` (runs; `runs.dir`),
all committed and pushed by the verbs themselves. A run folder holds a `RUN.md`, which matters: for
`run new --from sha256:…` it names the record it reproduces, and `say reproduces` reads it from there.

Outside the repository the cockpit writes only to `~/.kton-keys` (keygen), its cache (`kton-cockpit/` in the user cache
directory, `~/.cache` on Linux, for federation sources) and to temporary directories it removes
again. `run new --from sha256:…` goes to the network for the
record's files; asking does not.

Run `init` first. A `keygen` before it only makes the keys; run it again with the same name after `init`, and the
checkout signs with them. Without git, `init` sets up local mode (no commits, no
permalinks; [ADR-004](docs/decisions/adr-004-running-without-git.md)).

**Agent keys.** A listener or a lane signs with a key of its own through `say --as <name>` (SPEC §8.7), which no
checkout signs as. `keygen --agent` makes one, without a checkout of its own: it writes both halves into the keyring
`say --as` reads (this checkout's `identity.keyring`, else `~/.kton-keys`), binds nothing, prints the key ids, and
refuses a name the keyring holds already. Run in the repository that trusts the agent, it also names that keyring in
`.kton/local/identity.json`, and `--tier` puts the public halves into that tier:

```sh
cockpit keygen --agent lanes-listener --tier agents   # ~/.kton-keys/lanes-listener{,-claims}.key; .kton/keys/agents/
git add -A && git commit -m "trust tier agents: the listener key" && git push
cockpit listen run --as lanes-listener
```

The key says who signed; it grants nothing.

## Everyday work

**Run something.** A run folder holds its inputs, its script and its outputs:

```sh
cockpit run new means --in data/sensor.csv     # work/means/{inputs/, run.py, out/}; --script run.R|run.sh
$EDITOR work/means/run.py                      # reads inputs/, writes out/
cockpit run means                              # runs in the pinned image → a record, committed and pushed
cockpit run new means-a --from work/means      # a variant: same inputs and script, out/ empty
cockpit run list                               # runs, their record, the claims about them
```

**Report a result** that did not come from a run folder:

```sh
cockpit publish --in data/sensor.csv --in report/count.py --out report/missing.txt -- python3 report/count.py
```

With an image pinned the cockpit runs the command; without one it records the command you ran.

**Say something** about a run, a file — also one outside the repository, by its bytes — or a record:

```sh
cockpit say                                                  # templates, their fields, steps used so far
cockpit say working-on work/means step="checking outliers"
cockpit say working-on data/sensor.csv step="P4 has no value, ask the lab"
```

Who speaks is the signature; `by-session` is filled from your identity. A missing or misspelled
field is named before anything is signed.

**Ask:**

```sh
cockpit ask                                    # the questions there are
cockpit ask producer work/means/out/means.csv  # the runs that made these bytes
cockpit ask uses data/sensor.csv               # the runs that used them
cockpit ask lineage work/means-a/out/means.csv # the chain behind them
cockpit ask record sha256:1780e61a…            # a record by its id (run list shows each run's): command, inputs, outputs, image, signer
cockpit ask about data/sensor.csv              # the claims about it
cockpit ask by signer me                       # what I have claimed
cockpit ask by predicate working-on            # every claim of one kind
cockpit ask reproductions <file> --min 2       # how many independent parties produced these bytes
cockpit ask sparql query.rq                    # a SELECT of your own (docs/sparql.md)
cockpit ask feed [cursor]                      # the trusted records after a cursor, with their signers
cockpit ask kept <claim-id>                    # the files a claim is about, and whether each changed since
```

Only records a key in your trust tiers verifies are answered; the rest are counted, never shown.

**See it as a graph:**

```sh
cockpit show --web <kton-web checkout>         # http://127.0.0.1:8377/viewers/graph/?union=/data/union.json
```

Serves the union of your records and your federation sources, with your trust tiers as the keys the
viewer re-verifies against. Without a kton-web checkout (`--web` or `KTON_WEB`) it serves the data
only.

**Change a setting:**

```sh
cockpit config                                 # the main settings, and the command that changes each
cockpit config persist.share off               # one value; an unknown key, or a change that does not load, is refused
```

## Working with others

```sh
cockpit federation add hub https://github.com/org/aggregate.git   # read an aggregation repo (or a peer's)
cockpit federation add b git@example.org:team/work.git --branch persona/b   # a peer's branch of any remote
cockpit trust add bob https://github.com/bob/study.git            # shows bob's own keys and the commit
cockpit trust add bob https://github.com/bob/study.git --yes      # records bob signed now count, in tier bob
cockpit federation list                                           # what each source holds, how much verifies
cockpit federation pull                                           # read newer records

cockpit run new check --from sha256:<bob's record>   # bob's inputs and script, every hash checked
cockpit run check                                    # "same bytes as …"
cockpit say reproduces work/check                    # the cockpit measures the level
cockpit ask reproductions work/check/out/<file>      # ↻2: two keys, one result
```

A source adds records, never signers. `trust add` takes only the peer's own keys (its tier `self`),
not the ones it trusts in turn, and writes nothing without `--yes`. Sources are read from a clone
in the cache; asking does not go to the network.

To set up lanes, sessions and the listener on a new machine, step by step, see
[docs/lanes-from-a-fresh-machine.md](docs/lanes-from-a-fresh-machine.md).

## Quick start

The whole of the above, two participants on GitHub-shaped origins and Docker, nothing but `cockpit`
and `git`:

```bash
uat/cli.sh
```

Two participants and a federation, driven by the three verbs, showing the protocol rather than the
tool — participant 2 solves the same task its own way, gets different bytes, fetches the exact script
participant 1's record names, reproduces it and claims it:

```bash
uat/e2e.sh
```

Neither needs a GitHub account or the network beyond pulling the image. See
[`uat/README.md`](uat/README.md).

## The ecosystem this fits into

This repo is only the cockpit. It sits on the **participant side** of a separate ecosystem:

- **[plankton](https://kton.dev) / nekton** — the underlying content-addressed record types this
  cockpit drives: a *foton* is a signed, reproducible record of "this command, these inputs,
  produced these outputs"; a *nekton claim* is a signed attestation about a foton (e.g. "I
  reproduced this"). The cockpit never reimplements their canonicalization, signing, or
  verification — it links them and calls them.
- **[`gitmick/plankton-participant-template`](https://github.com/gitmick/plankton-participant-template)**
  — a GitHub template a participant repo can be created from, with kernel binaries vendored in
  `bin/`. `cockpit init` sets up a repository without it.
- **[`gitmick/plankton-federation-template`](https://github.com/gitmick/plankton-federation-template)**
  — the template for the *aggregator* repo. A GitHub Actions workflow independently re-verifies and
  mirrors every registered participant's signed records into one aggregate, which a GitHub Pages
  viewer renders as a graph. Registration happens by opening a "register a participant" issue and
  a maintainer adding the `approved` label — that label **is** the admission gate. A participant
  reads an aggregate with `cockpit federation add`.
- **kton-web** — the viewer `cockpit show` serves (the graph, a pedigree per output, trust cards).
- **[`kton-protocol/kton`](https://github.com/kton-protocol/kton)** — the kernel itself: the
  `plankton` and `nekton` reference implementations this cockpit links, plus the protocol's own
  reference cockpit / CLI (`kton mirror`, `kton anchor`). This project is a different, narrower
  cockpit, not a replacement for it. The kernel used to live in `gitmick/plankton`, which is
  now archived and private — anything still pointing there is stale.

None of those are this repo's code — they're independent tools this cockpit is built to sit
alongside.

## Why this exists

It replaces a fragile manual workflow — hand-running `plankton`/`nekton` CLI commands, exporting
`PLANKTON_DIR`/`NEKTON_DIR` by hand, constructing permalinks yourself — which is fragile in exactly
the way you'd expect: an ambiguous working directory makes you "cooperate" against the wrong
project's registry, and hand-run infra steps (commit order, key hygiene, template field names) are
easy to get subtly wrong. The cockpit's **anti-wrong-folder guard** re-verifies,
on every single tool call, that the repo it's running in actually matches its own
`cockpit.config.json` and that config's declared `git remote` — and hard-refuses on any mismatch.
See [`spec/SPEC.md` §5](spec/SPEC.md) for both anchors the guard uses and what each one misses.

## Building and developing the cockpit itself

See [`AGENTS.md`](AGENTS.md) — build command, subcommands, tests and repo layout.
[`CONTRIBUTING.md`](CONTRIBUTING.md) has the four rules that are not style preferences: a
normative clause names the test that checks it, nothing in the default suite skips, every
check says what it saw, and no script lives outside tests, examples and docs.

CI runs the suite against the kernel version `go.mod` requires, the container path
(`go test -tags docker`), the command-line walkthrough (`uat/cli.sh`), and — allowed to fail —
the suite against kton `main` HEAD, because a moving kernel breaking this repository is news rather
than a defect in it, and it has arrived four times as a symptom instead.

## Security

Report anything that would let a record be trusted when it should not be through the private route in
[`SECURITY.md`](SECURITY.md), not as a public issue. That file also lists the limits that are
documented rather than defects — what the binding deliberately does not catch, what is attested rather
than proven, and why a verdict about carried evidence is a property of the reading rather than of
the record.

Licensed under [Apache 2.0](LICENSE).

## Where the reasoning lives

[`spec/SPEC.md`](spec/SPEC.md) is the contract: every normative clause names the test that checks
it, and states its limit beside the guarantee. [`docs/decisions/`](docs/decisions/) holds the
decisions whose reasoning outlives the clause they produced — among them running in a pinned
container (ADR-003), running with no git repository (ADR-004), an extension API with a GitHub/Docker
reference implementation (ADR-008), and a plain git backend for any remote with GitHub as a host on top (ADR-027).
