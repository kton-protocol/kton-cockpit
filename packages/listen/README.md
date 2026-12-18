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
head `sha256:940a86aaad0ac594b75a030c54827fe112c4ebca3f173b4187645b0564472f73`. Installing `packages/listen@1`
installs revision 2.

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
The rules go into a scope `listen.rules` names (here `rules`), the one the lane claim's `rules` points at. A lane (lane@1) is reached two ways, and each needs its own rule,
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

`on-field` compares the claim's own field: only the thread's root carries `area`, so a per-area rule wakes on a new
thread, not on the posts on it, and `to=` matches only the exact string the sender signed there, a key label or a key id
(a rule for each, if senders write both). An area holds no comma, and `on-field` takes one value: a lane with three
areas has three rules. lane@1's `new-for` is the reading side and covers both ways in one query.
