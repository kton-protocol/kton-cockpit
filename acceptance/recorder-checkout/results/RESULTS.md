# Recorder check-out: acceptance results

Made by `acceptance/recorder-checkout/run.sh` (git backend) from `083ce94f`.
A case fails at the first Then that does not hold; **owner** says who builds what it needs:
recorder = the recorder module (cockpit-runtime), with the core API it needs from kton-cockpit in brackets:
K1a fetch and verify a foton's files, K1b an exported foton detail, K2a the working-tree status per path,
K3b based-on as part of the foton or as a claim (undecided), K4 other branches' nekton (#549);
core = cockpit today; shim = the recorder's shim. The improve variants need an improve server (README.md).

| case | backend | result | first Then that failed | owner |
|---|---|---|---|---|
| T1 | git | FAIL | the recorder module is there: cockpit recorder answers | recorder |
| T2 | git | SKIP | improve only (trees per output folder); git has no trees |  |
| T3 | git | FAIL | EDA v2 is recorded as based on EDA v1 (in the foton or a claim) | recorder (core K3b) |
| T4 | git | FAIL | run2 is recorded as based on run1 (from '; based_on: run1') | recorder (core K3b) |
| T5 | git | FAIL | checkout run2 imports it: exit 0 | recorder (core K1a, K1b) |
| T6 | git | FAIL | checkout --inputs-only: exit 0 | recorder (core K1a, K1b) |
| T7 | git | FAIL | checkout with no choice exits non-zero | recorder (core K2a) |
| T8 | git | FAIL | checkout --take R/03_eda.R over an unpublished change is refused | recorder (core K2a) |
| T9 | git | FAIL | checkout run2 | recorder (core K1a, K1b) |
| T10 | git | FAIL | checkout run2 | recorder (core K1a, K1b) |
| T11 | git | SKIP | the nmfe75 shim in improve (C3, C4); in git the local shim's based-on is T10 |  |
| T12 | git | FAIL | checkout run2 | recorder (core K1a, K1b) |
| T13 | git | FAIL | compare R/03_eda.R <EDA v1> --json: exit 0 | recorder |
| T14 | git | FAIL | open R/03_eda.R@<EDA v1> prints a path | recorder |
| T15 | git | FAIL | checkout EDA | recorder (core K1a, K1b) |
| T16 | git | FAIL | checkout run2, then put back EDA | recorder (core K1a, K1b) |
| T17 | git | FAIL | story <file> --json has description, rationale and based-on fields | recorder |
| T18 | git | FAIL | checkout run2 | recorder (core K1a, K1b) |
