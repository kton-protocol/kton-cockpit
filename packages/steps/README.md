# steps@1

The words a recorder and a repository backend use for steps, in one package both adopt (ADR-037, accepted): how a
step came about (`based-on`, `parent-step`), what it is (`describes`, `rationale`), how it reproduced (`reproduces`,
`differs`), who checked it (`reviews`) and the marks a person puts on it (`final-model`, `base-model`, `key-step`,
`reference-model`, `full-model`). The list is proposed pending the backend lane's own list.

These are the sources; the sealed build is `packages/steps@1/`, sealed with the kton-cockpit package key
`f0e3240cff7089ab` as the other neutral packages are (see [`../README.md`](../README.md)).

## The IRIs are kept, not renamed

steps does not put its predicates under `https://kton.dev/v/steps/`. Claims under these words are already
signed: the recorder's and the backend's under `https://kton.dev/v/pmx/`, an existing package-style namespace, the
core skeleton's under `dct:description`, `ep-plan:hasRationale` and kton's own `https://kton.dev/v/reproduces`.
Keeping each IRI exactly keeps old and new claims one set, so adopting the package is a change of where the
template comes from, not a translation. The new words (`reference-model`, `full-model`, `differs`, `reviews`) sit beside
their siblings under `pmx/`: `https://kton.dev/v/` itself is kton's own namespace, which takes no application
terms. An IRI is a name: `pmx/` claims no domain.

`describes`, `rationale` and `reproduces` are byte for byte the core skeleton's (`cockpit init`,
`cockpit/cli/skeleton/templates/`), and `based-on` is the recorder's (`recorder/recordermod/templates/`). In a
repository that holds the skeleton's own copy, the package's template with the same predicate is not offered
(one predicate, one template, SPEC §9.11) and `doctor` names it; the claims read the same either way.

## Templates

| template | target | predicate | fields (required first) | says |
|---|---|---|---|---|
| `based-on` | either | `https://kton.dev/v/pmx/based-on` | `based-on` (ref); `why` | the step builds on what `based-on` names |
| `parent-step` | either | `https://kton.dev/v/pmx/parent-step` | `parent-step` (ref); `why` | the step branches from its parent step |
| `final-model` | foton | `https://kton.dev/v/pmx/final-model` | `value`, `why`, `cleared` (enum `true`, `false`), all optional | a mark: the final model |
| `base-model` | foton | `https://kton.dev/v/pmx/base-model` | as `final-model` | a mark: the base model |
| `key-step` | foton | `https://kton.dev/v/pmx/key-step` | as `final-model` | a mark: a key step |
| `reference-model` | foton | `https://kton.dev/v/pmx/reference-model` | as `final-model` | a mark: the reference model (new) |
| `full-model` | foton | `https://kton.dev/v/pmx/full-model` | as `final-model` | a mark: the full model (new) |
| `describes` | either | `http://purl.org/dc/terms/description` | `value` | what was done (SPEC §8.6) |
| `rationale` | either | `https://w3id.org/ep-plan#hasRationale` | `value` | why this way (SPEC §8.6) |
| `reproduces` | foton | `https://kton.dev/v/reproduces` | `level` (L0, L1, L2), `reproducedBy` (ref); `normalizer` (ref) | the subject's output reproduced (SPEC §8.2) |
| `differs` | foton | `https://kton.dev/v/pmx/differs` | `reproducedBy` (ref), `differs` (a JSON array of the paths whose bytes differ); `firstDiffering` (ref: the first step of a chain whose outputs differ), `normalizer` (ref) | the subject did not reproduce in the run `reproducedBy`, compared under `normalizer` when one was offered (new) |
| `reviews` | foton | `https://kton.dev/v/pmx/reviews` | `value`; `why` | the signer reviewed the step and says what they found in `value` (revision 2) |

`reviews` is not a mark: each review stands beside the earlier ones, as a description does. threads@1 also has a
template named `reviews` (`https://kton.dev/v/threads/reviews`, a review on a thread): where both packages are
allowed, neither is offered under the plain name (`say reviews` refuses `template.collision`, SPEC §9.11) and each
is offered as `steps/reviews` and `threads/reviews`.

The marks are `replace: previous`: a newer mark by the same signer on the same step replaces the earlier one, and
one with `cleared` `true` ends it. `not-followed` is in no package (ADR-037).

`reproduces` and `differs` are signed by `say` from its own comparison, never with values a caller supplies
(SPEC §8.2): where this package is installed and allowed, a reproduction whose outputs do not match is signed as
`differs` (ADR-037 section 4).

## Queries

| query | binds | columns |
|---|---|---|
| `marks` | `STEP` (an IRI, optional) | step, mark (the template name), value, why, signer (IRI), by (label), tier, when, c (the claim): every standing mark that is not cleared, one row per claim |
| `edges` | `STEP` (an IRI, optional) | step, kind (`based-on` or `parent-step`), on (what it names), why, signer, by, tier, when, c: every standing edge, one row per claim |

A claim is standing when no later claim of its signer replaces it. Which of several marks or edges counts is the
reader's call.
