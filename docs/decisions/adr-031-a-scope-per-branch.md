---
title: "A scope per branch: claims that name no scope go into the current branch's scope, when configured"
type: "decision"
project: "kton-cockpit"
date: 2026-12-14
status: "accepted"
tags: [architecture, scopes, say, git, backend]
---

# ADR-031: A scope per branch

## Status

Accepted 2026-12-14 (MH), as drafted, with ui-design's answers to the open questions (below); proposed
2026-12-14. Asked by ui-design (14.12., for the recorder's git test T17, MH's model):
"each branch has its own nekton subscope; users never name scopes. `cockpit say` (and every verb that writes
claims) without `--scope` writes into the current branch's scope, resolved from the checked-out branch at run
time … Not a committed config value … On main: main's own scope. Detached head or no branch: refuse and name
`--scope`. Explicit `--scope` always wins." Related: P4 analysis (14.12.) found that a branch merged into main
conflicts under git when both appended lines to the same `*.nekton.jsonl` (the unscoped file, or one scope's);
MH decided the same day that merging to main stays a git step (no promote verb).

Item 2 kept as drafted (MH 15.12.): a second signing key in one checkout joins the checkout key's branch scope;
its claims carry the other-writer warning.

Brought in line with MH's branch model (15.12., kton-coordination `MODEL-branches-scopes-main.md`): a branch's
scope stays on its branch and is read from main through a source naming the branch; a branch's nekton never
travels into main; main's own scopes are written on main. What keeps nekton out of a git merge is open (MH's D1).

## Context

A claim that names no scope is signed unscoped and stored in `objects/unscoped.nekton.jsonl` (ADR-018 item 1);
a scoped claim goes to `objects/scope/<seed hex>.nekton.jsonl`. A scope's id is its seed's hash, and the seed
carries `by` (the signer's keyid) and `when`, so two writers seeding the same name open two scopes. The cockpit
already finds a scope by name without configuration: `scopeNamed` takes a name in `claims.scopes`, else the seed
of that name this registry holds signed by the signing key, else by the checkout's key (`OwnScope`, the rule
`install --as` uses, SPEC §8.7). One writer per scope is the documented pattern (docs/scopes.md); a second writer
is warned about, not refused (SPEC §8.5). SPEC §8.5 also says seeding is an operator action, never a side effect
of a session; `install` is the one place a scope is seeded on the way, by the operator's own command.

So the model fits once three things are fixed: whose seed a branch's scope is, who seeds it, and that the name
is derived at run time, not stored.

## Decision

1. **An opt-in rule, not a stored name.** `claims.defaultScope: "branch"` in `cockpit.config.json` turns it on;
   absent (the default) keeps today's behaviour, a claim that names no scope stands on its own. The value is a
   rule, not a scope name: it travels with a merge to main and means the same there (main's own scope). No
   branch's name is ever written into the configuration. `cockpit init` writes the rule for a repository
   whose backend has branches (git), so a new git repository has it without anyone knowing the switch
   (ui-design Q1, accepted with the ADR); a repository made before keeps its configuration until its operator
   turns the rule on.

2. **The branch's scope is `branch/<branch>`, seeded by the key that signs.** With the rule on, a claim that
   names no scope is chained into the scope named `branch/<b>`, found by `scopeNamed` as any other name, in this
   order: a `branch/<b>` entry in `claims.scopes`; the seed `branch/<b>` that the signing key made in this
   registry; the one the checkout's `nekton_key` made (the `install --as` rule, SPEC §8.7). A second signing key in
   one checkout (a keyring key, `--as`) with no seed of its own on the branch therefore joins the checkout key's
   `branch/<b>`, and its claims carry the other-writer warning (SPEC §8.5) when they chain onto the other key's
   head (MH 15.12.: kept as drafted). One writer per scope,
   as docs/scopes.md asks: two checkouts (or two keys that never shared a seed) on one branch each have their own
   `branch/<b>`, both labelled so (ADR-018 item 3: a label may name several graphs), and their files never
   collide under git on the branch. A reader gets "the branch's claims" by the label. A branch's scope stays on
   its branch: main reads it through a `git` source naming the branch (ADR-027 item 9), never by merging it. No
   deterministic or shared seed is introduced: it would put several writers into one file, which conflicts under
   git exactly as the unscoped file does, and a seed whose `by` is not its signer is kernel business
   (PRINCIPLES.md 5).

3. **Seeded on first use, as part of the write.** When none is found, the write seeds `branch/<b>` with the
   signing key (no parent), then chains the claim onto it; seed and claim are committed together. The answer's
   `chain` names the scope and says `seeded: true`, and the command line prints one line on stderr, once: "claims on branch <b> go to its own scope (started
   now)". This
   amends SPEC §8.5's "seeding is an operator action": the operator's act is turning the rule on (item 1) and
   creating the branch (a git act); the seed itself fixes nothing beyond its name and signer, as `install`'s
   does. A seed that cannot be committed leaves the scope opened, as `scope seed` does; the next write finds it.

