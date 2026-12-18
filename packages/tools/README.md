# tools@1

The words for tools (ADR-038 section 6): what a tool is, what it is used for, which steps of a test's ray are
normalisers and comparators, which tool package revision is installed, which tool identity qualifies for which
spectrum, objections to a qualification, and which spectra a composed spectrum is made of. A neutral package like
threads@1 and steps@1: templates and queries, no controls, no person, product or company in a predicate.

These are the sources; the sealed build is `packages/tools@1/`, sealed with the kton-cockpit package key
`f0e3240cff7089ab` as the other neutral packages are (see [`../README.md`](../README.md)).

## Predicates

Every predicate is under `https://kton.dev/v/tools/`, except `qualifies-as`, which keeps kton's convention term
`https://kton.dev/v/qualifies-as` (ADR-038 section 6), so claims signed with the template of the
qualified-environments example and claims signed with this one are one set. Its four required fields are that
template's, with the same names and types.

A **tool identity** is a content hash written bare (`sha256:…`, ADR-038 section 1): an image's manifest digest (its
config digest when built locally), a binary's sha256, a closure's content hash, an install manifest's hash, a
script's bytes' hash. Claims about a tool are about that hash. A remote service has none; its `tool` and `used-for`
claims are about an IRI, and it is never qualified (section 8).

No template has a `level` or a tolerance field. A tolerance is a fixed input of a comparator foton, and L0, L1 and L2
are a reader's names for how a ray ends: its last step claimed as a comparator L2, as a normaliser L1, neither L0
(ADR-038 section 3).

## Templates

| template | target, subject | predicate | fields (required first) | replace |
|---|---|---|---|---|
| `tool` | either: the tool identity | `https://kton.dev/v/tools/tool` | `name`; `version`, `type` (enum `image`, `local-image`, `binary`, `closure`, `locked-interpreter`, `installed-program`, `script`, `remote-service`), `description`, `normaliser` (ref: the tool-wide normaliser's potential id) | previous |
| `used-for` | either: a tool identity or a package id | `https://kton.dev/v/tools/used-for` | `purpose`, `rationale`; `not-for` | previous |
| `normaliser` | foton: the step's potential id | `https://kton.dev/v/tools/normaliser` | `description`, `rationale`, `scope` (enum `tool-wide`, `test`); `removes`, `spectrum` (ref: its own spectrum) | previous |
| `comparator` | foton: the step's potential id | `https://kton.dev/v/tools/comparator` | `description`, `rationale`, `verdicts` (a JSON array of the verdicts it prints); `decides`, `for`, `spectrum` (ref: its own spectrum) | previous |
| `installed` | either: the package revision | `https://kton.dev/v/tools/installed` | all optional: `class` (ref: the spectrum id), `identity` (ref: the tool identity), `programs` (a JSON array of program names), `state` (enum `installed`, `removed`; absent is installed), `replaces` (ref: the core's reserved field); `package`, `seal`, `head`, `ray` (refs), `name`, `label` | previous |
| `qualifies-as` | either: the tool identity | `https://kton.dev/v/qualifies-as` | `spectrum`, `check`, `value` (strings, as the qualified-environments example signs them), `verdict` (enum `qualified`, `withdrawn`); `class` (ref), `revision` (ref: the tool package revision) | previous |
| `objects-to` | claim: a `qualifies-as` | `https://kton.dev/v/tools/objects-to` | `why`; `evidence` (ref) | none: objections stand side by side |
| `composed-of` | either: a composed spectrum's id | `https://kton.dev/v/tools/composed-of` | `parts` (a JSON array of the parts' spectrum ids, sorted); `revision` (ref: its package revision) | previous |

- **`tool`**: `normaliser` names the tool-wide normaliser (ADR-038 section 4), which runs in every member ray after
  the tool's run and in say's reproductions of a run of the tool; that potential has its own `normaliser` claim with
  `scope` `tool-wide`.
- **`normaliser`, `comparator`**: a step is a normaliser or a comparator because such a claim says so about the
  step's potential id (`protocol.kind` stays a free string). `description` says what the step does, `rationale`
  why it may erase or tolerate what it does. Each is qualified at L0 by its own `spectrum`, with counter-cases.
- **`qualifies-as`**: `verdict` is `qualified` or `withdrawn`, nothing else (kton-review on #65: a reader counts a
  qualification only when its verdict is `qualified`; ADR-038 section 6 names `withdrawn` for taking it back). The
  qualified-environments example signs a hash as its verdict with its own template of the same predicate: such a
  claim reads as a row of `qualification` with `qualified` false and never makes a tool `trusted` or `untrusted`.
  The rest of the claim: `spectrum` is the spectrum id (the class); `check` the `spectrum-check` foton (ADR-038
  section 5), whose inputs are the spectrum file and **every foton of each candidate ray** by id, and whose output
  is the report by test, `{test, reference, candidate, ray, ending, step, part}`, `ray` being the candidate's
  fotons in order; `verdict` `qualified`, the only verdict a reader counts; `value` the qualification in words. A reader
  re-checks from the report: the pairs by hash, each candidate ray connected to the identity, each comparator's
  reference input the reference's (section 3, rules 9 and 10). A qualifier withdraws by replacing their own claim
  with `verdict` `withdrawn`; anyone else objects with `objects-to`; the reader's tiers decide.
- **`installed`**: `cockpit install` already signs a claim from the allowed template named `installed` for every
  package it installs, with `package`, `seal`, `head`, `ray`, `name` and `label` (SPEC §8.7). tools@1's `installed`
  takes those six as optional fields, so installing any package still signs where tools@1 is allowed. For a tool
  package `tool install` (build step B3) adds `class`, `identity` and `programs`, which ADR-038 section 6 lists as
  required: they are optional in the template because a plain package has none, and B3 refuses a tool install
  without them. `state` is `removed` on uninstall, `replaces` names the claim of the revision it takes over from.
- **`composed-of`**: only a pointer. Every implication it supports (a qualification for the composed spectrum
  implies one for each part whose members are all members of it, by `(output, model)`) is checked on the files, so
  whose claim it is does not matter (ADR-038 section 7).

## Queries

| query | binds | columns |
|---|---|---|
| `tool-of-run` | `RUN` (an IRI, optional), `TIER` (optional) | run, class, envRef, tool, state (`trusted`, `untrusted`, `check-unread`, `check-missing`, `not-qualified`), objected, name, version, type, description, normaliser, t, by, tier, when: a run's tool by ADR-038 section 2's rule and its standing `tool` claims, one row per claim (below) |
| `qualification` | `CLAIM`, `TOOL` (IRIs, optional) | q, tool, spectrum, check, verdict, value, class, revision, standing, withdrawn, qualified, checkReads, checkRun, report, rayStep, s, by, tier, when, o, why, evidence, oBy, oTier: every `qualifies-as`, newest first, with its check foton, whether that foton read the named spectrum (`checkReads`; `qualified` is the verdict `qualified` and `checkReads`), the check's outputs (the report), the fotons the check read (each candidate ray's) and each objection |
| `class` | `CLASS` (an IRI, optional), `TIER` (optional) | class, revision, identity, programs, state, replaces, parts, i, s, by, tier, when: every standing `installed` claim of a class, and its parts when a `composed-of` says it is composed |
| `steps-described` | `STEP` (an IRI, optional) | step, kind (`normaliser`, `comparator`), description, rationale, scope, removes, verdicts, decides, for, spectrum, s, by, tier, when, c: every standing `normaliser` and `comparator` claim |
| `parts` | `SPECTRUM` (an IRI, optional) | composed, relation (`composed-of`, `part-of`), parts, revision, c, s, by, tier, when: every standing `composed-of`; with `SPECTRUM` bound, its parts and the composed spectra whose parts name it |

