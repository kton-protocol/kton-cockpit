# Lanes from a fresh machine

This page sets up the lane system from nothing: a lead, two lanes with their own Claude Code sessions, two
persona users, the listener that wakes the sessions, and a VS Code window over all of them. Every command
was run in this order in a clean `ubuntu:24.04` container with release v0.5.39. A counting run names the
commit of this page it ran from.

The rule for this page: a step needs only the released cockpit (with its release assets), git, tmux and
the documented installers (Claude Code, code-server). A step that needs anything else is a **fault** in
the cockpit, not a prerequisite. Faults stay on this page, marked **FAULT**, with the change that fixes
each. The PR that fixes a fault changes this page too.

## Open faults

| Step | Fault | Fixed by |
|---|---|---|
| 2.3 | The index needs a separate Oxigraph program without Docker | #PR2 (`cockpit index install`, the daemon as a process; in the next release) |
| 2.12 | The listener's key needs a throwaway checkout and a hand edit of `.kton/local/identity.json` (`keyring`) | #868 (`cockpit keygen --agent`; in the next release) |
| 2.14 | v0.5.39's `lane@1` (revision 1): `new-for` also lists the listener's own `listen-ran` rows | #867 (`lane@1` revision 2, merged; in the next release) |
| 2.14 | The session home's `config.json` is written by hand | #876 (`cockpit session config`, merged; in the next release) |
| 3.4 | `workgroup@1` installs only from an unreleased source checkout | the next release's package assets (#866) |
| 3.5 | The window's `.kton/local/host.json` (Sessions pane) has no cockpit command | #875 (`cockpit session host-config`, merged; in the next release) |

## 1 The machine

- `ubuntu:24.04`, packages `ca-certificates curl git openssh-client tmux`.
- The cockpit **`lanes` preset** (`cockpit-lanes-linux-amd64`) from the release, checked against the
  release's `SHA256SUMS` and installed as `/usr/local/bin/cockpit`. The session, listen and index modules
  are only in the `lanes` and `full` presets. Keep `kton-workbench.vsix` from the same release for section 4.
- A non-root user, here `tester`: the lead. It runs the index, the session module, the listener and the window.
- Claude Code for that user, with its installer: `curl -fsSL https://claude.ai/install.sh | bash` (puts
  `claude` in `~/.local/bin`, which a login shell has on PATH).
- **Sign Claude Code in by hand, once**, as that user: `claude`, then `/login`. No step can do this for you.
  The sign-in lives in `~/.claude`; a new machine needs it again.

In a container: run it with `--init` (otherwise ended tmux and program processes stay `<defunct>`) and on
its **own network**, not `--network host`. With host networking, two such containers share `127.0.0.1`; the
second one's index cannot bind its port, and its cockpit silently uses the first container's index.

## 2 Lanes, sessions, listener

Paths: the lead's repository `~tester/lanes`, lane folders `~tester/lane-work/lane-{a,b}`, persona users
`persona-a` and `persona-b` with checkouts `~/work`. `<origin>` is the git remote all of them push to.

### 2.1 A remote everyone can push to

Any git remote works. Each user who pushes needs their own access to it. For ssh, each user needs their own
copy of the key with mode 600: ssh refuses a key that other users can read, so one shared key file
(for example, one mounted read-only into a container) has to be copied per user.

On a single machine, a shared bare repository is enough (as root):
```sh
mkdir -p /srv/origin && git init -q --bare -b main /srv/origin/lanes.git
groupadd lanes && usermod -aG lanes tester
chgrp -R lanes /srv/origin/lanes.git && chmod -R g+rwX /srv/origin/lanes.git
git -C /srv/origin/lanes.git config core.sharedRepository group
find /srv/origin/lanes.git -type d -exec chmod g+s {} +
git config --system --add safe.directory /srv/origin/lanes.git
```
Without `safe.directory`, git refuses the root-owned shared repository ("dubious ownership").

### 2.2 The lead's repository
```sh
git config --global user.name "Lead" && git config --global user.email lead@example.invalid
git clone -q <origin> ~/lanes && cd ~/lanes
cockpit init
cockpit keygen lead
git add -A && git commit -q -m "cockpit set up" && git push -q -u origin main
```
The remote must exist before `init` (a clone gives it). From #865 on, `init` without an origin refuses and
names `git remote add origin`; v0.5.39 wrote local mode, and `keygen` then failed.

