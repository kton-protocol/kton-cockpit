---
title: "Closed scopes: sealed by a signed claim, left out of the index, loadable on demand"
type: "decision"
project: "kton-cockpit"
date: 2026-11-30
status: "parked (01.12.): invents closedAt before the kernel has it; finished dry-run sources leave the federations instead; see PRINCIPLES.md 5"
tags: [architecture, index, scopes, federation, performance]
---

# ADR-023: Closed scopes

## Status

Parked (01.12.): invents closedAt before the kernel has it; finished dry-run sources leave the federations instead; see [PRINCIPLES.md](../../PRINCIPLES.md) 5. Do not build on it; the branch `cockpit/closed-scopes` is kept, unmerged.

Accepted by MH (01.12.: "go for ADR-023 closed scopes, build it now"), proposed 2026-11-30. kton-review agreed the plan with conditions C1-C4, folded in below
(reviews/2026-11-30-cockpit-adr023-closed-scopes-plan.md). Asked by MH (30.11., via kton-coordination
dec51ab0; PLAN-scope-rotation.md Part 1).

## Context

ai1's shared index holds 40 registries, about 100,000 records (1.5 of 6 GB); about two thirds are finished
or finishing dry-run scopes (assign-items 24,323, spec-lines 21,255, two more at 11,481 and 8,254). Every
query, every inbox and the daemon's memory carry all of it. Work happens in scopes; a finished scope's
results are extracted into a file (Part 2, a reproducible query run, ADR-020) and the scope itself is only
needed again to re-check or reproduce.

Today the index reads every record of every registry of a view (`apply`, `Records(cursor)`), and the
union a say or a pinned query reads copies every source (`ReadDirs`, `buildFiltered`). Nekton stores one
file per scope (`objects/scope/<seed>.nekton.jsonl`), so a scope is already a unit on disk.

## Decision

### D1. A scope is closed by a signed claim in its parent

A **close** is a claim with predicate `closedAt` (kton vocabulary, beside `sealedAt`; requested from kton),
subject the closed scope's seed, object the scope's head at closing, chained into the **parent** scope,
like `cockpit scope seal` records a child's head (SPEC §9.6). `cockpit scope close <scope>` writes it
(an operator subcommand, never a template, as a seal is).

A close is **valid** only when it is signed by a key the reading repository pins as allowed to close: a key
in its `close` tier (where MH's key sits), or the lead pinned for that scope in its configuration
(`claims.leads: {<scope>: <key>}`). A key that merely signed the seed is **not** enough: a second DSSE
signature on the seed record in any federated registry makes any key a seed signer (kton-review C1, the
co-signed-genesis owner attack). Any other close is shown and has no effect. The parent is read anyway, so
the index learns of a close without reading the closed scope. A close in a parent the reader does not hold
is never seen: the scope stays loaded, which fails towards more data.

A closed scope is **reopened** by a signed claim with predicate `reopenedAt` (beside `closedAt`), subject the
seed, chained into the parent after the close, by the same authority as a close (MH 30.11.:
"signed reopen should exist"). Of a scope's valid closes and reopens in the parent, the latest in the
parent's chain decides. `cockpit scope reopen <scope>` writes it. A reopened scope is loaded as an open one;
closing it again is a new close. A close is **void** unless the
scope, read by the kernel across the view's registries (`registry.ScopeHeads`, kton #321, one file per
store), has exactly the head the close names, nothing unresolved and nothing unreadable:
`Heads == [named head]`, `Unresolved == 0`, `Unreadable == 0`. That catches a record written after
closing, one merged in, and a branch at or after the closing head (kton-review C3). A void close loads the
scope as an open one, and `doctor` and the view name it. A close cannot hide what came after it.

### D2. A closed scope is not loaded

By default a closed scope is left out of the index's view, the union a say or a pinned query builds,
`inbox`-style listings that read the view, and what serve and MCP answer. The daemon does not hold its
records: the index skips them when it reads a registry, and a scope closed after it was read is dropped
from the view and from the store on the next build (its record graphs, unless another open view holds them).

To skip a closed scope **without parsing its records**, the index reads a registry with its closed scopes'
files excluded: a kernel read requested from kton (`Records`, `ReadPosition` and `Held` over a store minus a
set of scope files; nekton's one-file-per-scope layout makes this a filter on files, as `ScopeHeads` reads
only one). Until it exists, the index parses and drops them: memory and query cost fall, read cost does not.

