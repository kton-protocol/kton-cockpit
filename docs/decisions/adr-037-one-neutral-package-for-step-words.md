---
title: "One neutral package for step words; a repository backend's ingested records are signed by a per-machine ingest key"
type: "decision"
project: "kton-cockpit"
date: 2026-12-15
status: "accepted"
tags: [architecture, packages, steps, recorder, improve, ingest, trust]
---

# ADR-037: One neutral package for step words; ingest signed by a per-machine key

## Status

Accepted by MH 2026-12-16 (kton-coordination 8a2bc819). Open questions 1 (`differs` as its own template
`pmx/differs`: agreed by kton-review and the backend lane) and 3 (the package's name `steps@1`: agreed by the
ktonpkg lane) are settled; `packages/steps@1/` is built from `packages/steps/` and sealed with the kton-cockpit
package key `f0e3240cff7089ab`, as the other neutral packages are.

Proposed 2026-12-15. Carries out MH's decisions of 15.12. (kton-coordination 7188ddb0): the switch to the improve
backend's own nekton later must be a change of source, not a translation; so the words the recorder and the
backend use for steps live in one package both adopt. The list of words is the backend lane's proposal
(cockpit-improve-backend, 15.12.), taken here with the changes section 3 names; kton-cockpit and
cockpit-verticleformat agree which package holds it, kton-review reviews. This ADR names `steps@1` as kton-cockpit's
proposal for where it lives. The sources are in `packages/steps/`, the sealed build in `packages/steps@1/`.
Builds on ADR-035 (neutral packages), ADR-036 (improve as one source; its open question on the foton record form).

Changed 2026-12-16 after MH 16.12. (on the acceptance proposal: "modify, change first"): the ingest is incremental,
with a full rebuild only on demand and at the switch; a changed step's old claims are retired by the ingest key's
own replacement; the watermark is the backend's own clock at the start of the last round, kept in a round claim the
ingest signs; the expected requests and time are in section
7.4.

## Context

The words for steps are spread over four places that do not agree:

- the core's init skeleton (`cockpit/cli/skeleton/templates`, admitted by `cockpit init`): `describes`,
  `rationale`, `reproduces` (SPEC §7.9, SPEC §8.2, SPEC §8.6), and `located-at`, `runs-on` (SPEC §8.8);
- the recorder module: `based-on` under `https://kton.dev/v/pmx/` (`recorder/recordermod/templates`), and the
  demo program's `parent-step`, `final-model`, `base-model`, `key-step` under the same namespace;
- the improve backend, which reads `https://kton.dev/v/pmx/{based-on, parent-step, base-model, final-model,
  key-step, not-followed}` and has two more marks, *reference model* and *full model*, with no word yet;
