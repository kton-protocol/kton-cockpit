# packages

Neutral packages kton-cockpit ships as files, not compiled in (ADR-035, SPEC §8.11), sealed with the
kton-cockpit package key `f0e3240cff7089ab`. Install one and
admit it like any other package: `cockpit install packages/lane@1 --allow` (`claims.allowedPackages`). The workbench's
Sessions view needs workgroup@1 (revision 4): `cockpit install packages/workgroup@1 --allow`.
Predicates under `https://kton.dev/v/<package>/`, no person, product, company or workgroup in them.

Each package sits the same way: its sources in `packages/<name>/` (`templates/`, `queries/` and, for
decisions and threads, `controls/`, with the README that lists its columns or fields), and beside them the sealed build in
`packages/<name>@1/`, the folder to install. A changed source is a new revision of the same package, built into
that folder (as listen@1 gained revision 2): the package id an operator allowed stays, and installing the folder
installs its latest revision.

| sources | sealed build | package, revisions | what it says | queries |
|---|---|---|---|---|
| [`threads/`](threads/README.md) | `threads@1/` | package `sha256:fe5e01c3c379fa739b3799c86127d9188b785a1c016223c9acd5a9fc8228c7ff`; revision 1 `sha256:c2a2ee37e6393d7825fab2a227689c9869974c9f45a4b7e98ab2047181bc1b2c`, revision 2 `sha256:89dbf0f450a2be414c0fc1c19dfb57d706b60089174336a45ec8448702d54200` (the controls `reply` and `end`, `type` columns), revision 3 `sha256:2b38fec0cd93800a44795539d76b3095fe93768608271c2afc39d72adc52d180` (`reply` and `end` of kind `decision`), revision 4 `sha256:c7b993a8919e7c5825602717490eadd5860dc98ad0bb04fb6d31c6c8adbd20c4` (newest first), revision 5 `sha256:a353e01f1e94dcc62215f8c158e3c29b2b3721987964042b3ee75caa354df706` (`open`, `answers-since`), revision 6 `sha256:524f6608259036d9cd86223a3a2f709e0861208b594862b12facdb4d0a844052` (`answers-since` ends within the limit in a large registry) | the one message model: a thread opened in an area, owned, talked on, parked, ended | `messages`, `answers`, `threads`, `thread`, `addressed`, `open`, `answers-since` |
| [`decisions/`](decisions/README.md) | `decisions@1/` | package `sha256:8c860c9a4e10bc74b79fa30bcc60af7d689e1405041b006265bb628c4464af53`; revision 1 `sha256:9a27cef03ef6629992ab2f9013560c32e4daab7cdde670db3b2929bc8e42f7af`, revision 2 `sha256:2d046744a62e99eab1744a4f2cf2b4d75f0c383998593040f4346d4aa6dbefc9` (the query `withdrawals`, `type` columns, `answers: proposes`), revision 3 `sha256:eb31b34490fdfa1beeaad17749225b6a1b744437a04212cb7c94fa94349e6d4d` (a decider's linked keys decide: `open`, `decided`), revision 4 `sha256:158b13733bbc5eddf266802a0b90f434e66b8a3c9c29b813495091860d15fae9` (a link counts as it stood when the decides was made), revision 5 `sha256:c6ff32ff46d00fe3545ca087cdd2d57a732cd09c42c3923670891302a120b5c5` (newest first) | a proposal on a thread, its decision or withdrawal | `proposals`, `decides`, `open`, `decided`, `withdrawals` |
| [`lane/`](lane/README.md) | `lane@1/` | package `sha256:758de84fb419bf1d5f2fcf3ed29df9d17cd60efa9a75646f4f83aabaf6971d59`; revision 1 `sha256:5e145ca83013cfd1d0de64b3cb4bf680c1031477c60bd0dfdfaf8bd7cb3d8549`, revision 2 `sha256:c0912849e65cf7692e616e526d3bbfaa5a92d29c9b7809a2935ea162719b7670` (`new-for` leaves out `listen-ran`), revision 3 `sha256:73418ffdf3b96ff6e3c8c490fe47e51e544cdcc2c8e7412db442dad8ac6a8ca4` (a `listen-ran` by the lane's key is no answer in `new-for`), revision 4 `sha256:e950db61eb25c84fff6f4419a7715d1ee11ef00fa6a9ae0b60365bbf219c0cae` (`new-for` lists answers on threads the lane opened, `via` `opened`), revision 5 `sha256:3c7ab7d74b5e6a36218df8fba0a9bc5545a7db1bd9810d5c7c5eb49755c294e4` (`new-for` gains a `title` column), revision 6 `sha256:71099db8ed57d8c9faa9d08da8e84dcda8c040dc0e78b6cef2103591ae4ea7e7` (`new-for` hides only the message a lane handled; the template `read`) | a lane: its session, key, branch, listen rules and areas | `lanes`, `lane`, `routes`, `new-for` |
| [`steps/`](steps/README.md) | `steps@1/` | package `sha256:3da81c9e1c682d64daf84f961cb8a4683586dd77fd8a2f93d29fc5151f4d681a`; revision 1 `sha256:d7bda718b9f1d76e6b9a026d6b1df82188175242eafb8c634fae092aa87b27c7`, revision 2 `sha256:d5b86c66a443d54e081a10e52c4d488c640e276e15609141e71cdcfe5cbb294d` (`reviews`) | the step words a recorder and a repository backend share (ADR-037): `based-on`, `parent-step`, the marks, `describes`, `rationale`, `reproduces`, `differs`, `reviews` | `marks`, `edges` |
| [`listen/`](listen/README.md) | `listen@1/` | package `sha256:09d72a545103e3958182a1e9024136f9dc7e23dd660bc232bf2d1e8bc15cc9de`; revision 1 `sha256:5d73fe1d2911c1afa14e6a901a1bb7a713766ff52832ee09ba764d1a75174466`, revision 2 `sha256:7fd6fd989c6cf9ed1aabf25f19c83e51478996fa2280d3e2e4522afdebd73330` (`listen-ran` gains `result` and `result-note`), revision 3 `sha256:4bf0dff0b696b2fff86f8e63e712a9ecb3976ef2c9879a923c746bd396d53fd3` (`listen-rule` gains `on-about-signer`), revision 4 `sha256:a1b4f7b64747be4baf83633322dd6a293d688fbbcb0643c3aad1d40b6014291d` (`listen-rule` gains `on-about-field` and `not-signer`) | the listener's words (SPEC §12.7, ADR-026): a rule, and the link from a run back to its rule and claim; moved here from `examples/13-listen` with its bytes and ids unchanged | none |
| [`member/`](member/README.md) | `member@1/` | package `sha256:435734c0e5dffc187a9ba2e0f56c0d5a37cf75c2ddc4b42402ae86f6ee7a2b6a`; revision 1 `sha256:f173ac02eaf8464932cfa2ef318558187d5805f1a2ec4817f0c5421961431461`, revision 2 `sha256:f2893fc6363995d1c051753c0d747be97d1e45da51e9ae502f7b16ddf77c680f` (`key`, `keys`) | a member and the branch they write on: the read list for recorder users; from revision 2 the keys of one person, each link signed by both keys | `members`, `member`, `keys` |
| [`tools/`](tools/README.md) | `tools@1/` | package `sha256:ccaa92f9cfa4b7363c8be4ca76307014d6e2e41bf035c659996b46a4da51690c`, revision `sha256:04430585665701da37bbef1dd91135d052ee4f2bb56a20e32cbc94dccd6dc1aa` | the words for tools (ADR-038): what a tool is, what it is used for, which ray steps are normalisers and comparators, installs, qualifications and objections, composed spectra | `tool-of-run`, `qualification`, `class`, `steps-described`, `parts` |
| [`workgroup/`](workgroup/README.md) | `workgroup@1/` | package `sha256:cb15ffca3000e3a33f2a53b15ca267f198640d2e40e4770e110fb34c99923618`; revision 4 `sha256:4ea2e09b601a9e2449202560184b2b648f888054aba86c7be8e9148ea0e9678e` (its first: the sources of the former `recorder/workgroup/package/workgroup@4`, removed in #892) | the workbench's Sessions view: the composition `sessions` (a side-bar tree over the session module's `session list`, following the chosen surface by `tree.bySurface`) and its host source `sessions`; ids and shapes only, the window's `.kton/local/host.json` maps them to command lines (`cockpit session host-config` writes them) | none |
| [`deputy/`](deputy/README.md) | `deputy@1/` | package `sha256:66255fb3c100ab2023aa31ddf53c9e0b21dbd6f1a938e2107f6578c9b0f7c657`; revision 1 `sha256:6c82e511dedee3990e1a2f80cf12f4ff3dd585d436af5dfcdf8e0beec586ae70`, revision 2 `sha256:109abfdfed58276c299de4423b943280cd34227cb9698b8a9c833259c941851d` (a rewind is carried out by the end of the next day: `overdue`) | a decision a role takes for a person under a delegation, and the person's sign-off or rewind of it (SPEC §8.14) | `deputed`, `undelegated`, `overdue`, `outward` |
| [`briefing/`](briefing/README.md) | `briefing@1/` | package `sha256:6bc3c0b3b48c2894545e4514fdcbe1c0257e3b49131bf4323daff8c660479447`, revision 1 `sha256:e8bc412b5510933bc0373aa2f39339e5a48f6d646ddd25e757cda9f618732f19` | a briefing that names its items by claim id, what cannot wait for it, and the answers (SPEC §8.14) | `latest`, `items`, `calling`, `left-out`, `unbriefed` |
| [`risk/`](risk/README.md) | `risk@1/` | package `sha256:d6eaf132be6f6649a17109e3de4de67ed88809cf0a81ab18819f5bac2ebbf678`, revision 1 `sha256:c419e634d852af56812742c0939b07738122933fabe65932f95990d6543cb646` | a review as a risk assessment with one verdict (SPEC §8.14) | `verdicts`, `unsound` |

A release attaches each sealed build as `package-<name>-<n>.tar.gz` (for `lane@1`, `package-lane-1.tar.gz`), with
its line in the release's `SHA256SUMS`; the name has no `@` because GitHub renames an asset whose name holds one.
Extracting it gives the folder `<name>@<n>/`, which `cockpit install` takes (it takes a folder, not a tarball or a
URL). Without a clone, from release v0.5.40:

```sh
curl -fsSLO https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.40/package-lane-1.tar.gz
curl -fsSLO https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.40/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf package-lane-1.tar.gz
cockpit install lane@1 --allow
```

`cmd/pkgtar` packs them (release.yml runs `go run ./cmd/pkgtar -o DIR`): entries sorted, every time zero, owner
and group 0, fixed modes, no name or time in the gzip header, so the same folders give the same bytes and a
tarball can be checked against a checkout of its tag. Its tests build them twice and compare.

tools@1 (ADR-038) keeps kton's `https://kton.dev/v/qualifies-as` for `qualifies-as`, as the qualified-environments
example signs it; its other predicates are under `https://kton.dev/v/tools/`. `cockpit/indexmod/neutralpackages_tools*_test.go`
check its words and queries.

steps@1 (ADR-037, accepted 16.12.) keeps the predicates already signed (`https://kton.dev/v/pmx/…` and the core's)
instead of `https://kton.dev/v/steps/`; `cockpit/indexmod/steps*_test.go` check its words.

The tests in `cockpit/indexmod/neutralpackages*_test.go` check that each sealed build's latest revision is its
sources, byte for byte, every revision sealed by `f0e3240cff7089ab` (steps@1, listen@1 and workgroup@1 included, workgroup's
composition and host source too); install every sealed build; sign with each template; and ask each query.

## Building and sealing

The package key is kept by the kton-cockpit maintainers, outside every repository. A changed source needs a
new sealed revision: build it from the sources with that key (a build seals it), with ktonpkg's `scope` command
from the version `go.mod` requires. Revision 1 was built into new folders this way (listen@1 in
`examples/13-listen` with `bin/scope templates listen@1 listen 1 --templates listen/templates --key <package key>`,
revision 2 onto it; the folder moved to `packages/` unchanged):

```sh
go build -o bin/scope github.com/gitmick/ktonpkg/cmd/scope
bin/scope templates packages/threads@1 threads 1 --templates packages/threads/templates --queries packages/threads/queries --key <package key>
bin/scope templates packages/lane@1    lane 1    --templates packages/lane/templates    --queries packages/lane/queries    --key <package key>
bin/scope templates packages/member@1  member 1  --templates packages/member/templates  --queries packages/member/queries  --key <package key>
bin/scope verticle  packages/decisions@1 decisions 1 --src packages/decisions --key <package key>
bin/scope inspect packages/<name>@1                      # no problems, one sealed revision
```

Revision 2 of threads and decisions was built onto the existing folders (ktonpkg's `BuildVerticle` opens a package
of the same name and adds the revision; the label must be new), after committing the sources, so each revision
names a clean source commit. threads is a verticle from revision 2, for its controls:

```sh
bin/scope verticle packages/threads@1   threads 2   --src packages/threads   --key <package key>
bin/scope verticle packages/decisions@1 decisions 2 --src packages/decisions --key <package key>
bin/scope inspect packages/<name>@1                      # no problems, revisions 1 and 2, each sealed
```

Revision 3 of threads (`reply` and `end` of kind `decision`) was built the same way, onto `packages/threads@1`,
and steps@1 into a new folder as lane and member were (templates and queries, no controls):

```sh
bin/scope verticle  packages/threads@1 threads 3 --src packages/threads --key <package key>
bin/scope templates packages/steps@1   steps 1   --templates packages/steps/templates --queries packages/steps/queries --key <package key>
```

Revision 2 of steps (`reviews`) was built onto `packages/steps@1` with `verticle`, as threads went from revision 2:
`templates` creates a package in a new folder only, and `verticle` opens the package of the same name and adds the
revision (templates and queries, no controls):

```sh
bin/scope verticle packages/steps@1 steps 2 --src packages/steps --key <package key>
```

Revision 2 of member (`key` and the query `keys`, the keys of one person) was built onto `packages/member@1` the same
way:

```sh
bin/scope verticle packages/member@1 member 2 --src packages/member --key <package key>
```

Revision 3 of decisions (a decider's keys linked by member@1 decide too, in `open` and `decided`) was built onto
`packages/decisions@1` the same way:

```sh
bin/scope verticle packages/decisions@1 decisions 3 --src packages/decisions --key <package key>
```

Revision 4 of decisions (a link counts as it stood when the `decides` was made) was built onto
`packages/decisions@1` the same way:

```sh
bin/scope verticle packages/decisions@1 decisions 4 --src packages/decisions --key <package key>
```

Revision 4 of threads and revision 5 of decisions (the queries that list claims by time newest first, so a cut keeps
the newest) are built onto `packages/threads@1` and `packages/decisions@1` the same way:

```sh
bin/scope verticle packages/threads@1   threads 4   --src packages/threads   --key <package key>
bin/scope verticle packages/decisions@1 decisions 5 --src packages/decisions --key <package key>
```

Revision 5 of threads (the queries `open` and `answers-since`) is built onto `packages/threads@1` the same way, after
revision 4:

```sh
bin/scope verticle packages/threads@1 threads 5 --src packages/threads --key <package key>
```

Revision 6 of threads (a faster `answers-since`) is built the same way, after revision 5:

```sh
bin/scope verticle packages/threads@1 threads 6 --src packages/threads --key <package key>
```

workgroup@1 was built into a new folder from revision 4 of the workgroup sources (moved from
`recorder/workgroup/package/workgroup@4`, a folder since removed in #892; the revision the workbench's Sessions view needs; revisions 2 and 3 were never
sealed with the package key), with `verticle` for its composition and host source:

```sh
bin/scope verticle packages/workgroup@1 workgroup 4 --src packages/workgroup --key <package key>
```

Revision 2 of lane (`new-for` leaves out listen@1's `listen-ran`) is built onto `packages/lane@1` with `verticle`, as
steps went from revision 2 (`templates` creates a package in a new folder only), after committing the sources:

```sh
bin/scope verticle packages/lane@1 lane 2 --src packages/lane --key <package key>
```

Revision 3 of lane (a `listen-ran` by the lane's own key is no answer in `new-for`) is built the same way:

```sh
bin/scope verticle packages/lane@1 lane 3 --src packages/lane --key <package key>
```

Revision 4 of lane (`new-for` lists answers by another key on threads the lane opened) is built the same way:

```sh
bin/scope verticle packages/lane@1 lane 4 --src packages/lane --key <package key>
```

Revision 5 of lane (`new-for` gains a `title` column) is built the same way:

```sh
bin/scope verticle packages/lane@1 lane 5 --src packages/lane --key <package key>
```

Revision 6 of lane (`new-for` hides only the message a lane handled, and the template `read`) is built the same way:

```sh
bin/scope verticle packages/lane@1 lane 6 --src packages/lane --key <package key>
```

Revision 3 of listen (`listen-rule` gains `on-about-signer`) is built the same way onto `packages/listen@1`:

```sh
bin/scope verticle packages/listen@1 listen 3 --src packages/listen --key <package key>
```

Revision 4 of listen (`listen-rule` gains `on-about-field` and `not-signer`) is built the same way:

```sh
bin/scope verticle packages/listen@1 listen 4 --src packages/listen --key <package key>
```

tools@1 (ADR-038, build step B1) was built into a new folder with `verticle`, after committing its sources
(templates and queries, no controls):

```sh
bin/scope verticle packages/tools@1 tools 1 --src packages/tools --key <package key>
```

deputy@1, briefing@1 and risk@1 are built into new folders with `verticle`, each from its own sources:

```sh
bin/scope verticle packages/deputy@1   deputy 1   --src packages/deputy   --key <package key>
bin/scope verticle packages/briefing@1 briefing 1 --src packages/briefing --key <package key>
bin/scope verticle packages/risk@1     risk 1     --src packages/risk     --key <package key>
```
