---
title: "Lanes and decisions are neutral packages over threads"
type: "decision"
project: "kton-cockpit"
date: 2026-12-15
status: "accepted"
tags: [architecture, packages, lanes, decisions, threads, sessions, workbench]
---

# ADR-035: Lanes and decisions are neutral packages over threads

## Status

Accepted by MH 2026-12-15 (kton-coordination 58af3812): a neutral threads revision owned by kton-cockpit; lane
claims are D5's read list for lanes; transitional revisions reading the old vocabularies are kton-coordination's
own, until every lane has moved, so `packages/` stays neutral from its first revision. D5 for recorder users (MH 15.12., kton-coordination
b7e45dc3): the same pattern as lanes: each person has one signed member claim naming their branch, in a neutral
`packages/member@1` beside lane@1 (template `member`; queries `members`, `member`); a reader reads every member claim
it trusts through its tiers; no separate list signed in main. Further, MH 15.12.
(kton-coordination 605dd037): the conversation layer is part of kton: threads, decisions, lane and workgroup are
neutral packages under kton.dev names, as listen is; company-specific vocabulary stays out of them.
Proposed 2026-12-15. Carries out three of MH's decisions of 15.12. (kton-coordination a39e7f76; findings and reasons
in kton-coordination's `CLEANUP-2026-12-15.md`, items 1–3), and does not reopen them:

1. **What a lane is:** a signed lane claim (session, key, branch, listen rules, areas) in a lane package, read by
   the session module, routing and the workbench's Sessions. `add-lane`, `areas` and `route.py` go.
2. **Where decisions live:** a neutral `decisions` package of its own, owned by kton-cockpit, with a short ADR and
   a SPEC note. `./decide` goes.
3. **One message model:** threads only. `requests`/`announces`/`blocks`/`done` retire as lanes move;
   lanes-vocabulary becomes the lane claim.

kton-cockpit owns both packages. cockpit-runtime owns the session module's side: how the module reads the lane
claim. ui-shell owns the workbench shell's side: dropping its hard-coded names. The owner of a window package
composes that window's views, such as Sessions. This ADR adds no package and no code.
Each package lands in its own PR after this one is accepted.

## Context

Today the lane model is spread over three places that do not agree:

