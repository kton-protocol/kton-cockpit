# Recorded flow (git): acceptance results

Made by `acceptance/recorded-flow/run.sh` from `789c2df5` on 2026-12-16.
Variant A installs with `go build ./presets/recorder/cockpit` from the source tree and `cockpit recorder install --profile`, variant B with the beta cockpit and `cockpit recorder install --profile`.
A row fails at the first Then that does not hold; **owner** is the lane that fixes it; BLOCKED rows need a row that
did not pass. The rules are in README.md: nothing is declared and nothing of the recorder's environment is set by hand.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| A.1 install | PASS |  |  | T36 (doctor), BETA.md 1 |
| A.2 shell | PASS |  |  | BETA.md 1 (Recording) |
| A.3 ktonwatch | PASS |  |  | README (Install and use) |
| A.4 project | PASS |  |  | T1 |
| A.5 record on | PASS |  |  | T27, T36 |
| A.6 doctor | PASS |  |  | T36 |
| A.7 work | PASS |  |  | P1, T20 |
| A.8 R console | PASS |  |  | P5 (L2) |
| A.9 preview | PASS |  |  | T20, P5.0 |
| A.10 check-in | PASS |  |  | T20, T17 |
| A.11 ktonwatch story | PASS |  |  | extension (REPORT F7) |
| A.12 checkout | PASS |  |  | T5, P2.1 |
| A.13 story (user-b) | PASS |  |  | T17 |
| A.14 reproduce | PASS |  |  | P1.8, T37 |
| B.1 install | PASS |  |  | T36 (doctor), BETA.md 1 |
| B.2 shell | PASS |  |  | BETA.md 1 (Recording) |
| B.3 ktonwatch | PASS |  |  | README (Install and use) |
| B.4 project | PASS |  |  | T1 |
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
