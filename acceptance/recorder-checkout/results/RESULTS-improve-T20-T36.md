# Recorder check-out: acceptance results

Made by `acceptance/recorder-checkout/run.sh` (improve backend) from `167c81e3`.
T29 failed on the script, not the recorder: its Then grepped for a message the recorder never prints (fixed since; the row stands until the rerun). T26 passed with Thens through cockpit-improve; it now checks improve through its REST API.
A case fails at the first Then that does not hold; **owner** says who builds what it needs:
recorder = the recorder module (cockpit-runtime), with the core API it needs from kton-cockpit in brackets:
K1a fetch and verify a foton's files, K1b an exported foton detail, K2a the working-tree status per path,
K3 based-on signed into the new foton's corpus (decided 09.12.), K4 other branches' nekton (#549);
core = cockpit today; shim = the recorder's shim. The improve variants need an improve server (README.md).

| case | backend | result | first Then that failed | owner |
|---|---|---|---|---|
| T20 | improve | FAIL | check-in report.html --json answers | recorder |
| T21 | improve | FAIL | the MCP draft (kton_note) for the gof step is stored, marked as drafted | recorder |
| T22 | improve | FAIL | select EDA@v1 exits 0 | recorder |
| T23 | improve | FAIL | select EDA v1 stops: run1's inputs would change; it says so | recorder |
| T24 | improve | FAIL | checkout EDA v2 and run2 in one act, --json lists whose each file becomes | recorder |
| T25 | improve | FAIL | checkout QC --as-version-of <user-b's figure step> exits 0 | recorder |
| T26 | improve | PASS |  |  |
| T27 | improve | FAIL | it is recorded, x.csv known by hash | recorder |
| T28 | improve | FAIL | user-a adds a note on run2, signed | recorder |
| T29 | improve | FAIL | a changed byte finds nothing and says so | recorder |
| T30 | improve | FAIL | review --hand-over run1 is accepted on improve | recorder (kton-cockpit-improve: F10 hand-over) |
| T31 | improve | FAIL | the step is marked agent of user-a, waiting for user-a | recorder |
| T32 | improve | FAIL | status --json shows missing pk_obs.csv made by EDA with the restore command | recorder |
| T33 | improve | FAIL | its improve step hangs under run2's: the base mark makes the parent for any call | kton-cockpit-improve (C-base) |
| T34 | improve | FAIL | set add run2 and EDA v2 --with-story, then set checkout: a clash between them is said first | recorder |
| T35 | improve | FAIL | two sets; switching away and back keeps a run made on the first | recorder |
| T36 | improve | FAIL | the improve rows: server, sign-in, CLI, tools | kton-cockpit-improve (D1) |
