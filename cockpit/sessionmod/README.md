# session — named sessions on one machine

The module `session` (SPEC §12.9, [ADR-033](../../docs/decisions/adr-033-modules-chosen-at-build-time.md)) keeps
named sessions: each a program running in a folder in its own tmux session, with one owner at a time, and wakes kept
while the session is busy, held or watched. The `lanes` preset links it; `cockpit session help` lists its commands.
It signs, says and publishes nothing.

## What a machine needs

- **tmux.** Every session runs in tmux, on the instance's own tmux server (`tmux -L kton-session` unless
  `config.json` says `tmux`). The module's tests run tmux too, and fail where it is not installed.
- **Claude Code**, installed as `claude` on the `PATH` the sessions run with, and signed in: a session's program
  must start at its prompt without asking anything. The program is not configurable; a session's `args` in
  `config.json` are added to its command line.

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
- **Trust.** The program asks before it works in a folder it does not trust; a session there would stop at that
  question. `session adopt` marks the folder trusted in `~/.claude.json` (`projects.<dir>.hasTrustDialogAccepted`),
  keeping everything else in the file; `session start` refuses an untrusted folder (`session.untrusted`).
- **Existing conversations.** Without an id, `adopt` takes the folder's newest conversation; `start` refuses a folder
  with conversations the session does not know (`session.conversations`).

```sh
cockpit session adopt lane-a ~/work/lane-a --hooks   # record it, trust the folder, write the hook settings
cockpit session start lane-a                         # runs in tmux; cockpit session attach lane-a shows it
cockpit session list
```

## The instance's home and `config.json`

The instance lives in a home folder: `--home`, else `$KTON_SESSION_HOME`, else `~/.local/state/kton-session`. Its
`config.json` holds the sessions (`adopt`, `start` and `fresh` write them) and the settings below, which no command
sets: edit the file by hand. `state/` beside it is the module's own (markers, kept wakes, takes, the list).

| key | what it says |
|---|---|
| `look` | the line a rule's wake (`session.wake`, SPEC §12.7) types into a session. It carries no order, only that there is something to look at. Without it the action fails |
| `lanes` | the repository (a folder; relative: to the home) whose signed lane@1 claims say each session's lane: its branch, key, areas and state. Without it every session runs from `config.json` alone |
| `lanesTier` | the lead's tier in that repository's trust configuration: a folder name under its `.kton/keys/`. Only lane claims a key of that tier signed count; a claim another trusted tier signed is ignored and reported. With `lanes` and without `lanesTier`, start, wake and fresh refuse (`session.lane`): the module does not guess a lead tier |
| `tmux` | the tmux server's name, default `kton-session` |
| `protected` | sessions never stopped or started over |
| `env` | the environment every session runs with, on top of the caller's (for example `HOME` and `PATH`) |
| `tree` | the control tree's groups, for `session tree` and `session take` |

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