### 2.3 The index
The session module, `listen` and `session lanes` need a SPARQL index. The cockpit runs the pinned Oxigraph
binary as a process; install it once per machine:
```sh
cockpit index install
```
It takes the release's asset `oxigraph-0.5.11-linux-amd64` (else upstream's binary), checks it against the
sha256 compiled into the cockpit, and places it in `~/.cache/kton-cockpit/oxigraph/0.5.11/`. Bytes that are
not the pinned ones are refused. Offline, download the asset beside the cockpit, check it against the
release's `SHA256SUMS`, and give it:
```sh
cockpit index install --from oxigraph-0.5.11-linux-amd64
```
Nothing else runs it: the first query starts the daemon, and the next query after it ended starts it again.
With Docker available, `query.image` works as before.

### 2.4 The neutral packages
In v0.5.39, `lane@1`, `threads@1`, `listen@1`, `decisions@1`, `member@1` and `workgroup@1` are not release
assets. From the next release they are (`package-<name>-<n>.tar.gz`, listed in `SHA256SUMS`: download, check,
extract, install). With v0.5.39, take them from a checkout at the release tag:
```sh
git clone -q --depth 1 --branch v0.5.39 https://github.com/kton-protocol/kton-cockpit.git ~/kton-cockpit-v0.5.39
cd ~/lanes && for p in lane@1 threads@1 listen@1; do cockpit install ~/kton-cockpit-v0.5.39/packages/$p --allow; done
cockpit ui list     # lane, listen, threads: all "allowed"
```

### 2.5 Turn the index on
```sh
cockpit config index.kind oxigraph
cockpit index status
cockpit ask sparql --name lanes --bind TIER=self
```
No `index.url` and no `query.image`: the cockpit starts the installed binary (`index status` names it and its
pin). The configuration stays the same on every machine; one without the binary says `cockpit index install`.

### 2.6 Rules scope, listen rules, session module
```sh
RULES=$(cockpit scope seed lanes | grep -o 'sha256:[0-9a-f]\{64\}' | head -1)
cockpit config claims.scopes "{\"lanes\":\"$RULES\"}"
cockpit config listen.rules '["lanes"]'
cockpit config claims.allowedModules '["session"]'
git add -A && git commit -q -m "lanes scope, listen rules, session module, index" && git push -q
```
`scope seed` prints the `claims.scopes` value and does not edit the config, so the next line sets it.

### 2.7 Persona users (root, then each persona)
```sh
for u in persona-a persona-b; do useradd -m -s /bin/bash -G lanes $u; done
for x in a b; do   # as root; each persona installs the released cockpit and makes its own key on its own branch
  su - persona-$x -c "mkdir -p ~/dl && cd ~/dl && B=https://github.com/kton-protocol/kton-cockpit/releases/download/v0.5.39 && curl -fsSLO \$B/SHA256SUMS && curl -fsSLO \$B/cockpit-lanes-linux-amd64 && sha256sum -c --ignore-missing SHA256SUMS && mkdir -p ~/.local/bin && install -m 0755 cockpit-lanes-linux-amd64 ~/.local/bin/cockpit"
  su - persona-$x -c "git config --global user.name persona-$x && git config --global user.email persona-$x@example.invalid && git clone -q <origin> ~/work && cd ~/work && git checkout -q -b persona/$x && cockpit keygen persona-$x && git add -A && git commit -q -m 'persona-$x keys' && git push -q -u origin persona/$x"
done
```
Never merge `main` into a persona branch later: it brings the lead's copy of the persona's public key into
the persona's checkout beside its own, and every command then fails with "one key is in two trust tiers".

### 2.8 The lane folders, each on its lane branch with its own key
```sh
for x in a b; do
  mkdir -p ~/lane-work && git clone -q <origin> ~/lane-work/lane-$x && cd ~/lane-work/lane-$x
  git checkout -q -b lane/$x && cockpit keygen lane-$x
  echo /.claude/settings.local.json >> .gitignore
  git add -A && git commit -q -m "lane-$x keys" && git push -q -u origin lane/$x
done
```
The `.gitignore` line keeps out the per-machine hook settings that 2.15 writes.

### 2.9 Read the persona and lane branches, trust their keys by tier
```sh
cd ~/lanes
for s in persona-a:persona/a persona-b:persona/b lane-a:lane/a lane-b:lane/b; do cockpit federation add ${s%%:*} <origin> --branch ${s#*:}; done
cockpit trust add personas persona-a --yes; cockpit trust add personas persona-b --yes
cockpit trust add lanes lane-a --yes;       cockpit trust add lanes lane-b --yes
git add -A && git commit -q -m "federation sources and trust tiers personas, lanes" && git push -q
```

