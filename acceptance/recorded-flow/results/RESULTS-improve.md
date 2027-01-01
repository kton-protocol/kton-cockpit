# Recorded flow (improve): acceptance results

Made by `acceptance/recorded-flow/run.sh` (BACKEND=improve) from `aed812a7` (with changes to acceptance/recorded-flow not committed there) on 2027-01-01, improve root `<IMPROVE_PARENT>/recorded-flow-20270101T220634Z` (created by row B.4 when it runs).
Variant A installs with `go build ./presets/recorder/cockpit` from the source tree and `cockpit recorder install --profile`, variant B with the beta cockpit and `cockpit recorder install --profile`.
A row fails at the first Then that does not hold; **owner** is the lane that fixes it; BLOCKED rows need a row that
did not pass. The rules are in README.md: nothing is declared and nothing of the recorder's environment is set by hand.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| B.1 install | PASS |  |  | T36 (doctor), BETA.md 1 |
| B.2 shell | PASS |  |  | BETA.md 1 (Recording) |
| B.3 ktonwatch | PASS |  |  | README (Install and use) |
| B.4 project | PASS |  |  | P1.1, BETA.md 3 |
| B.5 record on | PASS |  |  | T27, T36 |
| B.6 doctor | PASS |  |  | T36 |
| B.7 work | PASS |  |  | P1, T20 |
| B.8 R console | PASS |  |  | P5 (L2) |
| B.9 preview | PASS |  |  | T20, P5.0 |
| B.10 check-in | PASS |  |  | T20, T17 |
| B.11 ktonwatch story | PASS |  |  | extension (REPORT F7) |
| B.12 checkout | PASS |  |  | T5, P2.1 |
| B.13 story (user-b) | PASS |  |  | T17 |
| B.14 reproduce | PASS |  |  | P1.8, T37 |
| B.15 improve tree | PASS |  |  | T33, P1.3 (#770 double publish) |

## Noted, not failed

- B.13: each step is user-a's in improve (owner.name 'test1', mine false for user-b), but user-b's records are signed by 8f22e43ad2da1b39: the publisher's signature does not come along with a rebuild (a gap of its own).
- B.14: Rscript gof.R run1 differs when rerun in improve (0 of 1 outputs the same)