The excluding read must not make a close blind to what comes later (kton-review C2): for every excluded
scope file it returns a change signal, its `Held` counted by #322's rule (exactly what the kernel would
deliver). The index keeps the signal per closed scope with the close; when it changes, it re-checks the
void condition of D1 with `ScopeHeads`, and a void close loads the scope again. The set of excluded scopes
is part of the position the index compares, so a change in it is a change of the view.

The view keeps a **stub** per closed scope: its claim graph's metadata with `nk:closed true`, the close's
signer, time and head, and the record count, and no claims. The count is of the records the kernel admits
(#322's rule), never of raw lines, or it is labelled unverified. A query that selects through the scope
graphs' metadata sees that the scope exists and is closed.

### D3. Loading on demand

- **For a repository or session:** `index.withClosed` in the configuration lists closed scopes to include.
  They join the view's key (a different slot), so the daemon reads and holds them while they are listed.
- **For one query:** `cockpit ask --with-closed <scope>[,…]` (and the MCP/serve equivalent) answers from a
  container started for that query over a union that includes them (the existing per-query container path,
  ADR-003, and the filtered union of ADR-020). The shared daemon never takes them on for one question.
- **Listing:** `cockpit scope list --closed` lists every closed scope the view's registries hold, with the
  close's signer, time, head, the parent it is recorded in, and the record count (counted from the scope
  file's lines, not parsed).

### D4. Never less data silently

- A query that names a closed scope (by name, seed id, a scope filter, or `GRAPH` of its claim graph) and
  did not load it is **refused** (`scope.closed`), naming the scope and how to load it.
- Every answer of a view that left closed scopes out says which (`closed: [...]` in `--json`, a line in
  text), so a count or a list is never read as complete when it is not.
- `say` into a closed scope is refused (`scope.closed`); a claim into it would void the close.
- A **query run** (ADR-020) that reads a view with closed scopes left out records them as inputs (the
  excluded closed scopes, each with its close), so its verdict says what it did not read; a run whose
  query reads `GRAPH ?g` over all scope graphs is refused unless it loads them (`--with-closed`) or
  acknowledges the exclusion explicitly (`--without-closed`) (kton-review C4). A verdict from less data is
  never recorded as one from all of it.

### D5. Verification unchanged

A closed scope that is loaded verifies as before: the same kernel reads, the same attribution. Closing
changes what is loaded, never what verifies.

## Consequences

- ai1's index can drop about two thirds of its records once Part 2 has extracted the dry-run scopes and
  they are closed.
- One more claim predicate (`closedAt`), one more tier name (`close`), one config list (`index.withClosed`),
  one refusal code (`scope.closed`), one flag (`--with-closed`).
- The lanes registry's day scopes (Part 3) are closed the same way.

## MH's decisions

- Q1, decided by MH (30.11.): "me or lead closes". MH through the `close` tier; the lead as pinned per scope
  in configuration (kton-review C1: a key that only signed the seed cannot close).
- Q2, decided by MH (30.11.): a signed reopen exists (`reopenedAt`, same authority; the latest valid close or
  reopen in the parent decides).

## Plan (for kton-review)

1. kton: `closedAt` and `reopenedAt` in the vocabulary; the excluding read with a per-excluded-file `Held` (D2, C2).
2. Close and stub: `scope close`, validity (D1), the index skips closed scopes, stubs, void closes, D4's
   refusals and `closed` lists, `scope list --closed`, `scope reopen`. Tests (kton-review's list in its plan review): closed
   scope absent from view and store; stub present; a record after the close, a branch at the closing head,
   an unresolved or unreadable record each void it; a close by a key that co-signed the seed but is neither
   in the `close` tier nor the pinned lead has no effect; a query naming a closed scope refuses; a query run
   records excluded scopes or refuses; counts carry `closed`; a reopen by the same authority loads the
   scope again, one by another key has no effect, and the latest valid close or reopen decides.
3. On demand: `index.withClosed` (slot), `ask --with-closed` (container). Tests: loaded scope verifies and
   answers as before; the daemon's store does not hold a scope loaded for one query.
4. Federation and union: `ReadDirs`/union and serve listings leave closed scopes out.
