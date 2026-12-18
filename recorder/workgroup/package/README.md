# The workgroup package (cockpit-runtime): waking a thread's owner

**The Sessions view's package is in `packages/`:** its sources in `packages/workgroup/` (revision 4, formerly
`workgroup@4` here) and the sealed build in `packages/workgroup@1/`, installed with
`cockpit install packages/workgroup@1 --allow`. `workgroup@2` and `workgroup@3` here are superseded sources, kept for
the record.

The workgroup package is cockpit-runtime's (PLAN-lanes-on-kton.md step 2 part C; PLAN-session-module.md M3). Its
words (control tree, host actions) come in later revisions. No gates (MH 03.12.).

**The listener's words are kton-cockpit's `listen@1`** (`examples/13-listen/listen@1`, #366: `listen-rule` and
`listen-ran` under `https://kton.dev/v/listen/`, listen-ran either target with `action` and `joined`). They were
workgroup@1's two templates (#363, under a company's names); kton-review P1: kton must not depend on a company's things,
so workgroup@1 is superseded and **must not be installed beside listen@1** (two allowed packages with the same
template name offer neither under the plain name). A templates package can't declare `requires`, so this is the
setup line: install `listen@1 --allow`.

## Waking the owner of a thread (threads@1)

A checkout with `session` in `claims.allowedModules`, `listen` = `{"rules": ["rules"]}` naming a seeded scope, and
listen@1 installed. One rule per session, template and label, about the session it wakes (SPEC §12.7):

```
cockpit say listen-rule urn:kton:session:<session> on=posts on-field=to=<person key label> action=session.wake hole=<session> value=id --scope rules
```

The same with `on=hands` and `on=test-result` (qualification's package). `hole` is the session's name in the
person's session module instance (fixed; the claim's value is not used). The wake types only the instance's
`look` line from its config.json, e.g. "new messages for you on your threads; read query addressed, then thread";
the session then reads `addressed` (bind TO) and `thread`. One look waits per session: later matches join it. A
session that isn't running keeps it for its next start. Full steps for the personas on ai1:
cockpit-runtime's PERSONA-WAKE-SETUP.md.

## Walkthrough

`walkthrough.sh <cockpit with sessionmod> <threads@1> <listen@1> <work dir>`: one checkout, a rule for the session
`user-a`, a thread with two posts to `user-a-claims` and one to someone else, one `listen run --once` → two
calls `queued`, joined into one look kept for the stopped session, each with its `listen-ran`.
