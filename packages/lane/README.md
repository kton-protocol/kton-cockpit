# lane@1

A lane as one signed claim (ADR-035 section 2): its session, the key it signs with, the branch it writes on, where its
listen rules are and which areas' threads are its. Predicate `https://kton.dev/v/lane/lane`.

## Template `lane`

Target either; the subject is the lane's IRI, chosen by whoever sets the lane up (for example
`urn:kton:lane:<name>`). `replace: previous`: a changed lane is a new claim by the same signer about the same lane,
and it replaces the previous one.

| field | type | required | what it says |
|---|---|---|---|
| `session` | string | yes | the session's name in the session module |
| `key` | string | yes | the key id the lane signs its claims with, 16 hex: its claims key (below) |
| `branch` | string | yes | the git branch the lane writes on |
| `rules` | ref | no | the scope (seed id) holding the lane's listen rules |
| `areas` | string | yes | area names, comma-separated; a name holds no comma, spaces around it are ignored |
| `state` | enum `open`, `closed` | no | `closed` ends the lane; absent is open |
| `note` | string | no | free text |

**`key` is the claims key.** A checkout has two keys (`cockpit keygen <name>`): `<name>.pub` signs records
(`publish`), `<name>-claims.pub` signs claims (`say`). A lane's messages are claims, so `key` is the key id of
`<name>-claims.pub`, the one `cockpit trust list` prints beside that file:

```sh
cockpit trust list
```

`new-for` compares it with the signers of the claims on a thread. With the records key there, the lane's own
claims are not its own: they are listed as new for it, nothing it says on a thread marks the thread handled, and a
`to` naming its claims key does not reach it. The session module compares `key` with the claims key of the session's folder (`.kton/local/identity.json`) and reports a
difference as `⚠ key` in `session list` and `session lanes` (SPEC §12.9); it does not refuse.

Its listen rules (`rules`) are listen@1 rules about the session; the per-area and the addressed form are in
[listen@1's README](../listen/README.md#rules-that-wake-a-lanes-session).

Whoever sets lanes up signs them. The package names no signer: a reader counts a lane claim a key of its trust
tiers signed, and `TIER` narrows each query to one tier's signers.

## Template `read` (revision 6)

Target claim; the subject is one message, by its claim id. The signer has read it and answers it no further. Field `note`
(optional). `new-for` never lists a `read` as a message.

## Queries

| query | binds | columns |
|---|---|---|
| `lanes` | `TIER` (optional) | lane, session, key, branch, rules, areas, state (`open` when absent), s, by, byTier, when, c (the claim), note: every current claim (none of its signer's later claims replaces it) |
| `lane` | `SESSION` or `KEY` (case-insensitive), `TIER` (optional) | as `lanes`: the current claim of one session or key. More than one row is more than one current claim; nothing bound is no row |
| `routes` | `AREA`, `TIER` (optional) | lane, session, key, branch, areas, s, by, byTier, when, c: the open lanes listing `AREA` as a whole name (`review` does not route to `review-ui`). Two rows are a clash, no row a gap |
| `new-for` | `SESSION` or `KEY`, `TIER` (optional) | c, kind, thread, area, via, to, from, s, when, closed, text, lane, key: what is new for the lane, newest first (below) |

`new-for` starts from the lane's current, open claim (narrowed to `TIER`'s signers when bound) and its `key`. A
message is a thread's root (a claim with an `area`), a claim about the root, or a claim naming the root in a field
`thread`; the query names no threads predicate. A message is the lane's when its thread's `area` is one of the
lane's `areas` as a whole name (`via` = `area`), when its `to` names the lane's key by key id or by the label the
reader's trust configuration gives that key (`via` = `to`), or, from revision 4, when the lane's key signed the
thread's root and another key the message (`via` = `opened`): an answer on a thread the lane opened, in any area and
without `to`, as listen@1's `on-about-signer` rule wakes the lane for it. It is new until the lane's key signs anything on that
thread later (claim times are whole seconds; from revision 6 another rule, below), and the lane's own messages are never new. `closed` is true when a
claim about the root carries an `outcome` (a threads `closes`). `when` is the signing time: every row is unhandled,
however old it looks. From revision 2 a listen@1 `listen-ran` about the root is never listed: it is a listener's
record that it ran a rule for the message (one per wake), not a message. From revision 3 a `listen-ran` signed by the
lane's own key (a listener signing as the lane) is not the lane answering either: only the lane key's other claims
on the thread make a message handled. Revision 4 (`sha256:e950db61eb25c84fff6f4419a7715d1ee11ef00fa6a9ae0b60365bbf219c0cae`, sealed by
`sha256:ca2d88dac78ee610c086b134254c8b73e3ff5d335425451f8ec7687a4ce8225a` at head
`sha256:f490e89ad75550f2e0121b164a4cc494812147c977bba92dad50a58c65496511`) adds `via` `opened`. From revision 5 `new-for` also lists a
message's `title` (before `text`), so a question asked only in an `opens`'s title reaches the lane in the rows.
Revision 5 (`sha256:3c7ab7d74b5e6a36218df8fba0a9bc5545a7db1bd9810d5c7c5eb49755c294e4`, sealed by
`sha256:297f8a6b4aebc010baa6c17bba3b2ee6ffae057e488a11059b1d58133b0c3478` at head
`sha256:4afc4a03f9d2674153443e27239a062ec80f07dd1b4584f34d6b30d4f86fa9ee`) adds `title`.

### One answer, one message (revision 6)

Up to revision 5 anything the lane said on a thread hid every message signed before it. A message that arrived while the
lane was working was hidden by the lane's own next post, and the lane never saw it. From revision 6 a message stops
being new when the lane handled that message:

- its answer cites it: `cockpit say posts <thread> "text=…" kind=answer cites=<c>`, with `c` as `new-for` prints it;
- a claim of the lane is about it, as a `decides` is about its proposal;
- the lane marked it read, because it needs no answer or was answered in another way: `cockpit say read <c>`;
- it is a thread's root, and the lane said anything on that thread.

A lane takes this up with its first `read`. Sign one per lane, right after revision 6 is installed or the lane is set up,
in the lane's own folder: `cockpit say read <c>`, with the `c` of its own lane claim (the query `lane`). It needs no message
yet. A lane that only cites and never signs a `read` still loses messages. Messages signed before the first `read` keep the
old rule, so no old message comes back. An answer without `cites` leaves its message new: it is listed again, not lost.

Installing `packages/lane@1` installs revision 6 (its ids are in [the packages' README](../README.md)).
