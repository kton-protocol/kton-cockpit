---
title: "Tool packages: a tool is a content hash, a test is a ray whose end is compared by bytes, the words are tools@1"
type: "decision"
project: "kton-cockpit"
date: 2026-12-18
status: "accepted"
tags: [architecture, module, package, tool, environment, qualification, spectrum, vocabulary]
---

# ADR-038: Tool packages

## Status

Accepted by MH 2026-12-18, with the go to build in the order of section 11. Amends ADR-015 section 2 (installation
claims) and section 4 (qualification, tolerances, `level`); ADR-015 sections 1, 3 and 5 stand. Builds on ADR-010
rule 4 (the reuse gate), ADR-028 (the host executor) and ADR-035/ADR-037 (neutral packages). The kernel view in
sections 2, 3 and 7 is kton's, checked against kton `main` `2e5f1c8` and plankton v0.5.7.

MH's decision that starts it (18.12.): no tolerances in the kernel or in ktonpkg. A tolerance is part of the ray, the
comparator is a foton, and the last foton of the ray must be byte-identical. A normaliser is described as such by a
nekton claim. A tool is not necessarily a container. MH's answers on the plan: levels are only a reading of how a
ray ends (Q1); a member's ray id is written into the member's `model` (Q2); the config-digest pin returns for tool
packages only (Q3); remote services are described, never qualified (Q4); two places for normalisers (Q5); the per-test
result is a check foton (Q6); the rewording of kton §9 and kton §10 comes after the beta (Q7); the package is `tools@1`, owned by
kton-cockpit (Q8); no member opts out of the tool-wide normaliser (Q9); a composed spectrum's id is the ordinary id
of the flattened file, with its parts said by a `composed-of` claim (Q10); a part's member is named
`<defining spectrum>#<member>` (Q11).

## Context

- **ADR-015 section 4 cannot be built as written.** It put L2 tolerances into the spectrum's normaliser and an `L1`/`L2`
  `level` into `qualifies-as`. plankton's spectrum check compares each member by hash and has no tolerance, and
  ktonpkg's `tool.json` has none either. A member whose output varies within a tolerance can never be fulfilled.
- **The example already qualifies without tolerances.** qualified-environments ends each test in a step whose output
  is compared by bytes: a normaliser that drops a per-run line, a comparator whose output is its verdict. All three
  members are fulfilled by plankton's check as it is.
- **ADR-015 makes `qualifies-as`, the installation claims, `runs-on` and `located-at` built-in templates.**
  PRINCIPLES 4 rules out built-in vocabulary, and ADR-037 section 6 moved `runs-on` and `located-at` to the
  repository backend's own package.
- **ktonpkg pins only container images by manifest digest.** A binary, a nix closure, an image built locally (no
  manifest digest before a push) or an installed program on a host cannot be a tool package today.
- **Which tool made a run was read inconsistently.** Records put an environment file's hash, a spectrum id or an image
  digest into `descriptor.environment`, and readers guessed which.

## Decision

### 1 A tool, and its identity

A **tool** is anything a run is made with that can be named by a content hash. That hash is the **tool identity**,
and every claim about the tool is about it, bare (`sha256:…`).

| type | identity |
|---|---|
| container image, pushed | manifest digest |
| container image, built locally | config digest (a manifest digest exists only after a push) |
| static binary | its sha256, one per os/arch |
| nix closure | the closure's content hash (a store path is input-addressed, not content-addressed) |
| interpreter with a lock | as far as the lock pins bytes; materialised into an image or closure, it is that type |
| program installed on a host | the hash of an install manifest listing each file; the bytes need not be published, a licence is hidden configuration (ADR-015 section 3) |
| script in the repository | its bytes' hash; as a normaliser or comparator it is a fixed input of a foton |
| remote service | none: an endpoint and a version are words (section 8) |

A program the cockpit **links** (the kernels) is not a tool. A program it **invokes** is.

