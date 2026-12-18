# workgroup@3: sessions from the session module in the workbench side bar (workbench MVP)

> **Superseded by workgroup@4** (the same, plus `tree.bySurface` so the Sessions tree follows the chosen surface). Its sources are in `packages/workgroup/`; new windows install the sealed build `packages/workgroup@1` (revision 4) once their cockpit is the first release after v0.5.27 or later (it reads `bySurface`).

cockpit-runtime's package for the workbench MVP (formats: ui-shell FORMATS-host.md). It carries **ids and shapes
only**: no command line is in the package. The window's own `.kton/local/host.json` maps each id to a command
line; an id the window does not map is not offered.

The session module is the only lane control in the workbench: no other session list, no other start, stop or
attach. Messages and decisions are read as signed claims through the cockpit, by their own packages, not here.
workgroup@2 carried two more parts, a lanes tree over an outside session tool and a status text from an outside
script; both are gone in this revision.

| file | what |
|---|---|
| `ui/host/sessions.json` | rows of `cockpit session list`: name, state, dir, owner, attached, pending, waiting, wakes; read on open, focus, after an act, refresh, every 10 s while visible |
| `ui/compositions/sessions.json` | side-bar tree **Sessions**: key and label name, description state · wakes ("3 waiting"), tooltip dir and owner, badge = sessions with a wake waiting. Acts: **Start** (stopped), **Stop** (confirm; idle, busy, attached, held, prompt), **Attach** (terminal; same states) |
| (no file) | a window's host.json: `cockpit session host-config [--home <session home>] [--cockpit <cockpit>]` writes it (host-config.sh is gone, MH 18.12.: no scripts in the lane system). Host acts run where the window runs, so each path must exist there (in a window container: mounted) |

**A read-only window** (no tmux socket in it) maps `workgroup/sessions` to a file a host job writes, e.g.
`{"argv": ["cat", "<mounted folder>/list.json"]}`, and maps no acts. The file has the shape of `session list`,
possibly with fewer fields; a missing tooltip field leaves the tooltip empty. Mount the folder, not the file: a
job that replaces the file by rename gives it a new inode, which a single-file mount never sees.

Host acts record and sign nothing; a refusal of the command is the failure line.

## Building and checking it

With ktonpkg v0.11.0 and kton-cockpit v0.5.20 or later (`ui list` shows host sources and side-bar trees):

```
go install github.com/gitmick/ktonpkg/cmd/scope@v0.11.0
scope verticle out workgroup 3 --src recorder/workgroup/package/workgroup@3 --key workgroup.key
cockpit install out --allow && cockpit ui list --json
```
