# kton workbench (VS Code extension)

One VS Code extension for working in a kton registry: an inbox of requests and proposals, a
decision screen, and a sign dialog. It reads with `cockpit ask` and writes with `cockpit say`. It
holds no kton logic of its own: every answer it shows comes from the cockpit, and every claim it
makes goes through the cockpit's own guards.

This is the shell (contract C1). Further surfaces arrive later as kton packages, not as more
extensions. The recorder (`kton.kton-recorder`) stays a separate extension: the workbench hands over to it
and checks that it is installed. The old workgroup extension (`kton.kton-workgroup`) is retired: the
workbench shows the session module's sessions in the workgroup package's Sessions tree, with no separate view of its own for them.

## What it does

- **Home**: decisions waiting, with their options; the inbox count; open items by area.
- **Inbox → thread → answer**: a request opens with its text and claim id. The answer (`done`)
  goes through the sign dialog.
- **Decide**: options, consequences and the recommendation, then the sign dialog. The rules shown
  on the screen are information only ("not enforced"): the cockpit's guard decides.
- **Decisions view**: the decisions waiting for you, with a count badge. Each expands to its options, the recommended one
  starred; a proposal without an option list shows none. The package views that apply to a decision (its review and record
  views) are under it too, as on Home. A click on an option opens the sign dialog titled
  `Sign: <option> on <decision>`, with an optional note field in that same dialog (signed as the decision's `text`); a click
  never signs by itself, and Escape or Cancel signs nothing. `Actions…` on a decision has **Reject…** and **Answer
  differently…** (the same dialog; the answer is typed into it and required) where the decision template takes those
  outcomes, and **Open the lane's session** for the proposer's lane (lane@1's `lane` query bound to the proposal signer's
  key id; never guessed from the area) when it has a Sessions row here. Otherwise the decision shows a muted row
  `<signer> has no session here`. An act that would be refused is not shown. The status item's decision count opens
  this view.
- **Sign dialog**: the one way to sign with the person key. It shows the template, the subject, the
  fields and the key. Sign stays disabled until "I know I sign this now" is ticked, and Enter never
  signs.
- **Compose / say / ask** from the command palette. Templates and their fields come from the
  cockpit's listing (`cockpit say --json`), never from files in the checkout.
- **Waiting for you (Home)**: **Decisions waiting** lists the open proposals oldest first, each as `area · 3 d · from <signer>`;
  a proposal whose `decider` column (optional, in the proposals query) names someone else is not listed or counted.
  **Answers to your requests** lists the messages that answer a request this window's keys signed, oldest first, with the
  count on the header only; `Actions…` has **Noted** (the sign dialog, prefilled: an `announces` with `answers` the answer and
  text "noted"). An answer ends by a claim that refers to it (`answers`, or it cited in `evidence`, `closes` or `about`)
  signed by the key that signed the request or by the person key (an agent key ends only answers to agent-key requests), or
  by the requesting key withdrawing the request (a message of kind `withdraws` with `answers` the request). The messages query
  must select `answers` (and `closes`, `evidence`, `about` to end answers that way) and include the `withdraws` kind.
- **Surfaces**: surfaces are the group nodes (but the root) of the session module's control tree, read through the cockpit
  (`session tree`, serve `session/tree`; never from a file of the workgroup tool). A cockpit without the tree, or a tree of
  only the root, has no surfaces: the status-bar switch is hidden and the views show every area. A surface's areas are its
  node's `attrs.areas` (a list of strings; other types are ignored); with none, the surface filters nothing. The switch
  filters messages, decisions and Home by the areas in the same window; "all" filters nothing. A side-bar tree whose
  composition option `tree.bySurface` names the column of a session's name (the Sessions tree) shows only the chosen
  surface's sessions (the session nodes below the group) and says `taken by <who>` (`taken by you` for this window's person) on a session a take holds, with a tooltip line on what it means: wakes wait until it is released (read only).
  Ignored tree nodes are listed in the Output channel.

### Two keys per window, no fallback

