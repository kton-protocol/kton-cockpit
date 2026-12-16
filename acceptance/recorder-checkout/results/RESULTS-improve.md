# Recorder check-out: acceptance results

Made by `acceptance/recorder-checkout/run.sh` (improve backend) from `167c81e3`, with that recorder linked into kton-cockpit-improve main `6b030ed`, on an improve 4.4.6 server (16.12.; T11 runs real NONMEM through the nmfe75 tool). T20-T36 have no improve variants yet.
A case fails at the first Then that does not hold; **owner** says who builds what it needs:
recorder = the recorder module (cockpit-runtime), with the core API it needs from kton-cockpit in brackets:
K1a fetch and verify a foton's files, K1b an exported foton detail, K2a the working-tree status per path,
K3 based-on signed into the new foton's corpus (decided 09.12.), K4 other branches' nekton (#549);
core = cockpit today; shim = the recorder's shim. The improve variants need an improve server (README.md).

| case | backend | result | first Then that failed | owner |
|---|---|---|---|---|
| T1 | improve | PASS |  |  |
| T2 | improve | PASS |  |  |
| T3 | improve | PASS |  |  |
| T4 | improve | PASS |  |  |
| T5 | improve | PASS |  |  |
| T6 | improve | PASS |  |  |
| T7 | improve | PASS |  |  |
| T8 | improve | PASS |  |  |
| T9 | improve | PASS |  |  |
| T10 | improve | PASS |  |  |
| T11 | improve | PASS |  |  |
| T37 | improve | PASS |  |  |
| T12 | improve | PASS |  |  |
| T13 | improve | PASS |  |  |
| T14 | improve | PASS |  |  |
| T15 | improve | PASS |  |  |
| T16 | improve | PASS |  |  |
| T17 | improve | PASS |  |  |
| T18 | improve | PASS |  |  |
| T19 | improve | SKIP | improve: user-b's records are rebuilt and signed here; who may read user-a's steps is improve's permission |  |
