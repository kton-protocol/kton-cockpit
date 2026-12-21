---
title: "Identity per branch: switching branch switches who signs, through cockpit branch in the git backend"
type: "decision"
project: "kton-cockpit"
date: 2026-12-21
status: "accepted"
tags: [identity, git, branch, signing, keys]
---

# ADR-040: Identity per branch

## Status

Accepted by MH 2026-12-21 ("modify. No publish --as. Build identity per branch instead"). The build comes after the
freeze. Until then, the guides give each signer their own git worktree of one clone.

## Context

MH's rule for working in one clone is that everyone works on their own branch, and that agents and people sign with
their own keys (ADR-039). v0.5.41 signs everything a checkout writes with that checkout's identity
(`.kton/local/identity.json`). `--as` reaches `say`, `install`, `scope seed` and decisions, but not `publish`, so an
agent's or a second person's publish reads as the checkout's own. Changing who a checkout is means editing
`identity.json` by hand. A git worktree has its own `.kton/local` and therefore its own identity, which works on
v0.5.40 and later.

## Decision

1. **`cockpit branch <name> [--as <key>]`** creates the branch, or switches to it if it exists. With `--as`, it
   records that this checkout signs as `<key>` while on that branch. The key is a key of the checkout's keyring and
   must be in a trust tier of the configuration. Without `--as`, the branch signs as the checkout's identity.
2. **The map lives in `.kton/local/identity.json`,** as branch to key name, per checkout and never committed. It
   holds names, not keys: keys stay in the keyring outside the repository, as SPEC §5 requires.
3. **Every signing verb resolves the signer from the branch checked out at the time it signs,** the way
   `claims.defaultScope: "branch"` resolves the scope. `publish`, `say`, a seal and a module's write then sign as the
   branch's key. An explicit `--as` wins.
4. **No `publish --as`.** A second signer on the same branch either uses its own branch, or uses `--as` on the verbs
   that already take it.
5. **Branches are the git backend's** (ADR-027). The command has a CLI, an MCP and a Go form (ADR-009) and is off
   until enabled. Local mode, which has no branches, refuses it.
6. **`cockpit identity`** (SPEC §12.8) shows the branch's key and that it comes from the branch map.

## Consequences

- One clone serves several people and agents, each on their branch, with one git account. Their records name the
  right signer, publish included.
- Two people who switch branches in one folder still step on each other's uncommitted files. The guides recommend a
  worktree each where work runs at the same time.
- A listener or another long-running process signs as the branch checked out when it writes, so switching branch in
  its folder changes its signer mid-run. Give it its own worktree.
- SPEC §8.7 and SPEC §12.8 gain clauses. The build has tests for: switching branch switches the signer; an unknown key
  or a key in no trust tier is refused; local mode refuses; the map is never committed (it stays in `.kton/local`,
  which git ignores); a key is never written into it, only its name.
