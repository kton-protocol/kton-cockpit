# packages

Neutral packages kton-cockpit ships as files, not compiled in (ADR-035, SPEC §8.11): admitted like any
other package with `cockpit install <dir> --allow` (`claims.allowedPackages`). Predicates under
`https://kton.dev/v/<package>/`, no person, product, company or workgroup in them.

| folder | what it says | queries |
|---|---|---|
| [`threads@1`](threads@1/README.md) | the one message model: a thread opened in an area, owned, talked on, parked, ended | `messages`, `answers`, `threads`, `thread`, `addressed`, `new-for`, `lists` |
| [`decisions@1`](decisions@1/README.md) | a proposal on a thread, its decision or withdrawal | `proposals`, `decides`, `open`, `decided` |
| [`lane@1`](lane@1/README.md) | a lane: its session, key, branch, listen rules and areas | `lanes`, `lane`, `routes` |
| [`member@1`](member@1/README.md) | a member and the branch they write on: the read list for recorder users | `members`, `member` |

Each folder holds the sources ktonpkg builds from: `templates/`, `queries/` and, for decisions@1,
`controls/`. The tests in `cockpit/indexmod/neutralpackages*_test.go` build every package from these
sources with a throwaway key, install it, sign with each template and ask each query.

## Building and sealing

A shipped package is sealed with a kton-cockpit package key, which the kton-cockpit maintainers keep
(as listen@1's, `examples/13-listen`). With that key, the sealed revision 1 is built from the sources (a build seals it)
(ktonpkg's `scope` command, from the version `go.mod` requires):

```sh
go build -o bin/scope github.com/gitmick/ktonpkg/cmd/scope
bin/scope templates <out>/threads@1 threads 1 --templates packages/threads@1/templates --queries packages/threads@1/queries --key <package key>
bin/scope templates <out>/lane@1    lane 1    --templates packages/lane@1/templates    --queries packages/lane@1/queries    --key <package key>
bin/scope templates <out>/member@1  member 1  --templates packages/member@1/templates  --queries packages/member@1/queries  --key <package key>
bin/scope verticle  <out>/decisions@1 decisions 1 --src packages/decisions@1 --key <package key>
bin/scope inspect <out>/<name>@1                       # no problems, one sealed revision
```

ktonpkg creates a package only in a new folder, so a sealed build cannot be laid into these source folders:
when the sealed packages are committed, the sources move beside them as `packages/<name>/` (as listen's are
`listen/` beside `listen@1/`). Until then, build them yourself with a key of your own and install that
build: what the packages say is in the sources, and a reader trusts the claims their templates sign by
the signer's key, not by the package's.
