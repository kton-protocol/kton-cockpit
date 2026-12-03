---
title: "A listener: a signed rule runs an installed workflow when a matching claim arrives, and fills one hole from it"
type: "decision"
project: "kton-cockpit"
date: 2026-12-03
status: "proposed"
tags: [architecture, modules, events, workflows]
---

# ADR-026: A listener runs a workflow on a claim

## Status

Proposed 2026-12-03. Ordered by MH (03.12.): build a listener, as an optional module, that runs an installed
workflow when an event matches a rule and fills one of the workflow's holes from a value of the event, the way a
verticle's MCP `bind` fills a ray's holes (SPEC §6.2). MH's decisions it follows (kton-coordination
`WORKGROUP.md`, 03.12.):
- **L3 (a):** rules are signed claims in the scope of whoever listens;
- **L4:** "build now a listener that runs a registered workflow and fills one of its holes from an event";
- **L1 (a):** fetching is a separate job, on an interval per machine. The listener reads what the fetch brought.

It is "step 2, part A" of kton-coordination's `PLAN-lanes-on-kton.md`. Part B (waking a session, L2) is not
in this ADR.

## Context

`serve --stdio` already sends `events/said` for each new claim of the repository's own registry, with its
scope, template, predicate, `about` and trusted signers (SPEC §12.5). `ask feed` (SPEC §9.10) is the same thing
over the whole union, own registry and federation sources, from a cursor. `workflow run` runs an installed
workflow: every step a recorded run, and the run a line in the checkout's jobs journal (ADR-016, #218).
ADR-011 section 5 lets a module subscribe to `said`, and keeps "nothing enters kton automatically".

What is missing is the step in between: a claim arrives, someone has said "when such a claim arrives, run this
workflow with this value in this hole", and the workflow runs.

## Decision

### 1 A module, off until configured

The listener is the module `listen` (`cockpit/listenmod`). The core does not import it; `cockpit/defaults` links
it. It does nothing until the configuration names where its rules are read from:

```json
"listen": { "rules": ["lane-a"] }
```

