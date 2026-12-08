---
title: "A host executor: a step runs on the machine, in a copy of the checkout, and the record says so"
type: "decision"
project: "kton-cockpit"
date: 2026-12-08
status: "accepted"
tags: [architecture, executor, execution, modules]
---

# ADR-028: A host executor

## Status

Accepted by MH (08.12., kton-coordination 090239d5: accepted, with records carrying a configured `options.name`
rather than the hostname; `network: false` stays refused), proposed 2026-12-08. Item 3 was narrowed after that
acceptance (same day, qualification 82e2ce18: copy only what the step declares, not the whole checkout). Asked by the qualification lane (3cc3752d) and MH (08.12., kton-coordination e690b99a):
persona test requests are started by a listen rule (ADR-026) on the **released** cockpit, with no extra scripts.
This replaces this lane's earlier answer that a VM executor would live in a composed binary.

## Context

A test workflow has host steps (Playwright on the machine against a test server) and VM steps (`ssh -i <key>
vm …`). The release registers one executor, `container` (ADR-003): every step runs in a digest-pinned image,
off the network unless allowed, with the trust base masked (SPEC §10.2). Neither kind of step fits: Playwright
drives a browser and a server on the host, and ssh needs the host's key and network. ADR-011 (section 3) made the
executor a port, so another executor is a registration, not a change to the core.

## Decision

1. **A general executor `host`, its own package.** `cockpit/executor/host` registers `host`; `cockpit/defaults`
   links it, the core does not import it (PRINCIPLES.md 1). It is off until `execution.executor` names it
   (ADR-009's ceiling). Linked into the released cockpit, off until configured, as the release already links
   other modules (index, listen, packages, tool): that is how PRINCIPLES.md's "not built into the default binary
   path" is read for modules a configuration turns on. It runs `Step.Cmd` with `sh -c` on the machine the cockpit
   runs on. It knows nothing of
   Playwright, VMs or ssh: ssh is a command a step runs, so there is no ssh or VM executor.

2. **Enabled without an image.** Today execution is on when `execution.image` is set. An executor may declare,
   through an optional interface of `cockpit/executor`, that it runs without an image; for such an executor
   `execution.executor` alone turns execution on, and a configured `execution.image` (or `environment.envRef`)
   is refused, since the record would name an image nothing ran in. A step that names an image (a packaged step
   with `Protocol.Image`, a tool shim) is refused by `host`, as SPEC §7.5 already requires a packaged step to run
   in its image or not at all.

3. **A temporary copy of what the step may see.** `host` copies to a temporary directory outside the repository
   only what the step declares: its inputs are copied; its base and output directories are created, holding only
   the declared inputs that lie in them (a base of `.` copies nothing more). Every `Hide` directory is present and
   empty and every `HideFiles` file empty, and the command runs there. The paths come in a new field of the
   executor port (ADR-011 section 3), `Step.Paths`, which the core fills from the publish request for every
   executor; `container` ignores it (it mounts the root), and an executor outside this repository gets it too. A
   file the step did not declare is not there: on the host, where nothing masks the rest, a step
   sees what its record names (qualification 82e2ce18: a 4.9 GB checkout copied whole per step was ~50 GB per
   test request).
   After a successful run it copies back what the command wrote outside the hidden paths and reports what it
   deleted in `Result.Removed`; changes under hidden paths are dropped, as the container's masks drop them. The
   core's snapshot diff (SPEC §10.3) then sees the run as it sees a container run. The copy is removed in either
   case; a failed run copies nothing back (SPEC §10.2). Symbolic links are copied as links, both ways, and never
   followed: in the copy a link into a hidden path resolves to the emptied path, as it does in the container, and
   the copy-back never writes through a link into a hidden path or outside the checkout. What a step declares is
   copied for it each time, so a large declared input (node_modules, a browser download) costs that copy.

4. **No isolation claimed.** The copy keeps the trust base out of reach *through the repository*, which is what
   the core relies on when it runs the substrate on the host right after. It is not a sandbox: a host process
   can read the user's files, the original checkout by its absolute path, and anything else the user can. No
   guard is added for that (MH 02.12., no security infrastructure); what protects the reader is that the record
   names where it ran and who signed it. SPEC §5.4 gains a line saying so.

5. **Network: refused off.** `host` cannot keep a command off the network, so a step with `Network: false` is
   refused, as ADR-011 (section 3) requires of every executor that cannot enforce it. A host repository sets
   `execution.network: true`, and publish reports `networkAllowed` as it does for a container (SPEC §10.2).

6. **`ReadOnly` mounts are refused.** Placing a licence inside the copy would make it writable and let it reach
   the copy-back; a host command reads the licence at its host path anyway. `ReadOnly` comes only with tool shims
   (ADR-014), which name an image and are refused by item 2 already.

7. **What is recorded: `host:<name>`, a configured name.** `Result.Image` is `host:` and `execution.options.name`,
   and the core pins `Result.Image` as the record's `envRef`, as `cockpit/executor` already promises ("what ran
   and what is recorded cannot diverge"). The name is required and never taken from the machine (MH 08.12.:
   machine names stay out of shared records unless configured): `os.Hostname` is neither chosen nor stable (in a
   container it is the container's id, so every new container would split the same work into new records), and
   this name is published with every record the executor produces. The kernel takes `envRef` as an uninterpreted
   string (plankton `author --env-ref`: "an oci digest, a nix store path, a run-server id"; SPEC §7.5: "other
   forms are passed through uninterpreted"), so this is **no kernel ask** and no new field. It names where the
   command ran and pins nothing about what was installed there; `ask` shows it as `ran in host:<name>`. Without
   an environment class it is covered, so two names give two records; with one (ADR-010) it is carried as
   `kton-env/v1` and runs under several names of one class are one record. A supplied `envRef` naming something
   else is refused (SPEC §7.5).

8. **Reproducing.** A host is not something the cockpit can pin or start again. `cockpit run new --from` on such
   a record prints that it ran on `host:<name>` and offers no `cockpit pin`; `cockpit pin` refuses a `host:`
   reference. `say reproduces` is unchanged: it compares outputs (SPEC §8.2), wherever the second run ran.

9. **Options, minimal.** `execution.options` takes `name` (required, item 7) and `env`: the names of environment variables passed
   to the command besides `PATH`, `HOME`, `LANG` and `TMPDIR` (for example `SSH_AUTH_SOCK`). Every other variable
   of the cockpit's environment is withheld, so a run does not depend on what happened to be set. The names
   are in the configuration, so they are traceable; the values are not recorded. No shell option: `Step.Cmd` is
   a POSIX shell line by contract.

## Consequences

- A test repository with `"execution": {"executor": "host", "network": true}` runs its Playwright and ssh steps
  from a listen rule on the released cockpit; each step is a recorded run that says it ran on that host.
- The records are honest about being weaker than a container's: they name a machine, not an environment.
- SPEC §10 gains a subsection for `host` (items 2–9), with its tests, when it is built; the configuration
  schema adds `env` under `execution.options` for `host`.

## Alternatives

- **An ssh or VM executor:** consumer-shaped, and the same host executor already runs ssh as a command.
- **Run in the checkout itself:** the command would find the keys, registries and `.git` the substrate uses
  right after, which SPEC §10.2 forbids.
- **Record that the network was not enforced instead of refusing:** ADR-011 already decided that no executor
  runs with weaker isolation than the configuration states; `network: true` states it.
- **Record no `envRef`:** the record would not say the cockpit ran it, or where.
