# session — named sessions on one machine

The module `session` (SPEC §12.9, [ADR-033](../../docs/decisions/adr-033-modules-chosen-at-build-time.md)) keeps
named sessions: each a program running in a folder in its own tmux session, with one owner at a time, and wakes kept
while the session is busy, held or watched. The `lanes` preset links it; `cockpit session help` lists its commands.
It signs, says and publishes nothing.

## What a machine needs

- **tmux.** Every session runs in tmux, on the instance's own tmux server (`tmux -L kton-session` unless
  `config.json` says `tmux`). The module's tests run tmux too, and fail where it is not installed.
- **Claude Code**, installed as `claude` on the `PATH` the sessions run with (`env.PATH`, else the caller's) or in
  `~/.local/bin` of the session's HOME (start runs it by its path, and refuses with `session.program` when it finds it
  in neither), and signed in: a session's program
  must start at its prompt without asking anything. The program is not configurable; a session's `args` in
  `config.json` (`cockpit session config sessions.<name>.args '[…]'`) are added to its command line.

## The program a session runs

The module runs Claude Code through its adapter (`claude.go`):

| when | command line, in the session's folder |
|---|---|
| a new conversation (`start` with no transcript yet, `start --fresh`, `fresh`) | `claude --session-id <id> [args]`, the id the module chose and keeps in `config.json` |
| an existing conversation | `claude --resume <id> [args]` |

- **The transcript** is read from `~/.claude/projects/<folder>/<id>.jsonl`, `<folder>` being the session's folder
  with every character but letters and digits replaced by `-`. A wake counts as arrived once its text shows there.
  Where the home's `env` sets `HOME`, the module looks under that `HOME`.
- **The hook.** The program must call `cockpit session hook` on its hook events: `SessionStart`, `UserPromptSubmit`,
  `Stop`, `StopFailure` and `SessionEnd`. `session adopt <name> <dir> --hooks` writes these into
  `<dir>/.claude/settings.local.json`, the command being `'<this cockpit>' session hook --home '<home>'`; it refuses
  a settings file that exists and prints the settings to add by hand. Without the hook a session never registers:
  its wakes stay kept, with no error (a hook for a conversation id the instance does not know does nothing).
  Wakes kept while a session was stopped or held go with its first prompt, as that turn's context; a session that
  starts in tmux gets them typed instead, once the program shows an empty prompt (`session flush <name> --settle`,
  started by the `SessionStart` hook; kept when no prompt comes within 10 s).
- **Wakes and an attached terminal.** A wake is typed when the program is idle at an empty input line, also while a
  terminal is attached (a closed editor window keeps its terminal attached). Text typed in the input line is the
  person's: the wake is kept and goes with their next prompt, or is typed by the next flush at an empty prompt. The
  host's sweep (every 30 s after a listener's pass, or `session sweep`) is such a flush: it types the kept wakes of
  every session idle in tmux at an empty input line that no take or panel holds, so a wake kept at typed input goes
  once the person clears the line or detaches (neither runs a hook); `session sweep --json` lists those sessions as
  `delivered`.
- **Conversation open, and back.** `session open` hands the conversation to a window's view (the panel); nothing
  is typed into it: wakes are kept and the person's next prompt there carries them as context. Closing the view
  (`SessionEnd`) runs `session handover`, which resumes the conversation in tmux once the view's process has ended
  (never beside a live one: `session.held`), and the kept wakes are typed once the prompt is drawn. When the view's
  process is gone without a `SessionEnd`, the host's sweep (every 30 s after a listener's pass, or `session sweep`)
  hands it back the same way, for a panel whose marker records its container and that no take holds; a window's
  take refreshed with `--ttl S` lapses after S seconds without a refresh, and the sweep then ends the view's process,
  releases the take and hands back the same way. That holds too for a lane `session open` stopped for a window that
  closed before its view started; a lane a person stopped stays stopped.
- **Trust.** The program asks before it works in a folder it does not trust; a session there would stop at that
  question. `session adopt` marks the folder trusted in `~/.claude.json` (`projects.<dir>.hasTrustDialogAccepted`),
  keeping everything else in the file; `session start` refuses an untrusted folder (`session.untrusted`).
