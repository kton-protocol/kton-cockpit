---
title: "A listener: a signed rule runs an installed workflow when a matching claim arrives, and fills one hole from it"
type: "decision"
project: "kton-cockpit"
date: 2026-12-03
status: "accepted"
tags: [architecture, modules, events, workflows]
---

# ADR-026: A listener runs a workflow on a claim

## Status

**Accepted by MH (2026-12-03), with two changes** (signed decision, answering `sha256:fa6b66450a…`, option b):
- **(i)** the `listen-rule` template comes from a kton package, not from the module. The module brings no
  template; `listen-ran` comes from the package too (section 2).
- **(ii)** a listener starts at the beginning by default, not at "now" (section 3).
- **(iii)** stands: a failed run is not retried (section 6).

The text below is the decision as accepted. Proposed 2026-12-03 (#349). Ordered by MH (03.12.): build a listener, as an optional module, that runs an installed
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

A rule is a claim of the template named `listen-rule`. **The module brings no template** (MH, 03.12.): an
installed package brings `listen-rule` and `listen-ran`, admitted as any package's templates are
(`claims.allowedPackages`), under whatever predicates it gives them. The listener finds the predicate by the
template's name in this repository's templates, reads the rules under it, and knows its own links by
`listen-ran`'s. Without such a package there are no rules: `cockpit listen rules`, `listenmod.Rules` and every
pass's line say so in a `note` ("no template listen-rule is offered here: install and allow a package that
brings it"), and nothing runs. That is not a refusal: the listener is configured and waits for its words. A
`listen-rule` that lacks one of the fields `on`, `workflow`, `hole`, `value` is named in the note the same way.
Where rules count but the package brings no `listen-ran`, a pass refuses with `listen.template` before anything
runs, since no run could be linked to its rule. kton-cockpit ships one such package as an example, kton-neutral:
listen@1 ([`packages/listen`](../../packages/listen/README.md), used by [`examples/13-listen`](../../examples/13-listen/), predicates `https://kton.dev/v/listen/listen-rule` and
`https://kton.dev/v/listen/listen-ran`); any package may bring its own instead. The fields a `listen-rule` declares:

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
CURSOR` or, without it, **from the feed's beginning** (MH, 03.12.). Each pass looks at the trusted claims after the cursor, own and federated
alike, and prints one JSON line: its cursor, what it ran and what it skipped. The cockpit keeps no cursor.
With the default, **a plain restart is the resume**: it reads from the beginning again and the jobs journal
makes everything that ran run nothing (section 5). `--since CURSOR` is for a listener that should not reach
further back than a cursor; a rule said later never reaches a claim before it either. `--once` makes one pass
and ends. Before its passes the listener pulls the federation's git sources every 30 s (`--pull-every`,
SPEC §12.7), since a git source is read from a cache only a pull moves (dryrun1-personas fb17f040).

A registry whose numbering changed since the cursor (a source cloned again or reset), and a source that joined
the federation after the cursor, are read by the feed from their start (SPEC §9.10), so their old claims come
after the cursor, and none of them has a journal line. The
feed names such registries in its answer (`reread`). A listener that started at a cursor (`--since`) **runs
nothing** from such a registry in that pass: it reports each of its matching claims as skipped, with that
reason, since running them would reach before its cursor (a restart with the same cursor skips them again).
A listener that started at the beginning runs them like any other claim, once: from the beginning every claim
runs once, whatever registry it came from, and that is what a restart would do anyway (kton-review F1 on #352). A claim that
arrived in such a registry in the same pass is skipped with them; running it is then someone's decision, as
for a failed run (section 6). A cursor of `""` (the feed's beginning) is not a renumbering: it runs what it
reads, which is how a caller asks for old claims on purpose.

**Starting at the beginning.** A rule applies to every matching claim after where the listener started: from
the beginning, that is every trusted claim the feed holds. A first start therefore runs each old matching claim
once, which is what MH asked for. It does not misfire on a restart: a listener started again from the
beginning finds every run it made in the jobs journal (section 5), runs nothing twice, and counts those
matches in its line (`ranBefore`) rather than listing each. A rule that appears while the listener runs applies
from the listener's start too: the rules are read when the listener starts and again in a pass that brings a
claim of the rule template, and a pass that finds a rule no earlier scan from the start has read with reads
from the start again, with that rule only. With `--since`, the start is that cursor: a claim before it runs
for no rule, not even for one said later. A replacement is a new rule (a new claim id), so replacing a rule,
also to change one field, runs its workflow again on every matching claim since the listener's start.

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
claim the listener says, of the package's template `listen-ran`, about the run's last step: `rule` and `claim`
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
it. Deleting it means that claims read again run again; since a listener starts at the beginning by default, a
listener started after the journal is deleted runs every matching claim once more. `listen-ran` claims say what
ran, so whoever wants to avoid that reads them first.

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

- Go: `listenmod.Rules`, `listenmod.New(c, from).Pass` (one pass from a cursor, for a listener that started at
  `from`) and `listenmod.Listen` (passes until the
  context ends). The command line only parses and prints.
- Command line: `cockpit listen run [--since CURSOR] [--interval D] [--pull-every D|off] [--once]` and `cockpit listen rules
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
  module brings two commands and no template (a package brings `listen-rule` and `listen-ran`), and reads
  through `Ask` and the jobs journal. It runs through workflowmod, which it imports, and says through `Say`.

## Open questions

None. MH decided the three choices the proposal named (see Status): the templates come from a package, the
listener starts at the beginning, and a failed run is not retried.

## Amendment A1: a rule may run a module's action

**Status: accepted by MH (2026-12-03)**, as written (signed decision, answering `sha256:b5f70fc4…`, option a). MH: there will be a gate on actions later, built with the QM integration; it is not part of A1. Proposed 2026-12-03. MH picked D1 (a) on 03.12. (signed in scope lanes, asked by
cockpit-runtime, answering `sha256:9f464487…`): a `listen-rule` may name a module's action, such as a session
module's wake, instead of a workflow. This amendment says how. It changes nothing above for a rule that names a
workflow. kton-review's points on cockpit-runtime's plan (P2–P4, N2) are folded in.

### A1.1 The port

A module may register actions, beside its commands (`cockpit/module`):

```go
type RuleAction struct {
	Usage string
	Run   func(ctx context.Context, dir string, in ActionInput) (ActionResult, error)
}

type ActionInput struct {
	Rule, Claim string // the ids of the rule and of the claim that matched
	Hole        string // the rule's hole, "" when it names none: the action's own name for the value
	Value       string // the value the rule takes from the claim (id, about or field:NAME)
}

type ActionResult struct {
	State  string // "done", or "queued": accepted, delivered later
	Joined string // optional: an id of what this call joined (several calls coalesced into one delivery)
	Detail any    // optional: shown in the pass's line, never signed
}
```

`module.Module` gains `Actions map[string]RuleAction` (`RuleAction`, since `module.Action` already names a guard's read, write or sign). An action is named `<module>.<name>`.

### A1.2 The rule

A `listen-rule` names exactly one of `workflow` (with `hole`, as above) or `action` (`<module>.<name>`, with
`hole` optional). A rule that names both or neither does not count, and `listen rules` says why. `on`,
`on-field`, `on-signer`, `value`, `state` and `replaces` work as for a workflow. So do trust, the scopes of
`listen.rules`, replacement, where the listener starts, and the rule that a rule runs once per claim.

A rule naming an action counts only when its module is linked and named in `claims.allowedModules`.
Otherwise `listen rules` lists it as not followed, with why. The package's `listen-rule` template must declare
`action` for such rules to be said. A rule whose template has no `action` field is read as a workflow rule, as
before.

### A1.3 A match

The listener calls the action once per rule and claim. The jobs journal records the call as it records a
run, with the same origin `{kind: listen, rule, claim}` and its own kind (`action`). So the once-per-claim rule
and the oldest-of-two-listeners rule hold unchanged. The listener reads the call's answer:

- **`done` or `queued`** ends it as succeeded. `queued` means the module accepted the call and delivers it
  later (P3), for example a wake for a session that is not running yet. The module keeps that queue and
  decides when to deliver; the listener does not wait for it.
- **an error** ends it as failed. A module returns an error only for a call it can never deliver (for example,
  an unknown session). As for a workflow, a failed call is not retried.

**The link (P2).** Every call ends with one `listen-ran` claim. It names the rule, the claim, the action
(field `action`, in place of `workflow`), the state (`succeeded`, `queued` or `failed`) and, when the action
names one, what it joined (field `joined`, N2). An action records no step, so this `listen-ran` is **about the
triggering claim**, not about a foton. The package's `listen-ran` template must therefore take either target,
declare `action` and `joined`, and offer the states `succeeded`, `queued` and `failed`; a rule that names an
action counts only when it does, so no call can end unlinked because its state is not one the template takes. A `listen-ran`
records that the call was made, and the state the module answered, never that anything arrived.

**Coalescing (N2).** A module may fold several calls in one pass into one delivery, for example one wake per
session per pass. It answers each call with the same `Joined` id, and each `listen-ran` names it. The listener
still makes one call, and writes one journal line and one `listen-ran`, per rule and claim.

### A1.4 What an action may not do (P4)

**An action MUST NOT say or publish.** That is a contract for the module, not something the listener can
enforce: the port hands an action the ids, the value and the directory, never `Say` or `Publish`, but an action
runs in the cockpit's process and could open a cockpit of its own. The listener's own guard is narrower: the
only claim it says for a call is `listen-ran`, and a `listen-ran` never runs anything (section 2), so the
listener never feeds on its own links. A module that writes claims through its own commands (a session
module's session events) does so from those commands, not from the action.

Loops through someone's work are not the listener's to break. A session the action woke is the session's own
work, and that session may say a claim that matches its own wake rule. Breaking such a loop is the package's
business (for example, an order that is already open is not opened again), as it would be for a person.

**An action returns quickly.** Calls run inside the pass, one at a time, so a slow action holds up every rule.
An action queues what takes time and answers `queued`.

### A1.5 Surfaces and scope

- Go: `module.RuleAction`, `module.ActionInput`, `module.ActionResult`, `module.Module.Actions`, and
  `module.LookupAction("<module>.<name>")`. The listener calls actions through the port. It imports no module that
  brings one.
- No command line and no MCP for actions: they run only from a rule. A test of the port uses a fake module's
  action. The session module (`sessionmod`, cockpit-runtime) registers `session.wake` itself.
- Out of scope: an action taking several values, an action choosing its own retry, and an action's answer
  becoming a claim beyond `listen-ran`.

## Amendment A2: a workflow may declare a result the listener says

**Status: accepted by MH (2026-12-03)** (signed decision in scope lanes, answering `sha256:283a2d03…`): "let us
try a: a workflow-declared result claim the listener says after the run (ADR-026 amendment PR via
kton-review); the manual starter stays until it works". Asked by qualification (`sha256:77133da3…`).

### A2.1 Why

A persona test runs as an installed workflow with one hole, the id of the claim that asked for it. Its last
step writes what the requester needs (`result.json`: the thread, the requester's node, the request it answers,
the outcome, a summary, the run). Nobody is woken by it: in a listener's run no step says a claim during its own
record, and the listener says only `listen-ran`, on which no rule may fire (section 2). So the requester waits
for a person to say the answer by hand.

### A2.2 The declaration

An installed workflow MAY declare a result: the member `content/listen-result.json` of its package, a JSON
object with exactly two fields,

```json
{"template": "test-result", "output": "result.json"}
```

`template` is the template of the claim to say (one this repository's templates offer, as for any say).
`output` is the file of the **last step** that holds the claim's fields, as that step names it in its
outputs: a path inside the step's folder, holding one JSON object of field values (a string as it is,
anything else as its JSON).

**Why a content member and not the ray.** The proposal said "an installed workflow declares a result" and
the place a workflow declares its steps and holes is ktonpkg's ray. That ray is decoded into `ktonpkg.Ray`
and stored as claims of the package; it has no place for a field the listener reads, and giving it one is a
change of the package format, which belongs to ktonpkg (PRINCIPLES 5). A content member is sealed with the
package and signed by its key like the ray, so the declaration is the workflow's, not the operator's or a
rule's; the cockpit only reads it. Should ktonpkg give the ray a `result`, the listener reads it there instead.
`workflow show` prints the declaration (`result` in `--json`).

### A2.3 After a run

After a run that **succeeded**, the listener reads the declared output from the last step's recorded outputs
(the file as the step recorded it: its bytes must still hash to the recorded output), and says one claim of
the declared template **about the claim that started the run**, with those fields, through `Say` like any
claim: the template, the template ceiling, the trust tiers and the allowed packages apply, and it is signed
with this checkout's nekton key. Then it says `listen-ran` as before and names the result in its field
`result`.

- A run that **failed** says no result.
- A workflow that declares no result says none, as before A2.
- When the output is missing, is not one JSON object, no longer matches what its step recorded, or `Say`
  refuses the claim, there is no result. The run is recorded as it is (succeeded), and `listen-ran` says why in
  its field `result-note`, as does the pass's line (`resultError`). Nothing is retried (section 6).
- `listen-ran` names the result (`result`) and why there is none (`result-note`) when its template declares
  those fields; a `listen-ran` template without them still links the run, and only the pass's line says what
  happened to the result. listen@1 revision 2 (`packages/listen@1`) declares both, and the example shows a
  workflow with a result.

### A2.4 Rules on a result

A result is a claim like any other: a rule may fire on it, for example a session module's wake to the
requester (A1), or another workflow. The listener's own links still never run anything (section 2).

**A rule whose `on` names the result its own workflow declares does not count** (by template name or
predicate): each run of it would say a result that runs it again, without end. `listen rules` lists it as not
followed, with why. A longer cycle through several workflows (W1's result runs W2, whose result runs W1) is
not refused; as for actions (A1.4), breaking a loop through someone's work is the package's business.

### A2.5 Surfaces and scope

- Go: `workflowmod.Result`, `workflowmod.WorkflowResult` / `ResultOf`, `workflowmod.ResultMember`; the pass's
  `Ran.Result` and `Ran.ResultError`. No new command; `workflow show` prints the declaration.
- No new state: the listener keeps only its jobs journal, as before. The once-per-claim rule covers the result:
  a run the journal holds says nothing again.
- Out of scope: a result from a step other than the last, more than one result per workflow, results of
  actions, and a result about anything but the triggering claim.
