---
title: "Push exactly a commit: commits without a push, and a rule action that pushes one commit"
type: "decision"
project: "kton-cockpit"
date: 2026-12-09
status: "accepted"
tags: [architecture, backend, git, listen, actions]
---

# ADR-029: Push exactly a commit

## Status

Accepted by MH (09.12., kton-coordination 91888733: accept both as written), proposed 2026-12-09. Asked by MH (09.12., answer to proposal 22fe0c1f, on qm 8f1a772c A1): "rule-action. No gate in
the cockpit: a commit-without-push setting, a general push-exactly-commit action and a git-range input; the
condition lives in qm templates and rules. Two small ADRs + builds." This is the first of the two; the git-range
input is [ADR-030](adr-030-a-git-range-input.md).

## Context

A repository may want what its writers commit to reach the shared remote only after something else has looked at
it, and only up to the commit that was looked at. What decides that the look passed is a consumer's template and
rule, not the cockpit: the cockpit gains no gate, guard or guarded mode (MH 02.12.); it gives a commit that stays
here, and a way for a trusted rule to push one named commit. A listen rule (ADR-026) runs a workflow or a module's
action (amendment A1) when a trusted claim matches. An action gets the rule's id, the claim's id and the value the
rule takes from the claim (`module.ActionInput`).

## Decision

1. **Commit without push is `persist.share: false`, as it is.** It already is exactly that (SPEC §12.1,
   `TestPublish_WithPushOffItCommitsLocallyAndSaysSo`, `TestCommitAndPush_NeverPushesWhenNotSharing`): every write
   commits on the checkout's own branch and nothing pushes, `cockpit sync` takes in without sharing, and locators
   are built against the commit, resolving once it is pushed. Nothing new is defined. Item 2 is the one way such a
   checkout shares, and only when a rule asks.

2. **A module `push` with one action, `push.commit`.** `cockpit/pushmod` registers the module with the action
   `commit`, linked by `cockpit/defaults`, not imported by the core (PRINCIPLES.md 1), and usable only when
   `claims.allowedModules` names `push` (SPEC §12.7, A1). It brings no template and no word. It runs only from a
   rule, as every action.