### 2 Run → tool (kton's rule)

From the record alone:

- the **class** is `protocol.descriptor.environment`, if present (a spectrum id, kton SPEC §6.5);
- the **tool** is `protocol.descriptor.envRef` if present, else the trusted producer's `kton-env/v1` statement (foton
  v1 with a declared class; one statement per producer), else no tool is recorded.

The field decides, not the value: a spectrum id and an image digest look alike. A run in a class can have one tool per
producer, so a reader draws run → tool per verified producer. A qualified run names both, `--environment <spectrum id>
--env-ref <identity>`. A tool's prose description moves out of the class slot into a `tools@1 tool` claim about
the identity.

**Why:** one rule, read by the kernels, the cockpit and the viewer alike, and it needs nothing new from the kernel.

### 3 A test is a ray, and its end is compared by bytes

1. A spectrum member is a **ray**: the test's run in the tool; then the tool-wide normaliser, if the tool has one
   (section 4); then optionally the member's own normaliser; then optionally a **comparator** with holes *reference*
   and *candidate*. Each step is a foton in a pinned environment.
2. The member's output is the **last foton's output**, compared byte for byte. plankton's `spectrum.Check` stays as it
   is.
3. A **tolerance is a fixed input of the comparator foton** (its script and tolerance file are code), so it is in
   that foton's action key. A comparator prints only its verdict and exits 0 for every verdict.
4. Normalisers and comparators are tools qualified at L0 with **counter-cases**: a normaliser keeps a changed number
   different, a comparator says `outside` for a fixture beyond the tolerance. Without them a comparator that always
   says `within` would qualify everything. Their spectra are L0 only, so the recursion ends.
5. A step is a normaliser or comparator **because a `tools@1` claim says so**, about the step's potential id.
   `protocol.kind` stays a free string the kernel never reads.
6. **No tolerance and no level is stored** in a spectrum, a tool package or a `tools@1` claim. L0, L1 and L2 are a
   reader's names for how a ray ends: last step claimed as comparator L2, as normaliser L1, neither L0. Whose claim
   counts is the reader's trust. (`reproduces` keeps kton §9's `level` until the rewording of section 10.)
7. ktonpkg writes the member's **ray id into its `model`** (Q2). `model` is opaque to the check but part of the
   spectrum's canonical form, so a new tolerance, normaliser or comparator is a new class id.
8. The spectrum-wide `normalizer` is **deprecated, not removed**: readers keep accepting it, writers stop writing it.
9. **A candidate's comparator compares against the reference.** The candidate's comparator foton MUST have, as its
   *reference* input, the bytes the reference ray gave its own comparator (the package's fixed reference output), by
   hash. Otherwise a comparator fed the candidate twice prints the reference's verdict for any candidate: a
   candidate `9.9999` against itself says `within 0.02`, just as the reference `3.1400` against itself does.
10. **A candidate ray is connected.** Its first step is a run whose `envRef` is the identity *I* being qualified, and
    each later step reads the previous step's output as its hole. Otherwise a normaliser or comparator foton fed
    any bytes could end in the reference's output.
11. `tool qualify` refuses a candidate that breaks 9 or 10, and a reader re-checking a qualification checks both
    (section 5).

**Why:** the kernel needs nothing new, a result is re-checkable by comparing two hashes, and what a tolerance or a
normaliser forgives is a signed, qualified step instead of a number inside a check.

### 4 Two places for normalisers (MH, Q5 and Q9)

- **Tool-wide**: one normaliser for the tool's output (a run header, timestamps, a host name). Source: the top-level
  `normalizer` of `tool.json`. ktonpkg inserts it as a step of **every** member ray, so it is in each ray id and in
  the class id, and the `tools@1 tool` claim names it. It also applies to say's own reproductions of a run of that
  tool: say finds the record's tool by section 2, the trusted `tool` claim about it, its normaliser and that
  normaliser's L0 qualification (kton §9's consumer obligation), compares the normalised outputs by bytes and says
  `reproduces` at L1 naming that normaliser. If the reproduction ran in an identity whose trusted claim names another
  normaliser or none, say compares at L0 and says why. Without a trusted claim, `reproduction.normalizer` applies.
