# member@1

A member of a workgroup and the branch they write on: the read list for recorder users, as lane@1's claims are
the read list for lanes. Each member signs one claim; a reader reads every member claim a key of its trust tiers
signed, and no separate list is signed anywhere. Predicate `https://kton.dev/v/member/member`.

## Template `member`

Target either; the subject is the member's own person IRI, the signing key's agent IRI
`https://kton.dev/agent/<keyid>`. `replace: previous`: a changed membership is a new claim by the same signer
about the same subject, and it replaces the previous one.

| field | type | required | what it says |
|---|---|---|---|
| `branch` | string | yes | the git branch the member writes on |
| `state` | enum `active`, `left` | no | `left` ends the membership; absent is active |
| `note` | string | no | free text |

## Queries

| query | binds | columns |
|---|---|---|
| `members` | `TIER` (optional) | signer (the signer's IRI), branch, state (`active` when absent), tier, by (the signer's label), member (the subject), note, when, c (the claim): every current claim a member signed about itself. A claim about another key's IRI is not a membership and is left out |
| `member` | `KEY` (16 hex, case-insensitive), `TIER` (optional) | as `members`: the current claim that key signed |
