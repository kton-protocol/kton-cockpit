---
title: "A plain git backend for any remote; GitHub as an extension on top of it"
type: "decision"
project: "kton-cockpit"
date: 2026-12-07
status: "proposed"
tags: [architecture, backend, git, github, federation]
---

# ADR-027: A plain git backend, GitHub on top

## Status

Proposed 2026-12-07. Asked by MH (07.12., kton-coordination a50f0e51): "a plain git backend … It works with any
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
   binary, in order, whether one serves a repository. `cockpit/defaults` links git, github and local; a binary
   without github still has mode `git` for every remote. The core imports neither (PRINCIPLES.md 1).

2. **The repo block.**

   ```json
   "repo": { "remote": "git@bitbucket.org:org/repo.git", "branch": "persona/a" }
   ```

   - `remote` (required unless the GitHub shorthand below): the remote as given, any form git takes: `https://`,
     `ssh://`, scp-like `user@host:path`, `file://`, an absolute path, or a path relative to the repository root.
   - `branch` (optional): the branch this checkout writes. Absent: whichever branch is checked out.
   - `owner` + `name` stay as the GitHub shorthand, served by the GitHub host exactly as today. A block with both
     `remote` and `owner`/`name` is refused: one place, named once.

3. **Bind** (SPEC §5.2, generalised). The configuration sits at the repository root (unchanged). `git remote
   get-url origin` must equal `remote` after normalisation: scp-like becomes `ssh://user@host/path`; for a network
   URL the host (lower-cased) and path compare, with user, password, scheme (`ssh`/`https`/`http`/`git`), a trailing
   `/` and `.git` ignored, since they are transports to the same repository; a `file://` URL or a path compares as
   the absolute, symlink-resolved path. With `branch` set, the checked-out branch must be it (a detached HEAD is
   refused). Both are read on every call, nothing cached. For the shorthand, the GitHub host compares owner and name
   as today. Still not caught (SPEC §5.4): a duplicated clone of the right repository.

4. **Persist.** `internal/gitops` CommitAndPush, unchanged: commit the written paths, push `origin HEAD`, i.e. the
   checkout's own branch; a rejected push is `Revision.Rejected`. Authentication is git's own (ssh agent, credential
   helper); the plain backend sends no token. The `GITHUB_TOKEN`/`GH_TOKEN` header moves into the GitHub host and is
   sent only to a GitHub remote, which also stops it reaching a non-GitHub origin. No new token or guard (MH 02.12.).

5. **Locate.** A plain remote has no web permalink, so the locator names remote, commit and path in the SPDX
   VCS form: `git+<remote URL>@<commit>#<path>` (e.g. `git+ssh://git@bitbucket.org/org/repo.git@<sha>#.kton/…`).
   The remote is written as a URL (scp-like as `ssh://`, a path as `file:///abs`), never with a password. No commit
   (commits off) gives no locator (`ok=false`), as today. A locator is carried, not covered (kton §6.1); one naming
   a local path resolves only on that machine, which it says plainly. A GitHub remote keeps its
   `raw.githubusercontent.com` permalink.

6. **Fetch.** The git backend handles `git+…@<commit>#<path>`: a bare clone per remote in the user cache (as
   GitHub's fallback keeps today), fetched into only when the commit is missing (all branches, then the commit
   itself), then `git show <commit>:<path>`. The caller checks the hash. Raw GitHub locators are fetched by the
   GitHub host, reached through the git backend.

7. **Sync, Head, Status.** As today, moved into the plain backend: Head is HEAD; Sync merges `origin <branch>`
   (named explicitly, not an upstream setting; never a rebase; a conflict aborts) and pushes when sharing; Status
   compares index and working tree.

8. **Propose (init).** Writes `{"remote": <origin as given>}`. With the GitHub host linked and a github.com
   origin, init writes `{"owner", "name"}` as today. No origin: `remote` empty, and doctor asks for it.

9. **Federation sources name a remote and a branch.**

   ```json
   { "name": "gregor", "remote": "git@bitbucket.org:org/repo.git", "branch": "persona/gregor" }
   ```

   `kind` may be left out when `remote` is given (it is `git`); `path` narrows to a subdirectory as before; no
   `branch` reads the remote's default branch. The existing `{"kind": "git", "url": …}` is the same source
   (`url` = `remote`); giving both is refused. In the repository's source cache there is one bare mirror per
   normalised remote; each source is a `git worktree` of it at its branch, read in place. Several sources on one
   remote share the mirror: the first read clones it once, `federation pull` fetches it once and moves every
   source's worktree to its branch's new head. Nothing is copied into the own registry; the cache stays derived and
   under the existing source lock. An old per-source clone in the cache is replaced on first read.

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
