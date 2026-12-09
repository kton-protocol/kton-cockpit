# Recorder check-out: acceptance results

Made by `acceptance/recorder-checkout/run.sh` (git backend) from `3ff95f03`.
A case fails at the first Then that does not hold; **owner** says who builds what it needs:
recorder = the recorder module (cockpit-runtime), with the core API it needs from kton-cockpit in brackets:
K1a fetch and verify a foton's files, K1b an exported foton detail, K2a the working-tree status per path,
K3 based-on signed into the new foton's corpus (decided 09.12.), K4 other branches' nekton (#549);
core = cockpit today; shim = the recorder's shim. The improve variants need an improve server (README.md).

| case | backend | result | first Then that failed | owner |
|---|---|---|---|---|
| T1 | git | PASS |  |  |
| T2 | git | SKIP | improve only (trees per output folder); git has no trees |  |
| T3 | git | FAIL | EDA v2 is signed as based on EDA v1 (in its corpus) | recorder (K3: corpus) |
| T4 | git | FAIL | run2 is signed as based on run1 (from '; based_on: run1') | recorder (K3: corpus) |
| T5 | git | PASS |  |  |
| T6 | git | PASS |  |  |
| T7 | git | PASS |  |  |
| T8 | git | PASS |  |  |
| T9 | git | FAIL | run3 is based on run2's foton (user-a's) | recorder (K3: corpus) |
| T10 | git | FAIL | the rerun is based on run2's imported foton (a new version of run2) | recorder (K3: corpus) |
| T11 | git | SKIP | the nmfe75 shim in improve (C3, C4); in git the local shim's based-on is T10 |  |
| T12 | git | FAIL | checkout --list says newer: run2 has a version after the one here | recorder |
| T13 | git | PASS |  |  |
| T14 | git | PASS |  |  |
| T15 | git | PASS |  |  |
| T16 | git | FAIL | restore run2 --json lists what run2 read, before writing | recorder |
| T17 | git | FAIL | they are in the branch's own nekton subscope, not unscoped | recorder |
| T18 | git | FAIL | user-b's story of run2 shows its steps from user-a's branch (run1, through run2's based-on) | recorder (K3: corpus) |
| T19 | git | FAIL | nothing was written | recorder (core K1a) |