- **Existing conversations.** Without an id, `adopt` takes the folder's newest conversation; `start` refuses a folder
  with conversations the session does not know (`session.conversations`).

`session list --json` gives each session, besides the fields it always had, `status` (what a Sessions pane shows:
`stopped`, `conversation`, `held`, `attached`, `running` or `idle`) and, when its newest kept wake says what it is about,
`newest` (`area`, `subject`, `thread`); `pending` counts the kept wakes. `state` keeps its own words (`held` there is
the panel's). A lane open in a window's conversation view is `conversation`, not `held`: the panel holds it, or a take
made with `session take <node> --conversation` (a session node only; the take records `"conversation": true` and a
refresh keeps it; `--refresh --conversation` marks a take its owner made without it). `held` is a take by a person
(any take without the mark). The table `session list` prints says the same: `● conversation` for
the one (with running in its order), `● running · held` for the other; a session that does not run says `— stopped`. A window passes `--conversation` when the module lists the feature
`session.take-conversation`; an older module refuses the flag. The action `session.wake` takes `newest` from the claim that matched its rule: its `area`, `subject` and
`thread` fields, when they are strings; a later call that joins the same look gives it its own, so `newest` says what
the latest call is about.

```json
{ "name": "lane-a", "running": true, "owner": "panel", "pid": 4242, "busy": false, "attached": 0, "pending": 2,
  "state": "held", "waiting": true, "wakes": "2 waiting", "status": "conversation",
  "newest": { "area": "runtime", "subject": "lane states", "thread": "6cdb793c" } }
```

```sh
cockpit session adopt lane-a ~/work/lane-a --hooks   # record it, trust the folder, write the hook settings
cockpit session start lane-a                         # runs in tmux; cockpit session attach lane-a shows it
cockpit session list
```

## The instance's home and `config.json`

The instance lives in a home folder: `--home`, else `$KTON_SESSION_HOME`, else `~/.local/state/kton-session`. Its
`config.json` holds the sessions (`adopt`, `start` and `fresh` write them) and the settings below, which
`cockpit session config` sets and prints, as `cockpit config` does for `cockpit.config.json`; the file is never edited
by hand. `state/` beside it is the module's own (markers, kept wakes, takes, the list).

```sh
cockpit session config                                   # every setting, one line each
cockpit session config look                              # one value, as JSON
cockpit session config look 'look: something new may be waiting for you'
cockpit session config protected '["lane-a"]'            # a list or an object as JSON
cockpit session config env.PATH /usr/local/bin:/usr/bin  # one name of env
cockpit session config sessions.lane-a.args '["--model","opus"]'
cockpit session config lanes --unset
```

A key is one of the table's, a name below `env` (`env.HOME`), a field of `tree` (`tree.root`; `tree.nodes` as a
whole list), or `sessions.<name>.args`, the extra program arguments of a session the home has (its folder and ids
are adopt's, start's and fresh's, and are refused here). A text setting takes the value as written (a JSON string is
unquoted); a list or an object takes JSON. A key the module does not read is refused, naming the ones it has, and so
is a value of the wrong type, both before anything is written. The file is changed in place, atomically: the other
keys, their order and keys this build does not know stay as they were; in a fresh home it is created. `--home H` as
the other commands; `--json` prints the file.

| key | what it says |
|---|---|
| `look` | the line a rule's wake (`session.wake`, SPEC §12.7) types into a session. It carries no order, only that there is something to look at. Without it the action fails |
| `lanes` | the repository (a folder; relative: to the home) whose signed lane@1 claims say each session's lane: its branch, key, areas and state. Without it every session runs from `config.json` alone |
| `lanesTier` | the lead's tier in that repository's trust configuration: a folder name under its `.kton/keys/`. Only lane claims a key of that tier signed count; a claim another trusted tier signed is ignored and reported. With `lanes` and without `lanesTier`, start, wake and fresh refuse (`session.lane`): the module does not guess a lead tier |
| `tmux` | the tmux server's name, default `kton-session` |
| `protected` | sessions never stopped or started over |
| `env` | the environment every session runs with, on top of the caller's (for example `HOME` and `PATH`) |
| `tree` | the control tree's groups, for `session tree` and `session take` |
| `machines` | the other machines whose sessions this instance shows and drives over ssh, `[{name, ssh, cockpit, home}]`; `session machine` sets them (below) |

