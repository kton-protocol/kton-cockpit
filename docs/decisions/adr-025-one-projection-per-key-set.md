---
title: "One projection per key set: signer labels per reader, scope graphs shared by content, and a patch when a key or registry joins"
type: "decision"
project: "kton-cockpit"
date: 2026-12-02
status: "accepted"
tags: [architecture, index, oxigraph, query, performance, trust, scale]
---

# ADR-025: One projection per key set

## Status

**Accepted by MH (2026-12-02)**, with these answers to section 7:
- **Q1 (a):** the order is 5 → 4 → measure → 6.
- **Q2 (b):** the design is accepted, and D1 and D3 are built. D2 is built only if MH's remeasure after
  D1 + D3 + opt. 7 still shows the first ask above ~1.5 s median at the real lane count.
- **Q5 (a), not the (b) kton-review recommended:** graphs are shared on every daemon, with D2.4's signer
  check. MH: "kton enforces no security, keys make things checkable". **Later the same day (MH 02.12.):** no
  security infrastructure in kton or the cockpit ("it is better to have no security at all than to pretend to
  have security. for secure multi user setups, use improve, or create the fences yourself"); the index token
  is removed and ADR-024's guard withdrawn, so D2.7 makes no guarded/unguarded distinction and `doctor` adds no
  line for it.
- **Q3, Q4, Q6, Q7, Q8:** (a) each, as recommended.

Proposed 2026-12-02. Asked by MH (02.12.): "an ADR proposal for optimisations 5+6 (signer
names/tiers out of the fingerprint; one projection per key set, scope graphs keyed by scope + key-set digest +
template fingerprint, registries keyed by content not path; changes ADR-013 and ADR-022) and a design for 4
(patch instead of full build when a key or registry is new to a slot)". The numbers are kton-coordination's
scale test (`kton-coordination/PLAN-lanes-on-kton.md`, "Scale test", findings 11–15, and "General cockpit
optimisations" 4–7). Amends ADR-013 section 1, section 2 and section 3, ADR-022 D1 and D1.4, and ADR-018 section 1 and section 3 (section 5
below quotes each sentence that changes). Optimisation 7 (evict superseded slots promptly) is being built
separately (`cockpit/evict-superseded-slots`). This ADR depends on it but does not specify it.

kton-review's design review of #326 (at `d19888e`) found D1 and D3 sound and agreed with Q1 (a) and Q2 (b).
This version folds in its points:
- R1: a later cross-scope replacement touches its target scope (D2.1, D2.3, D3.3);
- R2: identity locks are held until the mark (D2.5);
- R3: the sweep locks and looks again (D2.6);
- Q5: kton-review recommended sharing only on a guarded daemon; MH decided otherwise (Q5 (a)), and later
  removed the guarded/unguarded distinction altogether (D2.7);
- a swap is a full build (D3.2);
- repeated "other" quads in the union (D2.2);
- the ai1 wipe is announced (Migration).

PRINCIPLES.md takes precedence over this ADR. The parts it touches: 6 (the index is a cache: every layout
here can be rebuilt from the registries and decides nothing), 5 (chain resolution and heads stay the
kernel's answer, as ADR-022 reads them), 4 (no vocabulary is added: labels and tiers are what
`nk:signer`'s agent already carries).

## Context

### What was measured

On v0.5.16 and main `05fd5ff` (after optimisations 1–3), with mock lanes on one Oxigraph per machine.
`ask` is `feed-messages`, median (p95), in seconds:

| | 4×10 ai1 (20 readers) | 6×15 ai1 (60) | 6×15 PC (30) |
|---|---|---|---|
| same ask again (nothing changed) | 0.20–0.27 | 0.26–0.44 | 0.37–0.68 |
| first ask, normal round | 1.2–1.3 | 3.5–6.6 | 7.5–11.5 |
| first ask, join round | 6.0 (7.6) | 9.6 (25.6) | 10.5 (52.0) |
| index memory after rounds / after join | 0.39 / 1.0 GB | 1.68 / 1.95 GB (limit 2) | 0.92 / 1.87 GB |

- **Finding 12.** The fixed cost of an ask is 0.2–0.7 s. The other 80–95 % is projecting other lanes'
  changes, and it grows faster than the lane count: on ai1, 3× the lanes gave 3.5–5× the ask time.
- **Finding 13.** A join costs a full rebuild per reader. The ask p95 is 25–52 s in the join round, and index
  memory roughly doubles.
- **Finding 14.** Memory is mostly old copies: a restart drops it from 1.9 GB to 0.09–0.16 GB. The round
  after the restart is not faster (ai1 5.6 s against 6.6 s), and memory grows back to 0.6–1.0 GB within that
  round. Evicting old copies (opt. 7) saves memory, not time. The time is the per-reader work itself.
- **Finding 15.** Speed comes from doing a change once instead of once per reader (opt. 6, which needs
  opt. 5 first) and from patching instead of rebuilding on a join (opt. 4).

In the harness (`experiments/lanes-scale/scale.py`, `wire_lane`), each lane is a checkout with its own
registry. It reads every other lane through **one read checkout per lane per machine**, which all readers on
that machine share by path, and it trusts the keys of the lanes it reads plus its own. A lane signs only in
its own scope ("orders in the sender's scope, confirmations in the receiver's", MH 02.12.). So 60 readers on
ai1 hold the same records of 59 other scopes, under key sets that differ by at most a user's private lanes,
and each of them projects those scopes separately.

### Where the per-reader cost comes from

- **A view per slot, and the slot is per checkout.** `datasetKey` (`internal/index/oxigraph/datasetcache.go:44-76`)
  makes `slot = digest(regIRI of every registry + the trusted key ids)` (line 71). `regIRI` is a hash of the
  registry's **absolute path** (`store.go:181-189`, line 187). Every checkout's own registry has its own path,
  so every checkout has its own slot. Every graph a view holds is named after its slot: `viewIRI`,
  `claimsIRI`, `restIRI` and `markIRI` (`datasetcache.go:84-89`), the scope graphs (`scopegraphs.go:15`) and
  the chain graph (`chainview.go:43`).
- **The same delta is projected once per slot.** Reading registries into the store is already machine-wide
  and done once: `apply` is per registry, under a lock per registry, and a second cockpit finds it current
  (`store.go:286-334`). But `prepare` then patches each slot's view separately (`store.go:136-149` →
  `patchView`, `patch.go:405`). Each patch makes ~10–20 requests (delta rows, chain rows, kernel resolution,
  records, neighbours' quads, `presentIn`), runs `projectClaims` in Go and writes one update. R readers of one
  change do this R times on one daemon. That is finding 12's R·L growth.
- **Names and tiers are in the fingerprint.** `ViewConfigFor` puts each trusted key's file name and tier into
  `vc.Signers` (`claimview_build.go:20-29`). `Fingerprint` hashes `vc.Signers` (`claimview.go:107-145`,
  line 141), and the fingerprint is part of the dataset key (`datasetcache.go:75`) and of the patch gate
  (`patch.go:428-430`). Renaming a key file or moving a key to another tier therefore builds the whole view
  again, and two readers that trust the same keys under different names can never share a projection. The
  labels are written into the projection itself (`claimview.go:485-490`) and from there into the union and
  the rest graph.
- **A new key or registry is a full build.** Both change the slot (`datasetcache.go:71`), so the new slot has
  no mark, and `patchView` gives up (`patch.go:428`, `mark.key == ""`). Within a slot, a registry without
  `builtAt`/`builtGen` gives up too (`patch.go:431-437`). ADR-022 D1.4 lists both as full-build triggers.
  On top of that, `apply` reads every registry again from 0 when the query trusts a key the registry was not
  attributed under (`store.go:355`, `newKey`). That read is machine-wide and done once, not per reader. A
  join therefore costs one full build per reader (finding 13). The old slot stays in memory until it is
  evicted (`evict.go:53`: seven days), which is the memory doubling.

### What a scope graph's content depends on

Opt. 6 is possible because a scope graph depends on much less than a slot. Read off `projectClaims` and
ADR-022 D1.2, the graph of scope S in a reader's view is a function of:

1. **the claims of S that resolve** in the reader's registries. In ADR-022's chain graph, a resolved claim's
   prev is resolved too (its chain reaches the seed), so this set is closed under `prev` and equals the
   ancestors of **S's heads in that reader**. Positions follow from it (prev's position + 1, ADR-013 section 4), and
   so does the count;
