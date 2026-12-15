---
title: "One neutral package for step words; a repository backend's rebuilt records are signed by a per-machine ingest key"
type: "decision"
project: "kton-cockpit"
date: 2026-12-15
status: "proposed"
tags: [architecture, packages, steps, recorder, improve, ingest, trust]
---

# ADR-037: One neutral package for step words; ingest signed by a per-machine key

## Status

Proposed 2026-12-15. Carries out MH's decisions of 15.12. (kton-coordination 7188ddb0): the switch to the improve
backend's own nekton later must be a change of source, not a translation; so the words the recorder and the
backend use for steps live in one package both adopt. The list of words is the backend lane's proposal
(cockpit-improve-backend, 15.12.), taken here with the changes section 3 names; kton-cockpit and
cockpit-verticleformat agree which package holds it, kton-review reviews. This ADR names `steps@1` as kton-cockpit's
proposal for where it lives. The sources are in `packages/steps/`; they are sealed once this ADR is accepted.
Builds on ADR-035 (neutral packages), ADR-036 (improve as one source; its open question on the foton record form).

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
  `cleared: true` ends it. The kernel has no boolean, so `cleared` is an enum `true`/`false`. The ingest, a
  cache rebuilt from scratch, never writes `cleared` (section 7).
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

### 7 Ingest: derived from the backend, signed by a per-machine key in tier `ingest`

The improve backend's ingest derives `located-at`, `based-on`, `parent-step` and the marks from the backend;
publish, the shim and reproduce on that backend stop writing them, so the local kton there is a pure cache (the
backend lane builds this).

- **Who signs.** Until improve signs its own records, what a machine rebuilt from the backend is signed by that
  machine's own **ingest key**. Its private key lives in the machine's untracked local folder,
  `.kton/local/ingest/<host>.key`; its `.pub` is listed in a trust tier of its own named `ingest`
  (`.kton/keys/ingest/`, the committed public-key layout). An ingested claim's `by` is the ingest key's identity
  (tier `ingest`, one per machine), never the person's: the person may appear only as a field the backend reports
  (who set a mark, who ran a step), never as the signer. `ask producer` then names the ingest key.
- **Reproductions are measured, not copied.** The ingest does not sign `reproduces` or `differs` from the
  backend's own run result or the hashes it recorded: that would be a level the cockpit did not measure, which
  say refuses (SPEC §8.2). The ingest gets the level, or the differing files, through say's own comparison on bytes
  it fetched from the backend (the same rule say follows for anyone); where it cannot fetch them, it signs neither.
- **Rebuilt, not edited.** The store is append-only, so the ingest does not end what improve removed by signing
  more: each ingest rebuilds the cache from scratch, and a mark removed in improve disappears because the rebuilt
  cache no longer has it. `cleared` is for git and for the backend's own nekton later, never written by the ingest.
- **Ingested claims never travel.** Claims in tier `ingest` are this machine's cache: they are not pushed, not
  published, and not unioned into a federation. Another machine rebuilds its own.
- Later the backend's per-user keys replace the ingest tier: a change of source, not a migration.
- The local store is a rebuildable cache. Claim ids change with the signer (nekton `claim.ClaimID` hashes the
  statement including `by`); foton ids do not (plankton `foton.FotonID`). At the switch the cache is dropped and
  rebuilt, not migrated: the fotons come back with the same ids, the claims under the new signers.

## Consequences

- One list of step words for the recorder and the backend; adopting it changes no claim already signed.
- The recorder's `based-on` and the demo's marks become the package's (they are the same IRIs and fields; the
  marks gain `replace: previous`, `cleared` and an optional `value`).
- A differing reproduction becomes a signed claim under its own predicate once say signs it.
- `ask producer` tells ingested records from a person's by the tier.

## Open questions

1. **The signed `differs`:** its own template (proposed, section 3) or `reproduces` with `result: differs` (the
   backend lane's proposal, which needs kton's SPEC §9 to say what a `reproduces` claim with a result means)?
   And the follow-up changing SPEC §8.2 (section 4).
2. **The backend adopting the package**, and the foton record form it writes (ADR-036 section 8.2 point 2: form
   (a), the person's call, or form (b), the tool's).
3. **The package's name**, `steps@1`, for kton-cockpit and cockpit-verticleformat to agree.