- **Test-specific**: inside one member's ray, after the tool-wide one. It applies to that member only, never to say.
- Order: run → tool-wide → test-specific → comparator. **No member opts out** of the tool-wide normaliser (Q9). A test
  of the raw output (that a header is written) is a counter-case in the tool-wide normaliser's own spectrum.

**Why:** the tool-wide normaliser defines what the tool's output is; a test and its comparator are written against
that. An opt-out would give one tool two meanings of "its output".

### 5 The per-test result is a check foton

`tool qualify` records the spectrum check as a foton of kind `spectrum-check`. Its inputs are the spectrum file and
**every foton of each candidate ray** (by id), not only the last outputs, so the hash the qualifier signs covers each
chain. Its output is a JSON report ordered by test: `{test, reference, candidate, ray, ending (run | normaliser |
comparator), step, part}`, each of `reference` and `candidate` a last foton and its output hash, `ray` the
candidate's fotons in order, `part` the spectrum id that defines the member or `own` (section 7). `qualifies-as`
names it in `check`. A reader re-checks from the report alone: the pairs by hash, each candidate ray connected to *I*
(section 3, rule 10), and each comparator's reference input (rule 9).

**Why:** one hash the qualifier signs against; the pairs are a record's output that anyone can re-check, not the
signer's prose. Rejected: one claim per test (n claims, collected and ordered by a query) and a JSON list inside the
claim (prose). No list field type is needed in nekton.

### 6 `tools@1`: the words

A neutral package like those of ADR-035 and ADR-037: sources in `packages/tools/`, a sealed build in
`packages/tools@1/` with kton-cockpit's package key, templates and queries, no controls, predicates under
`https://kton.dev/v/tools/`, except `qualifies-as`, which keeps kton's `https://kton.dev/v/qualifies-as`.

| template | about | fields (required first) |
|---|---|---|
| `tool` | the tool identity | `name`; `version`, `type` (section 1's rows), `description`, `normaliser` (ref: the tool-wide normaliser's potential) |
| `used-for` | a tool identity or a package | `purpose`, `rationale`; `not-for` |
| `normaliser` | a potential | `description`, `rationale`, `scope` (`tool-wide`, `test`); `removes`, `spectrum` |
| `comparator` | a potential | `description`, `rationale`, `verdicts`; `decides`, `for`, `spectrum` |
| `installed` | a package revision | `class`, `identity`, `programs`; `state` (`installed`, `removed`), `replaces` |
| `qualifies-as` | a tool identity | `spectrum`, `check`, `verdict`, `value`; `class`, `revision` |
| `objects-to` | a `qualifies-as` claim | `why`; `evidence` |
| `composed-of` | a composed spectrum's id | `parts` (sorted spectrum ids); `revision` |

A qualifier withdraws by replacing their own claim (`verdict: withdrawn`); anyone else objects with `objects-to`; the
reader's tiers decide. **`verdict` is `qualified` or `withdrawn`, and `qualified` is the only verdict a reader counts**
(an enum in the template): no hash or other word passes, whatever template signed the claim, and a reader counts a
`qualified` claim only when its `check` names a foton it holds. Decided by kton-cockpit on 18.12. to match kton-web's
reader and kton-review on #65; it goes to MH with B1's merge. Queries: `tool-of-run`, `qualification`, `class`, `steps-described`, `parts`. No template has a
`level` or a tolerance field.

**Why:** PRINCIPLES 4. The words reach a repository by installing a package, the same in every repository, and a
viewer labels steps from the same claims.

### 7 Composed spectra

