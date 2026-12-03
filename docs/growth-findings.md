# Growth findings: where a cockpit process pays for history (input for the server and Virtuoso design)

MH, 03.12.2026: *"for bigger loads we will build the improve backend with virtuoso and an actional cockpit server
for multiuser, clustering, ... for now enough optimisations."* This note records what the lanes-scale and growth
measurements of v0.5.15–v0.5.19 and `main` (up to `0fad7b3`) found, so the server and the Virtuoso backend start from
measured costs instead of guesses. It changes nothing normative; SPEC and the ADRs stay the reference.

Sources: kton-coordination `PLAN-lanes-on-kton.md` findings 21–35 (runs under `experiments/lanes-scale/runs`), its
growth runs (`~/lanes-scale/growth` on ai1, `slope.sh`), and the PRs named below.

## 1. The shape of the cost

The cockpit is **one process per command**. Each `say`, `ask` and `publish` opens what it reads from the substrate,
verifies it, answers and exits. Nothing a CLI process learned survives it except what is on disk: the registries,
the index daemon's store, and the index's marks. Every remaining growth term below is a consequence of that. The
long-lived processes are the exception already: `serve`/MCP hold one union per repository and sources
(`internal/binaries/held.go`, reopened on any stamp change) and `listen run` runs as a loop; they are where kton's
`Refresh` (#342) lands first.

| what grows | cost today (`main`, kton v0.5.3) | where it is paid |
|---|---|---|
| one `say`, history in its own scope | +0.27 s (ai1) to +0.5 s (PC) per 1,000 claims; ~2.9 s at 10k claims | kernel admission of every stored claim of the scope (`registry.admit` > `ClaimID` > `CanonJSON`), in `ScopeHeads` and `OpenForWrite` |
| one `say`, with kton `main` (#338–#342) | ~2 s at 10k claims, still linear | same: each process admits every stored claim again |
| `say --batch` of 200 | +0.55 s per 1,000 claims (was +29.8 s before #362) | one say's opens plus ~2 ms a claim |
| warm `ask` (view current) | 0.25–0.31 s at lanes scale; 0.7 / 1.5 / 3.1 s at 1k / 5k / 10k claims in one lane | resolving the query, a stat per source, the engine |
| first `ask` after others wrote | 1.15–1.92 s (ai1, after #371) | "patch the view": ~25 dependent reads + one update |
| `ask` in a join round (new trusted key) | ~5 s median (ai1 4.97 s, PC 4.43 s) | every reader's view takes every joining record |
| cold `ask` (no view yet) | 17 s (lanes) to 149 s (persona mh) on ai1 | whole build: projection + one assembling update; data grows ~45 % in two days |
| index memory | < 1 GB after flushes; a 35k-record view needs `index.memory` > 2g | the store's write-ahead log; one atomic assembling update |

## 2. What the measurements say about each term

1. **Verification is redone per process.** A `say` admits every stored claim of its scope again, so it is linear in
   history (kton-coordination remeasure 03.12., stack samples). Within one call the cockpit now does it once (#362);
   across calls only the kernel can keep it (kton #341 persisted snapshot, on kton main and untagged — the cockpit
   pins kton v0.5.3 — applies to a whole-store `Open`, not yet to
   `ScopeHeads`, `OpenForWrite` or `OpenUnion`). **A long-lived server holds the admitted registry and refreshes it
   by what was appended** (kton #342 `Refresh`, kton main, untagged: 0.016 s with nothing new against a 0.66 s open at 10k): the linear
   term becomes a per-append term.
2. **Projection is per reader.** Each checkout has its own view in the shared daemon, keyed by its trusted key set;
   a join (a new trusted key) makes every reader take every joining record (finding 21, 30). Option 6 of the PLAN
   (one projection per key set, scope graphs keyed by content) would make it per key set; in a server with one store
   it is the natural shape.
3. **Many small requests, not big ones.** The patch's cost was the number of sequential requests (two per moved
   registry, ~180 a patch) and statements (~450 per update, ~1 ms each whatever their size), not their size (#371,
   findings 32–33). What is left is ~25 dependent reads per patch (finding 35). A server next to the store, or a
   store API with batched reads, removes round trips rather than work.
4. **Concurrency was a convoy, now fixed.** 60 readers walking the same registries in the same order serialised on
   one lock (14–20 s of a 17.8 s cold ask on ai1, finding 22). Try-lock-and-come-back fixed it (#355). A server would
   project once per append for all readers.
5. **The store's log.** Oxigraph keeps a write-ahead log that grows with every build; a restart with `optimize`
   shrinks it (#346: memory after a join 1.97 GB → 391 MiB). Paying that restart inside a reader's ask cost 12–134 s on
   cold reads (#365 fixed: the flush now runs before a build writes, only for the log found at open). Restarts still
   stall every reader for 9–26 s and show as the p95 tails (finding 26). A backend that compacts online (Virtuoso
   checkpoints) has no reader-visible pause.
6. **Cold builds grow with the data, not with the cockpit.** v0.5.15 and `main` build the same views in the same
   time (#365 table); one assembling update of a 35k-record view needs ~2.7 GB in one transaction. A backend that
   loads in chunks, or a server that never builds cold (incremental from the first record), avoids the one big
   transaction.

## 3. What this asks of the server and the Virtuoso backend

- **Hold, don't reopen:** one admitted registry/union per source for the server's life, refreshed by appends;
  reopen only when a source was rewritten (kton `ErrNeedsReopen`).
- **Project once per append, per key set:** not per reader and not per ask.
- **Answer from a store that is current:** a `say` returns after the write; readers see it at their next ask
  without a patch step of their own.
- **Keep the record checkable:** the server keeps no trust logic of its own (PRINCIPLES), signs nothing for
  anyone, and every answer still names what it verified against which configuration.
- **Measure with the same instruments:** `COCKPIT_TRACE` spans for `say` and `ask` (#348), `scale.py --profile`
  (T1–T4), `slope.sh` (history growth), `TestScale_SayGrowth` and `TestScale_PatchProfile` (`-tags scale`/`docker`).
  The numbers above are the baseline a server has to beat at 10k, 100k and 1M claims per lane.

## 4. Not pursued (MH 03.12.)

No further `say`/`ask` speed work in the CLI, and no freeze exception or tag for performance alone. Open items that
stay parked: the union snapshot for `ScopeHeads`/`OpenForWrite`/`OpenUnion` (kton), PLAN options 6 (one projection
per key set) and 8–9 (`ask by` through the index, `ask feed` with a cursor), and day-scope rotation.