A claim is standing when no later claim of its signer replaces it.

A string field whose value is a whole `sha256:…` (`qualifies-as`'s `spectrum`, `check`, the example's `verdict`) is projected
as the hash's IRI, `https://kton.dev/o/<hex>`, as a ref is; the queries compare such values by their hex digits.

**`tool-of-run`.** `class` is the record's `descriptor.environment`, `envRef` its `descriptor.envRef` as recorded, and
`tool` the identity that envRef pins: the IRI of the digest of `oci://<image>@sha256:<digest>` or of a bare
`sha256:…`, empty when it pins none (`host:<name>`). `state` is `trusted` when a standing `qualifies-as` about the
tool with `verdict` `qualified`, for the run's class (any spectrum when the run has none) objected to by no key of
`TIER` and whose `check` names a foton in view (the spectrum-check foton, as `qualification`'s `checkRun`) that read
the spectrum the claim names (the spectrum id among the foton's inputs), is signed by a key of `TIER` (any tier when
unbound); `untrusted` when such a qualification is signed only by other keys; `check-unread` when a qualification
would count but its check foton, in view, did not read the spectrum it names; `check-missing` when its `check` names
no foton in view; `not-qualified` otherwise. `objected` is true when a key of `TIER` objected to a qualification of
the tool for that class.

## Later steps

What the index does not expose yet, and the build step that brings it (ADR-038 section 11):

- **`tool-of-run`, the second branch of the rule.** A run with no `descriptor.envRef` takes its tool from the
  trusted producer's `kton-env/v1` statement (foton v1 with a declared class, one per producer). The index projects
  no statement material, so such a run is no row of `tool-of-run` yet. This includes every v1 run that declares a
  class (`--environment` with `--env-ref`): its envRef travels in that statement, not in `descriptor.envRef`, so
  today `tool-of-run` finds the tool of runs that declare no class, and the match of a qualification's spectrum to
  the run's class waits for the same step. It needs the statements in the index, one
  tool per verified producer (B7, with kton-web's build-union carrying `kton-env/v1`).
- **`qualification`, the steps' claims and the report's rows.** The report (test, reference, candidate, ray, ending,
  step, part) is a file, the check foton's output: the query returns its hash and the fotons the check read, not its
  rows. Joining each row's `step` to its `normaliser` or `comparator` claim needs the report read by `tool qualify`
  (B5) or the viewer; `steps-described` lists the claims meanwhile.
- **`class`, the package.** The package a revision belongs to and the spectrum part it defines are ktonpkg's, not
  claims in the index; `class` returns the revision. They follow with `tool install` (B3).
- **`parts`, transitively.** `parts` is a JSON string, so the query walks one level. The walk over parts of parts,
  with a visited set, and the implication rule are a reader function (B11).
