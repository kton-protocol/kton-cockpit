# Recorder whole-project results (2026-12-16, improve, seed 1)

From `acceptance/recorder-project/run.sh` (BACKEND=improve) on 9b6e618c, root `/_cockpit-improve-backend/project-acceptance-20261216T095551Z`.
One row per project step: the first Then that did not hold, who builds it, and the case it maps to.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| P1.1 | PASS |  |  | T1 |
| P1.2 | PASS |  |  | T1 |
| P1.3 | FAIL |   (basedOn names run1) | recorder | T4 |
| P1.4 | PASS |  |  | T4 |
| P1.5 | PASS |  |  | T1 |
| P1.6 | FAIL | it is published with what it read and wrote, as declared | kton-cockpit-improve | P5 |
| P1.7 | PASS |  |  | T5 |
| P1.8 | FAIL | cockpit-improve reproduce <report> --json: every step of the chain reproduces | kton-cockpit-improve (reproduce) | reproduce (MH 14.12.) |
| P2.1 | PASS |  |  | T5 |
| P2.2 | PASS |  |  | T18 |
| P2.3 | PASS |  |  | T3 |
| P2.4 | FAIL | it names the dataset with --take and --keep | recorder | T7 |
| P2.5 | FAIL | checkout --keep data/derived/pk.csv --take models/run2.lst | recorder | T7 |
| P2.6 | FAIL |   (models/run2.lst: version run2 v2) | recorder | T12 |
| P3.1 | FAIL | status --json names the derive step's input data/raw/pk.csv as changed | recorder | P3 |
| P3.2 | FAIL |   (derive, every model, VPC, compare, report in the story) | recorder | T18 |
| P3.3 | FAIL | status names run1 (reads the dataset) with input newer, not the report (two levels down) | recorder | T12 |
| P3.4 | PASS |  |  | P3 |
| P3.5 | FAIL | compare report/report.html <report v1> --json | recorder | T13 |
| P4.1 | FAIL | review --hand-over <report> is accepted and names the report's improve step | recorder (kton-cockpit-improve: F10 hand-over) | F10 |
| P4.2 | FAIL | user-b refuses with a comment | recorder (kton-cockpit-improve: F10 review) | F5 |
| P4.3 | FAIL | hand over the new report, user-b approves | recorder (kton-cockpit-improve: F10) | F10 |
| P5.0 | FAIL | check-in figures/qc/qc.csv --json lists the QC step with the dataset as observed input | recorder | P5 |
| P5.1 | FAIL | check-in figures/eda/extra.csv --json lists the python step with the dataset as observed input | recorder | P5 |
| P5.2 | FAIL | record/link declares its inputs by hand | recorder | P5 |
| P5.3 | FAIL | check-in models/run3.lst --json proposes data/derived/pk.csv as analysed input | recorder | P5 |
| P5.4 | FAIL | L1, L2 and L4 work: what the project captured (R/NONMEM, Python, the hand-declared tool) | recorder | D1 |
| P7.1 | FAIL | improve holds 70 new steps (had 26, has 26) | kton-cockpit-improve | P7 |
| P7.2 | FAIL | the last model came with run2 and the dataset | recorder | P7 |
| P6.1 | PASS |  |  | T14 |
| P6.2 | PASS |  |  | T16 |
| P6.3 | PASS |  |  | T13 |
| P6.4 | PASS |  |  | T8 |
| P6.5 | SKIP | improve: who may read user-a's steps is improve's permission, not a trust tier (as T19) |  | T19 |

13 pass, 20 fail, 1 skip
