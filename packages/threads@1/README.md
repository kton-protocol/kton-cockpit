# threads@1

The one message model (ADR-035 section 1): a thread is opened in an area (`opens`), owned (`takes`, `hands`), talked on
(`posts`), parked (`waits`, `resumes`) and ended (`closes`). Other packages' messages join a thread through a
`ref` field named `thread` (decisions@1 does). Predicates `https://kton.dev/v/threads/<template>`. This is the
neutral revision of the earlier threads package: the same templates and queries under kton.dev, read only
under their own predicates. Claims signed under the earlier predicates are read by that package's own revisions.

Changes against the earlier package: `opens.window` is optional and `opens` takes an optional `why`; the queries
`messages` and `answers` are new; `threads` returns an empty `window` for a thread opened without one.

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
| `lists` | file: the list file | `product`, `kind` (bug, rfc, bug-rfc) required; `title`, `text`; `replace: previous` | signs a list file as a whole |

## Queries

| query | binds | columns |
|---|---|---|
| `messages` | none | msg, kind (the predicate), thread, area, title, text, why, to, postKind, from, fromTier, s, when, about, answers (the thread, for a post of kind answer), closes (the claim that closed the thread), evidence (a post's `cites`): every `opens`, `posts` and `waits`, oldest first |
| `answers` | none | d, answers (the thread root), outcome, text, ref, s, by, byTier, when: every `closes`, oldest first |
| `threads` | none | thread, title, area, window, ref, opener, opened, owner, ownerAs, taken, handedTo, handedAs, waitingOn, last, closed |
| `thread` | `THREAD` as an IRI (`--bind-iri THREAD=sha256:<64 hex>`) | c, kind, from, when, as, to, title, text, outcome, on, verdict, ref, replaces, cites, template; one `no-such-thread` row when the root opens no thread |
| `addressed` | `TO` (a key label) | c, kind, thread, from, when, handled, closed, text |
| `new-for` | `LANE` (the common start of a lane's key labels, with its trailing dash) | c, kind, thread, to, from, when, closed, text |
| `lists` | none | c, product, kind, title, file, from, when, replaces, text |

`s` is the signer's IRI (`https://kton.dev/agent/<keyid>`), `from`/`by` its label and `fromTier`/`byTier` its trust
tier, from the reader's `cockpit.config.json`. Claim times are whole seconds: two claims in one second have no order.
