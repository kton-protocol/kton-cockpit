# Contributing

Start with [`AGENTS.md`](AGENTS.md) for building and testing, and
[`spec/SPEC.md`](spec/SPEC.md) for what the cockpit actually guarantees.

## The four rules that are not style preferences

**A normative clause names the test that checks it.** `spec/SPEC.md` carries a `> **Checked by:**`
line under every clause that states a MUST, and `spec/spec_test.go` fails if a cited test no longer
exists or if a normative section has no such line. If you change behaviour a clause depends on,
change the clause and the test in the same commit. A specification nothing checks drifts from the
code, which is a failure this project has already had one level down and does not intend to repeat
at the level of its contract.

**Nothing in the default suite skips.** If a test cannot run, it fails. This suite once spent
months reporting success while exercising none of the handlers, because it pointed at a hand-made
local clone by absolute path that had been reorganised away and every test degraded to a skip. The
container tests are behind `-tags docker` for that reason rather than skipping: asking for them
without an engine is a failure, because you asked.

**Every check says what it saw.** A test that only asserts the absence of an error passes when a
query returns nothing. Count what came back, name what was expected, and give every guard a
negative control — three refusals prove nothing if the same call also fails when it should succeed.

**No script outside tests, examples and docs** (MH 18.12.: "no scripts in the lane system. Untraceable helper
scripts make it fragile; the cockpit does the work (Go first, then CLI/MCP)"). Work a script would do on an
install or run path is a cockpit command or flag, a Go API first; a script that is a test, an example or
documentation moves there. A file is a script when its extension is one of `.sh .bash .zsh .ksh .py .R .pl .rb
.ps1 .psm1 .bat .cmd .mjs .cjs`, it starts with `#!`, it has git's executable mode and is not binary, it is JSON
(not `package-lock.json`) with an `argv` whose program (past wrappers such as `env` or `sudo`, their flags and
`NAME=value` settings) is a shell or interpreter or a `sh -c`-style string outside the prose keys, or it is a
`Makefile`, `GNUmakefile`, `makefile`, `justfile` or `*.mk`. Exempt are `.github/`, `acceptance/`, `docs/`,
`examples/`, `extension/test/`, `recorder/demo/`, `recorder/shimtest/`, `uat/`, any `test/`, `tests/` or
`testdata/` folder, and by name only the files a test runner picks up: `*_test.go`, `test_*.py` and
`*.test.js|ts|mjs|cjs`. The npm `scripts` in a `package.json` are build tooling, run by whoever runs npm and not
by a user installing the result, so they are outside this rule. The scripts that are still
elsewhere today are listed in `internal/noscripts/noscripts_test.go` with the reason each is still there, and
the list only shrinks: nothing is added to it, and an entry whose file is gone or no script any more fails the
test, so the PR that deletes a script deletes its line.

> **Checked by:** `TestNoScripts_NoScriptOutsideTestsExamplesAndDocs`, `TestNoScripts_EachRuleFindsTheScriptAddedForIt`,
> `TestNoScripts_AStaleEntryInTheListFails`, `TestNoScripts_InAGitTreeTheIndexDecides`.

## The kernel

`bin/plankton` and `bin/nekton` are built from the kton modules `go.mod` requires, never taken
from `$PATH` or a package manager: an older binary reads the current store layout as empty and
exits 0, so the wrong kernel looks like an empty registry rather than an error.

`go.mod` is the one place that names the kernel. The cockpit links that version, and the fixture
builds the reference binaries from the same module, rebuilding `bin/` when it was built from
another. `TestKernel_TheBinariesAreTheKernelGoModRequires` asserts the pairing. Moving the kernel is
`go get kton.dev/plankton@vX kton.dev/nekton@vX kton.dev/kton@vX` and a green suite, in one commit.

## What not to add

[`spec/SPEC.md` §13](spec/SPEC.md) lists it, and each item there is checked by a named test: no own
canonicalisation, signing, registry or chain logic; no trust logic beyond applying
`cockpit.config.json`; no cockpit-owned mutable state beyond that config file. A new verb is allowed
per [ADR-009](docs/decisions/adr-009-no-fixed-verb-count.md).

If a change would need one of these, it is a request against the kton protocol, not a cockpit-side
workaround. That has happened six times on this project and all six landed upstream; one of them
(`kton serve` being removed) would have been much easier to work around by reading the store
directly, and working around it would have been the wrong answer.

The line is narrower than "no cryptography": verifying a certificate chain with `crypto/x509`
against roots the configuration names is applying the configuration. Re-verifying a stored
transparency-log entry is not — that is transparency-log cryptography and belongs in the kernel.

## Before opening a pull request

```bash
gofmt -l .                  # must print nothing
go vet ./...
go test ./...
go test -tags docker ./...  # if you touched internal/container or publish's execution path
examples/run-all.sh
```

Security reports go to the address in [`SECURITY.md`](SECURITY.md), not to an issue.