`listen.rules` names scopes, each a name in `claims.scopes` or a scope id (`sha256:…`). Without it, `cockpit
listen …` refuses with `listen.off` and nothing runs (ADR-009's ceiling).

### 2 A rule is a signed claim

A rule is a claim of the template `listen-rule`, which the module brings as its words (ADR-015 section 1): it is
offered to `say` only when `claims.allowedModules` names `listen`. Its fields:

| field | | |
|---|---|---|
| `on` | required | the claims it reacts to: a template name, as this repository's templates name the claim's predicate, or the predicate's IRI |
| `on-field` | optional | `NAME=VALUE`: the claim's field NAME must have that value (for example, whom it is addressed to) |
| `on-signer` | optional | a keyid or a trusted key's name: the claim must be verified by it |
| `workflow` | required | an installed workflow (`workflow list`) |
| `hole` | required | one of its holes |
| `value` | required | what fills the hole: `id` (the claim's id), `about` (what it is about; its first subject), or `field:NAME` |
| `replaces` | optional | an earlier rule this one replaces |
| `state` | optional | `on` (the default) or `off` |

A rule is read like any claim, with the reader's trust: it counts only when a key of the trust tiers verifies
it and it stands in a scope `listen.rules` names. A rule signed by an untrusted key is never read, so it does
nothing. A rule is replaced by the same rule that makes a claim replaced everywhere else (`nk:replacedBy`,
SPEC §9.11): a trusted rule names it in `replaces`, every signer of the replaced rule also signed the replacing
one, and the two share an `about`. So key B's rule cannot replace key A's; the listener decides nothing about
replacement on its own. A replaced rule stops; a rule with `state off` does nothing, so replacing a rule with
an `off` one withdraws it. The listener checks nothing more: who may write into a scope is the scope's
business, and the cockpit builds no further guard (MH 02.12.).

The template is generic: it knows templates, fields, workflows and holes. Nothing in it or in the module names
lanes, orders or any consumer.

### 3 How the listener follows claims

`cockpit listen run` reads `ask feed` (SPEC §9.10) every interval (default 2 s, `--interval`), from `--since
CURSOR` or, without it, from now. Each pass looks at the trusted claims after the cursor, own and federated
alike, and prints one JSON line: its cursor, what it ran and what it skipped. A caller that wants to resume
after a restart keeps the last cursor and passes it again; the cockpit keeps none. `--once` makes one pass and
ends.

A registry whose numbering changed since the cursor (a source cloned again or reset), and a source that joined
the federation after the cursor, are read by the feed from their start (SPEC §9.10), so their old claims come
after the cursor, and none of them has a journal line. The
feed names such registries in its answer (`reread`), and a pass **runs nothing** from a registry the feed read
again from its start: it reports each of its matching claims as skipped, with that reason. A claim that
arrived in such a registry in the same pass is skipped with them; running it is then someone's decision, as
for a failed run (section 6). A cursor of `""` (the feed's beginning) is not a renumbering: it runs what it
reads, which is how a caller asks for old claims on purpose.

The rules are read when the listener starts and again in a pass that brings a claim of the rule template.

The listener runs on its own, not inside `serve`: a serve connection belongs to a frontend and ends with it, and
a workflow it started would end with it too.

### 4 What a match does

For each claim after the cursor, in the feed's order, and each counted rule it matches (`on`, `on-field`,
`on-signer`), the listener runs the rule's workflow as `workflow run` does (workflowmod's `WorkflowRun`): the
hole bound to the value, every other hole as `workflow run` leaves it (an optional hole takes its default, a
required one left open refuses the run), in `<runs.dir>/<workflow>/<the claim id's first 12 hex digits>-<the
rule id's first 12>`, so two rules running one workflow on one claim do not share a folder. Every step is a
recorded run, signed with this checkout's key, as for any workflow run.

**The link from a run to its rule and claim is signed.** A run that recorded at least one step ends with one
claim the listener says, of the module's template `listen-ran`, about the run's last step: `rule` and `claim`
(the two ids, `ref` fields), `workflow`, and `state` (`succeeded` or `failed`). So whoever reads the run's
records can check which rule and which claim started it, whatever value filled the hole. This is the only
claim the listener says, and it says it only about a run that a counted rule and a trusted claim started; it
is unscoped, signed with this checkout's nekton key. A run that recorded no step leaves nothing in kton to
link, and only its journal line says why. ADR-011's "nothing enters kton automatically" is kept in the sense it
has there: no module writes on its own. Here the operator configured the listener and a trusted rule asked for
the run; its steps and this one claim are what that run is.

Runs are one at a time, in the feed's order. A value a claim does not have (`field:NAME` it lacks) runs nothing
and is reported as skipped.

### 5 Each matching claim runs once

The run's journal line carries the origin `{"kind": "listen", "rule": <rule id>, "claim": <claim id>}`. Before
a run the listener reads the jobs journal: a run with that origin means it ran, and it is skipped. Two listeners
on one checkout that both queue it read the journal again after queueing, and only the oldest run of that
origin goes on, oldest by the time its first line was written and then by its run id (the journal is one
file per writer, so the order is this one, not a file's); the other is ended as cancelled. So a pass read again from an older cursor, or two listeners,
run nothing twice.

This fits SPEC §13 ("no authoritative state of its own"): the jobs journal is the checkout's log of what it ran,
which exists already for `workflow run`; the listener only reads it. No answer of publish, say or ask depends on
it. Deleting it means only that claims read again from an older cursor run again.

### 6 Failure

- A run that fails (a step refused, a required hole left open, an unknown workflow or hole) ends failed in the
  journal with its reason, and the pass's line names it. It is **not retried**: once means once. Running it again
  is someone's decision, with `workflow run` by hand, or a new claim.
- A listener that is stopped in the middle of a run leaves that run's line as it was (running), and the claim
  is then skipped for good: once means once here too. `workflow status` shows the run; running it again is
  someone's decision.
- A pass that cannot read the feed (a registry being written, a source being pulled) is tried again at the next
  interval from the same cursor, so nothing is lost.
- A rule that does not read (a field missing, a `value` it does not know) is not counted. `cockpit listen rules`
  lists it with the reason.
- The listener is a long-running process, so it signs only with a key that is not protected by a passphrase. A
  protected key is refused with `identity.locked`, as for any server (ADR-021 section 2.4).

### 7 Surfaces

- Go: `listenmod.Rules`, `listenmod.New(c).Pass` (one pass from a cursor) and `listenmod.Listen` (passes until the
  context ends). The command line only parses and prints.
- Command line: `cockpit listen run [--since CURSOR] [--interval D] [--once]` and `cockpit listen rules
  [--json]`.
- `serve` answers `listen/rules` (a module command's answer, SPEC §12.5). MCP gets nothing: module commands are
  not on MCP (SPEC §6), and an agent that wants a workflow run says the claim that triggers it.

## Out of scope

- Waking a session, and any action other than an installed workflow (part B, L2).
- Fetching: the per-machine fetch (L1) delivers federated records. The listener reads what is there.
- More than one hole per rule, and values computed from several fields.
- Retrying, back-off, priorities or running several workflows in parallel.
- Keeping the cursor for the caller.

## Consequences

- Test execution and the scale harness can trigger a workflow with a claim. The time from claim to run is one
  interval plus the fetch.
- A rule is as public and checkable as any claim: who set it, when, in which scope, and what replaced it. A run
  it started is linked to it and to the claim by a signed `listen-ran` claim.
- Any key of the trust tiers that can write into a scope `listen.rules` names makes this machine run its
  installed workflows, with values from claims that key's rule selects. That is a statement of what
  configuring the listener means, not a guard: the operator chooses the scopes and the tiers.
- The core gains one field: the feed names the registries it read again from their start (`reread`). The
  module brings two templates (`listen-rule`, `listen-ran`) and two commands, and reads through `Ask` and the
  jobs journal. It runs through workflowmod, which it imports, and says through `Say`.

## Open questions

None for MH. The choices made here that could have gone the other way: the rule template comes from the
module's words rather than a package (it is the listener's own vocabulary and is admitted like a package's); the
listener starts at "now" rather than at the beginning (a new rule does not run on every old claim); a failed run
is not retried.
