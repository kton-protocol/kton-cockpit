---
title: "Closed scopes: sealed by a signed claim, left out of the index, loadable on demand"
type: "decision"
project: "kton-cockpit"
date: 2026-11-30
status: "proposed"
tags: [architecture, index, scopes, federation, performance]
---

# ADR-023: Closed scopes

## Status

Proposed 2026-11-30 for MH's go and kton-review's plan. Asked by MH (30.11., via kton-coordination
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

A close is **valid** when it is signed by a key that signed the scope's seed (its lead) or by a key in the
`close` tier of the reading repository's configuration (where MH's key sits); otherwise it is shown and
has no effect. The parent is read anyway, so the index learns of a close without reading the closed scope.

A close is **final**: a closed scope is loaded on demand, never reopened. If the closed scope holds a record
after the head named in the close (written after closing, or merged in), the close is **void**: the scope
is loaded as an open one and `doctor` and the view name it. A close cannot hide what came after it.

### D2. A closed scope is not loaded

By default a closed scope is left out of the index's view, the union a say or a pinned query builds,
`inbox`-style listings that read the view, and what serve and MCP answer. The daemon does not hold its
records: the index skips them when it reads a registry, and a scope closed after it was read is dropped
from the view and from the store on the next build (its record graphs, unless another open view holds them).

To skip a closed scope **without parsing its records**, the index reads a registry with its closed scopes'
files excluded: a kernel read requested from kton (`Records`, `ReadPosition` and `Held` over a store minus a
set of scope files; nekton's one-file-per-scope layout makes this a filter on files, as `ScopeHeads` reads
only one). Until it exists, the index parses and drops them: memory and query cost fall, read cost does not.

The view keeps a **stub** per closed scope: its claim graph's metadata with `nk:closed true`, the close's
signer, time and head, and the record count, and no claims. A query that selects through the scope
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

### D5. Verification unchanged

A closed scope that is loaded verifies as before: the same kernel reads, the same attribution. Closing
changes what is loaded, never what verifies.

## Consequences

- ai1's index can drop about two thirds of its records once Part 2 has extracted the dry-run scopes and
  they are closed.
- One more claim predicate (`closedAt`), one more tier name (`close`), one config list (`index.withClosed`),
  one refusal code (`scope.closed`), one flag (`--with-closed`).
- The lanes registry's day scopes (Part 3) are closed the same way.

## Questions for MH

- Q1: who may close: the scope's lead (a key that signed its seed) or a key in the `close` tier (proposed:
  either), or only MH.
- Q2: closing is final, loaded on demand, never reopened (proposed), or a signed reopen.

## Plan (for kton-review)

1. kton: `closedAt` in the vocabulary; the excluding read (D2).
2. Close and stub: `scope close`, validity (D1), the index skips closed scopes, stubs, void closes, D4's
   refusals and `closed` lists, `scope list --closed`. Tests: closed scope absent from view and store;
   stub present; a record after the close voids it; a close by a key neither lead nor `close` tier has no
   effect; a query naming a closed scope refuses; counts carry `closed`.
3. On demand: `index.withClosed` (slot), `ask --with-closed` (container). Tests: loaded scope verifies and
   answers as before; the daemon's store does not hold a scope loaded for one query.
4. Federation and union: `ReadDirs`/union and serve listings leave closed scopes out.
