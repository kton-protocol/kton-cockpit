# Recorder whole-project results (2026-12-14, git, seed 1)

From `acceptance/recorder-project/run.sh` on 1b0bb330. One row per project step: the first Then
that did not hold, who builds it, and the single-act case (acceptance/recorder-checkout) it maps to.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| P1.1 | PASS |  |  | T1 |
| P1.2 | PASS |  |  | T1 |
| P1.3 | FAIL |   (basedOn names run1) | recorder (K3: corpus) | T4 |
| P1.4 | PASS |  |  | T4 |
| P1.5 | PASS |  |  | T1 |
| P1.6 | PASS |  |  | P5 |
| P1.7 | PASS |  |  | T5 |
| P1.8 | FAIL | cockpit recorder reproduce <report> --into DIR: every step same bytes | recorder (reproduce, not built yet) | reproduce (MH 14.12.) |
| P2.1 | PASS |  |  | T5 |
| P2.2 | PASS |  |  | T18 |
| P2.3 | PASS |  |  | T3 |
| P2.4 | PASS |  |  | T7 |
| P2.5 | PASS |  |  | T7 |
| P2.6 | PASS |  |  | T12 |
| P6.1 | PASS |  |  | T14 |
| P6.2 | PASS |  |  | T16 |
| P6.3 | PASS |  |  | T13 |
| P6.4 | PASS |  |  | T8 |
| P6.5 | PASS |  |  | T19 |

17 pass, 2 fail, 0 skip
