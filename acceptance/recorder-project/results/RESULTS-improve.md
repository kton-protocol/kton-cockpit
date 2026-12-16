# Recorder whole-project results (2026-12-16, improve, seed 1)

From the first run of `acceptance/recorder-project/run.sh` (BACKEND=improve) on improve 4.4.6, root `/_cockpit-improve-backend/project-acceptance-20261216T012909Z`, with an earlier draft of this script. Only the rows whose step and first Then the committed script still has are kept; dropped: P1.2, P3.1, P3.2, P3.3, P4.1, P4.2, P5.1, P5.2, P7.1, P7.2 (P7 is now P1 at x10). The rerun with the committed script waits for new logins on the server.
One row per project step: the first Then that did not hold, who builds it, and the case it maps to.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| P1.1 | PASS |  |  | T1 |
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
| P6.1 | FAIL | checkout run1 | recorder | T14 |
| P6.2 | FAIL | restore run2 --json offers the dataset | recorder | T16 |
| P6.3 | FAIL | it says it is undone | recorder | T13 |
| P6.4 | FAIL | it says: publish first | recorder | T8 |
| P6.5 | SKIP | improve: who may read user-a's steps is improve's permission, not a trust tier (as T19) |  | T19 |

2 pass, 15 fail, 1 skip (of the rows kept)
