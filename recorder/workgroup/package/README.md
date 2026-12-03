# workgroup@1: the listener's words for waking a person's session (cockpit-runtime, 03.12.2026)

The first revision of the workgroup package (PLAN-lanes-on-kton.md step 2 part C; PLAN-session-module.md M3). It
brings only the two templates the listener reads (ADR-026, amendment A1; the listen module brings none of its own),
so a rule can name the session module's action `session.wake`. More of the workgroup's words (control tree, host
actions) come in later revisions. No gates (MH 03.12.).

Built with ktonpkg `scope templates <dir> workgroup 1 --templates templates --queries queries --key <package key>`;
the package key is kept privately by cockpit-runtime. Revision 1: package
`sha256:e30cdbf3ce9b40ef19109acd81614a0fdf5db2b26a8d10da7e1caededb1eb492`, revision
`sha256:ffda3eabb122344bb535eb3f5675889391b3b245a5d6b9095868805f090f526f`. On ai1:
`/home/lanes/workstreams/active/cockpit-runtime/packages/workgroup@1` (install with `cockpit install <dir> --allow`).

## Templates (predicate https://scinteco.com/ns/workgroup/<name>)

| template | target | fields |
|---|---|---|
| `listen-rule` | either | `on` (template or predicate), `on-field` (`NAME=VALUE`), `on-signer`, `workflow` or `action` (`<module>.<name>`), `hole`, `value` (`id`, `about`, `field:NAME`), `state` (`on`/`off`), `replaces` |
| `listen-ran` | either | `rule`, `claim`, `workflow` or `action`, `joined`, `state` (`succeeded`, `queued`, `failed`) |

`listen-ran` takes either target and declares `action` and `joined`, so the listener follows rules that name an
action (A1.3).

## Waking the owner of a thread (threads@1)

One rule per person's session, in a scope that `listen.rules` names, with `session` in `claims.allowedModules`:

```
cockpit say listen-rule urn:kton:session:<session> on=posts on-field=to=<person key label> action=session.wake hole=<session> value=id --scope rules
```

The rule is about the session it wakes (SPEC §12.7: a rule is about what it runs), so each session's rules have
their own subject and a replacement shares it. The same with `on=hands` and `on=test-result` (qualification's
package). `hole` is the session's name in the person's session module instance (fixed; the claim's value is not
used). The wake types only the instance's `look` line from its config.json, e.g. "new messages for you on your
threads; read query addressed, then thread";
the session then reads `addressed` (bind TO) and `thread`. One look waits per session: later matches join it. A
session that isn't running keeps it for its next start.

## Walkthrough

`walkthrough.sh <cockpit with sessionmod> <threads@1> <workgroup@1> <work dir>`: one checkout, a rule for the session
`christof`, a thread with two posts to `christof-claims` and one to someone else, one `listen run --once`. Checked
03.12. (cockpit main 0804a47 with recorder/sessionmod, docker oxigraph): two calls `queued`, both joined one look,
one look kept for the stopped session, each with its `listen-ran`.
