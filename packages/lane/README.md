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
| `key` | string | yes | the key id the lane signs with, 16 hex |
| `branch` | string | yes | the git branch the lane writes on |
| `rules` | ref | no | the scope (seed id) holding the lane's listen rules |
| `areas` | string | yes | area names, comma-separated; a name holds no comma, spaces around it are ignored |
| `state` | enum `open`, `closed` | no | `closed` ends the lane; absent is open |
| `note` | string | no | free text |

Whoever sets lanes up signs them. The package names no signer: a reader counts a lane claim a key of its trust
tiers signed, and `TIER` narrows each query to one tier's signers.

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
lane's `areas` as a whole name (`via` = `area`), or when its `to` names the lane's key by key id or by the label the
reader's trust configuration gives that key (`via` = `to`). It is new until the lane's key signs anything on that
thread later (claim times are whole seconds), and the lane's own messages are never new. `closed` is true when a
claim about the root carries an `outcome` (a threads `closes`). `when` is the signing time: every row is unhandled,
however old it looks.
