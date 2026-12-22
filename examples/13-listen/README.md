# 13 - a claim runs a workflow, and says so

The listener (module `listen`, [ADR-026](../../docs/decisions/adr-026-a-listener-runs-a-workflow-on-a-claim.md),
SPEC §12.7) runs an installed workflow when a trusted claim matches a rule, with one hole filled from that
claim, and links the run back to the rule and the claim with one signed claim. Needs docker: the workflow's
step runs in a pinned image.

## The words come from a package

The module brings no template. A rule is a claim of the template named `listen-rule`, and the link is one of
`listen-ran`; an installed package that `claims.allowedPackages` names brings both, under whatever predicates
it gives them. The listener finds them by name. kton-cockpit ships one such package, kton-neutral:
[`packages/listen`](../../packages/listen/README.md), listen@1, with its sources in `packages/listen/templates/`,
its sealed build in `packages/listen@1/`, its package and revision ids and the fields of `listen-rule` and
`listen-ran` (predicates under `https://kton.dev/v/listen/`). Any package may bring its own `listen-rule` and
`listen-ran` instead; allow only one package that brings them. This example installs it from there:

```bash
cockpit install packages/listen@1 --allow
```

## What the example does

1. Checks the shipped package `packages/listen@1`: its three revisions sealed, no structural finding, and the two
   template blobs of its latest revision are byte for byte the sources in `packages/listen/templates/` (a
   template in a package is a blob named by its hash).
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