### 2.10 The lane claims
`key` is the id of the lane's **claims** key (`<name>-claims.pub`), as `trust list` prints it; the session
module compares it with the folder's signing key.
```sh
KA=$(cockpit trust list | awk '/lane-a-claims.pub/{print $3}')
KB=$(cockpit trust list | awk '/lane-b-claims.pub/{print $3}')
cockpit say lane urn:kton:lane:lane-a session=lane-a key=$KA branch=lane/a areas=area-a rules=$RULES state=open --scope lanes
cockpit say lane urn:kton:lane:lane-b session=lane-b key=$KB branch=lane/b "areas=area-b, review" rules=$RULES state=open --scope lanes
```

### 2.11 The rules that wake a lane
One rule per area (`on=opens on-field=area=<area>`) and one per `to` label. A post on an area thread with no
`to` wakes nobody. The rules are not derived from the lane claims: a change of areas needs new rules.
```sh
cockpit say listen-rule urn:kton:lane:lane-a on=opens on-field=area=area-a action=session.wake hole=lane-a value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-a on=posts on-field=to=lane-a-claims action=session.wake hole=lane-a value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-b on=opens on-field=area=area-b action=session.wake hole=lane-b value=id --scope lanes
cockpit say listen-rule urn:kton:lane:lane-b on=opens on-field=area=review action=session.wake hole=lane-b value=id --scope lanes
cockpit listen rules     # 4 rule(s) in force
```

### 2.12 The listener's key — FAULT: a hand edit (fixed by #868; in the next release)
The listener signs as an agent key. `keygen --agent` makes it without a checkout of its own. Run in `~/lanes`,
it writes both halves to `~/.kton-keys`, names that keyring in `.kton/local/identity.json`, and with `--tier`
puts the public halves into tier `agents` and names the tier in `trust.tiers`:
```sh
cd ~/lanes && cockpit keygen --agent lanes-listener --tier agents
git add -A && git commit -q -m "trust tier agents: the listener key" && git push -q
```
With v0.5.39, which has no `keygen --agent`, the key is made in a throwaway checkout and the keyring is added
to the identity by hand:
```sh
mkdir -p ~/keygen-listener && cd ~/keygen-listener && git init -q -b main && git remote add origin /nonexistent.git
cockpit init >/dev/null && cockpit keygen lanes-listener
cd ~/lanes && cockpit trust add agents ~/keygen-listener --yes
# by hand: add "keyring": "/home/tester/.kton-keys" to .kton/local/identity.json
git add -A && git commit -q -m "trust tier agents: the listener key" && git push -q
```

### 2.13 What a session runs
The session module runs **`claude` from PATH**: `claude --session-id <id>` for a new conversation,
`claude --resume <id>` when the transcript exists. `session adopt --hooks` writes
`.claude/settings.local.json` in the lane folder, so that Claude Code calls `cockpit session hook` itself.
**Without `--hooks` a session never registers, and its wakes stay kept with no error.**

### 2.14 The session home — FAULT: config.json by hand (fixed by #876, merged)
```sh
cockpit session adopt lane-a ~/lane-work/lane-a 11111111-1111-4111-8111-111111111111 --hooks
cockpit session adopt lane-b ~/lane-work/lane-b 22222222-2222-4222-8222-222222222222 --hooks
```
From the release after v0.5.39 (#876), set the session home with the cockpit:
```sh
cockpit session config tmux kton-session
cockpit session config lanes ~/lanes
cockpit session config lanesTier self
cockpit session config look '<the look line below>'
```
With v0.5.39, write `~/.local/state/kton-session/config.json` by hand with
`tmux` (`kton-session`), `lanes` (`/home/tester/lanes`), `lanesTier` (`self`), `sessions` (as adopt wrote
them) and `look`. `look` is typed as written into every woken session, and v0.5.39 has no placeholder for
the session's name. It has to say where to run the query, or a session looks in its own folder and finds
nothing. With v0.5.39's `lane@1` (revision 1), `new-for` also lists the listener's own `listen-ran` rows, so a
session may see rows that are not messages (FAULT; `lane@1` revision 2 from #867, merged, leaves them out, in
the next release):
```text
new messages for your lane: in ~/lanes run cockpit ask sparql --name new-for --bind SESSION=<your lane name, the name of this folder: lane-a or lane-b> --bind TIER=self
```
```sh
cockpit session lanes    # both "from": "claim", problems []
```

### 2.15 Start the sessions and the listener
```sh
cockpit session start lane-a; cockpit session start lane-b
cockpit session list       # both "● running"
tmux -L services new-session -d -s services -n listener -c ~/lanes "cockpit listen run --interval 5s --pull-every 5s --as lanes-listener >> ~/listen.log 2>> ~/listen.err"
```
The listener's window starts the tmux server `services` (3.3 adds the window's server to it). Without systemd,
nothing restarts the listener if it ends. The listener pulls the persona and lane branches
every `--pull-every`.