- a reproduction whose outputs differ: signed nowhere (SPEC §8.2), though MH decided it is signed (F6; the
  recorder's acceptance case T37).

Claims under the pmx/ IRIs are already signed, on git branches and in local stores.

## Decision

### 1 One package, `steps@1`

A neutral package in `packages/steps/`, held and sealed by kton-cockpit like the four of ADR-035, built by
ktonpkg's `BuildTemplates` as it is (templates and queries, no controls). The recorder, the improve backend's
ingest and, later, the improve backend's own nekton adopt it. Words:

| template | predicate | fields (required first) |
|---|---|---|
| `based-on` | `https://kton.dev/v/pmx/based-on` (kept) | `based-on` (ref); `why` |
| `parent-step` | `https://kton.dev/v/pmx/parent-step` (kept) | `parent-step` (ref); `why` |
| `final-model` | `https://kton.dev/v/pmx/final-model` (kept) | `value`, `why`, `cleared` (all optional) |
| `base-model` | `https://kton.dev/v/pmx/base-model` (kept) | as `final-model` |
| `key-step` | `https://kton.dev/v/pmx/key-step` (kept) | as `final-model` |
| `reference-model` | `https://kton.dev/v/pmx/reference-model` (new) | as `final-model` |
| `full-model` | `https://kton.dev/v/pmx/full-model` (new) | as `final-model` |
| `describes` | `http://purl.org/dc/terms/description` (kept) | `value` |
| `rationale` | `https://w3id.org/ep-plan#hasRationale` (kept) | `value` |
| `reproduces` | `https://kton.dev/v/reproduces` (kept, kton's own) | `level`, `reproducedBy`; `normalizer` |
| `differs` | `https://kton.dev/v/pmx/differs` (new) | `reproducedBy` (ref), `differs` (the differing files); `firstDiffering` (ref), `normalizer` (ref) |

Queries: `marks` (every standing mark of a step, one row per claim) and `edges` (every standing `based-on` and
`parent-step`). Columns in `packages/steps/README.md`. The list is proposed pending the backend lane's final list.

`not-followed` is dropped (MH 15.12., 7188ddb0 point 4), like "dead end": it is in no package. A mark is not a
domain verdict.

### 2 The IRIs already signed are kept

Every predicate already signed keeps its IRI exactly: `pmx/` for `based-on`, `parent-step`, `base-model`,
`final-model`, `key-step`; the core's for `describes`, `rationale`, `reproduces`. The new words sit beside their
siblings under `pmx/`: `reference-model`, `full-model` and `differs`.

`https://kton.dev/v/` itself is `nk:`, kton's own namespace (kton's vocabulary, `NS`): application terms stay out of
it (kton's vocabulary rules, section 2; kton dropped `nk:confirmed` for that). `reproduces` is kton's own term and
stays; `differs` is new and unsigned, so it goes under `pmx/`, not beside `reproduces` in `nk:`. `pmx/` is an
existing package-style namespace, the one the recorder and the backend already sign under; it is kept because
claims are signed under it, not as an exception to the neutral packages' rules. A kton-level "did not reproduce"
term would be a change to kton's vocabulary and kton SPEC §9; it is not proposed here.

Rejected: moving every word under `https://kton.dev/v/steps/`, as ADR-035's packages are under their own name.
Claims signed under `pmx/` would then need either a translation (what MH wants to avoid) or a reader that reads
both namespaces for a transition, with every query written twice and no end to the transition, since signed
claims never go away. Keeping the IRIs makes old and new claims one set, and adopting the package a change of
where the template comes from. An IRI is a name: `pmx/` claims no domain, and the package's other rules hold
(no company, workgroup or person in it).

### 3 What changes against the backend lane's list

- **A differing reproduction is its own template, `differs` (under `pmx/`), not `reproduces` with `result: differs`.** The
  predicate `reproduces` is kton's own (`vocab.Reproduces`, kton SPEC §9): a conforming reader, the cockpit's
  `ask` and the recorder's queries read a `reproduces` claim with a level as a reproduction. A reader that does
  not know a new `result` field would read a differing one as reproduced, and a `differs` claim cannot carry a
  level it did not reach. The field names stay the backend lane's: `differs` (the files) and `firstDiffering`
  (the first step whose outputs differ), with `reproducedBy` and `normalizer` as in `reproduces`. The kernel has
  no list type, so `differs` is a string: a JSON array of the paths, as decisions@1's `options` is.
- **A mark ends by `cleared`, through the core's replacement.** The cockpit has no general retraction
  (SPEC §8.6: taking a claim back is the substrate's supersession, not an inference); decisions@1's `withdraw` is a
  control of kind record that signs its own template, which a mark does not need. Each mark template has
  `replace: previous`: a newer mark by the same signer on the same step replaces the earlier one, and one with
  `cleared: true` ends it. The kernel has no boolean, so `cleared` is an enum `true`/`false`. The ingest
  writes `cleared` to retire its own mark when the backend unset it or the step has a new run (section 7.2).
- `value` of every mark is optional (improve's marks carry no name); `key-step` keeps `value` because claims
  carry it today.

### 4 `differs` is signed by say; SPEC §8.2 changes in a follow-up

T37 (acceptance, merged) expects `reproduce --sign` to commit a claim naming the differing step and its files. The
follow-up, not in this PR: when the comparison does not reproduce, say signs `differs` (subject the reproduced
foton, `reproducedBy` the rerun's foton, `differs` the outputs whose bytes do not match, `firstDiffering` the
first such step of a chain, `normalizer` when one was offered) instead of signing nothing, and refuses a
`differs` a caller fills in, as it refuses a caller's level. SPEC §8.2's "no claim is written at all" becomes
"no `reproduces` claim; a `differs` claim". T37's wording ("a reproduces claim with result differs") then reads
"a differs claim"; its checks (`reproduces` in the commit subject, `differs` and the file in the nekton diff)
hold as they are when the commit subject names the reproduction. Until then `differs` is in the sources only.

*Built 16.12. (SPEC §8.2): say signs `differs` where the repository admits the template, and `ReproducesFromRun`
fills it for a run folder whose output has the record's name and other bytes. `firstDiffering` is not filled: say
compares one record, and a chain's first differing step is the record that is reproduced and differs first, which
its own `differs` claim names as its subject.*

### 5 `describes`, `rationale`, `reproduces` stay in the core skeleton

A fresh store needs them before any package is installed, `publish` signs `describes` and `rationale` among its
claims (SPEC §7.9), and `say` runs its own comparison for `reproduces` (SPEC §8.2). So the skeleton keeps them, and
steps@1 carries byte-identical copies, with a test that the bytes match (as `TestInitTemplates_MatchTheSkeleton`
keeps the skeleton and the UAT skeleton one). In a repository that holds the skeleton's copy, the package's
template of the same predicate is not offered (one predicate, one template, SPEC §9.11) and `doctor` names it;
the claims read the same either way, and where the repository holds none (an improve repository) the package's
is used. Later option: drop them from the skeleton once steps@1 is installed by default.

### 6 `located-at` and `runs-on` go to the backend's own package

They are improve artefacts (where an improve step is; the improve run server's tool installation), not step
words. They leave the core skeleton for the improve backend's own package, which the backend lane builds,
**after** that package exists, so nothing breaks: until then the skeleton keeps them and SPEC §8.8 stands.

### 7 Ingest: derived from the backend, incremental, signed by a per-machine key in tier `ingest`

*Changed after MH 16.12. (answer to the acceptance proposal: "modify, change first"): the ingest is incremental,
not a rebuild from scratch each time. The earlier text rebuilt the cache on every ingest, so that a removed mark
disappeared with the old cache.*

The improve backend's ingest derives `located-at`, `based-on`, `parent-step` and the marks from the backend;
publish, the shim and reproduce on that backend stop writing them, so the local kton there is a pure cache (the
backend lane builds this).

- **Who signs.** Until improve signs its own records, what a machine derived from the backend is signed by that
  machine's own **ingest key**. Its private key lives in the machine's untracked local folder,
  `.kton/local/ingest/<host>.key`; its `.pub` is listed in a trust tier of its own named `ingest`
  (`.kton/keys/ingest/`, the committed public-key layout). An ingested claim's `by` is the ingest key's identity
  (tier `ingest`, one per machine), never the person's: the person may appear only as a field the backend reports
  (who set a mark, who ran a step), never as the signer. `ask producer` then names the ingest key.
- **Reproductions are measured, not copied.** The ingest does not sign `reproduces` or `differs` from the
  backend's own run result or the hashes it recorded: that would be a level the cockpit did not measure, which
  say refuses (SPEC §8.2). The ingest gets the level, or the differing files, through say's own comparison on bytes
  it fetched from the backend (the same rule say follows for anyone); where it cannot fetch them, it signs neither.
- **Ingested claims never travel.** Claims in tier `ingest` are this machine's cache: they are not pushed, not
  published, and not unioned into a federation. Another machine ingests its own.
- Later the backend's per-user keys replace the ingest tier: a change of source, not a migration.

#### 7.1 Incremental by default; a full rebuild only on demand and at the switch

An ingest reads what changed in the backend since the last one, and for each changed step signs only the
difference between what the backend says now and what the ingest key already says about that step:

1. **Find the changed steps** (the backend gives no "changed since" listing, and a step's own version and
   modification time do not move on runs, text edits or marks; measured by the backend lane, 16.12.). One listing
   of the root's trees; per tree its audit trail (runs, new step versions, new steps) and its listing of steps (a
   step that is gone); per step it already knows, the step's own audit trail (marks, set and unset, and text
   edits appear only there). Each trail is read newest first and cut at the watermark (7.3).
2. **Read the changed steps** as the full walk does: the step, its inventory and metadata, for each linked input
   the version it pins (the signed locator: revision history, the file by full id, the pinned revision), and the
   files of a new run that are not here yet.
3. **Compare and sign the difference**, in one batch with `unlessSaid` (SPEC §8.10): what the backend says and the
   ingest key does not, it signs; what the ingest key says and the backend no longer does, it retires (7.2); what
   both say, it leaves (a repeat is not signed again). The batch also carries the round claim (7.3). An ingest in
   which nothing changed signs and commits nothing, not even a round claim.

A **full rebuild** drops the local store and ingests every step, as the earlier text did on every ingest. It runs
only on demand (a person or a check asks for it; it also compacts the retired claims away) and at the switch to the
backend's own nekton, where the cache is dropped and rebuilt, not migrated (claim ids change with the signer:
nekton `claim.ClaimID` hashes the statement including `by`; foton ids do not: plankton `foton.FotonID`). A machine
with no round claim yet, or whose store was deleted, has no watermark, so its first ingest is a full one.

#### 7.2 Retiring a changed step's old claims: the signer's own replacement

The stores are append-only: the ingest cannot drop a claim, so it retires one the way the core already lets a
signer retire its own claim. A retiring claim has the **same template** and **subject**, is signed by the **same
ingest key**, names the old claim in `replaces` and carries `cleared: true`. The core projects that as
`nk:replacedBy` on the old claim (ADR-013 A5: same template, every signer of the replaced claim, a shared
subject), and `cleared: true` ends the line. One retiring claim per retired claim (`replaces` names one claim).

What a step change makes false, and what it does not:

| the backend changed | what the ingest signs |
|---|---|
| a mark set | the mark about the step's current foton (`replace: previous` names an earlier cleared one) |
| a mark unset (the step's trail says `value=false`) | the mark with `cleared: true`, replacing the standing one |
| a new run of the step (a new foton) | `located-at` and the step's marks about the new foton; for the old foton, `located-at` and each standing mark with `cleared: true`, replacing them |
| a step removed | `located-at` and each standing mark of its foton with `cleared: true` |
| a new step | its claims, as the full walk would |

`based-on` and `parent-step` are **not** retired: they are facts of one run (a foton's inputs are part of its id,
and a step's parent is fixed when it is created), true of the old foton after a new run as before. If the backend
lane finds an edge that can change under the same foton, that template gets `replaces` and `cleared` the same way,
in the package's sources before they are sealed. `reproduces` and `differs` are measurements of bytes and are never
retired.

So the marks already end through the core (section 3), and `located-at` needs the same two fields: the backend's
own package (section 6) carries `located-at` with `replace: previous` and an optional `cleared`, under the same
predicate. The ingest runs on that package, so it waits for it as section 6 does.

**Rejected:**

- **(a) A scope per step**, its newest head winning. A scope's name must be configured and its seed is an operator
  act (SPEC §8.5); a step tree would need a seed per step. A head orders a chain but retires nothing in it: a
  reader would still have to tell the newest ingest round of the scope from the earlier ones by position, in every
  query. Leaving scopes out of a read (ADR-023) is for closed scopes, not for superseded rounds.
- **(b) A cache generation field** (readers keep the latest generation per step). Every template the ingest signs
  would need a generation field and the backend's step id, `located-at` and the core's own templates among them,
  and steps@1's shared templates must stay the core's and the recorder's byte for byte (section 5). Every reader
  would need a "newest generation of this signer for this step" filter that only ingest-aware readers know, and a
  removed step would still need a tombstone, since no newer generation comes for it.
- **(c′) A separate withdrawal** (a control of kind record signing its own template, as decisions@1's
  `withdraw`). Every reader would join one more predicate; the replacement above is the core's and readers already
  honour it.

**What readers do.** `marks` is unchanged: it already leaves out a replaced or cleared mark, so a mark unset in the
backend disappears with the next ingest that sees it. `edges` is unchanged and returns the edges of every run, the
earlier ones included; a reader that wants only the backend's current tree keeps the subjects with a standing
`located-at` (not replaced, not cleared), one join. A step's current foton is the one whose `located-at` stands.
Nothing reads the ingest's watermark or any other state of it.

#### 7.3 The watermark: the backend's clock at the start of the last round, in a round claim

The audit trails are cut by the backend server's clock, so the watermark must be in that clock, and it must be the
time a round **started**: a round that takes minutes would otherwise miss an edit made while it ran (backend lane,
kton-review on #717). A claim's `when` is neither: it is the signing machine's clock (SPEC §8.6), taken when the
round ends.

- **The round claim.** Each ingest round that signs anything signs, in the same batch, one claim from a template
  in the backend's own package (section 6), `ingest-round`: about the backend root it ingested, by the ingest key,
  with `cutAt`, the backend server's time at the round's start (the HTTP `Date` of the round's first response,
  RFC 3339), and `replace: previous`, so the newest stands. No field is added to the shared templates, which stay the
  core's and the recorder's byte for byte (section 5).
- **The cut** is the standing round claim's `cutAt` less a small overlap (proposed: 60 s, for `Date`'s one-second
  resolution and the server writing a trail entry after the time it carries). Re-reading the overlap costs no
  request (a trail is one request however far back it is read) and signs nothing twice (the comparison and
  `unlessSaid` find the repeats). A round that found nothing signs no round claim, so the next one cuts at the same,
  earlier point: correct, only a little more to read.
- **No core state** (SPEC §13): the round claim is in the local store like every ingest claim, and deleting the store
  resets the watermark with the cache (the next ingest is a full one). The backend lane's own step cache
  (`.cockpit-improve/`) is not needed for it.
- **Fallback, only when the server sends no `Date`:** the ingest measures the skew between its clock and the times
  of the trail entries it reads, and widens the overlap by it; where it cannot bound the skew, it refuses the
  incremental round and says a full rebuild is needed. Measuring skew on every round (kton-review's option b) is
  rejected as the rule: it guesses at what the server's `Date` states, and a slow round would still need the start
  time.

#### 7.4 Expected requests and time

**Measured** by the backend lane (16.12., read-only):

- The change check's reads, on improve 4.4.6: a tree's audit trail is one request (~180 ms), a step's own trail one
  request (~150 ms). Marks (set and unset, as `value=false`) and text edits are only in the step's own trail, not
  in the tree's.
- **A full rebuild on 5.0** of mh3c (4 trees, 78 records): **2,037 requests / 171 s without files, 2,399 / 237 s
  with them.** Without files: 580 child listings, 522 resource GETs, 158 metadata, 8 parent-step, and 256 × 3 = 768
  GETs for the signed locators of linked inputs (revision history, the file by full id, the pinned revision; one
  triplet per link). The files are 277 content GETs. That is ≈26 requests per record (2,037 / 78), ~10 of them the
  locator triplets (768 / 78), ~16 the walk; ~31 per record with files (2,399 / 78); a mean of ~84 ms per request
  (171 s / 2,037), ~99 ms with files (237 s / 2,399).
- On 4.4.6 the T37 acceptance root (5 trees, ~36 steps, 6 records): 144 requests / 16.4 s without files.
- The "25-minute mh2 run" (12.11.) was the old publish design (registry files kept in improve folders): 5,689
  requests / 1,012 s, 550 s of them folder listings. It has no ingest count; only the size of the tree is taken
  from it.

**Reconciled.** The first version of this section counted 3–4 GETs per step for the walk, from T37, where few
steps are records and few inputs are links. mh3c shows the cost of a record: ~16 GETs for the walk (the listings and
resource reads grow with the steps around it) and one locator triplet per linked input (~3.3 links per record,
256 / 78). The model below uses mh3c's per-record costs.

**Model for a tree like mh2.** Assumed (marked *): **S = 18 steps, each a record** (*; the backend dry run of mh2 had
18 steps), **T = 3 trees** (*; mh3c has ~20 records per tree, T37 ~7 steps per tree), a changed record costs what a
record costs in mh3c's full walk: **26 requests, 31 with its files**; **0.09–0.18 s per request** (mh3c's 5.0 mean,
rounded, to the 4.4.6 trails' ~180 ms). Full rebuilds are scaled from mh3c by records (× 18 / 78).

| case | requests | arithmetic | time |
|---|---|---|---|
| change check, nothing changed | 25 | 1 root listing + 2·T (trail, listing) + S step trails = 1 + 6 + 18 | 2.3–4.5 s |
| marks or texts changed on some steps, no new run | 25 | as above: the step's trail already says what changed | 2.3–4.5 s |
| 1 step with a new run | 56 | 25 + 31 | 5.0–10 s |
| 10 % (2 steps with a new run) | 87 | 25 + 2·31 | 7.8–16 s |
| full rebuild, records only | ≈470 | 2,037 × 18 / 78 | ≈39 s (171 s × 18 / 78) |
| full rebuild, with files (a fresh machine) | ≈554 | 2,399 × 18 / 78 | ≈55 s (237 s × 18 / 78) |
| **mh3c itself** (78 records, 4 trees): change check | 87 | 1 + 2·4 + 78 | 7.8–16 s |
| mh3c: full rebuild, measured | 2,037 / 2,399 | without / with files | 171 s / 237 s |

**The backend lane's optimisation: a per-link locator cache.** The locator triplet depends only on the link's
version, so the backend lane proposes a local cache of signed locators keyed by the link's `entityVersionId`: a
link whose version is known costs no triplet. It is the backend lane's own derived cache (deletable, consulted for
no verdict), not core state. With it warm, a changed record costs ~16 requests (+ its files), and a full rebuild of
a known tree drops the 768 triplets: mh3c ≈1,270 requests without files (2,037 − 768), mh2-size ≈290 (16 × 18).
A new run with new links still pays a triplet per new link.

Local work comes on top and is not counted: a full rebuild re-signs every claim (about 4 per record) and rebuilds
the index's view of the store; an incremental round signs only the difference and its round claim (nothing when
nothing changed, so no commit and no index work).

**How it scales.** The change check costs one trail per step and per tree; the full walk ~26 per record (~16 with
the locator cache) plus files. On mh3c that is 87 requests against 2,037. The per-step trails are needed only because
marks and text edits are in no tree's trail; if the backend put them there or offered a "changed since" listing, the
check would fall to 1 + 2·T requests (7 for mh2, 9 for mh3c, about a second).

## Consequences

- One list of step words for the recorder and the backend; adopting it changes no claim already signed.
- The recorder's `based-on` and the demo's marks become the package's (they are the same IRIs and fields; the
  marks gain `replace: previous`, `cleared` and an optional `value`).
- A differing reproduction becomes a signed claim under its own predicate once say signs it.
- `ask producer` tells ingested records from a person's by the tier.
- An ingest costs about one request per step when nothing changed, and the full walk only for the steps with a
  new run (section 7.4). The local store grows by the retiring claims and one round claim per round that signed
  something; a full rebuild on demand compacts it.
- The backend's own package gains `ingest-round` beside `located-at`'s two new fields.

## Open questions

1. *Settled 2026-12-16: its own template, `pmx/differs` (section 3), agreed by kton-review and the backend lane.*
   **The signed `differs`:** its own template (proposed, section 3) or `reproduces` with `result: differs` (the
   backend lane's proposal, which needs kton's SPEC §9 to say what a `reproduces` claim with a result means)?
   And the follow-up changing SPEC §8.2 (section 4).
2. **The backend adopting the package**, and the foton record form it writes (ADR-036 section 8.2 point 2: form
   (a), the person's call, or form (b), the tool's).
3. *Settled 2026-12-16: `steps@1`, agreed by the ktonpkg lane.* **The package's name**, `steps@1`, for kton-cockpit
   and cockpit-verticleformat to agree.
4. **Marks and texts in the tree's trail:** they are only in each step's own trail today (backend lane, 16.12.), so
   the change check reads one trail per step. A tree-level source for them would cut it to a few requests per tree.
5. **The overlap of the cut** (60 s proposed, section 7.3), and the per-link locator cache (the backend lane's).
