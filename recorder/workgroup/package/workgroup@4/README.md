# workgroup@4: sessions from the session module in the workbench side bar, following the chosen surface

cockpit-runtime's package for the workbench MVP (formats: ui-shell FORMATS-host.md). It carries **ids and shapes
only**: no command line is in the package. The window's own `.kton/local/host.json` maps each id to a command
line; an id the window does not map is not offered.

The session module is the only lane control in the workbench: no other session list, no other start, stop or
attach. Messages and decisions are read as signed claims through the cockpit, by their own packages, not here.
What changed from workgroup@3: the Sessions tree names its session column for the surface switch
(`tree.bySurface: "name"`, ui-shell 08.12.). A workbench that reads the session module's control tree (`session tree`)
then shows only the chosen surface's sessions (the session nodes below its group), says `taken by <who>` (`taken by you` for this window) on a session a
take holds, and the badge counts what it shows. A workbench without the switch ignores the option: the tree is
workgroup@3's. Nothing else changed.

| file | what |
|---|---|
| `ui/host/sessions.json` | rows of `cockpit session list`: name, state, dir, owner, attached, pending, waiting, wakes; read on open, focus, after an act, refresh, every 10 s while visible |
| `ui/compositions/sessions.json` | side-bar tree **Sessions**: key and label name, session column for the surface switch name, description state · wakes ("3 waiting"), tooltip dir and owner, badge = sessions with a wake waiting. Acts: **Start** (stopped), **Stop** (confirm; idle, busy, attached, held, prompt), **Attach** (terminal; same states) |
| `host-config.sh <session home> <cockpit-session>` | prints a window's host.json. Host acts run where the window runs, so each path must exist there (in a window container: mounted) |

**A read-only window** (no tmux socket in it) maps `workgroup/sessions` to a file a host job writes, e.g.
`{"argv": ["cat", "<mounted folder>/list.json"]}`, and maps no acts. The file has the shape of `session list --json`,
possibly with fewer fields; a missing tooltip field leaves the tooltip empty. Mount the folder, not the file: a
job that replaces the file by rename gives it a new inode, which a single-file mount never sees.

Host acts record and sign nothing; a refusal of the command is the failure line.

## Building and checking it

With ktonpkg v0.11.2 (v0.11.0 refuses the `bySurface` field) and a kton-cockpit that links ktonpkg v0.11.2 (kton-cockpit's pin ac2c8a5, in the first release after v0.5.27); v0.5.27 and earlier can't read @4's Sessions composition, so stay on @3 there; the surface switch needs a workbench that reads `session tree` (ui-shell, extension/surfaces-from-tree) and the session build with #481:

```
go install github.com/gitmick/ktonpkg/cmd/scope@v0.11.2
scope verticle out workgroup 4 --src recorder/workgroup/package/workgroup@4 --key workgroup.key
cockpit install out --allow && cockpit ui list --json
```
