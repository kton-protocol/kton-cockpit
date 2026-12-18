# workgroup: sessions from the session module in the workbench side bar, following the chosen surface

The sources of the workgroup package's revision 4 (formerly `recorder/workgroup/package/workgroup@4`, removed in #892); the sealed build
beside them, `packages/workgroup@1/`, is the folder to install (`packages/README.md`). The workbench's Sessions view
needs revision 4 (`tree.bySurface`); a tag clone installs it with:

```
cockpit install packages/workgroup@1 --allow
```

**A repository that installed an earlier workgroup** (a revision 2 to 4 sealed elsewhere, with its own key) has a
second package named workgroup under another id, and its revision 4 lies in the same folder,
`.kton/packages/workgroup@4`. Remove it first; there is no uninstall command:

```
cockpit config claims.allowedPackages
cockpit config claims.allowedPackages '[<the ids it printed, without the earlier workgroup>]'
git rm -r -q .kton/packages/workgroup@<its revision>
rm -r .kton/packages/workgroup@<its revision>
git commit -q -am "workgroup: the earlier revision removed"
cockpit install packages/workgroup@1 --allow
```

`git rm` leaves the empty folders behind, which install refuses ("exists and is not a package"); `rm -r` takes
them. `cockpit ui list --json` then shows one workgroup, allowed and usable.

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

**The window's host config** is written by the cockpit itself, in the window's checkout (no script, no python):

```
cockpit session host-config [--home <session home>] [--cockpit <cockpit>]
```

It maps `workgroup/sessions` to `<cockpit> session list --json` and the acts `workgroup/start`, `workgroup/stop`
and `workgroup/attach` to `<cockpit> session start|stop|attach ${name}`, each with `KTON_SESSION_HOME` set to the
session home (default: the module's own, `$KTON_SESSION_HOME` or `~/.local/state/kton-session`); `<cockpit>` is the
cockpit that runs the command unless `--cockpit` names another. Host acts run where the window runs, so each path
must exist there (in a window container: mounted, and named with `--home` and `--cockpit` as the container sees
them). Every other entry of `.kton/local/host.json` stays; a second run changes nothing; `--print` shows the file
without writing it; outside a kton checkout it refuses. `cockpit session --help` has the usage line.

**A read-only window** (no tmux socket in it) maps `workgroup/sessions` to a file a host job writes, e.g.
`{"argv": ["cat", "<mounted folder>/list.json"]}`, and maps no acts: its host.json is written by hand, not by
`session host-config`, which maps the acts. The file has the shape of `session list --json`,
possibly with fewer fields; a missing tooltip field leaves the tooltip empty. Mount the folder, not the file: a
job that replaces the file by rename gives it a new inode, which a single-file mount never sees.

Host acts record and sign nothing; a refusal of the command is the failure line.

## Building and checking it

A kton-cockpit that links ktonpkg v0.11.2 or later reads the Sessions composition (`bySurface`; v0.5.27 and earlier
can't, so stay on workgroup@3 there). The surface switch needs a workbench that reads `session tree` and the session
build with #481. The sealed build is made from these sources with the kton-cockpit package key, as every package in
`packages/` (`packages/README.md`, Building and sealing):

```
go build -o bin/scope github.com/gitmick/ktonpkg/cmd/scope
bin/scope verticle packages/workgroup@1 workgroup 4 --src packages/workgroup --key <package key>
cockpit install packages/workgroup@1 --allow && cockpit ui list --json
```
