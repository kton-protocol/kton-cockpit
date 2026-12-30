# listen@1

The listener's two words (module `listen`, [ADR-026](../../docs/decisions/adr-026-a-listener-runs-a-workflow-on-a-claim.md),
SPEC §12.7): a rule, and the link from a run back to the rule and the claim that started it. The module brings no
template; it finds `listen-rule` and `listen-ran` by name in an installed, allowed package. listen@1 is the
kton-neutral one kton-cockpit ships. Predicates under `https://kton.dev/v/listen/`.

Package `sha256:09d72a545103e3958182a1e9024136f9dc7e23dd660bc232bf2d1e8bc15cc9de`. Revision `1`
(`sha256:5d73fe1d2911c1afa14e6a901a1bb7a713766ff52832ee09ba764d1a75174466`), sealed by
`sha256:8adc5b7bda02d3e21a1aa63ef8c9dffd5a84b737beebbb52b49bb07444fc7998` at head
`sha256:53e2c578f5d2ebd5010bc6fc6e135ea832e5b3833902503e6b948ffcbaf52ce5`; revision `2`
(`sha256:7fd6fd989c6cf9ed1aabf25f19c83e51478996fa2280d3e2e4522afdebd73330`, `listen-ran` gains `result` and
`result-note`, ADR-026 A2), sealed by `sha256:764d55acd61dc861e530233a4cf847c9af14edcdbf5f23ffee7d8d8365af8ad4` at
head `sha256:940a86aaad0ac594b75a030c54827fe112c4ebca3f173b4187645b0564472f73`; revision `3`
(`sha256:4bf0dff0b696b2fff86f8e63e712a9ecb3976ef2c9879a923c746bd396d53fd3`, `listen-rule` gains `on-about-signer`),
sealed by `sha256:87da65ddad72a33a0fd6df91117318b528edc51d918b3453ea9b00a98b7267de` at head
`sha256:0616e0d351588f6751d4990d1702bde59342824cfde774dd11fd35f05e0006f5`; revision `4`
(`sha256:a1b4f7b64747be4baf83633322dd6a293d688fbbcb0643c3aad1d40b6014291d`, `listen-rule` gains `on-about-field` and
`not-signer`), sealed by `sha256:7e7e19464bfd87badaf5c99b57edf2cc4ddb825967ef52984f944a400cc1e5e2` at head
`sha256:610589e58f5cecdc78899b691a8ce9e99505d3b3a5bc902e25877d7906d2ea82`. Installing `packages/listen@1`
installs revision 4.

```bash
cockpit install packages/listen@1 --allow
```

## Template `listen-rule`

Target either; the subject is what the rule is about (for example the workflow it runs, or the session it wakes).

| field | type | required | what it says |
|---|---|---|---|
| `on` | string | yes | the template of the claims the rule fires on |
| `on-field` | string | no | `NAME=VALUE`: narrows to claims whose field NAME has exactly that value, as signed |
| `on-signer` | string | no | narrows to claims of this signer |
| `on-about-signer` | string | no | narrows to claims about a claim this key signed (a thread it opened), not signed by this key themselves (revision 3) |
| `on-about-field` | string | no | `NAME=VALUE`: narrows to claims about a claim whose field NAME has exactly that value, as a trusted key signed it (revision 4) |
| `not-signer` | string | no | leaves out the claims of this signer (revision 4) |
| `workflow` | string | no | the installed workflow it runs |
| `action` | string | no | the module action it runs instead (ADR-026 A1) |
| `hole` | string | no | the workflow's hole it fills |
| `value` | string | yes | what fills it, taken from the claim |
| `state` | enum `on`, `off` | no | `off` turns the rule off |
| `replaces` | ref | no | the rule this one replaces |

## Template `listen-ran`

Target either; the subject is the run's step.

