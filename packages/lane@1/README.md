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