3. **C and `since` come from the claim, by fields the rule names.** The listener gains one value form,
   `range:FROM..TO`: the triggering claim's fields FROM and TO, as signed, joined as `<FROM's value>..<TO's
   value>`; a claim lacking either is skipped as for `field:NAME`. The form parses at the first `..`: FROM and TO
   MUST be non-empty field names that contain no `..`; a rule whose value does not parse so (`range:..x`,
   `range:a..`, `range:a..b..c`) does not count, and `listen rules` lists it with why. A rule for this action names `action:
   push.commit` and `value: range:<field holding since>..<field holding C>`. The field names are the rule's, so
   the cockpit learns no vocabulary; the value is read from the claim the listener matched by its id, verified
   as every match is. The same form binds a workflow's hole in ADR-030.

4. **What the action does.** Through a new Go function of the core, `(*Cockpit).PushCommit(ctx, since, commit)`,
   which binds as every call does (SPEC §5: the remote and every push URL are checked) and hands the push to an
   optional backend port, `backend.CommitPusher`. The git backend implements it with git alone; the GitHub host's
   token rule of ADR-027 item 4 applies unchanged. The remote is the bound `origin`, the branch the configured
   `repo.branch`, or the branch checked out (ADR-027 item 2). The push is
   `git push --force-with-lease=refs/heads/<branch>:<since> origin <C>:refs/heads/<branch>`, after these checks,
   in order, each a refusal the action answers as its error:
   - `push.unsupported`: the repository's backend has no `CommitPusher` (`local`, improve).
   - `push.value`: the value is not `<since>..<C>` with both full commit hashes (40 or 64 hex). A ref name or a
     short hash is refused, since what is pushed must be what was named.
   - `push.commit`: `since` or C is not a commit of this checkout.
   - `push.range`: `since` is not an ancestor of C (so the push could not be a fast-forward), or C is not on the
     branch (an ancestor of its head), so a commit of another branch is never pushed.
   - `push.moved`: the remote branch's head is not `since`, read before the push and enforced by the lease during
     it, so a commit someone pushed meanwhile is never overwritten and a later unlooked-at commit never rides
     along. A remote branch already at C is not a refusal: the action answers `done` and pushes nothing (a second
     listener on the same claim, or a repeat by hand).
   - `push.rejected`: the remote refused for its own reasons (a hook, permissions), with git's answer.
   The lease makes the head check and the update one step on the remote; the ancestry check makes the update a
   fast-forward. Exactly C and its ancestors after `since` are sent; nothing after C is.

5. **What is recorded.** The listener's `listen-ran` about the triggering claim (rule, claim, action, state
   `succeeded` or `failed`), as for every action; an action says and publishes nothing (SPEC §12.7, A1).
   `succeeded` records that the rule's action ran for that claim and ended with the remote branch at C (the C of
   the triggering claim, which the `listen-ran` names through the claim), not that this call pushed: a push and
   "the remote already was at C, nothing pushed" both end `succeeded`. Whether this call pushed is in `Detail`
   (`pushed`), not in a signed field; no `error` field is added to `listen-ran`. The
   action's `Detail` (`remote`, `branch`, `since`, `commit`, and `pushed: false` when the remote already was at C)
   and a refusal's code and reason go to the pass's line and the jobs journal. The push itself is visible on the
   remote; the records inside the commits were signed when written. No record is added that a plain reader would
   need.

6. **Nothing else changes.** `persist.share: true` repositories push as before. The action does not commit,
   does not sync, does not merge: when the remote moved, the repository syncs (`cockpit sync`), the consumer's
   rule sees a new range, and a new claim names it.

   `push.moved` is final for that claim: an action runs once per rule and claim and is not retried (SPEC §12.7).
   So when two claims name ranges in a chain (`a..b`, then `b..c`) and the listener handles the later one first
   (out of feed order, from two sources, or because `a..b` arrived late), `b..c` is refused `push.moved` (the
   remote is at `a`), `a..b` is then pushed, and `c` stays unpushed until a new claim names `b..c` (or a range
   ending at a later commit). The cockpit does not reorder or retry; a consumer that may produce such claims out of
   order makes a new claim after a `failed` `listen-ran`.

## Consequences

- A checkout with `persist.share: false` and one trusted rule shares only commits that a claim of the consumer's
  choosing names, and only from where the remote stands; anything committed after C stays local until a later
  claim names it.
- Who may push is whoever's rule counts (trust tiers, `listen.rules`) and whoever's claim matches it; the
  record of each push is the `listen-ran` signed by the listener's key. That is traceability by keys, not a gate.
- The core gains one Go function and the backend port one optional interface; the listener one value form.

## Out of scope

- What makes a look pass, its templates and rules: the consumer's.
- A command or MCP tool that pushes a commit by hand (the Go function exists; a command can come later).
- A push to another remote or branch than the bound ones, a range starting where the remote has no branch yet
  (`since` must be its head), force pushes, and tags.
- A field for the refusal reason in `listen-ran`: today the reason is in the journal and the pass's line only.

## SPEC sections to change

- SPEC §12.1: `persist.share: false` is commit without push; the action `push.commit` is the one share it allows.
- SPEC §12.7: the value form `range:FROM..TO`; the action `push.commit`, its checks, refusals and what it records.
- SPEC §5.4: the action pushes only after binding, so the guard covers it; what it does not catch (a remote branch
  rewritten by hand after the push).

## Alternatives

- **A gated `persist.share` mode ("push after a clean scan"):** a guard in the cockpit and a consumer's
  vocabulary in its configuration; MH 02.12. and PRINCIPLES.md 4 rule it out.
- **Push HEAD, or the branch, after the look:** pushes whatever was committed after the look, too.
- **Plain `git push` without the lease:** refuses a non-fast-forward, but does not stop a fast-forward whose base
  is a head someone else pushed since `since`; the lease names the base exactly.
- **The rule's `hole` field carrying the second field name** (as `session.wake` uses `hole`): works today
  without a listener change, but reads as a hole where there is none; one value form serves the action and
  ADR-030 alike.
