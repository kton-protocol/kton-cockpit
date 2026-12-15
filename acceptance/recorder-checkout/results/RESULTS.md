# Recorder check-out: acceptance results

Made by `acceptance/recorder-checkout/run.sh` (git backend) from `c681c953`.
A case fails at the first Then that does not hold; **owner** says who builds what it needs:
recorder = the recorder module (cockpit-runtime), with the core API it needs from kton-cockpit in brackets:
K1a fetch and verify a foton's files, K1b an exported foton detail, K2a the working-tree status per path,
K3 based-on signed into the new foton's corpus (decided 09.12.), K4 other branches' nekton (#549);
core = cockpit today; shim = the recorder's shim. The improve variants need an improve server (README.md).

| case | backend | result | first Then that failed | owner |
|---|---|---|---|---|
| T1 | git | PASS |  |  |
| T2 | git | SKIP | improve only (trees per output folder); git has no trees |  |
| T3 | git | PASS |  |  |
| T4 | git | PASS |  |  |
| T5 | git | PASS |  |  |
| T6 | git | PASS |  |  |
| T7 | git | PASS |  |  |
| T8 | git | PASS |  |  |
| T9 | git | PASS |  |  |
| T10 | git | PASS |  |  |
| T11 | git | SKIP | the nmfe75 shim in improve (C3, C4); in git the local shim's based-on is T10 |  |
| T12 | git | PASS |  |  |
| T13 | git | PASS |  |  |
| T14 | git | PASS |  |  |
| T15 | git | PASS |  |  |
| T16 | git | PASS |  |  |
| T17 | git | PASS |  |  |
| T18 | git | PASS |  |  |
| T19 | git | PASS |  |  |
| T20 | git | FAIL | check-in report.html --json answers | recorder |
| T21 | git | FAIL | the MCP draft (kton_note) for the gof step is stored, marked as drafted | recorder |
| T22 | git | FAIL | select EDA@v1 exits 0 | recorder |
| T23 | git | FAIL | select EDA v1 stops: run1's inputs would change; it says so | recorder |
| T24 | git | FAIL | checkout EDA v2 and run2 in one act, --json lists whose each file becomes | recorder (core K1a) |
| T25 | git | FAIL | checkout QC --as-version-of <user-b's figure step> exits 0 | recorder |
| T26 | git | PASS |  |  |
| T27 | git | FAIL | it is recorded, x.csv known by hash | recorder |
| T28 | git | FAIL | user-a adds a note on run2, signed | recorder |
| T29 | git | FAIL | story of the file in an empty folder federated to user-a finds EDA by its hash | recorder |
| T30 | git | FAIL | review --hand-over run1 is refused on git | recorder |
| T31 | git | FAIL | the step is marked agent of user-a, waiting for user-a | recorder |
| T32 | git | FAIL | status --json shows missing pk_obs.csv made by EDA with the restore command | recorder |
| T33 | git | PASS |  |  |
| T34 | git | FAIL | set add run2 and EDA v2 --with-story, then set checkout: a clash between them is said first | recorder |
| T35 | git | FAIL | two sets; switching away and back keeps a run made on the first | recorder |
| T37 | git | FAIL | a reproduces claim with result differs is committed, naming the step | recorder (core: the template's comparison) |
| T36 | git | PASS |  |  |
