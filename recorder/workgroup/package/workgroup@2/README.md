# workgroup@2: sessions and kw lanes in the workbench side bar (workbench MVP)

cockpit-runtime's package for the workbench MVP (PLAN-workgroup-mvp.md, MH's go 03.12.; formats: ui-shell
FORMATS-host.md). It carries **ids and shapes only**: no command line is in the package. The window's own
`.kton/local/host.json` maps each id to a command line; an id the window does not map is not offered.
workgroup@1 (listen templates) is superseded by kton-cockpit's listen@1; this revision carries only `ui/`.

| file | what |
|---|---|
| `ui/host/sessions.json` | rows of `cockpit session list`: name, state, dir, owner, attached, pending, waiting; read on open, focus, after an act, refresh, every 10 s while visible |
| `ui/host/lanes.json` | rows of `kw list --json`: surface, lane, host, tmux, state, session; read on open, focus, after an act, refresh (kw may take seconds) |
| `ui/host/status.json` | text of the coordination status script |
| `ui/compositions/sessions.json` | side-bar tree **Sessions**: label name, description state, tooltip dir and owner, badge = sessions with a wake waiting. Acts: **Start** (stopped), **Stop** (confirm; idle, busy, attached, held, prompt), **Attach** (terminal; same states) |
| `ui/compositions/lanes.json` | side-bar tree **kw lanes**, grouped by surface. Acts: **Start** (stopped, unknown), **Stop** (confirm; running), **Attach** (terminal; running). kw's `unknown` means the lane's host is not reachable from this machine; `kw start` there exits 1 with the reason (kw since 04.12.), which the window shows as the failure line |
| `queries/decisions.rq` | open proposals (the window's own and the relayed lane ones), not answered by a decides, relayed ones not answered by a done or withdraws (any signer: it only feeds the tree); `decider` spelled as the window's identity name (`mh-dryrun` when none or MH is named) |
| `ui/compositions/decisions.json` | side-bar tree **Decisions**: label title, description area, tooltip when and decider, badge = decisions whose decider is this window (`$me`). A click only selects (ui-shell); deciding stays the decide view |
| `ui/compositions/status.json` + `ui/status-view.json` | the status text as an activity view |
| `host-config.sh <session home> <cockpit-session> [--kw <kw>] [--status <script>]` | prints a window's host.json. Host acts run where the window runs, so each path must exist there (in a window container: mounted). Without `--kw` the kw lanes tree and its acts are not offered (persona windows; kw lanes belong in a host window), without `--status` the status view is not |

One sourced use per side-bar composition (ktonpkg #14), so each tree is its own composition. The decisions query
is this package's own (ui-shell: a composition does not use another package's query). Host acts record and
sign nothing; a refusal of the command (e.g. `kw start` on a folder with unknown conversations) is the failure line.

## Building and checking it (ahead of the ktonpkg tag)

Host sources and acts are in ktonpkg #14 (`host-workbench`, fe8750c) and kton-cockpit #377
(`cockpit/ui-host-sources`), neither tagged yet:

```
go build -o scope github.com/gitmick/ktonpkg/cmd/scope   # at fe8750c
scope verticle out workgroup 2 --src recorder/workgroup/package/workgroup@2 --key workgroup.key
cockpit install out --allow && cockpit ui list --json     # a cockpit built from #377
```

Checked 04.12.: the build has no problems; #377's `ui list` shows the three host sources, the three trees' options
and the six acts with their holes and `when`. Host row values reach the shell as strings (ui-shell 04.12.: true is
"true"), so `when` and `where` list strings. decisions.rq in the persona windows: up to 240 open, 6-16 s.
