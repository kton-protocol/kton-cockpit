# Lanes from a fresh machine

**This page is for release v0.5.48.** Every command on it is a released command of v0.5.48.

This page sets up the lane system from nothing: a lead, two lanes with their own Claude Code sessions, two
persona users, the listener that wakes the sessions, and a VS Code window over all of them. The commands run
in this order in a clean `ubuntu:24.04` container with release v0.5.48. A counting run names the commit of this
page it ran from. Section 5 adds a person on a machine of their own, in their own VS Code, connected to the
lanes only through the git remote.

The rule for this page: a step needs only the released cockpit (with its release assets), git, tmux and
the documented installers (Claude Code, code-server; VS Code in section 5). A step that needs anything else is a **fault** in
the cockpit, not a prerequisite. Faults stay on this page, marked **FAULT**, with the change that fixes
each. The PR that fixes a fault changes this page too.

## Faults

v0.5.44 passed every item of section 4 as it stood (bb3). MH's own test on v0.5.44 (bb4, 22.12.) found that one lane asking
another does not work (item 14):

- **FAULT 14a** (rules): lane-b's answer on a thread lane-a opened did not wake lane-a: a rule could only match what a
  post itself carries, and an answer usually names no `to`. Fixed in v0.5.45 by `on-about-signer` (listen@1
  revision 3, #960) and 2.11's answer rules for each lane.
- **FAULT 14b** (this page): lane-a's posts to lane-b did not wake lane-b: 2.11 gave only lane-a a `to` rule. Fixed
  in 2.11.
- **FAULT 14c** (session module): with the lane open in a terminal at an idle prompt, a message was kept until the
  terminal was put in the background, when Claude Code showed a suggestion in the prompt. Fixed in v0.5.45 (#959): the
  session module counts a suggestion as an empty prompt and types the message.
- **FAULT 14d** (listener, lane@1; v0.5.45-rc1, bb6): lane-b's answer on lane-a's thread still did not wake lane-a.
  lane-b answered about the thread as `new-for` prints it, `https://kton.dev/o/<hex>`, and `on-about-signer` did not
  take that as the thread's id; and once woken, lane-a's `new-for` would not have listed the answer (lane-a's thread
  is in area-b, the answer names no `to`). Fixed in v0.5.45 (#968): the listener takes the node as the
  id, and lane@1 revision 4's `new-for` lists answers by another key on threads the lane opened (`via` `opened`).
- **FAULT 14e** (listener; v0.5.45-rc2, bb7): a post to lane-b on a thread lane-b opened woke lane-b twice: it
  matched lane-b's `to` rule and its `on-about-signer` rule, and the listener ran both, the second after the first
  wake was typed. Fixed in v0.5.45 (#973): rules that would make the same call for one claim (the same
  action, hole and value) make it once.
- **FAULT 5.9** (pane, session module; v0.5.45-rc2, bb8): after the conversation window over SSH (5.6.6, item 9)
  was closed, lane-a's take stayed: the row and the lead's list said conversation, and messages were kept, also with
  a terminal attached. Fixed in v0.5.45: the window over SSH refreshes and releases its take
  (#976), and the sweep releases a conversation take whose view is gone and whose lane is back in its pane (#977).

The recheck on v0.5.45-rc3 (bb7 and bb8, 22.12.) passed items 11 and 14 (all seven cases) and 5.6.6's items 8 and 9;
v0.5.45 is that commit.

MH's test of v0.5.45 on his Windows PC (23.12.) stopped at 5.2, the first time section 5's PowerShell path ran:

- **FAULT 5.2a** (keygen, Windows): `keygen` refused every key folder as "inside the repository" (ADR-016), also
  one beside the checkout, because the check took Windows' `..\` for a path inside. Fixed in v0.5.46.
- **FAULT 6.3/6.5** (this page; v0.5.46-rc2, bb9 and bb10): the second machine's `~/lanes`, cloned in 6.3 before
  the lead added lane-c in 6.5, neither read lane-c's branch nor trusted its key, so the rules on what lane-c signed
  woke nobody there and `new-for` kept listing what lane-c had answered. Fixed in 6.6: the second machine adds
  lane-c's source and trust itself. A post to lane-c that named its claims key id woke nobody either: 6.7 said
  `to=<lane-c's claims key>`, and the rule compares the field's text with the key's name; 6.7 now says
  `to=lane-c-claims`.
- **FAULT 5.2b** (this page): a person whose git reaches the host over HTTPS cloned the HTTPS address, and every
  cockpit command refused the checkout ("repo/remote mismatch"). Fixed in 5.2, which now says what such a person
  does.

They stay listed until MH's test passes 5.2 on Windows with v0.5.46 or later and 6.7 passes on two machines.

## 1 The machine

As root, on `ubuntu:24.04`: the packages, the lead's user `tester`, and the cockpit **`lanes` preset**
(`cockpit-lanes-linux-amd64`) from the release, checked against the release's `SHA256SUMS` and installed as
`/usr/local/bin/cockpit`. The session, listen and index modules are only in the `lanes` and `full` presets.
```sh
apt-get update
apt-get install -y ca-certificates curl git openssh-client tmux
useradd -m -s /bin/bash tester
mkdir -p /root/dl
cd /root/dl
B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48
curl -fsSLO $B/SHA256SUMS
curl -fsSLO $B/cockpit-lanes-linux-amd64
sha256sum --check --ignore-missing SHA256SUMS
install -m 0755 cockpit-lanes-linux-amd64 /usr/local/bin/cockpit
cockpit version
```
`cockpit version` says `v0.5.48` and the preset `lanes`.

`tester` is the lead: it runs the index, the session module, the listener and the window. As `tester`
(`su - tester`), install Claude Code with its installer (it puts `claude` in `~/.local/bin`), and download
the release's package tarballs and the workbench extension, checked against the same `SHA256SUMS`:
```sh
curl -fsSL https://claude.ai/install.sh | bash
mkdir -p ~/dl
cd ~/dl
B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48
curl -fsSLO $B/SHA256SUMS
curl -fsSLO $B/package-lane-1.tar.gz
curl -fsSLO $B/package-threads-1.tar.gz
curl -fsSLO $B/package-listen-1.tar.gz
curl -fsSLO $B/package-decisions-1.tar.gz
curl -fsSLO $B/package-member-1.tar.gz
curl -fsSLO $B/package-workgroup-1.tar.gz
curl -fsSLO $B/kton-workbench.vsix
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf package-lane-1.tar.gz
tar -xzf package-threads-1.tar.gz
tar -xzf package-listen-1.tar.gz
tar -xzf package-decisions-1.tar.gz
tar -xzf package-member-1.tar.gz
tar -xzf package-workgroup-1.tar.gz
ls ~/dl
```
`sha256sum` prints `OK` for each of the seven files. Each tarball extracts to the folder `cockpit install`
takes: `~/dl/lane@1`, `~/dl/threads@1`, `~/dl/listen@1`, `~/dl/decisions@1`, `~/dl/member@1`,
`~/dl/workgroup@1`. The asset names have no `@` (GitHub renames such an asset); the folders do.

**Sign Claude Code in by hand, once**, as `tester` in a new login shell (`exit`, then `su - tester`, so
`~/.local/bin` is on PATH): `claude`, then `/login`. No step can do this for you. The sign-in lives in
`~/.claude`; a new machine needs it again.

In a container: run it with `--init` (otherwise ended tmux and program processes stay `<defunct>`) and on
its **own network**, not `--network host`. With host networking, two such containers share `127.0.0.1`; the
second one's index cannot bind its port, and its cockpit silently uses the first container's index.

## 2 Lanes, sessions, listener

Paths: the lead's repository `~tester/lanes`, lane folders `~tester/lane-work/lane-{a,b}`, persona users
`persona-a` and `persona-b` with checkouts `~/work`. `<origin>` is the git remote all of them push to.

The page sets everything up on one machine. The personas can as well live on a second machine, so that every
message travels through the remote: there, do section 1 as root without the tester user, then 2.7 for each persona
(its own cockpit install is part of 2.7), with each persona's own copy of the remote's key as 2.1 says. Nothing
else changes: the lead's machine reads the personas only through `<origin>` (2.9).

The branch names on this page (`main`, `persona/a`, `lane/a`, …) assume a remote of their own. On a remote
shared with other runs, give every branch one prefix, for example `run1/main`, `run1/persona/a`, `run1/lane/a`,
and use the prefixed name wherever the page names a branch: `checkout -b`, `push`, `branch=` in 2.10 and
`federation add --branch` in 2.9. The lead's clone in 2.2 starts the branch: after `git clone`, run
`git switch -q --orphan run1/main` before `cockpit init` (an empty folder, even over another run's `main`), and
push it with `git push -q -u origin run1/main`. Every later clone (2.7, 2.8) takes `-b run1/main`.

For a hosted remote over ssh, `<origin>` is the ssh address the host gives for the repository today; a host
that moved its ssh address refuses the old one.

### 2.1 A remote everyone can push to

Any git remote works. Each user who pushes needs their own access to it. For ssh, each user needs their own
copy of the key with mode 600: ssh refuses a key that other users can read, so one shared key file
(for example, one mounted read-only into a container) has to be copied per user.

On a single machine, a shared bare repository is enough (as root; the group `lanes` and `safe.directory` below
are for this shared repository only, a hosted remote needs neither):
```sh
mkdir -p /srv/origin
git init -q --bare -b main /srv/origin/lanes.git
groupadd lanes
usermod -aG lanes tester
chgrp -R lanes /srv/origin/lanes.git
chmod -R g+rwX /srv/origin/lanes.git
git -C /srv/origin/lanes.git config core.sharedRepository group
find /srv/origin/lanes.git -type d -exec chmod g+s {} +
git config --system --add safe.directory /srv/origin/lanes.git
```
Without `safe.directory`, git refuses the root-owned shared repository ("dubious ownership"). The group
applies to a login after `usermod`: from here on, work as `tester` in a new login shell (`su - tester`).

### 2.2 The lead's repository
```sh
git config --global user.name "Lead"
git config --global user.email lead@example.invalid
git clone -q <origin> ~/lanes
cd ~/lanes
cockpit init
cockpit keygen lead
git add -A
git commit -q -m "cockpit set up"
git push -q -u origin main
```
The remote must exist before `init` (a clone gives it). Without an origin, `init` refuses and names
`git remote add origin`.

### 2.3 The index
The session module, `listen` and `session lanes` need a SPARQL index. The cockpit runs the pinned Oxigraph
binary as a process; install it once per machine:
```sh
cockpit index install
```
It downloads the v0.5.48 release's asset `oxigraph-0.5.11-linux-amd64` itself (else upstream's binary), checks
it against the sha256 compiled into the cockpit, and places it in `~/.cache/kton-cockpit/oxigraph/0.5.11/`.
Bytes that are not the pinned ones are refused. Offline, give it the same asset, downloaded and checked
against `SHA256SUMS` as in section 1: `cockpit index install --from oxigraph-0.5.11-linux-amd64`.
Nothing else runs it: the first query starts the daemon, and the next query after it ended starts it again.
With Docker available, `query.image` works too.

### 2.4 The neutral packages
From the tarballs extracted in section 1:
```sh
cd ~/lanes
cockpit install ~/dl/lane@1 --allow
cockpit install ~/dl/threads@1 --allow
cockpit install ~/dl/listen@1 --allow
cockpit ui list
```
`ui list` shows lane, listen and threads, all "allowed".

### 2.5 Turn the index on
```sh
cockpit config index.kind oxigraph
cockpit ask sparql --name lanes --bind TIER=self
cockpit index status
```
No `index.url` and no `query.image`: the first query starts the installed binary, and `index status` then names it
and its pin (before any query it says `daemon: not started`). The configuration stays the same on every machine; one without the binary says `cockpit index install`.

### 2.6 Rules scope, listen rules, session module
```sh
RULES=$(cockpit scope seed lanes | grep -o 'sha256:[0-9a-f]\{64\}' | head -1)
cockpit config claims.scopes "{\"lanes\":\"$RULES\"}"
cockpit config listen.rules '["lanes"]'
cockpit config claims.allowedModules '["session"]'
git add -A
git commit -q -m "lanes scope, listen rules, session module, index"
git push -q
```
`scope seed` prints the `claims.scopes` value and does not edit the config, so the next line sets it.

### 2.7 Persona users
As root:
```sh
useradd -m -s /bin/bash persona-a
useradd -m -s /bin/bash persona-b
```
With 2.1's shared bare repository on this machine, also put them in its group (a hosted remote needs no group):
```sh
usermod -aG lanes persona-a
usermod -aG lanes persona-b
```
Then for each persona, `X` being its letter (`a`, then `b`): as that persona (`su - persona-a`), install the
released cockpit:
```sh
mkdir -p ~/dl ~/.local/bin
cd ~/dl
B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48
curl -fsSLO $B/SHA256SUMS
curl -fsSLO $B/cockpit-lanes-linux-amd64
sha256sum --check --ignore-missing SHA256SUMS
install -m 0755 cockpit-lanes-linux-amd64 ~/.local/bin/cockpit
exit
```
and in a new login shell as the same persona (`su - persona-a`; it has `~/.local/bin` on PATH), make its own
key on its own branch:
```sh
X=a
git config --global user.name persona-$X
git config --global user.email persona-$X@example.invalid
git clone -q <origin> ~/work
cd ~/work
git checkout -q -b persona/$X
cockpit keygen persona-$X
git add -A
git commit -q -m "persona-$X keys"
git push -q -u origin persona/$X
exit
```
Never merge `main` into a persona branch later: it brings the lead's copy of the persona's public key into
the persona's checkout beside its own, and every command then fails with "one key is in two trust tiers".

### 2.8 The lane folders, each on its lane branch with its own key
As `tester`. A lane that proposes (section 4, step 4) needs `decisions@1` in its own folder: the lead installs it
only in 3.3, after the lane branches are cut. `cockpit install` commits each install itself.
```sh
mkdir -p ~/lane-work
for x in a b; do
  git clone -q <origin> ~/lane-work/lane-$x
  cd ~/lane-work/lane-$x
  git checkout -q -b lane/$x
  cockpit keygen lane-$x
  cockpit install ~/dl/decisions@1 --allow
  echo /.claude/settings.local.json >> .gitignore
  git add -A
  git commit -q -m "lane-$x key and .gitignore"
  git push -q -u origin lane/$x
done
```
The `.gitignore` line keeps out the per-machine hook settings that 2.14 writes.

### 2.9 Read the persona and lane branches, trust their keys by tier
```sh
cd ~/lanes
cockpit federation add persona-a <origin> --branch persona/a
cockpit federation add persona-b <origin> --branch persona/b
cockpit federation add lane-a <origin> --branch lane/a
cockpit federation add lane-b <origin> --branch lane/b
cockpit trust add personas persona-a --yes
cockpit trust add personas persona-b --yes
cockpit trust add lanes lane-a --yes
cockpit trust add lanes lane-b --yes
git add -A
git commit -q -m "federation sources and trust tiers personas, lanes"
git push -q
```

### 2.10 The lane claims
`key` is the id of the lane's **claims** key (`<name>-claims.pub`), as `trust list` prints it; the session
module compares it with the folder's signing key. `$RULES` is the lanes scope id from 2.6; in a shell that
lost it (after 2.7's `su`), the first line sets it again (a second seed of `lanes` refuses, naming the same id).
```sh
cd ~/lanes
RULES=$(cockpit scope seed lanes 2>&1 | grep -o 'sha256:[0-9a-f]\{64\}' | head -1)
KA=$(cockpit trust list | awk '/lane-a-claims.pub/{print $3}')
KB=$(cockpit trust list | awk '/lane-b-claims.pub/{print $3}')
cockpit say lane urn:kton:lane:lane-a session=lane-a key=$KA branch=lane/a areas=area-a rules=$RULES state=open --scope lanes
cockpit say lane urn:kton:lane:lane-b session=lane-b key=$KB branch=lane/b "areas=area-b, review" rules=$RULES state=open --scope lanes
```

### 2.11 The rules that wake a lane
Each lane has one rule per area (`on=opens on-field=area=<area>`), one rule for posts addressed to it
(`on=posts on-field=to=<its claims key>`), and one rule for answers on threads it opened
(`on=posts on-about-signer=<its claims key>`), and one for a thread it opened being closed (`on=closes
on-about-signer=<its claims key>`, threads@1 counts a `closes` as an answer): a post on or the closing of a thread the
lane's key opened wakes the lane when another key signed it, with or without `to`; the lane's own posts do not wake
it. A post with no `to` on a thread the lane
did not open wakes nobody. The rules are not derived from the lane claims: a change of areas needs new rules.
```sh
cockpit say listen-rule urn:kton:lane:lane-a on=opens on-field=area=area-a action=session.wake hole=lane-a value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-a on=posts on-field=to=lane-a-claims action=session.wake hole=lane-a value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-a on=posts on-about-signer=lane-a-claims action=session.wake hole=lane-a value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-a on=closes on-about-signer=lane-a-claims action=session.wake hole=lane-a value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-b on=opens on-field=area=area-b action=session.wake hole=lane-b value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-b on=opens on-field=area=review action=session.wake hole=lane-b value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-b on=posts on-field=to=lane-b-claims action=session.wake hole=lane-b value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-b on=posts on-about-signer=lane-b-claims action=session.wake hole=lane-b value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-b on=closes on-about-signer=lane-b-claims action=session.wake hole=lane-b value=id --scope lanes
cockpit listen rules
```
`listen rules` says "9 rule(s) in force".

### 2.12 The listener's key
The listener signs as an agent key. `keygen --agent` makes it without a checkout of its own. Run in `~/lanes`,
it writes both halves to `~/.kton-keys`, names that keyring in `.kton/local/identity.json`, and with `--tier`
puts the public halves into tier `agents` and names the tier in `trust.tiers`:
```sh
cd ~/lanes
cockpit keygen --agent lanes-listener --tier agents
git add -A
git commit -q -m "trust tier agents: the listener key"
git push -q
```

### 2.13 What a session runs
The session module runs **`claude` from PATH**: `claude --session-id <id>` for a new conversation,
`claude --resume <id>` when the transcript exists. `session adopt --hooks` writes
`.claude/settings.local.json` in the lane folder, so that Claude Code calls `cockpit session hook` itself.
**Without `--hooks` a session never registers, and its wakes stay kept with no error.**

### 2.14 The session home
```sh
cockpit session adopt lane-a ~/lane-work/lane-a 11111111-1111-4111-8111-111111111111 --hooks
cockpit session adopt lane-b ~/lane-work/lane-b 22222222-2222-4222-8222-222222222222 --hooks
cockpit session config tmux kton-session
cockpit session config lanes ~/lanes
cockpit session config lanesTier self
cockpit session config look 'new messages for your lane: in ~/lanes run cockpit ask sparql --name new-for --bind SESSION=<your lane name, the name of this folder: lane-a or lane-b> --bind TIER=self; answer each in this folder with cockpit say posts <its thread> "text=<your answer>" kind=answer cites=<its c>, or mark one that needs no answer with cockpit say read <its c>, then git push; when a message asks you for a decision, propose it instead with cockpit say proposes <its thread> "title=…" "text=…" "why=…" options=<a JSON array of {id, label, consequence}> recommended=<an option id> decider=<the key id of the one who asked: the 16 hex digits after the last / of the s column>, mark it read, then git push'
cockpit session config
cockpit session lanes
```
`session config` sets the home's `config.json` (`~/.local/state/kton-session/config.json`) one setting at a
time; the sessions are adopt's. `look` is typed as written into every woken session, the same line for each:
it has to say where to run the query and how a session finds its own lane name, or a session looks in its own
folder and finds nothing, and how to answer and how to propose, or a session reads its message and stops (or
answers a request for a decision with a post). Only a `posts` with
`kind=answer` counts as an answer to the request (Home's "Answers to your requests", `threads/answers-since`). From lane@1 revision 6 `cites` says which
message the answer is for: another one that arrived meanwhile stays in `new-for` until it is cited or marked with
`cockpit say read`. That starts with the lane's first `read`, which each lane signs once, below. `new-for` lists messages only: `lane@1` leaves out the
listener's own `listen-ran` rows. It lists what is in the lane's areas, what names the lane's key in `to`, and, from lane@1
revision 4, answers by another key on threads the lane opened (`via` `opened`), so a lane woken by its answer rule
finds the answer there. From lane@1 revision 5 each row carries the message's `title` before its `text`, so a question
asked only in an `opens`'s title is in the row. `session lanes` shows both sessions with `"from": "claim"` and `problems` `[]`.

**Each lane takes up the message-by-message rule once**, by marking its own lane claim read. It needs no message yet.
Without it a lane that only answers with `cites` keeps the older rule, and an answer still hides what arrived
meanwhile. The claim's id is the column `c` of the query `lane`, asked in `~/lanes`; the lane signs in its own folder:
```sh
cd ~/lanes
cockpit ask sparql --name lane --bind SESSION=lane-a --bind TIER=self
cockpit ask sparql --name lane --bind SESSION=lane-b --bind TIER=self
cd ~/lane-work/lane-a
cockpit say read <the c of lane-a>
git push
cd ~/lane-work/lane-b
cockpit say read <the c of lane-b>
git push
```
Lanes that ran before revision 6 do the same once it is installed, before their wake line stops telling them to read
whole threads.

### 2.15 Start the sessions and the listener
```sh
cockpit session start lane-a
cockpit session start lane-b
cockpit session list
tmux -L services new-session -d -s services -n listener -c ~/lanes "cockpit listen run --interval 5s --pull-every 5s --as lanes-listener >> ~/listen.log 2>> ~/listen.err"
```
`session list` shows both "● running". The listener's window starts the tmux server `services` (3.5 adds the
window's server to it). Without systemd, nothing restarts the listener if it ends. The listener pulls the
persona and lane branches every `--pull-every`.

### 2.16 A persona sends; a lane wakes
As `persona-b` (`su - persona-b`), with the lanes scope id from 2.6 (`echo $RULES` in the lead's shell, as set in 2.10):
```sh
cd ~/work
cockpit say opens <the lanes scope id from 2.6> "title=…" area=area-a "text=…"
```
Then as `tester`:
```sh
cockpit session wakes
```
It shows lane-a's wake "delivered", "typed".

## 3 A window over the lanes

### 3.1 code-server and the extension
As `tester`, with `kton-workbench.vsix` from section 1:
```sh
curl -fsSL https://code-server.dev/install.sh | sh -s -- --method standalone --prefix ~/.local
code-server --install-extension ~/dl/kton-workbench.vsix
code-server --install-extension Anthropic.claude-code
```
The second line installs the Claude Code extension from code-server's extension gallery. Item 10 opens a lane's
conversation in its conversation view. The extension uses `tester`'s Claude Code sign-in from section 1. The view
opens with the lane's folder as its working directory, which `session adopt` (2.14) has trusted, so Claude Code does
not ask to trust a folder. Opening the extension by hand in `~/lanes` asks to trust that folder.

### 3.2 The window's agent key
The same way as 2.12:
```sh
cd ~/lanes
cockpit keygen --agent window-agent --tier agents
git add -A
git commit -q -m "trust tier agents: the window key"
git push -q
```

### 3.3 Packages the views need
From the tarballs extracted in section 1:
```sh
cd ~/lanes
cockpit install ~/dl/decisions@1 --allow
cockpit install ~/dl/member@1 --allow
cockpit install ~/dl/workgroup@1 --allow
git push -q
```
Decisions shows "No decisions waiting for you".

### 3.4 The Sessions pane
The Sessions pane appears only when `.kton/local/host.json` maps the host source `workgroup/sessions`. The
cockpit writes it, in `~/lanes`:
```sh
cd ~/lanes
cockpit session host-config
```
It maps `workgroup/sessions` and the Start, Stop and Attach acts to `/usr/local/bin/cockpit session …` against
the session home of 2.14, and keeps the file's other entries; `--print` shows the file without writing it.
Without it, the window offers no pane and says once in its log: `side bar: workgroup/sessions is not
offered: its host source workgroup/sessions is not mapped in .kton/local/host.json ("sources")`.

### 3.5 Settings and start
- `~/.local/share/code-server/User/settings.json`: `kton.cockpit.path` `/usr/local/bin/cockpit`,
  `kton.identity.personKey` `lead`, `kton.identity.agentKey` `window-agent`, `kton.identity.personTiers`
  `["self"]` (see the extension's readme, "Two keys per window"), and `security.workspace.trust.enabled` `false`:
  without it the window opens `~/lanes` in Restricted Mode and the workbench extension does not run. For item 10's
  conversation view, also `kton.sessions.chat.extension` `anthropic.claude-code` and `kton.sessions.chat.openCommand`
  `claude-vscode.editor.open`. Left empty, Open conversation opens a terminal tab. They go in the user settings, so
  the window on the lane's folder has them too. Where the user settings serve other projects as well (a person's own
  VS Code), put `kton.cockpit.path` and the two `kton.sessions.chat.*` keys instead into each lane folder's
  `.vscode/settings.json` and keep that file out of git (`echo .vscode/ >> .git/info/exclude` in the folder):
  without them the window on the lane's folder runs the `cockpit` on `PATH`, which may be another version, and
  opens no conversation view. In a test setup, add `kton.identity.testKeys` `true`.
- `~/.config/code-server/config.yaml`: `bind-addr`, `auth: password`, `cert: false`, `ignore-last-opened: true`.
  Open conversation opens a second tab on the lane's folder (item 10). code-server remembers the last folder any
  tab opened and sends the bare address there. Without `ignore-last-opened`, the window's address would then open
  the lane's folder instead of `~/lanes`. In a container on its own network, bind `0.0.0.0:<port>` and open the
  container's address.

Then start the window:
```sh
tmux -L services new-window -d -n window "code-server ~/lanes >> ~/code-server.log 2>&1"
```

## 4 The workflow to check

A run counts when each of these is shown with the branch and commit it produced:

1. **Send:** the lead opens a thread to `area-b`; a persona opens one to `area-a`.
2. **Wake:** the listener types `look` into the woken lane's session within seconds (`cockpit session wakes`: "typed").
3. **Answer:** the lane's session reads its messages and answers with `posts` of `kind=answer`, as `look` says,
   signed with its lane key and pushed to its lane branch; Home counts it under "Answers to your requests".
4. **Propose and sign:** asked for a decision, a lane proposes on its own, as `look` says, with `decider=<the lead's claims key id>` (the `lead-claims.pub`
   id from `trust list`); the lead signs an option in the window's Decisions view. The toast says
   "Signed sha256:…", the row leaves, and the `decides` commit is pushed to `main`.
5. **Take and release:** `cockpit session take lane-a --as lead`; a message for lane-a is kept (the
   Sessions row says "1 open"); `cockpit session release lane-a` delivers it.
6. **Push:** after `git fetch`, every checkout (lead, lanes, personas) equals its branch on the remote.
7. **Window:** Home, Inbox, Decisions and Sessions show the lanes and their open messages.
8. **Idle, nobody has it open:** a message for a lane that is idle and open nowhere is handed over: the listener
   types `look` into its session (`cockpit session wakes`: "typed"). The row says `idle`.
9. **Open in terminal:** Open in terminal on a lane's row in the Sessions pane (or a click on the row) opens that
   lane's session in a terminal: you see it working, and what you type reaches it. A message for it is typed in as in
   8 when the prompt is empty; while you are typing, it waits for your turn. The row says `attached`.
10. **Open conversation:** Open conversation on the lane's row, next to Open in terminal, opens the lane's session
    in the Claude Code conversation view (the extension from 3.1), with its history. Nothing is typed into it. When a message arrives, the window says the lane has something
    new (for example "lane-a: 2 new, type check"); typing `check` in the conversation gives the lane its messages.
    The row says the lane's conversation is open and how many messages wait.
11. **Opening and closing never stop a lane:** opening the conversation view does not stop the lane or keep its
    messages from it. Closing it, or closing the whole window (even while the editor server keeps the extension host
    alive), hands the lane back to its own session with its history, running and woken as in 8. Closing a terminal
    of 9 does the same. Open in terminal afterwards shows the same session with its earlier output, not a new one.
12. **Stop and Start:** only Stop on a lane's row (asked first) ends its session; Start starts it again.
13. **Status:** after each step of 8 to 12, the row's state is right (`idle`, `attached`, `conversation` while its
    conversation is open, messages waiting) and equals the `status` that `cockpit session list` gives for that lane
    at that moment.
14. **Lane asks lane:** lane-a opens a thread to `area-b` (or posts to lane-b with `to=lane-b-claims`); lane-b is
    woken and answers on the thread; the answer wakes lane-a, and lane-a goes on with it. Checked three times: with
    lane-a open in a terminal (as in 9), open in the conversation view (as in 10), and in the background, open nowhere
    (as in 8).

Each of 1 to 14 has a screenshot. A step that fails is a FAULT, reported with its number.

## 5 A person on their own machine

A person works with the lanes from a machine of their own, in their own VS Code with the workbench extension: no
container, no code-server, no session module. The lanes, the session module and the listener keep running on the
lead's machine as sections 1 to 3 set them up. The two machines share only `<origin>`; the person needs their own
access to it (2.1). 5.6 adds the one other link: the person's ssh to the lead's machine, for the Sessions pane.

Everything of the person lives in one folder they pick, here `~/kton-test` (on Windows `$HOME\kton-test`): the
cockpit binary, the checkout `work`, the private keys `keys` and the VS Code workspace file. Nothing is put on
PATH, nothing needs root, and no user setting, shell profile or global git setting changes. **The person's
existing keys are never used**: `cockpit keygen` writes private keys to `$KTON_KEYS`, else `~/.kton-keys`, so
`KTON_KEYS` names the folder's `keys` for every `keygen` below. It is outside the checkout (keygen refuses a key
folder inside a repository). `keygen` writes the keys' absolute paths into the checkout's
`.kton/local/identity.json`; every later command, and the window, finds them there and needs no `KTON_KEYS`.

Who runs what: 5.1, 5.2 and 5.4 on the **person's machine**, 5.3 on the **lead's machine** as `tester`. The
person's machine needs git and VS Code with its `code` command; on Windows, Git for Windows and PowerShell
(`curl.exe` comes with Windows). Each command block is for a POSIX shell (Linux; on macOS take the `darwin`
asset and `shasum -a 256` for `sha256sum`); its Windows PowerShell twin is directly below it.

The order matters: 5.2 clones `main` after sections 2 and 3 (so the clone trusts the lead and the lanes) and
before 5.3 (the lead's trust of the person). Never merge `main` into the person's branch (2.7). On a remote
shared with other runs, prefix the branches as section 2 says: `git clone -b run1/main`, `run1/person/p`,
`--branch run1/main` and `--branch run1/person/p`.

### 5.1 The folder and the cockpit (person's machine)

The **`lanes` preset**: `main`'s configuration names the Oxigraph index (2.5), and the `minimal` preset has no
index module (`ask sparql needs the index module`). The window's views read through it. The binary goes into
the folder as `cockpit`, the Oxigraph binary into the cockpit's cache.
```sh
mkdir -p ~/kton-test
cd ~/kton-test
B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48
curl -fsSLO $B/SHA256SUMS
curl -fsSLO $B/cockpit-lanes-linux-amd64
curl -fsSLO $B/kton-workbench.vsix
sha256sum --check --ignore-missing SHA256SUMS
install -m 0755 cockpit-lanes-linux-amd64 cockpit
./cockpit version
./cockpit index install
```
```powershell
New-Item -ItemType Directory -Force "$HOME\kton-test" | Out-Null
cd "$HOME\kton-test"
$B = "https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48"
curl.exe -fsSLO "$B/SHA256SUMS"
curl.exe -fsSLO "$B/cockpit-lanes-windows-amd64.exe"
curl.exe -fsSLO "$B/kton-workbench.vsix"
foreach ($f in "cockpit-lanes-windows-amd64.exe", "kton-workbench.vsix") {
  $want = ((Get-Content SHA256SUMS | Where-Object { $_.EndsWith("  $f") }) -split " ")[0]
  if ((Get-FileHash $f -Algorithm SHA256).Hash -eq $want) { "${f}: OK" } else { "${f}: FAILED" }
}
Copy-Item cockpit-lanes-windows-amd64.exe cockpit.exe
.\cockpit.exe version
.\cockpit.exe index install
```
The check says `OK` for each file. `cockpit version` says `v0.5.48` and the preset `lanes`. `index install`
places Oxigraph 0.5.11 as 2.3 says.

### 5.2 The person's checkout, keys and branch (person's machine)

The person's own key `person-p` signs everything the person says: messages, answers and decisions, through the
window's sign dialog. The agent key `person-p-agent` is the window's second key (the extension's readme, "Two
keys per window"): it signs only records, and none of 5.5's steps makes one. `keygen --agent` is also what names
the keyring in `identity.json`, and the window signs with `say --as <person key>`, which takes the key from that
keyring. The person's checkout also reads the lead's branch, so claims the lead makes after the clone reach it.
The sources it reads and the keys it trusts are its own configuration, though, taken from `main` at the clone: a
lane the lead adds later is added here too, or its answers never show in the person's window (6.8).
```sh
cd ~/kton-test
export KTON_KEYS=~/kton-test/keys
git clone -q <origin> work
cd work
git config user.name person-p
git config user.email person-p@example.invalid
git checkout -q -b person/p
../cockpit keygen person-p
../cockpit keygen --agent person-p-agent --tier agents
../cockpit federation add lead <origin> --branch main
git add -A
git commit -q -m "person-p keys, the lead's branch as a source"
git push -q -u origin person/p
cat .kton/local/identity.json
```
```powershell
cd "$HOME\kton-test"
$env:KTON_KEYS = "$HOME\kton-test\keys"
git clone -q <origin> work
cd work
git config user.name person-p
git config user.email person-p@example.invalid
git checkout -q -b person/p
..\cockpit.exe keygen person-p
..\cockpit.exe keygen --agent person-p-agent --tier agents
..\cockpit.exe federation add lead <origin> --branch main
git add -A
git commit -q -m "person-p keys, the lead's branch as a source"
git push -q -u origin person/p
Get-Content .kton\local\identity.json
```
**If the person's git reaches the host over HTTPS, not ssh** (no ssh key on that machine, a credential manager
instead): every cockpit command compares the checkout's `origin` as written with `repo.remote` in
`cockpit.config.json`, which names `<origin>`, the ssh address. A checkout cloned from the HTTPS address is refused
("repo/remote mismatch"), and writing the HTTPS address into `repo.remote`, as the message suggests, would change the
lead's configuration for everyone. Instead the checkout keeps `<origin>` as written and lets git rewrite it to the
HTTPS address, in this checkout only. In place of `git clone -q <origin> work` and `cd work` above:
```sh
git -c "url.<https-prefix>.insteadOf=<ssh-prefix>" clone -q <origin> work
cd work
git config "url.<https-prefix>.insteadOf" "<ssh-prefix>"
```
```powershell
git -c "url.<https-prefix>.insteadOf=<ssh-prefix>" clone -q <origin> work
cd work
git config "url.<https-prefix>.insteadOf" "<ssh-prefix>"
```
`<ssh-prefix>` is `<origin>` up to and including the `:` after the host, `<https-prefix>` the start of the HTTPS
address the host gives for the same repository, up to the same path: for `git@github.com:org/lanes.git` and
`https://github.com/org/lanes.git` they are `git@github.com:` and `https://github.com/`. And in `federation add`
give the HTTPS address, `<origin-https>`, not `<origin>`: the cockpit fetches a source into a folder of its own,
outside this checkout, where the rewrite does not hold. The rest of 5.2 is the same.

`git config` without `--global` sets the name for this checkout only. `keygen person-p` says "this checkout signs
as person-p (.kton/local/identity.json), trusted in tier self"; `keygen --agent` says ".kton/local/identity.json
names this keyring now (identity.keyring)" and "trusted in tier agents". `identity.json` names `plankton_key`,
`nekton_key` and `keyring`, all in `~/kton-test/keys`. `KTON_KEYS` holds for this shell only.

The checkout trusts what `main` trusted when it was cloned: the lead in tier `self` (beside the person's own
keys), the lanes in tier `lanes`. Check that it reads the lead's lane claims:
```sh
../cockpit federation pull
../cockpit ask sparql --name lanes --bind TIER=self
```
```powershell
..\cockpit.exe federation pull
..\cockpit.exe ask sparql --name lanes --bind TIER=self
```
It lists each lane of 2.10 with `by` `lead-claims` and `byTier` `self`.

### 5.3 The lead reads and trusts the person (lead's machine)

As `tester`, after 5.2's push, the same way as 2.9:
```sh
cd ~/lanes
cockpit federation add person-p <origin> --branch person/p
cockpit trust add personas person-p --yes
git add -A
git commit -q -m "federation source person-p, trust tier personas"
git push -q
```
`trust add` takes the person's own keys (the tier `self` of `person/p`) and skips the lead's own keys there: "tier
personas: 2 key(s) added". The running listener reads the configuration at each pull and pulls `person/p` from
then on; nothing restarts. The person's agent key is in no tier of the lead's: it signs nothing the lanes read.

### 5.4 The window (person's machine)

A workspace file in the folder, outside the checkout, holds the window's settings: workspace settings, never
user settings (every `kton.*` setting is a window setting). `kton.cockpit.path` is the folder's binary;
`personKey` and `agentKey` are the keys of 5.2. `personTiers` `[]`: the person's own key counts by its key id;
a tier would count more keys than the person's (tier self here also holds the lead's keys, from the clone of
`main`).
`kton.federation.pullSeconds` 15 has the window pull the lane branches every 15 seconds (the default is 60).
```sh
cd ~/kton-test
cat > kton-test.code-workspace <<JSON
{
  "folders": [{"path": "work"}],
  "settings": {
    "kton.cockpit.path": "$HOME/kton-test/cockpit",
    "kton.identity.personKey": "person-p",
    "kton.identity.agentKey": "person-p-agent",
    "kton.identity.personTiers": [],
    "kton.identity.testKeys": true,
    "kton.federation.pullSeconds": 15
  }
}
JSON
code --profile kton-test kton-test.code-workspace
```
```powershell
cd "$HOME\kton-test"
$cockpit = "$HOME\kton-test\cockpit.exe" -replace '\\', '\\'
$ws = @"
{
  "folders": [{"path": "work"}],
  "settings": {
    "kton.cockpit.path": "$cockpit",
    "kton.identity.personKey": "person-p",
    "kton.identity.agentKey": "person-p-agent",
    "kton.identity.personTiers": [],
    "kton.identity.testKeys": true,
    "kton.federation.pullSeconds": 15
  }
}
"@
[IO.File]::WriteAllText("$HOME\kton-test\kton-test.code-workspace", $ws)
code --profile kton-test kton-test.code-workspace
```
`--profile kton-test` opens the workspace in a VS Code profile of its own, made empty on first use: the
extension is installed into that profile only, so the person's other windows neither get it nor lose a version
of it they have. The extension runs only in a trusted workspace (in Restricted Mode it does not run), and a
workspace setting cannot change that: the person trusts it once. If VS Code asks whether you trust the authors of the
files in this workspace, answer **Yes, I trust the authors**. If it does not ask, or the question was closed, the
status bar says **Restricted Mode**: click it, or run **Workspaces: Manage Workspace
Trust** from the Command Palette, and click **Trust**. The status bar then no longer says Restricted Mode. Then install the extension into the profile:
```sh
code --profile kton-test --install-extension kton-workbench.vsix
```
```powershell
code --profile kton-test --install-extension kton-workbench.vsix
```
It says the extension was installed. In the window, run **Developer: Reload Window** from the Command Palette.
The kton workbench appears in the activity bar; the status bar says `person/p as person-p · not checked` (on a
remote shared with other runs, the branch with its prefix, for example `run1/person/p`) and `TEST MODE`. To open the window again later: `code --profile kton-test
~/kton-test/kton-test.code-workspace`.

### 5.5 The workflow to check

The lanes scope id is the `about` of a message to the lanes: in `~/kton-test/work`, `../cockpit config
claims.scopes` prints it as `"lanes": "sha256:…"`. A run counts when each of these is shown with the branch and
commit it produced:

1. **Send to a lane:** Command Palette, **kton workbench: compose**, template `opens`. Fields: `about` the lanes
   scope id, `title` `Ask lane-b`, `area` `area-a`, `text` `Ask lane-b in area-b which day it is, wait for its
   answer, then answer me with it.` Send; the sign dialog names `person-p`; sign. The toast says "Signed sha256:…",
   and the `opens` commit is on `person/p` at `<origin>`. On the lead's machine, `cockpit session wakes` shows
   lane-a's wake "typed" within the listener's `--pull-every`.
2. **The answer arrives:** lane-a answers on the person's thread with a `posts` of `kind=answer` (as `look`
   says), or first says that it asks lane-b. Within `kton.federation.pullSeconds` the window shows it in the
   Inbox; an answer is counted under Home's "Answers to your requests".
3. **Lane asks lane:** lane-a opens a thread to `area-b` (or posts to lane-b); lane-b is woken and answers on it;
   the answer wakes lane-a (`cockpit session wakes` on the lead's machine: lane-a "typed" again, or "context" when it
   was still working and waited for the answer; both are right). The person's
   Inbox shows lane-a's thread and lane-b's answer, signed by `lane-a-claims` and `lane-b-claims` in tier `lanes`.
4. **The asker answers the person:** lane-a posts lane-b's answer on the person's thread, `kind=answer`. Home
   counts it under "Answers to your requests".
5. **The person signs a decision:** compose a second `opens` as in 1, `title` `Pick a colour`, `area` `area-a`,
   `text` `I need a decision from you: red or blue? Propose it to me.` lane-a proposes with `decider=` the
   person's claims key id. The Decisions view and Home's "Decisions waiting" show it. Choose an option and sign it
   in the sign dialog: the toast says "Signed sha256:…", the row leaves, and the `decides` commit is on
   `person/p` at `<origin>`. On the lead's machine, `cockpit federation pull` and then `cockpit ask sparql
   --name decided` list it with `by` `person-p-claims`, `byTier` `personas` and `byDecider` `true`.

After `git fetch`, `~/kton-test/work` equals `person/p` at `<origin>`. Each of 1 to 5 has a screenshot. A step
that fails is a FAULT, reported with its number and the prefix `5.`.

### 5.6 The lanes of every machine (person's machine)

The person's Sessions pane lists the sessions of the lead's machine beside those of their own, each group named
after its machine, and opens, stops and starts them there over ssh. The person's machine runs no tmux and no session
module: its cockpit asks the lead's cockpit over ssh. Its list of other machines is kept in a session home inside
the folder, `~/kton-test/session`; no user setting, shell profile or ssh configuration changes.

5.6 needs **v0.5.48** on both machines: its cockpit has the feature words `session.machines`
and `session.open-request` (kton-cockpit #965), and its `kton-workbench.vsix` the Sessions pane over machines (#964).
The lead's cockpit takes the open request of 5.6.5 and starts lanes asked over ssh.

`<lead>` is how the person's ssh reaches `tester` on the lead's machine: an alias of their own ssh configuration, or
`tester@<address>`. ssh must log in without asking anything: the cockpit runs it with `BatchMode=yes`, so a key with
a passphrase needs the ssh agent, and the first connection's host key question is answered once by hand in 5.6.2.
The same name is the host of the Remote - SSH windows in 5.6.4 and 5.6.5. Windows: `ssh.exe`, the OpenSSH client of
Windows 10 and later, on PATH. The lead's machine runs a POSIX shell.

#### 5.6.1 The cockpit and the extension of v0.5.48

**Lead's machine**, as root, as section 1 installed v0.5.48:
```sh
cd /root/dl
B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48
curl -fsSLO $B/SHA256SUMS
curl -fsSLO $B/cockpit-lanes-linux-amd64
sha256sum --check --ignore-missing SHA256SUMS
install -m 0755 cockpit-lanes-linux-amd64 /usr/local/bin/cockpit
cockpit version
```
Then as `tester`, the extension for the windows over SSH:
```sh
cd ~/dl
B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48
curl -fsSLO $B/SHA256SUMS
curl -fsSLO $B/kton-workbench.vsix
sha256sum --check --ignore-missing SHA256SUMS
```
The running lanes keep running; the next command of each uses the new cockpit. **The listener does not change by
itself:** the running one is still the old program. Stop it and start it again, as `tester`, with the same command:
```sh
tmux -L services respawn-window -k -t services:listener
```
The lead's listener (2.15) reads from the start and runs only what it has not run yet, so a message that came in
between still wakes its lane. One started with `--since now` (6.6) begins at the present: a lane finds such a
message in `new-for` at its next wake. Do this on every machine that has a listener, before anyone signs a rule with
a field that is new in this version: an old listener ignores a field it does not know and wakes on more than the
rule says.

Before you sign a new rule for lanes that already have posts, start the lead's listener at the present; otherwise it
also wakes for older posts the rule matches:
```sh
tmux -L services respawn-window -k -t services:listener "cockpit listen run --since now --interval 5s --pull-every 5s --as lanes-listener >> ~/listen.log 2>> ~/listen.err"
```
Sign the rule when a new line with a cursor stands in `~/listen.log`. Keep `--since now` from then on; the short
command above repeats it. The listener of 6.6 has it already.

**Person's machine.** Close the person's window first. Then:
```sh
cd ~/kton-test
B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48
curl -fsSLO $B/SHA256SUMS
curl -fsSLO $B/cockpit-lanes-linux-amd64
curl -fsSLO $B/kton-workbench.vsix
sha256sum --check --ignore-missing SHA256SUMS
install -m 0755 cockpit-lanes-linux-amd64 cockpit
./cockpit version
code --profile kton-test --install-extension kton-workbench.vsix --force
code --profile kton-test --install-extension ms-vscode-remote.remote-ssh
```
```powershell
cd "$HOME\kton-test"
$B = "https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.48"
curl.exe -fsSLO "$B/SHA256SUMS"
curl.exe -fsSLO "$B/cockpit-lanes-windows-amd64.exe"
curl.exe -fsSLO "$B/kton-workbench.vsix"
foreach ($f in "cockpit-lanes-windows-amd64.exe", "kton-workbench.vsix") {
  $want = ((Get-Content SHA256SUMS | Where-Object { $_.EndsWith("  $f") }) -split " ")[0]
  if ((Get-FileHash $f -Algorithm SHA256).Hash -eq $want) { "${f}: OK" } else { "${f}: FAILED" }
}
Copy-Item -Force cockpit-lanes-windows-amd64.exe cockpit.exe
.\cockpit.exe version
code --profile kton-test --install-extension kton-workbench.vsix --force
code --profile kton-test --install-extension ms-vscode-remote.remote-ssh
```
On both machines `cockpit version` says `v0.5.48`, the preset `lanes`, and lists `session.machines` and
`session.open-request` among its features. On the person's machine both extensions go into the profile `kton-test`
only; Remote - SSH (`ms-vscode-remote.remote-ssh`) opens the windows on the lead's machine.

#### 5.6.2 ssh reaches the lead's cockpit (person's machine)

The same in a POSIX shell and in PowerShell:
```sh
ssh <lead> cockpit version
ssh <lead> cockpit session list --json
```
The first says `cockpit v0.5.48`. The second prints a JSON list with `lane-a` and `lane-b`, each with its `dir` on
the lead's machine (`/home/tester/lane-work/lane-a`, …). Answer the first connection's question about the host key
with `yes`; after that ssh asks nothing. If ssh asks for a password, `<lead>` has no key the person's ssh uses: fix
that in the person's own ssh setup first.

Two other answers and what they mean:
- `cockpit: command not found`: the cockpit is not on the PATH a command over ssh gets there. Add `--cockpit
  /usr/local/bin/cockpit` to `machine add` in 5.6.3.
- `[]`: the lanes' session home there is set only in an interactive shell. Add `--home <that folder>` to `machine
  add` in 5.6.3. On the lead of this page it is the default, `~/.local/state/kton-session` (2.14), and neither flag
  is needed.

#### 5.6.3 The lead's machine in the folder's session home (person's machine)

`KTON_SESSION_HOME` names the folder's session home for these commands, in this shell only (as `KTON_KEYS` did in
5.2). `session host-config` writes it into the checkout's `.kton/local/host.json`, where the window reads it: nothing
else needs it.
```sh
cd ~/kton-test/work
export KTON_SESSION_HOME=~/kton-test/session
../cockpit session machine add lead --ssh <lead>
../cockpit session machine list
../cockpit session host-config
../cockpit session list --json --machines
```
```powershell
cd "$HOME\kton-test\work"
$env:KTON_SESSION_HOME = "$HOME\kton-test\session"
..\cockpit.exe session machine add lead --ssh <lead>
..\cockpit.exe session machine list
..\cockpit.exe session host-config
..\cockpit.exe session list --json --machines
```
`machine add` says `lead: added (ssh <lead>, cockpit session …)`, makes `~/kton-test/session` and writes `machines`
into its `config.json`. `machine list` says `lead: ssh <lead>, cockpit session …, its own session home`.

`host-config` says `wrote …/kton-test/work/.kton/local/host.json` and the four lines it mapped, each with the folder's
session home and cockpit:
```
  workgroup/sessions: KTON_SESSION_HOME=…/kton-test/session …/kton-test/cockpit session list --json --machines
  workgroup/attach: KTON_SESSION_HOME=…/kton-test/session …/kton-test/cockpit session attach '${name}' [--machine M]
  workgroup/start: KTON_SESSION_HOME=…/kton-test/session …/kton-test/cockpit session start '${name}' [--machine M]
  workgroup/stop: KTON_SESSION_HOME=…/kton-test/session …/kton-test/cockpit session stop '${name}' [--machine M]
```
In the file each of the four entries has `"env": {"KTON_SESSION_HOME": …}` and `"machines": true`: the window reads
the list as one of every machine, and adds `--machine lead` to start, stop and attach on a row of `lead`. `host.json`
is local to the checkout and never committed.

`session list --json --machines` answers `{"machines": [...], "problems": []}`: first this machine (`machine` its
host name, `local: true`, `sessions` `[]`), then `lead` (`dest` `<lead>`, `stale: false`, an `asOf` time, and the rows
of 5.6.2). A machine that does not answer within 15 seconds is in `problems` with its reason, and its group keeps its
last good rows with `stale: true`. `machine add` of the name again changes it; `session machine remove lead` takes it
away (run `host-config` again after either).

#### 5.6.4 VS Code on the lead's machine, once (person's machine)

A window over SSH on the lead's machine runs its extensions there, so the workbench and Claude Code are installed
there once, with three settings. Open a window on `tester`'s home over SSH, in the profile `kton-test`:
```sh
code --profile kton-test --remote ssh-remote+<lead> /home/tester
```
On the first one, VS Code installs its server on the lead's machine (that machine needs access to VS Code's download
server). It may ask whether you trust the authors of the files in this folder, at the latest when you open a terminal
there: click **Trust Folder & Continue** (shown as **Yes, I trust the authors** in the other form of the question, and
as **Trust Workspace & Continue** for a `.code-workspace` file). In that window's terminal, which runs on the lead's
machine as `tester`:
```sh
code --install-extension ~/dl/kton-workbench.vsix --force
code --install-extension anthropic.claude-code
```
Then Command Palette, **Preferences: Open Remote Settings (JSON) (SSH: `<lead>`)**, and these keys in it:
`kton.cockpit.path` `/usr/local/bin/cockpit`, `kton.sessions.chat.extension` `anthropic.claude-code`
and `kton.sessions.chat.openCommand` `claude-vscode.editor.open`. They are the settings of every window on the lead's
machine, not the person's workspace file. Claude Code there uses `tester`'s sign-in from section 1.

To see which workbench this window runs, here and after every update: **Output**, channel **kton cockpit workbench**.
Its first line names the version and the folder the extension runs from. An update is installed the same way, in the
terminal of the window over SSH. Installed outside the VS Code profile the window uses, it changes nothing there: the
old version keeps running, and nothing says so.
Close the window.

#### 5.6.5 The window over both machines (person's machine)

Open the person's window again (`code --profile kton-test ~/kton-test/kton-test.code-workspace`). The Sessions pane
has one group per machine, open: first `lead` with `2 sessions` (`· 1 waiting for you` when one waits), then this
machine, named by its host name, with `0 sessions`. The tooltip of `lead` says `lead over SSH (<lead>)`. The rows
under `lead` are lane-a and lane-b with their state (`● running`, `idle`, …), read again every 10 seconds; a lane of
the same name on two machines is two rows.

**Open in terminal** (or a click on the row) on lane-a under `lead` opens a terminal named `lane-a @lead` running
`cockpit session attach lane-a --machine lead`, that is `ssh -o BatchMode=yes -t <lead> cockpit session attach
lane-a`: a tmux client on the lead's machine like one there. It shows lane-a's session; what you type reaches it. The
lead's module counts it as attached: the row says `attached`, and `ssh <lead> cockpit session list` shows lane-a
`attached`. A message for lane-a is typed into it as in 4's item 9. Closing the terminal detaches; the lane keeps
running. On Windows the terminal runs the cockpit directly.

**Open conversation** on lane-a under `lead` first leaves a request on the lead's machine (`cockpit session
open-request lane-a --machine lead`; it waits 120 seconds), then opens a new VS Code window on
`vscode-remote://ssh-remote+<lead>/home/tester/lane-work/lane-a`. That window claims the request as it starts
(`cockpit session open-request --claim --dir /home/tester/lane-work/lane-a --json` there; if VS Code first asks
whether you trust the authors of the lane's folder, click **Trust Folder & Continue** or **Yes, I trust the
authors**, whichever it shows, within the request's 120 seconds), stays quiet as a
conversation window (its status bar says `lane-a conversation · close this tab to hand it back`), and opens lane-a's
session in the Claude Code conversation view with its history, as 4's item 10 says. The row under `lead` says the
conversation is open. Closing it, or the window, hands lane-a back to its session on the lead's machine, as 4's item
11 says. Without Remote - SSH in the profile it says `Can't open lane-a on lead: the Remote - SSH extension
(ms-vscode-remote.remote-ssh) is needed to open a window on another machine`.

**Stop** on lane-b under `lead` asks first: "Stop lane-b? Its session ends; its messages wait until it is started
again.", with Cancel first. Stop runs host.json's stop line with `--machine lead`; the row says `Done · lane-b:
stopped`, then stopped, and `ssh <lead> cockpit session list` shows lane-b `— stopped`. The lead's module refuses as it
does there, for example `Failed · cockpit: session.input: lane-b has typed or queued input; left running`.

**Start** on lane-b under `lead` says `Done · lane-b: started (tmux -L kton-session, session lane-b)`, also when no
lane runs there any more. The lead's module runs `claude` from the session's PATH or `~/.local/bin`; one it cannot
find is `Failed · cockpit: session.program: claude is not on the PATH the session gets (…) nor in
/home/tester/.local/bin; …`, and one that ends within 2 seconds is `Failed · cockpit: session.start: lane-b ended as it
started: <its last line>`.

When the lead's machine cannot be reached, its group says `cannot be reached · as of HH:MM` (the time of its last
good read), its rows keep that read's state with `as of HH:MM, lead cannot be reached` first in their tooltip, and
they have no buttons and no click.

#### 5.6.6 The workflow to check

With the lanes running on the lead's machine (2.15) and 5.6.1 to 5.6.5 done, numbered on from 5.5:

6. **Both machines:** the Sessions pane shows the group `lead` with lane-a and lane-b and their states, and the
   group of the person's machine; `../cockpit session list --json --machines` in `~/kton-test/work`, with
   `KTON_SESSION_HOME` as in 5.6.3, gives the same.
7. **Open in terminal on the lead's machine:** Open in terminal on lane-a under `lead` opens `lane-a @lead` with
   lane-a's session; the row says `attached`. Compose to lane-a as in 5.5's item 1: the listener types `look` into
   that terminal, and `ssh <lead> cockpit session wakes` shows lane-a's wake "typed". Close the terminal: the row no
   longer says `attached`.
8. **Open conversation on the lead's machine:** Open conversation on lane-a under `lead` opens a VS Code window over
   SSH on `/home/tester/lane-work/lane-a` with lane-a's conversation and its history; the row says the conversation
   is open.
9. **Closing hands it back:** closing that window hands lane-a back to its session on the lead's machine: `ssh <lead>
   cockpit session list` shows lane-a running, and a message for it is typed as in 7.
10. **Stop and Start:** Stop on lane-b under `lead` asks first; Cancel leaves it running; Stop ends it, and the row and
    `ssh <lead> cockpit session list` say stopped. Start on the row starts it again, and the row says running.

Each of 6 to 10 has a screenshot. A step that fails is a FAULT, reported with its number and the prefix `5.`.

## 6 Lanes on a second machine

A second machine runs lanes of its own: its own lanes checkout and keys, its own listener, its own `look` line and
its own session home. It reaches the lead's machine only through `<origin>`, as the personas do (2.9). This section
adds one lane, `lane-c` (area `area-c`), on the second machine. Each listener follows only the rules of its own
machine's lanes: the lead's follows the rules scope `lanes` (2.6), the second machine's a scope `lanes-2`. A rule in
the other scope wakes nobody on that machine and signs nothing there.

Steps marked (lead) run as `tester` on the lead's machine in `~/lanes`, steps marked (second machine) as `tester` on
the second machine. Every path, user and branch name is as in section 2; on a shared remote, prefix the branches as
section 2 says.

### 6.1 The machine (second machine)
Section 1 on the second machine, the same way: the packages, `tester`, the `lanes` preset, Claude Code signed in, the
release's tarballs in `~/dl`. Then, as `tester`, the index binary (2.3) and the remote's key as 2.1 says:
```sh
cockpit index install
git config --global user.name "Second machine"
git config --global user.email second@example.invalid
```

### 6.2 The second rules scope (lead)
```sh
cd ~/lanes
RULES=$(cockpit scope seed lanes 2>&1 | grep -o 'sha256:[0-9a-f]\{64\}' | head -1)
RULES2=$(cockpit scope seed lanes-2 | grep -o 'sha256:[0-9a-f]\{64\}' | head -1)
cockpit config claims.scopes "{\"lanes\":\"$RULES\",\"lanes-2\":\"$RULES2\"}"
git add -A
git commit -q -m "rules scope lanes-2 for the second machine"
git push -q
echo $RULES2
```
The first line sets `$RULES` again (a second seed of `lanes` refuses, naming the same id). `listen.rules` stays
`["lanes"]` here: the lead's listener does not follow `lanes-2`.

### 6.3 The second machine's lanes checkout, its listener key (second machine)
The checkout is a clone of `main` on a branch of its own, so it never pushes to the lead's branch, and it reads the
lead's branch as a source, so the lane claims and rules the lead says later reach it. It has no identity of its own:
`keygen --agent` in a checkout with no identity names the keyring alone in `.kton/local/identity.json`, which is what
`listen run --as` signs with.
```sh
git clone -q <origin> ~/lanes
cd ~/lanes
git checkout -q -b machine/2
cockpit keygen --agent lanes-listener-2 --tier agents
cockpit federation add lead <origin> --branch main
cockpit config listen.rules '["lanes-2"]'
git add -A
git commit -q -m "second machine: listener key, the lead's branch, rules scope lanes-2"
git push -q -u origin machine/2
cat .kton/local/identity.json
```
`identity.json` names only `keyring` (`~/.kton-keys`, absolute). The checkout trusts what `main` trusted: the lead
in tier `self`, the lanes in tier `lanes`, the listener keys in tier `agents`.

### 6.4 The lane folder (second machine)
As 2.8, for `lane-c`:
```sh
mkdir -p ~/lane-work
git clone -q <origin> ~/lane-work/lane-c
cd ~/lane-work/lane-c
git checkout -q -b lane/c
cockpit keygen lane-c
cockpit install ~/dl/decisions@1 --allow
echo /.claude/settings.local.json >> .gitignore
git add -A
git commit -q -m "lane-c key and .gitignore"
git push -q -u origin lane/c
```

### 6.5 The lead reads, trusts and claims lane-c (lead)
As 2.9 to 2.11, for `lane-c`, with its rules in scope `lanes-2` and its lane claim naming that scope:
```sh
cd ~/lanes
RULES2=$(cockpit scope seed lanes-2 2>&1 | grep -o 'sha256:[0-9a-f]\{64\}' | head -1)
cockpit federation add lane-c <origin> --branch lane/c
cockpit trust add lanes lane-c --yes
git add -A
git commit -q -m "federation source and trust: lane-c"
git push -q
KC=$(cockpit trust list | awk '/lane-c-claims.pub/{print $3}')
cockpit say lane urn:kton:lane:lane-c session=lane-c key=$KC branch=lane/c areas=area-c rules=$RULES2 state=open --scope lanes
cockpit say listen-rule urn:kton:lane:lane-c on=opens on-field=area=area-c action=session.wake hole=lane-c value=id --scope lanes-2
cockpit say listen-rule urn:kton:lane:lane-c on=posts on-field=to=lane-c-claims action=session.wake hole=lane-c value=id --scope lanes-2
cockpit say listen-rule urn:kton:lane:lane-c on=posts on-about-signer=lane-c-claims action=session.wake hole=lane-c value=id --scope lanes-2
cockpit say listen-rule urn:kton:lane:lane-c on=closes on-about-signer=lane-c-claims action=session.wake hole=lane-c value=id --scope lanes-2
cockpit listen rules
```
`listen rules` here still says "9 rule(s) in force": the lead's listener follows `lanes` only.

### 6.6 The second machine reads and trusts lane-c, its session home and the listener (second machine)
The lane claims and rules the lead says reach the second machine through the lead's branch, but the sources a checkout
reads and the keys it trusts are its own configuration: `~/lanes` here was cloned in 6.3, before the lead added lane-c
in 6.5, so it adds lane-c's branch and trusts its key itself. Without it the second machine cannot read lane-c's own
answers (`new-for` keeps listing what lane-c answered) and does not know the key `lane-c-claims`, so the rules on what
lane-c signed (`on-about-signer=lane-c-claims`) wake nobody. A rule `on-field=to=lane-c-claims` compares the field's
text, so a post names the key (`to=lane-c-claims`), not its key id. Then, as 2.14 and 2.15, its session home with this
machine's lane and its own `look` line, which names lane-c and this machine's `~/lanes`:
```sh
cd ~/lanes
cockpit federation add lane-c <origin> --branch lane/c
cockpit trust add lanes lane-c --yes
git add -A
git commit -q -m "second machine: federation source and trust: lane-c"
git push -q
cockpit federation pull
cockpit trust list
cockpit listen rules
cockpit session adopt lane-c ~/lane-work/lane-c 33333333-3333-4333-8333-333333333333 --hooks
cockpit session config tmux kton-session
cockpit session config lanes ~/lanes
cockpit session config lanesTier self
cockpit session config look 'new messages for your lane: in ~/lanes run cockpit ask sparql --name new-for --bind SESSION=lane-c --bind TIER=self; answer each in this folder with cockpit say posts <its thread> "text=<your answer>" kind=answer cites=<its c>, or mark one that needs no answer with cockpit say read <its c>, then git push; when a message asks you for a decision, propose it instead with cockpit say proposes <its thread> "title=…" "text=…" "why=…" options=<a JSON array of {id, label, consequence}> recommended=<an option id> decider=<the key id of the one who asked: the 16 hex digits after the last / of the s column>, mark it read, then git push'
cockpit session lanes
cockpit session start lane-c
tmux -L services new-session -d -s services -n listener -c ~/lanes "cockpit listen run --since now --interval 5s --pull-every 5s --as lanes-listener-2 >> ~/listen.log 2>> ~/listen.err"
```
lane-c takes up the message-by-message rule once, as in 2.14: the `c` from `cockpit ask sparql --name lane --bind
SESSION=lane-c --bind TIER=self` in `~/lanes`, then in `~/lane-work/lane-c` `cockpit say read <that c>` and `git push`.
`trust list` shows `lane-c.pub` and `lane-c-claims.pub` in tier `lanes`; `listen rules` says "4 rule(s) in force"
(lane-c's, from `lanes-2`); `session lanes` shows lane-c with `"from": "claim"`, and `problems` names only the lanes
of other machines (lane-a, lane-b): nothing runs them here. `--since now` starts the listener at the feed's end as its
first pull leaves it: its jobs journal is new on this machine, and from the beginning it would wake lane-c, and sign a
`listen-ran`, for every matching claim said before. The first line of `~/listen.log` names a cursor and `"ran":[]`.

To install a package in `~/lanes` on this machine later, or a newer revision of one, name the listener's key, since this
checkout has no identity to sign with: `cockpit install <package> --allow --as lanes-listener-2`.

### 6.7 The workflow to check
With the lanes of section 2 running on the lead's machine and 6.1 to 6.6 done:

1. **A persona wakes lane-c:** as `persona-b` on the lead's machine, `cockpit say opens <the lanes scope id> "title=…"
   area=area-c "text=…"`. On the second machine `cockpit session wakes` shows lane-c's wake "delivered", "typed", and
   lane-c answers. On the lead's machine `cockpit session wakes` shows no wake for it.
2. **lane-a asks lane-c:** in lane-a's session, ask it to post to lane-c (`to=lane-c-claims`, as 4's item 14 does) on
   a thread it opens. lane-c is woken on the second machine and answers; its answer wakes lane-a on the lead's
   machine, and lane-c's `new-for` on the second machine no longer lists that thread.
3. **lane-c asks lane-a:** in lane-c's session, ask it to post to lane-a (`to=lane-a-claims`). lane-a is woken on the
   lead's machine and answers; its answer wakes lane-c on the second machine.
4. **Nothing of the past:** `~/listen.log` on the second machine has no `listen-ran` for a claim said before its
   listener started, and the lead's `~/listen.log` none for lane-c's rules.

A step that fails is a FAULT, reported with its number and the prefix `6.`.

### 6.8 A lane added later (every other checkout that reads the lanes)
The lead's `federation add` and `trust add` (as 6.5's) change the lead's checkout only. Every other checkout that
reads the lanes took its sources and trust from `main` when it was cloned, and a lane added after that is unknown
to it: the person's checkout of 5.2 lists no answer from that lane ("No answer yet" under a thread it answered),
and a second machine's `~/lanes` wakes nobody on what the lane signed (6.6). So for each lane added later, in each
of those checkouts — the person's `work` of 5.2, and `~/lanes` on every machine other than the one the lane was
added on:
```sh
cockpit federation add <lane> <origin> --branch <the lane's branch>
cockpit trust add lanes <lane> --yes
git add -A
git commit -q -m "federation source and trust: <lane>"
git push -q
cockpit federation pull
cockpit trust list
```
In the person's checkout the commands are 5.2's: `../cockpit`, and in PowerShell `..\cockpit.exe`; a person whose
git reaches the host over HTTPS gives `federation add` the HTTPS address, `<origin-https>`, as 5.2 says (the cockpit
fetches into a folder of its own, where the checkout's `insteadOf` does not hold):
```powershell
..\cockpit.exe federation add <lane> <origin-https or origin> --branch <the lane's branch>
..\cockpit.exe trust add lanes <lane> --yes
git add -A
git commit -q -m "federation source and trust: <lane>"
git push -q
..\cockpit.exe federation pull
..\cockpit.exe trust list
```
For lane-c of this section that is the person's checkout (6.6 did the second machine's), with
`--branch lane/c`. `trust list` there shows
`lane-c.pub` and `lane-c-claims.pub` in tier `lanes`; an answer lane-c gives to the person then shows under the
person's thread.
