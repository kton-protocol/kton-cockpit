# Recorded flow (git): acceptance results

Made by `acceptance/recorded-flow/run.sh` from `23d7f632` on 2026-12-16.
Variant A installs with `recorder/install.sh`, variant B with the beta cockpit and `cockpit recorder install --profile`.
A row fails at the first Then that does not hold; **owner** is the lane that fixes it; BLOCKED rows need a row that
did not pass. The rules are in README.md: nothing is declared and nothing of the recorder's environment is set by hand.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| A.1 install | PASS |  |  | T36 (doctor), BETA.md 1 |
| A.2 shell | FAIL | install wrote a shell setup that a new login shell sources (recorder.sh / an rc line) | cockpit-runtime | BETA.md 1 (Recording) |
| A.3 ktonwatch | PASS |  |  | README (Install and use) |
| A.4 project | PASS |  |  | T1 |
| A.5 record on | PASS |  |  | T27, T36 |
| A.6 doctor | FAIL | the L1 row says works | cockpit-runtime | T36 |
| A.7 work | PASS |  |  | P1, T20 |
| A.8 R console | BLOCKED | needs A.2 shell |  | P5 (L2) |
| A.9 preview | BLOCKED | needs A.2 shell |  | T20, P5.0 |
| A.10 check-in | BLOCKED | needs A.9 preview |  | T20, T17 |
| A.11 ktonwatch story | BLOCKED | needs A.10 check-in |  | extension (REPORT F7) |
| A.12 checkout | BLOCKED | needs A.10 check-in |  | T5, P2.1 |
| A.13 story (user-b) | BLOCKED | needs A.12 checkout |  | T17 |
| A.14 reproduce | BLOCKED | needs A.12 checkout |  | P1.8, T37 |
| B.1 install | FAIL | the beta cockpit has the verb: cockpit recorder install | cockpit-runtime (PR #771) | T36 (doctor), BETA.md 1 |
| B.2 shell | BLOCKED | needs B.1 install |  | BETA.md 1 (Recording) |
| B.3 ktonwatch | BLOCKED | needs B.1 install |  | README (Install and use) |
| B.4 project | BLOCKED | needs B.1 install |  | T1 |
| B.5 record on | BLOCKED | needs B.4 project |  | T27, T36 |
| B.6 doctor | BLOCKED | needs B.5 record on |  | T36 |
| B.7 work | BLOCKED | needs B.5 record on |  | P1, T20 |
| B.8 R console | BLOCKED | needs B.7 work |  | P5 (L2) |
| B.9 preview | BLOCKED | needs B.7 work |  | T20, P5.0 |
| B.10 check-in | BLOCKED | needs B.9 preview |  | T20, T17 |
| B.11 ktonwatch story | BLOCKED | needs B.10 check-in |  | extension (REPORT F7) |
| B.12 checkout | BLOCKED | needs B.10 check-in |  | T5, P2.1 |
| B.13 story (user-b) | BLOCKED | needs B.12 checkout |  | T17 |
| B.14 reproduce | BLOCKED | needs B.12 checkout |  | P1.8, T37 |

## What the failing Thens printed

### A.2 shell: install wrote a shell setup that a new login shell sources (recorder.sh / an rc line)

owner: cockpit-runtime

```
no rc file of the person mentions kton; files under ~/.local/share/kton:
kton-recorder-0.7.0.vsix
python
r
stubs
logout

```

### A.6 doctor: the L1 row says works

owner: cockpit-runtime

```
does not hold: any(c.get('area')=='L1' and c.get('verdict')=='works' for c in j.get('checks',[]))
{
  "answer": "This place: Ubuntu 24.04.1 LTS (WSL). Best layer: L1 for every program started under it (installed, not probed yet); L3 for NONMEM, R; L4 by hand for the rest.",
  "place": {
    "os": "linux",
    "arch": "amd64",
    "system": "Ubuntu 24.04.1 LTS",
    "kernel": "6.6.87.2-microsoft-standard-WSL2",
    "wsl": true,
    "project": "<gate>/.work/git/A/project-a"
  },
  "checks": [
    {
      "area": "place",
      "item": "system",
      "verdict": "works",
      "reason": "Ubuntu 24.04.1 LTS under WSL, amd64"
    },
    {
      "area": "install",
      "item": "ktonwatch",
      "verdict": "works",
      "reason": "answers at http://127.0.0.1:60827"
    },
    {
      "area": "install",
      "item": "cockpit",
      "verdict": "works",
      "reason": "<gate>/.work/git/home-user-a-A/.local/bin/cockpit runs, and is the cockpit the kton-recorder extension runs: <gate>/.work/git/home-user-a-A/.local/bin/cockpit, unless kton.recorder.cockpitPath is set; publish and check-out have their verbs"
    },
    {
      "area": "L1",
      "item": "process recording",
      "verdict": "ready",
      "reason": "the shim is installed for amd64; not probed yet (a later version runs a small program under it)"
    },
    {
      "area": "L2",
      "item": "R (ktonrec)",
      "verdict": "ready",
      "reason": "R is on the path; not probed yet"
    },
    {
      "area": "L2",
      "item": "Python (ktonrec.py)",
      "verdict": "ready",
      "reason": "python3 is on the path; not probed yet"
    },
    {
      "area": "L3",
      "item": "NONMEM",
      "verdict": "works",
      "reason": "1 files; an analyser proposes steps from them"
    },
    {
      "area": "L3",
      "item": "R",
      "verdict": "works",
      "reason": "3 files; an analyser proposes steps from them"
    },
    {
      "area": "L4",
      "item": "declare by hand",
      "verdict": "works",
      "reason": "the project's .kton can be written"
    },
    {
      "area": "publish",
      "item": "publish signs what a result is based on",
      "verdict": "works",
      "reason": "the project admits the recorder (claims.allowedModules)"
    },
    {
      "area": "publish",
      "item": "claims go to your branch's scope",
      "verdict": "works",
      "reason": "claims.defaultScope is branch: a claim said here goes to branch/\u003cbranch\u003e"
    },
    {
      "area": "publish",
      "item": "a new version is linked to the one before (based-on)",
      "verdict": "works",
      "reason": "the based-on template is here and allowed: publishing a new version from the story editor links it"
    }
  ],
  "languages": {
    "NONMEM": 1,
    "R": 3
  }
}

```

### B.1 install: the beta cockpit has the verb: cockpit recorder install

owner: cockpit-runtime (PR #771)

```
cockpit recorder — operator commands of the recorder module (CLI only)

  cockpit recorder help       : these lines
  cockpit recorder story      <file> [--json]: the steps that made or read this file, what each is based on, its description and rationale, and per input the version used and the version here
  cockpit recorder checkout   <foton>… [--inputs-only] [--keep P]… [--take P]… [--dry-run] [--json] [--as-version-of <my foton>] | --list [--json] | --remove <foton>…: bring steps with the steps they rest on (several in one act, one commit each; --dry-run: whose each file becomes, writes nothing; --as-version-of: record the brought step as a version of mine), list what came from where, or put steps back

```
