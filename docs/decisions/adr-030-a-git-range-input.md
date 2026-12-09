---
title: "A git-range input: a step is given the commits since..C of this checkout, as files it declares"
type: "decision"
project: "kton-cockpit"
date: 2026-12-09
status: "proposed"
tags: [architecture, workflow, holes, executor, git]
---

# ADR-030: A git-range input

## Status

Proposed 2026-12-09. Asked by MH (09.12., answer to proposal 22fe0c1f, on qm 8f1a772c A1): "a commit-without-push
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
   as to any folder. The git backend writes, with git alone: one pack (not thin) holding every commit, tree and
   blob of `since..C` and the full tree of each boundary commit (`since`, and the parent of any merged commit that
   lies outside the range), a `shallow` file naming those boundary commits, `refs/heads/range` at C,
   `refs/range/since` at `since`, `HEAD` pointing at `refs/heads/range`, and a `config` with `bare = true`. Every
   part is a regular file and no directory is empty, so staging it file by file (SPEC §7.5) keeps it a repository:
   `git --git-dir=<slot> log since..range` and `git diff since range` read it with nothing else. A step sees the
   range's commits and the state they start from, and no commit outside it.

3. **Checked before anything is staged**, each a refusal with code `workflow.range`: either side is not a full
   hash (a ref or a short hash would name something that moves); either is not a commit of this checkout; `since`
   is not an ancestor of C; `since` equals C (nothing in the range); the backend has no `RangeWriter`.

4. **Recorded by hash, as every input.** The folder's files are the step's inputs under the slot, so its record
   names each by hash (pack, index, `shallow`, the two refs, `HEAD`, `config`); the two refs name `since` and C in
   the bytes. A pack's bytes depend on git's version and are not promised to be the same on another machine: the
   record says what this step saw; two runs of one range may record different pack hashes, and the refs say
   that the range was the same.

5. **How it fits `Step.Paths` and the executors.** Nothing new in the executor port: the staged files are
   declared inputs, so the core puts them in `Step.Paths` as it does for every folder slot; the host executor
   copies them into its temporary directory (ADR-028 item 3), the container sees them under the mounted root. No
   executor reads `.git`, and `Hide` is unchanged.

6. **From a listen rule.** The value form `range:FROM..TO` of ADR-029 item 3, given a workflow rule, binds the
   rule's hole to `range:<FROM's value>..<TO's value>`; the rule counts only when that hole of the installed
   workflow is a folder slot (`HoleOf`), otherwise `listen rules` lists it with why, as for `value: claim`.

7. **General.** Any step of any workflow can take a range: a scan, a changelog, a build of what changed, a review.
   The cockpit says nothing about what the step does with it.

## Consequences

- A step looks at exactly the commits a claim or an operator names, on the host or in a container, without the
  checkout's git, and its record names what it looked at.
- The cost is the range's objects plus one tree per boundary commit, not the history.
- The core gains a binding form and one optional backend interface; `local` and improve refuse the form until they
  implement it.

## Out of scope

- A range from the root (no `since`), several ranges in one hole, ranges of another checkout or a federated source.
- A bundle file as the form (see Alternatives); a file-slot variant can come later if a step needs one file.
- What a step decides from the range, and any template for saying it: the consumer's.

## SPEC sections to change

- SPEC §7.5: the binding form `range:<since>..<C>` for a folder slot, its checks and refusal `workflow.range`, and what
  the folder holds.
- SPEC §10.5: a line that the range's files are declared inputs like any other (no executor change).
- SPEC §12.7: the value form `range:FROM..TO` for a workflow rule, which needs a folder hole (with ADR-029's change).

## Alternatives

- **A thin bundle `since..C` in a file slot:** exact and one file, but unreadable without `since`'s objects, which
  the step does not have.
- **A full bundle of C:** readable alone, but carries the whole history into every run.
- **A new hole type in ktonpkg:** the format is the kernel's; a binding form needs no change there.
- **Unhiding `.git` for such a step:** gives the step the trust base and every other commit.
