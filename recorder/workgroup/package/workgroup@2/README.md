# workgroup@2: sessions and kw lanes in the workbench side bar (workbench MVP)

> **Superseded by workgroup@3** (only the Sessions tree from the session module; no outside session tool, no outside status script). Do not install @2 in new windows.

cockpit-runtime's package for the workbench MVP (PLAN-workgroup-mvp.md, MH's go 03.12.; formats: ui-shell
FORMATS-host.md). It carries **ids and shapes only**: no command line is in the package. The window's own
`.kton/local/host.json` maps each id to a command line; an id the window does not map is not offered.
workgroup@1 (listen templates) is superseded by kton-cockpit's listen@1; this revision carries only `ui/`.

| file | what |
|---|---|
| `ui/host/sessions.json` | rows of `cockpit session list`: name, state, dir, owner, attached, pending, waiting, wakes; read on open, focus, after an act, refresh, every 10 s while visible |
| `ui/host/lanes.json` | rows of `kw list --json`: surface, lane, host, tmux, state, session; read on open, focus, after an act, refresh (kw may take seconds) |
| `ui/host/status.json` | text of the coordination status script |
| `ui/compositions/sessions.json` | side-bar tree **Sessions**: key and label name, description state · wakes ("3 waiting"), tooltip dir and owner, badge = sessions with a wake waiting. Acts: **Start** (stopped), **Stop** (confirm; idle, busy, attached, held, prompt), **Attach** (terminal; same states) |
| `ui/compositions/lanes.json` | side-bar tree **Lanes**, key lane, description state · host, grouped by surface. Acts: **Start** (stopped, unknown), **Stop** (confirm; running), **Attach** (terminal; running). kw's `unknown` means the lane's host is not reachable from this machine; `kw start` there exits 1 with the reason (kw since 04.12.), which the window shows as the failure line |
| `ui/compositions/status.json` + `ui/status-view.json` | the status text as an activity view |
| (no file) | a window's host.json: `cockpit session host-config [--home <session home>] [--cockpit <cockpit>]` writes the sessions source and its acts (host-config.sh is gone, MH 18.12.: no scripts in the lane system). The kw lanes source and acts and the status source it does not map: they are not offered unless mapped by hand. Host acts run where the window runs, so each path must exist there (in a window container: mounted) |

One sourced use per side-bar composition (ktonpkg #14), so each tree is its own composition. The Decisions tree is
not here: it reads the lane coordination vocabulary, which a public, neutral package must not name, so it belongs
in that vocabulary's own package. Host acts record and
sign nothing; a refusal of the command (e.g. `kw start` on a folder with unknown conversations) is the failure line.

## Building and checking it

With ktonpkg v0.11.0 (host sources, host acts, side-bar trees) and kton-cockpit v0.5.20 (`ui list` shows them):

```
go install github.com/gitmick/ktonpkg/cmd/scope@v0.11.0
scope verticle out workgroup 2 --src recorder/workgroup/package/workgroup@2 --key workgroup.key
cockpit install out --allow && cockpit ui list --json
```

Checked 07.12. with scope v0.11.0 and a cockpit from main: no problems; `ui list` shows the three host sources,
the Sessions and Lanes trees with their keys and descriptions, the six acts with their holes and `when`, and the
status view. Host row values reach the shell as strings (true is "true"), so `when` and `where` list strings.
