---
title: "A git-range input: a step is given the commits since..C of this checkout, as files it declares"
type: "decision"
project: "kton-cockpit"
date: 2026-12-09
status: "accepted"
tags: [architecture, workflow, holes, executor, git]
---

# ADR-030: A git-range input

## Status

Accepted by MH (09.12., kton-coordination 91888733: accept both as written), proposed 2026-12-09. Asked by MH (09.12., answer to proposal 22fe0c1f, on qm 8f1a772c A1): "a commit-without-push
setting, a general push-exactly-commit action and a git-range input; the condition lives in qm templates and
rules. Two small ADRs + builds." The second of the two; the first is
[ADR-029](adr-029-push-exactly-a-commit.md).

## Context

A step that is to look at what a range of commits changed cannot read this checkout's git: `.git` is among the
hidden paths every executor empties (`Step.Hide`, SPEC §10.2), the host executor copies only what the step declares
(`Step.Paths`, ADR-028 item 3), and the step's record names only its declared inputs. A hole of an installed
workflow (`ktonpkg.Hole`, looked up by `workflowmod.HoleOf`) is a file slot, a folder slot (ending in `/`, every
regular file in it an input, SPEC §7.5) or a parameter. What is missing is a way to bind a hole to "the commits
`since..C` of this checkout" so that the step sees those commits and its record names them by hash.

A git bundle of `since..C` is git's own form of a range, but it is thin: it names `since` as a prerequisite and
deltas against its objects, so it cannot be read without `since`'s objects (`git index-pack` on such a pack:
"pack has 1 unresolved delta"). A bundle of all of C's history can be read alone, but costs the whole history per
run (qualification 82e2ce18: a checkout of 4.9 GB copied per step).

## Decision

1. **A binding form, not a new kind of hole.** A folder hole MAY be bound to `range:<since>..<C>`, both full
   commit hashes of this checkout (`workflow run --bind NAME=range:<since>..<C>`, Go `bindings[NAME]`, and a
   workflow tool over MCP alike, since the form is read by `workflowmod`, not by the CLI). The hole format of
   ktonpkg stays as it is (PRINCIPLES.md 5). Bound to a file slot or a parameter, the form is refused
   (`workflow.range`), so `range:` never reaches a step as a path or a string.

