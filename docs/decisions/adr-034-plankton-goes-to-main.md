---
title: "Plankton goes to main; nekton and work files stay on the branch"
type: "decision"
project: "kton-cockpit"
date: 2026-12-15
status: "accepted"
tags: [architecture, backend, git, plankton, branches, modules]
---

# ADR-034: Plankton goes to main; nekton and work files stay on the branch

## Status

Accepted by MH 2026-12-15 as written (kton-coordination 5fc19f81): every foton to main, blobs of blob-only fotons
go with it, ADR-029's gate A; package fotons were to wait for D3, which MH dropped the same day ("we just talk
hashes and kton does not know about git", kton-coordination b7e45dc3): they go like every other foton. Proposed 2026-12-15. Carries out MH's D1 (15.12.,
recorded in MODEL section 4, kton-coordination 12f710b4): "plankton goes to main, the files only when published.
another branch can be specified as plankton branch if main is blocked", read as every foton goes to main (or the
configured plankton branch) as it is created. It answers the question ADR-031 left open
(what keeps a branch's nekton out of main): nothing is merged, so nothing has to be kept out. Rules:
kton-coordination `MODEL-branches-scopes-main.md` (MODEL), sections 0–1 (branches are a user's work and stay; a
branch is a scope; plankton reaches main, nekton never does) and D2 in section 4 (common scopes on main, the push
as the lock). MH asked "when do we merge?": never.

## Context

Today every write commits on the checkout's own branch and pushes that branch (ADR-027 item 4, SPEC §12.1); plankton,
nekton, kept notes, blobs and the published work files all sit in that branch's tree. Under MH's model branches are
never merged, so a branch's fotons would reach main only if someone merged. A git merge would also carry the
branch's nekton (MODEL problem 1) and rewrite co-signed record files (problem 2).

An experiment (15.12., cockpit `origin/main` at #648, plankton/nekton v0.5.6, two users on two branches of one bare
remote) wrote plankton onto main with git plumbing, never checking main out: fetch main, extract
`main:.kton/plankton`, union the branch's store into it through the kernel, build the tree in a temporary index,
`commit-tree -p origin/main`, push without force, redo on a rejected push. Concurrent pushes for four rounds: each
round one push was rejected and succeeded on the redo. A fresh clone of main read every record; `material.jsonl` had
no duplicates. Two users publishing the same run from the same commit gave identical payloads, so one foton with
**two** signatures on main, both verifying; a plain file copy would have dropped one. Only identical payloads
co-sign: the kernel's union keeps the stored payload of a twin and drops an envelope whose payload differs, without
an error (kton #361). Today's publish keeps locators beside the signed payload, as `kton-locator/v1` material, so
the same run published on two branches has one payload and co-signs on main, each branch's locators carried beside
it (found while building, #672). Differing twins arise only from older records that carry locators in the signed
bytes.

## Decision

1. **Every foton a branch checkout persists also goes to the plankton branch.** The plankton branch is `main`
   unless the configuration names another (`persist.records: {"branch": "records"}`, the same key `repo.branch` and
   a git source use; for a host where main takes pull requests only). The block absent: nothing changes (a
   one-writer repository, MODEL section 0). An installed package's fotons go like any other; its seal (nekton) stays on its branch and a reader checks
   it by hash from its read sources (MH 15.12., D3 dropped). After a write is persisted on its own branch (so the records' locators name a
   commit that exists), the writer:
   1. fetches the plankton branch and takes its base commit and its `.kton/plankton` into a temporary directory;
   2. adds every record of this checkout's store that the base lacks **through the plankton kernel's union**
      (`Registry.Add`, `CarryMaterial`), never by copying files, so a co-signature of an identical payload is
      kept, with each branch's locator material carried beside it. For a twin whose payload differs (an older record
      carrying its locators in the signed bytes) the first on the plankton branch wins: its payload and signer stay, the later envelope does
      not reach it. Each branch's own store keeps its own record, and readers reach it through a source naming that
      branch;
   3. commits onto the base without checking it out, with only `.kton/plankton` paths (and item 3's blobs) changed;
   4. pushes `<commit>:refs/heads/<branch>` without force. A push refused because the branch moved is redone from
      step 1 on the new head: the push is the lock (D2). A crash leaves only an unreferenced commit.

   The git work is an **optional backend port**, `backend.RefWriter` (`Base`: fetch and extract named paths of a
   ref; `Write`: commit a directory's paths onto a base and push without force, answering `Moved` when the ref moved
   and a refusal otherwise). The git backend implements it; `local` and improve have none, and `persist.records`
   there is refused `records.unsupported`. Nothing is kept about what was sent: "pending" is computed each time as
   the records the plankton branch lacks (no cockpit-owned state, SPEC §13).

2. **A store's local files never travel.** `.seq`, `peers.json`, locks and temporary files are not written into the
   plankton branch's tree, the same list #651 keeps out of git.

3. **Blobs a foton names go with it** when its bytes exist only as blobs: an index query run or a reproduction
   (`indexmod/queryrun.go`, `reproduce.go`) names `query.rq`, `manifest.json`, `result.json` and the pinned lists
   by hash and carries no locator. Those blobs are added under `.kton/blobs/` in the same commit; they are
   content-addressed, so they never conflict.

4. **Work files stay on the branch.** A foton's outputs reach main only when published there; a publish to main is a
   separate, explicit step (the recorder's P4), a follow-up of this ADR and not designed here.

5. **Nekton, kept notes and `say`'s blobs stay on the branch**: scope files, `unscoped.nekton.jsonl`,
   `.kton/kept/`, and the bytes `say` keeps of the files a claim is about.

6. **Readers.** A branch reads its own records from its own store as today (the store stays in its tree and is the
   writer's outbox). It reads others' through a git federation source naming the plankton branch (`{"remote": …,
   "branch": "main"}`, ADR-027 item 9); the union dedups a record present in both. Locators keep pointing at the
   branch commit that holds the bytes, fetchable while the branch exists (MODEL section 0: branches stay); a host
   squash or rebase breaks them (MODEL problem 8).

7. **Offline, or rejected again and again.** The write itself succeeds: the record is signed, stored and
   committed on the branch. The writer redoes a moved ref a bounded number of times; then, or when the fetch or
   push fails (offline, no push rights, a protected branch), the answer carries `pending` `{code: records.pending,
   reason}` with git's answer, as `store.busy` does (SPEC §12.1). The next write or `cockpit sync` sends every
   record still missing. `doctor` says how many records the plankton branch lacks and why the last push failed.

8. **Module, core port.** The port is core backend API (as `CommitPusher`, ADR-029). The writer is a module,
   `mainline`, not imported by the core (PRINCIPLES.md 1): a plain reader and writer of plankton and nekton does
   not need it. Under ADR-033 it is a unit in the `recorder`, `lanes` and `full` presets (MH 15.12., kton-coordination
   4295b586: every record to main is for repositories with parallel writers), off until a repository configures it; its own
   section, `persist.records`, turns it on, and a configuration naming it in a binary without the unit is refused
   `module.absent`. It runs after the branch's persist (a new hook point: today's record hooks run before the
   commit). The union is the kernel's (principle 5).

9. **The same port serves D2's common scopes on main**: Base takes main's scope file, the core signs on its head,
   Write pushes, a moved ref means signing again on the new head. A later ADR designs it.

## ADR-029's push gate (MH 15.12.: A)

With `persist.share: false` the branch is pushed only by `push.commit`. Records pushed to main would reach the
remote before the branch's files are shared; their locators name commits not yet on the remote.

- **A, decided. The gate applies to the records push too.** With `share: false` the writer sends only records whose
  locators' commits the remote branch already holds; `push.commit` succeeding is what releases them.
- B, not chosen. The records push is exempt. Records are content-addressed and carry their signatures; a record on main
  says what was signed, not that the bytes are public. Locators resolve once the branch is pushed.

## What D1 covers (MH 15.12.)

- **Every foton, decided.** This ADR reads "plankton goes to main" as every foton, always. The
  other reading is plankton reaching main only when someone publishes (the alternative "on demand" below). Same
  code; it decides whether `mainline` runs on every write or only on a publish step.
- **Blobs before publish: they go, decided.** Item 3 puts a blob-only foton's bytes on main (an index query run's `result.json`,
  `manifest.json`, the pinned lists) before any publish. That sits against "the files only when published". Either
  they go (main can check the record) or they stay on the branch until published (main holds the record, not its
  bytes).
- **Package fotons go too (MH 15.12., D3 dropped, kton-coordination b7e45dc3).** An installed package's fotons go to
  the plankton branch like any other; its seal stays on its branch, and a reader checks it by hash wherever it reads
  it from.

## Not decided here

- D3 (package nekton): dropped by MH 15.12.; nothing travels with a package's fotons but the fotons.
- D5 (the read list): decided by MH 15.12. without a list signed in main: lane claims for lanes (ADR-035, 58af3812),
  member claims for recorder users (b7e45dc3), each read through the reader's tiers. This ADR does not depend on it.

## Consequences

- A checkout on the plankton branch itself receives other branches' records there, so it fetches and merges before
  its own push, as any git checkout whose branch others write; a co-signed record file changed on both sides can
  conflict there. The writer never pushes from the plankton branch (its own push is the records push).
- Main holds every branch's fotons without a merge (of differing twins, the first); branches hold their nekton, kept notes and work files.
- A second ref is written; the guard still binds first, the remote is the bound `origin` and the ref comes
  from the configuration.
- ADR-031's merge consequences are gone (#652 rewrote ADR-031 to MH's model and removed its merge test);
  #651 keeps plankton's `material.jsonl` union-mergeable for repositories that merge anyway.
- A host whose main accepts pull requests only rejects every records push until `persist.records.branch` names
  another branch.
- Size (from the experiment): the port about 250 lines, the module 300–400, about 600–900 with tests.

## SPEC sections to change (when accepted)

- SPEC §12.1: the records push to a second ref: when it runs, the union, what never travels, the blobs, `records.pending`.
- SPEC §5.4: the records push binds first; the ref is the configured one; not caught: a ref rewritten on the host.
- SPEC §8.5: a pointer to D2's common scopes on main (the same port), once designed.
- SPEC §9.8: a source naming the plankton branch is how a branch reads others' records.
- SPEC §6 / schema: `persist.records`, the `mainline` unit, `records.unsupported`.

## Migration

Nothing moves. Existing repositories keep their stores; main repositories that already merged branch scopes keep
them (ADR-031 item 7). The first write after `persist.records` is set sends every record the plankton branch lacks.

## Alternatives

- **A side branch per branch for nekton (`kton/nekton/<b>`), plankton merged by git:** keeps merging as the way
  plankton reaches main and changes every reader (a second store, T17's log check, a second source per branch), about
  1.0–1.5k lines. It answers a premise MH dropped ("when do we merge?").
- **Merging branches into main:** carries nekton into main (MODEL problem 1) and conflicts on co-signed record
  files and `material.jsonl` (problem 2).
- **Writing records onto main by copying files:** drops a co-signature on main (the experiment's intermediate
  commit had one of two).
- **Plankton to main only on demand** (`publish --to main`): smaller in practice, but leaves main without fotons
  that branch claims name. It is the other reading of D1 (open question above), not rejected by MH.
- **No store in the branch's tree** (the own store in a worktree of main): changes every writer and the store's
  location, and gives nothing extra.
