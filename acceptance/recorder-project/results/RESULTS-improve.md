# Recorder whole-project results (2026-12-16, improve, seed 1)

From `acceptance/recorder-project/run.sh` (BACKEND=improve) on 167c81e3, root `/_cockpit-improve-backend/project-acceptance-20261216T012909Z`.
One row per project step: the first Then that did not hold, who builds it, and the case it maps to.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| P1.1 | PASS |  |  | T1 |
| P1.2 | FAIL | EDA (R) hangs under the derive step in improve (its dataset's producer) | kton-cockpit-improve | T1 |
| P1.3 | FAIL | run2's improve step hangs under run1's (; based_on: run1) | kton-cockpit-improve | T4 |
| P1.4 | FAIL | run11 descends from run10 (; based_on: run10) | kton-cockpit-improve | T4 |
| P1.5 | PASS |  |  | T1 |
| P1.6 | FAIL | it is published with what it read and wrote, as declared | kton-cockpit-improve | P5 |
| P1.7 | FAIL | checkout of the report writes the whole chain | recorder | T5 |
| P1.8 | FAIL | cockpit-improve reproduce <report> --json: every step of the chain reproduces | kton-cockpit-improve (reproduce) | reproduce (MH 14.12.) |
| P2.1 | FAIL | checkout run2 brings it and the derive step | recorder | T5 |
| P2.2 | FAIL | story names run2 and the derive step by user-a's ids | recorder | T18 |
| P2.3 | FAIL | user-a's derive v2 and run2 v2, user-b's run2b are published | kton-cockpit-improve | T3 |
| P2.4 | FAIL | it names the dataset with --take and --keep | recorder | T7 |
| P2.5 | FAIL | checkout --keep data/derived/pk.csv --take models/run2.lst | recorder | T7 |
| P2.6 | FAIL |   (models/run2.lst: version run2 v2) | recorder | T12 |
| P3.1 | PASS |  |  | P3 |
| P3.2 | FAIL | user-a's status names run1 and run2 inputs changed, with the dataset | recorder | T12 |
| P3.3 | FAIL | run2 on v2 is a version of run2 in improve | kton-cockpit-improve | P3 |
| P4.1 | FAIL | review --hand-over run2 is accepted and names run2's improve step | recorder (kton-cockpit-improve: F10 hand-over) | F10 |
| P4.2 | FAIL | user-b says reviews run2 (user-b's key) | core | F5 |
| P5.1 | FAIL | check-in figures/eda/extra.csv --json lists the python step with the dataset as input | recorder | P5 |
| P5.2 | FAIL | an improve step holds it | kton-cockpit-improve | P5 |
| P7.1 | FAIL | every run is an improve step | kton-cockpit-improve | P7 |
| P7.2 | FAIL | tree --check in user-b's folder: 0 mismatches | kton-cockpit-improve | P7 |
| P6.1 | FAIL | checkout run1 | recorder | T14 |
| P6.2 | FAIL | restore run2 --json offers the dataset | recorder | T16 |
| P6.3 | FAIL | it says it is undone | recorder | T13 |
| P6.4 | FAIL | it says: publish first | recorder | T8 |
| P6.5 | SKIP | improve: who may read user-a's steps is improve's permission, not a trust tier (as T19) |  | T19 |

3 pass, 24 fail, 1 skip