The settings of the example below are those three commands: `cockpit session config look 'look: something new
may be waiting for you'`, `cockpit session config lanes lanes`, `cockpit session config lanesTier leads`; the session
is `adopt`'s.

```json
{
  "look": "look: something new may be waiting for you",
  "lanes": "lanes",
  "lanesTier": "leads",
  "sessions": {
    "lane-a": { "dir": "/srv/work/lane-a", "id": "11111111-1111-4111-8111-111111111111" }
  }
}
```

Here the lanes repository is the folder `lanes` inside the home, and only claims signed by a key under
`lanes/.kton/keys/leads/` count. That repository needs lane@1 installed and allowed (`cockpit install
packages/lane@1 --allow`), and the cockpit asking it the index module (the `lanes` preset has it). `cockpit session
lanes` shows, for each session, where its lane comes from and what does not agree.

## Other machines

A person's own machine can show and drive the sessions of other machines it reaches over ssh (for example the build
host's lanes, from VS Code on the person's PC). The machines belong to the instance, that is to the session home the
folder uses (`KTON_SESSION_HOME`), never to the person's user settings, and the module never edits the ssh
configuration: each machine names an ssh host the person already reaches, an alias of their own ssh configuration
with a key they have, without a password prompt (the module runs ssh in BatchMode).

```sh
cockpit session machine add buildhost --ssh buildhost                  # the ssh alias the person has
cockpit session machine add lab --ssh lab --cockpit /opt/kton/bin/cockpit --home /srv/kton/session
cockpit session machine list            # one line each; --json: config.json's list
cockpit session machine remove lab
```

`--cockpit` is the cockpit on that machine (default `cockpit`, which must then be on the `PATH` a non-interactive
ssh command gets there: `ssh buildhost cockpit version` shows whether it is); `--home` is the session home there, given
as `KTON_SESSION_HOME` on the command line ssh runs (default: what that cockpit finds itself, so a session home set
only in an interactive shell's profile needs `--home`). `add` of a name it has changes it.

| command | what it does |
|---|---|
| `session list --json --machines [--timeout S]` | `{"machines": [...], "problems": [...]}`: this machine's group first (`machine`: `tree.machine` or the host name, `local: true`), then one per configured machine in its order (`dest`: the ssh host, `stale`), each with `asOf` (RFC 3339, UTC) and `sessions`, the rows exactly as `session list --json` gives them on that machine (`dir` is the folder there). The machines are asked in parallel, each for at most S seconds (default 15). A machine that does not answer is in `problems` (`machine`, `why`) and its group shows its last good read, `stale: true` with that read's `asOf` (kept in `state/machines/<name>.json`). Without `--machines` the output is as before |
| `session attach --machine M <name>` | `ssh -o BatchMode=yes -t <ssh> <cockpit> session attach <name>`: the terminal is a tmux client on M like any other (it counts as attached there, and wakes are typed into it as there); `--print` prints that command line |
| `session start\|stop\|open --machine M <name>` | the verb on M over ssh; what it prints and its exit status are M's |

Without `--machine`, or with `--machine local` or this machine's own name, a verb runs here. With machines
configured, `session host-config` maps the window's session list to `list --json --machines` and marks it and the
start, stop and attach lines `"machines": true`; on another machine's row the window adds `--machine <name>` to a
marked act. Without machines the lines are as before.

A Sessions pane opens a conversation on another machine as a Remote-SSH window on
`vscode-remote://ssh-remote+<dest><dir>`, after leaving a request there; the window there claims it as it starts and
opens the conversation as any window there does (take, release and the opening marker stay on that machine):

```sh
cockpit session open-request lane-a --machine buildhost    # on the PC: {"session","dir","at"} recorded there
cockpit session open-request --claim --dir /w/lane-a --json # in the window there: the request, or {}; once
```

A request waits 120 s (`state/open-requests/<name>.json`); an older one is removed unclaimed. Windows: the cockpit runs `ssh` from `PATH` (`ssh.exe`, part
of Windows 10 and later); the other machine's shell must be a POSIX shell.