A window has a **person key** (setting `kton.identity.personKey`) and an **agent key**
(`kton.identity.agentKey`):

- **Person key**: decisions and answers, always through the sign dialog.
- **Agent key**: records, without a dialog.
- **No fallback**: neither key ever stands in for the other. If one is missing, the status bar
  says so and the actions that need it are disabled.
- **Identity**: one per window. Open a second VS Code window to work as someone else.
- **Decisions**: a `decides` counts as a decision only when a person signed it. A person here is
  this window's person key, recognised by its **key id**, or a signer in one of the tiers named in
  `kton.identity.personTiers`. A `decides` signed by any other key is shown as a record.
  - **Key id**: derived from the public key the window is configured with,
    `<keyring>/<personKey>-claims.pub` (keyring from `.kton/local/identity.json`). When
    `cockpit doctor --json` answers for the same key, its `nektonKeyId` must agree.
  - **Labels**: a signer's label (a key file name, unique only within a tier) is shown, never
    compared.
- **Waiting for you**: a proposal that names a `decider` waits in this window when the decider is
  one of the person's keys: the person key, this window's agent key, or a key the member
  package's `keys` query answers for the person. It shows in the Decisions view, under Home's
  "Decisions waiting", in the badge and in the status item. These extra keys never sign: the
  decision is signed with the person key through the sign dialog, and a decision signed with one
  does not count as the person's.
  - **Linked keys**: when the installed member package offers `keys` (member@1 revision 2), the
    window reads `cockpit ask sparql --name keys --bind PERSON=<person key id>` on start and
    again with its polls; every key in the answer (the person's own key and each key both sides
    linked) counts. Without the query, or when the read fails, only the person key and the
    agent key count; the window logs it once and shows no message.

### Identity is "unverified"

The status bar shows the configured key names marked **unverified**. The workbench does not
claim to know who holds a key until the cockpit has a verb that answers "who am I" for a window.
It never takes a name from a claim's `by`. Without `.kton/local/identity.json` the window reads
but cannot sign.

## Transport: the CLI, until `cockpit serve --stdio`

The workbench runs the `cockpit` binary (setting `kton.cockpit.path`) with an argument vector,
never through a shell:

- **Arguments**: no flag value or positional argument it passes may start with `-`.
- **Answers**: every answer is shape-checked before use; a refusal (exit 2) is shown with its
  reason.
- **Timeouts**: a call that runs out of time (`kton.cockpit.timeoutSeconds`) is reported as "not
  signed". The registry is the authority on whether a claim was made.
- **A busy registry**: a `say` answered with `pending: {code: store.busy}` is signed and stored, and the next
  write commits it. The workbench shows it as signed, not yet committed, and never signs it again. Only a
  **refusal** `store.busy` is retried, because it means nothing was signed. Any other refusal or error is never
  retried. **This needs cockpit v0.5.2 or later**: before v0.5.2, a refusal (`store`, or `store.busy` on the
  untagged main d96539f) could come after the claim was signed, so do not point the workbench at an older cockpit
  for signing.
- **Polling**: the inbox is polled every `kton.poll.seconds`. Polls move to cockpit-runtime's jobs
  module once ADR-017 is built.
- **Change events**: over `serve --stdio` the window asks the cockpit for `events/indexMoved` (SPEC §12.5;
  `kton.poll.events`, on by default). An open view asks its queries again only when a graph it reads is named
  (`src/events.ts`: the `GRAPH <iri>` of its queries; a query on the default graph reads the whole claims union, so
  that view reads everything, whatever scopes its entry declares). While events arrive, the timer's tick no longer
  re-reads the inbox's queries; it keeps `ui list`, the template list, the tiles and the guard rules. On the command
  line, or with a cockpit that has no events, it polls as before. The status item says `events` or `poll 30 s`.