- **lanes-vocabulary@10** (kton-coordination, predicates in lanes-vocabulary's own namespace) mixes three things:
  routing (`responsible` = `isResponsibleFor`, `leads`), messages (`requests`, `announces`, `blocks`, `done`) and
  decisions (`proposes`, `decides`, `withdraws`, queries `decisions-open`/`-closed`). Routing counts only when the
  signer of the seed of a scope labelled `lanes` signed it. That trust root is tied to one workgroup.
- **threads@11** (kton-coordination, predicates in threads@11's own namespace, which is not neutral) is a second message model: `opens` (with
  `area`), `takes`, `hands`, `posts`, `waits`, `resumes`, `reviews`, `closes`. Other packages' messages join a
  thread through a ref field `thread`.
- **The workbench** hard-codes the names of both. `extension/src/ui/controller.ts:147-150` (`DEFAULT_CONFIG`) names
  the queries `proposals`, `decides`, `messages` and `answers`, a decide control `workbench/decide` → `decides`, an
  answer control `workbench/answer` → `done`, and `decisionTemplates: ["decides"]`.
  `extension/src/composition/area.ts:1120` (`decisionControlFor`) treats a package's control as a decision control
  only when its template name matches `/(^|-)decides$/`.

What a lane *is* lives nowhere as a statement: its session is in the session module's unsigned `config.json`
(`cockpit/sessionmod/config.go`: a name, a folder, a program session id), its key and branch are in the checkout,
its listen rules are listen@1 claims about `urn:kton:session:<session>` (`packages/listen/README.md`, SPEC §12.7),
and its areas are `isResponsibleFor` claims.

PRINCIPLES.md 4: the cockpit loads no vocabulary that templates do not add. Lanes, decisions and threads are
therefore packages, never module code. A module that needs to know about them (the session module) asks a named
query of an admitted package.

## Decision

### 1. Threads is the one message model

Every message is a threads claim: a thread is opened in an area (`opens`), owned (`takes`/`hands`), talked on
(`posts`), parked (`waits`/`resumes`) and ended (`closes`). The other two packages add words *on* threads and do
not bring a second message model:

- a **proposal** is a message on a thread;
- a **decision** and a **withdrawal** answer a proposal, and join its thread through the `thread` field;
- **routing** is reading a thread's `area` against the lane claims' `areas`.

How kton-coordination's send/inbox vocabulary maps (`kton-coordination/vocabulary/README.md`):

| today (lanes-vocabulary) | becomes |
|---|---|
| `requests area=… title=… text=…` | threads `opens` (area, title, text) |
| `announces` | threads `opens` + `closes`, or `posts` with `kind=info` on an existing thread |
| `blocks` | threads `waits` (`on` = whom) |
| `done answers=<msg> outcome=…` | threads `closes` (`outcome`) on the thread; `posts kind=answer` when it does not end it |
| `done historical=<iri>` | stays history: transcribed markdown messages are not carried over |
| `proposes` / `decides` / `withdraws` | `decisions@1` (section 3) |
| `responsible` (`isResponsibleFor`), `leads` | the lane claim's `areas` (section 2) |
| `--about sha256:<id>` | threads' `thread` field, or `cites` on a post |

### 2. The lane package: `packages/lane@1`

**One template, `lane`**, predicate `https://kton.dev/v/lane/lane`, `target: either`, `replace: previous`. The
subject is the lane's IRI, chosen by whoever sets the lane up (for example `urn:kton:lane:<name>`). A changed lane
is a new claim that replaces the previous one (ADR-013 A5). Fields:

| field | type | required | what it says |
|---|---|---|---|
| `session` | string | yes | the session's name in the session module (the `hole` of its `session.wake` rules) |
| `key` | string | yes | the key id the lane signs with (16 hex, as in `keys/<id>.pub`), not a label: a label is a reader's configuration |
| `branch` | string | yes | the git branch the lane writes on. Its scope is that branch's scope (ADR-031 rule 1) |
| `rules` | ref | no | the scope (seed id) that holds the lane's listen rules. The rules stay listen@1 `listen-rule` claims about the session (SPEC §12.7); the lane claim only says where they are |
| `areas` | string | yes | comma-separated area names; an area name holds no comma. A thread opened in one of them is the lane's |
| `state` | enum `open`, `closed` | no | `closed` ends the lane (MODEL rule 6); absent means open |
| `note` | string | no | free text |

Machine-local details are not part of the claim and stay unsigned in the session module instance's `config.json`:
the folder, the tmux server, the program's session ids and the environment. The lane claim says what other people
need to know about a lane. The config says how one machine runs it.

**Queries** (columns named here; the package's own README is normative once it exists):

| query | binds | answers |
|---|---|---|
| `lanes` | `$TIER` (optional) | every current lane claim (not replaced): lane, session, key, branch, rules, areas, state, s, by, byTier, when |
| `lane` | `$SESSION` or `$KEY` | the one current lane claim of a session or key (the session module's read) |
| `routes` | `$AREA` | the open lanes whose `areas` contain it as a whole name: the list is split at commas and spaces are trimmed, so `review` does not route to a lane with `review-ui`. Two lanes are two rows (a clash); no lane is an empty answer (a gap). Neither is resolved by order |

**Who signs.** The person who sets lanes up signs with a person key: the workgroup's lead. A lane does not declare
itself, because routing is somebody else's statement about it (the reason lanes-vocabulary gave for
`isResponsibleFor`, kept). The package hard-codes no signer and no scope label. A reader counts a lane claim when a
key of its trust tiers signed it, which is the reader's `cockpit.config.json`, and the queries take `$TIER` to
narrow that to the lead's tier. This replaces "the signer of the seed labelled `lanes`". Nothing is gated (MH
02.12.): a session that signs off its lane's branch or key is not refused. The difference shows in the records.

**Where it is written (MODEL `MODEL-branches-scopes-main.md`).** Two options:

- **(a) main's root scope (recommended).** A reader has to find a lane before it knows the lane's branch. A claim
  on that branch cannot tell anyone to read the branch. Main's root scope is where MODEL already puts what is
  common and signed by the lead: read lists (rule 5, D5) and lane closings (rule 6). One writer (the lead) writes
  rarely, so D2's common-scope push lock is not stressed. From a checkout of main this needs nothing new. From any
  other checkout it needs D2's common-scope writer (not built yet).
- **(b) the lane's own branch scope**, signed by the lane's key. This is self-declared, so it needs a read list to
  be found at all, and it has the lane assign its own areas. Not recommended.

**Who reads it:**

- **The session module** (cockpit-runtime): asks `lane` by name for each session it runs. It never names the
  lane predicate (PRINCIPLES.md 4), and it asks the named query through the cockpit's Go API, as any package query
  is asked. The session module's SPEC section (SPEC §12.9, planned in ADR-033) says this, written with
  cockpit-runtime:
  1. **Where it asks.** One session home runs sessions in many folders, so the instance's `config.json` names the
     repository (or registry source) whose `lane` query it asks. This is a machine-local pointer, for example
     `"lanes": "<repo dir>"`.
  2. **Branch: verified, never checked out.** The module checks that the session's folder is on the lane's
     branch and refuses to start otherwise. It never checks out, because a checkout under a working lane can lose
     its work.
  3. **Key.** The key is handed to the program through the session's environment (#655), using the cockpit's
     existing key selection. There is no new mechanism.
  4. **Closed.** With `state closed`, start and wake refuse with `session.closed`. The module does not stop a
     session that is already running.
  5. **Read each time, no fallback.** The claim is read at every start and every wake, never cached. When the
     query cannot be answered (the repository is missing, the package is not admitted), the module refuses with
     that reason. It does not fall back to `config.json`, so a lane never runs unsigned.

  It also learns the scope its listen rules stand in, and the areas whose threads are the session's.
- **Routing**: whoever wakes or lists for a lane asks `routes` with a thread's `area`. That can be a listen rule's
  workflow, threads' `new-for`, or the workbench. `route.py` and the `isResponsibleFor` queries go.
- **The workbench's Sessions**: shows each session's lane (branch, key, areas, open or closed) from `lanes`,
  next to what the session module reports about the running process. Sessions is a composition of the window's
  package (for MH's window that package is ui-dryrun's), not shell code. The shell renders the rows the
  composition gives it (`tree.bySurface`), so it needs no change unless a new column kind is wanted.

### 3. The decisions package: `packages/decisions@1`

A vocabulary over thread messages, predicates under `https://kton.dev/v/decisions/`. A decision is asked on a
thread and answered on it. It is never a message of its own kind.

| template | target, subject | fields | meaning |
|---|---|---|---|
| `proposes` | claim: the thread root (an `opens`) | `title`, `text`, `why`, `options` (JSON array of `{id, label, consequence}`) required; `recommended` (an option id), `decider` (a key id; whoever may decide when it is not the reader's person tier), `fullText` | a decision someone has to take, on this thread |
| `decides` | claim: the proposal | `outcome` (enum `https://schema.org/AcceptAction`, `https://schema.org/RejectAction`, `https://kton.dev/v/decisions/Modified`) required; `choice` (option id), `text`, `via` (the surface that signed), `thread` (ref: the thread root) | the answer to the proposal |
| `withdraws` | claim: the proposal | `text`, `thread` (ref) | the proposer takes the proposal back; it is no longer open |

**`answers` is the relation, not a fourth template.** `decides` and `withdraws` answer the proposal that is their
subject, and the queries return that subject in a column named `answers`, as lanes-vocabulary's
`decides.answers` field did. A reply that is not a decision is a threads `posts`, and the end of the discussion is
a threads `closes`. That keeps threads the one message model.

**Controls.** decides and withdraws both answer a proposal, so "the control of kind `decision`" alone would be
ambiguous. decisions@1 declares exactly one control of kind `decision`: `decide`, signing `decides`, the template
with the `outcome` field. Withdrawing is a control of kind `record` (control `withdraw`, signing `withdraws`): ktonpkg knows only the
kinds `decision` and `record` (MH 15.12., kton-coordination 287aba49). A window finds the decide control by its kind and needs no template name.

**Named queries.** These are the names the workbench asks today (`controller.ts:147`, column lists in
`controller.ts:54-61`):

| query | owner | columns |
|---|---|---|
| `proposals` | decisions@1 | msg, thread, area (the thread's `area`, read as `lab:area` without naming threads' predicate), title, text, why, options, recommended, decider, from, fromTier, s, when; a withdrawn proposal is left out |
| `decides` | decisions@1 | d, answers, outcome, choice, text, s, by, byTier, when |
| `messages` | threads (next revision) | msg, kind, area, title, text, why, from, fromTier, s, when; optional answers, about, closes, evidence |
| `answers` | threads (next revision) | d, answers, outcome, text, s, by, byTier, when: the closing claims (`closes`) |

decisions@1 also brings `open` (`$TIER`: proposals no signer of that tier decided, oldest first; today's
`decisions-open`, without the `lanes` seed) and `decided` (decisions taken with their proposal, newest first;
today's `decisions-closed`) for the command line. Which decision counts (a person's, a tier's) stays the reader's
call, as the workbench decides today with `personTiers`. The package decides nothing.

**Where decisions are written.** A proposal is written in the proposer's own scope, on its branch, with its
thread. A decision is written in the decider's own scope. Readers reach both through the read list. Writing
decisions into a common scope on main (D2), for one ordered and complete decision log, is possible later and
needs no change to the package.

### 4. Folder, revisions, neutrality

- Both packages live in `packages/lane@1/` and `packages/decisions@1/` at the repository root (ADR-033 section
  1.3; listen@1 moves to `packages/listen@1` the same way). Each is a `kton-package/1` built with ktonpkg, sealed,
  signed with a kton-cockpit package key, and admitted with `claims.allowedPackages`.
- They are neutral like listen@1: predicates under `https://kton.dev/v/…`, no person names, no product or
  company, nothing specific to one workgroup. No seed label `lanes`, no fixed lead, no fixed area names. Examples
  and walkthroughs use made-up lanes.
- They ship as files, not compiled in, so no build carries them by default (PRINCIPLES.md 1 and 4). The `lanes`
  preset (ADR-033) is where they are expected, without being required.

### 5. What each owner does

- **kton-cockpit:** builds `packages/lane@1` and `packages/decisions@1` with walkthroughs, and adds the SPEC note
  (SPEC §8.11, marked proposed). Each package is its own PR.
- **cockpit-runtime:** the session module reads `lane` by name (section 2, points 1–5: a repository pointer
  in `config.json`, the branch verified and never checked out, the key through the session env (#655),
  `session.closed`, read at every start and wake with no fallback). It keeps only machine-local data in
  `config.json`: the lanes repository pointer, folders, tmux, program session ids and env. SPEC §12.9 for the
  session module says this. The workgroup package's wake rules name the lane's
  rules scope.
- **ui-shell (follow-up, theirs):** drops the hard-coded names in `controller.ts:147-150`. The queries become the
  packages' named queries: `decisions/proposals`, `decisions/decides`, `threads/messages`, `threads/answers`, each
  qualified when a collision makes that necessary (SPEC §8.1). The decide control is decisions@1's `decide`
  control (kind `decision`, section 3). `decisionTemplates` comes from the packages' controls of kind `decision`,
  not from a list. In `area.ts:1120` the `/(^|-)decides$/` test goes: the one control of kind `decision` in a
  package whose review view applies is the decision control, whatever its template is called. A `withdraw`
  control is not a decision. The answer control replaces `done` with two threads templates, so the Answer dialog
  offers a choice the person makes: reply (`posts` with `kind=answer`) is the default, and end the thread
  (`closes`) is the other choice. The dialog's wording is ui-design's.
- **The owner of each window package (theirs):** composes Sessions from lane@1's `lanes` (section 2). For MH's
  window that is ui-dryrun.
- **kton-coordination (theirs):** moves the lanes from lanes-vocabulary to lane claims and threads, and retires
  `add-lane`, `areas`, `route.py`, `./decide` and `decisions.py` as each lane moves (MH 1–3).

### 6. Moving over

Lanes move one at a time. While some still write lanes-vocabulary messages and others write threads, a window
admitting only the new packages would show half the inbox and half the decisions. MH 15.12.: the reading of the old
vocabularies lives in kton-coordination's own package revisions (lanes-vocabulary's `proposes`/`decides`/`withdraws`,
`requests`/`announces`/`blocks`/`done`, `isResponsibleFor`), which a window admits beside the neutral ones until
kton-coordination has moved every lane. lane@1, decisions@1 and the neutral threads revision read only their own
terms, so `packages/` is neutral from its first revision. Old claims are never rewritten.

## Consequences

- One message model: the workbench's inbox, Home and decisions read threads and decisions@1. Nothing reads
  lanes-vocabulary once the lanes have moved.
- A lane is one signed statement a reader can query. The session module's `config.json` keeps only what is local
  to a machine.
- The trust root of routing moves from "the signer of the seed labelled `lanes`" to the reader's trust tiers, as
  for every other claim. No new trust logic is added.
- decisions@1's queries read the thread's `area` as the projection's field term (`lab:area`), so they do not name
  threads' predicate IRI. They work over any thread root that has an `area`.
- Existing decisions in lanes-vocabulary (its `decides`, in its own namespace) are not rewritten. They stay
  readable through lanes-vocabulary's own queries for as long as it is admitted.

## Open questions for MH (answered 15.12., see Status)

1. **Threads' namespace and owner.** threads@11 uses its own namespace, which is not neutral, and is
   kton-coordination's.
   ADR-033 section 1.3 moves it into `packages/` beside lane@1 and decisions@1, but a neutral package folder should
   not carry predicates from a non-neutral namespace. Options: (a) a neutral threads revision under `https://kton.dev/v/threads/`,
   owned by kton-cockpit, whose queries also read the old IRIs while existing threads are still in use
   (recommended); (b) threads stays a package in its own namespace, outside `packages/`, and only lane@1 and decisions@1 are
   neutral.
2. **Do the lane claims double as the read list (MODEL D5)?** If a reader on main reads the branch of every open
   lane claim it trusts, D5's signed read list needs no template of its own for lanes. Recorder users would still
   need one. Recommended: yes for lanes.
3. **Move at once, or read both for a while (section 6)?** Reading both shows every lane's messages during the
   move, but for one revision it puts IRIs from non-neutral namespaces into packages that are otherwise neutral. Moving every lane at
   once keeps the packages neutral from the start, but every lane has to switch on the same day. Recommended:
   read both, in revisions marked transitional, and drop the old reading in the next revision.