A **composed spectrum** is its parts (other spectra, by id) plus its own members, as a set union. An extension (base R
plus a library's tests) is the case with one part.

- **The file is flattened** (Q10): an ordinary spectrum holding every member, the parts' and its own. Its id is the
  ordinary id of that file, `sha256` of its canonical form, as for every spectrum. The parts are not in the file; a
  `tools@1 composed-of` claim about the id names them. Rejected: base + delta, because every kernel reader would check
  only the delta and report a qualification with the base never run.
- **A member's identity across spectra is `(output, model)`**, never its name (names are local to a spectrum).
- **Order**: parts in the order of their ids, each part's members in its order, a recurring member dropped, then own
  members in source order. The same parts and own members always give the same id.
- **Names**: own members keep theirs; a part's member is `<defining spectrum's name>#<member>`, the defining spectrum
  being the one where it is an own member, so prefixes never stack. Names are unique in a file. Decided by MH
  (18.12., Q11): a part's member is named `<defining spectrum>#<member>`; kton confirmed the separator.
- **Conflicts, refused at build**: the same ray with a different output in two parts; an own member with a part
  member's ray; tool-wide normalisers that are not the same potential (or all absent); a part that sets the deprecated
  `normalizer`. A shared member (same ray, same output) counts once.
- **Cycles**: a file cannot contain its own hash. ktonpkg refuses a cycle of `parts` among sources. A reader walking
  `composed-of` claims keeps a visited set; a cyclic claim gains nothing, because each implication is checked on files.
- **Implication**: a trusted `qualifies-as` for identity *I* and spectrum *C* implies one for *I* and every *P* whose
  members are all members of *C* by `(output, model)`. The reader fetches both files, checks their hashes and the
  subset, and fails closed when a file cannot be fetched. No claim is said for the implied one. An objection to or a
  withdrawal of the *C* qualification removes the implied ones.
- **Reuse**: qualification rays name the tool with `--env-ref` and no class, so the same ray in the same identity has
  the same action key and an earlier foton is the candidate. The composed check is a new foton that runs nothing. In
  a new identity every ray runs, the base's included.

**Why:** the kernel check stays complete on one file, and composition needs no kernel field (kton agrees).

### 8 Remote tools are described, never qualified

A remote service or remote model has no content hash. It gets `tool` and `used-for` claims, and its runs are
conditional (`network`, `llm`, kton SPEC §6.2). kton §10 forbids a fulfilment resting on a conditional foton, so it is
never qualified. A model run locally, with its weights as an input by hash and deterministic decoding, is not
conditional and can qualify through comparator rays.

### 9 What ADR-015's steps become

| ADR-015 | now |
|---|---|
| T1 module door, `tool` skeleton | stays as built |
| section 2 installation, replacement, uninstall claims | `tools@1 installed` with `state` and `replaces`; `tool install` refuses without `tools@1` admitted; `Locate` checks the bytes for pins that are not images |
| T2 `tool.Binding`, class from the program | stays; `envRef` is the identity of section 1, not only an image |
| T3 hidden configuration | stays |
| T4 `tool qualify` | realises each member's ray through the executor (each step a foton in its pinned environment, rays with `--env-ref`), refuses a candidate ray that is not connected to the identity or whose comparator does not compare against the reference (section 3, rules 9 and 10), runs `SpectrumCheck` as is, records the check foton over every candidate ray's fotons, and if fulfilled says `tools@1 qualifies-as` with `--as <person>`. No tolerances, no `level`, no spectrum-wide normaliser. A failure says nothing and the report lists it |
| T5 reuse gate | stays, reading `qualifies-as`, `objects-to` and the implication of section 7 through `tools@1` |
| `runs-on`, `located-at` | the repository backend's package (ADR-037 section 6) |
| T6 the reference qualification | the example's cockpit variant (B10) |

No new verb and no new operator command beyond ADR-015's. Every claim of this ADR is a plain `say`.

### 10 Asks

**kton: nothing required.** Deferred, after the beta and through kton-review: kton's rewording of kton §9 and kton §10.
Levels become a reader's name for how a ray ends; L2 is a comparator foton; `Spectrum.normalizer` is deprecated; the
SpectrumId is defined as `sha256(canon(spectrum))`; a member's `model` may name its ray and so identify it across
spectra. It changes no record and no id. Separately, kton takes to kton-review the fix that `Check` refuses a spectrum
with two members of one name.

**ktonpkg:**

- **P1** `tool.json` members name their ray steps (normaliser, comparator: file, holes, fixed inputs, image, command).
  The top-level `normalizer` stays as the tool-wide normaliser, inserted into every member ray and no longer written
  into the spectrum.
- **P2** pins beyond `oci://`: config digest, binary, closure, install manifest, each with a `ToolProblems` rule and
  its locators.
- **P3** `MemberInvocation` renders each ray step, with the comparator's *reference* hole bound to the reference
  ray's comparator input. The chain check (section 3, rules 9 and 10) is not optional: ktonpkg offers it as the
  reader's re-check of a qualification, the same check `tool qualify` makes before it says anything.
- **P4** `ToolProblems` refuses a normaliser or comparator step without a counter-case in its own spectrum.
- **P5** the spectrum stored in canonical bytes, so the file's hash is the class id; the member's ray id in `model`.
- **P6** composed spectra: `tool.json` `parts` (`{package, at, head}`, also recorded as `requires`), flattened by
  section 7's rules, conflicts and cycles refused, a part's member rendered from the part's revision, and
  `ToolProblems` checking each part's members are in the flattened file by `(output, model)`.

### 11 Build order

| step | content | needs |
|---|---|---|
| B0 | this ADR | MH |
| B1 | `tools@1` sources and sealed build | B0 |
| B2 | two bugs: `packages workflow list/show` sees `<publisher>/<tool>`; say's level comes only from its reproduction, never from a claim field named `level` | — |
| B3 | `tool install` says `installed`; `tool uninstall`; `replaces` | B1 |
| B4 | T2: `tool.Binding`, class from `argv[0]` | B3 |
| B5 | T4 for members whose ray is one run: check foton, `qualifies-as --as` | B4 |
| B6 | ray members: normaliser and comparator steps, counter-cases | B5, P1, P3, P4 |
| B7 | queries `tool-of-run`, `qualification`; T5 reuse gate with objections | B5 |
| B8 | SPEC §8.2: say's tool-wide normaliser from the trusted `tool` claim | B1, P1 |
| B9 | pins that are not images: a binary on the host executor, then config digest or closure | P2 |
| B10 | the example's cockpit variant; the viewer | B6, B7 |
| B11 | `composed-of`; the implication rule as a reader function | B1, B7 |
| B12 | composed tool packages in ktonpkg | P6 |
| B13 | `tool qualify` over a composed spectrum: reuse in the same identity, every ray in a new one | B5, B6, B12 |
| B14 | the viewer: a qualification for base + parts, implied ones labelled | B10, B11 |

Each step lands with its tests and its SPEC statements; the SPEC changes with the step that builds a rule, not
with this ADR.

## Consequences

- Qualification needs nothing from the kernel, and its result is two hashes per test that anyone can compare.
- A tolerance, normaliser or comparator change is a new ray id and so a new class; the class id sees everything that
  decides a member's result.
- Licensed programs, binaries and nix closures can be tools, once ktonpkg's P2 lands.
- The vocabulary leaves the core: `qualifies-as` and the installation claims are `tools@1`, and the core has no tool
  words of its own.
- SPEC §8.2's "the normaliser comes with the environment" (from the spectrum) is replaced in B8 by the trusted `tool`
  claim's tool-wide normaliser. Until then it stands.
- Records that put an environment file's hash into `descriptor.environment` have a class and no tool under section 2;
  they stay valid, but a viewer shows no tool for them.