- **Push OK per branch**: the built-in block `@workbench/push` shows a branch's commits that are not on `origin/<branch>`
  (head's commits and the side commits of merges, from the local git; nothing is fetched), each with its reviewer and review
  id from the use's `reviews` query, those without a review first. Options per use: `repo`, `head` (the branch), `reviews`.
  The use declares one host act (one act id per repository, its holes literal), which the window maps in
  `.kton/local/host.json`; the act is on only when every commit has a review, is checked again when it runs, says "Not pushed:
  …" when something changed, and on success the status bar says "Pushed 3 commits to origin/main" (no toast).
  `requireReviewed` accepts the base `@upstream` for the same commits.
  The act's literal holes `repo` and `branch` must equal the block's options `repo` and `head`: the act pushes what its
  holes say, so a mismatch is said up front (the act is off) and refused at run time ("Not pushed: …"), nothing is pushed.
  Recommended mapping: `["git", "-C", "<dir>", "push", "origin", "${sha}:refs/heads/${branch}"]`: `${sha}` is the head
  commit the block checked, so the push is exactly what was checked. The basis is origin/<branch> as last fetched (the
  header's "fetched … ago" shows it): a pushurl other than the fetch URL, or a remote rewound since the fetch, can push
  commits the block did not list.
- **Transport**: the command line is the default. `kton.cockpit.transport: stdio` opts in to one
  `cockpit serve --stdio` per window (ADR-011 P5, SPEC §12.5, cockpit v0.5.6 or later). The `Transport`
  interface in `src/transport/port.ts` is the seam.

The inbox, Home and the decisions read four queries by name from the admitted packages (ADR-035):
`proposals` and `decides` (the repository's `packages/decisions@1`), `messages` and `answers`
(`packages/threads@1`). The shell asks `ask {query: "sparql", name}` of every admitted package that
brings the name, as `<package>/<name>` when several do, and shows their rows together; a package is
installed with `cockpit install <package> --allow` (`claims.allowedPackages`). No query file in the
checkout is used for them. A window where no admitted package brings one of them says so in the view
that needs it. `decides` must return the signer IRI `?s` and its tier `?byTier`.

The Sessions view is a package's side-bar tree too: the composition `sessions` of the repository's
`packages/workgroup@1` (revision 4, the one with `tree.bySurface`), installed with
`cockpit install packages/workgroup@1 --allow`. When the window's cockpit has the session module (the same check that
offers session attach), the window maps the workgroup source and acts to that cockpit itself: `workgroup/sessions` to
`<cockpit> session list --json`, `workgroup/start`, `stop` and `attach` to `<cockpit> session <verb> ${name}`, with the
executable, environment and folder the window runs the cockpit with (`kton.cockpit.path`; a `KTON_SESSION_HOME` in that
environment carries over). The Output channel says so once. `.kton/local/host.json` overrides it key by key (`cockpit
session host-config` writes its entries there, keeping the file's other entries): a key it maps is used as written, and a
file that maps `workgroup/sessions` owns the package's mapping, so nothing is added (a read-only window maps the source to
a file and no acts, and stays read-only). An entry in `.kton/local/host.json` (a source or an act) whose line runs a shell
or interpreter (`sh`, `bash`, `python3`, `node` and the like, directly or through a wrapper such as `env`, `sudo`, `nice` or `timeout`, or a script file such as `.sh`, `.py`, `.pl`, `.ps1` or `.mjs`, in any case) is refused:
it is not mapped, and a workbench problem names it; a refused key still counts as present, so nothing is built in for it.
Without the session module and without a mapping the Sessions tree is not offered. The window has no Sessions tree without
an installed composition whose `tree.bySurface` names the session column.

The command palette's "ask" still lists the SPARQL texts in `kton.queries.dir` (default
`<workspace>/.kton/queries`), for display only.

No network calls, no telemetry. Every webview has a host-owned Content Security Policy:

- `default-src 'none'`;
- styles and scripts by nonce only;
- `connect-src 'none'`;
- no inline style attributes.

A kton signature is not yet a QMS e-signature: the extension runs in **TEST MODE**, and every
signature it makes is test-only.

## Packages and compositions

The admitted packages' ui declarations (C2) come from `cockpit ui list --json`:

- **Loading.** A package's bytes are read by content hash from its installed folder and checked again at
  load. A package that fails any check renders nothing and is listed under **Packages** on Home with
  its reason; so is one that is not admitted. Only a package with `allowed: true` and no refusal
  contributes slots and compositions.
- **Slots.** A `review-view` or `record-view` entry is offered on the subjects its `when` names (today:
  under each open proposal on Home). `home-tile` and `status-item` show their query's one number. A
  slot name this shell does not know is listed, never rendered.
- **Compositions.** They are planned with the ktonpkg JS mirror and rendered by kton-web's
  `base/compose/compose.js` in a panel. Both are vendored at a pinned kton-web commit in `media/kton-web/`
  (`PIN.json`; `scripts/vendor-kton-web.mjs --check`). The panel's CSP is the host's: scripts by
  nonce and from the webview origin, `connect-src 'none'`, no `'unsafe-inline'`.
  Sound (`media-src`) loads from the webview origin only, so from the files of the installed packages, never from outside. It
  needs a click first: in a desktop window one in the view itself, in the browser the click that opened the view may do.
- **What a block may ask.**
  - `query@1` runs the package's named query (`cockpit ask {query: sparql, name, bind}`), never
    query text.
  - `content@1` and `product@1` answer from package bytes by hash.
  - An act runs only as the plan declares it, through its control, whose kind decides the key: a
    decision goes through the sign dialog with the person key, a record is written with the agent
    key and no dialog.

- **Leaf viewers.** A page viewer that runs in its own frame (kton-web's graph, `frame: leaf`) is pinned by a
  package at a kton-web commit and must be the tree this shell vendors. It gets the state its slot binds and
  asks for its data: `graph@1` is answered with the registry's records, keys and names, which the viewer
  verifies in its own wasm. A leaf may fetch its pinned files (the wasm) from its own resource origin
  (`connect-src` the webview origin); a composition frame keeps `connect-src 'none'` (C1.5 v3).
- **Layout** (ktonpkg v0.9.5). The renderer places parts in grids, tabs and splits. The host tells it
  `host.narrow = 640`: a layout that declares `narrow` switches below 640 px of composition width (a full
  editor column is wider; a split editor or a narrow window is not); a layout without `narrow` never changes.
  The open tab and a split's ratio are view state: the host holds them like vars (never as acts) and gives
  them back when the webview reloads.
- **Diagrams.** Mermaid runs only in a sandboxed frame, served from 127.0.0.1 on a random port (exactly its
  three pinned files) and named in the composition frame's `frame-src`; the diagram is shown as an `<img>`.
- **The architecture view.** The command "kton workbench: open the architecture view" shows what this
  cockpit holds, read only: a head with counts, then four tabs (Compositions, Templates, Packages, Data).
  Each table has an Open act per row (a package, composition, block, template or query as the text the
  cockpit checked; a scope as its claims, newest first, 50 at a time, with the chain state). Nothing is kept
  between openings: opening it again reads everything again. The questions it asks are the queries of
  `packages/workbench-architecture`, which an operator can install to serve them to agents as tools.

## QM areas (C3)

An `activity` entry with an `area` object (ktonpkg v0.9.3) is a QM area. Home lists the areas under **QM areas**,
by `order`, then package name. The shell writes two compositions from the declaration, with its own blocks
(`media/workbench/`: `rows` and `notice`, tree-checked like any viewer), and plans and renders them as above:

- **The area** (subject: its records scope):
  - the governing SOP and its state, from the document register;
  - the records (the entry's list query; an empty scope reads "Planned, 0 records");
  - the findings of the named package, kept to the area's rule ids, or "not installed" when it is not;
  - the RACI; a row click picks the person the training query is filtered by (unfiltered until then: an optional
    param, ktonpkg v0.9.10);
  - training, documents (from the register, as links) and approvals.
- **A record**, opened from a list row: its fields (the record query, bound to the record's IRI), the area's actions,
  its approvals and its history. Its subject is the record's latest claim, as the record query answers it in the
  shell, never a claim a frame names.
- **Actions** are the area's controls. A decision goes through the sign dialog with the person key, a record is
  written with the agent key and no dialog; both go into the area's records scope, and the re-check before `say`
  applies. Fields the template requires and the act leaves open are asked by the shell (a pick for values).
- **Approvals** get a column `counts`: an approval counts only as `approved` signed by the window's person key or
  a key in a person tier; a rejected outcome or an agent key's approval does not.
- The register is the area's own package, else the admitted package that brings the queries `documents` and
  `document` (`$key`). There is no code for any one area: a test checks the source for the S6 packages' names.

Everything about packages comes from the cockpit: `cockpit ui list --json` (v0.5.4) for packages, admission,
refusals, ui entries, blocks, compositions (with their hash) and members (role, name, hash), and
`cockpit ui cat <package> <hash>` for a member's bytes, checked against the hash again. The shell reads no
package folder. `graph@1` reads
`cockpit show --json`: union, keys, names and the admitted packages' build keys (`packages`, passed on
unchanged; a label, never trust). Planned params go to the cockpit as typed terms (`bindTerms`); a query or
template name two packages bring is asked for as `<package>/<name>`.

## Build and test

Node 22 (`.nvmrc`). From `extension/`:

```console
$ npm ci
$ npm run typecheck
$ npm test              # unit tests (node --test), nothing skips
$ npm run package       # out/kton-workbench.vsix
```

CI (`.github/workflows/ci.yml`, job `extension`) runs these when `extension/**` changed and
uploads the VSIX. There is no linter configured, so CI checks types only.

`npm run test:integration` runs the transport against a real `cockpit` binary and registry. It
needs `COCKPIT_IT_BIN` and `COCKPIT_IT_REPO`, and fails without them: it is not part of `npm test`.

### The e2e

`test/e2e/run.sh` runs the PR gate flows in a real editor:

- **Flows**: S1–S7, S9 and S10, numbered as in the shell flows. S6 (QM areas) runs in a second registry,
  `repo-s6`, opened as a second folder: its packages' field aliases would rename the lanes vocabulary's fields,
  since the view reads one alias file per registry.
- **Setup**: it seeds a throwaway registry with test identities (`qa-decider`, its agent key
  `qa-decider-agent`, `qa-requestor`), starts code-server with the packaged VSIX, and drives it
  with Playwright.
- **Checks**: after every signature it checks the registry from outside the editor.

```console
$ npm run package
$ test/e2e/build-cockpit.sh /tmp/wb-cockpit/cockpit       # this checkout's cockpit (ktonpkg v0.9.7)
$ test/e2e/run.sh /tmp/wb-e2e-$$ /tmp/wb-cockpit/cockpit   # a fresh, absolute work dir
```

- **Pinning**: images are pinned by digest: node 22, code-server 4.96.4, Playwright 1.49.1, and a
  static docker CLI from `docker:27-cli`. Playwright comes from `test/e2e/package-lock.json`
  through `npm ci`.
- **Output** in `test/e2e/out/`: screenshots, `smoke-results.json`, and `run.json` (a
  `kton-testrun/1` record; `testrun.schema.json`, checked by `npm test`). Only PNG and JSON are
  allowed there, and the runner fails if anything else appears.
- **Cleanup**: the work dir, with its test keys, is removed at the end (`KEEP=1` keeps it).

**Run it only on a dedicated, throwaway machine or runner.** The cockpit starts its SPARQL engine
through docker, so the code-server and sidecar containers get the host's docker socket. Access to
the docker socket is root on the host. CI runs it as the job "the VS Code extension, end to end" on
GitHub's hosted runner (a throwaway VM per job), on every change to Go code or `extension/`, with the
cockpit built from the same checkout. Never on a shared machine or a self-hosted runner.

## The gate for a PR

Before a PR to `extension/` is merged:

- the unit tests pass (`npm test`, no skips);
- the VSIX builds;
- the e2e job passes (CI runs it on every change to Go code or `extension/`).

The PR description lists its run.

## License

Apache-2.0, see [LICENSE](LICENSE).