### 2.16 A persona sends; a lane wakes
```sh
su - persona-b -c 'cd ~/work && cockpit say opens <the lanes scope id from 2.6> "title=…" area=area-a "text=…"'
cockpit session wakes      # lane-a: "delivered", "typed"
```

## 3 A window over the lanes

### 3.1 code-server and the extension
```sh
curl -fsSL https://code-server.dev/install.sh | sh -s -- --method standalone --prefix ~/.local
code-server --install-extension kton-workbench.vsix
```

### 3.2 The window's agent key
The same way as 2.12: in `~/lanes`, `cockpit keygen --agent window-agent --tier agents`, commit, push. With
v0.5.39, 2.12's throwaway-checkout way: `cockpit keygen window-agent` in `~/keygen-window`, then in `~/lanes`
`cockpit trust add agents ~/keygen-window --yes`, commit, push.

### 3.3 Settings and start
- `~/.local/share/code-server/User/settings.json`: `kton.cockpit.path` `/usr/local/bin/cockpit`,
  `kton.identity.personKey` `lead`, `kton.identity.agentKey` `window-agent`, `kton.identity.personTiers`
  `["self"]` (see the extension's readme, "Two keys per window"). In a test setup, add `kton.identity.testKeys` `true`.
- `~/.config/code-server/config.yaml`: `bind-addr`, `auth: password`, `cert: false`. In a container on its
  own network, bind `0.0.0.0:<port>` and open the container's address.
- `tmux -L services new-window -d -n window "code-server ~/lanes >> ~/code-server.log 2>&1"`.

### 3.4 Packages the views need
```sh
cd ~/lanes
cockpit install ~/kton-cockpit-v0.5.39/packages/decisions@1 --allow
cockpit install ~/kton-cockpit-v0.5.39/packages/member@1 --allow
cockpit install <a kton-cockpit checkout at 474680ef or later>/packages/workgroup@1 --allow   # FAULT, see below
```
**FAULT:** `workgroup@1` is on main but in no release yet, so this line needs an unreleased source checkout.
Fixed by the next release's package assets (#866): download `package-workgroup-1.tar.gz`, check it against
`SHA256SUMS`, extract, install.
Decisions shows "No decisions waiting for you". A lane that proposes needs `decisions@1` in its own folder
too: its branch does not get the lead's packages.

### 3.5 The Sessions pane — FAULT: no cockpit command (fixed by #875)
The Sessions pane appears only when `.kton/local/host.json` maps the host source `workgroup/sessions`. Without
it, the window offers no pane and says once in its log (from #869): `side bar: workgroup/sessions is not
offered: its host source workgroup/sessions is not mapped in .kton/local/host.json ("sources")`. From the
release after v0.5.39 (#875), the cockpit writes it, in `~/lanes`:
```sh
cockpit session host-config     # writes .kton/local/host.json (keeps other entries); --print shows it
```

## 4 The workflow to check

A run counts when each of these is shown with the branch and commit it produced:

1. **Send:** the lead opens a thread to `area-b`; a persona opens one to `area-a`.
2. **Wake:** the listener types `look` into the woken lane's session within seconds (`cockpit session wakes`: "typed").
3. **Answer:** the lane's session reads its messages and answers with `posts`, signed with its lane key and
   pushed to its lane branch.
4. **Propose and sign:** a lane proposes with `decider=<the lead's claims key id>` (the `lead-claims.pub`
   id from `trust list`); the lead signs an option in the window's Decisions view. The toast says
   "Signed sha256:…", the row leaves, and the `decides` commit is pushed to `main`.
5. **Take and release:** `cockpit session take lane-a --as lead`; a message for lane-a is kept (the
   Sessions row says "1 open"); `cockpit session release lane-a` delivers it.
6. **Push:** after `git fetch`, every checkout (lead, lanes, personas) equals its branch on the remote.
7. **Window:** Home, Inbox, Decisions and Sessions show the lanes and their open messages.