2. **which trusted keys verify each of those claims** in the reader's registries: `nk:signer`, and
   `nk:replacedBy` within S, which A5 makes depend on signer sets;
3. **the templates, aliases and row templates** (the fingerprint without `Signers`) and `viewVersion`;
4. **replacements from other scopes.** `nk:replacedBy` lives in the replaced claim's graph even when the
   replacing claim is in another scope (ADR-018 section 1). In qm data this never happens (ADR-018), and lanes
   use `answers`, not `replaces`.

The graph does **not** depend on the registry paths, on keys that verify nothing in S, on signer names or
tiers, or on the federation source names. Those appear only in the graph's metadata (`nk:source`,
`scopegraphs.go:67`), which sits in the default graph, not in the scope graph.

## Decision

### D1. Signer names and tiers leave the projection (opt. 5)

**What moves.** The two triples per signer that `projectClaims` writes (`claimview.go:485-490`):

```turtle
<https://kton.dev/agent/<keyid>> rdfs:label "<key file name>" ; nk:tier "<tier>" .
```

They move out of the claim projection, the union and the rest graph into **one small label graph per
reader**, `urn:kton:view:<slot>:labels`. It is written from `cockpit.config.json` (the same `ViewConfigFor`
data), only for the keys that verify at least one claim node in the reader's view, as today (see Q4).
`vc.Signers` leaves `Fingerprint`. The key ids stay in the reader's identity, because trust stays a filter
(D2.4). Names and tiers no longer reach anything that is shared.

**How a query sees it.** The label graph is listed as one more default graph of the claims dataset, beside
the records graph and the union (`datasetForm`, `store.go:745-762`). ADR-018 section 4a already does this for the
repository's loaded-graph descriptions. A query that joins `nk:signer ?a . ?a rdfs:label ?n` sees the same
triples in the same default graph, so its rows do not change.

**When it is written.** On every prepare, the digest of the labels the configuration gives is compared with
the one in the reader's mark. When they differ, the label graph is replaced in one update: a handful of
triples, with no rebuild and no patch of any claim. A renamed key file or a changed tier therefore costs one
small update instead of a full build. This also gets closer to SPEC §12.4's "Tiers come from the calling
repository's configuration at answer time".