2. **What the step gets: a shallow bare repository of the range, as plain files.** The core asks the backend,
   through a new optional port `backend.RangeWriter` (`WriteRange(ctx, r Repo, since, commit, dir)`), for the
   range written into a fresh directory of the run (`<run>/.range/<hole>/`), then binds the hole to that directory
   as to any folder. The objects are every commit, tree and blob of `since..C`, and each **boundary commit**
   (`git rev-list --boundary C ^since`: `since`, and any parent outside the range of a commit inside it, such as
   the fork point of a branch merged after `since`) with its full tree, its root tree included (`git ls-tree -r
   -t` lists only the entries below the root, so the root tree is added by itself). The directory holds one pack
   and its index, a `shallow` file naming the boundary commits, `refs/heads/range` at C (a loose ref), one
   `packed-refs` file holding `refs/range/since` at `since` and one `refs/range/boundary/<hash>` per boundary
   commit (sorted by name, under git's header `# pack-refs with: peeled fully-peeled sorted `), `HEAD` pointing at
   `refs/heads/range`, and a `config` with `bare = true`. *(Amended on kton-review F3 of #531: the since and
   boundary refs were loose files, one per boundary commit, so a second range written where another was left the
   first's boundary refs committed.)* So every range has the same paths (`HEAD`, `config`, `shallow`,
   `packed-refs`, `refs/heads/range`, and the pack and its index under `objects/`), and a range written where
   another was replaces it path for path. Every part is a regular file and no directory is empty, so staging it file by
   file (SPEC §7.5) keeps it a repository that git reads with nothing else (`fsck`, `log`, `diff`, `cat-file`).

   The boundary commits are in the slot, with their trees, so that a diff has a base; they are not part of the
   range. `git log since..range` is therefore not the range when a branch merged after `since` forked before it:
   it also lists that fork point (history base → two → three = `since`, a branch from base merged after `since`:
   `since..range` lists four, the merge, the branch's commit **and base**). The range is
   `git log range --not --glob='refs/range/boundary/*'` (equally `git log range --not $(cat shallow)`), and a
   step MUST exclude every boundary commit, not only `since`. `git diff since range` is the change the range made.

3. **Checked before anything is staged**, each a refusal with code `workflow.range`: either side is not a full
   hash (a ref or a short hash would name something that moves); either is not a commit of this checkout; `since`
   is not an ancestor of C; `since` equals C (nothing in the range); the backend has no `RangeWriter`.

4. **The slot's bytes are a function of the range, and recorded by hash.** Input hashes are part of the foton
   (kton §6.5), so a slot whose bytes depended on the git that wrote it would give two producers of one step on
   one range two fotons, neither a reproduction of the other (SPEC §8.2). The git backend therefore reads the
   objects with git (`rev-list`, `cat-file --batch`) and writes the pack and its index itself, in Go, without
   `git pack-objects` and without a new dependency: pack version 2, no deltas, objects in hash order, each object
   zlib-wrapped in stored blocks only (no compression, written by hand rather than through `compress/zlib`, so
   the bytes are fixed by the format, not by a library's encoder), and an index version 2 that follows from the
   pack; `packed-refs`, `refs/heads/range`, `shallow`, `HEAD` and `config` are fixed text, boundary commits in hash order. The pack's name is
   its checksum, so it too follows from the range. Tried on git 2.43 with the history above and with a 400 KB
   file (several stored blocks) and an empty one: written twice, byte for byte the same; `fsck --full`,
   `verify-pack`, `log`, `diff` and `cat-file` read it. The cost: objects are stored uncompressed, so the slot is
   about the size of the range's objects and the boundary trees as files, on disk while the step runs; only the slot's
   `packed-refs`, `refs/heads/range`, `shallow`, `HEAD` and `config` enter history (item 7). An index past 2 GiB of pack needs the
   index's large-offset table, written the same way. The object format is the checkout's (SHA-1; a SHA-256
   checkout gives the same layout with 32-byte names). The folder's files are the step's inputs under the slot,
   so its record names each by hash, and a step on a range is reproducible by another producer with another git.

5. **How it fits `Step.Paths` and the executors.** Nothing new in the executor port: the staged files are
   declared inputs, so the core puts them in `Step.Paths` as it does for every folder slot; the host executor
   copies them into its temporary directory (ADR-028 item 3), the container sees them under the mounted root. No
   executor reads `.git`, and `Hide` is unchanged.

6. **From a listen rule.** The value form `range:FROM..TO` of ADR-029 item 3, given a workflow rule, binds the
   rule's hole to `range:<FROM's value>..<TO's value>`; the rule counts only when that hole of the installed
   workflow is a folder slot (`HoleOf`), otherwise `listen rules` lists it with why, as for `value: claim`.

7. **The pack is recorded, not committed.** *(Amended 2026-12-09 on kton-review F1/N1/F2 of #531; status
   unchanged.)* The slot's files are the step's inputs and its record names each by hash. The pack and its index
   (the files under `objects/`) are not committed and get no locator: their bytes are a function of the range
   (item 4), so anyone holding the repository writes them again, byte for byte, with the same `RangeWriter` on
   the same range; committing them would add nothing a reproduction needs and would put an uncompressed snapshot
   (the boundary commits' full trees) into history on every run. The slot's `packed-refs`,
   `refs/heads/range`, `shallow`, `HEAD` and `config` are committed (a few hundred bytes): they name the range
   (`since`, C and every boundary commit), so the record says which range a reader writes the pack again from.
   They are the same five paths for every range (item 2), so a run in a folder an earlier range run used (a
   listen rule reuses its folder) replaces them and the committed slot names only the latest range. The core takes the pack's files as a
   Go-only publish field, `PublishRequest.Regenerable`: inputs recorded by hash and left out of the commit and
   the locators. `workflow run` passes them there, removes the slot's `objects/` once the step is published, and
   removes `<run>/.range/<hole>/` when the run ends, succeeded or not, so no uncommitted file of the range stays
   in the work tree.

8. **General.** Any step of any workflow can take a range: a scan, a changelog, a build of what changed, a review.
   The cockpit says nothing about what the step does with it.

9. **The checkout form `range:@remote..@head`.** *(Amended 2026-12-09 on qualification f4adf43f; status
   unchanged.)* A claim that starts a run (a test result) need not carry `since` or C, so the range can also be
   named by the checkout: `since` is the head of the checkout branch's remote-tracking ref as last fetched
   (`refs/remotes/origin/<branch>`, the branch `repo.branch` or the one checked out, ADR-027), C the checkout's
   `HEAD`. These two names and only these, exactly `range:@remote..@head`: no other ref and no mix with a field
   (`range:@remote..x` is no range value), so nothing else moves under a run. The form is resolved to two full
   hashes when it is read, then bound exactly as `range:<since>..<C>`, so item 3's checks apply and the run
   records them by hash (`refs/range/since`, `refs/heads/range`) as for any range:
   - **As a listen rule's value**, for a workflow rule (a folder hole) and an action rule (`push.commit`, which
     receives `<since>..<C>`), resolved when the rule matches a claim, once per rule and claim. This is where the
     matching time is.
   - **As a binding** (`workflow run --bind NAME=range:@remote..@head`, Go bindings, MCP), resolved at the run's
     start, since `workflowmod` reads the form. It is not a value of `push.commit` itself: an action runs only
     from a rule, and the rule resolves it.
   Resolution goes through a new optional backend port, `backend.CheckoutRanger` (ADR-011 section 2a), which the git
   backend implements by reading the two refs here. It is refused `workflow.range`, a rule's call or run then
   ending failed with the reason: a backend without the port (`local`, improve); no branch checked out and none
   configured; no remote-tracking ref (never fetched, or the remote has no such branch), naming the ref;
   `since` equal to C (nothing committed since the last push: item 3's empty range, for `push.commit` too).
   **Nothing is fetched**: a fetch would move `since` while the rule resolves it, and the range would no longer
   start where this checkout last knew the remote to be. The tracking ref moves only when the checkout takes in
   (`cockpit sync`) or pushes (a push, `push.commit` included, updates it), so a range starts at the last
   exchange. A remote that moved since is not followed: `push.commit` finds it and refuses `push.moved` (its lease
   is at `since`). For `push.commit`, C is whatever `HEAD` is when the rule matches, not a commit anything looked
   at; a rule that pushes only what was looked at names the claim's fields (`range:FROM..TO`), as the result of a
   run on `range:@remote..@head` can carry them.

## Consequences

- A step looks at exactly the commits a claim or an operator names, on the host or in a container, without the
  checkout's git, and its record names what it looked at.
- The cost is the range's objects plus one tree per boundary commit, uncompressed, on disk while the step runs;
  only the slot's `packed-refs`, `refs/heads/range`, `shallow`, `HEAD` and `config` (a few hundred bytes) enter
  history (item 7).
- A step on a range is reproducible across machines and git versions: the same range gives the same input hashes.
- The core gains a binding form and one optional backend interface; `local` and improve refuse the form until they
  implement it.

## Out of scope

- A range from the root (no `since`), several ranges in one hole, ranges of another checkout or a federated source.
- A bundle file as the form (see Alternatives); a file-slot variant can come later if a step needs one file.
- What a step decides from the range, and any template for saying it: the consumer's.

## SPEC sections to change

- SPEC §7.5: the binding form `range:<since>..<C>` for a folder slot, its checks and refusal `workflow.range`, what
  the folder holds byte for byte, and that a step excludes every boundary commit.
- SPEC §10.5: a line that the range's files are declared inputs like any other (no executor change).
- SPEC §12.7: the value form `range:FROM..TO` for a workflow rule, which needs a folder hole (with ADR-029's change).
- SPEC §7.5 and SPEC §12.7 (item 9): the checkout form `range:@remote..@head`, its resolution and refusals.

## Alternatives

- **A thin bundle `since..C` in a file slot:** exact and one file, but unreadable without `since`'s objects, which
  the step does not have.
- **A full bundle of C:** readable alone, but carries the whole history into every run.
- **The pack written by `git pack-objects`:** compressed and smaller, but its bytes change with git's version and
  settings (delta choice, zlib level, threads), so the step's foton would too.
- **A new hole type in ktonpkg:** the format is the kernel's; a binding form needs no change there.
- **Unhiding `.git` for such a step:** gives the step the trust base and every other commit.
