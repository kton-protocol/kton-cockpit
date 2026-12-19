---
title: "Everyone works on their branch: reading reads every branch, and bringing fotons to a branch brings their files"
type: "decision"
project: "kton-cockpit"
date: 2026-12-19
status: "proposed"
tags: [architecture, git, branch, federation, mainline, publish]
---

# ADR-039: Everyone works on their branch

## Status

Proposed. It follows MH's decision of 2026-12-19 (below) and amends ADR-034 (the records push). The build waits for
MH's go; until then ADR-034 and SPEC §12.1 hold as they are.

MH's decision (19.12., verbatim): "a person works on their branch, fotons to main and yes what is classically a merge
would here be a publish to main of selected fotons, which would then bring their files. the same mechanism as
bringing fotons to any other branch. the workflow everyone on branch end to main is convention. and the fotons on main
was actually just a thought to make the many files easier readible for the cockpit. if this is also easy if when
reading all branches, we can go for a consisten everyone works on their branch, the rest is policy how to use the
branches"

## Context

ADR-034 sends every record a branch writes to one plankton branch (`main`), so that one source naming `main` reads
everyone's records. It sends records only: the files, claims and notes stay on the branch, and the locators keep
naming the branch commit. MH's rule for working in one repository is that everyone works on their own branch.
Bringing work to `main` is a choice of which fotons go there, not a push of everything, and it brings the files those
fotons name. ADR-034's records push was a way to make the many branches readable. It is not needed if reading every
branch is just as easy.

What v0.5.40 does, as checked on 19.12.:
- A git source reads one branch of a remote (`{"remote": …, "branch": …}`); two branches of one remote share one
  fetch (SPEC §9.8). Reading all branches means one source per branch, added by hand.
- `persist.records` (ADR-034) is off until configured; `cockpit init` does not set it.
- No command brings chosen fotons, or their files, to another branch.

## Decision

1. **Everyone works on their branch.** That is the model. Which branch holds what, and whether work ends on `main`,
   is policy, not something the cockpit enforces.
2. **Reading reads every branch.** A git source can name every branch of its remote instead of one
   (`{"remote": …, "branches": "all"}`). A read fetches every head once, as two branches of one remote share one fetch
   today, and takes the union of their records. Trust is the reader's own tiers, as for any source. A branch the
   remote no longer has is no longer read. The reader's own branch is read from its own store, as now.
3. **Bringing fotons to a branch brings their files.** One mechanism, for `main` and for any other branch: name the
   fotons and the target branch. The cockpit adds those records to the target's registry through the kernel's union,
   as the records push does (`cockpit.CopyRecords`, `CopyRecordBlobs`). It also writes the bytes each foton's
   output locators name, at the same paths, verified by their hashes. All of this goes in one commit on the target's
   head, without checking the target out and without force. Nothing is merged: the source branch is not an ancestor
   afterwards. The locators keep naming the commit that first held the bytes. A path the target already holds with
   other bytes is refused and named, before anything is written. No claim travels: what the fotons mean on the
   target is said there by a claim the bringer signs in the target's scope, written on the target. Plankton goes to
   `main`, and nekton does not. Others' claims about the fotons are read where they were made, through rule 2.
4. **The records push becomes optional policy.** `persist.records` stays for a project that wants every record on
   one branch, and nobody needs it to read the others (rule 2).

## Consequences

- One source line reads everyone. The guides stop telling a reader to add `federation add … --branch person/<x>`
  per person.
- `main` holds what was chosen, with its files. Under ADR-034 it held every record and none of the files.
- Rule 3 is a new act in the git backend (branches are the backend's, ADR-027). Under ADR-009 it needs a CLI, an MCP
  and a Go form, is off until enabled, and has SPEC clauses and tests. Its name is for the build; `publish --to
  <branch> <foton>…` keeps it under the verb it extends.
- Local mode has no branches, so rules 2 and 3 are refused there as `records.unsupported` is today.
- Committed configuration (trust tiers, `.kton/keys/<tier>/`, sources) stays per branch. A project sets its tiers on
  `main` before anyone branches, as the guides say.

## Open for MH

- Whether rule 3 departs from the working model, where plankton goes to `main` and nekton does not, and also
  carries the branch's claims about the chosen fotons. This ADR assumes not: they are read through rule 2.
- When to build it: after the freeze, or as an exception now.