*Amended 18.12. (audit of the shared index, weak point 2):* replaced in place, the label graph of one view could be
rewritten by a configuration with other names or tiers between another query's prepare and its answer (two
processes on one repository root), and that query answered with the other's tiers. A changed digest now writes a
**new generation of the reader graph** (D2's generations, `urn:kton:view:<slot>:labels:<gen>`) with the new labels,
the mark names it with the digest, and the generation it replaces is released as a build's is: emptied once no query
of the view is in flight, or by the sweep. A generation is never relabelled in place, so a query reads the labels of
the configuration it prepared under. A patch whose configuration gives other labels than the mark's writes a new
generation too; a patch under the mark's own labels still adds the labels of a new signer in place.

**The queries that read names or tiers** (they keep their rows, and the tests below run them):

| where | reads |
|---|---|
| lanes-vocabulary@9 `feed-messages` and `open` / `proposals` / `decisions` queries | `?s rdfs:label $LANE`, `OPTIONAL { ?s rdfs:label ?from }` |
| `extension/test/e2e/packages/s6/qa.area-one/queries/deviation.rq:15-16`, `qa.area-two/queries/evaluation.rq:15-16` | `rdfs:label`, `nk:tier` of `?signer` |
| `extension/test/e2e/vocabulary/queries/messages.rq:12-13`, `proposals.rq:14-15`; `package-queries/decides.rq:12-13`, `answers.rq:12-13` | `rdfs:label`, `nk:tier` |
| `docs/sparql.md:100`, `:216`, `:236-237`; `recorder/ktonmcp/ktonmcp.go:352`, `:359`; `cockpit/cli/main.go:295`; `spec/SPEC.md:1494` | documented shape (unchanged) |

**The container path.** `ClaimDataset` (`claimview_build.go:58-90`) serves a query in a container and a
reproducible query run (ADR-020). It writes the same label triples into its default N-Triples, so the
container and the daemon still answer alike. ADR-020's pinned view keeps `Signers`
(`cockpit/indexmod/queryrun.go:96`), and a reproduction is unchanged.

**Version.** `viewVersion` 12 → 13. Every view is built once more at the upgrade, as at any projection
change.

**Tests.** `TestClaimView_NamesAndTiersAreNotInTheFingerprint`.
`TestOxigraph_ARenamedKeyFileIsOneLabelUpdate`: `fullBuilds` and `patchBuilds` do not move, and the next
answer shows the new name. `TestOxigraph_LabelsOnlyForSignersInTheView`. The existing
`TestSparql_TheExamplesAnswerOverAFixture` and `TestQuery_TheIndexAnswersAsAContainerForTheQueryDoes`
(both paths, every example). The e2e vocabulary queries above, rows compared before and after.

### D2. One projection per key set: shared scope graphs, assembled per reader (opt. 6)

The unit of projection moves from the slot to the **scope under its effective trusted signers**. A reader
(a checkout's configuration; its slot stays its handle) no longer owns its scope graphs. It **lists** shared
graphs, and it owns only what is small or reader-specific.

#### D2.1 The identity of a scope graph

```
I(S, reader) = sha256( viewVersion, templateFingerprint,           # D1: without Signers
                       seed(S),
                       heads(S, reader),                           # sorted claim ids
                       sorted { (k, a(reg, S, k)) : reg ∈ reader's registries, k ∈ trusted(reader),
                                                   k verifies a claim of S in reg } )
```

- **`heads(S, reader)`** are S's heads among the claims that resolve in the reader's registries, as ADR-022's
  chain graph already defines them (resolution stays the kernel's: `urn:kton:resolves` per registry, the
  union settling deferred claims, `patch.go:556-598`). They fix the claim set and every position.
- **`a(reg, S, k)`** is a digest of the attribution graphs by key k of S's claims that registry `reg` attests.
  `apply` writes it into `urn:kton:index` for the scopes a read touched. This happens once per registry change
  and machine-wide, as the rest of `apply`'s bookkeeping is. Keys that verify nothing in S are absent, so a
  new key that has not signed in S leaves S's identity unchanged. This is what makes **"key set" the
  effective key set per scope**, not the reader's whole trust list. In the lanes, every reader that trusts
  lane X gets the same identity for X's scope.
- **Soundness is the requirement; completeness is only speed.** Equal identity must mean an equal graph.
  Unequal identities may still mean equal content (two registries whose attestations overlap, say), and that
  only costs a projection that could have been shared. The property test checks the soundness direction.
- **A graph that receives an `nk:replacedBy` from another scope** (input 4 above) is not shared. Its identity
  also includes the reader's slot. This is rare, it is correct, and it does not hold up the common case (Q8).
  Such a replacement can arrive later than S's own claims: a new claim in scope T names a claim of S in
  `replaces`. S's content then changes for the readers that trust T's signer, although nothing arrived in S.
  D2.3 step 2 therefore counts S as touched (kton-review R1), and S leaves sharing for that reader in the same
  update that writes the mark.
- **No path anywhere.** `regIRI` (a path) stays the *location* key for reading: the cursor, the Stat and the
  lock are properties of a directory. Nothing derived for a query is keyed on it. This is how "registries
  keyed by content, not path" is meant here. The kernel position is not a content identity: `MaxSeq` numbers
  records in each clone's own arrival order, and the nekton `Held` digest covers claim ids but not
  co-signatures (`HeldKey(rec) = rec.ClaimID`). The per-scope digests above are content (Q7).

#### D2.2 What is shared and what stays per reader

| graph | name | identity | in a query |
|---|---|---|---|
| scope graph (claim nodes, as ADR-018 section 1) | `urn:kton:sg:<n>` | `I(S, reader)` | named graph |
| its side graph: what S's claims assert about other subjects (`viewVersion` 10's "other") | `urn:kton:sg:<n>:side` | same | only through the union |
| unscoped claims | `urn:kton:sg:<n>` | `I(unscoped, reader)` without heads | named graph |
| **union of the claims** | `urn:kton:view:<slot>:claims` | per reader | default graph |
| records (plankton, attributed by trusted keys) | `urn:kton:view:<slot>` | per reader | default graph |
| **reader graph**: labels (D1) and the scope graphs' metadata (`nk:ClaimGraph`, `nk:scope`, label, `nk:parent`, `nk:claims`, `nk:source`) | `urn:kton:view:<slot>:labels` | per reader | default graph |
| chain graph (ADR-022 D2) | `urn:kton:view:<slot>:chain` | per reader | none (bookkeeping) |
| mark | `urn:kton:view-of:<slot>` | per reader | none |

A shared graph's name is opaque (`<n>` is a counter or a random id). The identity is in a bookkeeping graph,
`urn:kton:shared`: `<urn:kton:sg:n> urn:kton:identity "<I>" ; urn:kton:builtBy "<cockpit version>"`.
Names are opaque because a graph may be patched in place (D2.5). ADR-018 section 3 already says a query never
derives a graph's IRI, it finds it by the metadata, so the name change does not reach any query.
`ScopeGraph(slot, seed)` (`viewstate.go`, used by `cockpit/events.go:359`) reads the reader's mark instead
of concatenating.

**The union stays per reader, and stays stored.** ADR-018 measured a default graph made of listed scope
graphs: 12.7 s against 0.7 s for one stored graph at 100k claims with 30 graphs. So the union cannot be built
per request. It is no longer *projected* per reader, though. It is edited **inside the store** from the
shared graphs that changed: for each scope whose identity moved from I to I′,
`DELETE { GRAPH U {?s ?p ?o} } WHERE { GRAPH g(I) {?s ?p ?o} FILTER NOT EXISTS { GRAPH g(I′) {?s ?p ?o} } }`
and the converse INSERT, together with the side graphs, in one update with the reader graph and the mark.
That is no Go projection and no read-back of quads, only a store-side copy of what changed. The sketch's
`FILTER NOT EXISTS` checks only g(I′). That is not enough, because the "other" quads (what a claim asserts
about something else) can repeat across claims of different scopes. So the DELETE also checks every other
graph and side graph the reader lists (its mark lists them, so the check is one `VALUES ?m { … }` pattern).
A triple that another member still holds stays in the union. `TestShared_ARepeatedOtherQuadStaysInTheUnion`:
two scopes assert the same triple; one scope moves and the triple leaves its side graph; the triple stays in
the union. The property test covers this as well (kton-review). Measurement M1 (before the build) checks the alternative: list a few
hundred scope graphs as the default graph at lanes size. If that is within 1.5× of the stored union for the
shipped queries, the per-reader union can go (Q3).

#### D2.3 How a reader's view is assembled

`prepare`, after `apply` as today:

1. Read the reader's mark: for each scope, the graph it lists and that graph's identity.
2. For the scopes the delta touched, and only those, compute `I(S, reader)` from the chain graph's heads and
   the `a(reg, S, k)` rows. Both come from one batched request (as `states` does, `store.go:209-252`). A scope
   is touched when:
   - a delta claim is in it (ADR-022's delta: arrivals past `builtAt`), or
   - a delta claim names one of its claims in `replaces` and has a trusted signer (kton-review R1). Such a
     scope, when it is not the replacing claim's own scope, leaves sharing for this reader (D2.1).
3. For each touched scope whose identity changed:
   - **adopt**: a complete graph with identity I′ exists in `urn:kton:shared`, so the reader lists it;
   - **derive**: otherwise, take I′'s lock and look again. Then patch the reader's current graph for S (ADR-022
     D1's patch, restricted to S, with `projectClaims` on the delta and its neighbours). This happens **in
     place** if no other reader's mark lists that graph, or else on a **copy**. A copy is used only below a
     size threshold (M3). Above it, the reader keeps a graph of its own, patched as today. Either way, the
     result is marked I′ in the same update that writes it;
   - **build**: no predecessor (a new scope), so project S alone and mark it I′.
4. One update edits the reader's union, rewrites the reader graph's rows for the touched scopes, and writes
   the mark (the graphs listed, their identities, `builtAt`). A query of that reader sees the old assembly or
   the new one, never a mix, because the store applies an update whole, as `makeView` relies on today.

With 60 readers and one lane's new claim, the first reader to ask derives the new graph. The other 59 adopt
it in step 3 and pay only steps 2 and 4.

#### D2.4 Trust: a reader never sees a key outside its tiers

- A reader lists only graphs whose identity **it computed** from attestations by **its own trusted keys**
  (`k ∈ trusted(reader)` in D2.1). The list comes from its configuration, never from the data (ADR-018 C3).
  A graph whose identity includes an attestation by a key the reader does not trust has another identity, and
  the reader never matches it.
- A graph is built from exactly the attestations its identity names. The union, the records and the labels
  are the reader's own.
- **Checked twice.** The property test asserts after every step, for every reader, that every `nk:signer` in
  every graph it lists is one of its trusted keys. At assembly time, the reader also asks one
  `ASK { GRAPH ?g { ?c nk:signer ?a } FILTER (?a NOT IN (…trusted…)) }` over the graphs it newly lists (the
  touched ones, not all of them). On `true` it does not adopt them. It builds its own and reports the graph.
  Trust is a filter, and this filter costs one small query per change.
- SPEC §12.4's "the dataset of the request is the only wall between repositories" and the `SERVICE` refusal
  stay as they are. Sharing graphs does not open a new path around the dataset.

#### D2.5 Concurrency

- **Locks.** There are two locks: the reader's slot lock (as today, `datasetcache.go:139`) and one flock per
  identity (`datasets/sg-<I>.lock`). Identity locks are taken in sorted order, after the slot lock, so two
  readers cannot deadlock.
- **Identity locks are held until the mark lists the graph** (kton-review R2). A reader takes the lock of every
  graph it adopts, derives or keeps in step 3, and holds it until step 4's update has written its mark.
  Otherwise another reader could find the graph unlisted between the adoption and that mark, and patch it in
  place under the adopting reader. Once the mark lists the graph, the "no other reader lists it" check of
  the next bullet sees the reference.
- **Two readers need the same new identity.** The first derives it. The second waits on the lock, looks
  again, and adopts it.
- **One reader patches a graph in place while another reads it.** This cannot happen. A graph is patched in
  place only if no other reader's mark lists it, checked under its identity lock. A reader that wants to
  adopt the old identity meanwhile takes the same lock. Afterwards that identity is gone, so it derives the
  graph from its own. That is correct, and it costs work only in a race.
- **A reader queries while another reader moves on.** Graphs that other readers list are never changed (copy
  on write). The reader's own union and mark change in one update.
- **References are not counted, they are read.** A graph's references are the reader marks that list it,
  found by one query. A crash therefore cannot leave a stale count.

#### D2.6 Eviction (with opt. 7)

- **A shared graph that no reader mark lists** is dropped by the sweep that runs after the build that
  released it, promptly, as opt. 7 drops superseded slots. The sweep's existing rules hold: never while
  another build runs, never the graphs of the build that sweeps (SPEC §12.4). A graph is written together with
  its identity and the building reader's mark in one update, so the sweep never sees a graph that is complete
  but not yet listed.
- **The sweep takes the identity lock and looks again** (kton-review R3). An unlisted graph can still be
  adopted, for example by a reader whose identity for it came back. So before dropping a graph, the sweep
  takes that graph's identity lock and checks again that no mark lists it. An adopting reader holds the same
  lock until its mark is written (D2.5), so the sweep finds the graph listed and keeps it.
  `TestEvict_ASweepRacingAnAdoptionKeepsTheGraph`.
- **A reader** (its union, records graph, reader graph, chain graph and mark) is evicted by the existing view
  rules (`sweepViews`, `evict.go:434`; unread for `evictAfter`, or superseded with opt. 7). That releases its
  references.
- **Memory then scales with the distinct identities live on the machine plus a union per reader**, not with a
  full view per reader.

#### D2.7 One daemon, shared graphs (MH, Q5)

Once D2 is built (Q2), every Schema 3 daemon uses the shared layout. There is no guarded or unguarded mode and
`doctor` adds no line for it (MH 02.12.: no security infrastructure in kton or the cockpit). On every daemon,
D2.4's signer check runs at assembly over the graphs a reader newly lists: a listed graph with an `nk:signer`
outside the reader's trusted keys is not adopted; the reader builds its own graph and names the refused graph in
the answer's `index` section.

What holds: the index decides nothing. `say` reads its heads from the kernel (SPEC §8.5), and an index answer is
a cache answer (principle 6) that anyone holding the keys can check against the signed records. `builtBy` names
the cockpit version that built each shared graph, so a graph from another version's projection is never
adopted. Graphs are shared only within one index directory, which means one daemon. Fencing a machine's users
from each other is not the cockpit's job: use improve, or build the fences yourself (MH).

### D3. A patch, not a full build, when a key or registry joins (opt. 4)

#### D3.1 What a patch must add

When a reader's inputs grow by a registry r or a trusted key k, its new view is its **predecessor's** view
plus a delta. The predecessor is the slot the same repository root last read (`noteRead`,
`registries.go:71`). The delta is ADR-022 D1.2's, with three more sources:

| new input | delta rows added | neighbours |
|---|---|---|
| registry r | every graph r ever brought: `builtAt[r] = 0`, so all of r's arrivals (the gate at `patch.go:431-437` accepts a registry the mark does not name, as from 0) | as D1.2 |
| trusted key k | every attribution graph by k that one of the reader's registries attests (`?reg urn:kton:attests ?ag . ?ag urn:kton:keyid k`): such a claim gains `nk:signer k`, and becomes a node if k is its first trusted signer | the claims these name in `replaces`; the claims that name them. A5's "every signer of the replaced" can now hold or stop holding, so `nk:replacedBy` is recomputed for both sides |
| either | **claims waiting** on a seed or prev that r brings, admitted transitively (ADR-022 D1.4, `waiting`, the union settling in `patch.go:556-598`) | positions from the chain graph |
| either | k's label in the reader graph (D1); the metadata of new or grown scopes; the plankton records k attributes or r holds, added to the records graph | none |

`apply`'s full re-read of every registry for a new key (`store.go:355`) stays as it is. It is machine-wide and
happens once, and it is what produces k's attribution graphs.

**Without D2** (if D3 is built first), the new slot is **seeded** from the predecessor's graphs inside the
store (`INSERT { GRAPH new {…} } WHERE { GRAPH old {…} }` per graph), then patched, all in one update. That is
a store-side copy per reader, with no Go projection and no read-back of every quad. The predecessor stays for
any other root that still reads it and is evicted by opt. 7. **With D2**, nothing is seeded. The new
registry's scopes get new identities (usually one new scope graph, projected once per machine). A new key
changes only the identities of scopes it signed in. The reader re-assembles (D2.3).

#### D3.2 What still forces a full build

- no predecessor (a first build), or a predecessor built under another `viewVersion` or template fingerprint;
- a key **removed** from trust, or a registry **removed** from the union. This could be a patch too (claims
  losing their last trusted signer leave), but it is rare and is not asked for here (Q6). A **swap**, where
  one key or registry is added and another removed in the same configuration change, contains a removal, so
  it is a full build too (kton-review);
- a registry whose generation moved (it lost records: `forgetDeparted`, ADR-022 D1.4's safety net);
- any error on the patch path (as today: `lastFallback`).

#### D3.3 Equal to a full build

`TestOxigraph_APatchedViewIsAFullBuild` (`patch_property_test.go:393`) gains steps: **join** (a new registry
with its own scope, a seed some held claim waits for, a co-sign of an existing claim, a claim replacing one in
another registry); **trust k** (k has claims already held, co-signs, replacements in both directions with
trusted keys); with D2, **a second and a third reader** with overlapping registries and key sets; **a
cross-scope replacement**, where a later claim in T replaces a claim in S, S has had no arrival, and only
the readers trusting T's signer see S change (kton-review R1); and a **swap**, which must take the full build.
After every step, for every reader:

- its patched or assembled view equals a full build of its inputs, graph by graph, as sets of triples. The
  union, the records graph, the reader graph and the scope graphs it lists are all compared;
- (D2) any two graphs with equal identity are equal, which is soundness;
- (D2) every `nk:signer` in every graph a reader lists is trusted by that reader;
- the path taken is the one expected (`fullBuilds` / `patchBuilds` counters, and a new `adopted` counter).

`TestOxigraph_APatchedViewNeedsEachNeighbourAndEachArrival` (`patch_property_test.go:410`) gains the new
neighbour rows. A revert check per row is required: drop the row and the property test must fail.

## 5 Amendments to earlier ADRs (the sentences that change)

**ADR-013 section 1** — "A query projection is derived from it, per configuration. A configuration is the registries of
a union plus a set of trusted keys (the "view" of PR #48). Only what that key set may see goes in. A
configuration that trusts other keys reads another view."
→ *A query projection is derived from it per scope, under the trusted keys that verify something in that
scope, and assembled per configuration. Only what the configuration's key set may see is listed. A
configuration that trusts other keys lists other graphs, and a scope two configurations see alike is projected
once.*

**ADR-013 section 2** — "A query against the query projection names **one view**: its graphs (`urn:kton:view:<id>` with the
records, `…:claims` with the claim nodes), always as the default graph, and no named graphs."
→ *… names one reader's assembly: its records graph, its union of the claims and its reader graph (labels and
graph metadata) as the default graph, and the scope graphs it lists as named graphs (ADR-018).*
— "The view's graph IRIs carry the view's id, so two views never write into the same graph."
→ *A shared graph is written by whichever reader derives its identity, and only while no other reader lists it
(ADR-025 D2.5). A reader's own graphs carry its slot.*

**ADR-013 section 3, "Signers have names"** — the triples `<…agent/<keyid>> rdfs:label "<name>"; nk:tier "<tier>"` are
unchanged. Where they live changes: the reader graph, not the claim projection.
**ADR-013 "As built"** — "The view is built when its dataset key changes (positions, trusted keys, or the
configuration's signer names and templates)" → *… (positions, trusted keys, or templates). A change of signer
names or tiers rewrites the reader's label graph only.*
**ADR-013 Consequences** — "**Each configuration holds its own copy of its claims**" → *Each configuration holds
its own union of its claims. The scope graphs are held once per identity.*

**ADR-022 D1** — "A view (one per slot) remembers the per-registry cursor it was built at." → *A reader's assembly
remembers … ; a shared scope graph remembers the identity it was built for.*
**ADR-022 D1.2**, row "signer labels (`rdfs:label`, `nk:tier` of `agent:<kid>`) … the rest graph" → *the reader
graph, written from the configuration, never patched with the claims.*
**ADR-022 D1.4** — "A full build remains only where the view's inputs change, not its records: the view does not
exist or has no `builtAt` (built before this ADR); the view config's fingerprint or the trusted keys changed (in
the slot or key already); …" → *A full build remains where there is no predecessor, where the template
fingerprint or `viewVersion` changed, where a key or registry was removed, and where a registry lost records.
A key or registry that joins is a delta (ADR-025 D3).*

**ADR-018 section 1** — "**one graph per scope:** `urn:kton:view:<slot>:scope:<hex>`" → *one graph per scope and
identity, `urn:kton:sg:<n>`, shared by the readers whose identity for it is equal.* **section 3** — "A graph's IRI
carries the view's slot, so a query does not derive it" → *A graph's IRI is opaque …*. The rest of section 3
(found by its metadata) is exactly what makes this change invisible to queries.

**SPEC §12.4** — the eviction paragraph ("drops a view (the graphs of one set of registries, trusted keys and
templates …)") gains shared graphs: *dropped when no reader lists them*. "MUST NOT hold a trust tier" is
unchanged: the tier is written per reader from its configuration, as `nk:tier` is today.

## 6 Migration, gain, risks, alternatives, order

### Migration

- **D1:** `viewVersion` 13. Every view is built once more on first use. No schema change.
- **D2:** store `Schema` 2 → 3 (`daemon.go:36`). Under the existing rule, a store written under another schema
  is emptied first, and a daemon of another schema is not used (`ErrMismatch`). An index from v0.5.17 is
  **rebuilt once** from the registries (principle 6). On ai1 at 93 lanes the first ask after a restart was
  0.8–1.2 s. A rebuild from an empty store reads every registry, which is the cost of the first rounds of a
  run (the 42 s of 10×20 on v0.5.16 is the upper bound seen). **No two layouts side by side.** Cockpits on one
  machine upgrade together, or the older one gets `ErrMismatch` and is told to `index stop` (Q6).
  **Announce the wipe before the release.** On ai1, the lanes' daemon and the persona daemons hold indexes
  built by v0.5.17. Tell the people who run them (through kton-coordination) that the first query of the
  Schema 3 cockpit empties the store and rebuilds it once. The first round after the upgrade then costs a
  rebuild, not a normal ask.
- **D3:** no format change. The gate accepts more cases.

### Expected gain, against the measured numbers

- **Normal round (finding 12).** Today R readers × the changed scopes are projected, so the work is R·C. With
  D2 it is C projections per machine plus R assemblies (steps 2 and 4: one batched identity request, one ASK,
  one store-side update). At 60 readers on ai1, the first ask (3.5–6.6 s, of which 0.26–0.44 s is fixed) should
  fall towards the fixed cost plus one assembly. The target is ≤ 1.0 s median at 60 readers. This is a target,
  not a measurement: the assembly cost is not measured yet. The growth becomes linear in lanes, not R·L.
  How it is checked: the same harness (`scale.py run --users 6 --lanes 15`), with `COCKPIT_TRACE` splitting
  identity / derive / adopt / assemble.
- **Join round (finding 13).** Today: a full build per reader, p95 25.6 s (ai1) and 52.0 s (PC). With D3
  alone: a store-side copy plus the joining registry's delta per reader. With D2: one new scope graph
  projected once, and per reader the new key's few attestations plus an assembly. The join round should cost
  about a normal round. The machine-wide re-read for a new key (`store.go:355`) stays, once per machine.
- **Memory (finding 14).** ADR-018 stores the claims twice: the union and the scope graphs. D2 keeps one copy
  per reader (the union) and one per identity (the scope graphs). At 60 readers that roughly halves a view's
  claim triples. With opt. 7, nothing old stays behind. Expect the 1.7–1.9 GB at 60 readers to fall to under
  half. If M1 allows dropping the per-reader union, it falls far more. Measured with the harness's
  memory-after-round.
- **Renaming a key, changing a tier:** one small update instead of a full build (D1).

### Risks

- **Identity is wrong (unsound) → a reader lists another reader's content.** This is the central risk. It
  gets the property test with several readers, the soundness assertion and the reader-side signer ASK. Input
  4 (cross-scope replacements) is excluded from sharing for this reason, and a replacement that arrives later
  counts its target scope as touched (R1).
- **A graph written into the daemon by someone else is adopted by every reader that computes its identity**
  (kton-review, design review of #326). The identity's inputs come from public records, and D2.4's check
  covers only newly listed graphs and untrusted signers. Accepted by MH (Q5 (a), D2.7): the index decides
  nothing, and every answer stays checkable against the signed records by their keys.
- **Copy-on-write of a large shared scope.** A one-claim change copies the scope once per machine. For a
  30k-claim scope read by several checkouts that could cost more than today's per-reader patch. The size
  threshold (M3) falls back to a graph per reader, so the worst case is today's behaviour.
- **Store-side union edits are slow in Oxigraph** for large deltas (a first assembly). Measurement M2 times
  `INSERT … WHERE { GRAPH … }` at 10k–100k triples before the build.
- **More moving parts in the index.** There are more ways for the patch to go wrong, and the counters plus
  `lastFallback` must keep every fallback visible.
- **`indexMoved` (#259, ui-shell).** Graph names change on adoption, and the state hash per graph stays
  (`viewstate.go`). An adoption looks like "this scope's graph changed", which is true.

### Alternatives considered

- **Per reader, but delta-shared.** Memoise `projectClaims`' output per (delta, effective keys, fingerprint)
  and apply it to each reader's own graphs. This saves the Go projection but keeps R writes and R copies in
  memory, and the measurements say the time is per-reader work on one daemon, writes included. This is the
  fallback if M1–M3 show that shared graphs are slow.
- **A separate Oxigraph per key set.** In the lanes, the key sets are about the users, so 6–8 daemons per
  machine, each with every record. It gives up ADR-012's one daemon per machine and multiplies memory, and the
  readers inside each daemon are still per slot. Rejected.
- **One view per key set over everything the machine holds.** A reader would see registries it does not
  federate, which breaks SPEC §12.4's "answer exactly as reading the registries would". Rejected.
- **Content-address the whole slot.** This only shares when a reader's entire inputs are equal. In the lanes,
  each reader's own registry is ahead of its read checkout while it works, so this rarely applies.
- **Do only 4 + 5 + 7.** This fixes the join spikes (finding 13) and memory (finding 14), but not finding
  12's per-reader growth in normal rounds. It may be enough at the lane cleanup's size (MH 02.12.: ~25 lanes,
  ~18 running). At 20 readers on ai1 the first ask was 1.2–1.3 s. This is why D2 waits for a remeasure (Q2 (b),
  decided).

### Implementation order: separate PRs, 5 → 4 → measure → 6 (decided, Q1 (a) and Q2 (b))

PR A and PR B are built. PR C and PR D are built only if the remeasure in step 3 still shows the first ask
above ~1.5 s median at the real lane count (Q2). The remeasure (02.12., `runs/20261202-2249-u6x15-pc2`: first ask
5.1 s median on ai1, 8.1 s on the PC) did, and PR C is built, and PR D with it (see "As built (PR C)" and "As built
(PR D)" below).

1. **PR A: D1 (opt. 5).** Small. D2 needs it, since shared graphs must carry nothing per reader. It stands
   alone (renames stop rebuilding). Tests: D1's list.
2. **PR B: D3 without D2 (opt. 4), after opt. 7's PR.** It removes the worst measured number (52 s p95) with no layout change and
   no ADR-013 change. Its delta semantics (a new key's attributions, a new registry from 0, admitted waiters)
   are exactly what D2's "derive I′ from I" needs, so they are built once and proven once. Only the seeding
   copy is replaced later. Tests: D3.3.
3. **Measurements M1–M3** on lanes-size and 100k fixtures (`scope_graphs_bench.py`, as ADR-018 did): the
   default graph as a list of a few hundred graphs, store-side copy speed, and the copy-on-write threshold.
   Then MH's remeasure with the harness at the real lane count, with A + B + opt. 7. This step decides
   whether 4 and 5 are built.
4. **PR C (conditional, Q2): D2.1/D2.3 (identities, `a(reg,S,k)` in `apply`, adopt/derive/build, the per-reader union edited in
   the store), Schema 3.** Tests: the multi-reader property test, soundness, the signer ASK,
   `TestShared_TwoReadersDeriveOnceAndAdopt`, `TestShared_InPlaceOnlyWhenNoOtherReaderListsIt`,
   `TestShared_AReaderNeverListsAGraphWithAnUntrustedSigner`, `TestShared_ALaterCrossScopeReplacementTouchesItsTarget`
   (R1), `TestShared_AnAdoptedGraphIsNotPatchedBeforeTheMarkListsIt` (R2),
   `TestShared_ARepeatedOtherQuadStaysInTheUnion`, `TestShared_EveryDaemonShares`,
   `TestShared_TheSignerCheckRefusesAGraphWithAnUntrustedSigner` (a pre-placed graph under a
   computed identity, with an untrusted `nk:signer`, is not adopted, and the reader builds its own), and the
   e2e vocabulary queries with equal rows.
5. **PR D (conditional, with PR C): D2.6, eviction of shared graphs** (after opt. 7's PR): `TestEvict_ASharedGraphNoReaderListsIsDropped`,
   `TestEvict_ASharedGraphAnotherReaderListsStays`, `TestEvict_ASweepRacingAnAdoptionKeepsTheGraph` (R3), and
   a sweep racing a derive.

The other order, 5 → 6 → 4, would make 4 nearly free (a join only adds identities). But it keeps the 52 s join
spikes until the largest and riskiest PR lands, and it would have to prove the new-key delta inside that PR
anyway.

### As built (PR C)

D2.1–D2.5 and D2.7 as decided, with store schema 3. Where the build had to choose:

- **Identity locks are 256 stripes** (`datasets/sg-<first byte of sha256(I)>.lock`), not one file per identity:
  identities change with every claim, and lock files are never removed (a waiter on a removed file holds a lock
  nobody else sees). Holding a stripe holds every identity in it, so D2.5's order and its guarantees stand.
- **The identity also names the index directory and the build** (`builtBy`). D2.7's "graphs are shared only within
  one index directory" is made a property of the identity: a cockpit that reaches the store through `index.url`
  keeps its bookkeeping and locks in a directory of its own, so its readers share with each other and never adopt
  a graph of readers whose locks they do not take.
- **The copy threshold (M3) was not measured before the build:** `shareMaxClaims` is 2000 claims. A reader that has
  to derive a scope of that size while another lists it copies it once into a graph of its own (its slot in the
  identity) and patches that in place from then on, as before D2. `TestScale_UnionEdit` times the copy.
- **The signer check is a SELECT over the candidates**, not an ASK, so the reader knows which graph it refused; it
  runs over every graph a reader is about to adopt (registered under its identity), and the answer's `index`
  section names the refused ones.
- **An adoption edits the union by the deriver's edit (M2).** Measured, an adoption that reads the old and the new
  graph whole inside the store costs 15-50 µs per triple moved (`TestScale_UnionEdit`: 150 graphs of 1000 triples,
  33 s). A graph derived on a copy therefore keeps the edit it was made by (`<g>:del`, `<g>:ins`, `<g>:sins`, and
  `urn:kton:derivedFrom` in `urn:kton:shared`); a reader that lists the source and adopts the copy edits its union
  by that edit, as an in-place derive does. Only an adoption from another source (rare: a reader that lagged two
  states) reads both graphs, with the successor as an anti-join first.
- **R1's record:** what a node of the reader's view replaces is kept in its chain graph (`<claim>
  urn:kton:replacedFrom <scope>`), so a replaced claim that arrives later finds its scope's graph is the reader's own.
- **Until PR D:** a shared graph is unregistered by the update in which its last reader lets it go (after checking
  under its identity lock that no other mark lists it) and marked `urn:kton:dropPending`; every reader that lets a
  graph go records itself (`urn:kton:releasedBy`). A query that prepared before may still name the graph in its
  dataset (kton-review F1 on #342), so the graph is emptied only when the readers' lock of every view that released
  it can be taken: after the releasing query's answer, at the next release anywhere, at a dropped view and at every
  sweep. A released graph is patched in place by its remaining reader only under the same condition, else on a
  copy. What stays pending is what a query was reading when it was released, until the next release or sweep after
  that query ends; what a crash leaves (a graph nobody lists, registered or pending) is what D2.6's sweep is for.
- **The reader graph has generations** (kton-review F2 on #342). Its metadata names the scope graphs by their opaque
  names, so a build that moves a scope to another graph writes a new generation (`urn:kton:view:<slot>:labels:<gen>`,
  named by the mark's `urn:kton:reader`), and a query that prepared before finds the graphs its dataset lists by their
  metadata, as ADR-018 section 3 has queries do. The old generation is pending like a released graph. A derive in
  place edits the current generation, as before D2; a rename writes a new one (D1, amended 18.12.).
- **D2.3 step 4's "never a mix" holds for the graphs a query lists and their metadata, not for the union:** the union
  of the claims stays the reader's own and is edited in place, so a query that prepared before its reader's next
  build may read the newer union beside the graphs it listed. That is the mix a query could meet before D2 whenever a
  scope was new to its view.

### As built (PR D)

D2.6 as decided, in the sweep that already drops registries and views (`sweep`, after `sweepViews`), with no second
mechanism. Where the build had to choose:

- **The sweep marks, `dropPending` empties.** What no mark lists is marked `urn:kton:dropPending`, as its last reader
  would have, and emptied by PR C's `dropPending` with `dropChunked`. So a graph a query in flight may read stays: a
  reader that released it is named by `urn:kton:releasedBy` (a graph released by one reader while another listed it,
  whose other reader then crashed, keeps that name), and a stale reader graph generation is marked as released by its
  own view.
- **What it collects:** a scope graph that is in the store or has triples in `urn:kton:shared` and that no mark lists,
  with its side graph and its edit (a side graph or an edit is collected by its scope graph's name, so one whose scope
  graph went goes too, and a registration of a graph that is not there is forgotten); and a reader graph generation
  (`…:labels`, `…:labels:<gen>`) its view's mark does not name, never one of the views of the build that sweeps.
  `dropPending` now also takes the first generation (`…:labels`), which every first build marked pending and nothing
  emptied, unless a mark names it as current.
- **R3:** the sweep reads what is in the store before what the marks list (a graph is written in the update that
  lists it, so one written later is no candidate). A registered candidate is marked under its identity stripe lock,
  only while still registered under the identity the sweep read, by an update that looks again inside the store that
  no mark lists it and that the epoch is the one the sweep read. The look-again is the update's condition, not a
  separate query.
- **Readers' lock files go with their view** (kton-review's nit on #329). `flock` now keeps a lock only while its file
  is still the one at its path, else it takes the lock again on the file there now; so a drop removes the view's
  readers' lock while holding it exclusively, and a query that waited on the removed file takes the one made at the
  path next, which a later drop sees. A file that is not there is one nobody holds, so `inFlight` no longer makes it
  again. The sweep removes the readers' locks of views without a mark that nobody holds. Where an open file cannot be removed
  (Windows), the removal fails and the file stays, as before.

### Amended 2026-12-16: a growing scope is not copied per claim

D2.3 step 3's derive on a copy, below M3's threshold, gave the copy the public identity for the other readers to
adopt. Measured on the lanes (a workbench window asking every 30 s beside another view of the same keys, one claim
every 15–30 s): every claim copied the scope graph (`ADD`), the other reader adopted the copy, and the old graph was
emptied, about twice the scope graph in the write-ahead log per claim (5.8 MB + 3.4 MB for a scope of 1,000 claims;
1.3–1.8 GB between flushes), and the window's patch took 0.5–1 s. "The first derives, the other 59 adopt" holds for
one claim; for a scope that keeps growing it is one copy per claim.

Now a reader that derives a scope whose graph another reader's mark lists derives on a copy of its own: the reader's
slot is in the copy's identity, as above the threshold, and the reader patches it in place from then on. The other
reader, left the only one to list the old graph, patches that in place. A growing scope costs one copy per reader,
not one per claim (`TestShared_AGrowingSharedScopeIsNotCopiedPerClaim`: about 15x less log per claim at 120 claims,
the gap growing with the scope). What a build projects is still shared (step 3's build and adopt); a copy made
because a query in flight reads the graph (D2.5) keeps the public identity. The price: readers with equal inputs no
longer share a scope graph once it grew while both listed it; each holds one, as above the threshold (the property
test's twin check allows exactly that, and that neither lists the other's own). Option (a) of the measurement, editing a
shared graph in place when every reader that lists it moves to the same identity, would keep one graph, but each other
reader's union, reader graph and mark would have to move in the same update and no query of theirs could be reading
it; not built. `TestShared_TwoReadersDeriveOnceAndAdopt` became `TestShared_TwoReadersAdoptWhatIsBuiltAndOwnWhatGrows`.

## 7 Questions for MH (decided 2026-12-02)

- **Q1. Order.** (a) 5 → 4 → measure → 6. (b) 5 → 6 → 4. **Recommended: (a)**, for the reasons just above. **Decided: (a).**
- **Q2. Build D2 now, or after the measurement?** (a) Accept D1–D3 now and build all of it. (b) Accept the
  design now, build D1 and D3, and build D2 only if the harness after A + B + opt. 7 still shows the first
  ask above ~1.5 s median at the lane count actually running. (c) Defer D2's decision. **Recommended: (b). Decided: (b):** MH remeasures after D1 + D3 + opt. 7.
  The lane cleanup brings the real load near the 20-reader numbers, where D2's gain is smallest. Its risk
  (D2's soundness) is the largest of the three.
- **Q3. The per-reader union.** (a) Stored per reader, edited in the store (D2.2). (b) Replaced by listing the
  shared graphs as the default graph, if M1 shows ≤ 1.5× at lanes size. (c) Shared by an identity of its
  member list. **Recommended: (a), switching to (b) only on M1's numbers.** (c) rarely shares in the lanes. **Decided: (a).**
- **Q4. Labels for which keys.** (a) Only keys that verify a claim node in the reader's view, as today, so
  answers stay byte-equal. (b) Every trusted key. This is simpler, but a query listing agents gains rows, and
  steps' signers that sign no claim gain labels. **Recommended: (a)**, with (b) as a later, announced change
  if wanted. **Decided: (a).**
- **Q5. Sharing on every daemon or only on some.** (a) Share on every daemon, with D2.4's signer check.
  (b) Share only on a daemon whose image refuses requests without a token, per reader otherwise.
  kton-review recommended (b) (its point is under Risks). **Decided: (a)** (MH): "kton enforces no security,
  keys make things checkable". Later the same day MH removed the index token itself (no security
  infrastructure), so there is no such distinction any more (D2.7).
- **Q6. Scope of the patch and the migration.** (a) Joins patch, removals rebuild, and the Schema 3 upgrade
  rebuilds once with no side-by-side layouts. (b) Removals patch too. (c) Keep both layouts for a release.
  **Recommended: (a).** Removals are rare, the index is a cache, and two layouts would double every test.
  **Decided: (a).** ("No side-by-side" is about store schemas. Until D2 is built, every daemon is per reader.
  Once it is built, every Schema 3 daemon is shared: D2.7.)
- **Q7. Registry identity by content at the read level too.** (a) Content only in derived graphs (D2.1); paths
  stay the reading bookkeeping, and two clones of one registry are each read once. (b) Ask kton for a position
  digest that covers signatures, so the index can read a clone once and share its bookkeeping
  (principle 5: the kernel's answer, not ours). **Recommended: (a) now, and file (b) with kton as a request
  if the harness shows duplicate reads matter.** **Decided: (a).**
- **Q8. Scopes with a replacement from another scope.** (a) Not shared, as in D2.1. (b) Shared, with the
  incoming replacements in the identity. **Recommended: (a)** until a data set has them. It is correct, and
  it is simpler to prove. **Decided: (a).**