4. **The current branch is the backend's to say.** A new optional backend port `backend.BranchNamer`
   (`CurrentBranch(ctx, repo) (string, error)`), read on every write, never cached. The git backend answers the
   configured `repo.branch` (the checked-out branch must be it, ADR-027 item 2), else the branch checked out
   (an unborn branch counts). Detached HEAD, a backend without the port (`local`, improve) and an empty answer
   are refused as **`scope.nobranch`**, before anything is signed: the answer first: "Not on a branch (detached
   HEAD): name a scope with --scope <name>, or check out a branch." The rule
   never falls back to unscoped: a claim landing somewhere other than the user expects is what the rule exists
   to prevent. A CI job on a detached checkout names `--scope` or runs without the rule.

5. **Main is the same rule.** On main the scope is `branch/main`. A repository that wants main's scope to be a
   configured one (P4's publish nekton, a CI key's scope) names `branch/main` in `claims.scopes`, which item 2
   takes first. The same holds for any branch.

6. **One rule in the core; every claim that names no scope takes it.** A Go function
   `(*Cockpit).DefaultScope(ctx, as string) (DefaultScope, error)` resolves (and, when asked to, seeds) the scope
   a claim without one goes to; `Say`, `SayBatch` and `SayIn` call it when the request's scope is empty. So these
   take the default: `say`, `say --batch` (each line that names none; resolved once per batch and signing key),
   `serve` and MCP `cockpit_say` (the same Go calls), the listener's `listen-ran` and action claims (they call
   `Say`), and the ray's provenance claim (today `Annotate` with no chain; it moves onto `SayIn`). These do not:
   `scope seed` (it names the scope it opens), `scope seal` (it writes into the named parent), `install` and
   `install --as` (they open the installation's own scope), and any write with an explicit scope, which always
   wins. The recorder (cockpit-runtime) writes through `Say` and gets the rule; to seed ahead of its first claim
   it calls `DefaultScope` and keeps no rule of its own.

7. **Nothing moves.** Existing unscoped claims stay where they are, in the unscoped graph (ADR-018); readers that
   ask by predicate or subject see both. A repository that turns the rule on writes new claims into branch
   scopes from then on. Callers that relied on unscoped claims (a query for "no scope", a template whose
   `scopes` advice expects none) keep working while the rule is off; turning it on is the repository's choice.

## Implementation (14.12.)

- `cockpit.DefaultScopeOf(ctx, cfg)` reads the rule and the branch and signs nothing; it is what refuses
  `scope.nobranch`, and `Say`, `SayBatch`, `SayIn` and the ray ask it before anything is signed (the ray before
  its package is written). `(*Cockpit).DefaultScope(ctx, as)` is the same plus find-or-seed under the claims
  lock, and it commits a seed it made (for the recorder, ahead of its first claim). `Say`, `SayBatch` and
  `SayIn` find or seed inside their own write, so the seed is committed with the claim.
- The answer's `chain` carries `branch` (the branch whose scope took the claim) and `seeded` (this write opened
  it), both only when the default placed the claim. A batch says `seeded` on its first claim in a scope it
  opened; the command line prints the line once per branch, however many keys of a batch opened one.
- A backend without the port is refused with the same code and its own parenthesis: "Not on a branch (repo.mode
  "local" has no branches): name a scope with --scope <name>, or turn claims.defaultScope off." (checking out a
  branch is no way out there).
- The branch's scope is looked up as `scopeNamed` looks up any name (item 2): `claims.scopes`, the signing key's
  own seed, then the checkout key's. A keyring key that finds the checkout key's seed chains into it, and its
  claim carries the other-writer line when the head is the other key's.
- `claims.defaultScope` takes `"branch"` or nothing; another value is refused when the configuration loads.
- A branch's nekton does not travel into main (MH 15.12.). Nothing here keeps it out of a `git merge` today:
  `say` commits `.kton/nekton/` on the branch, and a merge takes the whole tree. How it is kept out is MH's open
  D1; this ADR neither makes such a merge safe nor tests one.
- The stores' numbering (`.seq`), `peers.json` and lock files are no longer committed (`.kton/.gitignore`,
  SPEC §12.1; kton 15.12.).

## Consequences

- A branch's scope stays on its branch and is read, not merged: a reader on main sees it through a source naming
  the branch, and main's own scopes are written on main. What keeps a branch's nekton out of a git merge into
  main is open (D1); until it is decided, the claims of a branch reach main only by being read.
