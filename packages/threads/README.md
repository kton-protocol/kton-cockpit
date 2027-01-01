# threads@1

Revision 2 adds the controls `reply` and `end`, and a column `type` to every query whose rows are claims (below);
templates are those of revision 1. Revision 3 makes `reply` and `end` of kind `decision` (they were `record`):
templates and queries are those of revision 2. Revision 4 orders `messages`, `answers` and `threads` newest first
(they were oldest first), so a reader that cuts the rows at a limit keeps the newest; `thread` stays oldest first, a
thread read in order. Templates and controls are those of revision 3.
Revision 5 adds the queries `open` (the messages still open, `AREA` optional) and `answers-since` (the answers to
one key's requests after a time), so a window reads what it shows rather than every message; templates, controls
and the other queries are those of revision 4. Where decisions@1 is admitted too, both bring an `open`: ask them
as `threads/open` and `decisions/open`.
Revision 6 makes `answers-since` fast: the same rows and columns, but in a registry of a few thousand claims it took
longer than the 30 s an ask may run, and now takes about a second. Everything else is that of revision 5.

The one message model (ADR-035 section 1): a thread is opened in an area (`opens`), owned (`takes`, `hands`), talked on
(`posts`), parked (`waits`, `resumes`) and ended (`closes`). Other packages' messages join a thread through a
`ref` field named `thread` (decisions@1 does). Predicates `https://kton.dev/v/threads/<template>`. This is the
neutral revision of the earlier threads package: the same templates and queries under kton.dev, read only
under their own predicates. Claims signed under the earlier predicates are read by that package's own revisions.

Changes against the earlier package: `opens.window` is optional and `opens` takes an optional `why`; the queries
`messages` and `answers` are new; `threads` returns an empty `window` for a thread opened without one. `lists`
(the template and its query: one team's product lists, not a thread) is not in this package and stays in that
team's own package. `new-for` moved to lane@1, where it is found from the lane claim instead of a key-label
convention.

## Templates

| template | target, subject | fields | meaning |
|---|---|---|---|
| `opens` | either: a scope seed, a step, a file | `title`, `area` required; `text`, `why`, `window` (ISO 8601 duration), `ref` (`<repo>@<40-hex>`) | a new thread; its claim id is the thread |
| `takes` | claim: the thread root | `as` (role) required; `note` | the signer owns the thread in that role, until the next `takes` |
| `hands` | claim: the thread root | `to` (key label) required; `as`, `note` | offers it on; open until `to` takes it |
| `posts` | claim: the thread root | `text` required; `to`, `kind` (question, answer, info), `title`, `cites` (ref) | a message on the thread |
| `waits` | claim: the thread root | `on` required; `note` | the thread waits; ends with a later `takes`/`closes` by anyone or `hands`/`resumes` by the waiting signer |
| `resumes` | claim: the thread root | `note` | ends the signer's own waiting |
| `closes` | claim: the thread root | `outcome` required; `text`, `ref` | the thread is done |
| `reviews` | claim: the thread root | `verdict` (accept, changes, reject), `ref` required; `as`, `text`, `replaces` (ref) | a review of what `ref` names |

## Controls (revision 2; of kind `decision` from revision 3)

| control | kind | signs | input |
|---|---|---|---|
| `reply` | `decision` | `posts` with `kind` fixed to `answer` | `text` required |
| `end` | `decision` | `closes` | `outcome` required; `text` |

Both act on the claim in view (`about: subject.claim`), the thread root: the Answer dialog's two choices (ADR-035
section 5), reply the default. The input is JSON Schema (ktonpkg's verticle profile); a field it fixes is a
`const`, which the host fills and the person does not type.

Both are of kind `decision` because a window picks the key by a control's kind: a `record` is signed with the
window's agent key, without a dialog; a `decision` with the person's key, through the sign dialog. A person's reply
and the end of a thread are the person's own statement, so they carry the person's key (revision 2 had them as
`record`). They do not decide a proposal: `posts` and `closes` declare no `answers`, so a window that takes the
control named by the applying view's entry, else the decision control whose template answers the claim's
template, finds decisions@1's `decide` for a proposal and offers `reply` and `end` only as the Answer dialog's
choices.

## Queries

| query | binds | columns |
|---|---|---|
| `messages` | none | msg, kind (the predicate), thread, area, title, text, why, to, postKind, from, fromTier, s, when, about, answers (the thread, for a post of kind answer), closes (the claim that closed the thread), evidence (a post's `cites`): every `opens`, `posts` and `waits`, newest first |
| `answers` | none | d, answers (the thread root), outcome, text, ref, s, by, byTier, when: every `closes`, newest first |
| `open` | `AREA` (optional) | as `messages`: every `opens`, `posts` and `waits` that no `closes` ends (none about the message, none about its thread's root), newest first; with `AREA`, only those whose thread's area is it. `closes` stays empty (revision 5) |
| `answers-since` | `ME` (a key id or agent IRI), `SINCE` (an `xsd:dateTime`, typed or plain) | d, answers (the request), closes, from, fromTier, s, when, text, area, thread, kind (`posts` or `closes`): every `posts` of kind answer on a thread whose root `ME` signed, and every `closes` about a message (`opens`, `posts`, `waits`) `ME` signed, made after `SINCE`, newest first. For a `closes` row `closes` is the message it ends, as `answers` is; for a reply it is empty. `ME`'s own rows are listed too (revision 5) |
| `threads` | none | thread, title, area, window, ref, opener, opened, owner, ownerAs, taken, handedTo, handedAs, waitingOn, last, closed: every thread, newest opened first |
| `thread` | `THREAD` as an IRI (`--bind-iri THREAD=sha256:<64 hex>`) | c, kind, from, when, as, to, title, text, outcome, on, verdict, ref, replaces, cites, template; one `no-such-thread` row when the root opens no thread |
| `addressed` | `TO` (a key label) | c, kind, thread, from, when, handled, closed, text |

Revision 2: `messages`, `answers`, `threads`, `thread` and `addressed` also return `type`, the predicate IRI of the
row's claim (`thread`'s `no-such-thread` row has none), which a slot entry's `when.type` matches.

`s` is the signer's IRI (`https://kton.dev/agent/<keyid>`), `from`/`by` its label and `fromTier`/`byTier` its trust
tier, from the reader's `cockpit.config.json`. Claim times are whole seconds: two claims in one second have no order.
