# decisions@1

Revision 2 adds the query `withdrawals`, a column `type` to every query, and declares that `decides` and `withdraws`
answer `proposes` (the template field `answers`); the controls are those of revision 1.

Revision 3 counts a person's linked keys as the decider: in `open` and `decided` (`byDecider`) a proposal that names
its `decider` is decided by a `decides` of that key or of any key linked to it by member@1 (revision 2, template
`key`): both keys signed the link, neither withdrew it, and the key is the linked one (the decider's key names it,
it names the decider's key). A one-sided link, a withdrawn one, or a link the other way round decides nothing.
Without member@1 installed no key is linked and the queries answer as before. In revision 3 the link is read as it
stands when the query runs: a link withdrawn later no longer counts for a decision taken while it stood.

Revision 4 reads the link as it stood when the `decides` was made: both keys' `key` claims created no later than the
`decides` (`dct:created`), and neither withdrawn or replaced by a claim created no later than it. A link withdrawn
later (by the person or by the key) does not reopen the proposal and leaves `byDecider` true; a link withdrawn
before the `decides`, or made after it (by either key), decides nothing. Claim times are whole seconds: a claim in
the same second as the `decides` counts as made before it, a withdrawal included.

Revision 5 orders `proposals`, `decides`, `open` and `withdrawals` newest first, as `decided` already was (they were
oldest first), so a reader that cuts the rows at a limit keeps the newest. Templates and controls are those of
revision 4.

A decision asked on a thread and answered on it (ADR-035 section 3). Predicates `https://kton.dev/v/decisions/<template>`.
A proposal is a message on a thread; a decision and a withdrawal answer the proposal that is their subject, and
the queries return that subject in the column `answers`. A reply that is not a decision is a threads `posts`; the
end of the discussion is a threads `closes`.

## Templates

| template | target, subject | fields |
|---|---|---|
| `proposes` | claim: the thread root (an `opens`) | `title`, `text`, `why`, `options` (a JSON array of `{id, label, consequence}`) required; `recommended` (an option id), `decider` (a key id: only that key's `decides`, or from revision 3 a key's linked to it (from revision 4: linked when the `decides` was made), closes it in `open`), `fullText` |
| `decides` | claim: the proposal | `outcome` required, one of `https://schema.org/AcceptAction`, `https://schema.org/RejectAction`, `https://kton.dev/v/decisions/Modified`; `choice` (an option id), `text`, `via` (the surface that signed), `thread` (ref: the thread root) |
| `withdraws` | claim: the proposal | `text`, `thread` (ref). Counts only when the proposal's own signer signed it |

## Controls

| control | kind | signs |
|---|---|---|
| `decide` | `decision` | `decides`: the one control of kind decision, so a window finds it by its kind |
| `withdraw` | `record` | `withdraws`: not a decision (ktonpkg knows the kinds decision and record only) |

Both act on the claim in view (`about: subject.claim`), the proposal. From revision 2 the templates they sign say
`"answers": "proposes"` (ktonpkg's template field `answers`), so a window can tell from the package that `decide` is
the decision control for a proposal: the control of kind `decision` whose template answers the claim's template.

## Queries

| query | binds | columns |
|---|---|---|
| `proposals` | none | msg, thread, area (the thread's `area`, read as the field term `lab:area`), title, text, why, options, recommended, decider, from, fromTier, s, when, fullText: newest first. A proposal its own signer withdrew is left out; a decided one stays |
| `decides` | none | d, answers (the proposal), outcome (an IRI), choice, text, s, by, byTier, when, thread, via: every `decides`, newest first |
| `open` | `TIER` (optional) | as `proposals` without fullText: proposals not withdrawn and not decided, newest first. A proposal naming a `decider` is decided only by that key's `decides` or, from revision 3, a linked key's (from revision 4: linked when it decided), whatever `TIER` says; one naming none, by any signer of `TIER` (unbound: of any tier) |
| `decided` | none | d, answers, title (the proposal's), outcome, choice, text, by, byTier, byDecider, s, when, thread, area, proposedBy, proposed: every decision with its proposal, newest first. `byDecider` is true when the proposal names a decider and this is that key's decision (from revision 3: or a linked key's; from revision 4: linked when it decided), false when it is another key's, empty when it names none |
| `withdrawals` | none | d, answers (the proposal), title (the proposal's), text, s, by, byTier, when, thread, byProposer: every `withdraws`, newest first. `byProposer` is true when the proposal's own signer withdrew it (only such a withdrawal counts in `proposals` and `open`), false when another key did, empty when its subject is no proposal |

Revision 2: every query also returns `type`, the predicate IRI of the row's claim (`proposals`, `open`:
`https://kton.dev/v/decisions/proposes`; `decides`, `decided`: `…/decides`; `withdrawals`: `…/withdraws`), which a
slot entry's `when.type` matches.

Which decision counts (a person's, a tier's) is the reader's call: the package decides nothing.