- A branch has one scope per checkout (and per key that opened its own before the checkout's key had one); the
  common single-writer branch has exactly one. A second signing key in one checkout joins the checkout key's
  scope, and its claims carry the other-writer warning, which says so and refuses nothing.
- Branches are not merged and deleted (MH 15.12.): a branch is a user's or lane's work and stays, and deleting
  it deletes that work's nekton on purpose.
- `expectHead` now applies to a claim without `--scope` when the rule is on: it is the branch scope's head.
- No vocabulary and no security mechanism: `branch/` is a scope name, the rule applies the configuration.

## SPEC sections to change

- SPEC §8.5: `claims.defaultScope: "branch"`; the scope `branch/<b>`, its lookup order and first-use seeding as
  the exception to "seeding is an operator action"; `scope.nobranch` in the refusal codes; the answer's
  `chain.seeded`.
- SPEC §8.7: a default branch scope follows the signing key, as an installation's scope does.
- SPEC §8.9: a batch resolves the default once per signing key.
- SPEC §12.1: the git backend's `CurrentBranch`; `local` and improve have none.
- SPEC §12.7: the listener's claims take the default.
- ADR-018 item 1: "say without a scope signs unscoped" holds only while the rule is off.

## Alternatives

- **A default change (no switch):** breaks every caller and example that relies on unscoped claims and refuses
  in every detached CI checkout and every `local` repository. Opt-in first; the default can change later.
- **A stored scope name per branch in the config:** travels with the merge into main (the request's reason).
- **One shared seed per branch** (the first `branch/<b>` seed in the union, or a deterministic seed): several
  writers in one file, so the git conflict comes back on `pull`; a deterministic seed needs a kernel change.
- **A child of main's scope per branch (`--parent`):** the parent would be whatever the branch forked from,
  which git does not record; a branch merged into another branch would carry the wrong parent.
- **`merge=union` for `*.nekton.jsonl` in `.gitattributes`:** keeps every line of both sides, but a merged scope
  file holds two chains in one file and the unscoped problem stays a property of git configuration. Possible as
  a separate small step, not instead of this.
- **Fall back to unscoped on a detached HEAD:** a claim the user expected in the branch scope lands nowhere they
  look.

## Out of scope

- `ask scope` without a name reading the current branch's scopes (a later convenience).
- A promote verb (MH 14.12.: merging is git's).

## User-facing side (ui-design review, 14.12.)

ui-design reviewed the draft from the user side and answers the open questions below as:

- **Q1:** the opt-in is the way in, but a recorder user never has to know it: `cockpit init` writes
  `claims.defaultScope: "branch"` for a git repository, and `cockpit recorder doctor` (cockpit-runtime's) reports
  it ("claims go to your branch's scope: on/off", fix: the config line).
- **Q2:** per signing key, provided every view and the recorder's story group scopes by the label `branch/<b>`
  and show one "branch <b>", never a list of session scopes. The per-checkout option's warning between sessions of
  one checkout would be noise nobody can act on. MH decided 15.12. to keep item 2 as drafted: a second signing key
  in one checkout joins the checkout key's branch scope, and its claims carry the other-writer warning.
- **Q3:** the prefix stays fixed; views and tests rely on it.
- **Q4:** a reused name continuing its old scope is acceptable; the story shows dates. Overtaken by MH's branch
  model (15.12.): branches are not merged and deleted, and a branch's scope never reaches main.
- The wording of the seeding line and of `scope.nobranch` (items 3 and 4) is ui-design's.

## Open questions for MH

Answered by MH's acceptance as drafted (14.12.), with ui-design's answers above: Q1 yes, and `cockpit init`
writes the switch for a git repository (item 1); Q2 per signing key, in item 2's lookup order (a key with no
seed of its own on the branch joins the checkout key's, and its claims carry the other-writer warning; MH
15.12.); Q3 the prefix is fixed; Q4 was answered "a reused name continues its old scope", overtaken 15.12.
(branches are not merged and deleted; a branch's nekton never reaches main). The questions as they were put:

1. **Opt-in switch (`claims.defaultScope: "branch"`) instead of a default change** — accepted as the way in?
   And should `cockpit init` write it for a new git repository?
2. **Per signing key or per checkout.** As proposed, each signing key seeds its own `branch/<b>` (~~no
   other-writer warning, no fork~~; struck by MH 15.12.: a second key in one checkout joins the checkout key's
   scope and carries the warning). The recorder signs as session keys (ADR-019), so a branch gets one scope per
   session. The alternative: the checkout's `nekton_key` seeds, every key of the checkout chains into it (one
   scope per checkout and branch), and the other-writer warning then fires between sessions of one checkout.
3. **The name prefix `branch/`** — fixed, or a pattern in the switch (`"branch/{branch}"`)?
4. ~~**A branch name reused after merge** continues the old scope (item 2). Acceptable, or should the seed carry
   the commit the branch started from?~~ (overtaken by MH's branch model, 15.12.: no merge-and-delete).
