# Recorded flow (improve): acceptance results

Made by `acceptance/recorded-flow/run.sh` (BACKEND=improve) from `bb01999f` on 2026-12-16, improve root `/_cockpit-improve-backend/recorded-flow-20261216T152258Z` (created by row B.4 when it runs).
Variant A installs with `go build ./presets/recorder/cockpit` from the source tree and `cockpit recorder install --profile`, variant B with the beta cockpit and `cockpit recorder install --profile`.
A row fails at the first Then that does not hold; **owner** is the lane that fixes it; BLOCKED rows need a row that
did not pass. The rules are in README.md: nothing is declared and nothing of the recorder's environment is set by hand.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| B.1 install | FAIL | the beta cockpit has the verb: cockpit recorder install | cockpit-runtime (PR #771) | T36 (doctor), BETA.md 1 |
| B.2 shell | BLOCKED | needs B.1 install |  | BETA.md 1 (Recording) |
| B.3 ktonwatch | BLOCKED | needs B.1 install |  | README (Install and use) |
| B.4 project | BLOCKED | needs B.1 install |  | P1.1, BETA.md 3 |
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
| B.15 improve tree | BLOCKED | needs B.10 check-in |  | T33, P1.3 (#770 double publish) |

## What the failing Thens printed

### B.1 install: the beta cockpit has the verb: cockpit recorder install

owner: cockpit-runtime (PR #771)

```
cockpit recorder — operator commands of the recorder module (CLI only)

  cockpit recorder help       : these lines
  cockpit recorder story      <file> [--json]: the steps that made or read this file, what each is based on, its description and rationale, and per input the version used and the version here
  cockpit recorder checkout   <foton>… [--inputs-only] [--keep P]… [--take P]… [--dry-run] [--json] [--as-version-of <my foton>] | --list [--json] | --remove <foton>…: bring steps with the steps they rest on (several in one act, one commit each; --dry-run: whose each file becomes, writes nothing; --as-version-of: record the brought step as a version of mine), list what came from where, or put steps back

```