| field | type | required | what it says |
|---|---|---|---|
| `rule` | ref | yes | the rule that fired |
| `claim` | ref | yes | the claim that matched it |
| `workflow` | string | no | the workflow it ran |
| `action` | string | no | the action it ran |
| `joined` | string | no | the run a queued claim joined |
| `result` | ref | no | the claim the workflow's declared result became (revision 2) |
| `result-note` | string | no | why there is no result (revision 2) |
| `state` | enum `succeeded`, `queued`, `failed` | yes | how the run went |

Any package may bring its own `listen-rule` and `listen-ran` instead. Allow only one package that brings them: two
allowed packages with the same template name offer neither under the plain name. listen@1 has no queries;
`cockpit listen rules` and `ask about` read it. [`examples/13-listen`](../../examples/13-listen/) installs it and
runs a workflow on a claim.

## Rules that wake a lane's session

With the session module linked (the `lanes` preset) and named in `claims.allowedModules`, a rule runs the action
`session.wake` (SPEC §12.9): `hole` is the session's name in the session home, `value` is required but not used.
The rules go into a scope `listen.rules` names (here `rules`), the one the lane claim's `rules` points at. A lane (lane@1) is reached four ways, and each needs its own rule,
about the session it wakes:

- **By area.** A thread is opened in an area: threads@1's `opens` carries `area`. One rule per area the lane
  claim lists:

  ```bash
  cockpit say listen-rule urn:kton:session:<session> on=opens on-field=area=<area> action=session.wake hole=<session> value=id --scope rules
  ```

- **Addressed to it.** A `posts` or `hands` names its addressee in `to`:

  ```bash
  cockpit say listen-rule urn:kton:session:<session> on=posts on-field=to=<key label> action=session.wake hole=<session> value=id --scope rules
  ```

- **On its own threads.** An answer on a thread the lane opened usually names no `to`. `on-about-signer` matches a
  `posts` whose thread root (the claim it is about) the lane's key signed, when another key signed the post: the
  lane's own posts on its own threads do not wake it (revision 3). The key is named as `on-signer` names it: its
  keyid, or the name its public key file in the trust tiers gives it (`lane-a-claims` for `lane-a-claims.pub`):

  ```bash
  cockpit say listen-rule urn:kton:session:<session> on=posts on-about-signer=<key name> action=session.wake hole=<session> value=id --scope rules
  ```

- **On the threads of its area.** A post on a thread does not repeat the thread's `area`. `on-about-field` reads it
  from the claim the post is about, so the lane is also woken for the posts others write on a thread of its area;
  `not-signer` leaves out the lane's own (revision 4). One rule per area:

  ```bash
  cockpit say listen-rule urn:kton:session:<session> on=posts on-about-field=area=<area> not-signer=<key name> action=session.wake hole=<session> value=id --scope rules
  ```

  Two things to do in this order. First update the cockpit of every listener that follows these rules to v0.5.48 or
  later: an older one does not know the two fields and takes the rule for `on=posts` alone, so it wakes the lane on
  every post, the lane's own too. Safer still, sign these rules into a scope of their own (say `rules-area`) and name
  that scope in `listen.rules` only on machines that are updated: an older listener then never reads them. Then expect
  wakes for older posts: a new rule applies to every claim since the listener's start. Unless they should wake the
  lane, start the listener with `--since now` before you sign the rules, and keep `--since now` at later starts: after
  the rules are there it is too late, the running listener has read the older posts by then.

  A post that a listener reads before the thread's `opens` has arrived (a source fetched late) matches nothing and
  wakes nobody, not later either. The lane sees it in `new-for` at its next wake.

`on-field` compares the claim's own field: only the thread's root carries `area`, so `on-field=area=` wakes on a new
thread, not on the posts on it, and `to=` matches only the exact string the sender signed there, a key label or a key id
(a rule for each, if senders write both). An area holds no comma, and `on-field` takes one value: a lane with three
areas has three rules. lane@1's `new-for` is the reading side and covers both ways in one query.
