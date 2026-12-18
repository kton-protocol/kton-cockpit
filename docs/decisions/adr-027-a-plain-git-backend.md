---
title: "A plain git backend for any remote; GitHub as an extension on top of it"
type: "decision"
project: "kton-cockpit"
date: 2026-12-07
status: "accepted"
tags: [architecture, backend, git, github, federation]
---

# ADR-027: A plain git backend, GitHub on top

## Status

Accepted by MH (07.12., kton-coordination eba234b8: accepted as merged in #418), proposed 2026-12-07; kton-review's
go on #418 at 7031041, merged as 4d21541; built in #420. Revised the same day for kton-review on #418 (R1–R6, N1–N3). Asked by MH (07.12., kton-coordination a50f0e51): "a plain git backend … It works with any
git remote (Bitbucket, a bare repo, GitHub alike): init reads the remote as given, commits and pushes the
checkout's own branch, fetches, and a federation source can name a remote and a branch. The GitHub backend becomes
an extension on top of it, not the base."

## Context

Mode `git` (the default) is `cockpit/backend/github`: the configuration names a GitHub `owner`/`name`, the guard
parses `origin` as a github.com URL, locators are `raw.githubusercontent.com` permalinks, and a push sends
`GITHUB_TOKEN`/`GH_TOKEN` as an HTTP header to whatever origin is. A Bitbucket or bare-repository checkout cannot
be bound at all. A `git` federation source clones a URL and resets to `origin/HEAD`, so it reads only the default
branch (lanes test 1, 02.12., finding 1): the persona dry run (each persona's scope on its own branch of one
Bitbucket repository, reading the others' branches) needed read-only checkouts and scripts.

## Decision

1. **`cockpit/backend/git` is mode `git`.** It registers the mode and implements Binder, Persister, Locator,
   Syncer, Inspector, Fetcher and Proposer with git alone. `cockpit/backend/github` no longer registers a mode: it
   registers a *host* with the git backend (`git.RegisterHost`), and the git backend asks the hosts linked into the
   binary, in registration order, whether one serves a repository; hosts MUST NOT overlap (two serving one
   configuration is a programming error, as two backends for one mode are). `cockpit/defaults` links git, github and local; a binary
   without github still has mode `git` for every remote. The core imports neither (PRINCIPLES.md 1).

2. **The repo block.**

   ```json
   "repo": { "remote": "git@bitbucket.org:org/repo.git", "branch": "persona/a" }
   ```

   - `remote` (required unless the GitHub shorthand below): the remote as given, any form git takes: `https://`,
     `ssh://`, scp-like `user@host:path`, `file://`, an absolute path, or a path relative to the repository root.
   - `branch` (optional): the branch this checkout writes. Absent: whichever branch is checked out. Either way a
     detached HEAD is refused by Persist and Sync, since there is no own branch to push.
   - `owner` + `name` stay as the GitHub shorthand, served by the GitHub host exactly as today. A block with both
     `remote` and `owner`/`name` is refused: one place, named once.

3. **Bind** (SPEC §5.2, generalised). The configuration sits at the repository root (unchanged). `git remote
   get-url origin` must equal `remote` after normalisation: scp-like becomes `ssh://user@host/path`; for a network
   URL the host (lower-cased, port included: `ssh://host:7999` is not `https://host`) and path compare, with user,
   password, scheme (`ssh`/`https`/`http`/`git`), a trailing `/` and `.git` ignored, since they are transports to the
   same repository; a `file://` URL or a path compares as the absolute, symlink-resolved path. Where a server's ssh
   and https paths differ (Bitbucket Server's `/scm/`), they do not compare equal and Bind refuses; the refusal
   names both normalised forms, so the fix (write the remote as origin has it) is visible. **Every push URL**
   (`git remote get-url --push --all origin`, which differs from the fetch URL when `pushurl` is set) must compare
   equal too: Persist and Sync write there, so the guard covers what is written to. With `branch` set, the
   checked-out branch must be it. All read on every call, nothing cached. For the shorthand, the GitHub host
   compares owner and name of the fetch URL as today, and its push URL stays unchecked (existing configurations and
   their test fixtures push to a local `pushurl`): SPEC §5.4 names that as not caught for the shorthand. Still not
   caught in either form: a duplicated clone of the right repository.

4. **Persist.** `internal/gitops` CommitAndPush: commit the written paths, push `origin HEAD`, i.e. the checkout's
   own branch; a rejected push is `Revision.Rejected`. Authentication is git's own (ssh agent, credential helper);
   the plain backend sends no token. Today gitops' push reads `GITHUB_TOKEN`/`GH_TOKEN` itself; it gains one switch,
   `gitops.Git.GitHubToken`, off by default, and only the GitHub host's Persist (a `HostPersister`) turns it on, and
   only when every push URL of origin is on github.com. So a GitHub token no longer reaches a non-GitHub origin. No
   new token or guard (MH 02.12.).

5. **Locate.** A plain remote has no web permalink, so the locator names remote, commit and path in the SPDX
   VCS form: `git+<remote URL>@<commit>#<path>` (e.g. `git+ssh://git@bitbucket.org/org/repo.git@<sha>#.kton/…`).
   The remote is written as a URL (scp-like as `ssh://`, a path as `file:///abs`), never with a password. An ssh
   remote has an `@` of its own, so the parse is anchored on `@<40 or 64 hex>#`; the path is percent-encoded as SPDX
   says (`%`, `#`, space and other non-URL characters), and Locate and Handles share the one grammar. No commit
   (commits off) gives no locator (`ok=false`), as today. A locator is carried, not covered (kton §6.1); one naming
   a local path resolves only on that machine, which it says plainly. A GitHub remote keeps its
   `raw.githubusercontent.com` permalink.

6. **Fetch.** The git backend handles `git+…@<commit>#<path>`: a bare repository per remote in the user cache,
   with the refspec written (`git clone --bare` sets none, so a plain `git fetch origin` would bring only the
   remote's HEAD): fetched into only when the commit is missing (`+refs/heads/*:refs/heads/*`, then the commit
   itself), then `git show <commit>:<path>`. A remote taken from a locator is always passed after `--`, and one
   starting with `-` is refused, so it is never read as an option. The caller checks the hash. Raw GitHub locators
   are fetched by the GitHub host, reached through the git backend; its clone fallback gets the same refspec fix
   (today it misses a commit on a non-default branch made after the cache's clone).

7. **Sync, Head, Status.** As today, moved into the plain backend: Head is HEAD; Sync fetches and merges origin's
   branch of the name checked out here (the configured `branch`, or without one the current branch; named
   explicitly, not an upstream setting; a branch origin lacks yet is nothing to take in; never a rebase; a conflict
   aborts) and pushes when sharing; Status compares index and working tree.

8. **Propose (init).** Writes `{"remote": <origin as given>}`. With the GitHub host linked and a github.com
   origin, init writes `{"owner", "name"}` as today. No origin: `remote` empty, and doctor asks for it.

9. **Federation sources name a remote and a branch.**

   ```json
   { "name": "b", "remote": "git@bitbucket.org:org/repo.git", "branch": "persona/b" }
   ```

   `kind` may be left out when `remote` is given (it is `git`); `path` narrows to a subdirectory as before; no
   `branch` reads the remote's default branch. The existing `{"kind": "git", "url": …}` is the same source
   (`url` = `remote`); giving both is refused. The layout, in the repository's source cache: one bare repository
   per normalised remote (`git init --bare`, `remote add origin <remote>`, fetch refspec
   `+refs/heads/*:refs/remotes/origin/*`), and per source a detached worktree of it (`worktree add --detach <dir>
   origin/<branch>`), read in place. Branches live only as remote-tracking refs and every worktree is detached, so
   no checked-out branch ever blocks a fetch. Several sources on one remote share the bare repository: the first
   read makes it with one fetch; `federation pull` fetches it once per remote and then runs `checkout --detach
   origin/<branch>` in each source's worktree. Nothing is copied into the own registry; the cache stays derived and
   under the existing source lock. An old per-source clone in the cache is replaced on first read. (A source's copy
   changes only on a pull: `federation pull`, `sync`, or, since the dryrun1-personas finding fb17f040, a
   listener's own pull before its passes, SPEC §12.7.)

## Amendment (build, #420)

Item 3 for the `remote` form reads origin's URL and push URLs **as the repository's configuration writes them**
(`remote.origin.url`, `remote.origin.pushurl`), before a machine's `url.<base>.insteadOf` rewrite: `git remote
get-url` applies the rewrite, so a checkout whose origin names Bitbucket but whose machine maps it to a mirror or a
local bare repository would be refused for naming the remote it names. A rewrite is the machine's transport, set
outside the repository; SPEC §5.4 names it as not caught. init (item 8) writes origin as written too. The shorthand
keeps `get-url`, as before; the GitHub token decision keeps the effective push URLs, since that is where a token
would go.

## Amendment (build, cockpit-runtime's fresh container, 18.12.)

Item 8's "No origin: `remote` empty, and doctor asks for it" did not hold: a configuration with an empty `remote`
fails to load, so doctor, keygen and `cockpit config` all refused it, and adding the origin afterwards did not repair
it. init in a working tree without an origin now refuses and writes nothing, naming `git remote add origin <url>`
(SPEC §5.2). Local mode is not proposed there instead: it is refused once the origin is added (SPEC §5.3).

## Compatibility

- `{"owner", "name"}` configurations: the same guard, permalinks, raw fetch and token push as before, now through
  the GitHub host. Their tests stay unchanged.
- `{"kind": "git", "url": …}` sources read as before; only the cache layout changes, and the cache is derived.
- A remote on github.com given as `remote` is served by the GitHub host for locate, fetch and push auth; the guard
  is the plain comparison of item 3.

## Consequences

- A Bitbucket or bare-repository checkout binds, persists, locates and fetches with git only.
- The persona dry run needs no scripts: each persona's checkout is on its own branch (`branch` set), and its
  `federation.sources` name the same remote with the others' branches.
- GitHub specifics (PRs, releases, checks) have a place to go: the GitHub host, not the base.

## Alternatives

- **A new mode (`plain`) beside `git`:** every non-GitHub repository would need a mode line, and the default would
  stay GitHub; MH asked for git as the base.
- **GitHub as a backend wrapping git and registering `git` itself:** one registration per mode means a binary
  without GitHub would have no `git` mode; the host registration keeps GitHub removable.
- **Locate `ok=false` for plain remotes:** records would carry no way back to their bytes; `run-from` and readers
  on other machines need one.
