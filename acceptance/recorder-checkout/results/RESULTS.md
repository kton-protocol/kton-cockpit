# Recorder check-out: acceptance results

Made by `acceptance/recorder-checkout/run.sh` (git backend) from `00aad894`.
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
| T17 | git | FAIL | plain say, no --scope, lands in branch/user-a too | core (kton-cockpit: say defaults to the branch scope) |
| T18 | git | PASS |  |  |
| T19 | git | PASS |  |  |
