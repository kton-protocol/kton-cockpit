# Recorder check-out: acceptance results

Made by `acceptance/recorder-checkout/run.sh` (improve backend) from `b88268b3`.
A case fails at the first Then that does not hold; **owner** says who builds what it needs:
recorder = the recorder module (cockpit-runtime), with the core API it needs from kton-cockpit in brackets:
K1a fetch and verify a foton's files, K1b an exported foton detail, K2a the working-tree status per path,
K3 based-on signed into the new foton's corpus (decided 09.12.), K4 other branches' nekton (#549);
core = cockpit today; shim = the recorder's shim. The improve variants need an improve server (README.md).

| case | backend | result | first Then that failed | owner |
|---|---|---|---|---|
| T1 | improve | PASS |  |  |
| T2 | improve | FAIL | QC and EDA went to different trees, named for their output folders | kton-cockpit-improve (C6, M3) |
| T3 | improve | FAIL | story of R/03_eda.R --json says based on EDA v1 | recorder |
| T4 | improve | FAIL | story of models/run2.lst --json names run1 as based-on | recorder |
| T5 | improve | PASS |  |  |
| T6 | improve | FAIL | the new run's step hangs under run2's | kton-cockpit-improve (C1) |
| T7 | improve | FAIL | the story of run2 names EDA v1 (used) and EDA v2 (here) | recorder |
| T8 | improve | FAIL | it says: publish first | recorder (kton-cockpit-improve: Status) |
| T9 | improve | PASS |  |  |
| T10 | improve | FAIL | checkout --list moves models/run2.lst to the new version | recorder |
| T11 | improve | SKIP | the cockpit-improve nmfe75 shim runs NONMEM; not in this fixture yet (C3, C4) |  |
| T12 | improve | FAIL | checkout --list says newer: run2 has a version after the one here | recorder |
| T13 | improve | PASS |  |  |
| T14 | improve | PASS |  |  |
| T15 | improve | PASS |  |  |
| T16 | improve | FAIL | restore run2 --json lists what run2 read, before writing | recorder |
| T17 | improve | FAIL | user-b's story of run2 reads them back from the improve step | kton-cockpit-improve (C5) |
| T18 | improve | FAIL | user-b's story of run2 shows run1 (run2's based-on) | recorder (kton-cockpit-improve: based-on) |
| T19 | improve | SKIP | improve: user-b's records are rebuilt and signed here; who may read user-a's steps is improve's permission |  |
