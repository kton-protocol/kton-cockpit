# Recorded flow (improve): acceptance results

Made by `acceptance/recorded-flow/run.sh` (BACKEND=improve) from `9c18c59d` on 2027-01-01, improve root `<IMPROVE_PARENT>/recorded-flow-20270101T205407Z` (created by row B.4 when it runs).
Variant A installs with `go build ./presets/recorder/cockpit` from the source tree and `cockpit recorder install --profile`, variant B with the beta cockpit and `cockpit recorder install --profile`.
A row fails at the first Then that does not hold; **owner** is the lane that fixes it; BLOCKED rows need a row that
did not pass. The rules are in README.md: nothing is declared and nothing of the recorder's environment is set by hand.

| step | result | first Then that did not hold | owner | case |
|---|---|---|---|---|
| B.1 install | PASS |  |  | T36 (doctor), BETA.md 1 |
| B.2 shell | PASS |  |  | BETA.md 1 (Recording) |
| B.3 ktonwatch | PASS |  |  | README (Install and use) |
| B.4 project | PASS |  |  | P1.1, BETA.md 3 |
| B.5 record on | PASS |  |  | T27, T36 |
| B.6 doctor | PASS |  |  | T36 |
| B.7 work | PASS |  |  | P1, T20 |
| B.8 R console | PASS |  |  | P5 (L2) |
| B.9 preview | PASS |  |  | T20, P5.0 |
| B.10 check-in | PASS |  |  | T20, T17 |
| B.11 ktonwatch story | PASS |  |  | extension (REPORT F7) |
| B.12 checkout | PASS |  |  | T5, P2.1 |
| B.13 story (user-b) | FAIL | each of those steps is signed by user-a's key (the id of the .pub user-a's keygen wrote), not user-b's | cockpit-runtime | T17 |
| B.14 reproduce | FAIL | every step of the chain (at least 3) reproduces, same | cockpit-runtime | P1.8, T37 |
| B.15 improve tree | PASS |  |  | T33, P1.3 (#770 double publish) |

## What the failing Thens printed

### B.13 story (user-b): each of those steps is signed by user-a's key (the id of the .pub user-a's keygen wrote), not user-b's

owner: cockpit-runtime

```
sha256:8657a4f9d1ee02613f19ca910d600dcd102106e92a7f0e06d89eb2b06fb5c45e: signer 'ec92afff12ad373d', not user-a's 8b78a0b3757140a1 (it is user-b's own key)
sha256:a514b87cd1b3e9867a6f901992934ad2f4e1685343239f903afcc4634b07252b: signer 'ec92afff12ad373d', not user-a's 8b78a0b3757140a1 (it is user-b's own key)
sha256:b72e88c492ba243562d6e95fb774f0e48575d5b2b65fb153aa2720123a29d502: signer 'ec92afff12ad373d', not user-a's 8b78a0b3757140a1 (it is user-b's own key)

```

### B.14 reproduce: every step of the chain (at least 3) reproduces, same

owner: cockpit-runtime

```
does not hold: len(j.get('steps',[]))>=3 and all(x.get('result')=='same' for x in j['steps'])
{
  "answer": "1 of 3 steps reproduced · 1 couldn't run (nmfe75 not here) · 1 skipped",
  "foton": "sha256:a514b87cd1b3e9867a6f901992934ad2f4e1685343239f903afcc4634b07252b",
  "into": "/tmp/kton-reproduce-a514b87cd1b3-1333794174",
  "notRead": [],
  "publishedAs": {
    "sha256:2f18594c0ddef873fd8bfc06ef78409ea62623b77bc4317dd534cae3a9220e36": "sha256:a514b87cd1b3e9867a6f901992934ad2f4e1685343239f903afcc4634b07252b",
    "sha256:5fc791525b6120b3899f370db25f8f9878403b5a005f6af4a869ca8afc8892cd": "sha256:8657a4f9d1ee02613f19ca910d600dcd102106e92a7f0e06d89eb2b06fb5c45e",
    "sha256:97ac8e7b939e5c33777240e91c3d30a6ec1789f4917e62ed982439f6ee24c9c6": "sha256:b72e88c492ba243562d6e95fb774f0e48575d5b2b65fb153aa2720123a29d502"
  },
  "record": "sha256:2f18594c0ddef873fd8bfc06ef78409ea62623b77bc4317dd534cae3a9220e36",
  "steps": [
    {
      "cmd": "Rscript qc.R",
      "id": "sha256:b72e88c492ba243562d6e95fb774f0e48575d5b2b65fb153aa2720123a29d502",
      "record": "sha256:97ac8e7b939e5c33777240e91c3d30a6ec1789f4917e62ed982439f6ee24c9c6",
      "restsOn": [],
      "result": "same"
    },
    {
      "cmd": "nmfe75 run1.mod run1.lst",
      "id": "sha256:8657a4f9d1ee02613f19ca910d600dcd102106e92a7f0e06d89eb2b06fb5c45e",
      "reason": "nmfe75 not here",
      "record": "sha256:5fc791525b6120b3899f370db25f8f9878403b5a005f6af4a869ca8afc8892cd",
      "restsOn": [
        "sha256:b72e88c492ba243562d6e95fb774f0e48575d5b2b65fb153aa2720123a29d502"
      ],
      "result": "could-not-run",
      "tool": "nmfe75"
    },
    {
      "cmd": "Rscript gof.R run1",
      "id": "sha256:a514b87cd1b3e9867a6f901992934ad2f4e1685343239f903afcc4634b07252b",
      "reason": "rests on 8657a4f9d1ee, which could not run",
      "record": "sha256:2f18594c0ddef873fd8bfc06ef78409ea62623b77bc4317dd534cae3a9220e36",
      "restsOn": [
        "sha256:8657a4f9d1ee02613f19ca910d600dcd102106e92a7f0e06d89eb2b06fb5c45e",
        "sha256:b72e88c492ba243562d6e95fb774f0e48575d5b2b65fb153aa2720123a29d502"
      ],
      "result": "skipped"
    }
  ]
}

```
