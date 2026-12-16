# member@1

A member of a workgroup and the branch they write on: the read list for recorder users, as lane@1's claims are
the read list for lanes. Each member signs one claim; a reader reads every member claim a key of its trust tiers
signed, and no separate list is signed anywhere. Predicate `https://kton.dev/v/member/member`.

From revision 2 a person's several keys (a person key, a lead key, an agent key) can be linked, so a reader can ask
which keys are one person: the template `key` (predicate `https://kton.dev/v/member/key`) and the query `keys`. A
link counts only when both keys signed it; it is traceability by keys and nothing more.

## Template `member`

Target either; the subject is the member's own person IRI, the signing key's agent IRI
`https://kton.dev/agent/<keyid>`. `replace: previous`: a changed membership is a new claim by the same signer
about the same subject, and it replaces the previous one.

| field | type | required | what it says |
|---|---|---|---|
| `branch` | string | yes | the git branch the member writes on |
| `state` | enum `active`, `left` | no | `left` ends the membership; absent is active |
| `note` | string | no | free text |

## Template `key` (revision 2)

Target either; the subject is the linked key's agent IRI `https://kton.dev/agent/<keyid>`, and `person` names the
key that names the person. Both keys sign the same statement, "the subject is a key of `person`": the person's key
(the signer is `person`) says the subject is one of its keys, and the subject's key (the signer is the subject) says
it is a key of that person. Either alone is no link; a claim by any third key is never read. `replace: previous`: a
changed link is a new claim by the same signer about the same key, and it replaces the previous one, so a key that
names another person stops being the first one's.

| field | type | required | what it says |
|---|---|---|---|
| `person` | string | yes | the key id (16 hex, case-insensitive) of the person's key, as `decider` and `lane`'s `key` name a key |
| `state` | enum `active`, `withdrawn` | no | `withdrawn` ends the link from this signer's side; absent is active |
| `note` | string | no | free text |

```sh
cockpit say key https://kton.dev/agent/<agent keyid> person=<person keyid>              # with the person key
cockpit say key https://kton.dev/agent/<agent keyid> person=<person keyid> --as agent   # with the agent key
```

## Queries

| query | binds | columns |
|---|---|---|
| `members` | `TIER` (optional) | signer (the signer's IRI), branch, state (`active` when absent), tier, by (the signer's label), member (the subject), note, when, c (the claim): every current claim a member signed about itself. A claim about another key's IRI is not a membership and is left out |
| `member` | `KEY` (16 hex, case-insensitive), `TIER` (optional) | as `members`: the current claim that key signed |
| `keys` | `PERSON` (16 hex, case-insensitive; optional) | person (the person key's IRI), key (a key's agent IRI), keyid (its 16 hex), via (`self` or `link`), tier and by (the key's tier and label), note, when, link (the person's claim), back (the key's claim): first the person's own key (`via` `self`, no claims), then each key both sides linked with a current `key` claim, neither `withdrawn`. Unbound, every such link of every person and no `self` rows |

A window reads the keys of the person whose key it holds with
`cockpit ask sparql --name keys --bind PERSON=<person keyid>` (MCP `cockpit_ask` with `query: sparql`, `name: keys`,
`bind: {PERSON: …}`) and counts every `key` of the answer as that person.
