# 13 - a claim runs a workflow, and says so

The listener (module `listen`, [ADR-026](../../docs/decisions/adr-026-a-listener-runs-a-workflow-on-a-claim.md),
SPEC §12.7) runs an installed workflow when a trusted claim matches a rule, with one hole filled from that
claim, and links the run back to the rule and the claim with one signed claim. Needs docker: the workflow's
step runs in a pinned image.

## The words come from a package

The module brings no template. A rule is a claim of the template named `listen-rule`, and the link is one of
`listen-ran`; an installed package that `claims.allowedPackages` names brings both, under whatever predicates
it gives them. The listener finds them by name. This directory ships one such package, kton-neutral:

| | |
|---|---|
| `listen/templates/` | the sources: `listen-rule.json`, `listen-ran.json` |
| `listen@1/` | the package built from them with ktonpkg (`scope templates listen@1 listen 1 --templates listen/templates --key …`), sealed; revision 2 added with the same key (ADR-026 A2); its key is kept by the kton-cockpit maintainers |

listen@1: package `sha256:09d72a545103e3958182a1e9024136f9dc7e23dd660bc232bf2d1e8bc15cc9de`, revision `1`
(`sha256:5d73fe1d2911c1afa14e6a901a1bb7a713766ff52832ee09ba764d1a75174466`), sealed by
`sha256:8adc5b7bda02d3e21a1aa63ef8c9dffd5a84b737beebbb52b49bb07444fc7998` at head
`sha256:53e2c578f5d2ebd5010bc6fc6e135ea832e5b3833902503e6b948ffcbaf52ce5`; revision `2`
(`sha256:7fd6fd989c6cf9ed1aabf25f19c83e51478996fa2280d3e2e4522afdebd73330`, `listen-ran` gains `result` and
`result-note`), sealed by `sha256:764d55acd61dc861e530233a4cf847c9af14edcdbf5f23ffee7d8d8365af8ad4` at head
`sha256:940a86aaad0ac594b75a030c54827fe112c4ebca3f173b4187645b0564472f73`. Installing it installs revision 2.

| template | predicate | target | fields |
|---|---|---|---|
| `listen-rule` | `https://kton.dev/v/listen/listen-rule` | either | `on` (required), `on-field`, `on-signer`, `workflow`, `action`, `hole`, `value` (required), `state` (`on`/`off`), `replaces` |
| `listen-ran` | `https://kton.dev/v/listen/listen-ran` | either | `rule`, `claim` (both required refs), `workflow`, `action`, `joined`, `result` (ref), `result-note`, `state` (`succeeded`/`queued`/`failed`, required) |

`listen-ran` takes either target and declares `action` and `joined`, so rules that name a module's action
(ADR-026 amendment A1) count too. `result` names the claim a workflow's declared result became, and
`result-note` says why there is none (ADR-026 amendment A2). Any package may bring its own `listen-rule` and `listen-ran` instead; allow
only one package that brings them, since two allowed packages with the same template name offer neither under
the plain name. Install it beside the package that needs it:

```bash
cockpit install examples/13-listen/listen@1 --allow
```

## What the example does

1. Checks the shipped package: both revisions sealed, no structural finding, and the two template blobs of its
   latest revision are byte for byte the sources (a template in a package is a blob named by its hash).
2. Builds a one-step workflow `greet` (a demo key) whose hole `name` is a file, and installs and allows both.
   greet declares a result (ADR-026 A2): it brings a template `greeted`, its step also writes `result.json`
   (`{"greeting": "hello …"}`), and its package carries `content/listen-result.json`:
   `{"template": "greeted", "output": "result.json"}`.
3. Seeds a scope `rules`, names it in `listen.rules`, and says a rule into it:
   `cockpit say listen-rule urn:example:workflow:greet on=describes workflow=greet hole=name value=field:value --scope rules`.
   `cockpit listen rules` lists it, read under listen@1's predicate.
4. Publishes `data/ada.txt` and says `describes` about it with the value `data/ada.txt`: a matching claim.
5. Runs `cockpit listen run --once`: one run, succeeded, started by that claim and that rule;
   `greeting.txt` says `hello Ada`.
6. Reads the run's step with `ask about`: one `listen-ran` under `https://kton.dev/v/listen/listen-ran`,
   naming the rule, the claim, the workflow, the state and the result.
7. Reads the describes claim with `ask about`: the result, a `greeted` claim with `greeting: hello Ada`, said
   by the listener after the run. A rule may fire on it, as on any claim.

Negative controls: a second pass from the beginning runs nothing (`ranBefore: 1`), and with listen@1 no longer
allowed there are no rules, and `listen rules` says why.
